// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2026 Rekanara Digital Labs

package application

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"time"

	"github.com/rekanara/nara-clipper/be/internal/jobs/domain"
	"github.com/rekanara/nara-clipper/be/internal/kernel"
)

// Results (M6): ZIP bundles, per-clip retry, rerun with other settings and
// run deletion (PRD 4.6, 6.5).

// bundleHash identifies the set of ready clips a ZIP holds: it changes as
// soon as a clip is added (retried) or its recipe differs.
func bundleHash(clips []domain.Clip) (string, int) {
	h := sha256.New()
	n := 0
	for _, c := range clips {
		if c.Status != domain.ClipReady || c.VideoKey == nil {
			continue
		}
		n++
		fmt.Fprintf(h, "%s\x00%s\x00", c.ID, *c.VideoKey)
		h.Write(c.Recipe)
		h.Write([]byte{0})
	}
	return hex.EncodeToString(h.Sum(nil))[:32], n
}

func bundleDedup(runID, hash string) string { return "b:" + runID + ":" + hash }

func bundleKey(tenant, runID, hash string) string {
	return "renders/private/" + tenant + "/" + runID + "/bundle-" + hash + ".zip"
}

func clipName(rank int32) string { return fmt.Sprintf("clip-%02d", rank) }

func bundleReady(run domain.Run) bool {
	return run.Status == domain.RunDone || run.Status == domain.RunDoneWarnings
}

func (s *Service) bundleView(ctx context.Context, run domain.Run, clips []domain.Clip) (BundleView, error) {
	v := BundleView{Status: "NONE"}
	hash, n := bundleHash(clips)
	if !bundleReady(run) || n == 0 {
		return v, nil
	}
	if run.BundleHash != nil && *run.BundleHash == hash && run.BundleKey != nil && s.Store != nil {
		u, err := s.Store.GetURL(ctx, *run.BundleKey, "clips.zip", downloadTTL)
		v.Status, v.URL = "READY", &u
		return v, err
	}
	j, err := s.Repo.JobByDedup(ctx, bundleDedup(run.ID, hash))
	switch {
	case errors.Is(err, kernel.ErrNotFound):
		return v, nil
	case err != nil:
		return v, err
	case j.Status == domain.JobFailed:
		v.Status = "FAILED"
	case j.Status != domain.JobCanceled && j.Status != domain.JobSucceeded:
		v.Status = "PENDING"
	}
	return v, nil
}

// Bundle returns the run's ZIP if it is current, else queues a worker to
// build it (the server never builds ZIPs, PRD 6.5).
func (s *Service) Bundle(ctx context.Context, id string) (BundleView, error) {
	if _, err := s.ownRun(ctx, id); err != nil {
		return BundleView{}, err
	}
	var v BundleView
	err := s.Tx.Do(ctx, func(ctx context.Context) error {
		run, err := s.Repo.LockRun(ctx, id)
		if err != nil {
			return err
		}
		clips, err := s.Repo.Clips(ctx, id)
		if err != nil {
			return err
		}
		hash, n := bundleHash(clips)
		if !bundleReady(run) || n == 0 {
			return domain.ErrBundleNotReady
		}
		if v, err = s.bundleView(ctx, run, clips); err != nil || v.Status == "READY" || v.Status == "PENDING" {
			return err
		}
		if _, err := s.Repo.Enqueue(ctx, domain.NewJob{Kind: domain.KindBundle, RunID: &run.ID, Params: map[string]any{"hash": hash},
			DedupKey: bundleDedup(run.ID, hash)}); err != nil {
			return err
		}
		v = BundleView{Status: "PENDING"}
		return nil
	})
	return v, err
}

type bundleParams struct {
	Hash string `json:"hash"`
}

func jobHash(j domain.Job) string {
	var p bundleParams
	_ = json.Unmarshal(j.Params, &p)
	return p.Hash
}

