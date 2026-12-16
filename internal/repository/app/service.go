package app

import (
	"context"
	"encoding/json"
	"errors"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/qali-project/qali/internal/authz"
	identity "github.com/qali-project/qali/internal/identity/app"
	"github.com/qali-project/qali/internal/platform/audit"
	"github.com/qali-project/qali/internal/platform/clock"
	"github.com/qali-project/qali/internal/platform/crypto"
	"github.com/qali-project/qali/internal/platform/db"
	"github.com/qali-project/qali/internal/platform/jobs"
	"github.com/qali-project/qali/internal/platform/pagination"
	"github.com/qali-project/qali/internal/repository/domain"
	workspace "github.com/qali-project/qali/internal/workspace/app"
)

type Config struct {
	Keys     *crypto.Keyring
	Provider Provider
	Jobs     *jobs.Queue
	Store    *db.Store
	Repo     Repository
	Projects Projects
	Tokens   *crypto.Tokens
	Clock    clock.Clock
	NewID    func() (uuid.UUID, error)
	Assets   RevisionAssets
}
type Service struct {
	cfg     Config
	cursors pagination.Codec
}

func New(c Config) *Service { return &Service{cfg: c, cursors: pagination.NewCodec(c.Tokens.Digest)} }

func scope(ws uuid.UUID, c workspace.Caller, m identity.RequestMeta) (db.Scope, error) {
	if ws == uuid.Nil || c.UserID == uuid.Nil {
		return db.Scope{}, ErrNotFound
	}
	return db.WorkspaceScope(ws, audit.Actor{Type: audit.ActorUser, ID: c.UserID.String()}, db.RequestInfo{RequestID: m.RequestID, SourceIP: m.IP})
}
func missing(err error) error {
	if errors.Is(err, db.ErrNotFound) {
		return ErrNotFound
	}
	return err
}
func resource(p workspace.Project, creator uuid.UUID) authz.Resource {
	return authz.Resource{Project: &authz.ProjectAccess{Visibility: p.Visibility, MemberLevel: p.MemberLevel}, CreatedBy: creator}
}
func allow(p authz.Principal, project workspace.Project, perm authz.Permission, creator uuid.UUID) error {
	switch authz.Decide(p, perm, resource(project, creator)) {
	case authz.Allow:
		return nil
	case authz.NotFound:
		return ErrNotFound
	default:
		return ErrForbidden
	}
}
func (s *Service) project(ctx context.Context, q db.Querier, c workspace.Caller, id uuid.UUID, write bool) (authz.Principal, workspace.Project, error) {
	p, project, err := s.cfg.Projects.ProjectContext(ctx, q, c, id, write)
	if err != nil {
		return p, project, err
	}
	if project.DeletedAt != nil {
		return p, project, ErrNotFound
	}
	if err := allow(p, project, "repository.read", uuid.Nil); err != nil {
		return p, project, err
	}
	return p, project, nil
}
func writable(p workspace.Project) error {
	if p.ArchivedAt != nil {
		return domain.ErrArchived
	}
	return nil
}
func (s *Service) page(binding string, pr workspace.PageRequest) (uuid.UUID, int, error) {
	l, e := pagination.Limit(pr.Limit)
	if e != nil {
		return uuid.Nil, 0, e
	}
	after, e := s.cursors.Decode(binding, pr.Cursor)
	return after, l, e
}

// Include position in the signed binding so the cursor survives removal
// of the previous row and cannot be moved to another position.
func (s *Service) positionPage(binding string, pr workspace.PageRequest) (PositionKey, int, error) {
	limit, err := pagination.Limit(pr.Limit)
	if err != nil || pr.Cursor == "" {
		return PositionKey{}, limit, err
	}
	raw, token, ok := strings.Cut(pr.Cursor, ".")
	position, err := strconv.ParseInt(raw, 10, 32)
	if !ok || token == "" || err != nil || position < 0 {
		return PositionKey{}, 0, pagination.ErrInvalidCursor
	}
	id, err := s.cursors.Decode(binding+"|"+raw, token)
	return PositionKey{int32(position), id}, limit, err
}

func positionRows[T any](codec pagination.Codec, binding string, rows []T, limit int, key func(T) PositionKey) ([]T, *string) {
	if len(rows) <= limit {
		return rows, nil
	}
	last := key(rows[limit-1])
	pos := strconv.FormatInt(int64(last.Position), 10)
	cursor := pos + "." + codec.Encode(binding+"|"+pos, last.ID)
	return rows[:limit], &cursor
}

