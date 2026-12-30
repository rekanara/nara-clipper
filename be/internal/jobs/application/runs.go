// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2026 Rekanara Digital Labs

package application

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"time"

	"github.com/rekanara/nara-clipper/be/internal/jobs/domain"
	"github.com/rekanara/nara-clipper/be/internal/kernel"
	setupdomain "github.com/rekanara/nara-clipper/be/internal/setup/domain"
)

// CreateRun starts one clip run per idempotency key and owner (PRD 6.5): a
// double click or a resend returns the run made the first time.
func (s *Service) CreateRun(ctx context.Context, sourceID, key string, st domain.Settings) (domain.Run, bool, error) {
	return s.createRun(ctx, sourceID, key, st, nil)
}

func (s *Service) createRun(ctx context.Context, sourceID, key string, st domain.Settings, parent *string) (domain.Run, bool, error) {
	if len(key) < 8 || len(key) > 100 {
		return domain.Run{}, false, domain.ErrIdempotencyKey
	}
	me := kernel.PrincipalFrom(ctx).ID
	d := s.Limits(ctx).Defaults
	st.Watermark, st.Tighten, st.Hook = d.Watermark, d.Tighten, d.Hook
	var run domain.Run
	var created bool
	err := s.Tx.Do(ctx, func(ctx context.Context) error {
		src, err := s.Repo.Source(ctx, sourceID)
		if errors.Is(err, kernel.ErrNotFound) {
			return domain.ErrRunSource.WithDetail("source not found")
		} else if err != nil {
			return err
		}
		if src.Status == sourceArchived || src.Status == sourceFailed {
			return domain.ErrRunSource
		}
		run, created, err = s.Repo.CreateRun(ctx, domain.Run{
			ID: kernel.NewID(), OwnerID: me, SourceID: src.ID, IdempotencyKey: key, Settings: st, Status: domain.RunQueued, ParentRunID: parent,
		})
		if err != nil || !created {
			return err
		}
		if err := s.admit(ctx); err != nil {
			return err
		}
		run, err = s.Repo.Run(ctx, run.ID)
		return err
	})
	if err == nil && created {
		s.Audit.Record(ctx, "run.create", "clip_run", run.ID, nil, run)
	}
	return run, created, err
}

func (s *Service) ownRun(ctx context.Context, id string) (domain.Run, error) {
	run, err := s.Repo.Run(ctx, id)
	if errors.Is(err, kernel.ErrNotFound) || (err == nil && run.OwnerID != kernel.PrincipalFrom(ctx).ID) {
		return run, domain.ErrRunNotFound
	}
	return run, err
}

func (s *Service) Runs(ctx context.Context, statuses []string, limit, offset int32) ([]domain.RunSummary, int64, error) {
	return s.Repo.Runs(ctx, kernel.PrincipalFrom(ctx).ID, statuses, limit, offset)
}

// ClipView is a clip with signed download links once rendered.
type ClipView struct {
	domain.Clip
	VideoURL *string `json:"videoUrl"`
	SrtURL   *string `json:"srtUrl"`
	HasDraft bool    `json:"hasDraft"` // edited since its last render (D60); title is the draft's
	Progress float32 `json:"progress"` // of its render, 0 when none runs
}

// Stage is one of the steps the dashboard shows (DESIGN 1.2): five, and a
// download first when the source is a link.
type Stage struct {
	Key      string  `json:"key"`
	Status   string  `json:"status"` // done | running | queued (its turn, but no worker has it yet) | waiting
	Progress float64 `json:"progress"`
	Done     int     `json:"done"`
	Total    int     `json:"total"`
}

// BundleView is the state of a run's ZIP (PRD 6.5 "Unduhan ZIP").
type BundleView struct {
	Status string  `json:"status"` // NONE | PENDING | READY | FAILED
	URL    *string `json:"url"`
}

type RunView struct {
	domain.Run
	SourceName       *string    `json:"sourceName"`
	SourceKind       string     `json:"sourceKind"`
	SourceDurationMs *int64     `json:"sourceDurationMs"`
	SourceWidth      int        `json:"sourceWidth"` // 0 until the first clip exists
	SourceHeight     int        `json:"sourceHeight"`
	Progress         float64    `json:"progress"`
	Stages           []Stage    `json:"stages"`
	Clips            []ClipView `json:"clips"`
	Bundle           BundleView `json:"bundle"`
	AIReady          bool       `json:"aiReady"` // a model is connected, so clip texts can be written (D62)
}

