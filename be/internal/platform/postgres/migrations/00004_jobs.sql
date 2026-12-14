-- SPDX-License-Identifier: AGPL-3.0-only
-- Copyright (c) 2026 Rekanara Digital Labs

-- +goose Up

-- Workers are installation-level (PRD 2): tenant_id NULL = shared worker for
-- every workspace, else it serves only that workspace. One process = one
-- token = at most one job, so the held lease lives on the row.
CREATE TABLE "worker" (
    "id" TEXT NOT NULL,
    "tenant_id" TEXT REFERENCES "workspace"("id"),
    "name" TEXT NOT NULL,
    "token_hash" TEXT NOT NULL,
    "capabilities" JSONB NOT NULL DEFAULT '{}',
    "engine_version" TEXT,
    "status" TEXT NOT NULL DEFAULT 'NEW' CHECK ("status" IN ('NEW', 'ONLINE', 'OFFLINE')),
    "last_seen_at" TIMESTAMPTZ(3),
    "job_id" TEXT,
    "job_tenant_id" TEXT,
    "created_by" TEXT REFERENCES "user"("id") ON DELETE SET NULL,
    "created_at" TIMESTAMPTZ(3) NOT NULL DEFAULT CURRENT_TIMESTAMP,
    CONSTRAINT "worker_pkey" PRIMARY KEY ("id")
);
CREATE UNIQUE INDEX "worker_token_hash_key" ON "worker" ("token_hash");

-- One analysis per source per engine line, reused by every run (PRD 5.1).
CREATE TABLE "analysis" (
    "id" TEXT NOT NULL,
    "tenant_id" TEXT NOT NULL REFERENCES "workspace"("id"),
    "source_id" TEXT NOT NULL REFERENCES "source"("id") ON DELETE CASCADE,
    "engine_version" TEXT NOT NULL,
    "status" TEXT NOT NULL DEFAULT 'RUNNING' CHECK ("status" IN ('RUNNING', 'READY', 'FAILED', 'CANCELED')),
    "chunks" INT,
    "spans" JSONB,
    "duration_ms" BIGINT,
    "language" TEXT,
    "warnings" JSONB NOT NULL DEFAULT '[]',
    "error" TEXT,
    "created_at" TIMESTAMPTZ(3) NOT NULL DEFAULT CURRENT_TIMESTAMP,
    "updated_at" TIMESTAMPTZ(3) NOT NULL DEFAULT CURRENT_TIMESTAMP,
    CONSTRAINT "analysis_pkey" PRIMARY KEY ("id")
);
CREATE UNIQUE INDEX "analysis_source_engine_key" ON "analysis" ("source_id", "engine_version");

CREATE TABLE "clip_run" (
    "id" TEXT NOT NULL,
    "tenant_id" TEXT NOT NULL REFERENCES "workspace"("id"),
    "owner_id" TEXT NOT NULL REFERENCES "user"("id"),
    "source_id" TEXT NOT NULL REFERENCES "source"("id") ON DELETE CASCADE,
    "analysis_id" TEXT REFERENCES "analysis"("id"),
    "idempotency_key" TEXT NOT NULL,
    "settings" JSONB NOT NULL,
    "status" TEXT NOT NULL DEFAULT 'QUEUED' CHECK ("status" IN ('QUEUED', 'PREPARING', 'TRANSCRIBING', 'ANALYZING', 'SELECTING', 'RENDERING', 'DONE', 'DONE_WITH_WARNINGS', 'FAILED', 'CANCELING', 'CANCELED')),
    "warnings" JSONB NOT NULL DEFAULT '[]',
    "error" TEXT,
    "created_at" TIMESTAMPTZ(3) NOT NULL DEFAULT CURRENT_TIMESTAMP,
    "started_at" TIMESTAMPTZ(3),
    "finished_at" TIMESTAMPTZ(3),
    CONSTRAINT "clip_run_pkey" PRIMARY KEY ("id")
);
CREATE UNIQUE INDEX "clip_run_owner_idempotency_key" ON "clip_run" ("owner_id", "idempotency_key");
CREATE INDEX "clip_run_tenant_status_idx" ON "clip_run" ("tenant_id", "status", "created_at");
CREATE INDEX "clip_run_source_id_idx" ON "clip_run" ("source_id");
CREATE INDEX "clip_run_analysis_id_idx" ON "clip_run" ("analysis_id");

CREATE TABLE "run_clip" (
    "id" TEXT NOT NULL,
    "tenant_id" TEXT NOT NULL REFERENCES "workspace"("id"),
    "run_id" TEXT NOT NULL REFERENCES "clip_run"("id") ON DELETE CASCADE,
    "rank" INT NOT NULL,
    "start_ms" BIGINT NOT NULL,
    "end_ms" BIGINT NOT NULL,
    "score" DOUBLE PRECISION NOT NULL,
    "title" TEXT NOT NULL,
    "reason" TEXT NOT NULL,
    "hashtags" TEXT[] NOT NULL DEFAULT '{}',
    "method" TEXT NOT NULL,
    "recipe" JSONB NOT NULL,
    "status" TEXT NOT NULL DEFAULT 'PENDING' CHECK ("status" IN ('PENDING', 'RENDERING', 'READY', 'FAILED')),
    "video_key" TEXT,
    "srt_key" TEXT,
    "duration_ms" BIGINT,
    "size_bytes" BIGINT,
    "warnings" JSONB NOT NULL DEFAULT '[]',
    "error" TEXT,
    CONSTRAINT "run_clip_pkey" PRIMARY KEY ("id"),
    CONSTRAINT "run_clip_range" CHECK ("end_ms" > "start_ms" AND "start_ms" >= 0)
);
CREATE UNIQUE INDEX "run_clip_run_rank_key" ON "run_clip" ("run_id", "rank");

