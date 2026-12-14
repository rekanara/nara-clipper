// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2026 Rekanara Digital Labs

package application

import (
	"context"
	"strings"

	"github.com/rekanara/nara-clipper/be/internal/auth/domain"
	"github.com/rekanara/nara-clipper/be/internal/kernel"
)

// GoogleSignUp decides who may get a new account from Google: only emails in
// AllowedDomains, with NewUserRole. Empty domains = existing users only.
type GoogleSignUp struct {
	AllowedDomains []string
	NewUserRole    string
}

func (g GoogleSignUp) allows(email string) bool {
	_, domainPart, _ := strings.Cut(email, "@")
	for _, d := range g.AllowedDomains {
		if domainPart == d {
			return true
		}
	}
	return false
}

// GoogleSignIn signs in the owner of a verified Google email. An existing
// account is linked by email; a pending invite is accepted. Accounts made
// here get an unusable random password (sign-in stays Google or reset), so
// every boilerplate rule for password users still holds, 2FA included.
func (s *Service) GoogleSignIn(ctx context.Context, id domain.Identity, cl domain.Client) (*domain.Session, *domain.Challenge, error) {
	if !id.EmailVerified {
		return nil, nil, domain.ErrGoogleUnverified
	}
	email := normEmail(id.Email)
	name := strings.TrimSpace(id.Name)
	u, err := s.Repo.UserByEmail(ctx, email)
	switch {
	case notFound(err):
		if !s.Google.allows(email) {
			return nil, nil, domain.ErrGoogleNoAccount
		}
		hash, err := s.Crypto.HashPassword(s.Crypto.Token(32))
		if err != nil {
			return nil, nil, err
		}
		newID := kernel.NewID()
		if err := s.Repo.CreateUser(ctx, newID, email, name, s.Google.NewUserRole, hash); err != nil {
			return nil, nil, err
		}
		if u, err = s.Repo.UserByID(ctx, newID); err != nil {
			return nil, nil, err
		}
		s.Audit.Record(kernel.WithPrincipal(ctx, kernel.Principal{ID: newID}), "user.google_signup", "user", newID, nil, map[string]string{"email": email})
	case err != nil:
		return nil, nil, err
	case !u.IsActive:
		return nil, nil, domain.ErrInvalidCredentials
	case u.PasswordHash == nil: // invited, never accepted: Google proves the email
		hash, err := s.Crypto.HashPassword(s.Crypto.Token(32))
		if err != nil {
			return nil, nil, err
		}
		if name == "" && u.FullName != nil {
			name = *u.FullName
		}
		if err := s.Repo.AcceptInvite(ctx, u.ID, name, hash); err != nil {
			return nil, nil, err
		}
		u.PasswordHash = &hash
	}
	if u.EmailVerifiedAt == nil {
		if err := s.Repo.MarkEmailVerified(ctx, u.ID); err != nil {
			return nil, nil, err
		}
	}
	required, err := s.Repo.RoleRequiresTwoFactor(ctx, u.RoleID)
	if err != nil {
		return nil, nil, err
	}
	tf, err := s.Repo.TwoFactor(ctx, u.ID)
	if err != nil && !notFound(err) {
		return nil, nil, err
	}
	enabled := err == nil && tf.Enabled()
	if required && !enabled {
		return nil, nil, domain.ErrGoogle2FASetup
	}
	if enabled {
		ch, err := s.challenge(ctx, u)
		return nil, ch, err
	}
	sess, err := s.issueSession(ctx, u, cl)
	return sess, nil, err
}
