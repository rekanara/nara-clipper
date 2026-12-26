// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2026 Rekanara Digital Labs

// Package http serves health probes, metrics, admin status and cleanup.
package http

import (
	"context"
	"encoding/json"
	"fmt"
	"runtime"
	"strings"
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/rekanara/nara-clipper/be/internal/platform/httpx"
	"github.com/rekanara/nara-clipper/be/internal/rbac"
	"github.com/rekanara/nara-clipper/be/internal/system/application"
)

// Version is set at build time: -ldflags "-X github.com/rekanara/nara-clipper/be/internal/system/interface/http.Version=1.2.3".
var Version = ""

type Integrations struct {
	Storage bool `json:"storage"`
	Push    bool `json:"push"`
	Payment bool `json:"payment"`
	Mailer  bool `json:"mailer"`
	Google  bool `json:"google"`
}

type Handler struct {
	Svc          *application.Service
	Pool         *pgxpool.Pool // metrics only
	Env          string
	Integrations Integrations
	// StorageUsage reports stored source bytes against the quota.
	StorageUsage func(ctx context.Context) (any, error)
	// Queue reports worker queue health (M5); nil leaves it out.
	Queue func(ctx context.Context) (Queue, error)
	// Newer returns a newer published version or ""; nil turns the check off.
	Newer   func(ctx context.Context) string
	Desktop bool // the update link is the installer, not the upgrade guide
}

const (
	releases     = "https://github.com/rekanara/nara-clipper/releases"
	upgradeGuide = "https://clipper.rekanara.id/docs/upgrading/"
)

// updateURL is where "a new version is out" leads: this system's installer in
// the desktop app, the upgrade guide on a server.
func updateURL(version, goos string, desktop bool) string {
	if !desktop {
		return upgradeGuide
	}
	switch goos {
	case "darwin":
		return releases + "/download/v" + version + "/nara-clipper-" + version + "-macos-arm64.dmg"
	case "windows":
		return releases + "/download/v" + version + "/nara-clipper-" + version + "-windows-x64.exe"
	}
	return releases + "/tag/v" + version
}

// Queue is the worker queue as /metrics and /system/status show it.
type Queue struct {
	Jobs              map[string]map[string]int64 `json:"jobs"` // kind -> status -> count
	OldestWaitSeconds int64                       `json:"oldestWaitSeconds"`
	OnlineWorkers     int64                       `json:"onlineWorkers"`
	Alarms            []string                    `json:"alarms"`
}

func (h Handler) PublicRoutes(r fiber.Router) {
	live := func(c *fiber.Ctx) error { return httpx.OK(c, fiber.Map{"status": "ok"}) }
	r.Get("/health", live)
	r.Get("/health/live", live)
	r.Get("/metrics", h.metrics)
	r.Get("/health/ready", func(c *fiber.Ctx) error {
		db, redis, ready := h.Svc.Checks(c.UserContext())
		res := fiber.Map{"database": db.Status, "redis": redis.Status}
		if !ready {
			raw, _ := json.Marshal(res)
			return httpx.E(503, "NOT_READY", "Dependencies unavailable").WithDetail(string(raw))
		}
		res["status"] = "ok"
		return httpx.OK(c, res)
	})
}

func (h Handler) Routes(g rbac.Guarded) {
	g.Post("/system/maintenance/cleanup", "settings.manage", func(c *fiber.Ctx) error {
		r, err := h.Svc.Cleanup(c.UserContext())
		if err != nil {
			return err
		}
		return httpx.Created(c, r)
	})
	g.Get("/system/update", "settings.manage", func(c *fiber.Ctx) error {
		var v string
		if h.Newer != nil {
			v = h.Newer(c.UserContext())
		}
		if v == "" {
			return httpx.OK(c, fiber.Map{"version": nil, "url": nil, "notesUrl": nil})
		}
		return httpx.OK(c, fiber.Map{
			"version": v, "url": updateURL(v, runtime.GOOS, h.Desktop), "notesUrl": releases + "/tag/v" + v,
		})
	})
	g.Get("/system/status", "settings.manage", func(c *fiber.Ctx) error {
		db, redis, _ := h.Svc.Checks(c.UserContext())
		var version any
		if Version != "" {
			version = Version
		}
		var usage any
		if h.StorageUsage != nil {
			u, err := h.StorageUsage(c.UserContext())
			if err != nil {
				return err
			}
			usage = u
		}
		var queue any
		if h.Queue != nil {
			q, err := h.Queue(c.UserContext())
			if err != nil {
				return err
			}
			queue = q
		}
		return httpx.OK(c, fiber.Map{
			"version": version, "environment": h.Env, "uptimeSeconds": int(time.Since(application.Started).Seconds()),
			"checks": fiber.Map{"database": db, "redis": redis}, "integrations": h.Integrations, "storage": usage, "queue": queue,
		})
	})
}

// metrics is a minimal Prometheus text exposition of Go runtime stats.
// ponytail: add prometheus/client_golang when you need histograms or labels.
func (h Handler) metrics(c *fiber.Ctx) error {
	var m runtime.MemStats
	runtime.ReadMemStats(&m)
	st := h.Pool.Stat()
	var b strings.Builder
	gauge := func(name, help string, v any) {
		fmt.Fprintf(&b, "# HELP %s %s\n# TYPE %s gauge\n%s %v\n", name, help, name, name, v)
	}
	gauge("process_uptime_seconds", "Process uptime.", int(time.Since(application.Started).Seconds()))
	gauge("go_goroutines", "Number of goroutines.", runtime.NumGoroutine())
	gauge("go_memstats_alloc_bytes", "Heap bytes allocated and in use.", m.Alloc)
	gauge("go_memstats_sys_bytes", "Bytes obtained from the OS.", m.Sys)
	gauge("go_gc_cycles_total", "Completed GC cycles.", m.NumGC)
	gauge("db_pool_acquired_conns", "Database connections in use.", st.AcquiredConns())
	gauge("db_pool_idle_conns", "Idle database connections.", st.IdleConns())
	gauge("db_pool_total_conns", "Open database connections.", st.TotalConns())
	if h.Queue != nil {
		if q, err := h.Queue(c.UserContext()); err == nil {
			gauge("nara_workers_online", "Workers seen in the last minute.", q.OnlineWorkers)
			gauge("nara_queue_oldest_wait_seconds", "Age of the oldest queued job.", q.OldestWaitSeconds)
			b.WriteString("# HELP nara_jobs Live jobs by kind and status.\n# TYPE nara_jobs gauge\n")
			for kind, m := range q.Jobs {
				for status, n := range m {
					fmt.Fprintf(&b, "nara_jobs{kind=%q,status=%q} %d\n", kind, status, n)
				}
			}
		}
	}
	c.Set(fiber.HeaderContentType, "text/plain; version=0.0.4; charset=utf-8")
	return c.SendString(b.String())
}
