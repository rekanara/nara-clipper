// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2026 Rekanara Digital Labs

// Package server wires every feature into one Fiber app.
package server

import (
	"context"
	"fmt"
	"log/slog"
	"regexp"
	"runtime/debug"
	"strings"
	"time"

	"github.com/getsentry/sentry-go"
	"github.com/gofiber/fiber/v2"
	"github.com/gofiber/fiber/v2/middleware/cors"
	"github.com/gofiber/fiber/v2/middleware/helmet"
	"github.com/gofiber/fiber/v2/middleware/limiter"
	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"

	"github.com/rekanara/nara-clipper/be/internal/kernel"
	"github.com/rekanara/nara-clipper/be/internal/platform/docs"
	"github.com/rekanara/nara-clipper/be/internal/platform/httpx"
)

var validRequestID = regexp.MustCompile(`^[\w-]{1,64}$`)

// New builds the HTTP app (routes under /api/v1) and the background work
// (daily cleanup, storage sweeper) for main to run.
func New(d Deps) (*fiber.App, Background) {
	if d.Mail == nil {
		panic("server: Deps.Mail is nil")
	}
	f := fiber.New(fiber.Config{
		// fasthttp reuses request buffers; Immutable makes every string from
		// c.Params/c.Query/c.Body safe to keep after the handler returns.
		Immutable:             true,
		ErrorHandler:          httpx.ErrorHandler,
		DisableStartupMessage: true,
		BodyLimit:             12 << 20,
		// Without these a slow client holds a connection (and goroutine) forever.
		ReadTimeout:  30 * time.Second,
		WriteTimeout: 60 * time.Second,
		IdleTimeout:  120 * time.Second,
		ProxyHeader:  proxyHeader(d.Cfg.TrustProxy),
		// Without it c.IP() returns the raw header, whatever a client wrote.
		EnableIPValidation: true,
	})
	f.Use(recoverPanic, requestID, accessLog(d.Cfg.LogLevel), helmet.New())
	if !d.Cfg.Production() {
		docs.Routes(f)
	}
	if len(d.Cfg.CORSOrigins) > 0 {
		f.Use(cors.New(cors.Config{AllowOrigins: strings.Join(d.Cfg.CORSOrigins, ","), AllowCredentials: true, AllowHeaders: "Authorization,Content-Type,X-Client,X-Request-Id"}))
	}

	store := limiterStorage(d.Redis)
	globalLimit := limiter.New(limiter.Config{Max: d.Cfg.ThrottleLimit, Expiration: time.Minute, Storage: store, LimitReached: tooMany})
	loginLimit := limiter.New(limiter.Config{
		Max: d.Cfg.LoginThrottleLimit, Expiration: time.Minute, Storage: store, LimitReached: tooMany,
		KeyGenerator: func(c *fiber.Ctx) string { return "login:" + c.IP() },
	})
	// Refresh is called by every open tab, so it gets its own, looser bucket.
	refreshLimit := limiter.New(limiter.Config{
		Max: 6 * d.Cfg.LoginThrottleLimit, Expiration: time.Minute, Storage: store, LimitReached: tooMany,
		KeyGenerator: func(c *fiber.Ctx) string { return "refresh:" + c.IP() },
	})
	webhookLimit := limiter.New(limiter.Config{
		Max: d.Cfg.WebhookThrottleLimit, Expiration: time.Minute, Storage: store, LimitReached: tooMany,
		KeyGenerator: func(c *fiber.Ctx) string { return "webhook:" + c.IP() },
	})

	api := f.Group("/api/v1", globalLimit)
	h, bg := wire(d)

	// Public.
	h.system.PublicRoutes(api)
	h.settings.PublicRoutes(api)
	h.integrations.PublicRoutes(api, webhookLimit)
	h.auth.Routes(api, loginLimit, refreshLimit)
	h.setup.PublicRoutes(api, loginLimit)

	// Signed in, no permission: self-service. Phase 1 has one workspace, so
	// every signed-in request runs in it (RLS reads it from the transaction).
	me := api.Group("", h.auth.Authenticate, tenant)
	h.auth.AccountRoutes(me)
	h.account.Routes(me)
	h.files.Routes(me)
	h.notify.Routes(me)

	// Signed in + permission. Guarded routes must name their permission.
	g := h.rbac.Guard(me)
	h.users.Routes(g)
	h.roles.Routes(g)
	h.audit.Routes(g)
	h.settings.Routes(g)
	h.announcements.Routes(g)
	h.integrations.Routes(g)
	h.system.Routes(g)
	h.sources.Routes(g)
	h.ai.Routes(g)
	h.jobs.Routes(g)

	// Workers: their own token, never a user session (PRD 5.5 invariant 7).
	// Several workers can share one NAT address, so their bucket is wider.
	workerLimit := limiter.New(limiter.Config{
		Max: 10 * d.Cfg.ThrottleLimit, Expiration: time.Minute, Storage: store, LimitReached: tooMany,
		KeyGenerator: func(c *fiber.Ctx) string { return "worker:" + c.IP() },
	})
	h.jobs.WorkerRoutes(f.Group("/worker/v1", workerLimit))

	f.Use(func(*fiber.Ctx) error { return fiber.ErrNotFound })
	return f, bg
}

