#!/usr/bin/env bash
# SPDX-License-Identifier: AGPL-3.0-only
# Copyright (c) 2026 Rekanara Digital Labs
#
# Backup/restore with the real server image against Postgres 16:
# migrate → seed → backup → change data → restore → data back.
# Usage: [IMAGE=nara-clipper-server:local] scripts/backup-restore-test.sh
set -euo pipefail
cd "$(dirname "$0")/.."
IMAGE=${IMAGE:-nara-clipper-server:local}
NET=nc-backup-test PG=nc-backup-pg VOL=nc-backup-vol
cleanup() { docker rm -f "$PG" >/dev/null 2>&1 || true; docker network rm "$NET" >/dev/null 2>&1 || true; docker volume rm "$VOL" >/dev/null 2>&1 || true; }
trap cleanup EXIT
cleanup

[[ -n "${SKIP_BUILD:-}" ]] || docker build -q -t "$IMAGE" be >/dev/null
docker network create "$NET" >/dev/null
docker volume create "$VOL" >/dev/null
docker run -d --name "$PG" --network "$NET" -e POSTGRES_USER=app -e POSTGRES_PASSWORD=app -e POSTGRES_DB=app postgres:16-alpine >/dev/null
until docker exec "$PG" pg_isready -U app -d app >/dev/null 2>&1; do sleep 1; done
sleep 1

api() {
  docker run --rm --network "$NET" -v "$VOL:/backups" \
    -e DATABASE_URL="postgres://app:app@$PG:5432/app?sslmode=disable" -e BACKUP_DIR=/backups \
    -e JWT_ACCESS_SECRET=backup-test-secret-0123456789abcdef -e REFRESH_TOKEN_PEPPER=backup-test-pepper-01 -e APP_ENCRYPTION_KEYS="k1:$(printf '%032d' 0 | base64)" \
    "$IMAGE" "$@"
}
psql() { docker exec "$PG" psql -U app -d app -tAc "$1"; }

api migrate
api seed
before=$(psql "SELECT count(*) FROM permission")
api backup --out /backups/manual.dump
psql "DELETE FROM role_permission; DELETE FROM permission" >/dev/null
[[ $(psql "SELECT count(*) FROM permission") == 0 ]]
if api restore --in /backups/manual.dump 2>/dev/null; then echo "FAIL: restore ran without --confirm"; exit 1; fi
api restore --in /backups/manual.dump --confirm
after=$(psql "SELECT count(*) FROM permission")
[[ "$before" == "$after" && "$after" -gt 0 ]] || { echo "FAIL: permissions $before → $after"; exit 1; }
api migrate # up to date: no pre-migrate backup
echo "PASS backup/restore ($after permissions restored)"
