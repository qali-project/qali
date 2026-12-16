package app

import (
	"context"
	"strconv"
	"time"

	"github.com/google/uuid"

	"github.com/qali-project/qali/internal/authz"
	"github.com/qali-project/qali/internal/platform/audit"
	"github.com/qali-project/qali/internal/platform/db"
	"github.com/qali-project/qali/internal/platform/pagination"
	"github.com/qali-project/qali/internal/repository/domain"
	workspace "github.com/qali-project/qali/internal/workspace/app"
)

func (s *Service) ListRunAssignees(ctx context.Context, r PlanningRequest, pr workspace.PageRequest) (Page[workspace.RunAssignee], error) {
	result, err := s.cfg.Projects.ListRunAssignees(ctx, r.Caller, r.Workspace, r.Project, pr, r.Meta)
	return Page[workspace.RunAssignee]{Items: result.Items, NextCursor: result.NextCursor}, err
}

func (s *Service) selection(ctx context.Context, q db.Querier, project workspace.Project, ids []uuid.UUID, user *uuid.UUID) ([]RunCase, error) {
	if err := domain.ValidateSelection(ids); err != nil {
		return nil, err
	}
	current, err := s.cfg.Repo.CurrentSelection(ctx, q, project.ID, ids)
	if err != nil {
		return nil, err
	}
	rows := make([]RunCase, 0, len(ids))
	for _, id := range ids {
		c := current[id]
		if domain.ValidateSnapshot(c.ID, c.Version, c.DeletedAt != nil) != nil {
			return nil, ErrNotFound
		}
		rows = append(rows, RunCase{CaseID: id, Version: c.Version, DisplayID: project.Code + "-" + strconv.FormatInt(c.Number, 10), AssigneeID: user})
	}
	return rows, nil
}

func (s *Service) Runs(ctx context.Context, r PlanningRequest, pr workspace.PageRequest) (Page[Run], error) {
	b := binding(r.Workspace, r.Project, r.Caller.UserID, "runs", Filter{})
	after, limit, err := s.page(b, pr)
	if err != nil {
		return Page[Run]{}, err
	}
	var list Page[Run]
	err = s.readPlanning(ctx, r, "runs.read", func(q db.Querier, _ planningAccess) error {
		rows, err := s.cfg.Repo.Runs(ctx, q, r.Project, after, limit+1)
		list.Items, list.NextCursor = pagination.Page(s.cursors, b, rows, limit, func(run Run) uuid.UUID { return run.ID })
		return err
	})
	return list, err
}

func (s *Service) GetRun(ctx context.Context, r PlanningRequest, id uuid.UUID) (RunDetail, error) {
	var out RunDetail
	err := s.readPlanning(ctx, r, "runs.read", func(q db.Querier, a planningAccess) error {
		var err error
		out, err = s.cfg.Repo.Run(ctx, q, r.Project, id)
		if err == nil {
			a.decorateRun(&out)
		}
		return err
	})
	return out, err
}

func (s *Service) checkAssignment(ctx context.Context, q db.Querier, a planningAccess, state string, user *uuid.UUID) error {
	if err := a.require("runs.assign", uuid.Nil); err != nil {
		return err
	}
	if !domain.CanAssign(state, nil, false) {
		return ErrState
	}
	if user == nil {
		return nil
	}
	eligible, err := s.cfg.Projects.EligibleAssignee(ctx, q, a.project.ID, *user)
	if err != nil {
		return err
	}
	if !domain.CanAssign(state, user, eligible) {
		return domain.ErrInvalidInput
	}
	return nil
}

