package app

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/qali-project/qali/internal/identity/domain"
	"github.com/qali-project/qali/internal/platform/audit"
	"github.com/qali-project/qali/internal/platform/crypto"
	"github.com/qali-project/qali/internal/platform/db"
	"github.com/qali-project/qali/internal/platform/secret"
)

// ChangePassword requires the current password, revokes every other
// session, and rotates the current one.
func (s *Service) ChangePassword(ctx context.Context, c Current, current, next secret.Value, m RequestMeta) (Grant, error) {
	key := s.accountKey("password-change", c.View.UserID.String())
	if err := s.checkThrottle(ctx, key); err != nil {
		return Grant{}, err
	}
	u, err := s.user(ctx, c.View.UserID)
	if err != nil {
		return Grant{}, err
	}
	if ok, _ := s.verifyPassword(u, true, current); !ok {
		if err := s.recordFailure(ctx, userActor(u.ID), m, []throttleKey{{key, "account", domain.AccountThreshold}},
			audit.Entry{Action: "auth.password_change_failed", TargetType: "user", TargetID: u.ID.String()}); err != nil {
			return Grant{}, err
		}
		return Grant{}, ErrInvalidCredentials
	}
	nextPlain := next.Expose()
	defer clear(nextPlain)
	if err := domain.ValidatePassword(string(nextPlain), u.Email); err != nil {
		return Grant{}, err
	}
	hash, err := s.cfg.Passwords.Hash(next)
	if err != nil {
		return Grant{}, err
	}
	var grant Grant
	err = s.cfg.Store.Write(ctx, s.systemScope(userActor(u.ID), m), func(ctx context.Context, tx *db.WriteTx) error {
		now := s.now()
		if err := s.cfg.Repo.SetPassword(ctx, tx, u.ID, hash, now); err != nil {
			return err
		}
		if err := s.cfg.Repo.RevokeUserSessions(ctx, tx, u.ID, domain.RevokePasswordChanged, now); err != nil {
			return err
		}
		var err error
		// The new session keeps the old one's MFA time: a password is not
		// strong authentication and must not refresh recent MFA.
		if grant, err = s.issueSession(ctx, tx, u, domain.StateActive, "password", c.mfaVerifiedAt, m); err != nil {
			return err
		}
		return tx.Audit(ctx, audit.Entry{Action: "auth.password_change", TargetType: "user", TargetID: u.ID.String(), Outcome: audit.Success})
	})
	return grant, err
}

// Recover sets a new password with a single-use recovery code and revokes
// every session.
func (s *Service) Recover(ctx context.Context, rawEmail, code string, newPassword secret.Value, m RequestMeta) error {
	email, err := domain.NormalizeEmail(rawEmail)
	if err != nil {
		email = strings.ToLower(strings.TrimSpace(rawEmail))
	}
	plain := newPassword.Expose()
	defer clear(plain)
	if err := domain.ValidatePassword(string(plain), email); err != nil {
		return err
	}
	acct, ip := s.accountKey("recovery", email), s.ipKey(m.IP)
	if err := s.reserveAccountAttempt(ctx, acct, ip); err != nil {
		return err
	}
	u, found, err := s.lookupUser(ctx, email)
	if err != nil {
		return err
	}
	lookup, codeSecret, parseErr := domain.ParseRecoveryCode(code)
	var rec RecoveryRecord
	if found && parseErr == nil {
		err = s.cfg.Store.Read(ctx, s.systemScope(userActor(u.ID), m), func(ctx context.Context, q db.Querier) error {
			var err error
			rec, err = s.cfg.Repo.LiveRecoveryCode(ctx, q, u.ID, lookup)
			return err
		})
		if err != nil && !errors.Is(err, db.ErrNotFound) {
			return err
		}
	}
	ok := false
	if rec.Hash != "" {
		ok, _, _ = s.cfg.Passwords.Verify(secret.New([]byte(codeSecret)), rec.Hash)
	} else {
		_, _, _ = s.cfg.Passwords.Verify(secret.New([]byte(codeSecret)), s.dummyHash)
	}
	if !ok {
		e := audit.Entry{Action: "auth.recovery_failed", TargetType: "account"}
		if found {
			e.TargetType, e.TargetID = "user", u.ID.String()
		}
		if err := s.auditFailedAttempt(ctx, m, e); err != nil {
			return err
		}
		return ErrInvalidCredentials
	}
	hash, err := s.cfg.Passwords.Hash(newPassword)
	if err != nil {
		return err
	}
	return s.cfg.Store.Write(ctx, s.systemScope(userActor(u.ID), m), func(ctx context.Context, tx *db.WriteTx) error {
		now := s.now()
		if used, err := s.cfg.Repo.UseRecoveryCode(ctx, tx, rec.ID, now); err != nil {
			return err
		} else if !used {
			return ErrInvalidCredentials // a concurrent request used it
		}
		if err := s.cfg.Repo.SetPassword(ctx, tx, u.ID, hash, now); err != nil {
			return err
		}
		if err := s.cfg.Repo.RevokeUserSessions(ctx, tx, u.ID, domain.RevokeRecovered, now); err != nil {
			return err
		}
		if err := s.completeAccountAttempt(ctx, tx, acct, ip); err != nil {
			return err
		}
		return tx.Audit(ctx, audit.Entry{Action: "auth.recovery_used", TargetType: "user", TargetID: u.ID.String(), Outcome: audit.Success})
	})
}

