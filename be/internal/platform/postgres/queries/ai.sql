-- AI connections and the model chain (decision D50). Tenant rows: RLS scopes every query.

-- name: ListAIConnections :many
SELECT * FROM ai_connection ORDER BY created_at, id;

-- name: GetAIConnection :one
SELECT * FROM ai_connection WHERE id = $1;

-- name: CountAIConnections :one
SELECT count(*)::int FROM ai_connection;

-- name: InsertAIConnection :one
INSERT INTO ai_connection (id, tenant_id, name, protocol, base_url, api_key_enc, api_key_hint)
VALUES ($1, $2, $3, $4, $5, $6, $7)
RETURNING *;

-- name: UpdateAIConnection :one
UPDATE ai_connection SET name = $2, protocol = $3, base_url = $4, api_key_enc = $5, api_key_hint = $6,
    test_status = NULL, test_at = NULL, test_ms = NULL, test_model = NULL, test_error = NULL, updated_at = now()
WHERE id = $1
RETURNING *;

-- name: DeleteAIConnection :execrows
DELETE FROM ai_connection WHERE id = $1;

-- name: SetAIConnectionTest :exec
UPDATE ai_connection SET test_status = sqlc.arg(status), test_at = now(), test_ms = sqlc.narg(ms),
    test_model = sqlc.narg(model), test_error = sqlc.narg(error)
WHERE id = sqlc.arg(id);

-- name: ListAIModels :many
SELECT * FROM ai_model ORDER BY task, priority, created_at, id;

-- name: GetAIModel :one
SELECT * FROM ai_model WHERE id = $1;

-- name: CountAIModels :one
SELECT count(*)::int FROM ai_model;

-- name: InsertAIModel :one
INSERT INTO ai_model (id, tenant_id, connection_id, task, model, priority, enabled)
VALUES ($1, $2, $3, $4, $5, $6, $7)
RETURNING *;

-- name: UpdateAIModel :one
UPDATE ai_model SET connection_id = $2, model = $3, priority = $4, enabled = $5, updated_at = now()
WHERE id = $1
RETURNING *;

-- name: DeleteAIModel :execrows
DELETE FROM ai_model WHERE id = $1;

-- name: AIChain :many
-- Enabled models for a task: by priority, least recently used first inside a priority (round robin).
SELECT m.id, m.model, c.protocol, c.base_url, c.api_key_enc
FROM ai_model m JOIN ai_connection c ON c.id = m.connection_id
WHERE m.task = $1 AND m.enabled
ORDER BY m.priority, m.last_used_at NULLS FIRST, m.created_at, m.id;

-- name: TouchAIModel :exec
UPDATE ai_model SET last_used_at = clock_timestamp() WHERE id = $1;