// Stage weights for run progress (plan M5 §6.1).
const (
	wPrepare    = 0.15
	wTranscribe = 0.45
	wAnalyze    = 0.10
	wSelect     = 0.05
	wRender     = 0.25
	wDownload   = 0.10 // link sources: taken off the top, the rest shares what is left
)

const downloadTTL = time.Hour

func (s *Service) clipViews(ctx context.Context, clips []domain.Clip) ([]ClipView, error) {
	out := make([]ClipView, 0, len(clips))
	for _, c := range clips {
		cv := ClipView{Clip: c}
		if d, err := draftOf(c); err != nil {
			return out, err
		} else if d != nil {
			cv.HasDraft = true
			cv.Title, _, _, _ = recipeMeta(d.Recipe)
		}
		if s.Store != nil && c.Status == domain.ClipReady && c.VideoKey != nil && c.SrtKey != nil {
			video, err1 := s.Store.GetURL(ctx, *c.VideoKey, clipName(c.Rank)+".mp4", downloadTTL)
			srt, err2 := s.Store.GetURL(ctx, *c.SrtKey, clipName(c.Rank)+".srt", downloadTTL)
			if err := errors.Join(err1, err2); err != nil {
				return out, err
			}
			cv.VideoURL, cv.SrtURL = &video, &srt
		}
		out = append(out, cv)
	}
	return out, nil
}

func (s *Service) Run(ctx context.Context, id string) (RunView, error) {
	run, err := s.ownRun(ctx, id)
	if err != nil {
		return RunView{}, err
	}
	v := RunView{Run: run}
	src, err := s.Repo.Source(ctx, run.SourceID)
	if err != nil {
		return v, err
	}
	v.SourceName, v.SourceKind, v.SourceDurationMs = src.Filename, src.Kind, src.DurationMs
	if s.HasLLM != nil {
		if v.AIReady, err = s.HasLLM(ctx); err != nil {
			return v, err
		}
	}
	clips, err := s.Repo.Clips(ctx, id)
	if err != nil {
		return v, err
	}
	if len(clips) > 0 {
		var r struct{ Source struct{ Width, Height int } }
		if err := json.Unmarshal(clips[0].Recipe, &r); err == nil {
			v.SourceWidth, v.SourceHeight = r.Source.Width, r.Source.Height
		}
	}
	if v.Clips, err = s.clipViews(ctx, clips); err != nil {
		return v, err
	}
	if run.Status == domain.RunRendering {
		p, err := s.Repo.ClipProgress(ctx, id)
		if err != nil {
			return v, err
		}
		for i := range v.Clips {
			v.Clips[i].Progress = p[v.Clips[i].ID]
		}
	}
	if v.Progress, v.Stages, err = s.progress(ctx, run, src, clips); err != nil {
		return v, err
	}
	v.Bundle, err = s.bundleView(ctx, run, clips)
	return v, err
}

// RunClips is GET /runs/:id/clips (PRD 6.7).
func (s *Service) RunClips(ctx context.Context, id string) ([]ClipView, error) {
	if _, err := s.ownRun(ctx, id); err != nil {
		return nil, err
	}
	clips, err := s.Repo.Clips(ctx, id)
	if err != nil {
		return nil, err
	}
	return s.clipViews(ctx, clips)
}

func stageOf(key string, p float64, running bool, done, total int) Stage {
	st := Stage{Key: key, Progress: min(max(p, 0), 1), Done: done, Total: total, Status: "waiting"}
	switch {
	case st.Progress >= 1:
		st.Status = "done"
	case running:
		st.Status = "running"
	}
	return st
}

