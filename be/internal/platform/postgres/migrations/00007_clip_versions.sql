-- SPDX-License-Identifier: AGPL-3.0-only
-- Copyright (c) 2026 Rekanara Digital Labs

-- +goose Up

-- Clip editor (M11, decision D56): every save is a recipe version of the
-- clip. run_clip.recipe stays the active version; version 1 is the AI's.
-- Only the active version's video is kept, so restoring = a new version.
ALTER TABLE "run_clip" ADD COLUMN "version" INT NOT NULL DEFAULT 1;

CREATE TABLE "run_clip_version" (
    "tenant_id" TEXT NOT NULL REFERENCES "workspace"("id"),
    "clip_id" TEXT NOT NULL REFERENCES "run_clip"("id") ON DELETE CASCADE,
    "version" INT NOT NULL,
    "recipe" JSONB NOT NULL,
    -- true while recipe.refit has to finish the recipe (segments changed).
    "refit" BOOLEAN NOT NULL DEFAULT false,
    -- NULL: made by the AI (version 1).
    "created_by" TEXT REFERENCES "user"("id") ON DELETE SET NULL,
    "created_at" TIMESTAMPTZ(3) NOT NULL DEFAULT CURRENT_TIMESTAMP,
    CONSTRAINT "run_clip_version_pkey" PRIMARY KEY ("clip_id", "version"),
    CONSTRAINT "run_clip_version_positive" CHECK ("version" >= 1)
);
CREATE INDEX "run_clip_version_tenant_id_idx" ON "run_clip_version" ("tenant_id");
CREATE INDEX "run_clip_version_created_by_idx" ON "run_clip_version" ("created_by");

INSERT INTO "run_clip_version" ("tenant_id", "clip_id", "version", "recipe")
SELECT "tenant_id", "id", 1, "recipe" FROM "run_clip";

ALTER TABLE "run_clip_version" ENABLE ROW LEVEL SECURITY;
CREATE POLICY "tenant_isolation" ON "run_clip_version" USING ("tenant_id" = current_setting('app.tenant_id')::uuid::text) WITH CHECK ("tenant_id" = current_setting('app.tenant_id')::uuid::text);

-- +goose Down
DROP TABLE "run_clip_version";
ALTER TABLE "run_clip" DROP COLUMN "version";
