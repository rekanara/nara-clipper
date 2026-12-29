-- SPDX-License-Identifier: AGPL-3.0-only
-- Copyright (c) 2026 Rekanara Digital Labs

-- +goose Up

-- The sentence the engine suggests to open the clip with (M15, decision D63):
-- {start_ms, end_ms, text} in source time. The one in use is in the recipe.
ALTER TABLE "run_clip" ADD COLUMN "hook" JSONB;

-- +goose Down
ALTER TABLE "run_clip" DROP COLUMN "hook";
