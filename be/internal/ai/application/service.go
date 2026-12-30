// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2026 Rekanara Digital Labs

// Package application manages AI connections and the model chain, builds
// the chain a worker gets, and records connection tests (decision D50).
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
	Tx     kernel.Tx
	// EnqueuePing queues a llm.ping job for a connection (jobs module).
	EnqueuePing func(ctx context.Context, connectionID string) error
}

func conns(v []domain.StoredConnection) []domain.Connection {
	out := make([]domain.Connection, len(v))
	for i, c := range v {
		out[i] = c.Connection
	}
	return out
}

func (s *Service) Connections(ctx context.Context) ([]domain.Connection, error) {
	v, err := s.Repo.Connections(ctx)
	return conns(v), err
}

func (s *Service) setKey(c *domain.StoredConnection, key *string) {
	if key == nil {
		return
	}
	c.KeyEnc, c.KeyHint = nil, nil
	if *key != "" {
		enc, hint := s.Cipher.Encrypt(*key), domain.Hint(*key)
		c.KeyEnc, c.KeyHint = &enc, &hint
	}
}

func (s *Service) CreateConnection(ctx context.Context, in domain.ConnectionInput) (domain.Connection, error) {
	if err := in.Check(); err != nil {
		return domain.Connection{}, err
	}
	var out domain.StoredConnection
	err := s.Tx.Do(ctx, func(ctx context.Context) error {
		n, err := s.Repo.CountConnections(ctx)
		if err != nil {
			return err
		}
		if n >= domain.MaxConnections {
			return domain.ErrLimit
		}
		c := domain.StoredConnection{Connection: domain.Connection{ID: kernel.NewID(), Name: in.Name, Protocol: in.Protocol, BaseURL: in.BaseURL}}
		s.setKey(&c, in.APIKey)
		if out, err = s.Repo.InsertConnection(ctx, c); err != nil {
			return err
		}
		// Connection carries only the hint; Audit also redacts "key"-like fields.
		s.Audit.Record(ctx, "ai_connection.create", "ai_connection", out.ID, nil, out.Connection)
		return nil
	})
	return out.Connection, err
}

// UpdateConnection replaces a connection; a nil key keeps the stored one.
// The last test result is cleared since it no longer describes the settings.
func (s *Service) UpdateConnection(ctx context.Context, id string, in domain.ConnectionInput) (domain.Connection, error) {
	if err := in.Check(); err != nil {
		return domain.Connection{}, err
	}
	var out domain.StoredConnection
	err := s.Tx.Do(ctx, func(ctx context.Context) error {
		prev, err := s.Repo.Connection(ctx, id)
		if err != nil {
			return err
		}
		next := prev
		next.Name, next.Protocol, next.BaseURL = in.Name, in.Protocol, in.BaseURL
		s.setKey(&next, in.APIKey)
		if out, err = s.Repo.UpdateConnection(ctx, next); err != nil {
			return err
		}
		s.Audit.Record(ctx, "ai_connection.update", "ai_connection", id, prev.Connection, out.Connection)
		return nil
	})
	return out.Connection, err
}

// DeleteConnection removes a connection and its chain entries.
func (s *Service) DeleteConnection(ctx context.Context, id string) error {
	return s.Tx.Do(ctx, func(ctx context.Context) error {
		prev, err := s.Repo.Connection(ctx, id)
		if err != nil {
			return err
		}
		if err := s.Repo.DeleteConnection(ctx, id); err != nil {
			return err
		}
		s.Audit.Record(ctx, "ai_connection.delete", "ai_connection", id, prev.Connection, nil)
		return nil
	})
}

// TestConnection queues a check on a worker; the result lands on the
// connection's test fields (decision D50).
func (s *Service) TestConnection(ctx context.Context, id string) (domain.Connection, error) {
	var out domain.StoredConnection
	err := s.Tx.Do(ctx, func(ctx context.Context) error {
		if _, err := s.Repo.Connection(ctx, id); err != nil {
			return err
		}
		if err := s.Repo.SetTest(ctx, id, domain.Test{Status: domain.TestPending}); err != nil {
			return err
		}
		if err := s.EnqueuePing(ctx, id); err != nil {
			return err
		}
		var err error
		out, err = s.Repo.Connection(ctx, id)
		return err
	})
	return out.Connection, err
}

// RecordTest stores a worker's test result; a deleted connection is ignored.
func (s *Service) RecordTest(ctx context.Context, id string, t domain.Test) error {
	return s.Repo.SetTest(ctx, id, t)
}

