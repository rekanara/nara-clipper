-- SPDX-License-Identifier: AGPL-3.0-only
-- Copyright (c) 2026 Rekanara Digital Labs

-- Worker queue, clip runs and analyses (M5). `worker` is global; the rest are
-- tenant tables and run inside postgres.DB.Do with app.tenant_id set.

-- name: CreateWorker :one
INSERT INTO worker (id, tenant_id, name, token_hash, created_by) VALUES ($1, $2, $3, $4, $5) RETURNING *;

-- name: WorkerByTokenHash :one
SELECT * FROM worker WHERE token_hash = $1;

-- name: GetWorker :one
SELECT * FROM worker WHERE id = $1;

-- name: RegisterWorker :exec
UPDATE worker SET capabilities = sqlc.arg(capabilities), engine_version = sqlc.arg(engine_version), status = 'ONLINE', last_seen_at = now()
WHERE id = sqlc.arg(id);

-- name: TouchWorker :exec
UPDATE worker SET status = 'ONLINE', last_seen_at = now() WHERE id = $1;

-- name: SetWorkerJob :exec
UPDATE worker SET job_id = sqlc.narg(job_id), job_tenant_id = sqlc.narg(job_tenant_id) WHERE id = sqlc.arg(id);

-- name: ClearWorkerJob :exec
UPDATE worker SET job_id = NULL, job_tenant_id = NULL WHERE job_id = $1;

-- name: ListWorkers :many
SELECT * FROM worker WHERE tenant_id IS NULL OR tenant_id = $1 ORDER BY created_at;

-- name: DeleteWorker :one
DELETE FROM worker WHERE id = sqlc.arg(id) AND (tenant_id IS NULL OR tenant_id = sqlc.arg(tenant_id)) RETURNING *;

-- name: MarkStaleWorkers :many
UPDATE worker SET status = 'OFFLINE' WHERE status = 'ONLINE' AND last_seen_at < now() - make_interval(secs => sqlc.arg(after_s)::int) RETURNING *;

-- name: CountOnlineWorkers :one
SELECT count(*) FROM worker WHERE status = 'ONLINE';

-- name: CountWorkersWith :one
SELECT count(*) FROM worker WHERE status = 'ONLINE' AND (tenant_id IS NULL OR tenant_id = sqlc.arg(tenant_id)) AND capabilities->'kinds' @> to_jsonb(sqlc.arg(kind)::text);

-- name: InsertJob :execrows
INSERT INTO jobs (id, tenant_id, kind, params, priority, run_id, analysis_id, source_id, clip_id, chunk_index, dedup_key)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11)
ON CONFLICT (tenant_id, dedup_key) WHERE dedup_key IS NOT NULL AND status NOT IN ('FAILED', 'CANCELED') DO NOTHING;

-- Fair order: priority, plus one point per 10 minutes waited (PRD 6.5).
-- name: ClaimJob :one
UPDATE jobs SET status = 'CLAIMED', worker_id = sqlc.arg(worker_id), lease_until = now() + make_interval(secs => sqlc.arg(lease_s)::int),
    attempts = attempts + 1, started_at = now(), progress = 0
WHERE id = (
    SELECT j.id FROM jobs j
    WHERE j.status = 'QUEUED' AND j.kind = ANY(sqlc.arg(kinds)::text[]) AND j.run_after <= now()
        AND (j.params->>'needs' IS NULL OR j.params->>'needs' = ANY(sqlc.arg(kinds)::text[]))
    ORDER BY j.priority + extract(epoch FROM now() - j.created_at) / 600 DESC, j.created_at
    FOR UPDATE SKIP LOCKED LIMIT 1
)
RETURNING *;

-- name: GetJob :one
SELECT * FROM jobs WHERE id = $1;

-- name: LockJob :one
SELECT * FROM jobs WHERE id = $1 FOR UPDATE;