func binding(ws, p, user uuid.UUID, kind string, f Filter) string {
	raw, _ := json.Marshal(f)
	return ws.String() + "|" + p.String() + "|" + user.String() + "|" + kind + "|" + string(raw)
}
func (s *Service) decorate(c Case, p authz.Principal, project workspace.Project) Case {
	c.DisplayID = project.Code + "-" + strconv.FormatInt(c.Number, 10)
	c.Permissions = []string{}
	if project.ArchivedAt == nil {
		for _, perm := range []authz.Permission{"repository.update", "repository.delete", "repository.restore"} {
			if allow(p, project, perm, c.CreatedBy) == nil {
				c.Permissions = append(c.Permissions, string(perm))
			}
		}
	}
	return c
}

func suitePermissions(suite Suite, p authz.Principal, project workspace.Project) Suite {
	suite.Permissions = []string{}
	if project.ArchivedAt == nil {
		for _, perm := range []authz.Permission{"repository.update", "repository.delete", "repository.restore"} {
			if allow(p, project, perm, suite.CreatedBy) == nil {
				suite.Permissions = append(suite.Permissions, string(perm))
			}
		}
	}
	return suite
}

// parentChain checks every ancestor within the locked project's tree. This also
// rejects restoring/moving an asset underneath a deleted suite.
func (s *Service) parentChain(ctx context.Context, q db.Querier, p, id uuid.UUID, parent *uuid.UUID, height int32) error {
	ancestors := []uuid.UUID{}
	for parent != nil {
		ancestors = append(ancestors, *parent)
		if err := domain.CheckPlacement(id, ancestors, height); err != nil {
			return err
		}
		suite, err := s.cfg.Repo.Suite(ctx, q, p, *parent)
		if err != nil {
			return missing(err)
		}
		if suite.DeletedAt != nil {
			return ErrState
		}
		parent = suite.ParentID
	}
	return nil
}

func (s *Service) ListSuites(ctx context.Context, c workspace.Caller, ws, p uuid.UUID, deleted bool, pr workspace.PageRequest, m identity.RequestMeta) (Page[Suite], error) {
	sc, e := scope(ws, c, m)
	if e != nil {
		return Page[Suite]{}, e
	}
	b := binding(ws, p, c.UserID, "suites", Filter{Deleted: deleted})
	after, l, e := s.positionPage(b, pr)
	if e != nil {
		return Page[Suite]{}, e
	}
	var rows []Suite
	e = s.cfg.Store.Read(ctx, sc, func(ctx context.Context, q db.Querier) error {
		principal, project, err := s.project(ctx, q, c, p, false)
		if err != nil {
			return err
		}
		rows, err = s.cfg.Repo.Suites(ctx, q, p, deleted, after, l+1)
		if err == nil {
			for i := range rows {
				rows[i] = suitePermissions(rows[i], principal, project)
			}
		}
		return err
	})
	rows, next := positionRows(s.cursors, b, rows, l, func(r Suite) PositionKey { return PositionKey{r.Position, r.ID} })
	return Page[Suite]{Items: rows, NextCursor: next}, e
}
func (s *Service) GetSuite(ctx context.Context, c workspace.Caller, ws, p, id uuid.UUID, m identity.RequestMeta) (Suite, error) {
	sc, e := scope(ws, c, m)
	if e != nil {
		return Suite{}, e
	}
	var out Suite
	e = s.cfg.Store.Read(ctx, sc, func(ctx context.Context, q db.Querier) error {
		principal, project, err := s.project(ctx, q, c, p, false)
		if err != nil {
			return err
		}
		out, err = s.cfg.Repo.Suite(ctx, q, p, id)
		if err != nil {
			return missing(err)
		}
		if out.DeletedAt != nil {
			return ErrNotFound
		}
		out = suitePermissions(out, principal, project)
		return nil
	})
	return out, e
}
func (s *Service) ChangeSuite(ctx context.Context, c workspace.Caller, ws, p, id uuid.UUID, action string, in SuiteInput, match *int32, m identity.RequestMeta) (Suite, error) {
	if action == "create" || action == "update" {
		name, e := domain.SuiteName(in.Name)
		if e != nil {
			return Suite{}, e
		}
		in.Name = name
		if in.Position < 0 {
			return Suite{}, domain.ErrInvalidInput
		}
	}
	if action != "create" && action != "update" && action != "delete" && action != "restore" {
		return Suite{}, domain.ErrInvalidInput
	}
	sc, e := scope(ws, c, m)
	if e != nil {
		return Suite{}, e
	}
	var out Suite
	e = s.cfg.Store.Write(ctx, sc, func(ctx context.Context, tx *db.WriteTx) error {
		principal, project, err := s.project(ctx, tx, c, p, true)
		if err != nil {
			return err
		}
		now := s.cfg.Clock.Now()
		if action == "create" {
			id, err = s.cfg.NewID()
			if err != nil {
				return err
			}
			out = Suite{ID: id, CreatedBy: c.UserID, Version: 1, CreatedAt: now}
		}
		if action != "create" {
			out, err = s.cfg.Repo.Suite(ctx, tx, p, id)
			if err != nil {
				return missing(err)
			}
		}
		if err := allow(principal, project, authz.Permission("repository."+action), out.CreatedBy); err != nil {
			return err
		}
		if err := writable(project); err != nil {
			return err
		}
		if action != "create" {
			if out.DeletedAt != nil && action != "restore" {
				return ErrNotFound
			}
			if err := domain.CheckVersion(out.Version, match); err != nil {
				return err
			}
			out.Version++
		}
		out.UpdatedAt = now
		switch action {
		case "create", "update":
			height := int32(1)
			if action == "update" {
				height, err = s.cfg.Repo.SuiteHeight(ctx, tx, p, id)
				if err != nil {
					return err
				}
			}
			if err := s.parentChain(ctx, tx, p, id, in.ParentID, height); err != nil {
				return err
			}
			out.ParentID = in.ParentID
			out.Name = in.Name
			out.Position = in.Position
		case "delete":
			occupied, err := s.cfg.Repo.SuiteNotEmpty(ctx, tx, p, id)
			if err != nil {
				return err
			}
			if occupied {
				return domain.ErrNotEmpty
			}
			out.DeletedAt = &now
		case "restore":
			if out.DeletedAt == nil {
				return ErrState
			}
			if err := s.parentChain(ctx, tx, p, id, out.ParentID, 1); err != nil {
				return err
			}
			out.DeletedAt = nil
		}
		if action == "create" {
			err = s.cfg.Repo.InsertSuite(ctx, tx, p, out)
		} else {
			err = s.cfg.Repo.SaveSuite(ctx, tx, p, out)
		}
		if err != nil {
			return err
		}
		out = suitePermissions(out, principal, project)
		return tx.Audit(ctx, audit.Entry{Action: "suite." + action, TargetType: "suite", TargetID: id.String(), Outcome: audit.Success})
	})
	return out, e
}

