// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2026 Rekanara

package application

import (
	"context"
	"errors"
	"time"

	"github.com/rekanara/nara-clipper/be/internal/jobs/domain"
	"github.com/rekanara/nara-clipper/be/internal/kernel"
	setupdomain "github.com/rekanara/nara-clipper/be/internal/setup/domain"
)

// CreateRun starts one clip run per idempotency key and owner (PRD 6.5): a
// double click or a resend returns the run made the first time.
func (s *Service) CreateRun(ctx context.Context, sourceID, key string, st domain.Settings) (domain.Run, bool, error) {
	if len(key) < 8 || len(key) > 100 {
		return domain.Run{}, false, domain.ErrIdempotencyKey
	}
	me := kernel.PrincipalFrom(ctx).ID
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
			ID: kernel.NewID(), OwnerID: me, SourceID: src.ID, IdempotencyKey: key, Settings: st, Status: domain.RunQueued,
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

func (s *Service) Runs(ctx context.Context, limit, offset int32) ([]domain.Run, int64, error) {
	return s.Repo.Runs(ctx, kernel.PrincipalFrom(ctx).ID, limit, offset)
}

// ClipView is a clip with signed download links once rendered.
type ClipView struct {
	domain.Clip
	VideoURL *string `json:"videoUrl"`
	SrtURL   *string `json:"srtUrl"`
}

type RunView struct {
	domain.Run
	Progress float64    `json:"progress"`
	Clips    []ClipView `json:"clips"`
}

// Stage weights for run progress (plan M5 §6.1).
const (
	wPrepare    = 0.15
	wTranscribe = 0.45
	wAnalyze    = 0.10
	wSelect     = 0.05
	wRender     = 0.25
)

func (s *Service) Run(ctx context.Context, id string) (RunView, error) {
	run, err := s.ownRun(ctx, id)
	if err != nil {
		return RunView{}, err
	}
	v := RunView{Run: run, Clips: []ClipView{}}
	clips, err := s.Repo.Clips(ctx, id)
	if err != nil {
		return v, err
	}
	for _, c := range clips {
		cv := ClipView{Clip: c}
		if s.Store != nil && c.Status == domain.ClipReady && c.VideoKey != nil && c.SrtKey != nil {
			video, err1 := s.Store.GetURL(ctx, *c.VideoKey, time.Hour)
			srt, err2 := s.Store.GetURL(ctx, *c.SrtKey, time.Hour)
			if err := errors.Join(err1, err2); err != nil {
				return v, err
			}
			cv.VideoURL, cv.SrtURL = &video, &srt
		}
		v.Clips = append(v.Clips, cv)
	}
	v.Progress, err = s.progress(ctx, run, clips)
	return v, err
}

func (s *Service) progress(ctx context.Context, run domain.Run, clips []domain.Clip) (float64, error) {
	if run.Status == domain.RunDone || run.Status == domain.RunDoneWarnings {
		return 1, nil
	}
	if run.AnalysisID == nil {
		return 0, nil
	}
	jobs, err := s.Repo.StageJobs(ctx, &run.ID, run.AnalysisID)
	if err != nil {
		return 0, err
	}
	got := map[string]float64{}
	chunks := map[int32]float64{}
	for _, j := range jobs {
		p := float64(j.Progress)
		if j.Status == domain.JobSucceeded {
			p = 1
		}
		switch {
		case j.Kind == domain.KindTranscribe && j.ChunkIndex != nil:
			chunks[*j.ChunkIndex] = p
		case j.Kind != domain.KindRender:
			got[j.Kind] = max(got[j.Kind], p)
		}
	}
	a, err := s.Repo.LockAnalysis(ctx, *run.AnalysisID)
	if err != nil {
		return 0, err
	}
	analyzed := a.Status == domain.AnalysisReady
	stage := func(kind string) float64 {
		if analyzed {
			return 1
		}
		return got[kind]
	}
	trans := 0.0
	switch {
	case analyzed || (a.Chunks != nil && *a.Chunks == 0):
		trans = 1
	case a.Chunks != nil:
		for _, p := range chunks {
			trans += p
		}
		trans /= float64(*a.Chunks)
	}
	render := 0.0
	for _, c := range clips {
		if c.Status == domain.ClipReady || c.Status == domain.ClipFailed {
			render++
		}
	}
	if len(clips) > 0 {
		render /= float64(len(clips))
	}
	p := wPrepare*stage(domain.KindPrepare) + wTranscribe*trans + wAnalyze*(stage(domain.KindAlign)+stage(domain.KindVision))/2 +
		wSelect*got[domain.KindMoments] + wRender*render
	if run.Status == domain.RunRendering {
		p = max(p, 1-wRender+wRender*render)
	}
	return min(p, 0.99), nil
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
		case domain.KindDownload:
			return s.Repo.SetSourceStatus(ctx, *j.SourceID, sourceDownloading, nil)
		case domain.KindMoments, domain.KindRender:
			run, err := s.Repo.LockRun(ctx, *j.RunID)
			if err != nil {
				return err
			}
			if j.Kind == domain.KindRender {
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
