// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2026 Rekanara Digital Labs

// Package infrastructure stores AI connections and the model chain (tenant
// tables, RLS).
package infrastructure

import (
	"context"

	"github.com/rekanara/nara-clipper/be/internal/ai/domain"
	"github.com/rekanara/nara-clipper/be/internal/kernel"
	"github.com/rekanara/nara-clipper/be/internal/platform/postgres"
	"github.com/rekanara/nara-clipper/be/internal/platform/postgres/store"
)

type Repository struct{ DB *postgres.DB }

func toConn(r store.AiConnection) domain.StoredConnection {
	c := domain.StoredConnection{
		Connection: domain.Connection{ID: r.ID, Name: r.Name, Protocol: r.Protocol, BaseURL: r.BaseUrl, HasKey: r.ApiKeyEnc != nil,
			KeyHint: r.ApiKeyHint, CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt},
		KeyEnc: r.ApiKeyEnc,
	}
	if r.TestStatus != nil {
		c.Test = &domain.Test{Status: *r.TestStatus, At: r.TestAt, Ms: r.TestMs, Model: r.TestModel, Error: r.TestError}
	}
	return c
}

func toModel(r store.AiModel) domain.Model {
	return domain.Model{ID: r.ID, ConnectionID: r.ConnectionID, Task: r.Task, Model: r.Model, Priority: r.Priority, Enabled: r.Enabled,
		LastUsedAt: r.LastUsedAt, CreatedAt: r.CreatedAt}
}

func nameErr(err error) error {
	if postgres.IsUnique(err, "ai_connection_name_key") {
		return domain.ErrNameTaken
	}
	return postgres.Err(err)
}

func gone(n int64, err error) error {
	if err == nil && n == 0 {
		return kernel.ErrNotFound
	}
	return err
}

func (r Repository) Connections(ctx context.Context) ([]domain.StoredConnection, error) {
	rows, err := postgres.Run(ctx, r.DB, func(ctx context.Context, q *store.Queries) ([]store.AiConnection, error) {
		return q.ListAIConnections(ctx)
	})
	out := make([]domain.StoredConnection, len(rows))
	for i, row := range rows {
		out[i] = toConn(row)
	}
	return out, err
}

func (r Repository) Connection(ctx context.Context, id string) (domain.StoredConnection, error) {
	row, err := postgres.Run(ctx, r.DB, func(ctx context.Context, q *store.Queries) (store.AiConnection, error) {
		return q.GetAIConnection(ctx, id)
	})
	return toConn(row), postgres.Err(err)
}

func (r Repository) CountConnections(ctx context.Context) (int, error) {
	n, err := postgres.Run(ctx, r.DB, func(ctx context.Context, q *store.Queries) (int32, error) { return q.CountAIConnections(ctx) })
	return int(n), err
}

func (r Repository) InsertConnection(ctx context.Context, c domain.StoredConnection) (domain.StoredConnection, error) {
	row, err := postgres.Run(ctx, r.DB, func(ctx context.Context, q *store.Queries) (store.AiConnection, error) {
		return q.InsertAIConnection(ctx, store.InsertAIConnectionParams{ID: c.ID, TenantID: kernel.TenantFrom(ctx), Name: c.Name,
			Protocol: c.Protocol, BaseUrl: c.BaseURL, ApiKeyEnc: c.KeyEnc, ApiKeyHint: c.KeyHint})
	})
	return toConn(row), nameErr(err)
}

func (r Repository) UpdateConnection(ctx context.Context, c domain.StoredConnection) (domain.StoredConnection, error) {
	row, err := postgres.Run(ctx, r.DB, func(ctx context.Context, q *store.Queries) (store.AiConnection, error) {
		return q.UpdateAIConnection(ctx, store.UpdateAIConnectionParams{ID: c.ID, Name: c.Name, Protocol: c.Protocol, BaseUrl: c.BaseURL,
			ApiKeyEnc: c.KeyEnc, ApiKeyHint: c.KeyHint})
	})
	return toConn(row), nameErr(err)
}

func (r Repository) DeleteConnection(ctx context.Context, id string) error {
	return gone(postgres.Run(ctx, r.DB, func(ctx context.Context, q *store.Queries) (int64, error) { return q.DeleteAIConnection(ctx, id) }))
}

func (r Repository) SetTest(ctx context.Context, id string, t domain.Test) error {
	return r.DB.Do(ctx, func(ctx context.Context) error {
		return r.DB.Q(ctx).SetAIConnectionTest(ctx, store.SetAIConnectionTestParams{Status: &t.Status, Ms: t.Ms, Model: t.Model, Error: t.Error, ID: id})
	})
}

func (r Repository) Models(ctx context.Context) ([]domain.Model, error) {
	rows, err := postgres.Run(ctx, r.DB, func(ctx context.Context, q *store.Queries) ([]store.AiModel, error) { return q.ListAIModels(ctx) })
	out := make([]domain.Model, len(rows))
	for i, row := range rows {
		out[i] = toModel(row)
	}
	return out, err
}

func (r Repository) Model(ctx context.Context, id string) (domain.Model, error) {
	row, err := postgres.Run(ctx, r.DB, func(ctx context.Context, q *store.Queries) (store.AiModel, error) { return q.GetAIModel(ctx, id) })
	return toModel(row), postgres.Err(err)
}

func (r Repository) CountModels(ctx context.Context) (int, error) {
	n, err := postgres.Run(ctx, r.DB, func(ctx context.Context, q *store.Queries) (int32, error) { return q.CountAIModels(ctx) })
	return int(n), err
}

func (r Repository) InsertModel(ctx context.Context, m domain.Model) (domain.Model, error) {
	row, err := postgres.Run(ctx, r.DB, func(ctx context.Context, q *store.Queries) (store.AiModel, error) {
		return q.InsertAIModel(ctx, store.InsertAIModelParams{ID: m.ID, TenantID: kernel.TenantFrom(ctx), ConnectionID: m.ConnectionID,
			Task: m.Task, Model: m.Model, Priority: m.Priority, Enabled: m.Enabled})
	})
	return toModel(row), err
}

func (r Repository) UpdateModel(ctx context.Context, m domain.Model) (domain.Model, error) {
	row, err := postgres.Run(ctx, r.DB, func(ctx context.Context, q *store.Queries) (store.AiModel, error) {
		return q.UpdateAIModel(ctx, store.UpdateAIModelParams{ID: m.ID, ConnectionID: m.ConnectionID, Model: m.Model, Priority: m.Priority, Enabled: m.Enabled})
	})
	return toModel(row), postgres.Err(err)
}

func (r Repository) DeleteModel(ctx context.Context, id string) error {
	return gone(postgres.Run(ctx, r.DB, func(ctx context.Context, q *store.Queries) (int64, error) { return q.DeleteAIModel(ctx, id) }))
}

func (r Repository) Chain(ctx context.Context, task string) ([]domain.ChainEntry, error) {
	rows, err := postgres.Run(ctx, r.DB, func(ctx context.Context, q *store.Queries) ([]store.AIChainRow, error) { return q.AIChain(ctx, task) })
	out := make([]domain.ChainEntry, len(rows))
	for i, row := range rows {
		out[i] = domain.ChainEntry{ModelID: row.ID, Protocol: row.Protocol, BaseURL: row.BaseUrl, Model: row.Model, KeyEnc: row.ApiKeyEnc}
	}
	return out, err
}

func (r Repository) Touch(ctx context.Context, modelID string) error {
	return r.DB.Do(ctx, func(ctx context.Context) error { return r.DB.Q(ctx).TouchAIModel(ctx, modelID) })
}
