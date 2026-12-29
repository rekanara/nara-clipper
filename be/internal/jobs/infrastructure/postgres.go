// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2026 Rekanara Digital Labs

// Package infrastructure stores the queue in Postgres and signs storage URLs.
package infrastructure

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/rekanara/nara-clipper/be/internal/jobs/domain"
	"github.com/rekanara/nara-clipper/be/internal/kernel"
	"github.com/rekanara/nara-clipper/be/internal/platform/postgres"
	"github.com/rekanara/nara-clipper/be/internal/platform/postgres/store"
	"github.com/rekanara/nara-clipper/be/internal/platform/storage"
)

type Repository struct{ DB *postgres.DB }

func (r Repository) q(ctx context.Context) *store.Queries { return r.DB.Q(ctx) }

// run wraps tenant queries so RLS always sees app.tenant_id.
func run[T any](ctx context.Context, r Repository, fn func(q *store.Queries) (T, error)) (T, error) {
	return postgres.Run(ctx, r.DB, func(ctx context.Context, q *store.Queries) (T, error) { return fn(q) })
}

func exec(ctx context.Context, r Repository, fn func(q *store.Queries) error) error {
	_, err := run(ctx, r, func(q *store.Queries) (struct{}, error) { return struct{}{}, fn(q) })
	return err
}

func warnings(raw json.RawMessage) []domain.Warning {
	out := []domain.Warning{}
	_ = json.Unmarshal(raw, &out)
	return out
}

func toWorker(w store.Worker) domain.Worker {
	return domain.Worker{
		ID: w.ID, TenantID: w.TenantID, Shared: w.TenantID == nil, Name: w.Name, TokenHash: w.TokenHash, Capabilities: w.Capabilities,
		EngineVersion: w.EngineVersion, Status: w.Status, LastSeenAt: w.LastSeenAt, JobID: w.JobID, JobTenantID: w.JobTenantID, CreatedAt: w.CreatedAt,
	}
}

func toJob(j store.Job) domain.Job {
	return domain.Job{
		ID: j.ID, TenantID: j.TenantID, Kind: j.Kind, Params: j.Params, Priority: j.Priority, Status: j.Status, WorkerID: j.WorkerID,
		LeaseUntil: j.LeaseUntil, RunAfter: j.RunAfter, Attempts: j.Attempts, MaxAttempts: j.MaxAttempts, CancelRequested: j.CancelRequested,
		RunID: j.RunID, AnalysisID: j.AnalysisID, SourceID: j.SourceID, ClipID: j.ClipID, ChunkIndex: j.ChunkIndex, DedupKey: j.DedupKey,
		Progress: j.Progress, ErrorCode: j.ErrorCode, Error: j.Error, Result: j.Result, CreatedAt: j.CreatedAt, StartedAt: j.StartedAt, FinishedAt: j.FinishedAt,
	}
}

func toAnalysis(a store.Analysis) domain.Analysis {
	return domain.Analysis{ID: a.ID, SourceID: a.SourceID, Status: a.Status, Chunks: a.Chunks, Spans: a.Spans, DurationMs: a.DurationMs,
		Language: a.Language, Warnings: warnings(a.Warnings), Error: a.Error}
}

func toRun(r store.ClipRun) domain.Run {
	var st domain.Settings
	_ = json.Unmarshal(r.Settings, &st)
	return domain.Run{ID: r.ID, OwnerID: r.OwnerID, SourceID: r.SourceID, AnalysisID: r.AnalysisID, IdempotencyKey: r.IdempotencyKey, Settings: st,
		Status: r.Status, Warnings: warnings(r.Warnings), Error: r.Error, CreatedAt: r.CreatedAt, StartedAt: r.StartedAt, FinishedAt: r.FinishedAt,
		ParentRunID: r.ParentRunID, BundleHash: r.BundleHash, BundleKey: r.BundleKey, BundleAt: r.BundleAt}
}

func toClip(c store.RunClip) domain.Clip {
	return domain.Clip{ID: c.ID, RunID: c.RunID, Rank: c.Rank, StartMs: c.StartMs, EndMs: c.EndMs, Score: c.Score, Title: c.Title, Reason: c.Reason,
		Hashtags: c.Hashtags, Method: c.Method, Model: c.Model, Recipe: c.Recipe, Status: c.Status, VideoKey: c.VideoKey, SrtKey: c.SrtKey,
		DurationMs: c.DurationMs, SizeBytes: c.SizeBytes, Warnings: warnings(c.Warnings), Error: c.Error, Version: c.Version,
		Draft: c.Draft, DraftRev: c.DraftRev, Text: optional[domain.ClipText](c.Text), TextStatus: c.TextStatus, TextError: c.TextError, Hook: optional[domain.Hook](c.Hook)}
}

