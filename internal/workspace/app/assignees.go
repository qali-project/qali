package app

import (
	"context"
	"errors"

	"github.com/google/uuid"

	"github.com/qali-project/qali/internal/authz"
	identity "github.com/qali-project/qali/internal/identity/app"
	"github.com/qali-project/qali/internal/platform/db"
	"github.com/qali-project/qali/internal/platform/pagination"
)

type AssignmentCandidate struct {
	UserID uuid.UUID
	Role   authz.Role
	Level  authz.AccessLevel
}

func canExecute(p authz.Principal, project *authz.ProjectAccess) bool {
	return authz.Decide(p, "runs.execute", authz.Resource{Project: project, Assignee: &p.UserID}) == authz.Allow
}

type RunAssignee struct {
	ID          uuid.UUID `json:"id"`
	DisplayName string    `json:"displayName"`
}

// EligibleAssignee checks the target's current project access in the caller's transaction.
func (s *Service) EligibleAssignee(ctx context.Context, q db.Querier, project, user uuid.UUID) (bool, error) {
	p, proj, err := s.ProjectContext(ctx, q, Caller{UserID: user}, project, false)
	if errors.Is(err, ErrNotFound) || errors.Is(err, ErrForbidden) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return canExecute(p, access(proj)), nil
}

// The picker exposes display names only. It never grants the member administration list.
func (s *Service) ListRunAssignees(ctx context.Context, c Caller, ws, project uuid.UUID, pr PageRequest, m identity.RequestMeta) (Page[RunAssignee], error) {
	sc, err := s.scope(ws, c.UserID, m)
	if err != nil {
		return Page[RunAssignee]{}, err
	}
	binding := "assignees|" + ws.String() + "|" + project.String() + "|" + c.UserID.String()
	after, limit, err := s.page(binding, pr)
	if err != nil {
		return Page[RunAssignee]{}, err
	}
	var ids []uuid.UUID
	var next *string
	err = s.cfg.Store.Read(ctx, sc, func(ctx context.Context, q db.Querier) error {
		p, proj, err := s.ProjectContext(ctx, q, c, project, false)
		if err != nil {
			return err
		}
		if proj.DeletedAt != nil {
			return ErrNotFound
		}
		if err := decision(authz.Decide(p, "runs.assign", authz.Resource{Project: access(proj)})); err != nil {
			return err
		}
		members, err := s.cfg.Repo.AssignmentCandidates(ctx, q, project, after, limit+1)
		if err != nil {
			return err
		}
		members, next = pagination.Page(s.cursors, binding, members, limit, func(m AssignmentCandidate) uuid.UUID { return m.UserID })
		for _, member := range members {
			candidate := authz.Principal{UserID: member.UserID, Role: member.Role, Active: true}
			if canExecute(candidate, &authz.ProjectAccess{Visibility: proj.Visibility, MemberLevel: member.Level}) {
				ids = append(ids, member.UserID)
			}
		}
		return nil
	})
	if err != nil {
		return Page[RunAssignee]{}, err
	}
	profiles, err := s.cfg.Accounts.Profiles(ctx, ids)
	if err != nil {
		return Page[RunAssignee]{}, err
	}
	items := make([]RunAssignee, 0, len(ids))
	for _, id := range ids {
		items = append(items, RunAssignee{ID: id, DisplayName: profiles[id].DisplayName})
	}
	return Page[RunAssignee]{Items: items, NextCursor: next}, nil
}
