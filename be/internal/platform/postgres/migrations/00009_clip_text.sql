-- SPDX-License-Identifier: AGPL-3.0-only
-- Copyright (c) 2026 Rekanara Digital Labs

-- +goose Up

-- Text to post a clip with, written by the workspace's AI model (M14,
-- decision D62): {titles, caption, hashtags, model}. Not part of the recipe,
-- since it is never rendered. A failed rewrite keeps the text before it.
ALTER TABLE "run_clip" ADD COLUMN "text" JSONB,
    ADD COLUMN "text_status" TEXT NOT NULL DEFAULT 'NONE' CHECK ("text_status" IN ('NONE', 'PENDING', 'READY', 'FAILED')),
    ADD COLUMN "text_error" TEXT;

-- +goose Down
ALTER TABLE "run_clip" DROP COLUMN "text_error", DROP COLUMN "text_status", DROP COLUMN "text";