// optional reads a nullable JSON column.
func optional[T any](raw json.RawMessage) *T {
	var t *T
	_ = json.Unmarshal(raw, &t)
	return t
}

func toVersion(v store.RunClipVersion) domain.ClipVersion {
	return domain.ClipVersion{Version: v.Version, Refit: v.Refit, CreatedBy: v.CreatedBy, CreatedAt: v.CreatedAt, Recipe: v.Recipe, Base: v.Base}
}

func mapped[S, D any](rows []S, err error, f func(S) D) ([]D, error) {
	out := make([]D, len(rows))
	for i, r := range rows {
		out[i] = f(r)
	}
	return out, err
}

func nonNil(w []domain.Warning) []domain.Warning {
	if w == nil {
		return []domain.Warning{}
	}
	return w
}

func jsonOf(v any) json.RawMessage {
	b, _ := json.Marshal(v)
	return b
}

// --- installation-level ------------------------------------------------------

func (r Repository) Tenants(ctx context.Context) ([]string, error) {
	return r.q(ctx).ListWorkspaceIDs(ctx)
}

func (r Repository) XactLock(ctx context.Context, key int64) error {
	return r.q(ctx).AdvisoryXactLock(ctx, key)
}

func (r Repository) CreateWorker(ctx context.Context, w domain.Worker, createdBy string) (domain.Worker, error) {
	row, err := r.q(ctx).CreateWorker(ctx, store.CreateWorkerParams{ID: w.ID, TenantID: w.TenantID, Name: w.Name, TokenHash: w.TokenHash, CreatedBy: &createdBy})
	return toWorker(row), err
}

func (r Repository) WorkerByToken(ctx context.Context, hash string) (domain.Worker, error) {
	row, err := r.q(ctx).WorkerByTokenHash(ctx, hash)
	return toWorker(row), postgres.Err(err)
}

func (r Repository) Worker(ctx context.Context, id string) (domain.Worker, error) {
	row, err := r.q(ctx).GetWorker(ctx, id)
	return toWorker(row), postgres.Err(err)
}

func (r Repository) RegisterWorker(ctx context.Context, id string, caps json.RawMessage, engine string) error {
	return r.q(ctx).RegisterWorker(ctx, store.RegisterWorkerParams{ID: id, Capabilities: caps, EngineVersion: &engine})
}

func (r Repository) TouchWorker(ctx context.Context, id string) error {
	return r.q(ctx).TouchWorker(ctx, id)
}

func (r Repository) SetWorkerJob(ctx context.Context, id string, jobID, tenantID *string) error {
	return r.q(ctx).SetWorkerJob(ctx, store.SetWorkerJobParams{ID: id, JobID: jobID, JobTenantID: tenantID})
}

func (r Repository) ClearWorkerJob(ctx context.Context, jobID string) error {
	return r.q(ctx).ClearWorkerJob(ctx, &jobID)
}

func (r Repository) Workers(ctx context.Context, tenant string) ([]domain.Worker, error) {
	rows, err := r.q(ctx).ListWorkers(ctx, &tenant)
	return mapped(rows, err, toWorker)
}

func (r Repository) DeleteWorker(ctx context.Context, id, tenant string) (domain.Worker, error) {
	row, err := r.q(ctx).DeleteWorker(ctx, store.DeleteWorkerParams{ID: id, TenantID: &tenant})
	return toWorker(row), postgres.Err(err)
}

func (r Repository) MarkStaleWorkers(ctx context.Context, after time.Duration) ([]domain.Worker, error) {
	rows, err := r.q(ctx).MarkStaleWorkers(ctx, int32(after.Seconds()))
	return mapped(rows, err, toWorker)
}

func (r Repository) OnlineWorkers(ctx context.Context) (int64, error) {
	return r.q(ctx).CountOnlineWorkers(ctx)
}

func (r Repository) WorkersWith(ctx context.Context, kind string) (int64, error) {
	t := kernel.TenantFrom(ctx)
	return r.q(ctx).CountWorkersWith(ctx, store.CountWorkersWithParams{TenantID: &t, Kind: kind})
}

