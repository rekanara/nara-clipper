// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2026 Rekanara Digital Labs

package kernel

import "context"

// DefaultTenant is the single Phase 1 workspace, created by migration 00003.
const DefaultTenant = "019a0000-0000-7000-8000-0000000000a1"

type tenantKey struct{}

// WithTenant scopes ctx to a workspace. postgres.DB.Do copies it into the
// transaction (app.tenant_id), which is what RLS on tenant tables checks.
func WithTenant(ctx context.Context, id string) context.Context {
	return context.WithValue(ctx, tenantKey{}, id)
}

// TenantFrom returns the workspace of ctx, or "" when none is set.
func TenantFrom(ctx context.Context) string {
	id, _ := ctx.Value(tenantKey{}).(string)
	return id
}

// DesktopOwnerEmail is the account the desktop app signs everyone in as
// (D53): `api seed` creates it in APP_MODE=desktop, with a password nobody knows.
const DesktopOwnerEmail = "owner@desktop.local"
