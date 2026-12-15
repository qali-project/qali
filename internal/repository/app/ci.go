package app

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"

	"github.com/qali-project/qali/internal/authz"
	identity "github.com/qali-project/qali/internal/identity/app"
	"github.com/qali-project/qali/internal/platform/audit"
	"github.com/qali-project/qali/internal/platform/crypto"
	"github.com/qali-project/qali/internal/platform/db"
	"github.com/qali-project/qali/internal/platform/jobs"
	"github.com/qali-project/qali/internal/platform/secret"
	"github.com/qali-project/qali/internal/repository/domain"
	workspace "github.com/qali-project/qali/internal/workspace/app"
)

type CIInput struct {
	Name   string
	Scopes []string
	Days   *int32
}
type Grant struct {
	Credential Credential
	Token      secret.Value
}

func (a planningAccess) manageCI() error {
	switch authz.Decide(a.principal, "credentials.manage_ci", resource(a.project, uuid.Nil)) {
	case authz.Allow:
		return nil
	case authz.RecentMFARequired:
		return workspace.ErrRecentMFARequired
	default:
		return ErrForbidden
	}
}

func (s *Service) Credentials(ctx context.Context, r PlanningRequest) ([]Credential, error) {
	var out []Credential
	err := s.readPlanning(ctx, r, "projects.read", func(q db.Querier, a planningAccess) error {
		if err := a.manageCI(); err != nil {
			return err
		}
		var err error
		out, err = s.cfg.Repo.ListCI(ctx, q, r.Project, s.cfg.Clock.Now())
		return err
	})
	return out, err
}

func (s *Service) IssueCI(ctx context.Context, r PlanningRequest, in CIInput, rotate *uuid.UUID) (Grant, error) {
	var out Grant
	err := s.writePlanning(ctx, r, func(tx *db.WriteTx, a planningAccess) error {
		if err := a.manageCI(); err != nil {
			return err
		}
		now := s.cfg.Clock.Now().UTC().Truncate(time.Microsecond)
		lifetime := 90 * 24 * time.Hour
		if rotate != nil {
			old, err := s.revokeCI(ctx, tx, r.Project, *rotate, now)
			if err != nil {
				return err
			}
			in.Name, in.Scopes = old.Name, old.Scopes
			lifetime = old.ExpiresAt.Sub(old.CreatedAt)
		} else {
			if in.Scopes == nil {
				in.Scopes = domain.DefaultScopes()
			}
			if in.Days != nil {
				if !domain.ValidLifetime(*in.Days) {
					return domain.ErrInvalidInput
				}
				lifetime = time.Duration(*in.Days) * 24 * time.Hour
			}
		}
		if !domain.ValidScopes(in.Scopes) || !domain.CIName(in.Name) {
			return domain.ErrInvalidInput
		}
		current, err := s.cfg.Repo.ListCI(ctx, tx, r.Project, now)
		if err != nil {
			return err
		}
		if len(current) >= 100 {
			return ErrState
		}
		id, err := s.cfg.NewID()
		if err != nil {
			return err
		}
		raw, token, err := s.cfg.Tokens.Issue(crypto.TokenCI)
		if err != nil {
			return err
		}
		c := Credential{ID: id, Name: in.Name, Scopes: in.Scopes, Holder: r.Caller.UserID, CreatedAt: now, ExpiresAt: now.Add(lifetime)}
		if err := s.cfg.Repo.AddCI(ctx, tx, CIRecord{Credential: c, Project: r.Project, Token: token}); err != nil {
			return err
		}
		if err := s.scheduleCI(ctx, tx, r.Workspace, c.ExpiresAt); err != nil {
			return err
		}
		out = Grant{c, raw}
		return tx.Audit(ctx, audit.Entry{Action: "ci.issue", TargetType: "credential", TargetID: id.String(), Outcome: audit.Success})
	})
	if err != nil {
		return Grant{}, err
	}
	return out, nil
}

func (s *Service) revokeCI(ctx context.Context, tx *db.WriteTx, p, id uuid.UUID, now time.Time) (Credential, error) {
	old, err := s.cfg.Repo.RevokeCI(ctx, tx, p, id, now)
	if err != nil {
		return old, err
	}
	return old, tx.Audit(ctx, audit.Entry{Action: "ci.revoke", TargetType: "credential", TargetID: id.String(), Outcome: audit.Success})
}

func (s *Service) RevokeCI(ctx context.Context, r PlanningRequest, id uuid.UUID) error {
	return s.writePlanning(ctx, r, func(tx *db.WriteTx, a planningAccess) error {
		if err := a.manageCI(); err != nil {
			return err
		}
		_, err := s.revokeCI(ctx, tx, r.Project, id, s.cfg.Clock.Now())
		return err
	})
}

