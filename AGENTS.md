# Nara Clipper (on the govite-fullstack boilerplate)

Server and dashboard come from the `govite-fullstack` boilerplate, a Go port of a NestJS starter (monorepo-fullstack). Its HTTP contract (paths, envelope, cookies, error codes) is kept identical so the admin app works unchanged. Nara Clipper specifics are in `CLAUDE.md` and `CONTRIBUTING.md`.

## Layout

- `be/`: one Go module (`github.com/rekanara/nara-clipper/be`). `cmd/api` = server + `migrate` + `seed` subcommands; `cmd/gen` = policy to TS. Feature packages in `internal/<feature>` (`auth`, `account`, `users`, `roles`, `audit`, `settings`, `system`, `announcements`, `notify`, `files`, `integrations`, `rbac`, `recipe`, `source`, `ai`, `setup`, `jobs`), each split into `domain`, `application`, `infrastructure`, `interface/http` (rules in `be/ARCHITECTURE.md`). Shared: `internal/kernel` (errors, principal, tenant, ports), `internal/policy`, `internal/platform/{config,httpx,postgres,crypto,mail,storage,fcm,xport,docs}`. Composition root: `internal/server/wire.go`.
- `fe/`: pnpm workspace, no Turbo. `apps/admin` (package `admin`), `packages/ui` (`@app/ui`), `packages/contracts` (`@app/contracts`, consumed from `src`, no build).
- `engine/`: Python 3.12 package `naraclipper` (uv). `schema/recipe/`: recipe JSON Schema; root `make schema` regenerates `engine/.../recipe/generated.py`, `be/internal/recipe/domain/generated.go`, `fe/packages/contracts/src/recipe.generated.ts`.
- `docker-compose.yml` at root: infra only (postgres 5434, postgres_test 5436, redis 6380, mailpit 1025/8025, MinIO 9100/9101).

## Commands

- Engine (in `engine/`): `uv sync`, `uv run ruff check && uv run ruff format --check && uv run mypy && uv run pytest`; single test `uv run pytest tests/test_recipe.py -k name`. `uv run naraclipper analyze VIDEO --out DIR [--model tiny]`, `naraclipper recipe new DIR --start S --end S --out clip.json`, `naraclipper render clip.json --source DIR/work.mp4 --out clip.mp4` (+ `.srt`), `naraclipper moments DIR --out m.json`, `naraclipper auto VIDEO --out DIR [--llm claude|openai:MODEL@URL] [--layout auto|speaker|stack|full]` (no `--llm` = offline heuristics); caches: `NARACLIPPER_CACHE` (stages), `NARACLIPPER_MODELS` (models). `naraclipper doctor [--server URL] [--llm SPEC]` checks the machine. `naraclipper worker --server URL --token ncw_…` (or `NARACLIPPER_SERVER`/`NARACLIPPER_WORKER_TOKEN`) pulls jobs; images `engine/Dockerfile` (CPU) and `engine/Dockerfile.cuda`.
- Repo (root): `make schema` / `make schema-check`, `scripts/spdx.py [--check]`, `scripts/check-licenses.py`, `scripts/build-fonts.sh` (rebuilds bundled OFL caption fonts), `make version-check` (`VERSION` is the one release version: engine, admin, OpenAPI, images; bump all together).

