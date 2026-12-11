// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2026 Rekanara

// Package domain is the workspace AI provider (PRD 4.18): protocol, base URL,
// an encrypted key, and the model per task. The key never leaves the server
// in plaintext except to a worker running that task (M5).
package domain

import (
	"context"
	"net/url"
	"strings"
	"time"

	"github.com/rekanara/nara-clipper/be/internal/kernel"
)

var ErrInvalid = kernel.E(kernel.Invalid, "AI_PROVIDER_INVALID", "AI provider settings are invalid")

// Tasks that take a model. Transcription runs locally (whisper) in Phase 1.
var Tasks = []string{"moments"}

type Provider struct {
	Protocol  string            `json:"protocol"`
	BaseURL   *string           `json:"baseUrl"`
	Models    map[string]string `json:"models"`
	HasKey    bool              `json:"hasKey"`
	KeyHint   *string           `json:"keyHint"` // last 4 characters
	UpdatedAt *time.Time        `json:"updatedAt"`
}

// Default: no provider saved means Claude with the engine's default model.
func Default() Provider { return Provider{Protocol: "claude", Models: map[string]string{}} }

// Input replaces the provider. APIKey nil keeps the stored key, "" clears it.
type Input struct {
	Protocol string            `json:"protocol" validate:"required,oneof=claude openai"`
	BaseURL  *string           `json:"baseUrl" validate:"omitempty,max=500"`
	Models   map[string]string `json:"models" validate:"max=8"`
	APIKey   *string           `json:"apiKey" validate:"omitempty,max=500"`
}

// Check allows http base URLs (a local model on the LAN is a PRD use case)
// but nothing else odd: no credentials in the URL, no query.
func (in *Input) Check() error {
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
	for task, model := range in.Models {
		known := false
		for _, t := range Tasks {
			known = known || t == task
		}
		if !known {
			return ErrInvalid.WithDetail("models: unknown task " + task)
		}
		if m := strings.TrimSpace(model); m == "" || len(m) > 200 {
			return ErrInvalid.WithDetail("models." + task + ": 1-200 characters")
		}
	}
	return nil
}

// Hint shows the last 4 characters of a key.
func Hint(key string) string {
	if len(key) <= 4 {
		return "••••"
	}
	return "••••" + key[len(key)-4:]
}

// Stored is the row: the key is ciphertext.
type Stored struct {
	Provider
	KeyEnc *string
}

type Repository interface {
	Get(ctx context.Context) (Stored, error) // kernel.ErrNotFound when unset
	Put(ctx context.Context, s Stored) (Stored, error)
}

type Cipher interface {
	Encrypt(plain string) string
	Decrypt(enc string) (string, error)
}
