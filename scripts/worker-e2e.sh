#!/usr/bin/env bash
# SPDX-License-Identifier: AGPL-3.0-only
# Copyright (c) 2026 Rekanara Digital Labs

# M5–M7 acceptance (PRD 8.3 E2E Fase 1): a real worker finishes clip runs against a real server,
# survives being killed mid-job, and the offline CLI produces clips. See scripts/worker_e2e.py.
# Builds and seeds the API on the test database, starts it with MinIO, then
# runs scripts/worker_e2e.py. Needs postgres_test and MinIO running, or
# STORAGE_DIR=DIR for the local folder backend instead of MinIO.
#   scripts/worker-e2e.sh [VIDEO]                      worker as a local process
#   WORKER_IMAGE=img HOST_ADDR=192.168.1.5 scripts/worker-e2e.sh [VIDEO]
#                                                      worker in a container on its own network
set -euo pipefail
root="$(cd "$(dirname "$0")/.." && pwd)"
port="${E2E_API_PORT:-3011}"
video="${1:-$root/fixtures/media/scenes.mp4}"
export SUPER_ADMIN_EMAIL="${SUPER_ADMIN_EMAIL:-e2e@app.local}"
export SUPER_ADMIN_PASSWORD="${SUPER_ADMIN_PASSWORD:-E2eSecret123!}"

cd "$root/be"
export DATABASE_URL="${DATABASE_URL:-postgres://app:app@localhost:5436/app_test?sslmode=disable}"
if [ -n "${STORAGE_DIR:-}" ]; then
  # Local folder backend (desktop app): the API serves signed URLs itself.
  export STORAGE_LISTEN="${STORAGE_LISTEN:-0.0.0.0:3012}" MINIO_ENDPOINT=""
  export STORAGE_PUBLIC_URL="http://${HOST_ADDR:-127.0.0.1}:${STORAGE_LISTEN##*:}"
else
  export MINIO_ENDPOINT="${MINIO_ENDPOINT:-localhost:9100}" MINIO_ACCESS_KEY="${MINIO_ACCESS_KEY:-minio}" MINIO_SECRET_KEY="${MINIO_SECRET_KEY:-minio12345}"
  export MINIO_BUCKET="${MINIO_BUCKET:-app-e2e}" MINIO_USE_SSL=false
  # Signed URLs must name an address the worker can reach.
  if [ -n "${HOST_ADDR:-}" ]; then export MINIO_PUBLIC_ENDPOINT="http://$HOST_ADDR:${MINIO_ENDPOINT##*:}"; fi
fi
export JWT_ACCESS_SECRET="${JWT_ACCESS_SECRET:-$(printf 's%.0s' {1..32})}"
export REFRESH_TOKEN_PEPPER="${REFRESH_TOKEN_PEPPER:-$(printf 'p%.0s' {1..16})}"
export APP_ENCRYPTION_KEYS="${APP_ENCRYPTION_KEYS:-e2e:$(printf 'k%.0s' {1..32} | base64)}"
export WEB_URL="http://localhost:4173" LOG_LEVEL="${LOG_LEVEL:-info}" APP_PORT="$port" APP_HOST=0.0.0.0
export THROTTLE_LIMIT=100000 LOGIN_THROTTLE_LIMIT=100000 REDIS_URL=""
go build -o bin/api ./cmd/api
./bin/api migrate >/dev/null
./bin/api seed >/dev/null
./bin/api >"${API_LOG:-/dev/null}" 2>&1 & api=$!
trap 'kill $api 2>/dev/null || true' EXIT
for _ in $(seq 30); do curl -sf "http://localhost:$port/api/v1/health" >/dev/null && break; sleep 1; done

cd "$root"
args=("http://localhost:$port" "$video")
if [ -n "${WORKER_IMAGE:-}" ]; then args+=(--docker "$WORKER_IMAGE" --host-addr "${HOST_ADDR:?set HOST_ADDR to this machine LAN address}"); fi
uv run --project engine python scripts/worker_e2e.py "${args[@]}"
