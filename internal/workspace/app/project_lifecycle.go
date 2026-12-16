package app

import (
	"context"
	"errors"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/qali-project/qali/internal/authz"
	identity "github.com/qali-project/qali/internal/identity/app"
	"github.com/qali-project/qali/internal/platform/audit"
	"github.com/qali-project/qali/internal/platform/db"
	"github.com/qali-project/qali/internal/workspace/domain"
)

var ErrProjectState = errors.New("workspace: invalid project state")

type ProjectEdit struct {
	NewProject
	Description string
}

// ChangeProject serializes project lifecycle and repository writes with the
// same row lock. A soft-deleted project may only be restored.
func (s *Service) ChangeProject(ctx context.Context, c Caller, ws, id uuid.UUID, action string, edit ProjectEdit, match *int32, m identity.RequestMeta) (ProjectView, error) {
	permission := authz.Permission("projects." + action)
	switch action {
	case "update":
		name, err := domain.CleanProjectName(edit.Name)
		if err != nil {
			return ProjectView{}, err
		}
		edit.Name = name
		if !domain.ValidProjectCode(edit.Code) || !domain.ValidVisibility(edit.Visibility) || !utf8.ValidString(edit.Description) || utf8.RuneCountInString(edit.Description) > 10000 || strings.ContainsRune(edit.Description, 0) {
			return ProjectView{}, domain.ErrInvalidInput
		}
	case "archive", "unarchive":
		permission = "projects.archive"
	case "delete", "restore":
	default:
		return ProjectView{}, domain.ErrInvalidInput
	}
	sc, err := s.scope(ws, c.UserID, m)
	if err != nil {
		return ProjectView{}, err
	}
	var out ProjectView
	err = s.cfg.Store.Write(ctx, sc, func(ctx context.Context, tx *db.WriteTx) error {
		p, project, err := s.ProjectContext(ctx, tx, c, id, true)
		if err != nil {
			return err
		}
		if err := decision(authz.Decide(p, permission, authz.Resource{Project: access(project)})); err != nil {
			return err
		}
		if project.DeletedAt != nil && action != "restore" {
			return ErrNotFound
		}
		if match == nil {
			return ErrIfMatchRequired
		}
		if *match != project.Version {
			return ErrVersionMismatch
		}
		now := s.now()
		switch action {
		case "update":
			project.Code = edit.Code
			project.Name = edit.Name
			project.Description = edit.Description
			project.Visibility = edit.Visibility
		case "archive":
			if project.ArchivedAt != nil {
				return ErrProjectState
			}
			project.ArchivedAt = &now
		case "unarchive":
			if project.ArchivedAt == nil {
				return ErrProjectState
			}
			project.ArchivedAt = nil
		case "delete":
			project.DeletedAt = &now
		case "restore":
			if project.DeletedAt == nil {
				return ErrProjectState
			}
			project.DeletedAt = nil
		}
		if err := s.cfg.Repo.SaveProject(ctx, tx, project, now); err != nil {
			if errors.Is(err, db.ErrConflict) {
				return ErrProjectCodeTaken
			}
			return err
		}
		project.Version++
		out = ProjectView{Project: project, Permissions: held(p, authz.ProjectScope, access(project))}
		return tx.Audit(ctx, audit.Entry{Action: "project." + action, TargetType: "project", TargetID: id.String(), Outcome: audit.Success})
	})
	return out, err
}
