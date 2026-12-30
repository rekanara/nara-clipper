// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2026 Rekanara Digital Labs

// Package application runs the worker queue and the clip-run pipeline.
package application

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"regexp"
	"strings"
	"time"

	"github.com/rekanara/nara-clipper/be/internal/jobs/domain"
	"github.com/rekanara/nara-clipper/be/internal/kernel"
)

// ReapLockKey keeps the lease reaper and run admission tick to one instance.
const ReapLockKey = 0x6e617261_0003 // "nara" 3

// urlTTL follows PRD 6.7 (worker downloads 60 min). Inputs are fetched right
// after claim and upload URLs are minted on demand (POST /jobs/:id/uploads)
// once the stage is done, so a long render never holds an expired URL.
const urlTTL = time.Hour

type Service struct {
	Repo   domain.Repository
	Tx     kernel.Tx
	Store  domain.Storage // nil: storage not configured, claims answer 503
	Audit  kernel.Auditor
	Limits func(ctx context.Context) domain.Limits
	// LLM resolves the workspace model chain with decrypted keys, in the
	// order to try (decision D50); empty = heuristics.
	LLM func(ctx context.Context) ([]domain.LLM, error)
	// HasLLM tells whether that chain has a model, without using its turn.
	HasLLM func(ctx context.Context) (bool, error)
	// Ping resolves the connection a llm.ping job checks; PingDone stores
	// the result on it (ai module).
	Ping     func(ctx context.Context, connectionID string) (domain.LLM, error)
	PingDone func(ctx context.Context, connectionID string, r domain.PingResult) error
	// ValidateRecipe checks a recipe against the JSON Schema.
	ValidateRecipe func(raw []byte) error
	// Token returns a random URL-safe string of n bytes.
	Token func(n int) string
}

// HashToken is how worker tokens are stored.
func HashToken(tok string) string {
	h := sha256.Sum256([]byte(tok))
	return hex.EncodeToString(h[:])
}

// Authenticate resolves a worker token; user JWTs never match (invariant 7).
func (s *Service) Authenticate(ctx context.Context, token string) (domain.Worker, error) {
	if !strings.HasPrefix(token, "ncw_") {
		return domain.Worker{}, domain.ErrWorkerUnauthorized
	}
	w, err := s.Repo.WorkerByToken(ctx, HashToken(token))
	if errors.Is(err, kernel.ErrNotFound) {
		return w, domain.ErrWorkerUnauthorized
	}
	return w, err
}

func (s *Service) Register(ctx context.Context, w domain.Worker, c domain.Capabilities) error {
	if err := c.Check(); err != nil {
		return err
	}
	raw, _ := json.Marshal(c)
	if err := s.Repo.RegisterWorker(ctx, w.ID, raw, c.EngineVersion); err != nil {
		return err
	}
	if w.JobID == nil || w.JobTenantID == nil {
		return nil
	}
	// A worker registers once per process start, so a job it still holds belongs to a
	// process that is gone: hand it back now instead of after the lease (~100 s).
	return s.Tx.Do(kernel.WithTenant(ctx, *w.JobTenantID), func(ctx context.Context) error {
		j, err := s.Repo.LockJob(ctx, *w.JobID)
		if errors.Is(err, kernel.ErrNotFound) {
			return nil
		} else if err != nil {
			return err
		}
		if !j.Live() || j.WorkerID == nil || *j.WorkerID != w.ID {
			return nil
		}
		slog.WarnContext(ctx, "worker restarted, job released", "job_id", j.ID, "kind", j.Kind, "run_id", deref(j.RunID), "worker_id", w.ID)
		return s.abandon(ctx, j, "worker restarted", 0)
	})
}

