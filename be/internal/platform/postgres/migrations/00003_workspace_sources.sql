-- SPDX-License-Identifier: AGPL-3.0-only
-- Copyright (c) 2026 Rekanara Digital Labs

-- +goose Up

-- Runtime role. The server pool runs `SET ROLE nara_app`, so RLS applies
-- (the migration user owns the tables, and owners and superusers bypass RLS).
-- +goose StatementBegin
DO $$
BEGIN
    IF NOT EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'nara_app') THEN
        CREATE ROLE nara_app NOLOGIN;
    END IF;
END
$$;
-- +goose StatementEnd
GRANT nara_app TO CURRENT_USER;
GRANT USAGE ON SCHEMA public TO nara_app;
GRANT SELECT, INSERT, UPDATE, DELETE ON ALL TABLES IN SCHEMA public TO nara_app;
GRANT USAGE, SELECT ON ALL SEQUENCES IN SCHEMA public TO nara_app;
ALTER DEFAULT PRIVILEGES IN SCHEMA public GRANT SELECT, INSERT, UPDATE, DELETE ON TABLES TO nara_app;
ALTER DEFAULT PRIVILEGES IN SCHEMA public GRANT USAGE, SELECT ON SEQUENCES TO nara_app;

-- Workspaces are global (the tenant list itself). Phase 1 has exactly one.
CREATE TABLE "workspace" (
    "id" TEXT NOT NULL,
    "name" TEXT NOT NULL,
    "created_at" TIMESTAMPTZ(3) NOT NULL DEFAULT CURRENT_TIMESTAMP,
    CONSTRAINT "workspace_pkey" PRIMARY KEY ("id")
);
INSERT INTO "workspace" ("id", "name") VALUES ('019a0000-0000-7000-8000-0000000000a1', 'Workspace');

ALTER TABLE "audit_log" ADD COLUMN "tenant_id" TEXT;
CREATE INDEX "audit_log_tenant_id_idx" ON "audit_log" ("tenant_id");

CREATE TABLE "upload_session" (
    "id" TEXT NOT NULL,
    "tenant_id" TEXT NOT NULL REFERENCES "workspace"("id"),
    "owner_id" TEXT NOT NULL REFERENCES "user"("id") ON DELETE CASCADE,
    "filename" TEXT NOT NULL,
    "size_bytes" BIGINT NOT NULL CHECK ("size_bytes" > 0),
    "part_size" BIGINT NOT NULL,
    "sha256" TEXT NOT NULL,
    "storage_key" TEXT NOT NULL,
    "s3_upload_id" TEXT NOT NULL,
    "status" TEXT NOT NULL DEFAULT 'OPEN' CHECK ("status" IN ('OPEN', 'COMPLETED', 'ABORTED')),
    "expires_at" TIMESTAMPTZ(3) NOT NULL,
    "created_at" TIMESTAMPTZ(3) NOT NULL DEFAULT CURRENT_TIMESTAMP,
    CONSTRAINT "upload_session_pkey" PRIMARY KEY ("id")
);
CREATE INDEX "upload_session_tenant_status_idx" ON "upload_session" ("tenant_id", "status", "expires_at");
CREATE INDEX "upload_session_owner_id_idx" ON "upload_session" ("owner_id");

CREATE TABLE "source" (
    "id" TEXT NOT NULL,
    "tenant_id" TEXT NOT NULL REFERENCES "workspace"("id"),
    "owner_id" TEXT NOT NULL REFERENCES "user"("id"),
    "kind" TEXT NOT NULL CHECK ("kind" IN ('UPLOAD', 'URL')),
    "status" TEXT NOT NULL CHECK ("status" IN ('UPLOADING', 'DOWNLOADING', 'READY', 'ANALYZING', 'ANALYZED', 'FAILED', 'ARCHIVED')),
    "filename" TEXT,
    "url" TEXT,
    "video_id" TEXT,
    "sha256" TEXT,
    "size_bytes" BIGINT,
    "duration_ms" BIGINT,
    "storage_key" TEXT,
    "rights_confirmed_by" TEXT REFERENCES "user"("id"),
    "rights_confirmed_at" TIMESTAMPTZ(3),
    "error_code" TEXT,
    "expires_at" TIMESTAMPTZ(3),
    "created_at" TIMESTAMPTZ(3) NOT NULL DEFAULT CURRENT_TIMESTAMP,
    "updated_at" TIMESTAMPTZ(3) NOT NULL DEFAULT CURRENT_TIMESTAMP,
    CONSTRAINT "source_pkey" PRIMARY KEY ("id"),
    -- PRD 5.5: a link source exists only with a recorded rights confirmation.
    CONSTRAINT "source_url_rights" CHECK ("kind" <> 'URL' OR ("rights_confirmed_by" IS NOT NULL AND "rights_confirmed_at" IS NOT NULL))
);
CREATE UNIQUE INDEX "source_tenant_sha256_key" ON "source" ("tenant_id", "sha256") WHERE "sha256" IS NOT NULL AND "status" NOT IN ('ARCHIVED', 'FAILED');
CREATE UNIQUE INDEX "source_tenant_video_key" ON "source" ("tenant_id", "video_id") WHERE "video_id" IS NOT NULL AND "status" NOT IN ('ARCHIVED', 'FAILED');
CREATE INDEX "source_tenant_created_idx" ON "source" ("tenant_id", "created_at" DESC);
CREATE INDEX "source_expires_idx" ON "source" ("tenant_id", "expires_at") WHERE "status" <> 'ARCHIVED';
CREATE INDEX "source_owner_id_idx" ON "source" ("owner_id");
CREATE INDEX "source_rights_confirmed_by_idx" ON "source" ("rights_confirmed_by");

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

-- Tenant isolation. The cast makes a query without app.tenant_id fail loudly
-- instead of returning nothing (unset or reset to '' both raise).
ALTER TABLE "upload_session" ENABLE ROW LEVEL SECURITY;
ALTER TABLE "source" ENABLE ROW LEVEL SECURITY;
ALTER TABLE "ai_provider" ENABLE ROW LEVEL SECURITY;
CREATE POLICY "tenant_isolation" ON "upload_session" USING ("tenant_id" = current_setting('app.tenant_id')::uuid::text) WITH CHECK ("tenant_id" = current_setting('app.tenant_id')::uuid::text);
CREATE POLICY "tenant_isolation" ON "source" USING ("tenant_id" = current_setting('app.tenant_id')::uuid::text) WITH CHECK ("tenant_id" = current_setting('app.tenant_id')::uuid::text);
CREATE POLICY "tenant_isolation" ON "ai_provider" USING ("tenant_id" = current_setting('app.tenant_id')::uuid::text) WITH CHECK ("tenant_id" = current_setting('app.tenant_id')::uuid::text);

-- +goose Down
DROP TABLE "ai_provider";
DROP TABLE "source";
DROP TABLE "upload_session";
DROP INDEX "audit_log_tenant_id_idx";
ALTER TABLE "audit_log" DROP COLUMN "tenant_id";
DROP TABLE "workspace";