func validFilter(f Filter) bool {
	return utf8.ValidString(f.Search) && utf8.ValidString(f.Tag) && utf8.RuneCountInString(f.Search) <= 200 && utf8.RuneCountInString(f.Tag) <= 50 && !strings.ContainsRune(f.Search+f.Tag, 0) && (f.Status == "" || f.Status == "draft" || f.Status == "ready" || f.Status == "deprecated")
}
func (s *Service) ListCases(ctx context.Context, c workspace.Caller, ws, p uuid.UUID, f Filter, pr workspace.PageRequest, m identity.RequestMeta) (Page[Case], error) {
	f.Tag = strings.ToLower(strings.TrimSpace(f.Tag))
	if !validFilter(f) {
		return Page[Case]{}, domain.ErrInvalidInput
	}
	sc, e := scope(ws, c, m)
	if e != nil {
		return Page[Case]{}, e
	}
	b := binding(ws, p, c.UserID, "cases", f)
	after, l, e := s.positionPage(b, pr)
	if e != nil {
		return Page[Case]{}, e
	}
	var rows []Case
	e = s.cfg.Store.Read(ctx, sc, func(ctx context.Context, q db.Querier) error {
		principal, project, err := s.project(ctx, q, c, p, false)
		if err != nil {
			return err
		}
		rows, err = s.cfg.Repo.Cases(ctx, q, p, f, after, l+1)
		if err != nil {
			return err
		}
		for i := range rows {
			rows[i] = s.decorate(rows[i], principal, project)
		}
		return nil
	})
	rows, next := positionRows(s.cursors, b, rows, l, func(r Case) PositionKey { return PositionKey{r.Position, r.ID} })
	return Page[Case]{Items: rows, NextCursor: next}, e
}
func (s *Service) GetCase(ctx context.Context, c workspace.Caller, ws, p, id uuid.UUID, m identity.RequestMeta) (Case, error) {
	sc, e := scope(ws, c, m)
	if e != nil {
		return Case{}, e
	}
	var out Case
	e = s.cfg.Store.Read(ctx, sc, func(ctx context.Context, q db.Querier) error {
		principal, project, err := s.project(ctx, q, c, p, false)
		if err != nil {
			return err
		}
		out, err = s.cfg.Repo.Case(ctx, q, p, id)
		if err != nil {
			return missing(err)
		}
		if out.DeletedAt != nil {
			return ErrNotFound
		}
		out = s.decorate(out, principal, project)
		return nil
	})
	return out, e
}