// abandon takes a live job from a worker that is gone: canceled if asked, failed after
// the last attempt, otherwise queued again after delay.
func (s *Service) abandon(ctx context.Context, j domain.Job, msg string, delay time.Duration) error {
	if err := s.Repo.ClearWorkerJob(ctx, j.ID); err != nil {
		return err
	}
	switch {
	case j.CancelRequested:
		return s.canceled(ctx, j)
	case j.Attempts >= j.MaxAttempts:
		return s.finishFailed(ctx, j, "E_LEASE_EXPIRED", msg)
	}
	code := "E_LEASE_EXPIRED"
	return s.Repo.RequeueJob(ctx, j.ID, delay, false, &code, &msg)
}

// Claimed is the payload a worker gets (PRD 6.2, plan M5 §6.1).
type Claimed struct {
	ID         string            `json:"id"`
	Kind       string            `json:"kind"`
	LeaseUntil time.Time         `json:"lease_until"`
	RunID      *string           `json:"run_id"`
	Inputs     map[string]string `json:"inputs"`
	Params     any               `json:"params"`
}

func (s *Service) tenants(ctx context.Context, w domain.Worker) ([]string, error) {
	if w.TenantID != nil {
		return []string{*w.TenantID}, nil
	}
	return s.Repo.Tenants(ctx)
}

// Claim leases one matching job, trying each workspace the worker may serve
// in its own tenant transaction (decision M5 A4). nil = nothing to do.
func (s *Service) Claim(ctx context.Context, w domain.Worker) (*Claimed, error) {
	if s.Store == nil {
		return nil, kernel.ErrStorageUnavailable
	}
	if err := s.Repo.TouchWorker(ctx, w.ID); err != nil {
		return nil, err
	}
	if w.JobID != nil && w.JobTenantID != nil {
		j, err := s.Repo.Job(kernel.WithTenant(ctx, *w.JobTenantID), *w.JobID)
		if err == nil && j.Live() && j.WorkerID != nil && *j.WorkerID == w.ID {
			return nil, domain.ErrWorkerBusy
		}
	}
	var caps domain.Capabilities
	_ = json.Unmarshal(w.Capabilities, &caps)
	if len(caps.Kinds) == 0 {
		return nil, domain.ErrWorkerVersion.WithDetail("register first")
	}
	tenants, err := s.tenants(ctx, w)
	if err != nil {
		return nil, err
	}
	// ponytail: tries workspaces in id order; rotate the start if one workspace starves others in Phase 2.
	for _, t := range tenants {
		tctx := kernel.WithTenant(ctx, t)
		var out *Claimed
		var buildErr error
		var job domain.Job
		err := s.Tx.Do(tctx, func(ctx context.Context) error {
			j, err := s.Repo.Claim(ctx, w.ID, caps.Kinds)
			if errors.Is(err, kernel.ErrNotFound) {
				return nil
			} else if err != nil {
				return err
			}
			job = j
			if err := s.Repo.SetWorkerJob(ctx, w.ID, &j.ID, &t); err != nil {
				return err
			}
			out, buildErr = s.payload(ctx, j)
			return nil
		})
		if err != nil {
			return nil, err
		}
		if buildErr != nil { // a job whose inputs are gone can never run
			slog.ErrorContext(ctx, "job payload failed", "job_id", job.ID, "kind", job.Kind, "err", buildErr)
			_ = s.Tx.Do(tctx, func(ctx context.Context) error {
				if err := s.Repo.ClearWorkerJob(ctx, job.ID); err != nil {
					return err
				}
				return s.finishFailed(ctx, job, "INTERNAL", buildErr.Error())
			})
			return nil, nil
		}
		if out != nil {
			slog.InfoContext(ctx, "job claimed", "job_id", out.ID, "kind", out.Kind, "run_id", deref(out.RunID), "worker_id", w.ID, "attempt", job.Attempts)
			return out, nil
		}
	}
	return nil, nil
}

func analysisKey(tenant, id, name string) string {
	return "analysis/private/" + tenant + "/" + id + "/" + name
}

func renderKey(tenant, runID, clipID, name string) string {
	return "renders/private/" + tenant + "/" + runID + "/" + clipID + "/" + name
}

