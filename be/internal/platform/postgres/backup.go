// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2026 Rekanara Digital Labs

package postgres

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"
)

// KeepBackups is how many automatic pre-migrate backups stay in BACKUP_DIR.
const KeepBackups = 5

// libpq rejects URI params it does not know (pgx-only ones such as
// statement_timeout or pool_max_conns), so only these pass to pg_dump/psql.
var libpqParams = []string{"sslmode", "sslrootcert", "sslcert", "sslkey", "connect_timeout", "options", "application_name", "target_session_attrs"}

// pgEnv turns a pgx DATABASE_URL into a libpq dbname plus env, moving the
// password to PGPASSWORD so it does not show in the process list.
func pgEnv(dbURL string) (string, []string) {
	env := os.Environ()
	u, err := url.Parse(dbURL)
	if err != nil || u.Scheme == "" { // key=value DSN: pass through
		return dbURL, env
	}
	if pw, ok := u.User.Password(); ok {
		env = append(env, "PGPASSWORD="+pw)
		u.User = url.User(u.User.Username())
	}
	q := u.Query()
	for k := range q {
		if !slices.Contains(libpqParams, k) {
			q.Del(k)
		}
	}
	u.RawQuery = q.Encode()
	return u.String(), env
}

// Backup writes a pg_dump custom-format archive of the database to file.
func Backup(ctx context.Context, dbURL, file string) error {
	dsn, env := pgEnv(dbURL)
	tmp := file + ".part" // a failed dump never leaves a file that looks complete
	cmd := exec.CommandContext(ctx, "pg_dump", "--format=custom", "--no-password", "--file="+tmp, "--dbname="+dsn)
	cmd.Env, cmd.Stderr = env, os.Stderr
	if err := cmd.Run(); err != nil {
		_ = os.Remove(tmp)
		return fmt.Errorf("pg_dump: %w", err)
	}
	return os.Rename(tmp, file)
}

// Restore replaces the public schema with the archive in one transaction:
// either the whole backup is in place or nothing changed.
func Restore(ctx context.Context, pool *pgxpool.Pool, dbURL, file string) error {
	if _, err := os.Stat(file); err != nil {
		return err
	}
	// Roles are cluster-wide and not in a pg_dump; the archive grants to nara_app.
	if _, err := pool.Exec(ctx, `DO $$ BEGIN
		IF NOT EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'nara_app') THEN CREATE ROLE nara_app NOLOGIN; END IF;
	END $$; GRANT nara_app TO CURRENT_USER`); err != nil {
		return err
	}
	dsn, env := pgEnv(dbURL)
	dump := exec.CommandContext(ctx, "pg_restore", "--file=-", file)
	dump.Stderr = os.Stderr
	sql, err := dump.StdoutPipe()
	if err != nil {
		return err
	}
	psql := exec.CommandContext(ctx, "psql", "--no-password", "--quiet", "--single-transaction", "-v", "ON_ERROR_STOP=1", "--dbname="+dsn)
	psql.Env, psql.Stdout, psql.Stderr = env, io.Discard, os.Stderr
	// Dropping first means tables added after the backup do not linger.
	psql.Stdin = io.MultiReader(strings.NewReader("SET client_min_messages = warning;\nDROP SCHEMA public CASCADE;\nCREATE SCHEMA public;\n"), header(sql))
	if err := dump.Start(); err != nil {
		return fmt.Errorf("pg_restore: %w", err)
	}
	perr := psql.Run()
	derr := dump.Wait()
	if perr != nil {
		return fmt.Errorf("psql: %w", perr)
	}
	if derr != nil {
		return fmt.Errorf("pg_restore: %w", derr)
	}
	return nil
}

// header drops SET lines for settings an older server lacks (pg_restore 17+
// always prints transaction_timeout in script mode). Only the preamble before
// the first CREATE is filtered, so table data is never touched.
func header(r io.Reader) io.Reader {
	pr, pw := io.Pipe()
	go func() {
		br, body := bufio.NewReader(r), false
		var err error
		for err == nil {
			var line string
			line, err = br.ReadString('\n')
			body = body || strings.HasPrefix(line, "CREATE ")
			if !body && strings.HasPrefix(line, "SET transaction_timeout") {
				continue
			}
			if _, werr := io.WriteString(pw, line); werr != nil {
				err = werr
			}
		}
		if err == io.EOF {
			err = nil
		}
		pw.CloseWithError(err)
	}()
	return pr
}

// Versions reports the applied schema version and the newest this binary embeds.
func Versions(ctx context.Context, pool *pgxpool.Pool) (current, latest int64, err error) {
	db := stdlib.OpenDBFromPool(pool)
	defer db.Close()
	sub, err := fs.Sub(migrations, "migrations")
	if err != nil {
		return 0, 0, err
	}
	p, err := goose.NewProvider(goose.DialectPostgres, db, sub)
	if err != nil {
		return 0, 0, err
	}
	if current, err = p.GetDBVersion(ctx); err != nil {
		return 0, 0, err
	}
	srcs := p.ListSources()
	if len(srcs) > 0 {
		latest = srcs[len(srcs)-1].Version
	}
	return current, latest, nil
}

// BackupBeforeMigrate dumps the database into dir when migrations are pending
// on a non-empty schema (PRD "Upgrade aman"), keeping the newest KeepBackups.
// An empty dir skips it.
func BackupBeforeMigrate(ctx context.Context, pool *pgxpool.Pool, dbURL, dir string) error {
	if dir == "" {
		return nil
	}
	cur, latest, err := Versions(ctx, pool)
	if err != nil || cur == 0 || cur >= latest {
		return err
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	file := filepath.Join(dir, fmt.Sprintf("pre-migrate-%s-v%d.dump", time.Now().UTC().Format("20060102T150405Z"), cur))
	if err := Backup(ctx, dbURL, file); err != nil {
		return fmt.Errorf("backup before migrate (set BACKUP_DIR= to skip): %w", err)
	}
	slog.Info("backup before migrate", "file", file, "from", cur, "to", latest)
	old, _ := filepath.Glob(filepath.Join(dir, "pre-migrate-*.dump"))
	slices.Sort(old) // timestamped names sort oldest first
	for _, f := range old[:max(0, len(old)-KeepBackups)] {
		_ = os.Remove(f)
	}
	return nil
}

// ErrNewerSchema means the restored backup came from a newer release.
var ErrNewerSchema = errors.New("backup schema is newer than this binary; restore with the release that made it")
