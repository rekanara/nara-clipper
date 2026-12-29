// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2026 Rekanara Digital Labs

// Package http mounts the worker API (/worker/v1, worker token only) and the
// clip-run, worker and job routes for signed-in users.
package http

import (
	"bufio"
	"encoding/json"
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/gofiber/fiber/v2"

	"github.com/rekanara/nara-clipper/be/internal/jobs/application"
	"github.com/rekanara/nara-clipper/be/internal/jobs/domain"
	"github.com/rekanara/nara-clipper/be/internal/jobs/infrastructure"
	"github.com/rekanara/nara-clipper/be/internal/platform/httpx"
	"github.com/rekanara/nara-clipper/be/internal/platform/storage"
	"github.com/rekanara/nara-clipper/be/internal/rbac"
)

type Handler struct {
	Svc    *application.Service
	Events Events
}

// Events wakes SSE streams when a run changes (infrastructure.Hub).
type Events interface {
	Subscribe(keys ...string) *infrastructure.Sub
	Watch(s *infrastructure.Sub, key string)
	Unsubscribe(s *infrastructure.Sub)
	Done() <-chan struct{}
}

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
	SourceID string `json:"sourceId" validate:"required,uuid"`
	settingsReq
}

type settingsReq struct {
	Clips    *int    `json:"clips" validate:"omitempty,min=1,max=30"`
	MinMs    *int    `json:"minMs" validate:"omitempty,min=5000,max=180000"`
	MaxMs    *int    `json:"maxMs" validate:"omitempty,min=5000,max=180000"`
	Aspect   *string `json:"aspect" validate:"omitempty,oneof=9:16 1:1 16:9 4:5"`
	Style    *string `json:"style" validate:"omitempty,min=1,max=60"`
	Layout   *string `json:"layout" validate:"omitempty,oneof=auto speaker stack full"`
	Language *string `json:"language" validate:"omitempty,min=2,max=10"`
}