// --- tenant tables -----------------------------------------------------------

func (r Repository) Enqueue(ctx context.Context, j domain.NewJob) (bool, error) {
	n, err := run(ctx, r, func(q *store.Queries) (int64, error) {
		var dedup *string
		if j.DedupKey != "" {
			dedup = &j.DedupKey
		}
		params := j.Params
		if params == nil {
			params = map[string]any{}
		}
		return q.InsertJob(ctx, store.InsertJobParams{
			ID: kernel.NewID(), TenantID: kernel.TenantFrom(ctx), Kind: j.Kind, Params: jsonOf(params), Priority: j.Priority,
			RunID: j.RunID, AnalysisID: j.AnalysisID, SourceID: j.SourceID, ClipID: j.ClipID, ChunkIndex: j.ChunkIndex, DedupKey: dedup,
		})
	})
	return n > 0, err
}

func (r Repository) Claim(ctx context.Context, workerID string, kinds []string) (domain.Job, error) {
	row, err := run(ctx, r, func(q *store.Queries) (store.Job, error) {
		return q.ClaimJob(ctx, store.ClaimJobParams{WorkerID: &workerID, LeaseS: domain.LeaseSeconds, Kinds: kinds})
	})
	return toJob(row), postgres.Err(err)
}

func (r Repository) Job(ctx context.Context, id string) (domain.Job, error) {
	row, err := run(ctx, r, func(q *store.Queries) (store.Job, error) { return q.GetJob(ctx, id) })
	return toJob(row), postgres.Err(err)
}

func (r Repository) LockJob(ctx context.Context, id string) (domain.Job, error) {
	row, err := run(ctx, r, func(q *store.Queries) (store.Job, error) { return q.LockJob(ctx, id) })
	return toJob(row), postgres.Err(err)
}

func (r Repository) Heartbeat(ctx context.Context, id, workerID string, progress float32) (time.Time, bool, error) {
	row, err := run(ctx, r, func(q *store.Queries) (store.HeartbeatJobRow, error) {
		return q.HeartbeatJob(ctx, store.HeartbeatJobParams{ID: id, WorkerID: &workerID, Progress: progress, LeaseS: domain.LeaseSeconds})
	})
	if err != nil {
		return time.Time{}, false, postgres.Err(err)
	}
	return *row.LeaseUntil, row.CancelRequested, nil
}

func (r Repository) FinishJob(ctx context.Context, id, status string, result json.RawMessage, code, msg *string) error {
	return exec(ctx, r, func(q *store.Queries) error {
		return q.FinishJob(ctx, store.FinishJobParams{ID: id, Status: status, Result: result, ErrorCode: code, Error: msg})
	})
}

func (r Repository) RequeueJob(ctx context.Context, id string, delay time.Duration, refund bool, code, msg *string) error {
	ref := int32(0)
	if refund {
		ref = 1
	}
	return exec(ctx, r, func(q *store.Queries) error {
		return q.RequeueJob(ctx, store.RequeueJobParams{ID: id, DelayS: int32(delay.Seconds()), Refund: ref, ErrorCode: code, Error: msg})
	})
}

func (r Repository) ResetJob(ctx context.Context, id string) error {
	return exec(ctx, r, func(q *store.Queries) error { return q.ResetJob(ctx, id) })
}

func (r Repository) RequestCancel(ctx context.Context, id string) error {
	return exec(ctx, r, func(q *store.Queries) error { _, err := q.RequestCancelJob(ctx, id); return err })
}

func (r Repository) ExpiredLeases(ctx context.Context) ([]domain.Job, error) {
	rows, err := run(ctx, r, func(q *store.Queries) ([]store.Job, error) { return q.ExpiredLeases(ctx) })
	return mapped(rows, err, toJob)
}

func (r Repository) SucceededStages(ctx context.Context, analysisID string) (map[string]bool, error) {
	keys, err := run(ctx, r, func(q *store.Queries) ([]string, error) { return q.SucceededStages(ctx, &analysisID) })
	out := make(map[string]bool, len(keys))
	for _, k := range keys {
		out[k] = true
	}
	return out, err
}

func (r Repository) TranscribeModel(ctx context.Context, analysisID string) (*string, error) {
	rows, err := run(ctx, r, func(q *store.Queries) ([]string, error) { return q.TranscribeModel(ctx, &analysisID) })
	if err != nil || len(rows) == 0 || rows[0] == "" {
		return nil, err
	}
	return &rows[0], nil
}