func (s *Service) progress(ctx context.Context, run domain.Run, src domain.Source, clips []domain.Clip) (float64, []Stage, error) {
	rendered := 0
	for _, c := range clips {
		if c.Status == domain.ClipReady || c.Status == domain.ClipFailed {
			rendered++
		}
	}
	render := 0.0
	if len(clips) > 0 {
		render = float64(rendered) / float64(len(clips))
	}
	if run.Status == domain.RunDone || run.Status == domain.RunDoneWarnings {
		stages := []Stage{stageOf("prepare", 1, false, 0, 0), stageOf("transcribe", 1, false, 0, 0), stageOf("analyze", 1, false, 0, 0),
			stageOf("select", 1, false, 0, 0), stageOf("render", 1, false, rendered, len(clips))}
		if src.URL != nil {
			stages = slices.Insert(stages, 0, stageOf("download", 1, false, 0, 0))
		}
		return 1, stages, nil
	}
	got := map[string]float64{}
	chunks := map[int32]float64{}
	working := false // a worker holds one of this run's jobs
	var a domain.Analysis
	if run.AnalysisID != nil {
		jobs, err := s.Repo.StageJobs(ctx, &run.ID, run.AnalysisID, &run.SourceID)
		if err != nil {
			return 0, nil, err
		}
		for _, j := range jobs {
			p := float64(j.Progress)
			working = working || j.Status == domain.JobClaimed || j.Status == domain.JobRunning
			if j.Status == domain.JobSucceeded {
				p = 1
			}
			switch {
			case j.Kind == domain.KindTranscribe && j.ChunkIndex != nil:
				chunks[*j.ChunkIndex] = p
			case j.Kind != domain.KindRender && j.Kind != domain.KindRefit:
				got[j.Kind] = max(got[j.Kind], p)
			}
		}
		if a, err = s.Repo.Analysis(ctx, *run.AnalysisID); err != nil {
			return 0, nil, err
		}
	}
	analyzed := a.Status == domain.AnalysisReady
	stage := func(kind string) float64 {
		if analyzed {
			return 1
		}
		return got[kind]
	}
	trans, transDone, transTotal := 0.0, 0, 0
	if a.Chunks != nil {
		transTotal = int(*a.Chunks)
	}
	switch {
	case analyzed || (a.Chunks != nil && *a.Chunks == 0):
		trans, transDone = 1, transTotal
	case a.Chunks != nil:
		for _, p := range chunks {
			trans += p
			if p >= 1 {
				transDone++
			}
		}
		trans /= float64(*a.Chunks)
	}
	sel := got[domain.KindMoments]
	if len(clips) > 0 {
		sel = 1
	}
	analyze := (stage(domain.KindAlign) + stage(domain.KindVision)) / 2
	p := wPrepare*stage(domain.KindPrepare) + wTranscribe*trans + wAnalyze*analyze + wSelect*sel + wRender*render
	if run.Status == domain.RunRendering {
		p = max(p, 1-wRender+wRender*render)
	}
	download := 1.0
	if src.StorageKey == nil {
		download = min(got[domain.KindDownload], 0.99)
	}
	preparing := run.Status == domain.RunPreparing || run.Status == domain.RunQueued
	stages := []Stage{
		stageOf("prepare", stage(domain.KindPrepare), preparing && download == 1, 0, 0),
		stageOf("transcribe", trans, run.Status == domain.RunTranscribing, transDone, transTotal),
		stageOf("analyze", analyze, run.Status == domain.RunAnalyzing || (run.Status == domain.RunTranscribing && analyze > 0), 0, 0),
		stageOf("select", sel, run.Status == domain.RunSelecting, 0, 0),
		stageOf("render", render, run.Status == domain.RunRendering, rendered, len(clips)),
	}
	if src.URL != nil {
		stages = slices.Insert(stages, 0, stageOf("download", download, preparing, 0, 0))
		p = wDownload*download + (1-wDownload)*p
	}
	if !working {
		for i := range stages {
			if stages[i].Status == "running" {
				stages[i].Status = "queued"
			}
		}
	}
	return min(p, 0.99), stages, nil
}