func sourceKey(tenant, id string) string { return "sources/private/" + tenant + "/" + id + ".mp4" }

func chunkName(prefix string, i int, ext string) string {
	return fmt.Sprintf("%s-%03d.%s", prefix, i, ext)
}

func (s *Service) get(ctx context.Context, inputs map[string]string, name, key string) error {
	u, err := s.Store.GetURL(ctx, key, "", urlTTL)
	inputs[name] = u
	return err
}

func (s *Service) payload(ctx context.Context, j domain.Job) (*Claimed, error) {
	t := kernel.TenantFrom(ctx)
	c := &Claimed{ID: j.ID, Kind: j.Kind, LeaseUntil: *j.LeaseUntil, RunID: j.RunID, Inputs: map[string]string{}, Params: j.Params}
	analysis := func(names ...string) (domain.Analysis, error) {
		a, err := s.Repo.LockAnalysis(ctx, *j.AnalysisID)
		if err != nil {
			return a, err
		}
		for _, n := range names {
			if err := s.get(ctx, c.Inputs, n, analysisKey(t, a.ID, n)); err != nil {
				return a, err
			}
		}
		return a, nil
	}
	switch j.Kind {
	case domain.KindDownload:
		src, err := s.Repo.Source(ctx, *j.SourceID)
		if err != nil || src.URL == nil {
			return nil, fmt.Errorf("source: %w", err)
		}
		lim := s.Limits(ctx)
		c.Params = map[string]any{"url": *src.URL, "max_duration_s": lim.URLMaxSeconds, "max_bytes": lim.URLMaxBytes}
	case domain.KindPrepare:
		a, err := analysis()
		if err != nil {
			return nil, err
		}
		src, err := s.Repo.Source(ctx, a.SourceID)
		if err != nil || src.StorageKey == nil {
			return nil, fmt.Errorf("source: %w", err)
		}
		if err := s.get(ctx, c.Inputs, "source", *src.StorageKey); err != nil {
			return nil, err
		}
	case domain.KindTranscribe:
		i := int(*j.ChunkIndex)
		a, err := analysis(chunkName("audio", i, "npy"))
		if err != nil {
			return nil, err
		}
		var spans [][2]int64
		_ = json.Unmarshal(a.Spans, &spans)
		p := map[string]any{"index": i, "language": nil, "model": nil}
		if i < len(spans) {
			p["span"] = spans[i]
		}
		c.Params = p
	case domain.KindVision:
		if _, err := analysis("work.mp4", "media.json"); err != nil {
			return nil, err
		}
	case domain.KindAlign:
		a, err := analysis("chunks.json", "media.json")
		if err != nil {
			return nil, err
		}
		for i := 0; a.Chunks != nil && i < int(*a.Chunks); i++ {
			n := chunkName("segments", i, "json")
			if err := s.get(ctx, c.Inputs, n, analysisKey(t, a.ID, n)); err != nil {
				return nil, err
			}
		}
		model, err := s.Repo.TranscribeModel(ctx, a.ID) // the transcript names the model that really ran
		if err != nil {
			return nil, err
		}
		c.Params = map[string]any{"model": model}
	case domain.KindMoments:
		run, err := s.Repo.Run(ctx, *j.RunID)
		if err != nil {
			return nil, err
		}
		j.AnalysisID = run.AnalysisID
		// work.mp4: the active speaker model reads the clip ranges (plan M8 A1).
		if _, err := analysis("media.json", "transcript.json", "signals.json", "scenes.json", "faces.json", "work.mp4"); err != nil {
			return nil, err
		}
		st := run.Settings
		cands, err := s.candidates(ctx, run)
		if err != nil {
			return nil, err
		}
		// With the parent's moments kept there is no model call (decision M6 A7),
		// so the chain is not built and the round robin does not move.
		var llm []domain.LLM
		if cands == nil && s.LLM != nil && s.Limits(ctx).LLMMoments {
			if llm, err = s.LLM(ctx); err != nil {
				return nil, err
			}
		}
		params := map[string]any{"clips": st.Clips, "min_ms": st.MinMs, "max_ms": st.MaxMs, "aspect": st.Aspect, "style": st.Style, "layout": st.Layout, "language": st.Language,
			"llms": llm, "candidates": cands}
		if needs(j) == domain.CapHook {
			params["tighten"], params["hook"] = st.Tighten, st.Hook
		}
		c.Params = params
	case domain.KindRender:
		clip, err := s.Repo.Clip(ctx, *j.ClipID)
		if err != nil {
			return nil, err
		}
		if jobVersion(j) != clip.Version {
			return nil, errStale
		}
		run, err := s.Repo.Run(ctx, clip.RunID)
		if err != nil {
			return nil, err
		}
		j.AnalysisID = run.AnalysisID
		if _, err := analysis("work.mp4"); err != nil {
			return nil, err
		}
		for _, id := range watermarkAssets(clip.Recipe) {
			w, err := s.Repo.Watermark(ctx, id)
			if errors.Is(err, kernel.ErrNotFound) {
				continue // the engine renders without it and warns
			} else if err != nil {
				return nil, err
			}
			if err := s.get(ctx, c.Inputs, "watermark-"+id, w.Key); err != nil {
				return nil, err
			}
		}
		clip.Status = domain.ClipRendering
		if err := s.Repo.UpdateClip(ctx, clip); err != nil {
			return nil, err
		}
		c.Params = map[string]any{"recipe": clip.Recipe, "encoder": nil, "version": clip.Version}
	case domain.KindRefit:
		clip, err := s.Repo.Clip(ctx, *j.ClipID)
		if err != nil {
			return nil, err
		}
		run, err := s.Repo.Run(ctx, clip.RunID)
		if err != nil {
			return nil, err
		}
		j.AnalysisID = run.AnalysisID
		if err := s.refitPayload(ctx, j, c, analysis); err != nil {
			return nil, err
		}
	case domain.KindBundle:
		if err := s.bundlePayload(ctx, j, c); err != nil {
			return nil, err
		}
	case domain.KindWrite:
		if err := s.textPayload(ctx, j, c); err != nil {
			return nil, err
		}
	case domain.KindPing:
		spec, err := s.Ping(ctx, pingConnection(j))
		if err != nil {
			return nil, err
		}
		c.Params = map[string]any{"llm": spec}
	default:
		return nil, fmt.Errorf("unknown kind %s", j.Kind)
	}
	return c, nil
}