func (b settingsReq) settings(st domain.Settings) (domain.Settings, error) {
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
	if b.Layout != nil {
		st.Layout = *b.Layout
	}
	if b.Language != nil {
		st.Language = b.Language
		if *b.Language == "auto" {
			st.Language = nil
		}
	}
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

type runQuery struct {
	httpx.Pagination
	Status string `query:"status" validate:"omitempty,oneof=active done failed canceled"`
}

// runGroups are the history filters (DESIGN 11 "Riwayat").
var runGroups = map[string][]string{
	"active":   {domain.RunQueued, domain.RunPreparing, domain.RunTranscribing, domain.RunAnalyzing, domain.RunSelecting, domain.RunRendering, domain.RunCanceling},
	"done":     {domain.RunDone, domain.RunDoneWarnings},
	"failed":   {domain.RunFailed},
	"canceled": {domain.RunCanceled},
}

// SSE stream lifetime: below the server WriteTimeout (60 s); the client
// reconnects and gets the current state first, so nothing is lost.
const (
	streamFor     = 50 * time.Second
	streamPing    = 5 * time.Second
	streamMinGap  = time.Second
	streamRetryMs = 2000
)

func (h Handler) Routes(g rbac.Guarded) {
	g.Post("/runs", "runs.create", func(c *fiber.Ctx) error {
		var b runReq
		if err := httpx.Body(c, &b); err != nil {
			return err
		}
		st, err := b.settings(h.Svc.Limits(c.UserContext()).Defaults)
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
		var p runQuery
		if err := httpx.Query(c, &p); err != nil {
			return err
		}
		p.Normalize()
		rows, total, err := h.Svc.Runs(c.UserContext(), runGroups[p.Status], int32(p.Limit), p.Offset())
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
	g.Get("/runs/:id/events", "runs.view", h.events)
	g.Get("/runs/:id/clips", "runs.view", func(c *fiber.Ctx) error {
		id, err := httpx.ID(c, "id")
		if err != nil {
			return err
		}
		v, err := h.Svc.RunClips(c.UserContext(), id)
		if err != nil {
			return err
		}
		return httpx.OK(c, v)
	})
	g.Post("/runs/:id/rerun", "runs.create", func(c *fiber.Ctx) error {
		id, err := httpx.ID(c, "id")
		if err != nil {
			return err
		}
		var b settingsReq
		if err := httpx.Body(c, &b); err != nil {
			return err
		}
		ctx := c.UserContext()
		parent, err := h.Svc.Run(ctx, id)
		if err != nil {
			return err
		}
		st, err := b.settings(parent.Settings)
		if err != nil {
			return err
		}
		run, created, err := h.Svc.Rerun(ctx, id, strings.TrimSpace(c.Get("Idempotency-Key")), st)
		if err != nil {
			return err
		}
		if created {
			return httpx.Created(c, run)
		}
		return httpx.OK(c, run)
	})
	g.Delete("/runs/:id", "runs.create", func(c *fiber.Ctx) error {
		id, err := httpx.ID(c, "id")
		if err != nil {
			return err
		}
		if err := h.Svc.DeleteRun(c.UserContext(), id); err != nil {
			return err
		}
		return httpx.NoContent(c)
	})
	g.Post("/runs/:id/bundle", "runs.view", func(c *fiber.Ctx) error {
		id, err := httpx.ID(c, "id")
		if err != nil {
			return err
		}
		v, err := h.Svc.Bundle(c.UserContext(), id)
		if err != nil {
			return err
		}
		if v.Status == "PENDING" {
			return c.Status(fiber.StatusAccepted).JSON(fiber.Map{"data": v, "status": fiber.StatusAccepted})
		}
		return httpx.OK(c, v)
	})
	g.Post("/run-clips/:id/retry", "runs.create", func(c *fiber.Ctx) error {
		id, err := httpx.ID(c, "id")
		if err != nil {
			return err
		}
		v, err := h.Svc.RetryClip(c.UserContext(), id)
		if err != nil {
			return err
		}
		return httpx.OK(c, v)
	})
	h.editorRoutes(g)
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

// events streams the run as Server-Sent Events (PRD 6.5 "Progres langsung"):
// the full run on connect and after every change, at most once a second.
func (h Handler) events(c *fiber.Ctx) error {
	id, err := httpx.ID(c, "id")
	if err != nil {
		return err
	}
	ctx := c.UserContext()
	first, err := h.Svc.Run(ctx, id) // 404 before the stream starts
	if err != nil {
		return err
	}
	c.Set(fiber.HeaderContentType, "text/event-stream")
	c.Set(fiber.HeaderCacheControl, "no-cache")
	c.Set("X-Accel-Buffering", "no")
	sub := h.Events.Subscribe(id)
	c.Context().SetBodyStreamWriter(func(w *bufio.Writer) {
		defer h.Events.Unsubscribe(sub)
		send := func(v application.RunView) bool {
			if v.AnalysisID != nil {
				h.Events.Watch(sub, "a:"+*v.AnalysisID)
			}
			b, _ := json.Marshal(v)
			fmt.Fprintf(w, "retry: %d\nevent: run\ndata: %s\n\n", streamRetryMs, b)
			return w.Flush() == nil
		}
		if !send(first) {
			return
		}
		end := time.NewTimer(streamFor)
		defer end.Stop()
		ping := time.NewTicker(streamPing)
		defer ping.Stop()
		last := time.Now()
		for {
			select {
			case <-sub.C:
				time.Sleep(time.Until(last.Add(streamMinGap)))
				last = time.Now()
				v, err := h.Svc.Run(ctx, id)
				if err != nil { // deleted, or the database is away: the client reconnects
					return
				}
				if !send(v) {
					return
				}
			case <-ping.C: // keeps the stream open; a link's download has no run to notify, so it shows here
				if v, err := h.Svc.Run(ctx, id); err != nil || !send(v) {
					return
				}
			case <-end.C:
				return
			case <-h.Events.Done():
				return
			}
		}
	})
	return nil
}

// Clip editor (M11, D56).

type recipeReq struct {
	Version int32           `json:"version" validate:"min=1"`
	Recipe  json.RawMessage `json:"recipe" validate:"required"`
}

type draftReq struct {
	Version int32 `json:"version" validate:"min=1"`
	Rev     int32 `json:"rev" validate:"min=0"` // the draft the editor last saw; 0: none yet
	domain.Draft
}

type renderReq struct {
	Version int32 `json:"version" validate:"min=1"`
}

type watermarkReq struct {
	ClipIDs   []string          `json:"clipIds" validate:"required,min=1,max=30,unique,dive,uuid"`
	Watermark *domain.Watermark `json:"watermark"` // null takes it off
}

type restoreReq struct {
	Version int32 `json:"version" validate:"min=1"` // the version the editor has open
}

func clipParams(c *fiber.Ctx) (string, string, error) {
	run, err := httpx.ID(c, "id")
	if err != nil {
		return "", "", err
	}
	clip, err := httpx.ID(c, "clipId")
	return run, clip, err
}

func versionParam(c *fiber.Ctx) (int32, error) {
	v, err := c.ParamsInt("version")
	if err != nil || v < 1 || v > math.MaxInt32 {
		return 0, httpx.Validation("version: must be a positive integer")
	}
	return int32(v), nil
}

func (h Handler) editorRoutes(g rbac.Guarded) {
	g.Get("/runs/:id/clips/:clipId/editor", "recipes.edit", func(c *fiber.Ctx) error {
		run, clip, err := clipParams(c)
		if err != nil {
			return err
		}
		v, err := h.Svc.Editor(c.UserContext(), run, clip)
		if err != nil {
			return err
		}
		return httpx.OK(c, v)
	})
	g.Put("/runs/:id/clips/:clipId/recipe", "recipes.edit", func(c *fiber.Ctx) error {
		run, clip, err := clipParams(c)
		if err != nil {
			return err
		}
		var b recipeReq
		if err := httpx.Body(c, &b); err != nil {
			return err
		}
		v, err := h.Svc.SaveRecipe(c.UserContext(), run, clip, b.Version, b.Recipe)
		if err != nil {
			return err
		}
		return httpx.OK(c, v)
	})
	g.Put("/runs/:id/clips/:clipId/draft", "recipes.edit", func(c *fiber.Ctx) error {
		run, clip, err := clipParams(c)
		if err != nil {
			return err
		}
		var b draftReq
		if err := httpx.Body(c, &b); err != nil {
			return err
		}
		if len(b.Recipe) == 0 || len(b.Base) == 0 {
			return httpx.Validation("recipe and base are required")
		}
		v, err := h.Svc.SaveDraft(c.UserContext(), run, clip, b.Version, b.Rev, b.Draft)
		if err != nil {
			return err
		}
		return httpx.OK(c, v)
	})
	g.Post("/runs/:id/clips/:clipId/render", "recipes.edit", func(c *fiber.Ctx) error {
		run, clip, err := clipParams(c)
		if err != nil {
			return err
		}
		var b renderReq
		if err := httpx.Body(c, &b); err != nil {
			return err
		}
		v, err := h.Svc.RenderDraft(c.UserContext(), run, clip, b.Version)
		if err != nil {
			return err
		}
		return httpx.OK(c, v)
	})
	g.Post("/runs/:id/clips/:clipId/text", "recipes.edit", func(c *fiber.Ctx) error {
		run, clip, err := clipParams(c)
		if err != nil {
			return err
		}
		v, err := h.Svc.WriteText(c.UserContext(), run, clip)
		if err != nil {
			return err
		}
		return httpx.OK(c, v)
	})
	g.Delete("/runs/:id/clips/:clipId", "runs.create", func(c *fiber.Ctx) error {
		run, clip, err := clipParams(c)
		if err != nil {
			return err
		}
		if err := h.Svc.DeleteClip(c.UserContext(), run, clip); err != nil {
			return err
		}
		return httpx.NoContent(c)
	})
	g.Post("/runs/:id/watermark", "recipes.edit", func(c *fiber.Ctx) error {
		id, err := httpx.ID(c, "id")
		if err != nil {
			return err
		}
		var b watermarkReq
		if err := httpx.Body(c, &b); err != nil {
			return err
		}
		if err := h.Svc.SetWatermark(c.UserContext(), id, b.ClipIDs, b.Watermark); err != nil {
			return err
		}
		return httpx.OK(c, nil)
	})
	g.Get("/watermarks", "recipes.edit", func(c *fiber.Ctx) error {
		v, err := h.Svc.Watermarks(c.UserContext())
		if err != nil {
			return err
		}
		return httpx.OK(c, v)
	})
	g.Post("/watermarks", "recipes.edit", func(c *fiber.Ctx) error {
		up, err := httpx.FormFile(c, "file", domain.MaxWatermark)
		if err == httpx.ErrTooLarge {
			return domain.ErrWatermarkInvalid
		} else if err != nil {
			return err
		}
		mime, ext, ok := storage.DetectImage(up.Body) // magic bytes; SVG has none, so it never gets in
		if !ok {
			return domain.ErrWatermarkInvalid
		}
		name := []rune(strings.ToValidUTF8(up.Name, ""))
		v, err := h.Svc.UploadWatermark(c.UserContext(), string(name[:min(len(name), 120)]), up.Body, mime, ext)
		if err != nil {
			return err
		}
		return httpx.Created(c, v)
	})
	g.Get("/runs/:id/clips/:clipId/versions", "runs.view", func(c *fiber.Ctx) error {
		run, clip, err := clipParams(c)
		if err != nil {
			return err
		}
		v, err := h.Svc.ClipVersions(c.UserContext(), run, clip)
		if err != nil {
			return err
		}
		return httpx.OK(c, v)
	})
	g.Get("/runs/:id/clips/:clipId/versions/:version", "runs.view", func(c *fiber.Ctx) error {
		run, clip, err := clipParams(c)
		if err != nil {
			return err
		}
		ver, err := versionParam(c)
		if err != nil {
			return err
		}
		v, err := h.Svc.ClipVersion(c.UserContext(), run, clip, ver)
		if err != nil {
			return err
		}
		return httpx.OK(c, v)
	})
	g.Post("/runs/:id/clips/:clipId/versions/:version/restore", "recipes.edit", func(c *fiber.Ctx) error {
		run, clip, err := clipParams(c)
		if err != nil {
			return err
		}
		ver, err := versionParam(c)
		if err != nil {
			return err
		}
		var b restoreReq
		if err := httpx.Body(c, &b); err != nil {
			return err
		}
		v, err := h.Svc.RestoreVersion(c.UserContext(), run, clip, b.Version, ver)
		if err != nil {
			return err
		}
		return httpx.OK(c, v)
	})
}
