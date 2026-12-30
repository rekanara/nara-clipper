# Nara Clipper

Open source (AGPL-3.0) clip engine for clippers and clipping agencies: upload a long video or paste a YouTube link, press one button, download vertical clips with word-by-word captions. Self-hostable, with a local path for every AI step.

Phase 1, the clip engine, is out (see Known limitations in the changelog). Bring your own API key and AI also picks the moments and writes titles, a caption and hashtags for every clip. Guides are at [clipper.rekanara.id](https://clipper.rekanara.id/docs/getting-started/); changes in [`CHANGELOG.md`](CHANGELOG.md).

```
engine/          Python 3.12 package `naraclipper`: core (analysis, recipe, render), worker, CLI
be/              Server: Go 1.26, Fiber v2, pgx + sqlc, goose migrations
fe/              Dashboard: pnpm workspace, apps/admin (Vite SPA), packages/ui (shadcn), packages/contracts
schema/recipe/   Clip recipe JSON Schema, source of the Python/Go/TS types (`make schema`)
fixtures/        Small offline test media and the Indonesian test set
eval/            Golden set manifest for the quality metrics
```

The server and dashboard are built on Rekanara's `govite-fullstack` boilerplate; the sections below describe what it already provides.

[![Demo: a 30-minute podcast uploaded in the dashboard, ten clips back, clip 1 following the speaker and splitting top and bottom](screenshots/demo.gif)](https://clipper.rekanara.id/#demo)

A real run, sped up: 12 minutes of processing on a CPU-only worker. Clip 1 follows whoever is talking and splits top and bottom when both talk. [Watch the full demo](https://clipper.rekanara.id/#demo).

## Screenshots

Dark mode with the Nara theme is the default; the dashboard follows the browser language (Bahasa Indonesia or English, switchable in one click; these shots use English). Names and emails in the admin shots are made up.

Clipper (one-click flow), the same in the desktop app and on a server:

| | |
| --- | --- |
| ![Create clips](screenshots/clipper-new.png) Create clips: upload or YouTube link | ![Progress](screenshots/clipper-progress.png) Live progress per stage |
| ![Results](screenshots/clipper-results.png) Results: point at a clip to play it, open the editor or download | ![History](screenshots/clipper-history.png) History |
| ![Workers](screenshots/clipper-workers.png) Workers: the desktop app brings its own | ![Settings](screenshots/clipper-settings.png) AI, clip defaults and your watermark |
| ![Post text](screenshots/clipper-text.png) Title choices, caption and hashtags by the AI you connect | |
| ![Results, light](screenshots/clipper-results-light.png) Results, light | ![Users, light](screenshots/users-light.png) Users, light |
| ![Results, phone](screenshots/clipper-results-phone.png) Results on a phone | ![Create clips, phone](screenshots/clipper-new-phone.png) Create clips on a phone |

Clip editor:

| | |
| --- | --- |
| ![Cut](screenshots/editor-cut.png) Cut, fix or highlight words in the transcript | ![Watermark](screenshots/editor-watermark.png) Watermark: nine positions, size and transparency |
| ![Camera](screenshots/editor-position.png) Camera: focus, zoom and layout per part | ![Editor, light](screenshots/editor-light.png) Title card with the AI's suggestions, light |
| ![Tighten](screenshots/editor-tighten.png) Tighten: cut pauses, put any of them back | ![Hook](screenshots/editor-hook.png) Opening hook: the strongest sentence first |
| ![Select clips](screenshots/clipper-select.png) Select clips to watermark, download or delete them together | |

Admin (from the boilerplate, plus the worker queue):

| | |
| --- | --- |
| ![Sign in](screenshots/login-dark.png) Sign in | ![Sign in, light](screenshots/login-light.png) Sign in, light |
| ![Jobs](screenshots/jobs.png) Jobs: worker queue | ![Workers](screenshots/admin-workers.png) Workers and tokens |
| ![AI provider](screenshots/ai-provider.png) AI provider: model chain with fallback and round robin | ![Dashboard](screenshots/dashboard.png) Dashboard |
| ![Users](screenshots/users.png) Users: filters, bulk actions, export/import | ![User detail](screenshots/user-detail.png) User detail |
| ![Roles](screenshots/roles.png) Roles: permission matrix with scopes | ![Permissions](screenshots/permissions.png) Permission catalog |
| ![Settings](screenshots/settings.png) Settings | ![Audit log](screenshots/audit-log.png) Audit log |
| ![Announcements](screenshots/announcements.png) Announcements | ![Notifications](screenshots/notifications.png) Notifications |
| ![System status](screenshots/system-status.png) System status | ![Account](screenshots/account.png) Account: profile, 2FA, sessions |
| ![Webhooks](screenshots/webhooks.png) Webhook events | ![API keys](screenshots/api-keys.png) API keys |
| ![Search](screenshots/search.png) Menu search (Ctrl K) | |

## Features

- Clip editor: open any clip with **Edit** to trim it, cut words out of the transcript, move the camera focus or zoom, change the layout per part, fix and highlight caption words, add a title or your watermark, and undo as you go. Click a part in the preview to change it. Edits save themselves; **Render MP4** makes the new file for that clip only, and every render is a version you can restore.
- Tighten: cut silent pauses and "um" one by one or all at once, and put any of them back. Opening hook: play the clip's strongest sentence first. Both in the editor, or for every new clip with a switch in **Settings**.
- Watermark: a PNG, JPG or WebP in one of nine positions, with its own size and transparency. Set it once in **Settings** for every new clip, or change it per clip or for several at once.
- Auth: JWT access token + rotating refresh cookie (reuse revokes the session), forgot/reset password (web link or mobile OTP), invites, email verification, session list/revoke, mobile clients via `X-Client: mobile`.
- RBAC: roles, permission catalog, `self|team|all` scopes, role-required TOTP 2FA with backup codes.
- Users: list/sort/filter, bulk actions, soft delete/restore, CSV/XLSX export, CSV import with preview.
- Audit log with filters and CSV export. App settings and public branding. Health, Prometheus-style metrics and system status.
- Notifications: in-app + optional FCM push, device registration and push opt-outs.
- Announcements: drafts, pinning, image upload and one-time notification on publish.
- Optional MinIO/S3-compatible storage: avatars, branding, announcement images, private signed attachments.
- Verified, idempotent Midtrans webhooks; API key management; daily cleanup with a Postgres advisory lock; optional Sentry.

## Desktop app (beta)

For one person on one computer: download the installer for macOS (Apple Silicon) or Windows (x64) from [Releases](https://github.com/rekanara/nara-clipper/releases/latest), open it, and Nara Clipper opens in its own window. No Docker, no terminal, no sign-in; everything (database, videos, clips) stays in your user folder. The installers are not signed yet, so macOS asks you to allow it once in **System Settings → Privacy & Security → Open Anyway**, and Windows SmartScreen needs **More info → Run anyway**. Check the SHA-256 in the release notes first.

![The Nara Clipper window on a Mac, on the Create clips page](screenshots/desktop-window.png)

Closing the window does not stop your clips: the app stays in the menu bar (macOS) or the system tray (Windows) until you quit it there. The window uses the web view of the system (WebKit, or WebView2 on Windows, which the installer adds when it is missing); **Open in browser** in the same menu shows the dashboard in a tab instead.

<img src="screenshots/desktop-menu.png" alt="The Nara Clipper menu in the macOS menu bar: Open Nara Clipper, Open in browser, Open data folder, Open logs folder, Quit" width="144">

## Setup

```bash
docker compose up -d postgres redis mailpit minio     # postgres :5434, redis :6380, mailpit :8025, MinIO console :9101
cd be && cp .env.example .env && make migrate seed
cd fe && pnpm install && cp apps/admin/.env.example apps/admin/.env
cd engine && uv sync && uv run naraclipper doctor     # needs FFmpeg >= 6
```

## Development

```bash
cd be && make dev     # or: make run          → http://localhost:3000/api/v1
cd fe && pnpm dev     # admin                 → http://localhost:5173
```

Vite proxies `/api` to `:3000`, so the browser sees one origin (no CORS, refresh cookie just works).
Sign in with `SUPER_ADMIN_EMAIL` / `SUPER_ADMIN_PASSWORD` from `be/.env` (the example values are public: change them before exposing the app).
Super Admin starts without required 2FA; turn it on per role in Roles (the next login shows a QR code). Re-running `make seed` keeps that choice.
Outside production, Swagger UI is at `/api/docs`; raw OpenAPI is at `/api/docs-json` and `/api/docs-yaml`.

## Verification

```bash
cd be && make lint test
docker compose up -d postgres_test && make test-e2e
cd fe && pnpm lint && pnpm typecheck && pnpm test && pnpm build
cd engine && uv run ruff check && uv run mypy && uv run pytest
make schema-check && scripts/spdx.py --check && scripts/check-licenses.py
scripts/e2e.sh                                                # browser e2e (Playwright), needs postgres_test
API_BASE_URL=http://localhost:3000/api/v1 scripts/smoke.sh   # SUPER_ADMIN_* must not require 2FA
```

## Adding a frontend (e.g. SEO landing)

```bash
cd fe && pnpm create astro@latest apps/landing
```

Add `"@app/ui": "workspace:*"` (and `@astrojs/react` for React islands), import `@app/ui/globals.css`.
`packages/ui` already scans `apps/*/src/**/*.astro` for Tailwind classes.

## Production checklist

- `APP_ENV=production`, strong `JWT_ACCESS_SECRET`, `REFRESH_TOKEN_PEPPER`, `APP_ENCRYPTION_KEYS`, `SUPER_ADMIN_PASSWORD`.
- Serve web and API on one origin behind HTTPS (refresh cookie is `Secure`, path `/api/v1/auth`). If they must be on separate origins, set `CORS_ORIGIN` and `VITE_API_BASE_URL`.
- Behind a reverse proxy set `TRUST_PROXY=true` so rate limits see the client IP.
- Set `REDIS_URL` when running more than one API instance (shared rate limits, permission cache).
- Run `api migrate` before serving traffic; `api seed` after changing the permission catalog.
- Replace every placeholder from `.env.example` (`JWT_ACCESS_SECRET`, `REFRESH_TOKEN_PEPPER`, `SUPER_ADMIN_PASSWORD`, MinIO keys). With `APP_ENV=production` the API refuses to boot while the JWT secret or pepper still contains `change-me`, or `APP_ENCRYPTION_KEYS` is still the example key.
- Turn on required 2FA for the Super Admin role after the first sign-in.
- Production stack: `docker-compose.prod.yml` (public GHCR images; MinIO under profile `storage`, worker under profile `worker`). Set `BACKUP_DIR` so `api migrate` backs up first; schedule `api backup` with cron.

## License

[AGPL-3.0-only](LICENSE). Contributions need a one-time [CLA](CLA.md); see [CONTRIBUTING.md](CONTRIBUTING.md).