func (s *Service) scheduleCI(ctx context.Context, tx *db.WriteTx, ws uuid.UUID, at time.Time) error {
	_, _, err := s.cfg.Jobs.Enqueue(ctx, tx, jobs.EnqueueParams{Kind: "ci.cleanup", WorkspaceID: &ws, RunAt: at})
	return err
}
func (s *Service) CleanupCI(ctx context.Context, ws uuid.UUID) error {
	sc, err := db.WorkspaceScope(ws, audit.Actor{Type: audit.ActorSystem, ID: "ci-cleanup"}, db.RequestInfo{})
	if err != nil {
		return err
	}
	return s.cfg.Store.Write(ctx, sc, func(ctx context.Context, tx *db.WriteTx) error {
		n, err := s.cfg.Repo.ExpireCI(ctx, tx, s.cfg.Clock.Now())
		if err != nil {
			return err
		}
		return tx.Audit(ctx, audit.Entry{Action: "ci.cleanup", TargetType: "workspace", TargetID: ws.String(), Outcome: audit.Success, Metadata: map[string]any{"count": n}})
	})
}

// CIPrincipal can only be created by verifying a credential. It carries no bearer secret.
type CIPrincipal struct {
	workspace, project, holder, id uuid.UUID
	lookup                         string
	meta                           identity.RequestMeta
}

func (c CIPrincipal) Workspace() uuid.UUID { return c.workspace }
func (c CIPrincipal) Project() uuid.UUID   { return c.project }
func (c CIPrincipal) Holder() uuid.UUID    { return c.holder }
func (c CIPrincipal) Scope() (db.Scope, error) {
	return db.WorkspaceScope(c.workspace, audit.Actor{Type: audit.ActorCI, ID: c.id.String()}, db.RequestInfo{RequestID: c.meta.RequestID, SourceIP: c.meta.IP})
}

func (s *Service) AuthenticateCI(ctx context.Context, raw secret.Value, m identity.RequestMeta) (CIPrincipal, error) {
	var c CIPrincipal
	lookup, err := crypto.LookupID(crypto.TokenCI, raw)
	if err != nil {
		return c, crypto.ErrInvalidToken
	}
	sys, err := db.SystemScope(audit.Actor{Type: audit.ActorSystem, ID: "ci-lookup"}, db.RequestInfo{})
	if err != nil {
		return c, err
	}
	err = s.cfg.Store.Read(ctx, sys, func(ctx context.Context, q db.Querier) error {
		var e error
		c.workspace, e = s.cfg.Repo.CIWorkspace(ctx, q, lookup)
		return e
	})
	if err != nil {
		return CIPrincipal{}, ciAuthError(err)
	}
	sc, err := db.WorkspaceScope(c.workspace, audit.Actor{Type: audit.ActorSystem, ID: "ci-auth"}, db.RequestInfo{})
	if err != nil {
		return CIPrincipal{}, err
	}
	err = s.cfg.Store.Read(ctx, sc, func(ctx context.Context, q db.Querier) error {
		rec, err := s.cfg.Repo.LookupCI(ctx, q, lookup)
		if err != nil {
			return ciAuthError(err)
		}
		if rec.RevokedAt != nil || !s.cfg.Clock.Now().Before(rec.ExpiresAt) || s.cfg.Tokens.Verify(crypto.TokenCI, raw, rec.Token) != nil {
			return crypto.ErrInvalidToken
		}
		c.id, c.lookup, c.project, c.holder, c.meta = rec.ID, lookup, rec.Project, rec.Holder, m
		return nil
	})
	if err != nil {
		return CIPrincipal{}, err
	}
	return c, nil
}

func ciAuthError(err error) error {
	if errors.Is(err, db.ErrNotFound) || errors.Is(err, workspace.ErrNotFound) || errors.Is(err, ErrNotFound) {
		return crypto.ErrInvalidToken
	}
	return err
}

// Serialize with project changes and recheck revocation after taking the lock.
func (s *Service) checkCI(ctx context.Context, q db.Querier, c CIPrincipal, scope string, lock bool) error {
	principal, project, err := s.project(ctx, q, workspace.Caller{UserID: c.holder}, c.project, lock)
	if err != nil {
		return ciAuthError(err)
	}
	decision := authz.Decide(principal, "credentials.manage_ci", resource(project, uuid.Nil))
	if decision != authz.Allow && decision != authz.RecentMFARequired {
		return crypto.ErrInvalidToken
	}
	if err := writable(project); err != nil {
		return err
	}
	rec, err := s.cfg.Repo.LookupCI(ctx, q, c.lookup)
	if err != nil {
		return ciAuthError(err)
	}
	now := s.cfg.Clock.Now()
	if rec.ID != c.id || rec.Project != c.project || rec.Holder != c.holder || rec.RevokedAt != nil || !now.Before(rec.ExpiresAt) || len(rec.Token.Verifier) == 0 {
		return crypto.ErrInvalidToken
	}
	if !domain.CIAllowed(rec.Scopes, scope, rec.RevokedAt, rec.ExpiresAt, now) {
		return ErrForbidden
	}
	if lock {
		return s.cfg.Repo.TouchCI(ctx, q, c.project, c.id, now)
	}
	return nil
}
