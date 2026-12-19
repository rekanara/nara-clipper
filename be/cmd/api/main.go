// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2026 Rekanara Digital Labs

// Command api runs the HTTP server and its maintenance subcommands:
//
//	api                 serve (default)
//	api migrate [cmd]   goose command, default "up"
//	api seed            sync permissions, Super Admin role and user
//	api backup --out F  pg_dump the database (custom format)
//	api restore --in F --confirm   replace the database with a backup
//	api healthcheck     exit 0 when the local server answers /health/live
//	api desktop         the desktop app: Postgres + API + worker + tray (desktop.go)
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/getsentry/sentry-go"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/redis/go-redis/v9"

	authapp "github.com/rekanara/nara-clipper/be/internal/auth/application"
	"github.com/rekanara/nara-clipper/be/internal/kernel"
	"github.com/rekanara/nara-clipper/be/internal/platform/config"
	"github.com/rekanara/nara-clipper/be/internal/platform/crypto"
	"github.com/rekanara/nara-clipper/be/internal/platform/fcm"
	"github.com/rekanara/nara-clipper/be/internal/platform/mail"
	postgres "github.com/rekanara/nara-clipper/be/internal/platform/postgres"
	"github.com/rekanara/nara-clipper/be/internal/platform/postgres/store"
	"github.com/rekanara/nara-clipper/be/internal/platform/storage"
	"github.com/rekanara/nara-clipper/be/internal/policy"
	"github.com/rekanara/nara-clipper/be/internal/server"
	setupdomain "github.com/rekanara/nara-clipper/be/internal/setup/domain"
	setupinfra "github.com/rekanara/nara-clipper/be/internal/setup/infrastructure"
)

func main() {
	if err := run(); err != nil {
		slog.Error("fatal", "err", err)
		os.Exit(1)
	}
}

