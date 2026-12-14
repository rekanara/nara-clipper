-- SPDX-License-Identifier: AGPL-3.0-only
-- Copyright (c) 2026 Rekanara Digital Labs

-- +goose Up

-- Rerun keeps a link to the run it came from (PRD 4.6), and the ZIP of a run
-- is cached by the hash of its ready clips (PRD 6.5 "Unduhan ZIP").
ALTER TABLE "clip_run"
    ADD COLUMN "parent_run_id" TEXT REFERENCES "clip_run"("id") ON DELETE SET NULL,
    ADD COLUMN "bundle_hash" TEXT,
    ADD COLUMN "bundle_key" TEXT,
    ADD COLUMN "bundle_at" TIMESTAMPTZ;
CREATE INDEX "clip_run_bundle_at_idx" ON "clip_run" ("bundle_at") WHERE "bundle_at" IS NOT NULL;

-- Live progress (PRD 6.5): every change to a run, its clips or its jobs
-- notifies "nara_run" at commit, so SSE streams on any API instance wake up.
-- Analysis-stage jobs carry no run, so they notify "a:<analysis_id>".
-- +goose StatementBegin
CREATE FUNCTION "nara_run_notify"() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF TG_TABLE_NAME = 'clip_run' THEN
        PERFORM pg_notify('nara_run', NEW.id);
    ELSIF TG_TABLE_NAME = 'run_clip' THEN
        PERFORM pg_notify('nara_run', NEW.run_id);
    ELSIF NEW.run_id IS NOT NULL THEN
        PERFORM pg_notify('nara_run', NEW.run_id);
    ELSIF NEW.analysis_id IS NOT NULL THEN
        PERFORM pg_notify('nara_run', 'a:' || NEW.analysis_id);
    END IF;
    RETURN NULL;
END $$;
-- +goose StatementEnd
CREATE TRIGGER "clip_run_notify" AFTER INSERT OR UPDATE ON "clip_run" FOR EACH ROW EXECUTE FUNCTION "nara_run_notify"();
CREATE TRIGGER "run_clip_notify" AFTER INSERT OR UPDATE ON "run_clip" FOR EACH ROW EXECUTE FUNCTION "nara_run_notify"();
CREATE TRIGGER "jobs_notify" AFTER INSERT OR UPDATE ON "jobs" FOR EACH ROW EXECUTE FUNCTION "nara_run_notify"();

-- +goose Down
DROP TRIGGER "jobs_notify" ON "jobs";
DROP TRIGGER "run_clip_notify" ON "run_clip";
DROP TRIGGER "clip_run_notify" ON "clip_run";
DROP FUNCTION "nara_run_notify"();
ALTER TABLE "clip_run" DROP COLUMN "bundle_at", DROP COLUMN "bundle_key", DROP COLUMN "bundle_hash", DROP COLUMN "parent_run_id";