// tenant scopes the request to the caller's workspace (Phase 1: the one).
func tenant(c *fiber.Ctx) error {
	c.SetUserContext(kernel.WithTenant(c.UserContext(), kernel.DefaultTenant))
	return c.Next()
}

// recoverPanic turns a panic into a 500 envelope, logs the stack as JSON and
// reports it to Sentry with the stack attached.
func recoverPanic(c *fiber.Ctx) (err error) {
	defer func() {
		if r := recover(); r != nil {
			stack := string(debug.Stack())
			slog.ErrorContext(c.UserContext(), "panic", "value", fmt.Sprint(r), "path", c.Path(), "requestId", c.Locals("requestid"), "stack", stack)
			sentry.CurrentHub().Recover(r)
			err = httpx.E(500, "INTERNAL_SERVER_ERROR", "Internal Server Error")
		}
	}()
	return c.Next()
}

func tooMany(*fiber.Ctx) error {
	return httpx.E(429, "TOO_MANY_REQUESTS", "Too Many Requests")
}

func proxyHeader(trust bool) string {
	if trust {
		return fiber.HeaderXForwardedFor
	}
	return ""
}

func requestID(c *fiber.Ctx) error {
	id := c.Get(fiber.HeaderXRequestID)
	if !validRequestID.MatchString(id) {
		id = uuid.NewString()
	}
	c.Locals("requestid", id)
	c.Set(fiber.HeaderXRequestID, id)
	return c.Next()
}

func accessLog(level string) fiber.Handler {
	if level == "silent" {
		return func(c *fiber.Ctx) error { return c.Next() }
	}
	return func(c *fiber.Ctx) error {
		start := time.Now()
		err := c.Next()
		status := c.Response().StatusCode()
		if err != nil {
			status = httpx.StatusOf(err)
		}
		slog.Info("http", "method", c.Method(), "path", c.Path(), "status", status, "ms", time.Since(start).Milliseconds(), "requestId", c.Locals("requestid"))
		return err
	}
}

// limiterStorage keeps rate-limit counters in Redis when configured, so limits
// hold across instances; otherwise fiber's in-memory store is used.
func limiterStorage(r *redis.Client) fiber.Storage {
	if r == nil {
		return nil
	}
	return redisStorage{r}
}

type redisStorage struct{ r *redis.Client }

const limiterPrefix = "ratelimit:"

func (s redisStorage) Get(key string) ([]byte, error) {
	v, err := s.r.Get(context.Background(), limiterPrefix+key).Bytes()
	if err == redis.Nil {
		return nil, nil
	}
	return v, err
}

func (s redisStorage) Set(key string, val []byte, exp time.Duration) error {
	return s.r.Set(context.Background(), limiterPrefix+key, val, exp).Err()
}

func (s redisStorage) Delete(key string) error {
	return s.r.Del(context.Background(), limiterPrefix+key).Err()
}

func (s redisStorage) Reset() error { return nil }
func (s redisStorage) Close() error { return nil }