func (s *Service) CreateRun(ctx context.Context, r PlanningRequest, in RunInput) (RunDetail, error) {
	var out RunDetail
	err := s.writePlanning(ctx, r, func(tx *db.WriteTx, a planningAccess) error {
		if err := a.require("runs.create", uuid.Nil); err != nil {
			return err
		}
		name, err := domain.SuiteName(in.Name)
		if err != nil {
			return err
		}
		state, err := domain.InitialRunState(in.Mode, in.PlanID, in.EnvironmentID, in.CaseIDs)
		if err != nil {
			return err
		}
		if in.AssigneeID != nil {
			if err := s.checkAssignment(ctx, tx, a, state, in.AssigneeID); err != nil {
				return err
			}
		}
		if in.PlanID != nil || in.EnvironmentID != nil {
			if err := a.require("plans.read", uuid.Nil); err != nil {
				return err
			}
		}
		if in.PlanID != nil {
			plan, err := s.cfg.Repo.Template(ctx, tx, r.Project, "plan", *in.PlanID)
			if err != nil {
				return err
			}
			in.CaseIDs = plan.CaseIDs
		}
		run := Run{Name: name, Mode: in.Mode, State: state, PlanID: in.PlanID, EnvironmentID: in.EnvironmentID, CreatedBy: r.Caller.UserID, CreatedAt: s.cfg.Clock.Now(), Version: 1}
		if in.EnvironmentID != nil {
			env, err := s.cfg.Repo.Template(ctx, tx, r.Project, "environment", *in.EnvironmentID)
			if err != nil {
				return err
			}
			run.EnvironmentName = env.Name
		}
		cases, err := s.selection(ctx, tx, a.project, in.CaseIDs, in.AssigneeID)
		if err != nil {
			return err
		}
		run.ID, err = s.cfg.NewID()
		if err != nil {
			return err
		}
		if err = s.cfg.Repo.InsertRun(ctx, tx, r.Project, run, cases); err != nil {
			return err
		}
		out, err = s.cfg.Repo.Run(ctx, tx, r.Project, run.ID)
		if err != nil {
			return err
		}
		a.decorateRun(&out)
		return tx.Audit(ctx, audit.Entry{Action: "run.create", TargetType: "run", TargetID: run.ID.String(), Outcome: audit.Success, Metadata: map[string]any{"count": len(cases)}})
	})
	return out, err
}

func (a planningAccess) transition(run RunDetail, to string) error {
	if !domain.CanTransition(run.State, to) {
		return ErrState
	}
	if to == "completed" || to == "aborted" {
		return a.require("runs.complete", run.CreatedBy)
	}
	for _, item := range run.Cases {
		res := resource(a.project, run.CreatedBy)
		res.Assignee = item.AssigneeID
		if authz.Decide(a.principal, "runs.execute", res) != authz.Allow {
			return ErrForbidden
		}
	}
	return nil
}

func (a planningAccess) actions(run RunDetail) []string {
	actions := []string{}
	if a.project.ArchivedAt != nil {
		return actions
	}
	for _, to := range []string{"active", "paused", "completed", "aborted"} {
		if a.transition(run, to) == nil {
			actions = append(actions, to)
		}
	}
	if domain.CanAssign(run.State, nil, false) && a.require("runs.assign", run.CreatedBy) == nil {
		actions = append(actions, "assign")
	}
	if a.require("runs.delete", run.CreatedBy) == nil {
		actions = append(actions, "delete")
	}
	return actions
}

func (s *Service) ChangeRun(ctx context.Context, r PlanningRequest, id uuid.UUID, in RunChange, match *int32) (RunDetail, error) {
	var out RunDetail
	err := s.writePlanning(ctx, r, func(tx *db.WriteTx, a planningAccess) error {
		if err := a.require("runs.read", uuid.Nil); err != nil {
			return err
		}
		run, err := s.cfg.Repo.Run(ctx, tx, r.Project, id)
		if err != nil {
			return err
		}
		if err := domain.CheckVersion(run.Version, match); err != nil {
			return err
		}
		var deleted *time.Time
		metadata := map[string]any{"version": run.Version + 1}
		switch in.Action {
		case "delete":
			if err := a.require("runs.delete", run.CreatedBy); err != nil {
				return err
			}
			now := s.cfg.Clock.Now()
			deleted = &now
		case "transition":
			if err := a.transition(run, in.State); err != nil {
				return err
			}
			run.State = in.State
			if run.State == "completed" {
				now := s.cfg.Clock.Now()
				run.CompletedAt = &now
			}
			metadata["state"] = run.State
		case "assign":
			if err := s.checkAssignment(ctx, tx, a, run.State, in.AssigneeID); err != nil {
				return err
			}
			if err := s.cfg.Repo.AssignRunCase(ctx, tx, r.Project, id, in.CaseID, in.AssigneeID); err != nil {
				return err
			}
			metadata["case_id"] = in.CaseID.String()
		default:
			return domain.ErrInvalidInput
		}
		if err := s.cfg.Repo.SaveRun(ctx, tx, r.Project, run.Run, deleted); err != nil {
			return err
		}
		if deleted == nil {
			out, err = s.cfg.Repo.Run(ctx, tx, r.Project, id)
			if err != nil {
				return err
			}
			a.decorateRun(&out)
		}
		if in.Action == "transition" && in.State == "completed" {
			if err := s.emit(ctx, tx, r.Project, "run.completed", id); err != nil {
				return err
			}
		}
		return tx.Audit(ctx, audit.Entry{Action: "run." + in.Action, TargetType: "run", TargetID: id.String(), Outcome: audit.Success, Metadata: metadata})
	})
	return out, err
}
