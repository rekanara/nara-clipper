// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2026 Rekanara

// Package http mounts GET/PUT /ai-providers.
package http

import (
	"github.com/gofiber/fiber/v2"

	"github.com/rekanara/nara-clipper/be/internal/ai/application"
	"github.com/rekanara/nara-clipper/be/internal/ai/domain"
	"github.com/rekanara/nara-clipper/be/internal/platform/httpx"
	"github.com/rekanara/nara-clipper/be/internal/rbac"
)

type Handler struct{ Svc *application.Service }

func (h Handler) Routes(g rbac.Guarded) {
	g.Get("/ai-providers", "aiProviders.manage", func(c *fiber.Ctx) error {
		v, err := h.Svc.Get(c.UserContext())
		if err != nil {
			return err
		}
		return httpx.OK(c, v)
	})
	g.Put("/ai-providers", "aiProviders.manage", func(c *fiber.Ctx) error {
		var b domain.Input
		if err := httpx.Body(c, &b); err != nil {
			return err
		}
		v, err := h.Svc.Put(c.UserContext(), b)
		if err != nil {
			return err
		}
		return httpx.OK(c, v)
	})
}
