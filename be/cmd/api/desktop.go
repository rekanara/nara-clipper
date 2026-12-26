// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2026 Rekanara Digital Labs

package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"path/filepath"
	"slices"
	"strconv"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/rekanara/nara-clipper/be/internal/desktop"
	jobsapp "github.com/rekanara/nara-clipper/be/internal/jobs/application"
	"github.com/rekanara/nara-clipper/be/internal/kernel"
	"github.com/rekanara/nara-clipper/be/internal/platform/config"
	postgres "github.com/rekanara/nara-clipper/be/internal/platform/postgres"
	"github.com/rekanara/nara-clipper/be/internal/platform/postgres/store"
	sysinfra "github.com/rekanara/nara-clipper/be/internal/system/infrastructure"
	syshttp "github.com/rekanara/nara-clipper/be/internal/system/interface/http"
)

// desktopCmd is `api desktop`, what the installed app runs (M9b, D53): it
// starts Postgres, migrates, starts the API and a worker, shows the tray icon
// and opens the dashboard. Quitting from the menu stops all of it.
//
//	--quit      stop a running app and wait for it (the uninstaller)
//	--headless  no tray, no browser: print the sign-in link (the smoke test)
func desktopCmd() error {
	l, err := desktop.Open()
	if err != nil {
		return err
	}
	if slices.Contains(os.Args, "--quit") {
		if !l.Quit() {
			return errors.New("the app did not stop")
		}
		return nil
	}
	headless := slices.Contains(os.Args, "--headless")
	if l.Forward() {
		return nil // already running: that launcher opened the dashboard
	}
	// No .env from wherever the app was started; everything comes from here.
	if err := os.Chdir(l.Data); err != nil {
		return err
	}
	logPath := l.Path("logs", "app.log")
	desktop.TrimLog(logPath)
	if f, err := os.OpenFile(logPath, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600); err == nil {
		defer f.Close()
		logOut = f
	}
	setupLogger("info")

	ctx, quit := context.WithCancel(context.Background())
	defer quit()
	sig, stop := signal.NotifyContext(ctx, os.Interrupt, syscall.SIGTERM)
	defer stop()
	go func() { <-sig.Done(); quit() }() // logout or Ctrl+C quits like the menu

	var open atomic.Pointer[func()] // set once the dashboard answers
	openDashboard := func() {
		if fn := open.Load(); fn != nil {
			(*fn)()
		}
	}
	if headless {
		show := func(url string) { fmt.Println("open:", url) }
		err := launch(ctx, l, nil, &open, show, quit)
		l.Done()
		if err != nil {
			slog.Error("desktop app failed", "err", err)
		}
		return err
	}
	desktop.RunTray(desktop.TrayActions{
		Open:     openDashboard,
		OpenData: func() { _ = desktop.OpenURL(l.Data) },
		OpenLogs: func() { _ = desktop.OpenURL(l.Path("logs")) },
		Update:   func() { _ = desktop.OpenURL(desktop.ReleasesURL) },
		Quit:     quit,
	}, func(t *desktop.Tray) {
		defer desktop.QuitTray()
		defer l.Done()
		show := func(url string) {
			if err := desktop.OpenURL(url); err != nil {
				slog.Error("open browser", "err", err)
			}
		}
		if err := launch(ctx, l, t, &open, show, quit); err != nil && ctx.Err() == nil {
			slog.Error("desktop app failed", "err", err)
			t.Status("Could not start. Open the logs folder for details.")
			<-ctx.Done() // keep the menu up so the logs can be opened
		}
	})
	return nil
}

