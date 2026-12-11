// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2026 Rekanara

// Package http mounts the worker API (/worker/v1, worker token only) and the
// clip-run, worker and job routes for signed-in users.
package http

import (
	"encoding/json"
	"strings"

	"github.com/gofiber/fiber/v2"

	"github.com/rekanara/nara-clipper/be/internal/jobs/application"
	"github.com/rekanara/nara-clipper/be/internal/jobs/domain"
	"github.com/rekanara/nara-clipper/be/internal/platform/httpx"
	"github.com/rekanara/nara-clipper/be/internal/rbac"
)

type Handler struct{ Svc *application.Service }

const workerKey = "worker"

func worker(c *fiber.Ctx) domain.Worker { return c.Locals(workerKey).(domain.Worker) }

// authWorker accepts only worker tokens; a user JWT never matches (invariant 7).
func (h Handler) authWorker(c *fiber.Ctx) error {
	tok, _ := strings.CutPrefix(c.Get(fiber.HeaderAuthorization), "Bearer ")
	w, err := h.Svc.Authenticate(c.UserContext(), tok)
	if err != nil {
		return err
	}
	c.Locals(workerKey, w)
	return c.Next()
}

type beatReq struct {
	Progress float32 `json:"progress" validate:"min=0,max=1"`
}

type uploadsReq struct {
	Files []string `json:"files" validate:"required,min=1,max=200,dive,max=64"`
}

type completeReq struct {
	Result json.RawMessage `json:"result"`
}

// WorkerRoutes mounts the worker contract (PRD 6.2, plan M5 §6.1).
func (h Handler) WorkerRoutes(r fiber.Router) {
	r.Use(h.authWorker)
	r.Post("/register", func(c *fiber.Ctx) error {
		var b domain.Capabilities
		if err := httpx.Body(c, &b); err != nil {
			return err
		}
		if err := h.Svc.Register(c.UserContext(), worker(c), b); err != nil {
			return err
		}
		return httpx.OK(c, fiber.Map{"worker_id": worker(c).ID, "heartbeat_s": domain.HeartbeatSeconds, "lease_s": domain.LeaseSeconds})
	})
	r.Post("/claim", func(c *fiber.Ctx) error {
		job, err := h.Svc.Claim(c.UserContext(), worker(c))
		if err != nil {
			return err
		}
		if job == nil {
			return httpx.OK(c, nil)
		}
		return httpx.OK(c, job)
	})
	r.Post("/jobs/:id/heartbeat", func(c *fiber.Ctx) error {
		var b beatReq
		if err := httpx.Body(c, &b); err != nil {
			return err
		}
		until, cancel, err := h.Svc.Beat(c.UserContext(), worker(c), c.Params("id"), b.Progress)
		if err != nil {
			return err
		}
		return httpx.OK(c, fiber.Map{"lease_until": until, "cancel": cancel})
	})
	r.Post("/jobs/:id/uploads", func(c *fiber.Ctx) error {
		var b uploadsReq
		if err := httpx.Body(c, &b); err != nil {
			return err
		}
		urls, err := h.Svc.UploadURLs(c.UserContext(), worker(c), c.Params("id"), b.Files)
		if err != nil {
			return err
		}
		return httpx.OK(c, fiber.Map{"urls": urls})
	})
	r.Post("/jobs/:id/complete", func(c *fiber.Ctx) error {
		var b completeReq
		if err := httpx.Body(c, &b); err != nil {
			return err
		}
		if err := h.Svc.Complete(c.UserContext(), worker(c), c.Params("id"), b.Result); err != nil {
			return err
		}
		return httpx.OK(c, nil)
	})
	r.Post("/jobs/:id/fail", func(c *fiber.Ctx) error {
		var b application.Failure
		if err := httpx.Body(c, &b); err != nil {
			return err
		}
		if err := h.Svc.Fail(c.UserContext(), worker(c), c.Params("id"), b); err != nil {
			return err
		}
		return httpx.OK(c, nil)
	})
}

type runReq struct {
	SourceID string  `json:"sourceId" validate:"required,uuid"`
	Clips    *int    `json:"clips" validate:"omitempty,min=1,max=30"`
	MinMs    *int    `json:"minMs" validate:"omitempty,min=5000,max=180000"`
	MaxMs    *int    `json:"maxMs" validate:"omitempty,min=5000,max=180000"`
	Aspect   *string `json:"aspect" validate:"omitempty,oneof=9:16 1:1 16:9 4:5"`
	Style    *string `json:"style" validate:"omitempty,min=1,max=60"`
	Language *string `json:"language" validate:"omitempty,min=2,max=10"`
}