// held loads the job a worker holds in its tenant, locked; ErrLeaseLost otherwise.
func (s *Service) held(ctx context.Context, w domain.Worker, jobID string) (domain.Job, error) {
	j, err := s.Repo.LockJob(ctx, jobID)
	if errors.Is(err, kernel.ErrNotFound) || (err == nil && (!j.Live() || j.WorkerID == nil || *j.WorkerID != w.ID)) {
		return j, domain.ErrLeaseLost
	}
	return j, err
}

// inTenant runs fn in the tenant of the job the worker holds.
func (s *Service) inTenant(ctx context.Context, w domain.Worker, jobID string, fn func(ctx context.Context) error) error {
	if w.JobID == nil || *w.JobID != jobID || w.JobTenantID == nil {
		return domain.ErrLeaseLost
	}
	return s.Tx.Do(kernel.WithTenant(ctx, *w.JobTenantID), fn)
}

// Beat extends the lease; cancel=true tells the worker to stop (PRD 6.5).
func (s *Service) Beat(ctx context.Context, w domain.Worker, jobID string, progress float32) (time.Time, bool, error) {
	var until time.Time
	var cancel bool
	err := s.inTenant(ctx, w, jobID, func(ctx context.Context) error {
		var err error
		until, cancel, err = s.Repo.Heartbeat(ctx, jobID, w.ID, min(max(progress, 0), 1))
		if errors.Is(err, kernel.ErrNotFound) {
			return domain.ErrLeaseLost
		}
		return err
	})
	if err == nil {
		err = s.Repo.TouchWorker(ctx, w.ID)
	}
	return until, cancel, err
}

