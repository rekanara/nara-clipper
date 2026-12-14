-- SPDX-License-Identifier: AGPL-3.0-only
-- Copyright (c) 2026 Rekanara Digital Labs

-- +goose Up

-- Several AI connections per workspace and an ordered model chain per task
-- (decision D50). Same priority = round robin, lower priority = fallback.
CREATE TABLE "ai_connection" (
    "id" TEXT NOT NULL,
    "tenant_id" TEXT NOT NULL REFERENCES "workspace"("id"),
    "name" TEXT NOT NULL,
    "protocol" TEXT NOT NULL CHECK ("protocol" IN ('claude', 'openai')),
    "base_url" TEXT,
    "api_key_enc" TEXT,
    "api_key_hint" TEXT,
    -- Last connection test, run by a worker (job llm.ping).
    "test_status" TEXT CHECK ("test_status" IN ('PENDING', 'OK', 'FAILED')),
    "test_at" TIMESTAMPTZ(3),
    "test_ms" INT,
    "test_model" TEXT,
    "test_error" TEXT,
    "created_at" TIMESTAMPTZ(3) NOT NULL DEFAULT CURRENT_TIMESTAMP,
    "updated_at" TIMESTAMPTZ(3) NOT NULL DEFAULT CURRENT_TIMESTAMP,
    CONSTRAINT "ai_connection_pkey" PRIMARY KEY ("id")
);
CREATE UNIQUE INDEX "ai_connection_name_key" ON "ai_connection" ("tenant_id", lower("name"));

CREATE TABLE "ai_model" (
    "id" TEXT NOT NULL,
    "tenant_id" TEXT NOT NULL REFERENCES "workspace"("id"),
    "connection_id" TEXT NOT NULL REFERENCES "ai_connection"("id") ON DELETE CASCADE,
    "task" TEXT NOT NULL CHECK ("task" IN ('moments')),
    "model" TEXT, -- NULL: the engine's default for the protocol
    "priority" INT NOT NULL CHECK ("priority" BETWEEN 1 AND 99),
    "enabled" BOOLEAN NOT NULL DEFAULT true,
    "last_used_at" TIMESTAMPTZ(3),
    "created_at" TIMESTAMPTZ(3) NOT NULL DEFAULT CURRENT_TIMESTAMP,
    "updated_at" TIMESTAMPTZ(3) NOT NULL DEFAULT CURRENT_TIMESTAMP,
    CONSTRAINT "ai_model_pkey" PRIMARY KEY ("id")
);
CREATE INDEX "ai_model_chain_idx" ON "ai_model" ("tenant_id", "task", "priority");
CREATE INDEX "ai_model_connection_id_idx" ON "ai_model" ("connection_id");

ALTER TABLE "ai_connection" ENABLE ROW LEVEL SECURITY;
ALTER TABLE "ai_model" ENABLE ROW LEVEL SECURITY;
CREATE POLICY "tenant_isolation" ON "ai_connection" USING ("tenant_id" = current_setting('app.tenant_id')::uuid::text) WITH CHECK ("tenant_id" = current_setting('app.tenant_id')::uuid::text);
CREATE POLICY "tenant_isolation" ON "ai_model" USING ("tenant_id" = current_setting('app.tenant_id')::uuid::text) WITH CHECK ("tenant_id" = current_setting('app.tenant_id')::uuid::text);

-- The single provider becomes one connection with one model. Not released
-- yet, so the old table goes in the same step (D50).
INSERT INTO "ai_connection" ("id", "tenant_id", "name", "protocol", "base_url", "api_key_enc", "api_key_hint", "created_at", "updated_at")
SELECT md5("tenant_id" || ':default')::uuid::text, "tenant_id", 'Default', "protocol", "base_url", "api_key_enc", "api_key_hint", "updated_at", "updated_at" FROM "ai_provider";
INSERT INTO "ai_model" ("id", "tenant_id", "connection_id", "task", "model", "priority")
SELECT md5("tenant_id" || ':moments')::uuid::text, "tenant_id", md5("tenant_id" || ':default')::uuid::text, 'moments', NULLIF("models"->>'moments', ''), 1 FROM "ai_provider";
DROP TABLE "ai_provider";

-- Which model picked each clip's moment (NULL: heuristics).
ALTER TABLE "run_clip" ADD COLUMN "model" TEXT;

-- +goose Down
ALTER TABLE "run_clip" DROP COLUMN "model";
CREATE TABLE "ai_provider" (
    "tenant_id" TEXT NOT NULL REFERENCES "workspace"("id"),
    "protocol" TEXT NOT NULL CHECK ("protocol" IN ('claude', 'openai')),
    "base_url" TEXT,
    "api_key_enc" TEXT,
    "api_key_hint" TEXT,
    "models" JSONB NOT NULL DEFAULT '{}',
    "updated_at" TIMESTAMPTZ(3) NOT NULL DEFAULT CURRENT_TIMESTAMP,
    CONSTRAINT "ai_provider_pkey" PRIMARY KEY ("tenant_id")
);
ALTER TABLE "ai_provider" ENABLE ROW LEVEL SECURITY;
CREATE POLICY "tenant_isolation" ON "ai_provider" USING ("tenant_id" = current_setting('app.tenant_id')::uuid::text) WITH CHECK ("tenant_id" = current_setting('app.tenant_id')::uuid::text);
INSERT INTO "ai_provider" ("tenant_id", "protocol", "base_url", "api_key_enc", "api_key_hint", "models")
SELECT DISTINCT ON (m."tenant_id") m."tenant_id", c."protocol", c."base_url", c."api_key_enc", c."api_key_hint",
    CASE WHEN m."model" IS NULL THEN '{}'::jsonb ELSE jsonb_build_object('moments', m."model") END
FROM "ai_model" m JOIN "ai_connection" c ON c."id" = m."connection_id"
ORDER BY m."tenant_id", m."priority", m."created_at";
DROP TABLE "ai_model";
DROP TABLE "ai_connection";
