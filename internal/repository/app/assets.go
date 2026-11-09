package app

import (
	"context"
	"errors"

	"github.com/google/uuid"

	"github.com/qali-project/qali/internal/authz"
	"github.com/qali-project/qali/internal/platform/audit"
	"github.com/qali-project/qali/internal/platform/db"
	"github.com/qali-project/qali/internal/repository/domain"
	workspace "github.com/qali-project/qali/internal/workspace/app"
)

type AssetAccess struct {
	Principal authz.Principal
	Project   workspace.Project
	Case      Case
}

// AssetContext enforces the same current permissions and project lock used by
// case edits. Read access includes retained revisions of soft-deleted cases.
func (s *Service) AssetContext(ctx context.Context, q db.Querier, c workspace.Caller, project, id uuid.UUID, write bool) (AssetAccess, error) {
	p, proj, err := s.project(ctx, q, c, project, write)
	if err != nil {
		return AssetAccess{}, err
	}
	current, err := s.cfg.Repo.Case(ctx, q, project, id)
	if err != nil {
		return AssetAccess{}, missing(err)
	}
	if write {
		if err := allow(p, proj, "repository.update", current.CreatedBy); err != nil {
			return AssetAccess{}, err
		}
		if err := writable(proj); err != nil {
			return AssetAccess{}, err
		}
		if current.DeletedAt != nil {
			return AssetAccess{}, ErrNotFound
		}
	}
	return AssetAccess{Principal: p, Project: proj, Case: current}, nil
}

// AppendAssetRevision is called only inside the attachment mutation's scoped
// transaction. It rechecks authorization/version and preserves prior references.
func (s *Service) AppendAssetRevision(ctx context.Context, tx *db.WriteTx, c workspace.Caller, project, id uuid.UUID, match *int32) (Case, error) {
	access, err := s.AssetContext(ctx, tx, c, project, id, true)
	if err != nil {
		return Case{}, err
	}
	out := access.Case
	if err := domain.CheckVersion(out.Version, match); err != nil {
		return Case{}, err
	}
	source := out.Version
	out.Version++
	out.UpdatedAt = s.cfg.Clock.Now()
	if err := s.cfg.Repo.SaveCase(ctx, tx, project, out); err != nil {
		return Case{}, err
	}
	rid, err := s.cfg.NewID()
	if err != nil {
		return Case{}, err
	}
	revision, err := domain.NewRevision(rid, id, out.Version, out.Content, c.UserID, out.UpdatedAt, "update")
	if err != nil {
		return Case{}, err
	}
	if err := s.cfg.Repo.InsertRevision(ctx, tx, project, revision); err != nil {
		return Case{}, err
	}
	if s.cfg.Assets == nil {
		return Case{}, errors.New("repository: revision assets not configured")
	}
	if err := s.cfg.Assets.Copy(ctx, tx, project, id, source, out.Version); err != nil {
		return Case{}, err
	}
	err = tx.Audit(ctx, audit.Entry{Action: "test_case.attachment_revision", TargetType: "test_case", TargetID: id.String(), Outcome: audit.Success, Metadata: map[string]any{"version": out.Version}})
	return s.decorate(out, access.Principal, access.Project), err
}
