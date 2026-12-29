// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2026 Rekanara Digital Labs

package server

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/redis/go-redis/v9"

	accountapp "github.com/rekanara/nara-clipper/be/internal/account/application"
	accountinfra "github.com/rekanara/nara-clipper/be/internal/account/infrastructure"
	accounthttp "github.com/rekanara/nara-clipper/be/internal/account/interface/http"
	aiapp "github.com/rekanara/nara-clipper/be/internal/ai/application"
	aidomain "github.com/rekanara/nara-clipper/be/internal/ai/domain"
	aiinfra "github.com/rekanara/nara-clipper/be/internal/ai/infrastructure"
	aihttp "github.com/rekanara/nara-clipper/be/internal/ai/interface/http"
	annapp "github.com/rekanara/nara-clipper/be/internal/announcements/application"
	anninfra "github.com/rekanara/nara-clipper/be/internal/announcements/infrastructure"
	annhttp "github.com/rekanara/nara-clipper/be/internal/announcements/interface/http"
	auditapp "github.com/rekanara/nara-clipper/be/internal/audit/application"
	auditinfra "github.com/rekanara/nara-clipper/be/internal/audit/infrastructure"
	audithttp "github.com/rekanara/nara-clipper/be/internal/audit/interface/http"
	authapp "github.com/rekanara/nara-clipper/be/internal/auth/application"
	authinfra "github.com/rekanara/nara-clipper/be/internal/auth/infrastructure"
	authhttp "github.com/rekanara/nara-clipper/be/internal/auth/interface/http"
	filesapp "github.com/rekanara/nara-clipper/be/internal/files/application"
	filesinfra "github.com/rekanara/nara-clipper/be/internal/files/infrastructure"
	fileshttp "github.com/rekanara/nara-clipper/be/internal/files/interface/http"
	intapp "github.com/rekanara/nara-clipper/be/internal/integrations/application"
	intinfra "github.com/rekanara/nara-clipper/be/internal/integrations/infrastructure"
	inthttp "github.com/rekanara/nara-clipper/be/internal/integrations/interface/http"
	jobsapp "github.com/rekanara/nara-clipper/be/internal/jobs/application"
	jobsdomain "github.com/rekanara/nara-clipper/be/internal/jobs/domain"
	jobsinfra "github.com/rekanara/nara-clipper/be/internal/jobs/infrastructure"
	jobshttp "github.com/rekanara/nara-clipper/be/internal/jobs/interface/http"
	notifyapp "github.com/rekanara/nara-clipper/be/internal/notify/application"
	notifydomain "github.com/rekanara/nara-clipper/be/internal/notify/domain"
	notifyinfra "github.com/rekanara/nara-clipper/be/internal/notify/infrastructure"
	notifyhttp "github.com/rekanara/nara-clipper/be/internal/notify/interface/http"
	"github.com/rekanara/nara-clipper/be/internal/platform/config"
	"github.com/rekanara/nara-clipper/be/internal/platform/crypto"
	"github.com/rekanara/nara-clipper/be/internal/platform/fcm"
	"github.com/rekanara/nara-clipper/be/internal/platform/mail"
	"github.com/rekanara/nara-clipper/be/internal/platform/postgres"
	"github.com/rekanara/nara-clipper/be/internal/platform/storage"
	"github.com/rekanara/nara-clipper/be/internal/rbac"
	rbacdomain "github.com/rekanara/nara-clipper/be/internal/rbac/domain"
	recipedomain "github.com/rekanara/nara-clipper/be/internal/recipe/domain"
	rolesapp "github.com/rekanara/nara-clipper/be/internal/roles/application"
	rolesinfra "github.com/rekanara/nara-clipper/be/internal/roles/infrastructure"
	roleshttp "github.com/rekanara/nara-clipper/be/internal/roles/interface/http"
	settingsapp "github.com/rekanara/nara-clipper/be/internal/settings/application"
	settingsinfra "github.com/rekanara/nara-clipper/be/internal/settings/infrastructure"
	settingshttp "github.com/rekanara/nara-clipper/be/internal/settings/interface/http"
	setupapp "github.com/rekanara/nara-clipper/be/internal/setup/application"
	setupdomain "github.com/rekanara/nara-clipper/be/internal/setup/domain"
	setupinfra "github.com/rekanara/nara-clipper/be/internal/setup/infrastructure"
	setuphttp "github.com/rekanara/nara-clipper/be/internal/setup/interface/http"
	sourceapp "github.com/rekanara/nara-clipper/be/internal/source/application"
	sourcedomain "github.com/rekanara/nara-clipper/be/internal/source/domain"
	sourceinfra "github.com/rekanara/nara-clipper/be/internal/source/infrastructure"
	sourcehttp "github.com/rekanara/nara-clipper/be/internal/source/interface/http"
	sysapp "github.com/rekanara/nara-clipper/be/internal/system/application"
	sysinfra "github.com/rekanara/nara-clipper/be/internal/system/infrastructure"
	syshttp "github.com/rekanara/nara-clipper/be/internal/system/interface/http"
	usersapp "github.com/rekanara/nara-clipper/be/internal/users/application"
	usersinfra "github.com/rekanara/nara-clipper/be/internal/users/infrastructure"
	usershttp "github.com/rekanara/nara-clipper/be/internal/users/interface/http"
)