// PingSpec is the connection with its decrypted key and the model of its
// first chain entry (nil: the engine's default), for a llm.ping job.
func (s *Service) PingSpec(ctx context.Context, id string) (domain.Spec, error) {
	c, err := s.Repo.Connection(ctx, id)
	if err != nil {
		return domain.Spec{}, err
	}
	sp := domain.Spec{Protocol: c.Protocol, BaseURL: c.BaseURL}
	ms, err := s.Repo.Models(ctx)
	if err != nil {
		return sp, err
	}
	for _, m := range ms { // ordered by priority
		if m.ConnectionID == id && m.Model != nil {
			sp.Model = m.Model
			break
		}
	}
	if c.KeyEnc != nil {
		if sp.APIKey, err = s.Cipher.Decrypt(*c.KeyEnc); err != nil {
			return sp, err
		}
	}
	return sp, nil
}

func (s *Service) Models(ctx context.Context) ([]domain.Model, error) { return s.Repo.Models(ctx) }

func (s *Service) checkModel(ctx context.Context, in *domain.ModelInput) error {
	c, err := s.Repo.Connection(ctx, in.ConnectionID)
	if errors.Is(err, kernel.ErrNotFound) {
		return domain.ErrInvalid.WithDetail("connectionId: unknown connection")
	} else if err != nil {
		return err
	}
	return in.Check(c.Protocol)
}

func (s *Service) CreateModel(ctx context.Context, in domain.ModelInput) (domain.Model, error) {
	var out domain.Model
	err := s.Tx.Do(ctx, func(ctx context.Context) error {
		if err := s.checkModel(ctx, &in); err != nil {
			return err
		}
		n, err := s.Repo.CountModels(ctx)
		if err != nil {
			return err
		}
		if n >= domain.MaxModels {
			return domain.ErrLimit
		}
		m := domain.Model{ID: kernel.NewID(), ConnectionID: in.ConnectionID, Task: in.Task, Model: in.Model, Priority: in.Priority, Enabled: *in.Enabled}
		if out, err = s.Repo.InsertModel(ctx, m); err != nil {
			return err
		}
		s.Audit.Record(ctx, "ai_model.create", "ai_model", out.ID, nil, out)
		return nil
	})
	return out, err
}

// UpdateModel replaces a chain entry; its task does not change.
func (s *Service) UpdateModel(ctx context.Context, id string, in domain.ModelInput) (domain.Model, error) {
	var out domain.Model
	err := s.Tx.Do(ctx, func(ctx context.Context) error {
		prev, err := s.Repo.Model(ctx, id)
		if err != nil {
			return err
		}
		in.Task = prev.Task
		if err := s.checkModel(ctx, &in); err != nil {
			return err
		}
		next := prev
		next.ConnectionID, next.Model, next.Priority, next.Enabled = in.ConnectionID, in.Model, in.Priority, *in.Enabled
		if out, err = s.Repo.UpdateModel(ctx, next); err != nil {
			return err
		}
		s.Audit.Record(ctx, "ai_model.update", "ai_model", id, prev, out)
		return nil
	})
	return out, err
}

func (s *Service) DeleteModel(ctx context.Context, id string) error {
	return s.Tx.Do(ctx, func(ctx context.Context) error {
		prev, err := s.Repo.Model(ctx, id)
		if err != nil {
			return err
		}
		if err := s.Repo.DeleteModel(ctx, id); err != nil {
			return err
		}
		s.Audit.Record(ctx, "ai_model.delete", "ai_model", id, prev, nil)
		return nil
	})
}

// Ready tells whether a task has a model, without moving the rotation.
func (s *Service) Ready(ctx context.Context, task string) (bool, error) {
	rows, err := s.Repo.Chain(ctx, task)
	return len(rows) > 0, err
}

// Chain is the ordered model list for a task with decrypted keys, for a
// worker (decision M5 A13, D50). The first entry is the least recently used
// model of the top priority; it is marked used so the next run starts with
// its neighbour. Empty: no model, use heuristics.
// ponytail: two claims in the same instant can start on the same model; a row lock is the upgrade if strict rotation matters.
func (s *Service) Chain(ctx context.Context, task string) ([]domain.Spec, error) {
	rows, err := s.Repo.Chain(ctx, task)
	if err != nil || len(rows) == 0 {
		return nil, err
	}
	if err := s.Repo.Touch(ctx, rows[0].ModelID); err != nil {
		return nil, err
	}
	out := make([]domain.Spec, 0, len(rows))
	for _, r := range rows {
		sp := domain.Spec{Protocol: r.Protocol, BaseURL: r.BaseURL, Model: r.Model}
		if r.KeyEnc != nil {
			if sp.APIKey, err = s.Cipher.Decrypt(*r.KeyEnc); err != nil {
				return nil, err
			}
		}
		out = append(out, sp)
	}
	return out, nil
}
