# CLAUDE.md

This file provides guidance to Claude Code (claude.ai/code) when working with code in this repository.

@AGENTS.md

AGENTS.md (imported above) covers the existing boilerplate: layout, commands, backend and frontend rules. This file adds what is specific to Nara Clipper.

`docs/` is local only: it is in `.gitignore` and never committed. Don't add its files to git or link to them from public files (README, CONTRIBUTING, SECURITY, the site).

## What this repo is becoming

Server and dashboard are the `govite-fullstack` boilerplate (Go/Fiber API + Vite admin), the base for **Nara Clipper**, an AGPL-3.0 tool that turns long videos into vertical clips, built for clipper agencies. The spec lives in `docs/` (in Indonesian):

- `docs/PRD-Nara-Clipper.md`: the source of truth for feature behavior. Read it in full before starting any milestone.
- `docs/DESIGN.md`: the UI rules. `docs/design-html/` shows each screen (open `index.html`). If the two disagree, follow DESIGN.md; for feature behavior, follow the PRD.
- `docs/tokens/`: design tokens as `--nc-*` CSS variables. Components use `var(--nc-…)` only, never hex values. Dark mode is the default; light mode is set with `data-theme="light"`.
- `docs/logo/`: SVG/PNG logo variants and favicons. Usage rules are in `docs/logo/README.md`.

Phase 1 (v1.0, milestones M0 to M7) covers only the clip engine: upload a video or YouTube link → automatic clips → download. Teams (Phase 2), campaigns/payouts (Phase 3) and automation (Phase 4) come later. The architecture layers still need to be in place from Phase 1.

## Required workflow per milestone (PRD §1 "Aturan kerja untuk agent")

1. Read the PRD and the boilerplate code it touches.
2. Write a plan at `docs/plan/<milestone>-<slug>.md` (e.g. `M3-moments-reframe.md`). It covers: goal, PRD sections, boilerplate findings, numbered assumptions, steps, files touched, schema/recipe changes and migrations, tests, risks.
3. Stop and ask the user to confirm the assumptions. Record the answers in the plan; permanent decisions go in `docs/decisions.md`.
4. Only then execute. If a new assumption touches the recipe schema, payout math or view tracking, go back to step 3.

When the PRD and the boilerplate conflict, follow the boilerplate (auth, RBAC, config, logging, i18n, tests, module pattern) and log the difference in `docs/decisions.md`. The domain invariants in PRD §5.5 are not negotiable. Don't rewrite boilerplate parts; add missing pieces (feature flags, outbox, adapters, worker queue) in its style.

## Target architecture

- **Core engine (`engine/`)**: Python 3.12, one `naraclipper` package with `core`, `worker` and `cli`. Tooling: `uv`, `ruff`, `mypy`, `pytest`. FFmpeg ≥ 6 is the only render tool. ML models are downloaded at runtime with a checksum, never committed.
- **Worker**: pulls jobs from the server over HTTPS with a worker token (`/worker/v1/register|claim|jobs/:id/heartbeat|complete|fail`), using leases. The queue is a Postgres `jobs` table with `FOR UPDATE SKIP LOCKED`.
- **Server (Go, this `be/`)**: a modular monolith. It never processes pixels, and video bytes never pass through the API; all uploads and downloads use signed storage URLs.
- **Recipe (`ClipRecipe`)**: a versioned JSON document, the only contract between server and engine. Its JSON Schema in `schema/recipe/` is the single source; Pydantic, Go structs and TS types are generated from it. A recipe change without a schema update, regenerated types and a migrator is forbidden.
- Every table carries a `tenant_id` with Postgres RLS on from Phase 1, even with a single workspace.
- All integrations go through adapters (`SourceAdapter`, `TranscriberAdapter`, `LlmAdapter`, `PublisherAdapter`, `MetricsAdapter`, `StorageAdapter`).
- Times are stored as UTC `timestamptz`; positions within a video are integer milliseconds. Money is `numeric`, never float, and is written only through `PayoutService`. View snapshots are append-only and written only through `MetricsService`.
- Endpoint changes require updating the OpenAPI spec and the TS client.

## Running a single test

- Go: `cd be && go test ./internal/<feature>/... -run TestName`. For a DB-backed e2e test: `TEST_DATABASE_URL=postgres://app:app@localhost:5436/app_test?sslmode=disable go test -p 1 ./internal/server -run TestName`.
- FE: `cd fe && pnpm --filter admin exec vitest run <path-or-pattern>`.

## Git

Remote: `https://github.com/rekanara/nara-clipper.git`, default branch `main`.
