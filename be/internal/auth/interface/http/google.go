// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2026 Rekanara Digital Labs

package http

import (
	"crypto/subtle"
	"errors"
	"log/slog"
	"net/url"
	"strings"
	"time"

	"github.com/gofiber/fiber/v2"
	"golang.org/x/oauth2"

	"github.com/rekanara/nara-clipper/be/internal/auth/domain"
	"github.com/rekanara/nara-clipper/be/internal/kernel"
	"github.com/rekanara/nara-clipper/be/internal/platform/crypto"
)

const (
	oidcCookie = "oidc_state"
	oidcPath   = "/api/v1/auth/google"
	oidcTTL    = 10 * time.Minute
)

// googleRoutes: GET /auth/google starts the redirect, /callback finishes it.
// The browser ends on the web app: /admin/dashboard with a refresh cookie, or
// /login?challenge=... (2FA) or /login?error=CODE.
func (h Handler) googleRoutes(g fiber.Router, limit fiber.Handler) {
	g.Get("/google", limit, func(c *fiber.Ctx) error {
		if h.Google == nil {
			return domain.ErrGoogleDisabled
		}
		state, nonce, verifier := crypto.RandomToken(24), crypto.RandomToken(24), oauth2.GenerateVerifier()
		to, err := h.Google.AuthURL(c.UserContext(), state, nonce, verifier)
		if err != nil {
			slog.ErrorContext(c.UserContext(), "google discovery failed", "err", err)
			return kernel.E(kernel.Unavailable, "GOOGLE_UNAVAILABLE", "Google sign-in is unavailable right now")
		}
		// Lax: the cookie must ride along on Google's top-level redirect back.
		c.Cookie(&fiber.Cookie{Name: oidcCookie, Value: state + "." + nonce + "." + verifier, Path: oidcPath,
			HTTPOnly: true, Secure: true, SameSite: "Lax", MaxAge: int(oidcTTL.Seconds())})
		return c.Redirect(to, fiber.StatusFound)
	})
	g.Get("/google/callback", limit, func(c *fiber.Ctx) error {
		back := func(path string, q url.Values) error {
			c.Cookie(&fiber.Cookie{Name: oidcCookie, Value: "", Path: oidcPath, HTTPOnly: true, Secure: true, SameSite: "Lax", MaxAge: -1})
			if len(q) > 0 {
				path += "?" + q.Encode()
			}
			return c.Redirect(h.WebURL+path, fiber.StatusFound)
		}
		fail := func(err error) error {
			var ke *kernel.Error
			code := "GOOGLE_SIGN_IN_FAILED"
			if errors.As(err, &ke) {
				code = ke.Code
			} else {
				slog.WarnContext(c.UserContext(), "google sign-in failed", "err", err)
			}
			return back("/login", url.Values{"error": {code}})
		}
		if h.Google == nil {
			return fail(domain.ErrGoogleDisabled)
		}
		parts := strings.Split(c.Cookies(oidcCookie), ".")
		state := c.Query("state")
		if len(parts) != 3 || state == "" || subtle.ConstantTimeCompare([]byte(parts[0]), []byte(state)) != 1 {
			return fail(domain.ErrGoogleState)
		}
		if c.Query("error") != "" || c.Query("code") == "" { // user cancelled at Google
			return fail(domain.ErrGoogleState)
		}
		id, err := h.Google.Exchange(c.UserContext(), c.Query("code"), parts[2], parts[1])
		if err != nil {
			return fail(err)
		}
		sess, ch, err := h.Svc.GoogleSignIn(c.UserContext(), id, client(c))
		if err != nil {
			return fail(err)
		}
		if ch != nil {
			return back("/login", url.Values{"challenge": {ch.ChallengeToken}})
		}
		h.setRefreshCookie(c, sess.RefreshToken)
		return back("/admin/dashboard", nil)
	})
}