func (s *Service) ChangeCase(ctx context.Context, c workspace.Caller, ws, p, id uuid.UUID, action string, in CaseInput, revisionID uuid.UUID, match *int32, m identity.RequestMeta) (Case, error) {
	if action != "create" && action != "update" && action != "delete" && action != "restore" && action != "revision_restore" {
		return Case{}, domain.ErrInvalidInput
	}
	if action == "create" || action == "update" {
		normal, e := in.Content.Normalize()
		if e != nil {
			return Case{}, e
		}
		in.Content = normal
		if in.Position < 0 {
			return Case{}, domain.ErrInvalidInput
		}
	}
	sc, e := scope(ws, c, m)
	if e != nil {
		return Case{}, e
	}
	var out Case
	e = s.cfg.Store.Write(ctx, sc, func(ctx context.Context, tx *db.WriteTx) error {
		principal, project, err := s.project(ctx, tx, c, p, true)
		if err != nil {
			return err
		}
		now := s.cfg.Clock.Now()
		if action == "create" {
			id, err = s.cfg.NewID()
			if err != nil {
				return err
			}
			out = Case{ID: id, CreatedBy: c.UserID, CreatedAt: now, Version: 1}
		}
		sourceVersion := int32(0)
		if action != "create" {
			out, err = s.cfg.Repo.Case(ctx, tx, p, id)
			if err != nil {
				return missing(err)
			}
			sourceVersion = out.Version
		}
		permission := authz.Permission("repository." + action)
		if action == "revision_restore" {
			permission = "repository.restore"
		}
		if err := allow(principal, project, permission, out.CreatedBy); err != nil {
			return err
		}
		if err := writable(project); err != nil {
			return err
		}
		if action != "create" {
			if out.DeletedAt != nil && action != "restore" {
				return ErrNotFound
			}
			if err := domain.CheckVersion(out.Version, match); err != nil {
				return err
			}
			out.Version++
		}
		out.UpdatedAt = now
		switch action {
		case "create", "update":
			out.SuiteID = in.SuiteID
			out.Position = in.Position
			out.Content = in.Content
		case "delete":
			out.DeletedAt = &now
		case "restore":
			if out.DeletedAt == nil {
				return ErrState
			}
			out.DeletedAt = nil
		case "revision_restore":
			revision, err := s.cfg.Repo.Revision(ctx, tx, p, id, revisionID)
			if err != nil {
				return missing(err)
			}
			out.Content = revision.Content
			sourceVersion = revision.Version
		}
		if action != "delete" {
			if err := s.parentChain(ctx, tx, p, uuid.Nil, out.SuiteID, 0); err != nil {
				return err
			}
		}
		if action == "create" {
			out.Number, err = s.cfg.Repo.NextNumber(ctx, tx, p)
			if err != nil {
				return err
			}
			err = s.cfg.Repo.InsertCase(ctx, tx, p, out)
		} else {
			err = s.cfg.Repo.SaveCase(ctx, tx, p, out)
		}
		if err != nil {
			return err
		}
		revisionID, err := s.cfg.NewID()
		if err != nil {
			return err
		}
		revision, err := domain.NewRevision(revisionID, id, out.Version, out.Content, c.UserID, now, action)
		if err != nil {
			return err
		}
		if err := s.cfg.Repo.InsertRevision(ctx, tx, p, revision); err != nil {
			return err
		}
		if sourceVersion > 0 {
			if s.cfg.Assets == nil {
				return errors.New("repository: revision assets not configured")
			}
			if err := s.cfg.Assets.Copy(ctx, tx, p, id, sourceVersion, out.Version); err != nil {
				return err
			}
		}
		out = s.decorate(out, principal, project)
		return tx.Audit(ctx, audit.Entry{Action: "test_case." + action, TargetType: "test_case", TargetID: id.String(), Outcome: audit.Success, Metadata: map[string]any{"version": out.Version}})
	})
	return out, e
}

func (s *Service) Revisions(ctx context.Context, c workspace.Caller, ws, p, id uuid.UUID, pr workspace.PageRequest, m identity.RequestMeta) (Page[domain.Revision], error) {
	sc, e := scope(ws, c, m)
	if e != nil {
		return Page[domain.Revision]{}, e
	}
	b := binding(ws, p, c.UserID, "revisions/"+id.String(), Filter{})
	after, l, e := s.page(b, pr)
	if e != nil {
		return Page[domain.Revision]{}, e
	}
	var rows []domain.Revision
	e = s.cfg.Store.Read(ctx, sc, func(ctx context.Context, q db.Querier) error {
		if _, _, err := s.project(ctx, q, c, p, false); err != nil {
			return err
		}
		if _, err := s.cfg.Repo.Case(ctx, q, p, id); err != nil {
			return missing(err)
		}
		var err error
		rows, err = s.cfg.Repo.Revisions(ctx, q, p, id, after, l+1)
		return err
	})
	rows, next := pagination.Page(s.cursors, b, rows, l, func(r domain.Revision) uuid.UUID { return r.ID })
	return Page[domain.Revision]{Items: rows, NextCursor: next}, e
}