func (r Repository) CancelJobs(ctx context.Context, runID, analysisID *string) (int64, int64, error) {
	var canceled, requested int64
	err := exec(ctx, r, func(q *store.Queries) error {
		var err error
		if canceled, err = q.CancelQueuedJobs(ctx, store.CancelQueuedJobsParams{RunID: runID, AnalysisID: analysisID}); err != nil {
			return err
		}
		requested, err = q.RequestCancelJobs(ctx, store.RequestCancelJobsParams{RunID: runID, AnalysisID: analysisID})
		if err != nil || runID == nil {
			return err
		}
		return q.FailClipTexts(ctx, store.FailClipTextsParams{RunID: *runID, Error: "CANCELED: the run was stopped"})
	})
	return canceled, requested, err
}

func (r Repository) ActiveJobs(ctx context.Context, runID, analysisID *string) (int64, error) {
	return run(ctx, r, func(q *store.Queries) (int64, error) {
		return q.CountActiveJobs(ctx, store.CountActiveJobsParams{RunID: runID, AnalysisID: analysisID})
	})
}

func (r Repository) StageJobs(ctx context.Context, runID, analysisID, sourceID *string) ([]domain.StageJob, error) {
	rows, err := run(ctx, r, func(q *store.Queries) ([]store.StageJobsRow, error) {
		return q.StageJobs(ctx, store.StageJobsParams{RunID: runID, AnalysisID: analysisID, SourceID: sourceID})
	})
	return mapped(rows, err, func(s store.StageJobsRow) domain.StageJob {
		return domain.StageJob{Kind: s.Kind, Status: s.Status, Progress: s.Progress, ChunkIndex: s.ChunkIndex}
	})
}

func (r Repository) Jobs(ctx context.Context, f domain.JobFilter, limit, offset int32) ([]domain.Job, int64, error) {
	var total int64
	rows, err := run(ctx, r, func(q *store.Queries) ([]store.Job, error) {
		var err error
		if total, err = q.CountJobs(ctx, store.CountJobsParams{Status: f.Status, Kind: f.Kind, RunID: f.RunID}); err != nil {
			return nil, err
		}
		return q.ListJobs(ctx, store.ListJobsParams{Status: f.Status, Kind: f.Kind, RunID: f.RunID, Lim: limit, Off: offset})
	})
	out, err := mapped(rows, err, toJob)
	return out, total, err
}

func (r Repository) QueueStats(ctx context.Context) (map[string]map[string]int64, *time.Time, error) {
	out := map[string]map[string]int64{}
	var oldest *time.Time
	err := exec(ctx, r, func(q *store.Queries) error {
		rows, err := q.QueueStats(ctx)
		if err != nil {
			return err
		}
		for _, s := range rows {
			if out[s.Kind] == nil {
				out[s.Kind] = map[string]int64{}
			}
			out[s.Kind][s.Status] = s.N
		}
		at, err := q.OldestQueuedAt(ctx)
		if len(at) > 0 {
			oldest = &at[0]
		}
		return err
	})
	return out, oldest, err
}

func (r Repository) EnsureAnalysis(ctx context.Context, sourceID string) (domain.Analysis, error) {
	row, err := run(ctx, r, func(q *store.Queries) (store.Analysis, error) {
		if err := q.InsertAnalysis(ctx, store.InsertAnalysisParams{
			ID: kernel.NewID(), TenantID: kernel.TenantFrom(ctx), SourceID: sourceID, EngineVersion: domain.AnalysisLine,
		}); err != nil {
			return store.Analysis{}, err
		}
		return q.LockAnalysisBySource(ctx, store.LockAnalysisBySourceParams{SourceID: sourceID, EngineVersion: domain.AnalysisLine})
	})
	return toAnalysis(row), postgres.Err(err)
}

func (r Repository) Analysis(ctx context.Context, id string) (domain.Analysis, error) {
	row, err := run(ctx, r, func(q *store.Queries) (store.Analysis, error) { return q.GetAnalysis(ctx, id) })
	return toAnalysis(row), postgres.Err(err)
}

func (r Repository) LockAnalysis(ctx context.Context, id string) (domain.Analysis, error) {
	row, err := run(ctx, r, func(q *store.Queries) (store.Analysis, error) { return q.LockAnalysis(ctx, id) })
	return toAnalysis(row), postgres.Err(err)
}

