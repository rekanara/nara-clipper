// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2026 Rekanara Digital Labs

package application

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/rekanara/nara-clipper/be/internal/jobs/domain"
	"github.com/rekanara/nara-clipper/be/internal/kernel"
)

// Orchestration (PRD 6.5 "Proses sebagai satu kesatuan"). Every function here
// runs inside the caller's tenant transaction. The analysis row lock
// serializes stage completions, so the next stage is enqueued exactly once.

func stageKey(a, stage string) string { return "a:" + a + ":" + stage }

func transcribeKey(a string, i int) string { return stageKey(a, fmt.Sprintf("transcribe:%03d", i)) }

const admitLockKey = 0x6e617261_0004 // "nara" 4

// Source statuses written by the pipeline (source module owns the rest).
const (
	sourceDownloading = "DOWNLOADING"
	sourceReady       = "READY"
	sourceAnalyzed    = "ANALYZED"
	sourceFailed      = "FAILED"
	sourceArchived    = "ARCHIVED"
)

// EnqueueDownload queues the yt-dlp download of a link source (decision M5 A8).
func (s *Service) EnqueueDownload(ctx context.Context, sourceID string) error {
	_, err := s.Repo.Enqueue(ctx, domain.NewJob{Kind: domain.KindDownload, SourceID: &sourceID, DedupKey: "s:" + sourceID + ":download"})
	return err
}

func (s *Service) enqueue(ctx context.Context, kind string, a *domain.Analysis, key string, chunk *int32) error {
	_, err := s.Repo.Enqueue(ctx, domain.NewJob{Kind: kind, AnalysisID: &a.ID, ChunkIndex: chunk, DedupKey: key})
	return err
}

// admit starts queued runs while the owner and the install have room
// (decision M5 A5): a user with ten runs never blocks another user's first.
func (s *Service) admit(ctx context.Context) error {
	if err := s.Repo.XactLock(ctx, admitLockKey); err != nil {
		return err
	}
	lim := s.Limits(ctx)
	active, err := s.Repo.ActiveRunsByOwner(ctx)
	if err != nil {
		return err
	}
	total := 0
	for _, n := range active {
		total += n
	}
	queued, err := s.Repo.QueuedRuns(ctx)
	if err != nil {
		return err
	}
	// ponytail: RunsPerInstall is counted per workspace; Phase 1 has one.
	for _, r := range queued {
		if total >= lim.RunsPerInstall {
			break
		}
		if active[r.OwnerID] >= lim.RunsPerUser {
			continue
		}
		if err := s.attach(ctx, r.ID); err != nil {
			return err
		}
		active[r.OwnerID]++
		total++
	}
	return nil
}

// attach starts an admitted run on its source's analysis, reusing it if done.
func (s *Service) attach(ctx context.Context, runID string) error {
	run, err := s.Repo.LockRun(ctx, runID)
	if err != nil || run.Status != domain.RunQueued {
		return err
	}
	src, err := s.Repo.Source(ctx, run.SourceID)
	if err != nil {
		return err
	}
	if src.Status == sourceArchived || src.Status == sourceFailed {
		return s.failRun(ctx, run, "RUN_SOURCE_UNAVAILABLE", "source is archived or failed")
	}
	a, err := s.Repo.EnsureAnalysis(ctx, src.ID)
	if err != nil {
		return err
	}
	if a.Status == domain.AnalysisFailed || a.Status == domain.AnalysisCanceled { // finished stages are kept, the rest is redone
		a.Status, a.Error = domain.AnalysisRunning, nil
		if err := s.Repo.UpdateAnalysis(ctx, a); err != nil {
			return err
		}
	}
	now := time.Now()
	run.AnalysisID, run.Status, run.StartedAt = &a.ID, domain.RunPreparing, &now
	if err := s.Repo.UpdateRun(ctx, run); err != nil {
		return err
	}
	if a.Status == domain.AnalysisReady {
		return s.selectMoments(ctx, run.ID)
	}
	return s.reconcile(ctx, a)
}

