package app

import (
	"context"
	"time"

	"github.com/google/uuid"

	"github.com/qali-project/qali/internal/identity/domain"
	"github.com/qali-project/qali/internal/platform/audit"
	"github.com/qali-project/qali/internal/platform/db"
)

// This file holds bookkeeping that is not a user action and so uses the
// unaudited platform write path; lint allows PlatformWrite in this file only.

// touch persists a session's sliding expiry.
func (s *Service) touch(ctx context.Context, rec SessionRecord) error {
	return s.cfg.Store.PlatformWrite(ctx, func(ctx context.Context, q db.Querier) error {
		return s.cfg.Repo.TouchSession(ctx, q, rec.ID, rec.Lifetime.LastSeenAt, rec.Lifetime.IdleExpiresAt)
	})
}

// reserveMFAAttempt counts a TOTP attempt against the account before the
// code is checked, under the throttle row lock, so concurrent guesses cannot
// all pass a shared pre-check (REVIEW-003). A correct code clears the count
// in the caller's transaction; a wrong one only needs auditing. It returns
// the throttle key.
func (s *Service) reserveMFAAttempt(ctx context.Context, user uuid.UUID) ([]byte, error) {
	key := s.accountKey("mfa", user.String())
	return key, s.reserveAttempt(ctx, throttleKey{key, "account", domain.AccountThreshold})
}

func (s *Service) reserveAccountAttempt(ctx context.Context, account, ip []byte) error {
	return s.reserveAttempt(ctx, throttleKey{account, "account", domain.AccountThreshold}, throttleKey{ip, "ip", domain.IPThreshold})
}

// Always lock account before IP. A delayed key rolls the entire reservation back.
// No row lock is held while checking a password or a recovery code.
func (s *Service) reserveAttempt(ctx context.Context, keys ...throttleKey) error {
	return s.cfg.Store.PlatformWrite(ctx, func(ctx context.Context, q db.Querier) error {
		now := s.now()
		var wait time.Duration
		for _, k := range keys {
			t, err := s.cfg.Repo.LockThrottle(ctx, q, k.key, k.kind, now)
			if err != nil {
				return err
			}
			wait = max(wait, t.Wait(now))
			if wait > 0 {
				continue
			}
			t.Fail(now, k.threshold)
			if err := s.cfg.Repo.SaveThrottle(ctx, q, k.key, t, now); err != nil {
				return err
			}
		}
		if wait > 0 {
			return &ThrottledError{RetryAfter: wait}
		}
		return nil
	})
}

func (s *Service) completeAccountAttempt(ctx context.Context, tx *db.WriteTx, account, ip []byte) error {
	if err := s.clearThrottle(ctx, tx, account, "account"); err != nil {
		return err
	}
	now := s.now()
	t, err := s.cfg.Repo.LockThrottle(ctx, tx, ip, "ip", now)
	if err != nil {
		return err
	}
	// Only refund this successful request. Other accounts may share the IP.
	t.ReleaseIPAttempt(now)
	return s.cfg.Repo.SaveThrottle(ctx, tx, ip, t, now)
}

func (s *Service) auditFailedAttempt(ctx context.Context, m RequestMeta, e audit.Entry) error {
	e.Outcome = audit.Failure
	return s.cfg.Store.Write(ctx, s.systemScope(anonymous, m), func(ctx context.Context, tx *db.WriteTx) error {
		return tx.Audit(ctx, e)
	})
}
