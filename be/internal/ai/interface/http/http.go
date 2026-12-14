// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2026 Rekanara Digital Labs

// Package http mounts /ai-connections and /ai-models (decision D50).
package http

import (
	"github.com/gofiber/fiber/v2"

	"github.com/rekanara/nara-clipper/be/internal/ai/application"
	"github.com/rekanara/nara-clipper/be/internal/ai/domain"
	"github.com/rekanara/nara-clipper/be/internal/platform/httpx"
	"github.com/rekanara/nara-clipper/be/internal/rbac"
)

type Handler struct{ Svc *application.Service }

const perm = "aiProviders.manage"

func (h Handler) Routes(g rbac.Guarded) {
	g.Get("/ai-connections", perm, func(c *fiber.Ctx) error {
		v, err := h.Svc.Connections(c.UserContext())
		if err != nil {
			return err
		}
		return httpx.OK(c, v)
	})
	g.Post("/ai-connections", perm, func(c *fiber.Ctx) error {
		var b domain.ConnectionInput
		if err := httpx.Body(c, &b); err != nil {
			return err
		}
		v, err := h.Svc.CreateConnection(c.UserContext(), b)
		if err != nil {
			return err
		}
		return httpx.Created(c, v)
	})
	g.Put("/ai-connections/:id", perm, func(c *fiber.Ctx) error {
		id, err := httpx.ID(c, "id")
		if err != nil {
			return err
		}
		var b domain.ConnectionInput
		if err := httpx.Body(c, &b); err != nil {
			return err
		}
		v, err := h.Svc.UpdateConnection(c.UserContext(), id, b)
		if err != nil {
			return err
		}
		return httpx.OK(c, v)
	})
	g.Delete("/ai-connections/:id", perm, func(c *fiber.Ctx) error {
		id, err := httpx.ID(c, "id")
		if err != nil {
			return err
		}
		if err := h.Svc.DeleteConnection(c.UserContext(), id); err != nil {
			return err
		}
		return httpx.NoContent(c)
	})
	g.Post("/ai-connections/:id/test", perm, func(c *fiber.Ctx) error {
		id, err := httpx.ID(c, "id")
		if err != nil {
			return err
		}
		v, err := h.Svc.TestConnection(c.UserContext(), id)
		if err != nil {
			return err
		}
		return httpx.OK(c, v)
	})

	g.Get("/ai-models", perm, func(c *fiber.Ctx) error {
		v, err := h.Svc.Models(c.UserContext())
		if err != nil {
			return err
		}
		return httpx.OK(c, v)
	})
	g.Post("/ai-models", perm, func(c *fiber.Ctx) error {
		var b domain.ModelInput
		if err := httpx.Body(c, &b); err != nil {
			return err
		}
		v, err := h.Svc.CreateModel(c.UserContext(), b)
		if err != nil {
			return err
		}
		return httpx.Created(c, v)
	})
	g.Put("/ai-models/:id", perm, func(c *fiber.Ctx) error {
		id, err := httpx.ID(c, "id")
		if err != nil {
			return err
		}
		var b domain.ModelInput
		if err := httpx.Body(c, &b); err != nil {
			return err
		}
		v, err := h.Svc.UpdateModel(c.UserContext(), id, b)
		if err != nil {
			return err
		}
		return httpx.OK(c, v)
	})
	g.Delete("/ai-models/:id", perm, func(c *fiber.Ctx) error {
		id, err := httpx.ID(c, "id")
		if err != nil {
			return err
		}
		if err := h.Svc.DeleteModel(c.UserContext(), id); err != nil {
			return err
		}
		return httpx.NoContent(c)
	})
}
