package app

import (
	"context"
	"time"

	"github.com/google/uuid"

	"github.com/qali-project/qali/internal/authz"
	identity "github.com/qali-project/qali/internal/identity/app"
	"github.com/qali-project/qali/internal/platform/audit"
	"github.com/qali-project/qali/internal/platform/db"
	"github.com/qali-project/qali/internal/platform/pagination"
	"github.com/qali-project/qali/internal/repository/domain"
	workspace "github.com/qali-project/qali/internal/workspace/app"
)

type PlanningRequest struct {
	Caller             workspace.Caller
	Workspace, Project uuid.UUID
	Meta               identity.RequestMeta
}

type planningAccess struct {
	principal authz.Principal
	project   workspace.Project
}

func (a planningAccess) require(perm authz.Permission, owner uuid.UUID) error {
	return allow(a.principal, a.project, perm, owner)
}

func (s *Service) readPlanning(ctx context.Context, r PlanningRequest, perm authz.Permission, read func(db.Querier, planningAccess) error) error {
	sc, err := scope(r.Workspace, r.Caller, r.Meta)
	if err != nil {
		return err
	}
	return s.cfg.Store.Read(ctx, sc, func(ctx context.Context, q db.Querier) error {
		principal, project, err := s.project(ctx, q, r.Caller, r.Project, false)
		if err != nil {
			return err
		}
		a := planningAccess{principal, project}
		if err := a.require(perm, uuid.Nil); err != nil {
			return err
		}
		return read(q, a)
	})
}

// Serialize planning changes with repository edits so every selected version
// belongs to the same project state throughout snapshot creation.
func (s *Service) writePlanning(ctx context.Context, r PlanningRequest, write func(*db.WriteTx, planningAccess) error) error {
	sc, err := scope(r.Workspace, r.Caller, r.Meta)
	if err != nil {
		return err
	}
	return s.cfg.Store.Write(ctx, sc, func(ctx context.Context, tx *db.WriteTx) error {
		principal, project, err := s.project(ctx, tx, r.Caller, r.Project, true)
		if err != nil {
			return err
		}
		if err := writable(project); err != nil {
			return err
		}
		return write(tx, planningAccess{principal, project})
	})
}

func (s *Service) Templates(ctx context.Context, r PlanningRequest, kind string, pr workspace.PageRequest) (Page[Template], error) {
	b := binding(r.Workspace, r.Project, r.Caller.UserID, kind, Filter{})
	after, limit, err := s.page(b, pr)
	if err != nil {
		return Page[Template]{}, err
	}
	var list Page[Template]
	err = s.readPlanning(ctx, r, "plans.read", func(q db.Querier, _ planningAccess) error {
		rows, err := s.cfg.Repo.Templates(ctx, q, r.Project, kind, after, limit+1)
		list.Items, list.NextCursor = pagination.Page(s.cursors, b, rows, limit, func(t Template) uuid.UUID { return t.ID })
		return err
	})
	return list, err
}

func (s *Service) GetTemplate(ctx context.Context, r PlanningRequest, kind string, id uuid.UUID) (Template, error) {
	var out Template
	err := s.readPlanning(ctx, r, "plans.read", func(q db.Querier, _ planningAccess) error {
		var err error
		out, err = s.cfg.Repo.Template(ctx, q, r.Project, kind, id)
		return err
	})
	return out, err
}

func (s *Service) ChangeTemplate(ctx context.Context, r PlanningRequest, kind, action string, in Template, match *int32) (Template, error) {
	var out Template
	err := s.writePlanning(ctx, r, func(tx *db.WriteTx, a planningAccess) error {
		now := s.cfg.Clock.Now()
		var deleted *time.Time
		var err error
		switch action {
		case "create":
			if err = a.require("plans.create", uuid.Nil); err != nil {
				return err
			}
			out.ID, err = s.cfg.NewID()
			if err != nil {
				return err
			}
			out.CreatedBy = r.Caller.UserID
			out.CreatedAt = now
		case "update", "delete":
			out, err = s.cfg.Repo.Template(ctx, tx, r.Project, kind, in.ID)
			if err != nil {
				return err
			}
			if err = a.require(authz.Permission("plans."+action), out.CreatedBy); err != nil {
				return err
			}
			if err = domain.CheckVersion(out.Version, match); err != nil {
				return err
			}
			if action == "delete" {
				deleted = &now
			}
		default:
			return domain.ErrInvalidInput
		}
		if deleted == nil {
			out.Name, err = domain.SuiteName(in.Name)
			if err != nil {
				return err
			}
			out.CaseIDs = []uuid.UUID{}
			if kind == "plan" {
				if _, err = s.selection(ctx, tx, a.project, in.CaseIDs, nil); err != nil {
					return err
				}
				out.CaseIDs = in.CaseIDs
			}
		}
		if action == "create" {
			out, err = s.cfg.Repo.InsertTemplate(ctx, tx, r.Project, kind, out)
		} else {
			out, err = s.cfg.Repo.SaveTemplate(ctx, tx, r.Project, out, deleted)
		}
		if err != nil {
			return err
		}
		return tx.Audit(ctx, audit.Entry{Action: kind + "." + action, TargetType: kind, TargetID: out.ID.String(), Outcome: audit.Success})
	})
	return out, err
}
