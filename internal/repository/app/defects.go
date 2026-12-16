package app

import (
	"context"
	"time"

	"github.com/google/uuid"

	"github.com/qali-project/qali/internal/platform/audit"
	"github.com/qali-project/qali/internal/platform/db"
	"github.com/qali-project/qali/internal/repository/domain"
)

type Defect struct {
	ID        uuid.UUID `json:"id"`
	AttemptID uuid.UUID `json:"attemptId"`
	Title     string    `json:"title"`
	State     string    `json:"state"`
	Version   int32     `json:"version"`
	CreatedBy uuid.UUID `json:"createdBy"`
	CreatedAt time.Time `json:"createdAt"`
}

func (s *Service) FileDefect(ctx context.Context, r PlanningRequest, id uuid.UUID, title string) (Defect, error) {
	var d Defect
	err := s.writePlanning(ctx, r, func(tx *db.WriteTx, a planningAccess) error {
		if err := a.require("defects.create", uuid.Nil); err != nil {
			return err
		}
		attempt, err := s.cfg.Repo.AttemptTarget(ctx, tx, r.Project, id)
		if err != nil {
			return err
		}
		if _, _, err := s.executionCase(ctx, tx, a, attempt.RunID, attempt.CaseID); err != nil {
			return err
		}
		if !domain.Negative(attempt.Status) {
			return ErrState
		}
		name, err := domain.SuiteName(title)
		if err != nil {
			return err
		}
		newID, err := s.cfg.NewID()
		if err != nil {
			return err
		}
		d, err = s.cfg.Repo.SaveDefect(ctx, tx, r.Project, Defect{ID: newID, AttemptID: id, Title: name, CreatedBy: r.Caller.UserID, CreatedAt: s.cfg.Clock.Now()})
		if err != nil {
			return err
		}
		if err := s.emit(ctx, tx, r.Project, "defect.created", d.ID); err != nil {
			return err
		}
		return tx.Audit(ctx, audit.Entry{Action: "defect.create", TargetType: "defect", TargetID: d.ID.String(), Outcome: audit.Success})
	})
	return d, err
}
func (s *Service) ChangeDefect(ctx context.Context, r PlanningRequest, id uuid.UUID, state string, match *int32) (Defect, error) {
	var d Defect
	err := s.writePlanning(ctx, r, func(tx *db.WriteTx, a planningAccess) error {
		if err := a.require("defects.read", uuid.Nil); err != nil {
			return err
		}
		attempt, err := s.cfg.Repo.AttemptTarget(ctx, tx, r.Project, id)
		if err != nil {
			return err
		}
		if _, _, err := s.executionCase(ctx, tx, a, attempt.RunID, attempt.CaseID); err != nil {
			return err
		}
		d, err = s.cfg.Repo.AttemptDefect(ctx, tx, r.Project, id)
		if err != nil {
			return err
		}
		if err := a.require("defects.update", d.CreatedBy); err != nil {
			return err
		}
		if err := domain.CheckVersion(d.Version, match); err != nil {
			return err
		}
		if !domain.DefectTransition(d.State, state) {
			return ErrState
		}
		d.State = state
		d, err = s.cfg.Repo.SaveDefect(ctx, tx, r.Project, d)
		if err != nil {
			return err
		}
		if err := s.emit(ctx, tx, r.Project, "defect.updated", d.ID); err != nil {
			return err
		}
		return tx.Audit(ctx, audit.Entry{Action: "defect.transition", TargetType: "defect", TargetID: d.ID.String(), Outcome: audit.Success, Metadata: map[string]any{"state": state}})
	})
	return d, err
}