-- name: HeartbeatJob :one
UPDATE jobs SET status = 'RUNNING', progress = sqlc.arg(progress), lease_until = now() + make_interval(secs => sqlc.arg(lease_s)::int)
WHERE id = sqlc.arg(id) AND worker_id = sqlc.arg(worker_id) AND status IN ('CLAIMED', 'RUNNING')
RETURNING lease_until, cancel_requested;

-- name: FinishJob :exec
UPDATE jobs SET status = sqlc.arg(status), result = sqlc.narg(result), error_code = sqlc.narg(error_code), error = sqlc.narg(error),
    progress = CASE WHEN sqlc.arg(status) = 'SUCCEEDED' THEN 1 ELSE progress END, lease_until = NULL, finished_at = now()
WHERE id = sqlc.arg(id);

-- name: RequeueJob :exec
UPDATE jobs SET status = 'QUEUED', worker_id = NULL, lease_until = NULL, progress = 0, error_code = sqlc.narg(error_code), error = sqlc.narg(error),
    run_after = now() + make_interval(secs => sqlc.arg(delay_s)::int), attempts = attempts - sqlc.arg(refund)::int
WHERE id = sqlc.arg(id);

-- name: ResetJob :exec
UPDATE jobs SET status = 'QUEUED', worker_id = NULL, lease_until = NULL, progress = 0, attempts = 0, cancel_requested = false,
    error_code = NULL, error = NULL, result = NULL, run_after = now(), started_at = NULL, finished_at = NULL
WHERE id = $1;

-- name: ExpiredLeases :many
SELECT * FROM jobs WHERE status IN ('CLAIMED', 'RUNNING') AND lease_until < now() ORDER BY lease_until LIMIT 100 FOR UPDATE SKIP LOCKED;

-- name: SucceededStages :many
SELECT dedup_key::text FROM jobs WHERE analysis_id = $1 AND status = 'SUCCEEDED' AND dedup_key IS NOT NULL;

-- name: CancelQueuedJobs :execrows
UPDATE jobs SET status = 'CANCELED', finished_at = now()
WHERE status = 'QUEUED' AND (run_id = sqlc.narg(run_id) OR analysis_id = sqlc.narg(analysis_id));

-- name: RequestCancelJobs :execrows
UPDATE jobs SET cancel_requested = true
WHERE status IN ('CLAIMED', 'RUNNING') AND (run_id = sqlc.narg(run_id) OR analysis_id = sqlc.narg(analysis_id));

-- llm.write touches no file and its late result is dropped, so nothing waits for it.
-- name: CountActiveJobs :one
SELECT count(*) FROM jobs WHERE status IN ('QUEUED', 'CLAIMED', 'RUNNING') AND kind <> 'llm.write' AND (run_id = sqlc.narg(run_id) OR analysis_id = sqlc.narg(analysis_id));

-- name: StageJobs :many
SELECT kind, status, progress, chunk_index FROM jobs
WHERE (run_id = sqlc.narg(run_id) OR analysis_id = sqlc.narg(analysis_id)
   OR (source_id = sqlc.narg(source_id) AND kind = 'source.download')) AND status NOT IN ('FAILED', 'CANCELED');

-- name: ListJobs :many
SELECT * FROM jobs
WHERE (sqlc.narg(status)::text IS NULL OR status = sqlc.narg(status)) AND (sqlc.narg(kind)::text IS NULL OR kind = sqlc.narg(kind))
  AND (sqlc.narg(run_id)::text IS NULL OR run_id = sqlc.narg(run_id))
ORDER BY created_at DESC LIMIT sqlc.arg(lim) OFFSET sqlc.arg(off);

-- name: CountJobs :one
SELECT count(*) FROM jobs
WHERE (sqlc.narg(status)::text IS NULL OR status = sqlc.narg(status)) AND (sqlc.narg(kind)::text IS NULL OR kind = sqlc.narg(kind))
  AND (sqlc.narg(run_id)::text IS NULL OR run_id = sqlc.narg(run_id));

