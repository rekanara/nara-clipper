// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2026 Rekanara Digital Labs

package infrastructure

import (
	"context"
	"errors"
	"sync"

	"github.com/coreos/go-oidc/v3/oidc"
	"golang.org/x/oauth2"

	"github.com/rekanara/nara-clipper/be/internal/auth/domain"
)

// Google is the OIDC client for "Sign in with Google". Discovery is lazy and
// retried, so the API boots even when the issuer is unreachable.
type Google struct {
	Issuer, ClientID, ClientSecret, RedirectURL string

	mu       sync.Mutex
	cfg      *oauth2.Config
	verifier *oidc.IDTokenVerifier
}

func (g *Google) init(ctx context.Context) (*oauth2.Config, *oidc.IDTokenVerifier, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.cfg == nil {
		p, err := oidc.NewProvider(ctx, g.Issuer)
		if err != nil {
			return nil, nil, err
		}
		g.cfg = &oauth2.Config{ClientID: g.ClientID, ClientSecret: g.ClientSecret, RedirectURL: g.RedirectURL,
			Endpoint: p.Endpoint(), Scopes: []string{oidc.ScopeOpenID, "email", "profile"}}
		g.verifier = p.Verifier(&oidc.Config{ClientID: g.ClientID})
	}
	return g.cfg, g.verifier, nil
}

// AuthURL is where the browser goes to sign in (PKCE S256, state, nonce).
func (g *Google) AuthURL(ctx context.Context, state, nonce, verifier string) (string, error) {
	cfg, _, err := g.init(ctx)
	if err != nil {
		return "", err
	}
	return cfg.AuthCodeURL(state, oidc.Nonce(nonce), oauth2.S256ChallengeOption(verifier), oauth2.SetAuthURLParam("prompt", "select_account")), nil
}

// Exchange trades the code for a verified ID token and reads the identity.
func (g *Google) Exchange(ctx context.Context, code, verifier, nonce string) (domain.Identity, error) {
	cfg, v, err := g.init(ctx)
	if err != nil {
		return domain.Identity{}, err
	}
	tok, err := cfg.Exchange(ctx, code, oauth2.VerifierOption(verifier))
	if err != nil {
		return domain.Identity{}, err
	}
	raw, ok := tok.Extra("id_token").(string)
	if !ok {
		return domain.Identity{}, errors.New("google: no id_token")
	}
	idt, err := v.Verify(ctx, raw)
	if err != nil {
		return domain.Identity{}, err
	}
	if idt.Nonce != nonce {
		return domain.Identity{}, errors.New("google: nonce mismatch")
	}
	var c struct {
		Email    string `json:"email"`
		Verified bool   `json:"email_verified"`
		Name     string `json:"name"`
	}
	if err := idt.Claims(&c); err != nil {
		return domain.Identity{}, err
	}
	return domain.Identity{Email: c.Email, EmailVerified: c.Verified, Name: c.Name}, nil
}