// reconcile enqueues whatever stage of a running analysis is missing next.
// Stages that already succeeded are never queued again, so an analysis
// resumes from the failed chunk, on any worker (PRD 6.5 test).
func (s *Service) reconcile(ctx context.Context, a domain.Analysis) error {
	if a.Status != domain.AnalysisRunning {
		return nil
	}
	src, err := s.Repo.Source(ctx, a.SourceID)
	if err != nil {
		return err
	}
	switch src.Status {
	case sourceDownloading:
		return s.setStage(ctx, a.ID, domain.RunPreparing)
	case sourceArchived, sourceFailed:
		return s.failAnalysis(ctx, a, "RUN_SOURCE_UNAVAILABLE", "source is archived or failed")
	}
	done, err := s.Repo.SucceededStages(ctx, a.ID)
	if err != nil {
		return err
	}
	if !done[stageKey(a.ID, "prepare")] {
		if err := s.enqueue(ctx, domain.KindPrepare, &a, stageKey(a.ID, "prepare"), nil); err != nil {
			return err
		}
		return s.setStage(ctx, a.ID, domain.RunPreparing)
	}
	transcribed := true
	for i := 0; a.Chunks != nil && i < int(*a.Chunks); i++ {
		if !done[transcribeKey(a.ID, i)] {
			transcribed = false
			n := int32(i)
			if err := s.enqueue(ctx, domain.KindTranscribe, &a, transcribeKey(a.ID, i), &n); err != nil {
				return err
			}
		}
	}
	if !done[stageKey(a.ID, "vision")] {
		if err := s.enqueue(ctx, domain.KindVision, &a, stageKey(a.ID, "vision"), nil); err != nil {
			return err
		}
	}
	if !transcribed {
		return s.setStage(ctx, a.ID, domain.RunTranscribing)
	}
	if !done[stageKey(a.ID, "align")] {
		if err := s.enqueue(ctx, domain.KindAlign, &a, stageKey(a.ID, "align"), nil); err != nil {
			return err
		}
	}
	if !done[stageKey(a.ID, "align")] || !done[stageKey(a.ID, "vision")] {
		return s.setStage(ctx, a.ID, domain.RunAnalyzing)
	}
	a.Status = domain.AnalysisReady
	if err := s.Repo.UpdateAnalysis(ctx, a); err != nil {
		return err
	}
	if err := s.Repo.SetSourceStatus(ctx, a.SourceID, sourceAnalyzed, nil); err != nil {
		return err
	}
	if err := s.Repo.Emit(ctx, "analysis.completed", map[string]any{"analysisId": a.ID, "sourceId": a.SourceID}); err != nil {
		return err
	}
	ids, err := s.Repo.ActiveRunIDs(ctx, &a.ID, nil)
	if err != nil {
		return err
	}
	for _, id := range ids {
		if err := s.selectMoments(ctx, id); err != nil {
			return err
		}
	}
	return nil
}

// setStage moves the runs waiting on an analysis to the stage it is in.
func (s *Service) setStage(ctx context.Context, analysisID, stage string) error {
	ids, err := s.Repo.ActiveRunIDs(ctx, &analysisID, nil)
	if err != nil {
		return err
	}
	for _, id := range ids {
		run, err := s.Repo.LockRun(ctx, id)
		if err != nil {
			return err
		}
		if run.Status != stage && slices.Contains([]string{domain.RunPreparing, domain.RunTranscribing, domain.RunAnalyzing}, run.Status) {
			run.Status = stage
			if err := s.Repo.UpdateRun(ctx, run); err != nil {
				return err
			}
		}
	}
	return nil
}

