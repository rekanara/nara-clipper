---
title: Backup & restore
description: Back up the database, restore it, and keep storage safe.
---

The server image has two commands built on `pg_dump`, `pg_restore` and `psql` (PostgreSQL 17 client tools; they work with Postgres 16 and 17 servers).

## Back up

```bash
docker compose -f docker-compose.prod.yml run --rm api backup --out /backups/nara-$(date +%F).dump
```

The file is a Postgres custom-format dump (`pg_dump --format=custom`). It is written to a `.part` file first and renamed when complete.

## Automatic backup before migrations

`api migrate` makes a backup into `BACKUP_DIR` before it applies any pending migration, and keeps the last 5. On a fresh database, or when nothing is pending, it skips this step. Set `BACKUP_DIR` empty to turn it off.

## Scheduled backups

Run the backup command from cron on the host, for example every night at 02:00:

```sh
0 2 * * * cd /srv/nara-clipper && docker compose -f docker-compose.prod.yml run --rm api backup --out /backups/nara-$(date +\%F).dump
```

Copy the backup directory off the machine (another disk, another region). Delete old files on your own schedule.

## Restore

```bash
docker compose -f docker-compose.prod.yml stop api worker
docker compose -f docker-compose.prod.yml run --rm api restore --in /backups/nara-2026-12-13.dump --confirm
docker compose -f docker-compose.prod.yml up -d
```

Restore replaces the current database in a single transaction: the `public` schema is dropped and rebuilt from the dump, so either the whole backup is in place or nothing changed. Without `--confirm` it does nothing.

After restoring it compares the schema version in the dump with the server image. A dump from an older release prints a warning: run `migrate` next. A dump from a newer release exits with an error: restore it with the release that made it.

Restore is only possible from a shell on the server; there is no restore button in the dashboard. Anyone with that shell access counts as a Super Admin.

## Storage

Videos, clips and ZIP files live in the S3 bucket, not in the database. Backups do not copy them. Turn on **bucket versioning** (MinIO and every major S3 provider support it), so deleted or overwritten objects can be recovered. A restored database that points at objects which no longer exist shows those runs without downloadable files; the objects are not needed for the app to start.
