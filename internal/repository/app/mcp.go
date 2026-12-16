package app

import (
	"context"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/qali-project/qali/internal/authz"
	identity "github.com/qali-project/qali/internal/identity/app"
	"github.com/qali-project/qali/internal/platform/audit"
	"github.com/qali-project/qali/internal/platform/crypto"
	"github.com/qali-project/qali/internal/platform/db"
	"github.com/qali-project/qali/internal/platform/pagination"
	"github.com/qali-project/qali/internal/platform/secret"
	"github.com/qali-project/qali/internal/repository/domain"
	workspace "github.com/qali-project/qali/internal/workspace/app"
)

type MCPRecord struct {
	Credential
	Project   uuid.UUID
	RevokedAt *time.Time
	Token     crypto.TokenRecord
}
type MCPItem struct {
	ID     uuid.UUID `json:"id"`
	Label  string    `json:"label"`
	State  string    `json:"state"`
	Parent uuid.UUID `json:"parentId"`
}
type MCPRepository interface {
	AddMCP(context.Context, db.Querier, MCPRecord) error
	LookupMCP(context.Context, db.Querier, string) (MCPRecord, error)
	ListMCP(context.Context, db.Querier, uuid.UUID, uuid.UUID, time.Time) ([]Credential, error)
	RevokeMCP(context.Context, db.Querier, uuid.UUID, uuid.UUID, uuid.UUID, time.Time) error
	TouchMCP(context.Context, db.Querier, uuid.UUID, uuid.UUID, time.Time) error
	MCPRows(context.Context, db.Querier, uuid.UUID, uuid.UUID, string) ([]MCPItem, error)
}

func (a planningAccess) mcpAccess() error {
	if err := a.require("mcp.connect", uuid.Nil); err != nil {
		return err
	}
	return a.require("mcp.read_tools", uuid.Nil)
}

func (s *Service) MCPCredentials(ctx context.Context, r PlanningRequest) ([]Credential, error) {
	var out []Credential
	err := s.readPlanning(ctx, r, "mcp.connect", func(q db.Querier, a planningAccess) error {
		var err error
		out, err = s.cfg.Repo.ListMCP(ctx, q, r.Project, r.Caller.UserID, s.cfg.Clock.Now())
		return err
	})
	return out, err
}

func (s *Service) IssueMCP(ctx context.Context, r PlanningRequest, name string, days int32) (Grant, error) {
	var g Grant
	err := s.writePlanning(ctx, r, func(tx *db.WriteTx, a planningAccess) error {
		if err := a.mcpAccess(); err != nil {
			return err
		}
		if !r.Caller.RecentMFA {
			return workspace.ErrRecentMFARequired
		}
		if !domain.MCPLifetime(days) || !domain.CIName(name) || strings.Contains(name, "qali_mcp_") {
			return domain.ErrInvalidInput
		}
		now := s.cfg.Clock.Now()
		active, err := s.cfg.Repo.ListMCP(ctx, tx, r.Project, r.Caller.UserID, now)
		if err != nil {
			return err
		}
		if len(active) >= 100 {
			return ErrState
		}
		id, err := s.cfg.NewID()
		if err != nil {
			return err
		}
		raw, token, err := s.cfg.Tokens.Issue(crypto.TokenMCP)
		if err != nil {
			return err
		}
		c := Credential{ID: id, Holder: r.Caller.UserID, Name: name, Scopes: []string{"mcp:read"}, CreatedAt: now, ExpiresAt: now.Add(time.Duration(days) * 24 * time.Hour)}
		if err = s.cfg.Repo.AddMCP(ctx, tx, MCPRecord{Credential: c, Project: r.Project, Token: token}); err != nil {
			return err
		}
		if err = s.scheduleCI(ctx, tx, r.Workspace, c.ExpiresAt); err != nil {
			return err
		}
		g = Grant{Credential: c, Token: raw}
		return tx.Audit(ctx, audit.Entry{Action: "mcp.issue", TargetType: "credential", TargetID: id.String(), Outcome: audit.Success})
	})
	if err != nil {
		return Grant{}, err
	}
	return g, nil
}

func (s *Service) RevokeMCP(ctx context.Context, r PlanningRequest, id uuid.UUID) error {
	sc, err := scope(r.Workspace, r.Caller, r.Meta)
	if err != nil {
		return err
	}
	return s.cfg.Store.Write(ctx, sc, func(ctx context.Context, tx *db.WriteTx) error {
		principal, project, err := s.project(ctx, tx, r.Caller, r.Project, true)
		if err != nil {
			return err
		}
		if err = allow(principal, project, "mcp.connect", uuid.Nil); err != nil {
			return err
		}
		if err = s.cfg.Repo.RevokeMCP(ctx, tx, r.Project, r.Caller.UserID, id, s.cfg.Clock.Now()); err != nil {
			return err
		}
		return tx.Audit(ctx, audit.Entry{Action: "mcp.revoke", TargetType: "credential", TargetID: id.String(), Outcome: audit.Success})
	})
}