func (s *Service) selectMoments(ctx context.Context, runID string) error {
	run, err := s.Repo.LockRun(ctx, runID)
	if err != nil || !slices.Contains([]string{domain.RunPreparing, domain.RunTranscribing, domain.RunAnalyzing}, run.Status) {
		return err
	}
	job := domain.NewJob{Kind: domain.KindMoments, RunID: &run.ID, DedupKey: "r:" + run.ID + ":moments"}
	if run.Settings.Tighten || run.Settings.Hook {
		// Without a worker that can, the run would wait forever: make plain clips.
		if n, err := s.Repo.WorkersWith(ctx, domain.CapHook); err != nil {
			return err
		} else if n > 0 {
			job.Params = map[string]any{"needs": domain.CapHook}
		} else {
			run.Warnings = append(run.Warnings, domain.Warning{Code: "W_TIGHTEN_SKIPPED", Message: "no online worker tightens clips or adds hooks; update the worker to engine 1.7"})
		}
	}
	run.Status = domain.RunSelecting
	if err := s.Repo.UpdateRun(ctx, run); err != nil {
		return err
	}
	_, err = s.Repo.Enqueue(ctx, job)
	return err
}

func (s *Service) analysisFor(ctx context.Context, j domain.Job) (domain.Analysis, error) {
	a, err := s.Repo.LockAnalysis(ctx, *j.AnalysisID)
	return a, err
}

// stat checks that a worker really uploaded an output.
func (s *Service) stat(ctx context.Context, key string) (int64, error) {
	n, err := s.Store.Stat(ctx, key)
	if err != nil {
		return 0, domain.ErrJobOutput.WithDetail("missing output " + key)
	}
	return n, nil
}

type stageResult struct {
	Chunks     *int32           `json:"chunks"`
	Spans      json.RawMessage  `json:"spans"`
	DurationMs *int64           `json:"duration_ms"`
	Language   *string          `json:"language"`
	Warnings   []domain.Warning `json:"warnings"`
}

type downloadResult struct {
	SHA256     string  `json:"sha256"`
	SizeBytes  int64   `json:"size_bytes"`
	DurationMs *int64  `json:"duration_ms"`
	Filename   *string `json:"filename"`
	Title      *string `json:"title"`
}

type momentsResult struct {
	Clips []struct {
		Rank     int32            `json:"rank"`
		StartMs  int64            `json:"start_ms"`
		EndMs    int64            `json:"end_ms"`
		Score    float64          `json:"score"`
		Title    string           `json:"title"`
		Reason   string           `json:"reason"`
		Hashtags []string         `json:"hashtags"`
		Method   string           `json:"method"`
		Model    *string          `json:"model"`
		Recipe   json.RawMessage  `json:"recipe"`
		Hook     *domain.Hook     `json:"hook"`
		Warnings []domain.Warning `json:"warnings"`
	} `json:"clips"`
	Warnings []domain.Warning `json:"warnings"`
}

type renderResult struct {
	DurationMs *int64           `json:"duration_ms"`
	SizeBytes  *int64           `json:"size_bytes"`
	Warnings   []domain.Warning `json:"warnings"`
}

func decode(raw json.RawMessage, v any) error {
	if len(raw) == 0 {
		raw = []byte("{}")
	}
	if err := json.Unmarshal(raw, v); err != nil {
		return domain.ErrJobOutput.WithDetail("result: " + err.Error())
	}
	return nil
}