// Deps are the process-level adapters main builds once.
type Deps struct {
	Cfg   config.Config
	Pool  *pgxpool.Pool
	Redis *redis.Client // nil when REDIS_URL is unset
	Mail  mail.Sender
	Files *storage.Store // nil when object storage is not configured
	Push  fcm.Pusher     // nil when Firebase is not configured
	// Desktop mints launcher sign-in links; set only in APP_MODE=desktop.
	Desktop *authapp.DesktopTokens
}

// Settings reads the app settings without a full server, e.g. for the mail brand.
func Settings(pool *pgxpool.Pool) *settingsapp.Service {
	return &settingsapp.Service{Repo: settingsinfra.Repository{DB: postgres.New(pool)}}
}

// Brand feeds the mailer from app settings; defaults on any error.
func Brand(s *settingsapp.Service) func(context.Context) mail.Brand {
	str := func(p *string) string {
		if p == nil {
			return ""
		}
		return *p
	}
	return func(ctx context.Context) mail.Brand {
		v, _ := s.Get(ctx)
		return mail.Brand{AppName: v.AppName, Tagline: str(v.Tagline), LogoURL: str(v.LogoURL), SupportEmail: str(v.SupportEmail), SupportPhone: str(v.SupportPhone), EmailFooter: str(v.EmailFooter), Address: v.FullAddress()}
	}
}

// handlers is every feature wired to its adapters.
type handlers struct {
	rbac          *rbac.RBAC
	auth          authhttp.Handler
	account       accounthttp.Handler
	files         fileshttp.Handler
	notify        notifyhttp.Handler
	users         usershttp.Handler
	roles         roleshttp.Handler
	audit         audithttp.Handler
	settings      settingshttp.Handler
	announcements annhttp.Handler
	integrations  inthttp.Handler
	system        syshttp.Handler
	sources       sourcehttp.Handler
	ai            aihttp.Handler
	setup         setuphttp.Handler
	jobs          jobshttp.Handler
}

// Background is the work that runs beside the HTTP server.
type Background struct {
	System  *sysapp.Service
	Sweeper *sourceapp.Sweeper
	Setup   *setupapp.Service
	Jobs    *jobsapp.Service
	Events  *jobsinfra.Hub
	Lock    func(ctx context.Context, key int64, fn func(ctx context.Context) error) (bool, error)
}

// Run blocks until ctx ends: daily maintenance and the storage sweeper.
func (b Background) Run(ctx context.Context) {
	var wg sync.WaitGroup
	wg.Go(func() { b.System.RunDaily(ctx) })
	wg.Go(func() { b.Sweeper.Run(ctx, 15*time.Minute) })
	wg.Go(func() { b.Jobs.Loop(ctx, 15*time.Second, b.Lock) })
	wg.Go(func() { b.Events.Run(ctx) })
	wg.Wait()
}

// AnnounceSetup logs the setup token while the install has no user yet.
func (b Background) AnnounceSetup(ctx context.Context) {
	if st, err := b.Setup.Status(ctx); err == nil && st.NeedsAdmin {
		slog.Warn("first install: open the web app at /setup to create the administrator", "setupToken", b.Setup.Token)
	}
}

