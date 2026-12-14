// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2026 Rekanara Digital Labs

// Package application runs the install checks and creates the first admin.
package application

import (
	"context"
	"crypto/subtle"
	"strings"

	"github.com/rekanara/nara-clipper/be/internal/kernel"
	"github.com/rekanara/nara-clipper/be/internal/setup/domain"
)

type Service struct {
	Repo domain.Repository
	Hash func(plain string) (string, error)
	// Token gates POST /setup; the server logs it at boot while no user
	// exists, so only someone with server access can claim a fresh install.
	Token  string
	Google bool
	// Checks are probes by name (database, storage); nil error = ok.
	Checks map[string]func(ctx context.Context) error
	Audit  kernel.Auditor
}

// Status reports whether setup is needed. Check details are shown only
// before the first admin exists; afterwards they live in system status.
func (s *Service) Status(ctx context.Context) (domain.Status, error) {
	has, err := s.Repo.HasUsers(ctx)
	if err != nil {
		return domain.Status{}, err
	}
	st := domain.Status{NeedsAdmin: !has, Google: s.Google}
	if has {
		return st, nil
	}
	st.Checks = map[string]domain.Check{
		// Workers register from M5; until then there is nothing to check.
		"worker": {OK: false, Detail: "No worker connected yet. Start one with `naraclipper worker` after setup."},
	}
	for name, probe := range s.Checks {
		if err := probe(ctx); err != nil {
			st.Checks[name] = domain.Check{Detail: err.Error()}
		} else {
			st.Checks[name] = domain.Check{OK: true}
		}
	}
	return st, nil
}

// CreateAdmin makes the first Super Admin. Works once, with the boot token.
func (s *Service) CreateAdmin(ctx context.Context, token, email, fullName, password string) error {
	if s.Token == "" || subtle.ConstantTimeCompare([]byte(token), []byte(s.Token)) != 1 {
		return domain.ErrBadToken
	}
	hash, err := s.Hash(password)
	if err != nil {
		return err
	}
	id, err := s.Repo.CreateAdmin(ctx, strings.ToLower(strings.TrimSpace(email)), strings.TrimSpace(fullName), hash)
	if err != nil {
		return err
	}
	s.Audit.Record(kernel.WithPrincipal(ctx, kernel.Principal{ID: id}), "setup.admin_created", "user", id, nil, map[string]string{"email": email})
	return nil
}
