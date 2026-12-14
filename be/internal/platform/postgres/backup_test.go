// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2026 Rekanara Digital Labs

package postgres_test

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/rekanara/nara-clipper/be/internal/platform/postgres"
)

// Backup → change data and schema → restore brings back exactly the backup,
// grants for nara_app included; pending migrations trigger a pre-migrate dump.
func TestBackupRestore(t *testing.T) {
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		t.Skip("TEST_DATABASE_URL not set")
	}
	if _, err := exec.LookPath("pg_dump"); err != nil && os.Getenv("CI") == "" {
		t.Skip("pg_dump not on PATH")
	}
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	if err := postgres.Migrate(ctx, pool, "up"); err != nil {
		t.Fatal(err)
	}
	exec1 := func(sql string) {
		t.Helper()
		if _, err := pool.Exec(ctx, sql); err != nil {
			t.Fatalf("%s: %v", sql, err)
		}
	}
	count := func(sql string) (n int) {
		t.Helper()
		if err := pool.QueryRow(ctx, sql).Scan(&n); err != nil {
			t.Fatalf("%s: %v", sql, err)
		}
		return n
	}
	exec1(`DROP TABLE IF EXISTS bk_probe, bk_extra; CREATE TABLE bk_probe (x int); INSERT INTO bk_probe VALUES (1)`)
	t.Cleanup(func() { _, _ = pool.Exec(ctx, `DROP TABLE IF EXISTS bk_probe, bk_extra`) })

	dir := t.TempDir()
	file := filepath.Join(dir, "a.dump")
	if err := postgres.Backup(ctx, url+"&statement_timeout=30000", file); err != nil { // pgx-only param is dropped
		t.Fatal(err)
	}
	exec1(`INSERT INTO bk_probe VALUES (2); CREATE TABLE bk_extra (y int)`)
	if err := postgres.Restore(ctx, pool, url, file); err != nil {
		t.Fatal(err)
	}
	if n := count(`SELECT count(*) FROM bk_probe`); n != 1 {
		t.Fatalf("rows after restore = %d, want 1", n)
	}
	if n := count(`SELECT count(*) FROM pg_tables WHERE tablename = 'bk_extra'`); n != 0 {
		t.Fatal("table created after the backup survived the restore")
	}
	if n := count(`SELECT count(*) FROM pg_policies WHERE policyname = 'tenant_isolation'`); n == 0 {
		t.Fatal("RLS policies lost")
	}
	if n := count(`SELECT has_table_privilege('nara_app', 'clip_run', 'INSERT')::int`); n != 1 {
		t.Fatal("nara_app grants lost")
	}
	cur, latest, err := postgres.Versions(ctx, pool)
	if err != nil || cur != latest {
		t.Fatalf("versions %d/%d %v", cur, latest, err)
	}

	// Up to date: nothing to back up.
	if err := postgres.BackupBeforeMigrate(ctx, pool, url, dir); err != nil {
		t.Fatal(err)
	}
	if m, _ := filepath.Glob(filepath.Join(dir, "pre-migrate-*")); len(m) != 0 {
		t.Fatalf("backup without pending migrations: %v", m)
	}
	if err := postgres.Migrate(ctx, pool, "down"); err != nil {
		t.Fatal(err)
	}
	if err := postgres.BackupBeforeMigrate(ctx, pool, url, dir); err != nil {
		t.Fatal(err)
	}
	if err := postgres.Migrate(ctx, pool, "up"); err != nil {
		t.Fatal(err)
	}
	if m, _ := filepath.Glob(filepath.Join(dir, "pre-migrate-*.dump")); len(m) != 1 {
		t.Fatalf("pre-migrate backups = %v, want 1", m)
	}
}
