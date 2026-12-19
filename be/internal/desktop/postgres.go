// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2026 Rekanara Digital Labs

package desktop

import (
	"context"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"
)

// Postgres is the bundled database: a child cluster in <data>/db, reachable
// only on 127.0.0.1 with a generated password. It speaks the same SQL as the
// server install (RLS, LISTEN/NOTIFY, SKIP LOCKED), so nothing above changes.
type Postgres struct {
	l        *Launcher
	Port     int
	password string
}

const dbUser, dbName = "nara", "nara"

func (l *Launcher) Postgres(port int) *Postgres {
	return &Postgres{l: l, Port: port, password: l.Secrets["DB_PASSWORD"]}
}

// BinDir is where initdb, pg_ctl and pg_dump are; "" when they come from PATH.
func (p *Postgres) BinDir() string {
	if pg := p.l.tool("pgsql/bin", "NARA_PG_BIN", "pg_ctl"); filepath.IsAbs(pg) {
		return filepath.Dir(pg)
	}
	return ""
}

func (p *Postgres) URL(db string) string {
	u := url.URL{Scheme: "postgres", User: url.UserPassword(dbUser, p.password), Host: "127.0.0.1:" + strconv.Itoa(p.Port), Path: db, RawQuery: "sslmode=disable"}
	return u.String()
}

func (p *Postgres) run(ctx context.Context, name string, args ...string) error {
	cmd := exec.CommandContext(ctx, p.l.tool("pgsql/bin", "NARA_PG_BIN", name), args...)
	hideWindow(cmd)
	// Output to a file, not a pipe: on Windows the server pg_ctl starts
	// inherits the handle, and a pipe would keep us waiting until it exits.
	out, err := os.CreateTemp(p.l.Path("logs"), "pg-*.out")
	if err != nil {
		return err
	}
	defer os.Remove(out.Name())
	defer out.Close()
	cmd.Stdout, cmd.Stderr = out, out
	if err := cmd.Run(); err != nil {
		msg, _ := os.ReadFile(out.Name())
		return fmt.Errorf("%s: %w: %s", name, err, msg)
	}
	return nil
}

// Start creates the cluster on first run, starts it on Port and makes sure
// the app database exists.
func (p *Postgres) Start(ctx context.Context) error {
	dir := p.l.Path("db")
	if !fileExists(filepath.Join(dir, "PG_VERSION")) {
		pw := p.l.Path("db.pw")
		if err := os.WriteFile(pw, []byte(p.password), 0o600); err != nil {
			return err
		}
		defer os.Remove(pw)
		if err := p.run(ctx, "initdb", "-D", dir, "-U", dbUser, "-E", "UTF8", "--no-locale", "-A", "scram-sha-256", "--pwfile", pw); err != nil {
			return err
		}
		// Settings that never change go in the config once; the port is per
		// launch. No Unix socket: TCP on 127.0.0.1 only, same on every OS.
		conf := "\n# Nara Clipper desktop\nlisten_addresses = '127.0.0.1'\nunix_socket_directories = ''\nmax_connections = 50\n"
		f, err := os.OpenFile(filepath.Join(dir, "postgresql.conf"), os.O_APPEND|os.O_WRONLY, 0o600)
		if err != nil {
			return err
		}
		_, err = f.WriteString(conf)
		if cerr := f.Close(); err == nil {
			err = cerr
		}
		if err != nil {
			return err
		}
	}
	// pg_ctl detaches the server, so one left by a crashed launcher is still
	// up, on last time's port: stop it first.
	if p.run(ctx, "pg_ctl", "status", "-D", dir) == nil {
		_ = p.Stop()
	}
	log := p.l.Path("logs", "postgres.log")
	TrimLog(log)
	if err := p.run(ctx, "pg_ctl", "start", "-D", dir, "-l", log, "-w", "-t", "120", "-o", "-p "+strconv.Itoa(p.Port)); err != nil {
		return fmt.Errorf("database did not start (see %s): %w", log, err)
	}
	return p.ensureDB(ctx)
}

func (p *Postgres) ensureDB(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	c, err := pgx.Connect(ctx, p.URL("postgres"))
	if err != nil {
		return err
	}
	defer c.Close(ctx)
	var ok bool
	if err := c.QueryRow(ctx, "SELECT EXISTS (SELECT 1 FROM pg_database WHERE datname = $1)", dbName).Scan(&ok); err != nil || ok {
		return err
	}
	_, err = c.Exec(ctx, "CREATE DATABASE "+dbName)
	return err
}

// Stop shuts the cluster down cleanly (fast: open sessions are cut).
func (p *Postgres) Stop() error {
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	return p.run(ctx, "pg_ctl", "stop", "-D", p.l.Path("db"), "-m", "fast", "-w")
}
