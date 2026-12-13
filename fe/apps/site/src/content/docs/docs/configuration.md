---
title: Configuration
description: Environment variables of the server.
---

The server reads its configuration from the environment (or an env file). It validates it at start and refuses to run when a required value is missing. Secrets only come from the environment or secret files, never from the database.

## Required

| Variable | Meaning |
| --- | --- |
| `DATABASE_URL` | Postgres connection URL. Migrations run as this user; the server itself switches to the restricted `nara_app` role so row-level security applies |
| `JWT_ACCESS_SECRET` | Signs access tokens. At least 32 bytes |
| `REFRESH_TOKEN_PEPPER` | Peppers refresh tokens and keys 2FA secrets |
| `APP_ENCRYPTION_KEYS` | Encrypts AI provider keys at rest. `id:base64(32 bytes)`, comma-separated; the first encrypts, all decrypt. Rotate by prepending a new key. Generate with `echo "k1:$(openssl rand -base64 32)"` |

## Server

| Variable | Default | Meaning |
| --- | --- | --- |
| `APP_ENV` | `development` | `production` turns on the production checks and hides the API docs |
| `APP_PORT` | `3000` | API port |
| `WEB_URL` | `http://localhost:5173` | Public dashboard URL, used in email links |
| `CORS_ORIGIN` | empty | Only when the dashboard is on another origin. Comma-separated |
| `TRUST_PROXY` | `false` | Trust `X-Forwarded-For` behind a reverse proxy |
| `REDIS_URL` | empty | Shared rate limits and permission cache; needed for more than one API instance |
| `LOG_LEVEL` | `info` | Structured log level |
| `THROTTLE_LIMIT` / `LOGIN_THROTTLE_LIMIT` | `100` / `10` | Request limits per minute |
| `SUPER_ADMIN_EMAIL` / `SUPER_ADMIN_PASSWORD` | empty | Seed the Super Admin from env instead of the setup wizard |

## Storage (S3-compatible)

| Variable | Default | Meaning |
| --- | --- | --- |
| `MINIO_ENDPOINT` | empty | Internal endpoint (`host:port`). Empty keys disable uploads |
| `MINIO_ACCESS_KEY` / `MINIO_SECRET_KEY` | empty | Credentials |
| `MINIO_BUCKET` | `app` | Bucket name |
| `MINIO_USE_SSL` | `false` | HTTPS to the internal endpoint |
| `MINIO_PUBLIC_ENDPOINT` | empty | Address browsers and workers use, with scheme (e.g. `https://s3.example.com`). Signed URLs are issued for this host |
| `STORAGE_PUBLIC_URL` | empty | Public base URL for public assets |
| `STORAGE_QUOTA_GB` | `0` | Warn in system info above 80% of this many GB of stored sources (`0` = off) |

## Optional integrations

| Variable | Meaning |
| --- | --- |
| `SMTP_HOST`, `SMTP_PORT`, `SMTP_USERNAME`, `SMTP_PASSWORD`, `SMTP_FROM` | Outgoing email (invites, password reset) |
| `GOOGLE_CLIENT_ID`, `GOOGLE_CLIENT_SECRET`, `GOOGLE_REDIRECT_URL` | Sign in with Google (OIDC). Empty hides the button |
| `GOOGLE_ALLOWED_DOMAINS` | Email domains that may create accounts through Google; empty = existing users only |
| `SENTRY_DSN`, `SENTRY_ENVIRONMENT` | Error tracking |
| `FIREBASE_SERVICE_ACCOUNT_PATH` | Push notifications |
| `BACKUP_DIR` | Where `migrate` writes its automatic backup (see [Backup & restore](../backup-restore/)) |

The AI provider used for moment selection (an API key or a local endpoint) is set in the dashboard, not in the environment, and is stored encrypted.

## Worker

| Variable | Meaning |
| --- | --- |
| `NARACLIPPER_SERVER` | Server URL |
| `NARACLIPPER_WORKER_TOKEN` | Worker token (`ncw_…`) |
| `NARACLIPPER_MODELS`, `NARACLIPPER_CACHE` | Model and cache directories (`/data/…` in the images) |