// CancelRun stops a run (PRD 6.5): queued jobs end now, running ones are told
// to stop at their next heartbeat. A finished analysis is kept for reuse; an
// unfinished one is canceled only if no other run waits on it.
func (s *Service) CancelRun(ctx context.Context, id string) (domain.Run, error) {
	if _, err := s.ownRun(ctx, id); err != nil {
		return domain.Run{}, err
	}
	var out domain.Run
	err := s.Tx.Do(ctx, func(ctx context.Context) error {
		run, err := s.Repo.LockRun(ctx, id)
		if err != nil {
			return err
		}
		if domain.Terminal(run.Status) {
			return domain.ErrRunFinished
		}
		if run.Status == domain.RunCanceling {
			out = run
			return nil
		}
		if _, _, err := s.Repo.CancelJobs(ctx, &run.ID, nil); err != nil {
			return err
		}
		if run.AnalysisID != nil {
			a, err := s.Repo.LockAnalysis(ctx, *run.AnalysisID)
			if err != nil {
				return err
			}
			others, err := s.Repo.ActiveRunIDs(ctx, &a.ID, nil)
			if err != nil {
				return err
			}
			if a.Status == domain.AnalysisRunning && len(others) <= 1 {
				a.Status = domain.AnalysisCanceled
				if err := s.Repo.UpdateAnalysis(ctx, a); err != nil {
					return err
				}
				if _, _, err := s.Repo.CancelJobs(ctx, nil, &a.ID); err != nil {
					return err
				}
			}
		}
		run.Status = domain.RunCanceling
		if err := s.Repo.UpdateRun(ctx, run); err != nil {
			return err
		}
		if err := s.settleCancel(ctx, run); err != nil {
			return err
		}
		out, err = s.Repo.Run(ctx, id)
		return err
	})
	if err == nil {
		s.Audit.Record(ctx, "run.cancel", "clip_run", id, nil, map[string]any{"status": out.Status})
	}
	return out, err
}

// CreateWorker returns the worker and its token, shown once (decision M5 A3).
func (s *Service) CreateWorker(ctx context.Context, name string, shared bool) (domain.Worker, string, error) {
	p := kernel.PrincipalFrom(ctx)
	if shared && p.RoleID != setupdomain.SuperAdminRoleID {
		return domain.Worker{}, "", domain.ErrSharedWorker
	}
	tenant := kernel.TenantFrom(ctx)
	w := domain.Worker{ID: kernel.NewID(), Name: name, Shared: shared}
	if !shared {
		w.TenantID = &tenant
	}
	token := "ncw_" + s.Token(32)
	w.TokenHash = HashToken(token)
	w, err := s.Repo.CreateWorker(ctx, w, p.ID)
	if err != nil {
		return w, "", err
	}
	s.Audit.Record(ctx, "worker.create", "worker", w.ID, nil, map[string]any{"name": name, "shared": shared})
	return w, token, nil
}

func (s *Service) Workers(ctx context.Context) ([]domain.Worker, error) {
	return s.Repo.Workers(ctx, kernel.TenantFrom(ctx))
}

// DeleteWorker revokes the token; a held job goes back to the queue.
func (s *Service) DeleteWorker(ctx context.Context, id string) error {
	w, err := s.Repo.DeleteWorker(ctx, id, kernel.TenantFrom(ctx))
	if errors.Is(err, kernel.ErrNotFound) {
		return domain.ErrWorkerNotFound
	} else if err != nil {
		return err
	}
	if w.JobID != nil && w.JobTenantID != nil {
		err = s.Tx.Do(kernel.WithTenant(ctx, *w.JobTenantID), func(ctx context.Context) error {
			j, err := s.Repo.LockJob(ctx, *w.JobID)
			if err != nil || !j.Live() {
				return err
			}
			return s.Repo.RequeueJob(ctx, j.ID, 0, true, nil, nil)
		})
	}
	s.Audit.Record(ctx, "worker.delete", "worker", id, map[string]any{"name": w.Name}, nil)
	return err
}

func (s *Service) Jobs(ctx context.Context, f domain.JobFilter, limit, offset int32) ([]domain.Job, int64, error) {
	return s.Repo.Jobs(ctx, f, limit, offset)
}

