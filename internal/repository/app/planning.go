package app

import (
	"context"
	"time"

	"github.com/google/uuid"

	"github.com/qali-project/qali/internal/platform/db"
	"github.com/qali-project/qali/internal/repository/domain"
)

type Template struct {
	ID        uuid.UUID   `json:"id"`
	Name      string      `json:"name"`
	CaseIDs   []uuid.UUID `json:"caseIds"`
	CreatedBy uuid.UUID   `json:"createdBy"`
	CreatedAt time.Time   `json:"createdAt"`
	Version   int32       `json:"version"`
}

type Run struct {
	CompletedAt     *time.Time `json:"-"`
	ID              uuid.UUID  `json:"id"`
	Name            string     `json:"name"`
	Mode            string     `json:"mode"`
	State           string     `json:"state"`
	PlanID          *uuid.UUID `json:"planId"`
	EnvironmentID   *uuid.UUID `json:"environmentId"`
	EnvironmentName string     `json:"environmentName"`
	CreatedBy       uuid.UUID  `json:"createdBy"`
	CreatedAt       time.Time  `json:"createdAt"`
	Version         int32      `json:"version"`
}

type RunCase struct {
	Current    domain.CurrentResult `json:"current"`
	CanSubmit  bool                 `json:"canSubmit"`
	CaseID     uuid.UUID            `json:"caseId"`
	DisplayID  string               `json:"displayId"`
	Version    int32                `json:"version"`
	AssigneeID *uuid.UUID           `json:"assigneeId"`
	Content    domain.Content       `json:"content"`
}

type RunDetail struct {
	Progress domain.Progress `json:"progress"`
	Run
	Cases   []RunCase `json:"cases"`
	Actions []string  `json:"actions"`
}

type RunInput struct {
	Name, Mode                        string
	PlanID, EnvironmentID, AssigneeID *uuid.UUID
	CaseIDs                           []uuid.UUID
}

type RunChange struct {
	Action, State string
	CaseID        uuid.UUID
	AssigneeID    *uuid.UUID
}

type PlanningRepository interface {
	ExecutionRepository
	Templates(context.Context, db.Querier, uuid.UUID, string, uuid.UUID, int) ([]Template, error)
	Template(context.Context, db.Querier, uuid.UUID, string, uuid.UUID) (Template, error)
	InsertTemplate(context.Context, db.Querier, uuid.UUID, string, Template) (Template, error)
	SaveTemplate(context.Context, db.Querier, uuid.UUID, Template, *time.Time) (Template, error)
	CurrentSelection(context.Context, db.Querier, uuid.UUID, []uuid.UUID) (map[uuid.UUID]Case, error)
	InsertRun(context.Context, db.Querier, uuid.UUID, Run, []RunCase) error
	Runs(context.Context, db.Querier, uuid.UUID, uuid.UUID, int) ([]Run, error)
	Run(context.Context, db.Querier, uuid.UUID, uuid.UUID) (RunDetail, error)
	SaveRun(context.Context, db.Querier, uuid.UUID, Run, *time.Time) error
	AssignRunCase(context.Context, db.Querier, uuid.UUID, uuid.UUID, uuid.UUID, *uuid.UUID) error
}
