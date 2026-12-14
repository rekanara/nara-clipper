// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2026 Rekanara Digital Labs

// Package domain is the workspace AI setup (PRD 4.18, decision D50): several
// connections (protocol, base URL, encrypted key) and an ordered model chain
// per task. Same priority = round robin, lower priority = fallback. A key
// never leaves the server in plaintext except to a worker running the task.
package domain

import (
	"context"
	"net/url"
	"strings"
	"time"

	"github.com/rekanara/nara-clipper/be/internal/kernel"
)

var (
	ErrInvalid   = kernel.E(kernel.Invalid, "AI_PROVIDER_INVALID", "AI provider settings are invalid")
	ErrNameTaken = kernel.E(kernel.Conflict, "AI_CONNECTION_NAME_TAKEN", "An AI connection with this name already exists")
	ErrLimit     = kernel.E(kernel.Invalid, "AI_PROVIDER_LIMIT", "Too many AI connections or models")
)

// Limits per workspace (plan M7b A8).
const (
	MaxConnections = 20
	MaxModels      = 20
)

// TaskMoments is the only task with a model in Phase 1; transcription runs
// locally (whisper).
const TaskMoments = "moments"

// Test statuses of a connection check run by a worker (job llm.ping).
const (
	TestPending = "PENDING"
	TestOK      = "OK"
	TestFailed  = "FAILED"
)

type Test struct {
	Status string     `json:"status"`
	At     *time.Time `json:"at"`
	Ms     *int32     `json:"ms"`
	Model  *string    `json:"model"`
	Error  *string    `json:"error"`
}

type Connection struct {
	ID        string    `json:"id"`
	Name      string    `json:"name"`
	Protocol  string    `json:"protocol"`
	BaseURL   *string   `json:"baseUrl"`
	HasKey    bool      `json:"hasKey"`
	KeyHint   *string   `json:"keyHint"` // last 4 characters
	Test      *Test     `json:"test"`
	CreatedAt time.Time `json:"createdAt"`
	UpdatedAt time.Time `json:"updatedAt"`
}

// StoredConnection is the row: the key is ciphertext.
type StoredConnection struct {
	Connection
	KeyEnc *string
}

// ConnectionInput creates or replaces a connection. APIKey nil keeps the
// stored key, "" clears it.
type ConnectionInput struct {
	Name     string  `json:"name" validate:"required,max=80"`
	Protocol string  `json:"protocol" validate:"required,oneof=claude openai"`
	BaseURL  *string `json:"baseUrl" validate:"omitempty,max=500"`
	APIKey   *string `json:"apiKey" validate:"omitempty,max=500"`
}

// Check allows http base URLs (a local model on the LAN is a PRD use case)
// but nothing else odd: no credentials in the URL, no query.
func (in *ConnectionInput) Check() error {
	in.Name = strings.TrimSpace(in.Name)
	if in.Name == "" {
		return ErrInvalid.WithDetail("name: required")
	}
	if in.BaseURL != nil {
		v := strings.TrimRight(strings.TrimSpace(*in.BaseURL), "/")
		if v == "" {
			in.BaseURL = nil
		} else {
			u, err := url.Parse(v)
			if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" || u.User != nil || u.RawQuery != "" {
				return ErrInvalid.WithDetail("baseUrl: must be an http(s) URL")
			}
			in.BaseURL = &v
		}
	}
	return nil
}

type Model struct {
	ID           string     `json:"id"`
	ConnectionID string     `json:"connectionId"`
	Task         string     `json:"task"`
	Model        *string    `json:"model"` // nil: the engine's default for the protocol
	Priority     int32      `json:"priority"`
	Enabled      bool       `json:"enabled"`
	LastUsedAt   *time.Time `json:"lastUsedAt"`
	CreatedAt    time.Time  `json:"createdAt"`
}

// ModelInput creates or replaces a chain entry.
type ModelInput struct {
	ConnectionID string  `json:"connectionId" validate:"required,uuid"`
	Task         string  `json:"task" validate:"omitempty,oneof=moments"`
	Model        *string `json:"model" validate:"omitempty,max=200"`
	Priority     int32   `json:"priority" validate:"min=1,max=99"`
	Enabled      *bool   `json:"enabled"`
}

// Check trims the model; an OpenAI-compatible endpoint has no default model.
func (in *ModelInput) Check(protocol string) error {
	if in.Task == "" {
		in.Task = TaskMoments
	}
	if in.Model != nil {
		if m := strings.TrimSpace(*in.Model); m == "" {
			in.Model = nil
		} else {
			in.Model = &m
		}
	}
	if in.Model == nil && protocol == "openai" {
		return ErrInvalid.WithDetail("model: required for an OpenAI-compatible connection")
	}
	if in.Enabled == nil {
		t := true
		in.Enabled = &t
	}
	return nil
}

// Spec is one chain entry with its decrypted key, for a worker.
type Spec struct {
	Protocol string  `json:"protocol"`
	BaseURL  *string `json:"base_url"`
	APIKey   string  `json:"api_key"`
	Model    *string `json:"model"`
}

// ChainEntry is a chain row as stored: the key is ciphertext.
type ChainEntry struct {
	ModelID  string
	Protocol string
	BaseURL  *string
	Model    *string
	KeyEnc   *string
}

// Hint shows the last 4 characters of a key.
func Hint(key string) string {
	if len(key) <= 4 {
		return "••••"
	}
	return "••••" + key[len(key)-4:]
}

type Repository interface {
	Connections(ctx context.Context) ([]StoredConnection, error)
	Connection(ctx context.Context, id string) (StoredConnection, error) // kernel.ErrNotFound
	CountConnections(ctx context.Context) (int, error)
	InsertConnection(ctx context.Context, c StoredConnection) (StoredConnection, error)
	UpdateConnection(ctx context.Context, c StoredConnection) (StoredConnection, error)
	DeleteConnection(ctx context.Context, id string) error // kernel.ErrNotFound
	SetTest(ctx context.Context, id string, t Test) error

	Models(ctx context.Context) ([]Model, error)
	Model(ctx context.Context, id string) (Model, error) // kernel.ErrNotFound
	CountModels(ctx context.Context) (int, error)
	InsertModel(ctx context.Context, m Model) (Model, error)
	UpdateModel(ctx context.Context, m Model) (Model, error)
	DeleteModel(ctx context.Context, id string) error // kernel.ErrNotFound

	// Chain is the enabled models of a task: by priority, least recently used
	// first inside a priority.
	Chain(ctx context.Context, task string) ([]ChainEntry, error)
	Touch(ctx context.Context, modelID string) error
}

type Cipher interface {
	Encrypt(plain string) string
	Decrypt(enc string) (string, error)
}