// RetryJob queues a FAILED or CANCELED job again from attempt zero and
// reopens what was waiting on it.
func (s *Service) RetryJob(ctx context.Context, id string) error {
	err := s.Tx.Do(ctx, func(ctx context.Context) error {
		j, err := s.Repo.LockJob(ctx, id)
		if errors.Is(err, kernel.ErrNotFound) {
			return domain.ErrJobNotFound
		} else if err != nil {
			return err
		}
		if j.Status != domain.JobFailed && j.Status != domain.JobCanceled {
			return domain.ErrJobState
		}
		if err := s.Repo.ResetJob(ctx, id); err != nil {
			return domain.ErrJobState.WithDetail(err.Error())
		}
		switch j.Kind {
		case domain.KindPing:
			return nil
		case domain.KindWrite:
			return s.Repo.PendClipTexts(ctx, *j.RunID, textClips(j))
		case domain.KindDownload:
			return s.Repo.SetSourceStatus(ctx, *j.SourceID, sourceDownloading, nil)
		case domain.KindMoments, domain.KindRender, domain.KindRefit:
			run, err := s.Repo.LockRun(ctx, *j.RunID)
			if err != nil {
				return err
			}
			if j.Kind != domain.KindMoments {
				clip, err := s.Repo.Clip(ctx, *j.ClipID)
				if err != nil {
					return err
				}
				clip.Status, clip.Error = domain.ClipPending, nil
				if err := s.Repo.UpdateClip(ctx, clip); err != nil {
					return err
				}
				run.Status = domain.RunRendering
			} else {
				run.Status = domain.RunSelecting
			}
			run.Error, run.FinishedAt = nil, nil
			return s.Repo.UpdateRun(ctx, run)
		default:
			a, err := s.analysisFor(ctx, j)
			if err != nil {
				return err
			}
			a.Status, a.Error = domain.AnalysisRunning, nil
			return s.Repo.UpdateAnalysis(ctx, a)
		}
	})
	if err == nil {
		s.Audit.Record(ctx, "job.retry", "job", id, nil, nil)
	}
	return err
}

// CancelJob stops one job; what needed it fails.
func (s *Service) CancelJob(ctx context.Context, id string) error {
	err := s.Tx.Do(ctx, func(ctx context.Context) error {
		j, err := s.Repo.LockJob(ctx, id)
		if errors.Is(err, kernel.ErrNotFound) {
			return domain.ErrJobNotFound
		} else if err != nil {
			return err
		}
		switch {
		case j.Status == domain.JobQueued:
			if err := s.Repo.FinishJob(ctx, j.ID, domain.JobCanceled, nil, nil, nil); err != nil {
				return err
			}
			return s.dependentsFailed(ctx, j, "CANCELED", "canceled by an administrator")
		case j.Live():
			return s.Repo.RequestCancel(ctx, j.ID)
		}
		return domain.ErrJobState
	})
	if err == nil {
		s.Audit.Record(ctx, "job.cancel", "job", id, nil, nil)
	}
	return err
}

// QueueHealth feeds /metrics and the system status alarms (PRD 6.5 Kapasitas).
type QueueHealth struct {
	Jobs           map[string]map[string]int64 `json:"jobs"` // kind -> status -> count
	OldestQueuedAt *time.Time                  `json:"oldestQueuedAt"`
	OnlineWorkers  int64                       `json:"onlineWorkers"`
	Alarms         []string                    `json:"alarms"`
}

const waitAlarm = 30 * time.Minute

func (s *Service) Health(ctx context.Context) (QueueHealth, error) {
	h := QueueHealth{Jobs: map[string]map[string]int64{}, Alarms: []string{}}
	var err error
	if h.OnlineWorkers, err = s.Repo.OnlineWorkers(ctx); err != nil {
		return h, err
	}
	tenants, err := s.Repo.Tenants(ctx)
	if err != nil {
		return h, err
	}
	for _, t := range tenants {
		jobs, oldest, err := s.Repo.QueueStats(kernel.WithTenant(ctx, t))
		if err != nil {
			return h, err
		}
		for k, m := range jobs {
			if h.Jobs[k] == nil {
				h.Jobs[k] = map[string]int64{}
			}
			for st, n := range m {
				h.Jobs[k][st] += n
			}
		}
		if oldest != nil && (h.OldestQueuedAt == nil || oldest.Before(*h.OldestQueuedAt)) {
			h.OldestQueuedAt = oldest
		}
	}
	if h.OldestQueuedAt != nil && time.Since(*h.OldestQueuedAt) > waitAlarm {
		h.Alarms = append(h.Alarms, "QUEUE_WAITING")
	}
	if h.OnlineWorkers == 0 {
		h.Alarms = append(h.Alarms, "NO_WORKER_ONLINE")
	}
	return h, nil
}