// apply validates a finished job's outputs and advances the pipeline.
func (s *Service) apply(ctx context.Context, j domain.Job, raw json.RawMessage) error {
	t := kernel.TenantFrom(ctx)
	if err := s.Repo.FinishJob(ctx, j.ID, domain.JobSucceeded, raw, nil, nil); err != nil {
		return err
	}
	switch j.Kind {
	case domain.KindDownload:
		return s.downloaded(ctx, j, raw)
	case domain.KindMoments:
		return s.moments(ctx, j, raw)
	case domain.KindRender:
		return s.rendered(ctx, j, raw)
	case domain.KindRefit:
		return s.refitted(ctx, j, raw)
	case domain.KindBundle:
		return s.bundled(ctx, j)
	case domain.KindWrite:
		return s.texted(ctx, j, raw)
	case domain.KindPing:
		var r domain.PingResult
		if err := decode(raw, &r); err != nil {
			return err
		}
		return s.pinged(ctx, j, r)
	}
	var r stageResult
	if err := decode(raw, &r); err != nil {
		return err
	}
	a, err := s.analysisFor(ctx, j)
	if err != nil {
		return err
	}
	var outputs []string
	switch j.Kind {
	case domain.KindPrepare:
		if r.Chunks == nil || *r.Chunks < 0 || *r.Chunks > 1000 {
			return domain.ErrJobOutput.WithDetail("chunks")
		}
		outputs = []string{"work.mp4", "proxy.mp4", "media.json", "chunks.json", "signals.json"}
		for i := 0; i < int(*r.Chunks); i++ {
			outputs = append(outputs, chunkName("audio", i, "npy"))
		}
		a.Chunks, a.Spans, a.DurationMs = r.Chunks, r.Spans, r.DurationMs
	case domain.KindTranscribe:
		outputs = []string{chunkName("segments", int(*j.ChunkIndex), "json")}
	case domain.KindVision:
		outputs = []string{"scenes.json", "faces.json"}
	case domain.KindAlign:
		outputs = []string{"transcript.json"}
		a.Language = r.Language
	}
	for _, o := range outputs {
		if _, err := s.stat(ctx, analysisKey(t, a.ID, o)); err != nil {
			return err
		}
	}
	a.Warnings = append(a.Warnings, r.Warnings...)
	if err := s.Repo.UpdateAnalysis(ctx, a); err != nil {
		return err
	}
	return s.reconcile(ctx, a)
}

func (s *Service) downloaded(ctx context.Context, j domain.Job, raw json.RawMessage) error {
	var r downloadResult
	if err := decode(raw, &r); err != nil {
		return err
	}
	key := sourceKey(kernel.TenantFrom(ctx), *j.SourceID)
	n, err := s.stat(ctx, key)
	if err != nil {
		return err
	}
	if len(r.SHA256) != 64 || n != r.SizeBytes {
		return domain.ErrJobOutput.WithDetail("sha256 or size does not match the stored object")
	}
	name := r.Filename
	if r.Title != nil {
		name = r.Title
	}
	// The same bytes already exist as another source: keep that one (M4 dedup).
	if dup, err := s.Repo.SourceBySHA(ctx, r.SHA256); err == nil && dup.ID != *j.SourceID {
		code := "DUPLICATE"
		if err := s.Repo.SetSourceStatus(ctx, *j.SourceID, sourceArchived, &code); err != nil {
			return err
		}
		_ = s.Store.Remove(ctx, key)
		ids, err := s.Repo.ActiveRunIDs(ctx, nil, j.SourceID)
		if err != nil {
			return err
		}
		for _, id := range ids {
			run, err := s.Repo.LockRun(ctx, id)
			if err != nil {
				return err
			}
			run.SourceID, run.AnalysisID, run.Status = dup.ID, nil, domain.RunQueued
			if err := s.Repo.UpdateRun(ctx, run); err != nil {
				return err
			}
			if err := s.attach(ctx, id); err != nil {
				return err
			}
		}
		return s.sourceSettled(ctx, *j.SourceID)
	} else if err != nil && !errors.Is(err, kernel.ErrNotFound) {
		return err
	}
	if err := s.Repo.SourceDownloaded(ctx, *j.SourceID, domain.Downloaded{
		SHA256: r.SHA256, SizeBytes: n, DurationMs: r.DurationMs, Filename: name, StorageKey: key,
	}); err != nil {
		return err
	}
	if err := s.Repo.Emit(ctx, "source.ready", map[string]any{"sourceId": *j.SourceID}); err != nil {
		return err
	}
	return s.sourceSettled(ctx, *j.SourceID)
}

// sourceSettled moves the analyses that waited for a source's download.
func (s *Service) sourceSettled(ctx context.Context, sourceID string) error {
	ids, err := s.Repo.RunningAnalysesOn(ctx, sourceID)
	if err != nil {
		return err
	}
	for _, id := range ids {
		a, err := s.Repo.LockAnalysis(ctx, id)
		if err != nil {
			return err
		}
		if err := s.reconcile(ctx, a); err != nil {
			return err
		}
	}
	return nil
}