-- name: QueueStats :many
SELECT kind, status, count(*) AS n FROM jobs WHERE status IN ('QUEUED', 'CLAIMED', 'RUNNING') GROUP BY kind, status;

-- name: OldestQueuedAt :many
SELECT created_at FROM jobs WHERE status = 'QUEUED' ORDER BY created_at LIMIT 1;

-- name: InsertAnalysis :exec
INSERT INTO analysis (id, tenant_id, source_id, engine_version) VALUES ($1, $2, $3, $4) ON CONFLICT DO NOTHING;

-- name: LockAnalysisBySource :one
SELECT * FROM analysis WHERE source_id = $1 AND engine_version = $2 FOR UPDATE;

-- name: LockAnalysis :one
SELECT * FROM analysis WHERE id = $1 FOR UPDATE;

-- name: GetAnalysis :one
SELECT * FROM analysis WHERE id = $1;

-- name: UpdateAnalysis :exec
UPDATE analysis SET status = sqlc.arg(status), chunks = sqlc.narg(chunks), spans = sqlc.narg(spans), duration_ms = sqlc.narg(duration_ms), language = sqlc.narg(language),
    warnings = sqlc.arg(warnings), error = sqlc.narg(error), updated_at = now()
WHERE id = sqlc.arg(id);

-- name: RunningAnalysesOnSource :many
SELECT id FROM analysis WHERE source_id = $1 AND status = 'RUNNING';

-- name: InsertRun :one
INSERT INTO clip_run (id, tenant_id, owner_id, source_id, idempotency_key, settings, parent_run_id) VALUES ($1, $2, $3, $4, $5, $6, $7)
ON CONFLICT (owner_id, idempotency_key) DO NOTHING
RETURNING *;

-- name: RunByKey :one
SELECT * FROM clip_run WHERE owner_id = $1 AND idempotency_key = $2;

-- name: GetRun :one
SELECT * FROM clip_run WHERE id = $1;

-- name: LockRun :one
SELECT * FROM clip_run WHERE id = $1 FOR UPDATE;

-- name: UpdateRun :exec
UPDATE clip_run SET status = sqlc.arg(status), analysis_id = sqlc.narg(analysis_id), source_id = sqlc.arg(source_id), warnings = sqlc.arg(warnings),
    error = sqlc.narg(error), started_at = sqlc.narg(started_at), finished_at = sqlc.narg(finished_at),
    bundle_hash = sqlc.narg(bundle_hash), bundle_key = sqlc.narg(bundle_key), bundle_at = sqlc.narg(bundle_at)
WHERE id = sqlc.arg(id);

-- name: QueuedRuns :many
SELECT * FROM clip_run WHERE status = 'QUEUED' ORDER BY created_at LIMIT 500;

-- name: ActiveRunsByOwner :many
SELECT owner_id, count(*) AS n FROM clip_run
WHERE status IN ('PREPARING', 'TRANSCRIBING', 'ANALYZING', 'SELECTING', 'RENDERING', 'CANCELING') GROUP BY owner_id;

-- name: ActiveRunIDs :many
SELECT id FROM clip_run
WHERE status IN ('PREPARING', 'TRANSCRIBING', 'ANALYZING', 'SELECTING', 'RENDERING', 'CANCELING')
  AND (analysis_id = sqlc.narg(analysis_id) OR source_id = sqlc.narg(source_id));

-- name: ListRuns :many
-- Uploads get no duration on the source row (only downloads report one); the analysis knows it after prepare.
SELECT sqlc.embed(r), s.filename AS source_name, s.kind AS source_kind,
    COALESCE(s.duration_ms, (SELECT a.duration_ms FROM analysis a WHERE a.id = r.analysis_id)) AS source_duration_ms,
    (SELECT count(*) FROM run_clip c WHERE c.run_id = r.id AND c.status = 'READY')::int AS clips_ready,
    (SELECT count(*) FROM run_clip c WHERE c.run_id = r.id)::int AS clips_total