var fileName = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{0,63}$`)

// outputKey maps an output file of a job to its storage key; "" = not allowed.
func outputKey(t string, j domain.Job, run *domain.Run, name string) string {
	if !fileName.MatchString(name) || strings.Contains(name, "..") {
		return ""
	}
	switch j.Kind {
	case domain.KindDownload:
		if name == "source" {
			return sourceKey(t, *j.SourceID)
		}
	case domain.KindPrepare, domain.KindTranscribe, domain.KindVision, domain.KindAlign:
		return analysisKey(t, *j.AnalysisID, name)
	case domain.KindRender:
		if name == "clip.mp4" || name == "clip.srt" {
			return renderKey(t, run.ID, *j.ClipID, renderName(name, jobVersion(j)))
		}
	case domain.KindBundle:
		if h := jobHash(j); name == "bundle.zip" && h != "" {
			return bundleKey(t, *j.RunID, h)
		}
	}
	return ""
}

func (s *Service) renderRun(ctx context.Context, j domain.Job) (*domain.Run, error) {
	if j.Kind != domain.KindRender {
		return nil, nil
	}
	c, err := s.Repo.Clip(ctx, *j.ClipID)
	if err != nil {
		return nil, err
	}
	r, err := s.Repo.Run(ctx, c.RunID)
	return &r, err
}

// UploadURLs signs PUT URLs for a job's output files.
func (s *Service) UploadURLs(ctx context.Context, w domain.Worker, jobID string, names []string) (map[string]string, error) {
	if s.Store == nil {
		return nil, kernel.ErrStorageUnavailable
	}
	out := map[string]string{}
	err := s.inTenant(ctx, w, jobID, func(ctx context.Context) error {
		j, err := s.held(ctx, w, jobID)
		if err != nil {
			return err
		}
		run, err := s.renderRun(ctx, j)
		if err != nil {
			return err
		}
		for _, n := range names {
			key := outputKey(kernel.TenantFrom(ctx), j, run, n)
			if key == "" {
				return domain.ErrJobOutput.WithDetail("file not allowed for " + j.Kind + ": " + n)
			}
			if out[n], err = s.Store.PutURL(ctx, key, urlTTL); err != nil {
				return err
			}
		}
		return nil
	})
	return out, err
}

// Complete records a job's result and moves its run forward. A job whose run
// was canceled, or whose lease moved on, is discarded (PRD 6.5).
func (s *Service) Complete(ctx context.Context, w domain.Worker, jobID string, result json.RawMessage) error {
	if s.Store == nil {
		return kernel.ErrStorageUnavailable
	}
	discarded := false
	err := s.inTenant(ctx, w, jobID, func(ctx context.Context) error {
		j, err := s.held(ctx, w, jobID)
		if err != nil {
			return err
		}
		if err := s.Repo.ClearWorkerJob(ctx, j.ID); err != nil {
			return err
		}
		if j.CancelRequested {
			discarded = true
			return s.canceled(ctx, j)
		}
		if err := s.apply(ctx, j, result); err != nil {
			return err
		}
		slog.InfoContext(ctx, "job succeeded", "job_id", j.ID, "kind", j.Kind, "run_id", deref(j.RunID), "worker_id", w.ID)
		return nil
	})
	if err == nil && discarded {
		return domain.ErrLeaseLost
	}
	return err
}

// Failure is what a worker reports when a job cannot finish.
type Failure struct {
	Code      string `json:"code" validate:"required,max=60"`
	Message   string `json:"message" validate:"max=2000"`
	Released  bool   `json:"released"`
	Retryable *bool  `json:"retryable"`
}

func (s *Service) Fail(ctx context.Context, w domain.Worker, jobID string, f Failure) error {
	return s.inTenant(ctx, w, jobID, func(ctx context.Context) error {
		j, err := s.held(ctx, w, jobID)
		if err != nil {
			return err
		}
		if err := s.Repo.ClearWorkerJob(ctx, j.ID); err != nil {
			return err
		}
		slog.WarnContext(ctx, "job failed", "job_id", j.ID, "kind", j.Kind, "run_id", deref(j.RunID), "worker_id", w.ID, "code", f.Code, "released", f.Released)
		switch {
		case f.Code == "CANCELED" || j.CancelRequested:
			return s.canceled(ctx, j)
		case f.Released: // SIGTERM: back to the queue, the attempt does not count
			return s.Repo.RequeueJob(ctx, j.ID, 0, true, nil, nil)
		case domain.Fatal(f.Code) || (f.Retryable != nil && !*f.Retryable) || j.Attempts >= j.MaxAttempts:
			return s.finishFailed(ctx, j, f.Code, f.Message)
		default:
			return s.Repo.RequeueJob(ctx, j.ID, domain.Retry(j.Attempts), false, &f.Code, &f.Message)
		}
	})
}

// Loop reaps leases, admits runs and drains the outbox until ctx ends.
func (s *Service) Loop(ctx context.Context, every time.Duration, lock func(ctx context.Context, key int64, fn func(ctx context.Context) error) (bool, error)) {
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			if _, err := lock(ctx, ReapLockKey, s.Tick); err != nil {
				slog.ErrorContext(ctx, "queue tick failed", "err", err)
			}
		}
	}
}

// Tick is one pass: expired leases, offline workers, admission, outbox.
func (s *Service) Tick(ctx context.Context) error {
	stale, err := s.Repo.MarkStaleWorkers(ctx, domain.OfflineAfter)
	if err != nil {
		return err
	}
	tenants, err := s.Repo.Tenants(ctx)
	if err != nil {
		return err
	}
	for _, t := range tenants {
		tctx := kernel.WithTenant(ctx, t)
		err := s.Tx.Do(tctx, func(ctx context.Context) error {
			for _, w := range stale {
				if w.TenantID == nil || *w.TenantID == t {
					slog.WarnContext(ctx, "worker offline", "worker_id", w.ID, "name", w.Name)
					if err := s.Repo.Emit(ctx, "worker.offline", map[string]any{"workerId": w.ID, "name": w.Name}); err != nil {
						return err
					}
				}
			}
			jobs, err := s.Repo.ExpiredLeases(ctx)
			if err != nil {
				return err
			}
			for _, j := range jobs {
				slog.WarnContext(ctx, "job lease expired", "job_id", j.ID, "kind", j.Kind, "run_id", deref(j.RunID), "worker_id", deref(j.WorkerID))
				if err := s.abandon(ctx, j, "worker stopped reporting", domain.Retry(j.Attempts)); err != nil {
					return err
				}
			}
			if err := s.admit(ctx); err != nil {
				return err
			}
			if err := s.sweepBundles(ctx); err != nil {
				return err
			}
			n, err := s.Repo.PendingEvents(ctx)
			if n > 0 {
				slog.DebugContext(ctx, "outbox dispatched", "events", n)
			}
			return err
		})
		if err != nil {
			return err
		}
	}
	return nil
}

func deref(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}

// EnqueuePing queues a connection test (decision D50). No dedup key: each
// request is its own check.
func (s *Service) EnqueuePing(ctx context.Context, connectionID string) error {
	_, err := s.Repo.Enqueue(ctx, domain.NewJob{Kind: domain.KindPing, Params: map[string]any{"connection_id": connectionID}, Priority: 10})
	return err
}

func pingConnection(j domain.Job) string {
	var p struct {
		ConnectionID string `json:"connection_id"`
	}
	_ = json.Unmarshal(j.Params, &p)
	return p.ConnectionID
}

// pinged hands a test result to the ai module.
func (s *Service) pinged(ctx context.Context, j domain.Job, r domain.PingResult) error {
	if s.PingDone == nil {
		return nil
	}
	return s.PingDone(ctx, pingConnection(j), r)
}
