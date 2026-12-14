// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2026 Rekanara Digital Labs

// Package domain is the first-install wizard (PRD 6.5 "Pemasangan pertama"):
// checks the install, then creates the first Super Admin exactly once.
package domain

import (
	"context"

	"github.com/rekanara/nara-clipper/be/internal/kernel"
)

var (
	ErrDone     = kernel.E(kernel.Conflict, "SETUP_ALREADY_DONE", "This installation already has an administrator")
	ErrBadToken = kernel.E(kernel.Forbidden, "SETUP_TOKEN_INVALID", "Setup token is invalid; copy it from the server log")
)

// Fixed role IDs so seeding is idempotent across environments.
const (
	SuperAdminRoleID = "019a0000-0000-7000-8000-000000000001"
	ClipperRoleID    = "019a0000-0000-7000-8000-000000000002"
)

// Check is one install check: ok, or what is wrong and how to fix it.
type Check struct {
	OK     bool   `json:"ok"`
	Detail string `json:"detail,omitempty"`
}

type Status struct {
	NeedsAdmin bool             `json:"needsAdmin"`
	Google     bool             `json:"google"`
	Checks     map[string]Check `json:"checks,omitempty"`
}

type Repository interface {
	HasUsers(ctx context.Context) (bool, error)
	// CreateAdmin seeds roles and adds the Super Admin, serialized by a
	// transaction lock; ErrDone when a user already exists.
	CreateAdmin(ctx context.Context, email, fullName, hash string) (string, error)
}