func (b runReq) settings() (domain.Settings, error) {
	st := domain.DefaultSettings()
	if b.Clips != nil {
		st.Clips = *b.Clips
	}
	if b.MinMs != nil {
		st.MinMs = *b.MinMs
	}
	if b.MaxMs != nil {
		st.MaxMs = *b.MaxMs
	}
	if b.Aspect != nil {
		st.Aspect = *b.Aspect
	}
	if b.Style != nil {
		st.Style = *b.Style
	}
	st.Language = b.Language
	return st, httpx.Check(&st)
}

type workerReq struct {
	Name   string `json:"name" validate:"required,min=1,max=80"`
	Shared bool   `json:"shared"`
}

type jobQuery struct {
	httpx.Pagination
	Status string `query:"status" validate:"omitempty,oneof=QUEUED CLAIMED RUNNING SUCCEEDED FAILED CANCELED"`
	Kind   string `query:"kind" validate:"max=40"`
	RunID  string `query:"runId" validate:"omitempty,uuid"`
}

func (h Handler) Routes(g rbac.Guarded) {
	g.Post("/runs", "runs.create", func(c *fiber.Ctx) error {
		var b runReq
		if err := httpx.Body(c, &b); err != nil {
			return err
		}
		st, err := b.settings()
		if err != nil {
			return err
		}
		run, created, err := h.Svc.CreateRun(c.UserContext(), b.SourceID, strings.TrimSpace(c.Get("Idempotency-Key")), st)
		if err != nil {
			return err
		}
		if created {
			return httpx.Created(c, run)
		}
		return httpx.OK(c, run)
	})
	g.Get("/runs", "runs.view", func(c *fiber.Ctx) error {
		var p httpx.Pagination
		if err := httpx.Query(c, &p); err != nil {
			return err
		}
		p.Normalize()
		rows, total, err := h.Svc.Runs(c.UserContext(), int32(p.Limit), p.Offset())
		if err != nil {
			return err
		}
		return httpx.Page(c, rows, httpx.NewPageMeta(total, p.Page, p.Limit))
	})
	g.Get("/runs/:id", "runs.view", func(c *fiber.Ctx) error {
		id, err := httpx.ID(c, "id")
		if err != nil {
			return err
		}
		v, err := h.Svc.Run(c.UserContext(), id)
		if err != nil {
			return err
		}
		return httpx.OK(c, v)
	})
	g.Post("/runs/:id/cancel", "runs.create", func(c *fiber.Ctx) error {
		id, err := httpx.ID(c, "id")
		if err != nil {
			return err
		}
		run, err := h.Svc.CancelRun(c.UserContext(), id)
		if err != nil {
			return err
		}
		return httpx.OK(c, run)
	})

	g.Get("/workers", "workers.manage", func(c *fiber.Ctx) error {
		rows, err := h.Svc.Workers(c.UserContext())
		if err != nil {
			return err
		}
		return httpx.OK(c, rows)
	})
	g.Post("/workers", "workers.manage", func(c *fiber.Ctx) error {
		var b workerReq
		if err := httpx.Body(c, &b); err != nil {
			return err
		}
		w, token, err := h.Svc.CreateWorker(c.UserContext(), strings.TrimSpace(b.Name), b.Shared)
		if err != nil {
			return err
		}
		return httpx.Created(c, fiber.Map{"worker": w, "token": token})
	})
	g.Delete("/workers/:id", "workers.manage", func(c *fiber.Ctx) error {
		id, err := httpx.ID(c, "id")
		if err != nil {
			return err
		}
		if err := h.Svc.DeleteWorker(c.UserContext(), id); err != nil {
			return err
		}
		return httpx.NoContent(c)
	})

	g.Get("/jobs", "jobs.view", func(c *fiber.Ctx) error {
		var q jobQuery
		if err := httpx.Query(c, &q); err != nil {
			return err
		}
		q.Normalize()
		f := domain.JobFilter{Status: httpx.Ptr(q.Status), Kind: httpx.Ptr(q.Kind), RunID: httpx.Ptr(q.RunID)}
		rows, total, err := h.Svc.Jobs(c.UserContext(), f, int32(q.Limit), q.Offset())
		if err != nil {
			return err
		}
		return httpx.Page(c, rows, httpx.NewPageMeta(total, q.Page, q.Limit))
	})
	g.Post("/jobs/:id/retry", "jobs.manage", func(c *fiber.Ctx) error {
		id, err := httpx.ID(c, "id")
		if err != nil {
			return err
		}
		if err := h.Svc.RetryJob(c.UserContext(), id); err != nil {
			return err
		}
		return httpx.OK(c, nil)
	})
	g.Post("/jobs/:id/cancel", "jobs.manage", func(c *fiber.Ctx) error {
		id, err := httpx.ID(c, "id")
		if err != nil {
			return err
		}
		if err := h.Svc.CancelJob(c.UserContext(), id); err != nil {
			return err
		}
		return httpx.OK(c, nil)
	})
}