-- The worker queue (PRD 5.1, 6.2). The jobs module is its only writer.
CREATE TABLE "jobs" (
    "id" TEXT NOT NULL,
    "tenant_id" TEXT NOT NULL REFERENCES "workspace"("id"),
    "kind" TEXT NOT NULL,
    "params" JSONB NOT NULL DEFAULT '{}',
    "priority" INT NOT NULL DEFAULT 0,
    "status" TEXT NOT NULL DEFAULT 'QUEUED' CHECK ("status" IN ('QUEUED', 'CLAIMED', 'RUNNING', 'SUCCEEDED', 'FAILED', 'CANCELED')),
    "worker_id" TEXT REFERENCES "worker"("id") ON DELETE SET NULL,
    "lease_until" TIMESTAMPTZ(3),
    "run_after" TIMESTAMPTZ(3) NOT NULL DEFAULT CURRENT_TIMESTAMP,
    "attempts" INT NOT NULL DEFAULT 0,
    "max_attempts" INT NOT NULL DEFAULT 3,
    "cancel_requested" BOOLEAN NOT NULL DEFAULT false,
    "run_id" TEXT REFERENCES "clip_run"("id") ON DELETE CASCADE,
    "analysis_id" TEXT REFERENCES "analysis"("id") ON DELETE CASCADE,
    "source_id" TEXT REFERENCES "source"("id") ON DELETE CASCADE,
    "clip_id" TEXT REFERENCES "run_clip"("id") ON DELETE CASCADE,
    "chunk_index" INT,
    "dedup_key" TEXT,
    "progress" REAL NOT NULL DEFAULT 0,
    "error_code" TEXT,
    "error" TEXT,
    "result" JSONB,
    "created_at" TIMESTAMPTZ(3) NOT NULL DEFAULT CURRENT_TIMESTAMP,
    "started_at" TIMESTAMPTZ(3),
    "finished_at" TIMESTAMPTZ(3),
    CONSTRAINT "jobs_pkey" PRIMARY KEY ("id")
);
-- A stage is queued at most once while alive or done; failed/canceled ones can be redone.
CREATE UNIQUE INDEX "jobs_dedup_key" ON "jobs" ("tenant_id", "dedup_key") WHERE "dedup_key" IS NOT NULL AND "status" NOT IN ('FAILED', 'CANCELED');
CREATE INDEX "jobs_claim_idx" ON "jobs" ("tenant_id", "kind", "run_after") WHERE "status" = 'QUEUED';
CREATE INDEX "jobs_lease_idx" ON "jobs" ("tenant_id", "lease_until") WHERE "status" IN ('CLAIMED', 'RUNNING');
CREATE INDEX "jobs_run_id_idx" ON "jobs" ("run_id");
CREATE INDEX "jobs_analysis_id_idx" ON "jobs" ("analysis_id");
CREATE INDEX "jobs_source_id_idx" ON "jobs" ("source_id");
CREATE INDEX "jobs_clip_id_idx" ON "jobs" ("clip_id");
CREATE INDEX "jobs_worker_id_idx" ON "jobs" ("worker_id");
CREATE INDEX "jobs_tenant_created_idx" ON "jobs" ("tenant_id", "created_at" DESC);

-- Internal events (PRD 6.1), written in the transaction that causes them.
CREATE TABLE "outbox_event" (
    "id" TEXT NOT NULL,
    "tenant_id" TEXT NOT NULL REFERENCES "workspace"("id"),
    "type" TEXT NOT NULL,
    "payload" JSONB NOT NULL,
    "created_at" TIMESTAMPTZ(3) NOT NULL DEFAULT CURRENT_TIMESTAMP,
    "dispatched_at" TIMESTAMPTZ(3),
    CONSTRAINT "outbox_event_pkey" PRIMARY KEY ("id")
);
CREATE INDEX "outbox_event_pending_idx" ON "outbox_event" ("tenant_id", "created_at") WHERE "dispatched_at" IS NULL;

ALTER TABLE "analysis" ENABLE ROW LEVEL SECURITY;
ALTER TABLE "clip_run" ENABLE ROW LEVEL SECURITY;
ALTER TABLE "run_clip" ENABLE ROW LEVEL SECURITY;
ALTER TABLE "jobs" ENABLE ROW LEVEL SECURITY;
ALTER TABLE "outbox_event" ENABLE ROW LEVEL SECURITY;
CREATE POLICY "tenant_isolation" ON "analysis" USING ("tenant_id" = current_setting('app.tenant_id')::uuid::text) WITH CHECK ("tenant_id" = current_setting('app.tenant_id')::uuid::text);
CREATE POLICY "tenant_isolation" ON "clip_run" USING ("tenant_id" = current_setting('app.tenant_id')::uuid::text) WITH CHECK ("tenant_id" = current_setting('app.tenant_id')::uuid::text);
CREATE POLICY "tenant_isolation" ON "run_clip" USING ("tenant_id" = current_setting('app.tenant_id')::uuid::text) WITH CHECK ("tenant_id" = current_setting('app.tenant_id')::uuid::text);
CREATE POLICY "tenant_isolation" ON "jobs" USING ("tenant_id" = current_setting('app.tenant_id')::uuid::text) WITH CHECK ("tenant_id" = current_setting('app.tenant_id')::uuid::text);
CREATE POLICY "tenant_isolation" ON "outbox_event" USING ("tenant_id" = current_setting('app.tenant_id')::uuid::text) WITH CHECK ("tenant_id" = current_setting('app.tenant_id')::uuid::text);

-- +goose Down
DROP TABLE "outbox_event";
DROP TABLE "jobs";
DROP TABLE "run_clip";
DROP TABLE "clip_run";
DROP TABLE "analysis";
DROP TABLE "worker";
