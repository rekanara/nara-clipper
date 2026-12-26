-- SPDX-License-Identifier: AGPL-3.0-only
-- Copyright (c) 2026 Rekanara Digital Labs

-- +goose Up

-- The editor autosaves a draft next to the active version (M13, decision
-- D60); it becomes a version only when it is rendered. draft_rev locks two
-- open tabs against each other. base: the segments a version was edited on.
ALTER TABLE "run_clip" ADD COLUMN "draft" JSONB, ADD COLUMN "draft_rev" INT NOT NULL DEFAULT 0;
ALTER TABLE "run_clip_version" ADD COLUMN "base" JSONB;

CREATE TABLE "watermark" (
    "id" TEXT NOT NULL,
    "tenant_id" TEXT NOT NULL REFERENCES "workspace"("id"),
    "name" TEXT NOT NULL,
    "sha256" TEXT NOT NULL,
    "storage_key" TEXT NOT NULL,
    "size_bytes" BIGINT NOT NULL,
    "created_by" TEXT REFERENCES "user"("id") ON DELETE SET NULL,
    "created_at" TIMESTAMPTZ(3) NOT NULL DEFAULT CURRENT_TIMESTAMP,
    CONSTRAINT "watermark_pkey" PRIMARY KEY ("id"),
    CONSTRAINT "watermark_tenant_id_sha256_key" UNIQUE ("tenant_id", "sha256")
);
CREATE INDEX "watermark_created_by_idx" ON "watermark" ("created_by");

ALTER TABLE "watermark" ENABLE ROW LEVEL SECURITY;
CREATE POLICY "tenant_isolation" ON "watermark" USING ("tenant_id" = current_setting('app.tenant_id')::uuid::text) WITH CHECK ("tenant_id" = current_setting('app.tenant_id')::uuid::text);

-- +goose Down
DROP TABLE "watermark";
ALTER TABLE "run_clip_version" DROP COLUMN "base";
ALTER TABLE "run_clip" DROP COLUMN "draft", DROP COLUMN "draft_rev";