// IssuePasswordReset creates a single-use reset token for an operator to
// hand over out of band. The token is returned once.
func (s *Service) IssuePasswordReset(ctx context.Context, rawEmail, operator string) (secret.Value, time.Time, error) {
	email, err := domain.NormalizeEmail(rawEmail)
	if err != nil {
		return secret.Value{}, time.Time{}, err
	}
	u, found, err := s.lookupUser(ctx, email)
	if err != nil {
		return secret.Value{}, time.Time{}, err
	}
	if !found {
		return secret.Value{}, time.Time{}, ErrUnknownAccount
	}
	raw, rec, err := s.cfg.Tokens.Issue(crypto.TokenPasswordReset)
	if err != nil {
		return secret.Value{}, time.Time{}, err
	}
	id, err := s.cfg.NewID()
	if err != nil {
		return secret.Value{}, time.Time{}, err
	}
	now := s.now()
	expires := now.Add(resetLifetime)
	actor := audit.Actor{Type: audit.ActorOperator, ID: operator}
	err = s.cfg.Store.Write(ctx, s.systemScope(actor, RequestMeta{}), func(ctx context.Context, tx *db.WriteTx) error {
		if err := s.cfg.Repo.InsertPasswordReset(ctx, tx, PasswordReset{
			ID: id, UserID: u.ID, LookupID: rec.LookupID, Verifier: rec.Verifier, KeyVersion: rec.KeyVersion,
			CreatedAt: now, ExpiresAt: expires,
		}); err != nil {
			return err
		}
		return tx.Audit(ctx, audit.Entry{Action: "auth.password_reset_issued", TargetType: "user", TargetID: u.ID.String(), Outcome: audit.Success})
	})
	if err != nil {
		return secret.Value{}, time.Time{}, err
	}
	return raw, expires, nil
}

// RedeemPasswordReset sets a new password with an operator-issued token and
// revokes every session.
func (s *Service) RedeemPasswordReset(ctx context.Context, token, newPassword secret.Value, m RequestMeta) error {
	ip := s.ipKey(m.IP)
	if err := s.checkThrottle(ctx, ip); err != nil {
		return err
	}
	fail := func(target string) error {
		if err := s.recordFailure(ctx, anonymous, m, []throttleKey{{ip, "ip", domain.IPThreshold}},
			audit.Entry{Action: "auth.password_reset_failed", TargetType: "user", TargetID: target}); err != nil {
			return err
		}
		return ErrInvalidToken
	}
	lookup, err := crypto.LookupID(crypto.TokenPasswordReset, token)
	if err != nil {
		return fail("")
	}
	var reset PasswordReset
	var u User
	err = s.cfg.Store.Read(ctx, s.systemScope(anonymous, m), func(ctx context.Context, q db.Querier) error {
		var err error
		if reset, err = s.cfg.Repo.PasswordResetByLookup(ctx, q, lookup); err != nil {
			return err
		}
		u, err = s.cfg.Repo.UserByID(ctx, q, reset.UserID)
		return err
	})
	if errors.Is(err, db.ErrNotFound) {
		return fail("")
	}
	if err != nil {
		return err
	}
	valid := s.cfg.Tokens.Verify(crypto.TokenPasswordReset, token, crypto.TokenRecord{
		Type: crypto.TokenPasswordReset.Name, LookupID: lookup, Verifier: reset.Verifier, KeyVersion: reset.KeyVersion,
	}) == nil
	if !valid || reset.UsedAt != nil || !s.now().Before(reset.ExpiresAt) || !u.Active {
		return fail(u.ID.String())
	}
	plain := newPassword.Expose()
	defer clear(plain)
	if err := domain.ValidatePassword(string(plain), u.Email); err != nil {
		return err
	}
	hash, err := s.cfg.Passwords.Hash(newPassword)
	if err != nil {
		return err
	}
	return s.cfg.Store.Write(ctx, s.systemScope(userActor(u.ID), m), func(ctx context.Context, tx *db.WriteTx) error {
		now := s.now()
		if used, err := s.cfg.Repo.UsePasswordReset(ctx, tx, reset.ID, now); err != nil {
			return err
		} else if !used {
			return ErrInvalidToken
		}
		if err := s.cfg.Repo.SetPassword(ctx, tx, u.ID, hash, now); err != nil {
			return err
		}
		if err := s.cfg.Repo.RevokeUserSessions(ctx, tx, u.ID, domain.RevokeRecovered, now); err != nil {
			return err
		}
		return tx.Audit(ctx, audit.Entry{Action: "auth.password_reset", TargetType: "user", TargetID: u.ID.String(), Outcome: audit.Success})
	})
}
