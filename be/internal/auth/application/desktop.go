// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2026 Rekanara Digital Labs

package application

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"sync"
	"time"

	"github.com/rekanara/nara-clipper/be/internal/auth/domain"
	"github.com/rekanara/nara-clipper/be/internal/kernel"
)

// DesktopTokenTTL is how long a launcher link stays valid.
const DesktopTokenTTL = time.Minute

// DesktopTokens are the desktop app's sign-in (D53): the launcher, in the
// same process, mints a one-time token and opens it in the browser, which
// trades it for a normal session of the desktop owner. Kept in memory: a
// restart forgets them, and the launcher just mints another.
type DesktopTokens struct {
	mu sync.Mutex
	m  map[string]time.Time
}

func NewDesktopTokens() *DesktopTokens { return &DesktopTokens{m: map[string]time.Time{}} }

func (t *DesktopTokens) Mint() string {
	b := make([]byte, 32)
	_, _ = rand.Read(b)
	tok := hex.EncodeToString(b)
	t.mu.Lock()
	defer t.mu.Unlock()
	now := time.Now()
	for k, exp := range t.m {
		if now.After(exp) {
			delete(t.m, k)
		}
	}
	t.m[tok] = now.Add(DesktopTokenTTL)
	return tok
}

// Take spends tok: true once, while it is fresh.
func (t *DesktopTokens) Take(tok string) bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	exp, ok := t.m[tok]
	delete(t.m, tok)
	return ok && time.Now().Before(exp)
}

// DesktopSignIn opens a session for the desktop owner, made by `api seed`.
func (s *Service) DesktopSignIn(ctx context.Context, cl domain.Client) (*domain.Session, error) {
	u, err := s.Repo.UserByEmail(ctx, kernel.DesktopOwnerEmail)
	if err != nil || !u.CanAuthenticate() {
		return nil, domain.ErrInvalidCredentials
	}
	return s.issueSession(ctx, u, cl)
}
