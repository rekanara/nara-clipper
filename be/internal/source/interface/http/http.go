// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2026 Rekanara Digital Labs

// Package http mounts uploads and sources. Video bytes never pass through
// here: the API signs storage URLs and the browser talks to storage.
package http

import (
	"strconv"
	"strings"
	"time"

	"github.com/gofiber/fiber/v2"

	"github.com/rekanara/nara-clipper/be/internal/platform/httpx"
	"github.com/rekanara/nara-clipper/be/internal/rbac"
	"github.com/rekanara/nara-clipper/be/internal/source/application"
	"github.com/rekanara/nara-clipper/be/internal/source/domain"
)

type Handler struct{ Svc *application.Service }

type startReq struct {
	Filename  string `json:"filename" validate:"required,min=1,max=255"`
	SizeBytes int64  `json:"sizeBytes" validate:"required,min=1"`
	SHA256    string `json:"sha256" validate:"required,len=64,hexadecimal"`
}

type partReq struct {
	SHA256 string `json:"sha256" validate:"required,len=64,hexadecimal"`
}

type fromUploadReq struct {
	UploadID string `json:"uploadId" validate:"required,uuid"`
}

type fromURLReq struct {
	URL             string `json:"url" validate:"required,max=2048"`
	RightsConfirmed bool   `json:"rightsConfirmed"`
}

func created(c *fiber.Ctx, v application.Created) error {
	if v.Duplicate {
		return httpx.OK(c, v)
	}
	return httpx.Created(c, v)
}

func (h Handler) Routes(g rbac.Guarded) {
	g.Post("/uploads", "sources.create", func(c *fiber.Ctx) error {
		var b startReq
		if err := httpx.Body(c, &b); err != nil {
			return err
		}
		v, err := h.Svc.StartUpload(c.UserContext(), strings.TrimSpace(b.Filename), b.SizeBytes, strings.ToLower(b.SHA256))
		if err != nil {
			return err
		}
		if v.Source != nil {
			return httpx.OK(c, v)
		}
		return httpx.Created(c, v)
	})
	g.Get("/uploads/:id", "sources.create", func(c *fiber.Ctx) error {
		id, err := httpx.ID(c, "id")
		if err != nil {
			return err
		}
		v, err := h.Svc.Status(c.UserContext(), id)
		if err != nil {
			return err
		}
		return httpx.OK(c, v)
	})
	g.Post("/uploads/:id/parts/:n/url", "sources.create", func(c *fiber.Ctx) error {
		id, err := httpx.ID(c, "id")
		if err != nil {
			return err
		}
		n, err := strconv.Atoi(c.Params("n"))
		if err != nil {
			return domain.ErrBadPart
		}
		var b partReq
		if err := httpx.Body(c, &b); err != nil {
			return err
		}
		url, headers, err := h.Svc.PartURL(c.UserContext(), id, n, strings.ToLower(b.SHA256))
		if err != nil {
			return err
		}
		hs := map[string]string{}
		for k := range headers {
			hs[k] = headers.Get(k)
		}
		return httpx.OK(c, fiber.Map{"url": url, "headers": hs, "expiresAt": time.Now().Add(application.PartURLTTL).UTC()})
	})
	g.Post("/uploads/:id/complete", "sources.create", func(c *fiber.Ctx) error {
		id, err := httpx.ID(c, "id")
		if err != nil {
			return err
		}
		v, err := h.Svc.CompleteUpload(c.UserContext(), id)
		if err != nil {
			return err
		}
		return httpx.OK(c, v)
	})
	g.Delete("/uploads/:id", "sources.create", func(c *fiber.Ctx) error {
		id, err := httpx.ID(c, "id")
		if err != nil {
			return err
		}
		if err := h.Svc.AbortUpload(c.UserContext(), id); err != nil {
			return err
		}
		return httpx.NoContent(c)
	})

	g.Post("/sources", "sources.create", func(c *fiber.Ctx) error {
		var b fromUploadReq
		if err := httpx.Body(c, &b); err != nil {
			return err
		}
		v, err := h.Svc.FromUpload(c.UserContext(), b.UploadID)
		if err != nil {
			return err
		}
		return created(c, v)
	})
	g.Post("/sources/from-url", "sources.create", func(c *fiber.Ctx) error {
		var b fromURLReq
		if err := httpx.Body(c, &b); err != nil {
			return err
		}
		v, err := h.Svc.FromURL(c.UserContext(), b.URL, b.RightsConfirmed, c.IP(), c.Get(fiber.HeaderUserAgent))
		if err != nil {
			return err
		}
		return created(c, v)
	})
	g.Get("/sources", "sources.view", func(c *fiber.Ctx) error {
		var p httpx.Pagination
		if err := httpx.Query(c, &p); err != nil {
			return err
		}
		p.Normalize()
		rows, total, err := h.Svc.List(c.UserContext(), int32(p.Limit), p.Offset())
		if err != nil {
			return err
		}
		return httpx.Page(c, rows, httpx.NewPageMeta(total, p.Page, p.Limit))
	})
	g.Get("/sources/:id", "sources.view", func(c *fiber.Ctx) error {
		id, err := httpx.ID(c, "id")
		if err != nil {
			return err
		}
		v, err := h.Svc.Get(c.UserContext(), id)
		if err != nil {
			return err
		}
		return httpx.OK(c, v)
	})
}