func run() error {
	// healthcheck runs inside the distroless image (no curl/shell), so it must
	// not need DATABASE_URL or secrets.
	if len(os.Args) > 1 && os.Args[1] == "healthcheck" {
		return healthcheck()
	}
	// The desktop launcher makes its own config (database, secrets, ports).
	// The installed app runs the binary with no arguments (NaraClipper.exe, the .app).
	if len(os.Args) > 1 && os.Args[1] == "desktop" || strings.HasPrefix(strings.ToLower(filepath.Base(os.Args[0])), "naraclipper") {
		return desktopCmd()
	}
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	setupLogger(cfg.LogLevel)
	if cfg.SentryDSN != "" {
		if err := sentry.Init(sentry.ClientOptions{Dsn: cfg.SentryDSN, Environment: cfg.SentryEnvironment, EnableTracing: true}); err != nil {
			return err
		}
		defer sentry.Flush(2 * time.Second)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	cmd := "serve"
	if len(os.Args) > 1 {
		cmd = os.Args[1]
	}
	// The server acts as nara_app so RLS applies; migrate and seed run as the
	// DATABASE_URL user, which owns the schema.
	pool, err := newPool(ctx, cfg.DatabaseURL, cmd == "serve")
	if err != nil {
		return err
	}
	defer pool.Close()

	switch cmd {
	case "migrate":
		goose := "up"
		if len(os.Args) > 2 {
			goose = os.Args[2]
		}
		if goose == "up" {
			if err := postgres.BackupBeforeMigrate(ctx, pool, cfg.DatabaseURL, cfg.BackupDir); err != nil {
				return err
			}
		}
		return postgres.Migrate(ctx, pool, goose, os.Args[min(3, len(os.Args)):]...)
	case "backup", "restore":
		return backupCmd(ctx, cmd, pool, cfg.DatabaseURL, os.Args[2:])
	case "seed":
		return seed(ctx, cfg, store.New(pool))
	case "serve":
		return serve(ctx, cfg, pool, nil)
	default:
		return fmt.Errorf("unknown command %q (serve|migrate|seed|backup|restore)", cmd)
	}
}

// newPool caps how long one statement may hold a connection, so a stuck query
// cannot starve the pool. Override in DATABASE_URL (?statement_timeout=...) if
// a migration needs longer.
func newPool(ctx context.Context, url string, appRole bool) (*pgxpool.Pool, error) {
	pc, err := pgxpool.ParseConfig(url)
	if err != nil {
		return nil, err
	}
	if appRole {
		postgres.AppRole(pc)
	}
	if _, set := pc.ConnConfig.RuntimeParams["statement_timeout"]; !set {
		pc.ConnConfig.RuntimeParams["statement_timeout"] = "30000"
	}
	pc.MaxConnLifetime, pc.HealthCheckPeriod = time.Hour, time.Minute
	return pgxpool.NewWithConfig(ctx, pc)
}

// serve runs the API until ctx ends. In desktop mode, ready (when set) gets
// the link minter once the API answers; without it the link is printed.
func serve(ctx context.Context, cfg config.Config, pool *pgxpool.Pool, ready func(mint func() string)) error {
	d := server.Deps{Cfg: cfg, Pool: pool}
	if cfg.RedisURL != "" {
		opt, err := redis.ParseURL(cfg.RedisURL)
		if err != nil {
			return fmt.Errorf("REDIS_URL: %w", err)
		}
		d.Redis = redis.NewClient(opt)
		defer d.Redis.Close()
		if err := d.Redis.Ping(ctx).Err(); err != nil {
			slog.Warn("redis unreachable at boot; cache and limiter will retry", "err", err)
		}
	}
	d.Mail = mail.NewSMTP(cfg.SMTPHost, cfg.SMTPPort, cfg.SMTPUsername, cfg.SMTPPassword, cfg.SMTPFrom, server.Brand(server.Settings(pool)))
	var err error
	d.Files, err = storage.New(storage.Config{Endpoint: cfg.MinioEndpoint, AccessKey: cfg.MinioAccessKey, SecretKey: cfg.MinioSecretKey, Bucket: cfg.MinioBucket, UseSSL: cfg.MinioUseSSL, PublicEndpoint: cfg.MinioPublicEndpoint, PublicURL: cfg.StoragePublicURL,
		Dir: cfg.StorageDir, SignKey: []byte(crypto.NewKeys(cfg.JWTSecret, cfg.RefreshPepper).HMAC("nara-clipper-storage-url"))})
	if err != nil {
		return err
	}
	if err := d.Files.EnsureBucket(ctx); err != nil {
		return err
	}
	errc := make(chan error, 2)
	if d.Files.Local() {
		go func() {
			if err := d.Files.Serve(ctx, cfg.StorageListen); err != nil {
				errc <- fmt.Errorf("storage server: %w", err)
			}
		}()
		slog.Info("local storage", "dir", cfg.StorageDir, "listen", cfg.StorageListen)
	}
	if cfg.Desktop {
		d.Desktop = authapp.NewDesktopTokens()
	}
	if push, err := fcm.NewFCM(ctx, cfg.FirebaseServiceAccountPath); err != nil {
		slog.Error("firebase init failed; push disabled", "err", err)
	} else if push != nil { // a nil *FCM in the interface would look enabled
		d.Push = push
	}

	f, bg := server.New(d)
	bg.AnnounceSetup(ctx)
	daily := make(chan struct{})
	go func() { bg.Run(ctx); close(daily) }()
	go func() { errc <- f.Listen(fmt.Sprintf("%s:%d", cfg.Host, cfg.Port)) }()
	slog.Info("api listening", "host", cfg.Host, "port", cfg.Port, "env", cfg.Env)
	if d.Desktop != nil {
		if ready == nil {
			fmt.Printf("Open Nara Clipper: %s/api/v1/auth/desktop?t=%s\n", cfg.WebURL, d.Desktop.Mint())
		} else {
			go func() {
				if waitLive(ctx, cfg.Port) {
					ready(d.Desktop.Mint)
				}
			}()
		}
	}
	select {
	case err := <-errc:
		return err
	case <-ctx.Done():
		slog.Info("shutting down")
		err := f.ShutdownWithTimeout(10 * time.Second)
		// ctx is cancelled, so a running cleanup aborts and its transaction rolls
		// back; wait for that so the pool is not closed underneath it.
		select {
		case <-daily:
		case <-time.After(10 * time.Second):
			slog.Warn("maintenance cleanup still running at shutdown")
		}
		return err
	}
}

// seed syncs permissions and system roles, then the Super Admin from env
// when SUPER_ADMIN_* is set (otherwise the setup wizard creates it).
func seed(ctx context.Context, cfg config.Config, q *store.Queries) error {
	if err := setupinfra.SeedRoles(ctx, q); err != nil {
		return err
	}
	if cfg.Desktop && cfg.SuperAdminEmail == "" {
		// The desktop owner signs in through the launcher only (D53).
		cfg.SuperAdminEmail, cfg.SuperAdminPassword = kernel.DesktopOwnerEmail, crypto.RandomToken(32)
	}
	if cfg.Desktop && cfg.DesktopWorkerToken != "" {
		if err := seedDesktopWorker(ctx, q, cfg.DesktopWorkerToken); err != nil {
			return err
		}
	}
	if cfg.SuperAdminEmail == "" || cfg.SuperAdminPassword == "" {
		slog.Info("seed done; no SUPER_ADMIN_* set, create the admin in the setup wizard", "permissions", len(policy.Permissions))
		return nil
	}
	hash, err := crypto.HashPassword(cfg.SuperAdminPassword)
	if err != nil {
		return err
	}
	if err := q.UpsertSuperAdmin(ctx, store.UpsertSuperAdminParams{ID: kernel.NewID(), Email: cfg.SuperAdminEmail, RoleID: setupdomain.SuperAdminRoleID, PasswordHash: &hash}); err != nil {
		return err
	}
	slog.Info("seed done", "permissions", len(policy.Permissions), "superAdmin", cfg.SuperAdminEmail)
	return nil
}

// backupCmd runs on the server host only: shell access there is the Super
// Admin boundary for restore (PRD Ops "restore hanya Super Admin").
func backupCmd(ctx context.Context, cmd string, pool *pgxpool.Pool, dbURL string, args []string) error {
	fs := flag.NewFlagSet(cmd, flag.ContinueOnError)
	out := fs.String("out", "", "archive to write")
	in := fs.String("in", "", "archive to restore")
	confirm := fs.Bool("confirm", false, "required: restore replaces every table")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if cmd == "backup" {
		if *out == "" {
			return errors.New("backup: --out FILE is required")
		}
		if err := postgres.Backup(ctx, dbURL, *out); err != nil {
			return err
		}
		slog.Info("backup written", "file", *out)
		return nil
	}
	if *in == "" || !*confirm {
		return errors.New("restore: --in FILE and --confirm are required; it replaces all data")
	}
	if err := postgres.Restore(ctx, pool, dbURL, *in); err != nil {
		return err
	}
	cur, latest, err := postgres.Versions(ctx, pool)
	if err != nil {
		return err
	}
	if cur > latest {
		return fmt.Errorf("%w (backup v%d, binary v%d)", postgres.ErrNewerSchema, cur, latest)
	}
	slog.Info("restore done", "file", *in, "schema", cur, "pending", latest-cur)
	if cur < latest {
		slog.Warn("backup is from an older release; run `api migrate` next")
	}
	return nil
}

func healthcheck() error {
	port := os.Getenv("APP_PORT")
	if port == "" {
		port = "3000"
	}
	client := http.Client{Timeout: 3 * time.Second}
	res, err := client.Get("http://127.0.0.1:" + port + "/api/v1/health/live")
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return fmt.Errorf("health/live: %s", res.Status)
	}
	return nil
}

// waitLive polls /health/live until the API answers (true) or 30 s pass.
func waitLive(ctx context.Context, port int) bool {
	c := http.Client{Timeout: time.Second}
	for range 60 {
		if res, err := c.Get(fmt.Sprintf("http://127.0.0.1:%d/api/v1/health/live", port)); err == nil {
			res.Body.Close()
			if res.StatusCode == http.StatusOK {
				return true
			}
		}
		select {
		case <-ctx.Done():
			return false
		case <-time.After(500 * time.Millisecond):
		}
	}
	return false
}

// logOut is where the JSON log goes; the desktop app points it at a file.
var logOut io.Writer = os.Stdout

func setupLogger(level string) {
	var l slog.Level
	switch strings.ToLower(level) {
	case "debug":
		l = slog.LevelDebug
	case "warn":
		l = slog.LevelWarn
	case "error", "silent":
		l = slog.LevelError
	default:
		l = slog.LevelInfo
	}
	slog.SetDefault(slog.New(slog.NewJSONHandler(logOut, &slog.HandlerOptions{Level: l})))
}