// launch runs everything until ctx ends, then stops it in reverse order:
// worker, API, database.
func launch(ctx context.Context, l *desktop.Launcher, t *desktop.Tray, open *atomic.Pointer[func()], show func(string), quit func()) error {
	var ports [3]int
	for i := range ports {
		p, err := desktop.FreePort()
		if err != nil {
			return err
		}
		ports[i] = p
	}
	dbPort, apiPort, filesPort := ports[0], ports[1], ports[2]

	t.Status("Starting the database…")
	pg := l.Postgres(dbPort)
	if err := pg.Start(ctx); err != nil {
		return err
	}
	defer func() {
		if err := pg.Stop(); err != nil {
			slog.Error("database stop", "err", err)
		}
	}()

	web := os.Getenv("NARA_WEB_DIR")
	if web == "" {
		web = filepath.Join(l.Resources, "web")
	}
	env := map[string]string{
		"APP_ENV":              "production",
		"APP_MODE":             "desktop",
		"APP_PORT":             strconv.Itoa(apiPort),
		"DATABASE_URL":         pg.URL("nara"),
		"JWT_ACCESS_SECRET":    l.Secrets["JWT_ACCESS_SECRET"],
		"REFRESH_TOKEN_PEPPER": l.Secrets["REFRESH_TOKEN_PEPPER"],
		"APP_ENCRYPTION_KEYS":  l.Secrets["APP_ENCRYPTION_KEYS"],
		"DESKTOP_WORKER_TOKEN": l.Secrets["DESKTOP_WORKER_TOKEN"],
		"STORAGE_DIR":          l.Path("media"),
		"STORAGE_LISTEN":       "127.0.0.1:" + strconv.Itoa(filesPort),
		"WEB_DIR":              web,
		"BACKUP_DIR":           l.Path("backups"),
		"PATH":                 l.ToolPath(), // pg_dump for the pre-migration backup
		// One person on one computer: a 2 GB upload alone signs ~130 parts a minute.
		"THROTTLE_LIMIT": "100000",
	}
	for k, v := range env {
		if err := os.Setenv(k, v); err != nil {
			return err
		}
	}
	cfg, err := config.Load()
	if err != nil {
		return err
	}

	t.Status("Updating the database…")
	owner, err := newPool(ctx, cfg.DatabaseURL, false)
	if err != nil {
		return err
	}
	err = postgres.BackupBeforeMigrate(ctx, owner, cfg.DatabaseURL, cfg.BackupDir)
	if err == nil {
		err = postgres.Migrate(ctx, owner, "up")
	}
	if err == nil {
		err = seed(ctx, cfg, store.New(owner))
	}
	owner.Close()
	if err != nil {
		return err
	}
	pool, err := newPool(ctx, cfg.DatabaseURL, true)
	if err != nil {
		return err
	}
	defer pool.Close()

	t.Status("Starting…")
	var wg sync.WaitGroup
	defer wg.Wait() // the worker is gone before the database stops
	return serve(ctx, cfg, pool, func(mint func() string) {
		fn := func() { show(cfg.WebURL + "/api/v1/auth/desktop?t=" + mint()) }
		open.Store(&fn)
		t.Ready()
		wg.Add(2)
		go func() { defer wg.Done(); l.RunWorker(ctx, cfg.WebURL, t.Status) }()
		go func() {
			defer wg.Done()
			if err := l.Listen(ctx, fn, quit); err != nil {
				slog.Error("launcher control port", "err", err)
			}
		}()
		go checkUpdates(ctx, t)
		fn()
	})
}

// checkUpdates shows "Version X is available" in the menu; daily (A13).
func checkUpdates(ctx context.Context, t *desktop.Tray) {
	releases := &sysinfra.Releases{Current: syshttp.Version}
	for {
		if v := releases.Newer(ctx); v != "" {
			t.Offer(v)
			return
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(time.Hour): // Releases itself asks once a day
		}
	}
}

// seedDesktopWorker registers the app's own worker once, with the token the
// launcher keeps in secrets.env.
func seedDesktopWorker(ctx context.Context, q *store.Queries, token string) error {
	hash := jobsapp.HashToken(token)
	_, err := q.WorkerByTokenHash(ctx, hash)
	if !errors.Is(err, pgx.ErrNoRows) {
		return err
	}
	tenant := kernel.DefaultTenant
	if _, err := q.CreateWorker(ctx, store.CreateWorkerParams{ID: kernel.NewID(), TenantID: &tenant, Name: "This computer", TokenHash: hash}); err != nil {
		return fmt.Errorf("register the desktop worker: %w", err)
	}
	return nil
}