// bundlePayload hands the worker every ready clip plus its recipe.
func (s *Service) bundlePayload(ctx context.Context, j domain.Job, c *Claimed) error {
	clips, err := s.Repo.Clips(ctx, *j.RunID)
	if err != nil {
		return err
	}
	recipes := map[string]json.RawMessage{}
	for _, cl := range clips {
		if cl.Status != domain.ClipReady || cl.VideoKey == nil || cl.SrtKey == nil {
			continue
		}
		name := clipName(cl.Rank)
		if err := s.get(ctx, c.Inputs, name+".mp4", *cl.VideoKey); err != nil {
			return err
		}
		if err := s.get(ctx, c.Inputs, name+".srt", *cl.SrtKey); err != nil {
			return err
		}
		recipes[name+".recipe.json"] = cl.Recipe
	}
	c.Params = map[string]any{"hash": jobHash(j), "recipes": recipes}
	return nil
}

func (s *Service) bundled(ctx context.Context, j domain.Job) error {
	key := bundleKey(kernel.TenantFrom(ctx), *j.RunID, jobHash(j))
	if _, err := s.stat(ctx, key); err != nil {
		return err
	}
	run, err := s.Repo.LockRun(ctx, *j.RunID)
	if err != nil {
		return err
	}
	if run.BundleKey != nil && *run.BundleKey != key {
		_ = s.Store.Remove(ctx, *run.BundleKey)
	}
	hash, now := jobHash(j), time.Now()
	run.BundleHash, run.BundleKey, run.BundleAt = &hash, &key, &now
	return s.Repo.UpdateRun(ctx, run)
}

// sweepBundles deletes ZIPs older than BundleTTL (PRD 6.5).
func (s *Service) sweepBundles(ctx context.Context) error {
	old, err := s.Repo.ExpiredBundles(ctx, time.Now().Add(-domain.BundleTTL))
	if err != nil {
		return err
	}
	for _, b := range old {
		if s.Store != nil {
			if err := s.Store.Remove(ctx, b.Key); err != nil {
				slog.WarnContext(ctx, "bundle removal failed", "run_id", b.RunID, "err", err)
				continue
			}
		}
		if err := s.Repo.ClearBundle(ctx, b.RunID); err != nil {
			return err
		}
	}
	return nil
}

// RetryClip renders one failed clip again; its run reopens until it settles
// (PRD 8.3 "Hasil sebagian").
func (s *Service) RetryClip(ctx context.Context, clipID string) (ClipView, error) {
	var out domain.Clip
	err := s.Tx.Do(ctx, func(ctx context.Context) error {
		clip, err := s.Repo.Clip(ctx, clipID)
		if errors.Is(err, kernel.ErrNotFound) {
			return domain.ErrClipNotFound
		} else if err != nil {
			return err
		}
		if _, err := s.ownRun(ctx, clip.RunID); err != nil {
			return domain.ErrClipNotFound
		}
		run, err := s.Repo.LockRun(ctx, clip.RunID)
		if err != nil {
			return err
		}
		retryable := run.Status == domain.RunRendering || run.Status == domain.RunDoneWarnings || run.Status == domain.RunFailed
		if clip.Status != domain.ClipFailed || !retryable || (clip.Error != nil && strings.HasPrefix(*clip.Error, "RECIPE_INVALID")) {
			return domain.ErrClipNotRetryable
		}
		clip.Status, clip.Error, clip.Warnings = domain.ClipPending, nil, []domain.Warning{}
		if err := s.Repo.UpdateClip(ctx, clip); err != nil {
			return err
		}
		v, err := s.Repo.ClipVersion(ctx, clip.ID, clip.Version)
		if err != nil {
			return err
		}
		if v.Refit {
			err = s.enqueueRefit(ctx, clip)
		} else {
			err = s.enqueueRender(ctx, clip)
		}
		if err != nil {
			return err
		}
		if run.Status != domain.RunRendering {
			run.Status, run.Error, run.FinishedAt = domain.RunRendering, nil, nil
			if err := s.Repo.UpdateRun(ctx, run); err != nil {
				return err
			}
		}
		out = clip
		return nil
	})
	if err != nil {
		return ClipView{}, err
	}
	s.Audit.Record(ctx, "run_clip.retry", "run_clip", clipID, nil, map[string]any{"runId": out.RunID})
	return ClipView{Clip: out}, nil
}

