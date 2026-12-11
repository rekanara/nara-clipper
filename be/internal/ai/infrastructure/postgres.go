// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2026 Rekanara

// Package infrastructure stores the AI provider (tenant table, RLS).
package infrastructure

import (
	"context"
	"encoding/json"

	"github.com/rekanara/nara-clipper/be/internal/ai/domain"
	"github.com/rekanara/nara-clipper/be/internal/kernel"
	"github.com/rekanara/nara-clipper/be/internal/platform/postgres"
	"github.com/rekanara/nara-clipper/be/internal/platform/postgres/store"
)

type Repository struct{ DB *postgres.DB }

func toStored(r store.AiProvider) domain.Stored {
	models := map[string]string{}
	_ = json.Unmarshal(r.Models, &models)
	at := r.UpdatedAt
	return domain.Stored{
		Provider: domain.Provider{Protocol: r.Protocol, BaseURL: r.BaseUrl, Models: models, HasKey: r.ApiKeyEnc != nil, KeyHint: r.ApiKeyHint, UpdatedAt: &at},
		KeyEnc:   r.ApiKeyEnc,
	}
}

func (r Repository) Get(ctx context.Context) (domain.Stored, error) {
	row, err := postgres.Run(ctx, r.DB, func(ctx context.Context, q *store.Queries) (store.AiProvider, error) {
		return q.GetAIProvider(ctx, kernel.TenantFrom(ctx))
	})
	return toStored(row), postgres.Err(err)
}

func (r Repository) Put(ctx context.Context, s domain.Stored) (domain.Stored, error) {
	models, _ := json.Marshal(s.Models)
	row, err := postgres.Run(ctx, r.DB, func(ctx context.Context, q *store.Queries) (store.AiProvider, error) {
		return q.UpsertAIProvider(ctx, store.UpsertAIProviderParams{
			TenantID: kernel.TenantFrom(ctx), Protocol: s.Protocol, BaseUrl: s.BaseURL,
			ApiKeyEnc: s.KeyEnc, ApiKeyHint: s.KeyHint, Models: models,
		})
	})
	return toStored(row), err
}