func (s *Service) moments(ctx context.Context, j domain.Job, raw json.RawMessage) error {
	var r momentsResult
	if err := decode(raw, &r); err != nil {
		return err
	}
	run, err := s.Repo.LockRun(ctx, *j.RunID)
	if err != nil {
		return err
	}
	if run.Status != domain.RunSelecting {
		return nil
	}
	run.Warnings = append(run.Warnings, r.Warnings...)
	wm, err := s.defaultWatermark(ctx, &run)
	if err != nil {
		return err
	}
	var added []domain.Clip
	for i, c := range r.Clips {
		clip := domain.Clip{
			ID: kernel.NewID(), RunID: run.ID, Rank: int32(i + 1), StartMs: c.StartMs, EndMs: c.EndMs, Score: c.Score,
			Title: c.Title, Reason: c.Reason, Hashtags: c.Hashtags, Method: c.Method, Model: c.Model, Recipe: c.Recipe, Status: domain.ClipPending, Warnings: c.Warnings, Hook: c.Hook,
		}
		if clip.Hashtags == nil {
			clip.Hashtags = []string{}
		}
		if c.EndMs <= c.StartMs || c.StartMs < 0 {
			return domain.ErrJobOutput.WithDetail(fmt.Sprintf("clip %d: bad range", i+1))
		}
		if h := c.Hook; h != nil && (h.StartMs < c.StartMs || h.EndMs > c.EndMs || h.EndMs <= h.StartMs || len(h.Text) > 2000) {
			return domain.ErrJobOutput.WithDetail(fmt.Sprintf("clip %d: bad hook", i+1))
		}
		if err := s.ValidateRecipe(c.Recipe); err != nil {
			msg := "RECIPE_INVALID: " + err.Error()
			clip.Status, clip.Error = domain.ClipFailed, &msg
			if len(c.Recipe) == 0 || !json.Valid(c.Recipe) {
				clip.Recipe = json.RawMessage("{}")
			}
		} else if wm != nil {
			if clip.Recipe, err = withWatermark(c.Recipe, wm); err != nil {
				return err
			}
		}
		if err := s.Repo.InsertClip(ctx, clip); err != nil {
			return err
		}
		if clip.Status == domain.ClipPending {
			clip.Version = 1
			if err := s.enqueueRender(ctx, clip); err != nil {
				return err
			}
			added = append(added, clip)
		}
	}
	if err := s.writeNewTexts(ctx, run.ID, added); err != nil {
		return err
	}
	run.Status = domain.RunRendering
	if err := s.Repo.UpdateRun(ctx, run); err != nil {
		return err
	}
	return s.finishIfDone(ctx, run.ID)
}

func (s *Service) rendered(ctx context.Context, j domain.Job, raw json.RawMessage) error {
	var r renderResult
	if err := decode(raw, &r); err != nil {
		return err
	}
	clip, err := s.Repo.LockClip(ctx, *j.ClipID)
	if err != nil {
		return err
	}
	t, v := kernel.TenantFrom(ctx), jobVersion(j)
	video, srt := renderKey(t, clip.RunID, clip.ID, renderName("clip.mp4", v)), renderKey(t, clip.RunID, clip.ID, renderName("clip.srt", v))
	if v != clip.Version { // saved again while this rendered (D56): only the newest version's video is kept
		s.removeKeys(ctx, video, srt)
		return nil
	}
	size, err := s.stat(ctx, video)
	if err != nil {
		return err
	}
	if _, err := s.stat(ctx, srt); err != nil {
		return err
	}
	var old []string
	for _, k := range []*string{clip.VideoKey, clip.SrtKey} {
		if k != nil && *k != video && *k != srt {
			old = append(old, *k)
		}
	}
	clip.Status, clip.VideoKey, clip.SrtKey, clip.SizeBytes, clip.DurationMs, clip.Error = domain.ClipReady, &video, &srt, &size, r.DurationMs, nil
	clip.Warnings = append(clip.Warnings, r.Warnings...)
	if err := s.Repo.UpdateClip(ctx, clip); err != nil {
		return err
	}
	s.removeKeys(ctx, old...)
	if err := s.Repo.Emit(ctx, "recipe.rendered", map[string]any{"runId": clip.RunID, "clipId": clip.ID}); err != nil {
		return err
	}
	return s.finishIfDone(ctx, clip.RunID)
}

