// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2026 Rekanara Digital Labs

package server_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/rekanara/nara-clipper/be/internal/kernel"
	"github.com/rekanara/nara-clipper/be/internal/platform/config"
	"github.com/rekanara/nara-clipper/be/internal/platform/crypto"
	"github.com/rekanara/nara-clipper/be/internal/platform/postgres/store"
	setupdomain "github.com/rekanara/nara-clipper/be/internal/setup/domain"
	setupinfra "github.com/rekanara/nara-clipper/be/internal/setup/infrastructure"
)

const desktopHost = "127.0.0.1:3999"

func here(r *http.Request) { r.Host = desktopHost }

func TestDesktopMode(t *testing.T) {
	web := t.TempDir()
	must(t, os.WriteFile(filepath.Join(web, "index.html"), []byte("<!doctype html>dashboard"), 0o600))
	testCfg = func(c *config.Config) {
		c.Desktop, c.Port, c.WebURL, c.WebDir = true, 3999, "http://"+desktopHost, web
	}
	t.Cleanup(func() { testCfg = nil })
	e := setup(t)
	ctx := context.Background()
	must(t, setupinfra.SeedRoles(ctx, e.q))
	hash, _ := crypto.HashPassword(crypto.RandomToken(32))
	must(t, e.q.UpsertSuperAdmin(ctx, store.UpsertSuperAdminParams{ID: kernel.NewID(), Email: kernel.DesktopOwnerEmail, RoleID: setupdomain.SuperAdminRoleID, PasswordHash: &hash}))

	// Only this computer, by name: a rebound DNS name or another site's page is refused.
	expect(t, e.do("GET", "/health", nil), 403, "FORBIDDEN") // Host: example.com
	expect(t, e.do("GET", "/health", nil, here), 200)
	expect(t, e.do("GET", "/health", nil, here, func(r *http.Request) { r.Header.Set("Origin", "https://evil.test") }), 403, "FORBIDDEN")
	expect(t, e.do("GET", "/health", nil, here, func(r *http.Request) { r.Header.Set("Origin", "http://localhost:3999") }), 200)

	r := e.do("GET", "/settings/public", nil, here)
	expect(t, r, 200)
	if r.data()["desktop"] != true {
		t.Fatalf("settings/public: %s", r.Raw)
	}

	// The launcher's link signs in once.
	tok := e.desk.Mint()
	r = e.do("GET", "/auth/desktop?t="+tok, nil, here)
	if r.Code != 302 || r.Header.Get("Location") != "/app/new" {
		t.Fatalf("desktop sign-in: %d %s", r.Code, r.Header.Get("Location"))
	}
	var refresh *http.Cookie
	for _, c := range r.Cookies {
		if c.Name == "refresh_token" {
			refresh = c
		}
	}
	if refresh == nil || refresh.Secure {
		t.Fatalf("refresh cookie must be set without Secure on plain http: %+v", refresh)
	}
	r = e.do("GET", "/auth/desktop?t="+tok, nil, here)
	if r.Code != 302 || r.Header.Get("Location") != "/login?error=DESKTOP_LINK_EXPIRED" {
		t.Fatalf("reused link: %d %s", r.Code, r.Header.Get("Location"))
	}
	r = e.do("POST", "/auth/refresh", nil, here, cookie(refresh))
	expect(t, r, 200)
	me := e.do("GET", "/auth/me", nil, here, bearer(r.data()["accessToken"].(string)))
	expect(t, me, 200)

	// The dashboard is served from WEB_DIR; unknown paths fall back to it,
	// API paths keep their JSON envelope.
	for _, p := range []string{"/", "/app/new"} {
		req := httptest.NewRequest("GET", p, nil)
		here(req)
		if r := e.send(req); r.Code != 200 || string(r.Raw) != "<!doctype html>dashboard" {
			t.Fatalf("GET %s: %d %q", p, r.Code, r.Raw)
		}
	}
	if r := e.do("GET", "/nope", nil, here); r.Body["status"] == nil {
		t.Fatalf("API path got the dashboard: %d %q", r.Code, r.Raw)
	}
}

// Outside desktop mode the link does not exist.
func TestDesktopLinkOffByDefault(t *testing.T) {
	e := setup(t)
	expect(t, e.do("GET", "/auth/desktop?t=x", nil), 404)
}
