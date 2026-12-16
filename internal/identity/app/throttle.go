package app

import (
	"context"
	"net/netip"
	"time"

	"github.com/qali-project/qali/internal/platform/audit"
	"github.com/qali-project/qali/internal/platform/db"
)

// throttleKeys derives keyed, non-reversible throttle keys.
func (s *Service) accountKey(purpose, account string) []byte {
	return s.cfg.Tokens.Digest("throttle-"+purpose, []byte(account))
}

func (s *Service) ipKey(ip netip.Addr) []byte {
	return s.cfg.Tokens.Digest("throttle-ip", []byte(ip.String()))
}

// checkThrottle returns a ThrottledError if any key is still delayed.
func (s *Service) checkThrottle(ctx context.Context, keys ...[]byte) error {
	var wait time.Duration
	err := s.cfg.Store.Read(ctx, s.systemScope(anonymous, RequestMeta{}), func(ctx context.Context, q db.Querier) error {
		for _, k := range keys {
			t, err := s.cfg.Repo.Throttle(ctx, q, k)
			if err != nil {
				return err
			}
			wait = max(wait, t.Wait(s.now()))
		}
		return nil
	})
	if err != nil {
		return err
	}
	if wait > 0 {
		return &ThrottledError{RetryAfter: wait}
	}
	return nil
}

type throttleKey struct {
	key       []byte
	kind      string
	threshold int
}

// recordFailure counts a failed attempt against every key and audits it.
func (s *Service) recordFailure(ctx context.Context, actor audit.Actor, m RequestMeta, keys []throttleKey, e audit.Entry) error {
	return s.cfg.Store.Write(ctx, s.systemScope(actor, m), func(ctx context.Context, tx *db.WriteTx) error {
		now := s.now()
		for _, k := range keys {
			t, err := s.cfg.Repo.LockThrottle(ctx, tx, k.key, k.kind, now)
			if err != nil {
				return err
			}
			t.Fail(now, k.threshold)
			if err := s.cfg.Repo.SaveThrottle(ctx, tx, k.key, t, now); err != nil {
				return err
			}
		}
		e.Outcome = audit.Failure
		return tx.Audit(ctx, e)
	})
}

func (s *Service) clearThrottle(ctx context.Context, q db.Querier, key []byte, kind string) error {
	now := s.now()
	t, err := s.cfg.Repo.LockThrottle(ctx, q, key, kind, now)
	if err != nil {
		return err
	}
	t.Succeed()
	return s.cfg.Repo.SaveThrottle(ctx, q, key, t, now)
}
