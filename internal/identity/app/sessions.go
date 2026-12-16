package app

import (
	"context"
	"crypto/hmac"
	"errors"
	"time"

	"github.com/qali-project/qali/internal/identity/domain"
	"github.com/qali-project/qali/internal/platform/audit"
	"github.com/qali-project/qali/internal/platform/crypto"
	"github.com/qali-project/qali/internal/platform/db"
	"github.com/qali-project/qali/internal/platform/secret"
)

// issueSession creates a session row and returns the raw credentials once.
func (s *Service) issueSession(ctx context.Context, q db.Querier, u User, state domain.SessionState, method string, mfaAt *time.Time, m RequestMeta) (Grant, error) {
	raw, rec, err := s.cfg.Tokens.Issue(crypto.TokenSession)
	if err != nil {
		return Grant{}, err
	}
	csrfToken := s.csrfFor(raw)
	id, err := s.cfg.NewID()
	if err != nil {
		return Grant{}, err
	}
	life := domain.NewSession(s.now(), state)
	err = s.cfg.Repo.InsertSession(ctx, q, SessionRecord{
		ID: id, UserID: u.ID, LookupID: rec.LookupID, Verifier: rec.Verifier, KeyVersion: rec.KeyVersion,
		CSRFVerifier: s.cfg.Tokens.Digest("csrf", csrfToken), AuthMethod: method, Lifetime: life,
		MFAVerifiedAt: mfaAt, SourceIP: m.IP,
	})
	if err != nil {
		return Grant{}, err
	}
	return Grant{Token: raw, CSRF: secret.New(csrfToken), View: s.view(u, life)}, nil
}

func (s *Service) view(u User, life domain.Session) SessionView {
	return SessionView{
		UserID: u.ID, Email: u.Email, DisplayName: u.DisplayName, MFAEnrolled: u.TOTPConfirmedAt != nil,
		State: life.State, ExpiresAt: life.IdleExpiresAt,
	}
}

// Authenticate resolves a session cookie. Every failure is
// ErrUnauthenticated.
func (s *Service) Authenticate(ctx context.Context, token secret.Value, m RequestMeta) (Current, error) {
	lookup, err := crypto.LookupID(crypto.TokenSession, token)
	if err != nil {
		return Current{}, ErrUnauthenticated
	}
	var rec SessionRecord
	var u User
	err = s.cfg.Store.Read(ctx, s.systemScope(anonymous, m), func(ctx context.Context, q db.Querier) error {
		var err error
		if rec, err = s.cfg.Repo.SessionByLookup(ctx, q, lookup); err != nil {
			return err
		}
		u, err = s.cfg.Repo.UserByID(ctx, q, rec.UserID)
		return err
	})
	if errors.Is(err, db.ErrNotFound) {
		return Current{}, ErrUnauthenticated
	}
	if err != nil {
		return Current{}, err
	}
	now := s.now()
	if s.cfg.Tokens.Verify(crypto.TokenSession, token, crypto.TokenRecord{
		Type: crypto.TokenSession.Name, LookupID: rec.LookupID, Verifier: rec.Verifier, KeyVersion: rec.KeyVersion,
	}) != nil || rec.Lifetime.Check(now) != nil || !u.Active {
		return Current{}, ErrUnauthenticated
	}
	if rec.Lifetime.Touch(now) {
		if err := s.touch(ctx, rec); err != nil {
			return Current{}, err
		}
	}
	// Roles change while sessions live: re-check the MFA requirement on
	// every request for sessions that never completed MFA.
	if rec.Lifetime.State == domain.StateActive && rec.MFAVerifiedAt == nil {
		privileged, err := s.requiresMFA(ctx, u.ID, m)
		if err != nil {
			return Current{}, err
		}
		rec.Lifetime.State = domain.EffectiveState(rec.Lifetime.State, false, privileged, u.TOTPConfirmedAt != nil)
	}
	return Current{
		SessionID: rec.ID, View: s.view(u, rec.Lifetime),
		RecentMFA: domain.RecentMFA(rec.MFAVerifiedAt, now), mfaVerifiedAt: rec.MFAVerifiedAt,
		csrf: rec.CSRFVerifier, csrfToken: secret.New(s.csrfFor(token)),
		authMethod: rec.AuthMethod,
	}, nil
}

// CheckCSRF compares a request's CSRF token with the session's verifier.
func (s *Service) CheckCSRF(c Current, token string) bool {
	if token == "" || len(c.csrf) == 0 {
		return false
	}
	return hmac.Equal(s.cfg.Tokens.Digest("csrf", []byte(token)), c.csrf)
}

// rotate replaces the current session with a new one in the given state.
func (s *Service) rotate(ctx context.Context, tx *db.WriteTx, c Current, u User, state domain.SessionState, m RequestMeta) (Grant, error) {
	now := s.now()
	if err := s.cfg.Repo.RevokeSession(ctx, tx, c.SessionID, domain.RevokeRotated, now); err != nil {
		return Grant{}, err
	}
	var mfaAt *time.Time
	if state == domain.StateActive && u.TOTPConfirmedAt != nil {
		mfaAt = &now
	}
	method := "password"
	if c.authMethod == "oidc" {
		method = "oidc"
	}
	return s.issueSession(ctx, tx, u, state, method, mfaAt, m)
}

// Logout revokes the current session.
func (s *Service) Logout(ctx context.Context, c Current, m RequestMeta) error {
	return s.cfg.Store.Write(ctx, s.systemScope(userActor(c.View.UserID), m), func(ctx context.Context, tx *db.WriteTx) error {
		if err := s.cfg.Repo.RevokeSession(ctx, tx, c.SessionID, domain.RevokeLogout, s.now()); err != nil {
			return err
		}
		return tx.Audit(ctx, audit.Entry{Action: "auth.logout", TargetType: "user", TargetID: c.View.UserID.String(), Outcome: audit.Success})
	})
}

// LogoutAll revokes every session of the current user.
func (s *Service) LogoutAll(ctx context.Context, c Current, m RequestMeta) error {
	return s.cfg.Store.Write(ctx, s.systemScope(userActor(c.View.UserID), m), func(ctx context.Context, tx *db.WriteTx) error {
		if err := s.cfg.Repo.RevokeUserSessions(ctx, tx, c.View.UserID, domain.RevokeLogoutAll, s.now()); err != nil {
			return err
		}
		return tx.Audit(ctx, audit.Entry{Action: "auth.logout_all", TargetType: "user", TargetID: c.View.UserID.String(), Outcome: audit.Success})
	})
}