func (r Repository) UpdateAnalysis(ctx context.Context, a domain.Analysis) error {
	if a.Warnings == nil {
		a.Warnings = []domain.Warning{}
	}
	return exec(ctx, r, func(q *store.Queries) error {
		return q.UpdateAnalysis(ctx, store.UpdateAnalysisParams{ID: a.ID, Status: a.Status, Chunks: a.Chunks, Spans: a.Spans, DurationMs: a.DurationMs,
			Language: a.Language, Warnings: jsonOf(a.Warnings), Error: a.Error})
	})
}

func (r Repository) RunningAnalysesOn(ctx context.Context, sourceID string) ([]string, error) {
	return run(ctx, r, func(q *store.Queries) ([]string, error) { return q.RunningAnalysesOnSource(ctx, sourceID) })
}

func (r Repository) CreateRun(ctx context.Context, x domain.Run) (domain.Run, bool, error) {
	created := true
	row, err := run(ctx, r, func(q *store.Queries) (store.ClipRun, error) {
		row, err := q.InsertRun(ctx, store.InsertRunParams{ID: x.ID, TenantID: kernel.TenantFrom(ctx), OwnerID: x.OwnerID, SourceID: x.SourceID,
			IdempotencyKey: x.IdempotencyKey, Settings: jsonOf(x.Settings), ParentRunID: x.ParentRunID})
		if errors.Is(postgres.Err(err), kernel.ErrNotFound) { // ON CONFLICT DO NOTHING: the key was used
			created = false
			return q.RunByKey(ctx, store.RunByKeyParams{OwnerID: x.OwnerID, IdempotencyKey: x.IdempotencyKey})
		}
		return row, err
	})
	return toRun(row), created, err
}

func (r Repository) Run(ctx context.Context, id string) (domain.Run, error) {
	row, err := run(ctx, r, func(q *store.Queries) (store.ClipRun, error) { return q.GetRun(ctx, id) })
	return toRun(row), postgres.Err(err)
}

func (r Repository) LockRun(ctx context.Context, id string) (domain.Run, error) {
	row, err := run(ctx, r, func(q *store.Queries) (store.ClipRun, error) { return q.LockRun(ctx, id) })
	return toRun(row), postgres.Err(err)
}

func (r Repository) UpdateRun(ctx context.Context, x domain.Run) error {
	if x.Warnings == nil {
		x.Warnings = []domain.Warning{}
	}
	return exec(ctx, r, func(q *store.Queries) error {
		return q.UpdateRun(ctx, store.UpdateRunParams{ID: x.ID, Status: x.Status, AnalysisID: x.AnalysisID, SourceID: x.SourceID,
			Warnings: jsonOf(x.Warnings), Error: x.Error, StartedAt: x.StartedAt, FinishedAt: x.FinishedAt,
			BundleHash: x.BundleHash, BundleKey: x.BundleKey, BundleAt: x.BundleAt})
	})
}

func (r Repository) QueuedRuns(ctx context.Context) ([]domain.Run, error) {
	rows, err := run(ctx, r, func(q *store.Queries) ([]store.ClipRun, error) { return q.QueuedRuns(ctx) })
	return mapped(rows, err, toRun)
}

func (r Repository) ActiveRunsByOwner(ctx context.Context) (map[string]int, error) {
	rows, err := run(ctx, r, func(q *store.Queries) ([]store.ActiveRunsByOwnerRow, error) { return q.ActiveRunsByOwner(ctx) })
	out := map[string]int{}
	for _, x := range rows {
		out[x.OwnerID] = int(x.N)
	}
	return out, err
}

func (r Repository) ActiveRunIDs(ctx context.Context, analysisID, sourceID *string) ([]string, error) {
	return run(ctx, r, func(q *store.Queries) ([]string, error) {
		return q.ActiveRunIDs(ctx, store.ActiveRunIDsParams{AnalysisID: analysisID, SourceID: sourceID})
	})
}

func (r Repository) Runs(ctx context.Context, ownerID string, statuses []string, limit, offset int32) ([]domain.RunSummary, int64, error) {
	var total int64
	rows, err := run(ctx, r, func(q *store.Queries) ([]store.ListRunsRow, error) {
		var err error
		if total, err = q.CountRuns(ctx, store.CountRunsParams{OwnerID: ownerID, Statuses: statuses}); err != nil {
			return nil, err
		}
		return q.ListRuns(ctx, store.ListRunsParams{OwnerID: ownerID, Statuses: statuses, Lim: limit, Off: offset})
	})
	out, err := mapped(rows, err, func(x store.ListRunsRow) domain.RunSummary {
		return domain.RunSummary{Run: toRun(x.ClipRun), SourceName: x.SourceName, SourceKind: x.SourceKind,
			SourceDurationMs: x.SourceDurationMs, ClipsReady: x.ClipsReady, ClipsTotal: x.ClipsTotal}
	})
	return out, total, err
}