func (s *Service) ReadMCP(ctx context.Context, raw secret.Value, m identity.RequestMeta, section, cursor string) (any, error) {
	lookup, err := crypto.LookupID(crypto.TokenMCP, raw)
	if err != nil {
		return nil, crypto.ErrInvalidToken
	}
	sys, err := db.SystemScope(audit.Actor{Type: audit.ActorSystem, ID: "mcp-lookup"}, db.RequestInfo{})
	if err != nil {
		return nil, err
	}
	var ws uuid.UUID
	err = s.cfg.Store.Read(ctx, sys, func(ctx context.Context, q db.Querier) error {
		var e error
		ws, e = s.cfg.Repo.CIWorkspace(ctx, q, lookup)
		return e
	})
	if err != nil {
		return nil, ciAuthError(err)
	}
	var c MCPRecord
	auth, err := db.WorkspaceScope(ws, audit.Actor{Type: audit.ActorSystem, ID: "mcp-auth"}, db.RequestInfo{})
	if err != nil {
		return nil, err
	}
	err = s.cfg.Store.Read(ctx, auth, func(ctx context.Context, q db.Querier) error {
		var e error
		c, e = s.cfg.Repo.LookupMCP(ctx, q, lookup)
		return e
	})
	if err != nil || c.RevokedAt != nil || !s.cfg.Clock.Now().Before(c.ExpiresAt) || s.cfg.Tokens.Verify(crypto.TokenMCP, raw, c.Token) != nil {
		return nil, crypto.ErrInvalidToken
	}
	sc, err := db.WorkspaceScope(ws, audit.Actor{Type: audit.ActorMCP, ID: c.ID.String()}, db.RequestInfo{RequestID: m.RequestID, SourceIP: m.IP})
	if err != nil {
		return nil, err
	}
	var out any
	err = s.cfg.Store.Write(ctx, sc, func(ctx context.Context, tx *db.WriteTx) error {
		caller := workspace.Caller{UserID: c.Holder}
		principal, p, e := s.project(ctx, tx, caller, c.Project, false)
		if e != nil {
			return ciAuthError(e)
		}
		a := planningAccess{principal, p}
		if a.mcpAccess() != nil || len(c.Scopes) != 1 || c.Scopes[0] != "mcp:read" || p.ArchivedAt != nil {
			return ErrForbidden
		}
		if e = s.cfg.Repo.TouchMCP(ctx, tx, p.ID, c.ID, s.cfg.Clock.Now()); e != nil {
			return ciAuthError(e)
		}
		if section != "" {
			if !domain.MCPRead(section) {
				return domain.ErrInvalidInput
			}
			out, e = s.mcpPage(ctx, tx, a, PlanningRequest{Workspace: ws, Project: p.ID, Caller: caller}, section, cursor, c.ID)
			if e != nil {
				return e
			}
		}
		return tx.Audit(ctx, audit.Entry{Action: "mcp.read", TargetType: "project", TargetID: p.ID.String(), Outcome: audit.Success, Metadata: map[string]any{"section": section}})
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

func (s *Service) mcpPage(ctx context.Context, q db.Querier, a planningAccess, r PlanningRequest, section, cursor string, id uuid.UUID) (any, error) {
	perms := map[string]authz.Permission{"project": "projects.read", "cases": "repository.read", "runs": "runs.read", "results": "results.read", "reports": "reports.read", "defects": "defects.read"}
	if e := a.require(perms[section], uuid.Nil); e != nil {
		return nil, e
	}
	if section == "project" {
		if cursor != "" {
			return nil, pagination.ErrInvalidCursor
		}
		return map[string]any{"id": r.Project, "name": a.project.Name, "code": a.project.Code}, nil
	}
	if section == "reports" {
		var page Page[RunReport]
		limit := 10
		r.Caller.UserID = id // Bind this cursor to the verified token, never to a browser session.
		err := s.reportPage(ctx, q, a, r, "", "", workspace.PageRequest{Limit: &limit, Cursor: cursor}, &page)
		return page, err
	}
	if section == "results" || section == "defects" {
		for _, perm := range []authz.Permission{"runs.read", "results.read"} {
			if e := a.require(perm, uuid.Nil); e != nil {
				return nil, e
			}
		}
	}
	b := binding(r.Workspace, r.Project, id, "mcp|"+section, Filter{})
	after, e := s.cursors.Decode(b, cursor)
	if e != nil {
		return nil, e
	}
	rows, e := s.cfg.Repo.MCPRows(ctx, q, r.Project, after, section)
	if e != nil {
		return nil, e
	}
	items, next := pagination.Page(s.cursors, b, rows, 10, func(v MCPItem) uuid.UUID { return v.ID })
	return Page[MCPItem]{Items: items, NextCursor: next}, nil
}
