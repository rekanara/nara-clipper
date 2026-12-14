// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2026 Rekanara Digital Labs

// Package http mounts the public setup endpoints.
package http

import (
	"github.com/gofiber/fiber/v2"

	"github.com/rekanara/nara-clipper/be/internal/platform/httpx"
	"github.com/rekanara/nara-clipper/be/internal/setup/application"
)

type Handler struct{ Svc *application.Service }

type createReq struct {
	Token    string `json:"token" validate:"required,max=200"`
	Email    string `json:"email" validate:"required,email,max=254"`
	FullName string `json:"fullName" validate:"required,min=1,max=100"`
	Password string `json:"password" validate:"required,password"`
}

func (h Handler) PublicRoutes(r fiber.Router, limit fiber.Handler) {
	r.Get("/setup", func(c *fiber.Ctx) error {
		v, err := h.Svc.Status(c.UserContext())
		if err != nil {
			return err
		}
		return httpx.OK(c, v)
	})
	r.Post("/setup", limit, func(c *fiber.Ctx) error {
		var b createReq
		if err := httpx.Body(c, &b); err != nil {
			return err
		}
		if err := h.Svc.CreateAdmin(c.UserContext(), b.Token, b.Email, b.FullName, b.Password); err != nil {
			return err
		}
		return httpx.Created(c, fiber.Map{"email": b.Email})
	})
}