func wire(d Deps) (handlers, Background) {
	db := postgres.New(d.Pool)
	keys := crypto.NewKeys(d.Cfg.JWTSecret, d.Cfg.RefreshPepper)
	keyring, err := crypto.ParseKeyring(d.Cfg.EncryptionKeys)
	if err != nil {
		panic("server: " + err.Error()) // config.Load already validated it
	}
	files := filesinfra.Storage{Store: d.Files}

	auditor := &auditapp.Service{Repo: auditinfra.Repository{DB: db}}
	rb := rbac.New(db.Q(context.Background()), d.Redis)

	settings := &settingsapp.Service{Repo: settingsinfra.Repository{DB: db}, Images: d.Files, Audit: auditor}
	setting := func(ctx context.Context) (int, bool) {
		v, _ := settings.Get(ctx)
		return v.MaintenanceRetentionDays, v.PushNotificationsEnabled
	}

	auth := &authapp.Service{
		Repo: authinfra.Repository{DB: db}, Crypto: authinfra.Crypto{Keys: keys}, OTP: authinfra.TOTP{},
		Mail: authinfra.Mailer{Sender: d.Mail}, Tx: db, Audit: auditor, WebURL: d.Cfg.WebURL,
		Google: authapp.GoogleSignUp{AllowedDomains: d.Cfg.GoogleAllowedDomains, NewUserRole: setupdomain.ClipperRoleID},
	}
	var google authhttp.GoogleClient
	if d.Cfg.GoogleEnabled() {
		google = &authinfra.Google{Issuer: d.Cfg.GoogleIssuer, ClientID: d.Cfg.GoogleClientID, ClientSecret: d.Cfg.GoogleClientSecret, RedirectURL: d.Cfg.GoogleRedirectURL}
	}

	var sourceStore sourcedomain.Storage
	var sweepStore sourcedomain.SweepStorage
	if d.Files != nil { // a nil *Store inside the interface would look configured
		st := sourceinfra.Storage{Store: d.Files}
		sourceStore, sweepStore = st, st
	}
	var jobsStore jobsdomain.Storage
	if d.Files != nil {
		jobsStore = jobsinfra.Storage{Store: d.Files}
	}
	hub := jobsinfra.NewHub(d.Pool)
	ai := &aiapp.Service{Repo: aiinfra.Repository{DB: db}, Cipher: keyring, Audit: auditor, Tx: db}
	jobs := &jobsapp.Service{
		Repo: jobsinfra.Repository{DB: db}, Tx: db, Store: jobsStore, Audit: auditor, Token: crypto.RandomToken,
		Limits: func(ctx context.Context) jobsdomain.Limits {
			v, _ := settings.Get(ctx)
			cd := v.ClipDefaults
			return jobsdomain.Limits{Defaults: jobsdomain.Settings{Clips: cd.Clips, MinMs: cd.MinMs, MaxMs: cd.MaxMs, Aspect: cd.Aspect, Style: cd.Style, Layout: cd.Layout, Language: cd.Language, Watermark: (*jobsdomain.Watermark)(cd.Watermark), Tighten: cd.Tighten, Hook: cd.Hook},
				RunsPerUser: v.Queue.RunsPerUser, RunsPerInstall: v.Queue.RunsPerInstall,
				URLMaxSeconds: v.URLMaxDurationMin * 60, URLMaxBytes: v.URLMaxBytes, LLMMoments: v.Features.LLMMoments}
		},
		LLM: func(ctx context.Context) ([]jobsdomain.LLM, error) {
			specs, err := ai.Chain(ctx, aidomain.TaskMoments)
			out := make([]jobsdomain.LLM, len(specs))
			for i, sp := range specs {
				out[i] = jobsdomain.LLM(sp)
			}
			return out, err
		},
		HasLLM: func(ctx context.Context) (bool, error) { return ai.Ready(ctx, aidomain.TaskMoments) },
		Ping: func(ctx context.Context, id string) (jobsdomain.LLM, error) {
			sp, err := ai.PingSpec(ctx, id)
			return jobsdomain.LLM(sp), err
		},
		PingDone: func(ctx context.Context, id string, r jobsdomain.PingResult) error {
			t := aidomain.Test{Status: aidomain.TestFailed, Ms: r.Ms, Model: r.Model, Error: r.Error}
			if r.OK {
				t.Status = aidomain.TestOK
			}
			return ai.RecordTest(ctx, id, t)
		},
		ValidateRecipe: func(raw []byte) error {
			fields, err := recipedomain.Validate(raw)
			if err == nil && len(fields) == 0 {
				fields, err = recipedomain.Check(raw)
			}
			if err != nil {
				return err
			}
			if len(fields) > 0 {
				return fmt.Errorf("%s: %s", fields[0].Path, fields[0].Message)
			}
			return nil
		},
	}
	ai.EnqueuePing = jobs.EnqueuePing
	sources := &sourceapp.Service{Repo: sourceinfra.Repository{DB: db}, Store: sourceStore, Audit: auditor, Tx: db, EnqueueDownload: jobs.EnqueueDownload,
		Limits: func(ctx context.Context) sourcedomain.Limits {
			v, _ := settings.Get(ctx)
			return sourcedomain.Limits{UploadMaxBytes: v.UploadMaxBytes, SourceRetentionDays: v.SourceRetentionDays, URLDownload: v.Features.URLDownload}
		}}
	sweeper := &sourceapp.Sweeper{Repo: sourceinfra.Repository{DB: db}, Store: sweepStore, Lock: db.TryLock}

	storageCheck := func(ctx context.Context) error {
		if d.Files == nil {
			return errors.New("object storage is not configured: set MINIO_ENDPOINT, MINIO_ACCESS_KEY, MINIO_SECRET_KEY (or STORAGE_DIR for a local folder)")
		}
		return d.Files.Probe(ctx)
	}
	setup := &setupapp.Service{
		Repo: setupinfra.Repository{DB: db}, Hash: crypto.HashPassword, Token: keys.HMAC("nara-clipper-setup")[:24],
		Google: google != nil, Audit: auditor,
		Checks: map[string]func(context.Context) error{"database": d.Pool.Ping, "storage": storageCheck},
	}

	var pusher notifydomain.Pusher
	if d.Push != nil {
		pusher = notifyinfra.Pusher{Pusher: d.Push}
	}
	notify := &notifyapp.Service{Repo: notifyinfra.Repository{DB: db}, Tx: db, Push: pusher,
		PushAllowed: func(ctx context.Context) bool { _, on := setting(ctx); return on }}

	integrations := &intapp.Service{Repo: intinfra.Repository{DB: db}, Audit: auditor, Token: crypto.RandomToken, MidtransServerKey: d.Cfg.MidtransServerKey}

	var redisPing func(context.Context) error
	if d.Redis != nil {
		redisPing = func(ctx context.Context) error { return d.Redis.Ping(ctx).Err() }
	}
	var newer func(context.Context) string // nil: UPDATE_CHECK=false
	if d.Cfg.UpdateCheck {
		newer = (&sysinfra.Releases{Current: syshttp.Version}).Newer
	}
	system := &sysapp.Service{DB: d.Pool.Ping, Redis: redisPing, Cleaner: sysinfra.Cleaner{Pool: d.Pool},
		RetentionDays: func(ctx context.Context) int { days, _ := setting(ctx); return days }}

	return handlers{
		rbac: rb,
		auth: authhttp.Handler{
			Svc: auth,
			Grants: func(c *fiber.Ctx, roleID string) ([]rbacdomain.Grant, error) {
				return rb.Grants(c.UserContext(), roleID)
			},
			AvatarURL: d.Files.URL,
			Google:    google,
			WebURL:    d.Cfg.WebURL,
			Desktop:   d.Desktop,
		},
		account: accounthttp.Handler{Svc: &accountapp.Service{Repo: accountinfra.Repository{DB: db}, Audit: auditor}},
		files:   fileshttp.Handler{Svc: &filesapp.Service{Repo: filesinfra.Repository{DB: db}, Store: files, Audit: auditor}},
		notify:  notifyhttp.Handler{Svc: notify},
		users: usershttp.Handler{
			Svc:   &usersapp.Service{Repo: usersinfra.Repository{DB: db, AvatarURL: d.Files.URL}, Creds: auth, Tx: db, Audit: auditor},
			Audit: auditor,
		},
		roles:    roleshttp.Handler{Svc: &rolesapp.Service{Repo: rolesinfra.Repository{DB: db}, Cache: rb, Tx: db, Audit: auditor}},
		audit:    audithttp.Handler{Svc: auditor},
		settings: settingshttp.Handler{Svc: settings, Desktop: d.Cfg.Desktop},
		announcements: annhttp.Handler{Svc: &annapp.Service{
			Repo: anninfra.Repository{DB: db}, Images: d.Files, Push: anninfra.Broadcaster{Notify: notify}, Audit: auditor,
		}},
		integrations: inthttp.Handler{Svc: integrations},
		system: syshttp.Handler{Svc: system, Pool: d.Pool, Env: d.Cfg.Env, Integrations: syshttp.Integrations{
			Storage: d.Files.Enabled(), Push: d.Push != nil, Payment: integrations.PaymentEnabled(), Mailer: d.Cfg.SMTPHost != "",
			Google: google != nil,
		}, StorageUsage: func(ctx context.Context) (any, error) { return sweeper.Usage(ctx, d.Cfg.StorageQuotaBytes) },
			Queue: func(ctx context.Context) (syshttp.Queue, error) {
				h, err := jobs.Health(ctx)
				q := syshttp.Queue{Jobs: h.Jobs, OnlineWorkers: h.OnlineWorkers, Alarms: h.Alarms}
				if h.OldestQueuedAt != nil {
					q.OldestWaitSeconds = int64(time.Since(*h.OldestQueuedAt).Seconds())
				}
				return q, err
			}, Newer: newer, Desktop: d.Cfg.Desktop},
		sources: sourcehttp.Handler{Svc: sources},
		ai:      aihttp.Handler{Svc: ai},
		setup:   setuphttp.Handler{Svc: setup},
		jobs:    jobshttp.Handler{Svc: jobs, Events: hub},
	}, Background{System: system, Sweeper: sweeper, Setup: setup, Jobs: jobs, Events: hub, Lock: db.TryLock}
}