// Rerun starts a run with other settings on the same source; its analysis
// is reused, so nothing is transcribed again (PRD 4.6).
func (s *Service) Rerun(ctx context.Context, id, key string, st domain.Settings) (domain.Run, bool, error) {
	parent, err := s.ownRun(ctx, id)
	if err != nil {
		return domain.Run{}, false, err
	}
	return s.createRun(ctx, parent.SourceID, key, st, &parent.ID)
}

// sameSelection is true when only the look (aspect, caption style) changed,
// so the moments of the parent run still hold (decision M6 A7).
func sameSelection(a, b domain.Settings) bool {
	sameLang := (a.Language == nil && b.Language == nil) || (a.Language != nil && b.Language != nil && *a.Language == *b.Language)
	return a.Clips == b.Clips && a.MinMs == b.MinMs && a.MaxMs == b.MaxMs && sameLang
}

// candidates are a parent run's moments, given to moments.suggest so the
// engine only rebuilds recipes for a new aspect or style.
func (s *Service) candidates(ctx context.Context, run domain.Run) ([]map[string]any, error) {
	if run.ParentRunID == nil {
		return nil, nil
	}
	parent, err := s.Repo.Run(ctx, *run.ParentRunID)
	if errors.Is(err, kernel.ErrNotFound) {
		return nil, nil
	} else if err != nil || !sameSelection(parent.Settings, run.Settings) || parent.AnalysisID == nil || run.AnalysisID == nil || *parent.AnalysisID != *run.AnalysisID {
		return nil, err
	}
	clips, err := s.Repo.Clips(ctx, parent.ID)
	if err != nil || len(clips) == 0 {
		return nil, err
	}
	// Moments picked without a model are picked again once one is connected (D62).
	if !slices.ContainsFunc(clips, func(c domain.Clip) bool { return c.Method == "llm" }) {
		if ai, err := s.autoAI(ctx); err != nil || ai {
			return nil, err
		}
	}
	out := make([]map[string]any, 0, len(clips))
	for _, c := range clips {
		if h := c.Hook; h != nil && (h.StartMs < c.StartMs || h.EndMs > c.EndMs) {
			c.Hook = nil // cut in the editor: the engine suggests another
		}
		out = append(out, map[string]any{"start_ms": c.StartMs, "end_ms": c.EndMs, "score": c.Score, "title": c.Title,
			"reason": c.Reason, "hashtags": c.Hashtags, "method": c.Method, "model": c.Model, "hook": c.Hook})
	}
	return out, nil
}

// DeleteRun removes a finished run, its clips and their files; the source
// and its analysis stay for other runs (PRD 6.5 "Siklus penyimpanan").
func (s *Service) DeleteRun(ctx context.Context, id string) error {
	if _, err := s.ownRun(ctx, id); err != nil {
		return err
	}
	var keys []string
	err := s.Tx.Do(ctx, func(ctx context.Context) error {
		run, err := s.Repo.LockRun(ctx, id)
		if err != nil {
			return err
		}
		if run.Status != domain.RunQueued && !domain.Terminal(run.Status) {
			return domain.ErrRunActive
		}
		if n, err := s.Repo.ActiveJobs(ctx, &id, nil); err != nil || n > 0 { // e.g. a ZIP being built
			return cmp.Or[error](err, domain.ErrRunActive)
		}
		clips, err := s.Repo.Clips(ctx, id)
		if err != nil {
			return err
		}
		for _, c := range clips {
			for _, k := range []*string{c.VideoKey, c.SrtKey} {
				if k != nil {
					keys = append(keys, *k)
				}
			}
		}
		if run.BundleKey != nil {
			keys = append(keys, *run.BundleKey)
		}
		return s.Repo.DeleteRun(ctx, id)
	})
	if err != nil {
		return err
	}
	for _, k := range keys {
		if s.Store != nil {
			if err := s.Store.Remove(ctx, k); err != nil {
				// ponytail: a failed removal leaves an orphan for the M7 orphan sweep.
				slog.WarnContext(ctx, "run file removal failed", "run_id", id, "key", k, "err", err)
			}
		}
	}
	s.Audit.Record(ctx, "run.delete", "clip_run", id, nil, nil)
	return nil
}
