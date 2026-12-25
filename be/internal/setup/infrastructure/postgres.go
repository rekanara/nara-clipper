// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2026 Rekanara Digital Labs

// Package infrastructure seeds roles and creates the first admin.
package infrastructure

import (
	"context"

	"github.com/rekanara/nara-clipper/be/internal/kernel"
	"github.com/rekanara/nara-clipper/be/internal/platform/postgres"
	"github.com/rekanara/nara-clipper/be/internal/platform/postgres/store"
	"github.com/rekanara/nara-clipper/be/internal/policy"
	"github.com/rekanara/nara-clipper/be/internal/setup/domain"
)

// ClipperPermissions are what every regular Phase 1 user can do.
var ClipperPermissions = []policy.Permission{
	{Resource: "sources", Action: "view"}, {Resource: "sources", Action: "create"},
	{Resource: "runs", Action: "view"}, {Resource: "runs", Action: "create"},
	{Resource: "recipes", Action: "edit"}, // clip editor (D56)
}

// SeedRoles syncs the permission catalog and the two system roles. Idempotent;
// `api seed` and the setup wizard both run it.
func SeedRoles(ctx context.Context, q *store.Queries) error {
	keys := make([]string, len(policy.Permissions))
	for i, p := range policy.Permissions {
		keys[i] = p.Key()
		if err := q.SyncPermission(ctx, store.SyncPermissionParams{ID: kernel.NewID(), Resource: p.Resource, Action: p.Action}); err != nil {
			return err
		}
	}
	if err := q.DeleteUnknownPermissions(ctx, keys); err != nil {
		return err
	}
	roles := []struct {
		id, name, desc string
		perms          []policy.Permission
	}{
		{domain.SuperAdminRoleID, "Super Admin", "Full system access", policy.Permissions},
		{domain.ClipperRoleID, "Clipper", "Uploads videos and makes clips", ClipperPermissions},
	}
	for _, r := range roles {
		if err := q.UpsertSystemRole(ctx, store.UpsertSystemRoleParams{ID: r.id, Name: r.name, Description: &r.desc}); err != nil {
			return err
		}
		for _, p := range r.perms {
			if err := q.UpsertRolePermission(ctx, store.UpsertRolePermissionParams{ID: kernel.NewID(), RoleID: r.id, Resource: p.Resource, Action: p.Action, Scope: "all"}); err != nil {
				return err
			}
		}
	}
	return nil
}

type Repository struct{ DB *postgres.DB }

func (r Repository) HasUsers(ctx context.Context) (bool, error) { return r.DB.Q(ctx).HasUsers(ctx) }

const adminLock = 0x6e617261_0002 // "nara" 2

func (r Repository) CreateAdmin(ctx context.Context, email, fullName, hash string) (string, error) {
	id := kernel.NewID()
	return id, r.DB.Do(ctx, func(ctx context.Context) error {
		if err := r.DB.Q(ctx).AdvisoryXactLock(ctx, adminLock); err != nil {
			return err
		}
		if has, err := r.DB.Q(ctx).HasUsers(ctx); err != nil || has {
			if err == nil {
				err = domain.ErrDone
			}
			return err
		}
		if err := SeedRoles(ctx, r.DB.Q(ctx)); err != nil {
			return err
		}
		if err := r.DB.Q(ctx).CreateUser(ctx, store.CreateUserParams{ID: id, Email: email, FullName: &fullName, RoleID: domain.SuperAdminRoleID, PasswordHash: &hash}); err != nil {
			return err
		}
		return r.DB.Q(ctx).MarkEmailVerified(ctx, id)
	})
}
