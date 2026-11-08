package app

import (
	"context"

	"github.com/google/uuid"

	"github.com/qali-project/qali/internal/authz"
	"github.com/qali-project/qali/internal/platform/db"
)

// ProjectContext resolves current membership and project visibility inside the
// caller's transaction. Writers lock the project before accessing its assets.
// Consumers must additionally authorize their operation against the asset owner.
func (s *Service) ProjectContext(ctx context.Context, q db.Querier, c Caller, id uuid.UUID, lock bool) (authz.Principal, Project, error) {
	p, err := s.principal(ctx, q, c)
	if err != nil {
		return p, Project{}, err
	}
	if !p.Active {
		return p, Project{}, ErrNotFound
	}
	var project Project
	if lock {
		project, err = s.cfg.Repo.ProjectForUpdate(ctx, q, id, c.UserID)
	} else {
		project, err = s.cfg.Repo.Project(ctx, q, id, c.UserID)
	}
	if err != nil {
		return p, Project{}, notFound(err)
	}
	if err := decision(authz.Decide(p, "projects.read", authz.Resource{Project: access(project)})); err != nil {
		return p, Project{}, err
	}
	return p, project, nil
}