func (r Repository) DeleteRun(ctx context.Context, id string) error {
	return exec(ctx, r, func(q *store.Queries) error { return q.DeleteRun(ctx, id) })
}

func (r Repository) ExpiredBundles(ctx context.Context, before time.Time) ([]domain.ExpiredBundle, error) {
	rows, err := run(ctx, r, func(q *store.Queries) ([]store.ExpiredBundlesRow, error) { return q.ExpiredBundles(ctx, &before) })
	return mapped(rows, err, func(x store.ExpiredBundlesRow) domain.ExpiredBundle {
		return domain.ExpiredBundle{RunID: x.ID, Key: *x.BundleKey}
	})
}

func (r Repository) ClearBundle(ctx context.Context, runID string) error {
	return exec(ctx, r, func(q *store.Queries) error { return q.ClearBundle(ctx, runID) })
}

func (r Repository) JobByDedup(ctx context.Context, key string) (domain.Job, error) {
	row, err := run(ctx, r, func(q *store.Queries) (store.Job, error) { return q.JobByDedup(ctx, &key) })
	return toJob(row), postgres.Err(err)
}

// InsertClip stores a new clip and its recipe as version 1 (made by the AI).
func (r Repository) InsertClip(ctx context.Context, c domain.Clip) error {
	t := kernel.TenantFrom(ctx)
	var hook json.RawMessage
	if c.Hook != nil {
		hook = jsonOf(c.Hook)
	}
	return exec(ctx, r, func(q *store.Queries) error {
		if err := q.InsertRunClip(ctx, store.InsertRunClipParams{ID: c.ID, TenantID: t, RunID: c.RunID, Rank: c.Rank, StartMs: c.StartMs,
			EndMs: c.EndMs, Score: c.Score, Title: c.Title, Reason: c.Reason, Hashtags: c.Hashtags, Method: c.Method, Recipe: c.Recipe,
			Status: c.Status, Error: c.Error, Warnings: jsonOf(nonNil(c.Warnings)), Model: c.Model, Hook: hook}); err != nil {
			return err
		}
		return q.InsertClipVersion(ctx, store.InsertClipVersionParams{TenantID: t, ClipID: c.ID, Version: 1, Recipe: c.Recipe})
	})
}

func (r Repository) LockClip(ctx context.Context, id string) (domain.Clip, error) {
	row, err := run(ctx, r, func(q *store.Queries) (store.RunClip, error) { return q.LockRunClip(ctx, id) })
	return toClip(row), postgres.Err(err)
}

func (r Repository) SetClipRecipe(ctx context.Context, c domain.Clip) error {
	return exec(ctx, r, func(q *store.Queries) error {
		return q.SetRunClipRecipe(ctx, store.SetRunClipRecipeParams{ID: c.ID, Recipe: c.Recipe, Version: c.Version, Title: c.Title,
			Status: c.Status, StartMs: c.StartMs, EndMs: c.EndMs, DurationMs: c.DurationMs, Warnings: jsonOf(nonNil(c.Warnings))})
	})
}

func (r Repository) InsertClipVersion(ctx context.Context, clipID string, v domain.ClipVersion) error {
	return exec(ctx, r, func(q *store.Queries) error {
		return q.InsertClipVersion(ctx, store.InsertClipVersionParams{TenantID: kernel.TenantFrom(ctx), ClipID: clipID, Version: v.Version,
			Recipe: v.Recipe, Refit: v.Refit, CreatedBy: v.CreatedBy, Base: v.Base})
	})
}

func (r Repository) ClipVersion(ctx context.Context, clipID string, version int32) (domain.ClipVersion, error) {
	row, err := run(ctx, r, func(q *store.Queries) (store.RunClipVersion, error) {
		return q.GetClipVersion(ctx, store.GetClipVersionParams{ClipID: clipID, Version: version})
	})
	return toVersion(row), postgres.Err(err)
}

