---
title: Single machine
description: Run the dashboard, server, storage and a CPU worker with Docker Compose.
---

One machine (a laptop or a VPS) runs everything: Postgres, Redis, the API, the dashboard, MinIO for storage and one CPU worker.

## Start

```bash
git clone https://github.com/rekanara/nara-clipper && cd nara-clipper
git checkout v1.0.0
cp .env.example .env        # fill in every value marked as required
docker compose -f docker-compose.prod.yml --profile storage --profile worker up -d
```

The images come from the GitHub Container Registry:

| Image | Contains |
| --- | --- |
| `ghcr.io/rekanara/nara-clipper-server` | API, plus the `migrate`, `seed`, `backup` and `restore` commands |
| `ghcr.io/rekanara/nara-clipper-web` | Dashboard served by nginx, which proxies `/api` to the API |
| `ghcr.io/rekanara/nara-clipper-worker` | CPU worker and CLI |
| `ghcr.io/rekanara/nara-clipper-worker:<version>-cuda` | NVIDIA GPU worker |

Profiles:

- `storage` starts MinIO. Leave it out if you point the server at an existing S3-compatible bucket in `.env`.
- `worker` starts one CPU worker. Leave it out if your workers run elsewhere (see [Server + GPU worker](../server-and-worker/)).

## First run

1. Apply the database migrations: `docker compose -f docker-compose.prod.yml run --rm migrate`.
2. Open the dashboard (port 8080 by default). On a fresh install with no users, the setup wizard asks for a **setup token**. Copy it from the API log (`docker compose -f docker-compose.prod.yml logs api`), then create the Super Admin. The token is there so nobody else can claim a new install that is open to the internet.
3. In **Workers**, create a worker token (`ncw_…`). It is shown once. Put it in `.env` as `WORKER_TOKEN` and restart the worker service.
4. Go to **Create clips**, upload a video and press the button.

## Before exposing it to the internet

- Serve the dashboard and API on one origin behind HTTPS. The refresh cookie is `Secure` and scoped to `/api/v1/auth`.
- Replace every placeholder secret. With `APP_ENV=production` the API refuses to start while `JWT_ACCESS_SECRET` or `REFRESH_TOKEN_PEPPER` still contain `change-me`, or `APP_ENCRYPTION_KEYS` is still the example key.
- Set `MINIO_PUBLIC_ENDPOINT` to the address browsers and workers use to reach storage. Uploads and downloads go straight to storage through signed URLs.
- Turn on required 2FA for the Super Admin role after the first sign-in.
- Set up [backups](../backup-restore/).
