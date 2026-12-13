-- SPDX-License-Identifier: AGPL-3.0-only
-- Copyright (c) 2026 Rekanara

-- Tenant tables: every query runs inside postgres.DB.Do with app.tenant_id
-- set, so RLS scopes them; tenant_id is still written explicitly.

-- name: ListWorkspaceIDs :many
SELECT id FROM workspace ORDER BY id;

-- name: CreateUploadSession :one
INSERT INTO upload_session (id, tenant_id, owner_id, filename, size_bytes, part_size, sha256, storage_key, s3_upload_id, expires_at)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10)
RETURNING *;

-- name: GetUploadSession :one
SELECT * FROM upload_session WHERE id = $1 AND owner_id = $2;

-- name: SetUploadStatus :execrows
UPDATE upload_session SET status = sqlc.arg(status) WHERE id = sqlc.arg(id) AND status = 'OPEN';

-- name: ExpiredUploads :many
SELECT * FROM upload_session WHERE status = 'OPEN' AND expires_at < now() LIMIT 500;

-- name: UploadKeyKnown :one
SELECT EXISTS (SELECT 1 FROM upload_session WHERE storage_key = $1 AND status = 'OPEN');

-- name: CreateSource :one
INSERT INTO source (id, tenant_id, owner_id, kind, status, filename, url, video_id, sha256, size_bytes, storage_key, rights_confirmed_by, rights_confirmed_at, expires_at)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14)
ON CONFLICT DO NOTHING
RETURNING *;

-- name: GetSource :one
SELECT * FROM source WHERE id = $1;

-- name: SourceBySha :one
SELECT * FROM source WHERE sha256 = $1 AND status NOT IN ('ARCHIVED', 'FAILED');

-- name: SourceByVideo :one
SELECT * FROM source WHERE video_id = $1 AND status NOT IN ('ARCHIVED', 'FAILED');

-- name: CountActiveDownloads :one
SELECT count(*) FROM source WHERE owner_id = $1 AND status = 'DOWNLOADING';

-- name: ListSources :many
SELECT * FROM source ORDER BY created_at DESC, id DESC LIMIT sqlc.arg(lim) OFFSET sqlc.arg(off);

-- name: CountSources :one
SELECT count(*) FROM source;

-- name: ExpiredSources :many
SELECT * FROM source WHERE status <> 'ARCHIVED' AND expires_at < now() LIMIT 500;

-- name: ArchiveSource :exec
UPDATE source SET status = 'ARCHIVED', storage_key = NULL, updated_at = now() WHERE id = $1;

-- name: SourceKeyKnown :one
SELECT EXISTS (SELECT 1 FROM source WHERE storage_key = $1);

-- name: StorageUsedBytes :one
SELECT coalesce(sum(size_bytes), 0)::bigint FROM source WHERE storage_key IS NOT NULL;

-- name: GetAIProvider :one
SELECT * FROM ai_provider WHERE tenant_id = $1;

-- name: UpsertAIProvider :one
INSERT INTO ai_provider (tenant_id, protocol, base_url, api_key_enc, api_key_hint, models, updated_at)
VALUES ($1, $2, $3, $4, $5, $6, now())
ON CONFLICT (tenant_id) DO UPDATE SET protocol = EXCLUDED.protocol, base_url = EXCLUDED.base_url,
    api_key_enc = EXCLUDED.api_key_enc, api_key_hint = EXCLUDED.api_key_hint, models = EXCLUDED.models, updated_at = now()
RETURNING *;

-- name: HasUsers :one
SELECT EXISTS (SELECT 1 FROM "user" WHERE deleted_at IS NULL);

-- name: AdvisoryXactLock :exec
SELECT pg_advisory_xact_lock($1);

-- name: AnalysisKnown :one
SELECT EXISTS (SELECT 1 FROM analysis WHERE id = $1);

-- name: RunBundleKey :one
-- found=false: the run is gone; bundle_key: the ZIP the run still points at.
SELECT true AS found, bundle_key FROM clip_run WHERE id = $1;