func (r Repository) BaseVersion(ctx context.Context, clipID string, below int32) (domain.ClipVersion, error) {
	row, err := run(ctx, r, func(q *store.Queries) (store.RunClipVersion, error) {
		return q.BaseClipVersion(ctx, store.BaseClipVersionParams{ClipID: clipID, Version: below})
	})
	return toVersion(row), postgres.Err(err)
}

func (r Repository) SetClipVersionRecipe(ctx context.Context, clipID string, version int32, recipe json.RawMessage) error {
	return exec(ctx, r, func(q *store.Queries) error {
		return q.SetClipVersionRecipe(ctx, store.SetClipVersionRecipeParams{ClipID: clipID, Version: version, Recipe: recipe})
	})
}

func (r Repository) ClipVersions(ctx context.Context, clipID string) ([]domain.ClipVersion, error) {
	rows, err := run(ctx, r, func(q *store.Queries) ([]store.ListClipVersionsRow, error) { return q.ListClipVersions(ctx, clipID) })
	return mapped(rows, err, func(v store.ListClipVersionsRow) domain.ClipVersion {
		return domain.ClipVersion{Version: v.Version, Refit: v.Refit, CreatedBy: v.CreatedBy, CreatedByName: v.CreatedByName, CreatedAt: v.CreatedAt}
	})
}

func (r Repository) ClipProgress(ctx context.Context, runID string) (map[string]float32, error) {
	rows, err := run(ctx, r, func(q *store.Queries) ([]store.ClipProgressRow, error) { return q.ClipProgress(ctx, &runID) })
	out := make(map[string]float32, len(rows))
	for _, x := range rows {
		out[x.ClipID] = x.Progress
	}
	return out, err
}

func (r Repository) SetClipDraft(ctx context.Context, clipID string, draft json.RawMessage, rev int32) error {
	return exec(ctx, r, func(q *store.Queries) error {
		return q.SetClipDraft(ctx, store.SetClipDraftParams{ID: clipID, Draft: draft, DraftRev: rev})
	})
}

func (r Repository) SetClipText(ctx context.Context, runID, clipID string, t domain.ClipText) error {
	return exec(ctx, r, func(q *store.Queries) error {
		return q.SetClipText(ctx, store.SetClipTextParams{ID: clipID, RunID: runID, Text: jsonOf(t)})
	})
}

func (r Repository) PendClipTexts(ctx context.Context, runID string, ids []string) error {
	return exec(ctx, r, func(q *store.Queries) error {
		return q.PendClipTexts(ctx, store.PendClipTextsParams{RunID: runID, Ids: ids})
	})
}

func (r Repository) FailClipTexts(ctx context.Context, runID string, ids []string, msg string) error {
	return exec(ctx, r, func(q *store.Queries) error {
		return q.FailClipTexts(ctx, store.FailClipTextsParams{RunID: runID, Ids: ids, Error: msg})
	})
}

func (r Repository) DeleteClip(ctx context.Context, id string) error {
	return exec(ctx, r, func(q *store.Queries) error { return q.DeleteRunClip(ctx, id) })
}

func toWatermark(w store.Watermark) domain.WatermarkImage {
	return domain.WatermarkImage{ID: w.ID, Name: w.Name, SHA256: w.Sha256, Key: w.StorageKey, SizeBytes: w.SizeBytes, CreatedAt: w.CreatedAt}
}

func (r Repository) InsertWatermark(ctx context.Context, w domain.WatermarkImage, createdBy string) (domain.WatermarkImage, error) {
	row, err := run(ctx, r, func(q *store.Queries) (store.Watermark, error) {
		return q.InsertWatermark(ctx, store.InsertWatermarkParams{ID: w.ID, TenantID: kernel.TenantFrom(ctx), Name: w.Name, Sha256: w.SHA256,
			StorageKey: w.Key, SizeBytes: w.SizeBytes, CreatedBy: &createdBy})
	})
	return toWatermark(row), postgres.Err(err)
}

func (r Repository) Watermark(ctx context.Context, id string) (domain.WatermarkImage, error) {
	row, err := run(ctx, r, func(q *store.Queries) (store.Watermark, error) { return q.GetWatermark(ctx, id) })
	return toWatermark(row), postgres.Err(err)
}

func (r Repository) Watermarks(ctx context.Context) ([]domain.WatermarkImage, error) {
	rows, err := run(ctx, r, func(q *store.Queries) ([]store.Watermark, error) { return q.ListWatermarks(ctx) })
	return mapped(rows, err, toWatermark)
}

