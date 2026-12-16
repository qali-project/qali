package app

import (
	"context"
	"errors"
	"strings"

	"github.com/google/uuid"

	"github.com/qali-project/qali/internal/identity/domain"
	"github.com/qali-project/qali/internal/platform/audit"
	"github.com/qali-project/qali/internal/platform/db"
	"github.com/qali-project/qali/internal/platform/secret"
)

// lookupUser returns the active user with this email, if any.
func (s *Service) lookupUser(ctx context.Context, email string) (User, bool, error) {
	var u User
	err := s.cfg.Store.Read(ctx, s.systemScope(anonymous, RequestMeta{}), func(ctx context.Context, q db.Querier) error {
		var err error
		u, err = s.cfg.Repo.UserByEmail(ctx, q, email)
		return err
	})
	if errors.Is(err, db.ErrNotFound) {
		return User{}, false, nil
	}
	if err != nil {
		return User{}, false, err
	}
	return u, u.Active, nil
}

// verifyPassword checks a password, spending the same work when the account
// does not exist or has no password.
func (s *Service) verifyPassword(u User, found bool, password secret.Value) (ok, rehash bool) {
	if !found || u.PasswordHash == "" {
		_, _, _ = s.cfg.Passwords.Verify(password, s.dummyHash)
		return false, false
	}
	ok, rehash, err := s.cfg.Passwords.Verify(password, u.PasswordHash)
	if err != nil {
		return false, false
	}
	return ok, rehash
}

// Login verifies email and password. Privileged users without TOTP get an
// mfa_enrollment session; enrolled users get an mfa_challenge session.
func (s *Service) Login(ctx context.Context, rawEmail string, password secret.Value, m RequestMeta) (Grant, error) {
	email, err := domain.NormalizeEmail(rawEmail)
	if err != nil {
		email = strings.ToLower(strings.TrimSpace(rawEmail))
	}
	acct, ip := s.accountKey("login", email), s.ipKey(m.IP)
	if err := s.reserveAccountAttempt(ctx, acct, ip); err != nil {
		return Grant{}, err
	}
	u, found, err := s.lookupUser(ctx, email)
	if err != nil {
		return Grant{}, err
	}
	ok, rehash := s.verifyPassword(u, found, password)
	if !ok {
		e := audit.Entry{Action: "auth.login_failed", TargetType: "account"}
		if found {
			e.TargetType, e.TargetID = "user", u.ID.String()
		}
		if err := s.auditFailedAttempt(ctx, m, e); err != nil {
			return Grant{}, err
		}
		return Grant{}, ErrInvalidCredentials
	}

	privileged, err := s.requiresMFA(ctx, u.ID, m)
	if err != nil {
		return Grant{}, err
	}
	state := domain.InitialSessionState(privileged, u.TOTPConfirmedAt != nil)

	var newHash string
	if rehash {
		if newHash, err = s.cfg.Passwords.Hash(password); err != nil {
			return Grant{}, err
		}
	}
	var grant Grant
	err = s.cfg.Store.Write(ctx, s.systemScope(userActor(u.ID), m), func(ctx context.Context, tx *db.WriteTx) error {
		breakGlass, err := s.passwordLoginAllowed(ctx, tx, u, m)
		if err != nil {
			return err
		}
		if newHash != "" {
			if err := s.cfg.Repo.SetPassword(ctx, tx, u.ID, newHash, s.now()); err != nil {
				return err
			}
		}
		if err := s.completeAccountAttempt(ctx, tx, acct, ip); err != nil {
			return err
		}
		if grant, err = s.issueSession(ctx, tx, u, state, "password", nil, m); err != nil {
			return err
		}
		if breakGlass {
			if err := tx.Audit(ctx, audit.Entry{Action: "auth.break_glass_login", TargetType: "user", TargetID: u.ID.String(), Outcome: audit.Success, Metadata: map[string]any{"severity": "high"}}); err != nil {
				return err
			}
		}
		return tx.Audit(ctx, audit.Entry{Action: "auth.login", TargetType: "user", TargetID: u.ID.String(), Outcome: audit.Success,
			Metadata: map[string]any{"state": string(state), "rehashed": newHash != ""}})
	})
	return grant, err
}

// requiresMFA reports whether any active membership of the user requires
// MFA (Owner or Workspace Administrator).
func (s *Service) requiresMFA(ctx context.Context, user uuid.UUID, m RequestMeta) (bool, error) {
	var roles []string
	err := s.cfg.Store.Read(ctx, s.systemScope(userActor(user), m), func(ctx context.Context, q db.Querier) error {
		var err error
		roles, err = s.cfg.Workspaces().ActiveRoles(ctx, q, user)
		return err
	})
	for _, r := range roles {
		if domain.RoleRequiresMFA(r) {
			return true, err
		}
	}
	return false, err
}