- BE (in `be/`): `make lint test`, `make test-e2e` (needs `postgres_test`), `make migrate`, `make seed`, `make gen`, `make dev` (air) / `make run`. Ops: `api backup --out F`, `api restore --in F --confirm` (needs pg_dump/psql on PATH; image ships pg17 client), `api migrate` backs up to `BACKUP_DIR` first when migrations are pending. `scripts/backup-restore-test.sh` proves it with the real image.
- FE (in `fe/`): `pnpm lint && pnpm typecheck && pnpm test && pnpm build`; single app `pnpm --filter admin <script>`.
- Browser e2e: `scripts/e2e.sh` (Playwright in `fe/apps/e2e`; builds the API, seeds `postgres_test`, runs the admin preview). First run: `pnpm --filter e2e exec playwright install chromium`.
- Worker e2e: `DATABASE_URL=… MINIO_ENDPOINT=… [WORKER_IMAGE=img HOST_ADDR=ip] scripts/worker-e2e.sh [VIDEO]` (real API + engine worker: one run, ffprobes clip 1, ZIP contents, reruns with another aspect/duration without re-analysis; `HOST_ADDR` runs the worker image on an isolated docker network).
- Desktop app (M9): `api desktop` is the launcher: Postgres in its data folder (`NARA_DATA_DIR`, default `~/Library/Application Support/NaraClipper` / `%LOCALAPPDATA%\NaraClipper`), migrate + seed, the API in `APP_MODE=desktop` with local storage, one worker, a tray icon, the dashboard in the browser. Shipped tools sit next to the binary (`NARA_RESOURCES`: `pgsql/bin`, `web`, `engine`, `ffmpeg`); in development point at them with `NARA_PG_BIN=/opt/homebrew/opt/postgresql@17/bin NARA_WEB_DIR=fe/apps/admin/dist NARA_WORKER_CMD="uv run --project engine naraclipper"`. Code in `be/internal/desktop` + `be/cmd/api/desktop.go`. `--headless` prints the sign-in link instead of the tray/browser, `--quit` stops a running app. Installers (M9c): `uv run --project engine python desktop/build.py` on macOS (.dmg) or Windows (Inno Setup .exe) after `pnpm --filter admin build`; third-party binaries are pinned in `desktop/deps.json` (version + SHA-256, cached in `desktop/.cache`), output in `dist/`. `desktop/smoke.py APP VIDEO` (run with the app's own Python) checks an installed app end to end; CI `desktop.yml` builds + smokes both on PRs touching the app and on release tags.
- Smoke: `scripts/smoke.sh` (`API_BASE_URL`, `SUPER_ADMIN_*`; the user must not need 2FA).

## Backend rules

- Fiber v2 with `Immutable: true` (fasthttp buffer reuse). Keep it; don't stash `c.Body()`/`c.Params()` slices otherwise.
- Handlers return errors; `httpx.ErrorHandler` renders the envelope `{data,meta?,error?,status}` with Indonesian `messageInd` (add codes to `httpx/envelope.go`). Domain errors are `kernel.E(kind, CODE, message)` package vars in each feature's `domain`; `httpx.ErrorHandler` maps `kind` to status.
- OpenAPI lives in `internal/platform/docs/openapi.json`; Swagger UI `/api/docs` and raw `/api/docs-json|yaml` are disabled in production. `TestOpenAPICoversRuntimeRoutes` fails when runtime methods/paths drift from the spec.
- Success helpers: `httpx.OK/Created/Page/NoContent/File`. Lists use `httpx.Pagination` + `httpx.NewPageMeta`.
- Validation: `httpx.Body`/`httpx.Query` with `validate` tags (custom tag `password` reads `policy.Security`).
- Routes: public on `api`, self-service on `me` (JWT only), everything else on `rbac.Guarded` whose methods take a required `"resource.action"`, so an undeclared route can't compile; unknown permissions panic at boot.
- Permission catalog and security limits live only in `internal/policy`. After editing: `make gen` (writes `fe/packages/contracts/src/generated.ts`) and `make seed`.
- SQL: add queries in `internal/platform/postgres/queries/*.sql`, run `sqlc generate`; never edit `internal/platform/postgres/store`. Schema changes = new goose file in `internal/platform/postgres/migrations` (embedded in the binary). Tables snake_case, IDs UUIDv7 (`kernel.NewID`).
- Tenant tables (`source`, `upload_session`, `ai_connection`, `ai_model`, later all Nara Clipper tables) have `tenant_id` + RLS. The server pool runs as `nara_app` (`postgres.AppRole`), so a query outside `DB.Do`/`postgres.Run` with a tenant in ctx fails. New tenant tables need `ENABLE ROW LEVEL SECURITY` + the `tenant_isolation` policy. Secrets at rest use the `APP_ENCRYPTION_KEYS` keyring (`crypto.ParseKeyring`).
- Multi-step writes go through `kernel.Tx.Do`. Mutations call `kernel.Auditor.Record(ctx, action, entityType, id, before, after)` explicitly (secrets redacted). The caller is `kernel.PrincipalFrom(ctx)`.
- Role permissions cache in Redis `role-permissions:<roleId>` 60s; call `rbac.Invalidate` on change. Redis optional (nil client = in-memory limiter, no cache).
- Passwords: argon2id PHC, node-argon2 compatible (Nest hashes still verify). 2FA secrets AES-GCM keyed by `REFRESH_TOKEN_PEPPER`.
- Worker queue (`internal/jobs`): worker API on `/worker/v1` (token auth, own rate limit, not under `/api/v1`); jobs are stages with `dedup_key`; `reconcile` advances an analysis; the reaper `Jobs.Loop` runs every 15 s under an advisory lock. Contract in `docs/plan/M5-worker-antrean.md` §6.1. Live progress: triggers `pg_notify('nara_run', …)` on run/clip/job changes, one `LISTEN` per instance (`jobs/infrastructure.Hub`), SSE `GET /runs/:id/events` closes after ~50 s (server WriteTimeout) and the client reconnects.
- Clip editor (M11, D56): `run_clip.recipe` is the active version (`run_clip.version`), every save is a row in `run_clip_version`. `PUT /runs/:id/clips/:clipId/recipe` takes the version it started from (409 `CLIP_VERSION_CONFLICT` otherwise), cancels the clip's old jobs and queues `render.final` (dedup `c:<id>:render:v<n>`, outputs `v<n>-clip.mp4`), or `recipe.refit` first when the segments changed. Jobs carry `params.version`; results for an older version are dropped. Saved recipes pass `recipedomain.Check` (Go port of the engine invariants) and need `recipes.edit`.
- Tests: e2e in `internal/server/server_test.go` via `fiber.App.Test` against real Postgres; extend the TRUNCATE list when adding tables.

## Frontend rules

- Admin app: TanStack Router file routes in `src/routes` (thin wiring), pages and API clients in `src/features/<name>`. API base defaults to `/api/v1` (Vite proxy in dev).
- shadcn: `pnpm dlx shadcn@latest add <name> -c apps/admin` from `fe/`; primitives land in `packages/ui`.
- `apps/admin/src/routeTree.gen.ts` is generated; run `pnpm --filter admin exec vite build` after route changes before typecheck.
- New app (e.g. Astro landing): `apps/<name>`, depend on `@app/ui` / `@app/contracts`.