func (r Repository) CancelClipJobs(ctx context.Context, clipID string) error {
	return exec(ctx, r, func(q *store.Queries) error { return q.CancelClipJobs(ctx, &clipID) })
}

func (r Repository) Clips(ctx context.Context, runID string) ([]domain.Clip, error) {
	rows, err := run(ctx, r, func(q *store.Queries) ([]store.RunClip, error) { return q.ListRunClips(ctx, runID) })
	return mapped(rows, err, toClip)
}

func (r Repository) Clip(ctx context.Context, id string) (domain.Clip, error) {
	row, err := run(ctx, r, func(q *store.Queries) (store.RunClip, error) { return q.GetRunClip(ctx, id) })
	return toClip(row), postgres.Err(err)
}

func (r Repository) UpdateClip(ctx context.Context, c domain.Clip) error {
	if c.Warnings == nil {
		c.Warnings = []domain.Warning{}
	}
	return exec(ctx, r, func(q *store.Queries) error {
		return q.UpdateRunClip(ctx, store.UpdateRunClipParams{ID: c.ID, Status: c.Status, VideoKey: c.VideoKey, SrtKey: c.SrtKey,
			DurationMs: c.DurationMs, SizeBytes: c.SizeBytes, Warnings: jsonOf(c.Warnings), Error: c.Error})
	})
}

func (r Repository) Emit(ctx context.Context, typ string, payload any) error {
	return exec(ctx, r, func(q *store.Queries) error {
		return q.InsertOutbox(ctx, store.InsertOutboxParams{ID: kernel.NewID(), TenantID: kernel.TenantFrom(ctx), Type: typ, Payload: jsonOf(payload)})
	})
}

// PendingEvents marks undelivered events dispatched. Phase 1 has no consumer
// yet (webhooks are Phase 3); SSE uses NOTIFY in M6.
func (r Repository) PendingEvents(ctx context.Context) (int, error) {
	rows, err := run(ctx, r, func(q *store.Queries) ([]store.OutboxEvent, error) { return q.PendingOutbox(ctx) })
	return len(rows), err
}

func toSource(s store.Source) domain.Source {
	return domain.Source{ID: s.ID, OwnerID: s.OwnerID, Kind: s.Kind, Status: s.Status, URL: s.Url, StorageKey: s.StorageKey,
		Filename: s.Filename, DurationMs: s.DurationMs}
}

func (r Repository) Source(ctx context.Context, id string) (domain.Source, error) {
	row, err := run(ctx, r, func(q *store.Queries) (store.Source, error) { return q.GetSource(ctx, id) })
	return toSource(row), postgres.Err(err)
}

func (r Repository) SourceBySHA(ctx context.Context, sha string) (domain.Source, error) {
	row, err := run(ctx, r, func(q *store.Queries) (store.Source, error) { return q.SourceBySha(ctx, &sha) })
	return toSource(row), postgres.Err(err)
}

func (r Repository) SourceDownloaded(ctx context.Context, id string, d domain.Downloaded) error {
	return exec(ctx, r, func(q *store.Queries) error {
		return q.SourceDownloaded(ctx, store.SourceDownloadedParams{ID: id, Sha256: &d.SHA256, SizeBytes: &d.SizeBytes, DurationMs: d.DurationMs,
			Filename: d.Filename, StorageKey: &d.StorageKey})
	})
}

func (r Repository) SetSourceStatus(ctx context.Context, id, status string, code *string) error {
	return exec(ctx, r, func(q *store.Queries) error {
		return q.SetSourceStatus(ctx, store.SetSourceStatusParams{ID: id, Status: status, ErrorCode: code})
	})
}

// Storage adapts *storage.Store.
type Storage struct{ Store *storage.Store }

func (s Storage) GetURL(ctx context.Context, key, downloadAs string, ttl time.Duration) (string, error) {
	return s.Store.SignedURL(ctx, key, downloadAs, ttl)
}

func (s Storage) PutURL(ctx context.Context, key string, ttl time.Duration) (string, error) {
	return s.Store.PutURL(ctx, key, ttl)
}

func (s Storage) Stat(ctx context.Context, key string) (int64, error) { return s.Store.Stat(ctx, key) }

func (s Storage) Remove(ctx context.Context, key string) error { return s.Store.Remove(ctx, key) }

func (s Storage) Put(ctx context.Context, key string, body []byte, contentType string) error {
	return s.Store.Put(ctx, key, body, contentType)
}