// finishIfDone closes a rendering run once every clip is READY or FAILED.
func (s *Service) finishIfDone(ctx context.Context, runID string) error {
	run, err := s.Repo.LockRun(ctx, runID)
	if err != nil || run.Status != domain.RunRendering {
		return err
	}
	clips, err := s.Repo.Clips(ctx, runID)
	if err != nil {
		return err
	}
	ready := 0
	for _, c := range clips {
		switch c.Status {
		case domain.ClipPending, domain.ClipRendering:
			return nil
		case domain.ClipReady:
			ready++
			if len(c.Warnings) > 0 {
				run.Warnings = append(run.Warnings, c.Warnings...)
			}
		}
	}
	run.Warnings = unique(run.Warnings)
	switch {
	case len(clips) > 0 && ready == 0:
		return s.failRun(ctx, run, "E_RENDER_FAILED", "every clip failed to render")
	case ready < len(clips) || len(clips) == 0 || len(run.Warnings) > 0:
		run.Status = domain.RunDoneWarnings
	default:
		run.Status = domain.RunDone
	}
	return s.close(ctx, run, "run.completed")
}

func (s *Service) close(ctx context.Context, run domain.Run, event string) error {
	now := time.Now()
	run.FinishedAt = &now
	if err := s.Repo.UpdateRun(ctx, run); err != nil {
		return err
	}
	if err := s.Repo.Emit(ctx, event, map[string]any{"runId": run.ID, "status": run.Status}); err != nil {
		return err
	}
	return s.admit(ctx)
}

func (s *Service) failRun(ctx context.Context, run domain.Run, code, msg string) error {
	if domain.Terminal(run.Status) {
		return nil
	}
	if _, _, err := s.Repo.CancelJobs(ctx, &run.ID, nil); err != nil {
		return err
	}
	e := code + ": " + msg
	run.Status, run.Error = domain.RunFailed, &e
	return s.close(ctx, run, "run.failed")
}

func (s *Service) failAnalysis(ctx context.Context, a domain.Analysis, code, msg string) error {
	e := code + ": " + msg
	a.Status, a.Error = domain.AnalysisFailed, &e
	if err := s.Repo.UpdateAnalysis(ctx, a); err != nil {
		return err
	}
	if _, _, err := s.Repo.CancelJobs(ctx, nil, &a.ID); err != nil {
		return err
	}
	ids, err := s.Repo.ActiveRunIDs(ctx, &a.ID, nil)
	if err != nil {
		return err
	}
	for _, id := range ids {
		run, err := s.Repo.LockRun(ctx, id)
		if err != nil {
			return err
		}
		if run.Status != domain.RunCanceling {
			if err := s.failRun(ctx, run, code, msg); err != nil {
				return err
			}
		}
	}
	return nil
}

// finishFailed ends a job for good and fails what depended on it.
func (s *Service) finishFailed(ctx context.Context, j domain.Job, code, msg string) error {
	if err := s.Repo.FinishJob(ctx, j.ID, domain.JobFailed, nil, &code, &msg); err != nil {
		return err
	}
	if err := s.Repo.Emit(ctx, "job.failed", map[string]any{"jobId": j.ID, "kind": j.Kind, "code": code}); err != nil {
		return err
	}
	return s.dependentsFailed(ctx, j, code, msg)
}