FROM clip_run r JOIN source s ON s.id = r.source_id
WHERE r.owner_id = sqlc.arg(owner_id) AND (sqlc.narg(statuses)::text[] IS NULL OR r.status = ANY(sqlc.narg(statuses)::text[]))
ORDER BY r.created_at DESC LIMIT sqlc.arg(lim) OFFSET sqlc.arg(off);

-- name: CountRuns :one
SELECT count(*) FROM clip_run
WHERE owner_id = sqlc.arg(owner_id) AND (sqlc.narg(statuses)::text[] IS NULL OR status = ANY(sqlc.narg(statuses)::text[]));

-- name: DeleteRun :exec
DELETE FROM clip_run WHERE id = $1;

-- name: ExpiredBundles :many
SELECT id, bundle_key FROM clip_run WHERE bundle_at < $1 AND bundle_key IS NOT NULL LIMIT 500;

-- name: ClearBundle :exec
UPDATE clip_run SET bundle_hash = NULL, bundle_key = NULL, bundle_at = NULL WHERE id = $1;

-- name: JobByDedup :one
SELECT * FROM jobs WHERE dedup_key = $1 ORDER BY created_at DESC LIMIT 1;

-- name: InsertRunClip :exec
INSERT INTO run_clip (id, tenant_id, run_id, rank, start_ms, end_ms, score, title, reason, hashtags, method, recipe, status, error, warnings, model, hook)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, $17);

-- name: ListRunClips :many
SELECT * FROM run_clip WHERE run_id = $1 ORDER BY rank;

-- name: GetRunClip :one
SELECT * FROM run_clip WHERE id = $1;

-- name: UpdateRunClip :exec
UPDATE run_clip SET status = sqlc.arg(status), video_key = sqlc.narg(video_key), srt_key = sqlc.narg(srt_key), duration_ms = sqlc.narg(duration_ms),
    size_bytes = sqlc.narg(size_bytes), warnings = sqlc.arg(warnings), error = sqlc.narg(error)
WHERE id = sqlc.arg(id);

-- name: InsertOutbox :exec
INSERT INTO outbox_event (id, tenant_id, type, payload) VALUES ($1, $2, $3, $4);

-- name: PendingOutbox :many
UPDATE outbox_event SET dispatched_at = now()
WHERE id IN (SELECT o.id FROM outbox_event o WHERE o.dispatched_at IS NULL ORDER BY o.created_at LIMIT 100 FOR UPDATE SKIP LOCKED)
RETURNING *;

-- name: SourceDownloaded :exec
UPDATE source SET status = 'READY', sha256 = sqlc.arg(sha256), size_bytes = sqlc.arg(size_bytes), duration_ms = sqlc.narg(duration_ms),
    filename = sqlc.narg(filename), storage_key = sqlc.arg(storage_key), error_code = NULL, updated_at = now()
WHERE id = sqlc.arg(id);

-- name: SetSourceStatus :exec
UPDATE source SET status = sqlc.arg(status), error_code = sqlc.narg(error_code), updated_at = now() WHERE id = sqlc.arg(id);

-- name: RequestCancelJob :execrows
UPDATE jobs SET cancel_requested = true WHERE id = $1 AND status IN ('CLAIMED', 'RUNNING');

-- name: TranscribeModel :many
SELECT coalesce(result->>'model', '')::text FROM jobs
WHERE analysis_id = $1 AND kind = 'analysis.transcribe' AND status = 'SUCCEEDED' AND result ? 'model' LIMIT 1;

-- Clip editor (M11, D56).

-- name: LockRunClip :one
SELECT * FROM run_clip WHERE id = $1 FOR UPDATE;

