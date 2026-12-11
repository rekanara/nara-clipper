// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2026 Rekanara

// Package application reads and replaces the workspace AI provider.
package application

import (
	"context"
	"errors"

	"github.com/rekanara/nara-clipper/be/internal/ai/domain"
	"github.com/rekanara/nara-clipper/be/internal/kernel"
)

type Service struct {
	Repo   domain.Repository
	Cipher domain.Cipher
	Audit  kernel.Auditor
}

func (s *Service) Get(ctx context.Context) (domain.Provider, error) {
	v, err := s.Repo.Get(ctx)
	if errors.Is(err, kernel.ErrNotFound) {
		return domain.Default(), nil
	}
	return v.Provider, err
}

func (s *Service) Put(ctx context.Context, in domain.Input) (domain.Provider, error) {
	if err := in.Check(); err != nil {
		return domain.Provider{}, err
	}
	prev, err := s.Repo.Get(ctx)
	if err != nil && !errors.Is(err, kernel.ErrNotFound) {
		return domain.Provider{}, err
	}
	next := domain.Stored{Provider: domain.Provider{Protocol: in.Protocol, BaseURL: in.BaseURL, Models: in.Models}, KeyEnc: prev.KeyEnc}
	next.KeyHint = prev.KeyHint
	if next.Models == nil {
		next.Models = map[string]string{}
	}
	if in.APIKey != nil {
		next.KeyEnc, next.KeyHint = nil, nil
		if *in.APIKey != "" {
			enc, hint := s.Cipher.Encrypt(*in.APIKey), domain.Hint(*in.APIKey)
			next.KeyEnc, next.KeyHint = &enc, &hint
		}
	}
	saved, err := s.Repo.Put(ctx, next)
	if err != nil {
		return domain.Provider{}, err
	}
	// Provider carries only the hint; Audit also redacts "key"-like fields.
	s.Audit.Record(ctx, "ai_provider.update", "ai_provider", kernel.TenantFrom(ctx), prev.Provider, saved.Provider)
	return saved.Provider, nil
}

// Credentials is the provider with its decrypted key, for a worker running a
// moments job (decision M5 A13). ok=false: no key saved, use heuristics.
func (s *Service) Credentials(ctx context.Context) (domain.Provider, string, bool, error) {
	v, err := s.Repo.Get(ctx)
	if errors.Is(err, kernel.ErrNotFound) || (err == nil && v.KeyEnc == nil) {
		return v.Provider, "", false, nil
	} else if err != nil {
		return v.Provider, "", false, err
	}
	key, err := s.Cipher.Decrypt(*v.KeyEnc)
	return v.Provider, key, err == nil, err
}