// dependentsFailed fails what a job that will not run again was needed for.
func (s *Service) dependentsFailed(ctx context.Context, j domain.Job, code, msg string) error {
	switch j.Kind {
	case domain.KindDownload:
		if err := s.Repo.SetSourceStatus(ctx, *j.SourceID, sourceFailed, &code); err != nil {
			return err
		}
		ids, err := s.Repo.ActiveRunIDs(ctx, nil, j.SourceID)
		if err != nil {
			return err
		}
		for _, id := range ids {
			run, err := s.Repo.LockRun(ctx, id)
			if err != nil {
				return err
			}
			if err := s.failRun(ctx, run, code, msg); err != nil {
				return err
			}
		}
		return s.sourceSettled(ctx, *j.SourceID)
	case domain.KindMoments:
		run, err := s.Repo.LockRun(ctx, *j.RunID)
		if err != nil {
			return err
		}
		return s.failRun(ctx, run, code, msg)
	case domain.KindRender, domain.KindRefit:
		clip, err := s.Repo.Clip(ctx, *j.ClipID)
		if err != nil || jobVersion(j) != clip.Version { // a newer save took over (D56)
			return err
		}
		e := code + ": " + msg
		clip.Status, clip.Error = domain.ClipFailed, &e
		if err := s.Repo.UpdateClip(ctx, clip); err != nil {
			return err
		}
		return s.finishIfDone(ctx, clip.RunID)
	case domain.KindBundle: // the user can ask for the ZIP again
		return nil
	case domain.KindWrite: // the clips are fine without it (D62)
		return s.Repo.FailClipTexts(ctx, *j.RunID, textClips(j), code+": "+msg)
	case domain.KindPing:
		m := code + ": " + msg
		return s.pinged(ctx, j, domain.PingResult{Error: &m})
	default:
		a, err := s.analysisFor(ctx, j)
		if err != nil {
			return err
		}
		if a.Status != domain.AnalysisRunning {
			return nil
		}
		return s.failAnalysis(ctx, a, code, msg)
	}
}

// canceled ends a job whose cancel was requested. With its run (or its
// analysis) canceling, that run may now be CANCELED; otherwise an admin
// canceled the job alone and what needed it fails.
// ponytail: a run started on the same analysis within the ~10 s before the
// worker acks a run cancel also fails; retrying the run recovers.
func (s *Service) canceled(ctx context.Context, j domain.Job) error {
	if err := s.Repo.FinishJob(ctx, j.ID, domain.JobCanceled, nil, nil, nil); err != nil {
		return err
	}
	const code, msg = "CANCELED", "canceled by an administrator"
	if j.AnalysisID != nil {
		a, err := s.analysisFor(ctx, j)
		if err != nil {
			return err
		}
		if a.Status == domain.AnalysisRunning {
			return s.dependentsFailed(ctx, j, code, msg)
		}
		if a.Status != domain.AnalysisCanceled {
			return nil
		}
		ids, err := s.Repo.ActiveRunIDs(ctx, &a.ID, nil)
		if err != nil {
			return err
		}
		for _, id := range ids {
			run, err := s.Repo.LockRun(ctx, id)
			if err != nil {
				return err
			}
			if err := s.settleCancel(ctx, run); err != nil {
				return err
			}
		}
		return nil
	}
	if j.RunID != nil {
		run, err := s.Repo.LockRun(ctx, *j.RunID)
		if err != nil {
			return err
		}
		if run.Status == domain.RunCanceling {
			return s.settleCancel(ctx, run)
		}
	}
	return s.dependentsFailed(ctx, j, code, msg)
}

// settleCancel marks a CANCELING run CANCELED once none of its jobs runs.
func (s *Service) settleCancel(ctx context.Context, run domain.Run) error {
	if run.Status != domain.RunCanceling {
		return nil
	}
	n, err := s.Repo.ActiveJobs(ctx, &run.ID, nil)
	if err != nil || n > 0 {
		return err
	}
	if run.AnalysisID != nil {
		a, err := s.Repo.LockAnalysis(ctx, *run.AnalysisID)
		if err != nil {
			return err
		}
		if a.Status == domain.AnalysisCanceled {
			if n, err = s.Repo.ActiveJobs(ctx, nil, &a.ID); err != nil || n > 0 {
				return err
			}
		}
	}
	run.Status = domain.RunCanceled
	return s.close(ctx, run, "run.canceled")
}

// unique keeps the first warning of each code+message, in order.
func unique(ws []domain.Warning) []domain.Warning {
	out := ws[:0:0]
	for _, w := range ws {
		if !slices.Contains(out, w) {
			out = append(out, w)
		}
	}
	return out
}