-- name: SetRunClipRecipe :exec
UPDATE run_clip SET recipe = sqlc.arg(recipe), version = sqlc.arg(version), title = sqlc.arg(title), status = sqlc.arg(status),
    start_ms = sqlc.arg(start_ms), end_ms = sqlc.arg(end_ms), duration_ms = sqlc.narg(duration_ms), error = NULL, warnings = sqlc.arg(warnings)
WHERE id = sqlc.arg(id);

-- name: InsertClipVersion :exec
INSERT INTO run_clip_version (tenant_id, clip_id, version, recipe, refit, created_by, base) VALUES ($1, $2, $3, $4, $5, $6, $7);

-- name: GetClipVersion :one
SELECT * FROM run_clip_version WHERE clip_id = $1 AND version = $2;

-- name: SetClipVersionRecipe :exec
UPDATE run_clip_version SET recipe = $3, refit = false WHERE clip_id = $1 AND version = $2;

-- name: ListClipVersions :many
SELECT v.version, v.refit, v.created_by, v.created_at, u.full_name AS created_by_name
FROM run_clip_version v LEFT JOIN "user" u ON u.id = v.created_by
WHERE v.clip_id = $1 ORDER BY v.version DESC LIMIT 200;

-- name: BaseClipVersion :one
SELECT * FROM run_clip_version WHERE clip_id = $1 AND version < $2 AND NOT refit ORDER BY version DESC LIMIT 1;

-- name: CancelClipJobs :exec
UPDATE jobs SET
    status = CASE WHEN status = 'QUEUED' THEN 'CANCELED' ELSE status END,
    finished_at = CASE WHEN status = 'QUEUED' THEN now() ELSE finished_at END,
    cancel_requested = cancel_requested OR status IN ('CLAIMED', 'RUNNING')
WHERE clip_id = $1 AND status IN ('QUEUED', 'CLAIMED', 'RUNNING');

-- name: SetClipDraft :exec
UPDATE run_clip SET draft = sqlc.narg(draft), draft_rev = sqlc.arg(draft_rev) WHERE id = sqlc.arg(id);

-- name: SetClipText :exec
UPDATE run_clip SET text = sqlc.arg(text), text_status = 'READY', text_error = NULL WHERE id = sqlc.arg(id) AND run_id = sqlc.arg(run_id);

-- name: PendClipTexts :exec
UPDATE run_clip SET text_status = 'PENDING', text_error = NULL WHERE run_id = sqlc.arg(run_id) AND id = ANY(sqlc.arg(ids)::text[]);

-- ids NULL: every clip of the run.
-- name: FailClipTexts :exec
UPDATE run_clip SET text_status = 'FAILED', text_error = sqlc.arg(error)::text
WHERE run_id = sqlc.arg(run_id) AND text_status = 'PENDING' AND (sqlc.narg(ids)::text[] IS NULL OR id = ANY(sqlc.narg(ids)::text[]));

-- name: DeleteRunClip :exec
DELETE FROM run_clip WHERE id = $1;

-- The same bytes uploaded again return the stored row (DO UPDATE so RETURNING has one).
-- name: InsertWatermark :one
INSERT INTO watermark (id, tenant_id, name, sha256, storage_key, size_bytes, created_by) VALUES ($1, $2, $3, $4, $5, $6, $7)
ON CONFLICT (tenant_id, sha256) DO UPDATE SET name = EXCLUDED.name
RETURNING *;

-- name: GetWatermark :one
SELECT * FROM watermark WHERE id = $1;

-- name: ListWatermarks :many
SELECT * FROM watermark ORDER BY created_at DESC LIMIT 50;

-- How far the live renders of a run are, by clip.
-- name: ClipProgress :many
SELECT clip_id::text AS clip_id, progress FROM jobs
WHERE run_id = $1 AND clip_id IS NOT NULL AND kind = 'render.final' AND status IN ('CLAIMED', 'RUNNING') AND NOT cancel_requested;
