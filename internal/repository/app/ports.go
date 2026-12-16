// Package app implements authorized repository operations in scoped transactions.
package app

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"

	"github.com/qali-project/qali/internal/authz"
	identity "github.com/qali-project/qali/internal/identity/app"
	"github.com/qali-project/qali/internal/platform/db"
	"github.com/qali-project/qali/internal/repository/domain"
	workspace "github.com/qali-project/qali/internal/workspace/app"
)

var (
	ErrNotFound  = errors.New("repository: not found")
	ErrForbidden = errors.New("repository: forbidden")
	ErrState     = errors.New("repository: invalid state")
)

type Suite struct {
	Permissions []string   `json:"permissions"`
	ID          uuid.UUID  `json:"id"`
	ParentID    *uuid.UUID `json:"parentId"`
	Name        string     `json:"name"`
	Position    int32      `json:"position"`
	Version     int32      `json:"version"`
	CreatedBy   uuid.UUID  `json:"createdBy"`
	CreatedAt   time.Time  `json:"createdAt"`
	UpdatedAt   time.Time  `json:"updatedAt"`
	DeletedAt   *time.Time `json:"deletedAt"`
}

type Case struct {
	ID          uuid.UUID      `json:"id"`
	SuiteID     *uuid.UUID     `json:"suiteId"`
	Number      int64          `json:"number"`
	DisplayID   string         `json:"displayId"`
	Position    int32          `json:"position"`
	Version     int32          `json:"version"`
	Content     domain.Content `json:"content"`
	CreatedBy   uuid.UUID      `json:"createdBy"`
	CreatedAt   time.Time      `json:"createdAt"`
	UpdatedAt   time.Time      `json:"updatedAt"`
	DeletedAt   *time.Time     `json:"deletedAt"`
	Permissions []string       `json:"permissions"`
}

type CaseInput struct {
	SuiteID  *uuid.UUID
	Position int32
	Content  domain.Content
}
type SuiteInput struct {
	ParentID *uuid.UUID
	Name     string
	Position int32
}
type PositionKey struct {
	Position int32
	ID       uuid.UUID
}

type Filter struct {
	Deleted             bool
	Search, Status, Tag string
	SuiteID             *uuid.UUID
}
type Page[T any] struct {
	Items      []T     `json:"items"`
	NextCursor *string `json:"nextCursor"`
}

type Projects interface {
	ListRunAssignees(context.Context, workspace.Caller, uuid.UUID, uuid.UUID, workspace.PageRequest, identity.RequestMeta) (workspace.Page[workspace.RunAssignee], error)
	EligibleAssignee(context.Context, db.Querier, uuid.UUID, uuid.UUID) (bool, error)
	ProjectContext(context.Context, db.Querier, workspace.Caller, uuid.UUID, bool) (authz.Principal, workspace.Project, error)
}

// RevisionAssets preserves references owned by the attachment module whenever a
// case revision is appended or a historical snapshot is restored.
type RevisionAssets interface {
	Copy(context.Context, db.Querier, uuid.UUID, uuid.UUID, int32, int32) error
}
type Repository interface {
	MCPRepository
	IntegrationRepository
	AutomationRepository
	ReportRows(context.Context, db.Querier, uuid.UUID, ReportQuery) ([]ReportRow, error)
	PlanningRepository
	Suite(context.Context, db.Querier, uuid.UUID, uuid.UUID) (Suite, error)
	Suites(context.Context, db.Querier, uuid.UUID, bool, PositionKey, int) ([]Suite, error)
	InsertSuite(context.Context, db.Querier, uuid.UUID, Suite) error
	SaveSuite(context.Context, db.Querier, uuid.UUID, Suite) error
	SuiteNotEmpty(context.Context, db.Querier, uuid.UUID, uuid.UUID) (bool, error)
	SuiteHeight(context.Context, db.Querier, uuid.UUID, uuid.UUID) (int32, error)
	NextNumber(context.Context, db.Querier, uuid.UUID) (int64, error)
	Case(context.Context, db.Querier, uuid.UUID, uuid.UUID) (Case, error)
	Cases(context.Context, db.Querier, uuid.UUID, Filter, PositionKey, int) ([]Case, error)
	InsertCase(context.Context, db.Querier, uuid.UUID, Case) error
	SaveCase(context.Context, db.Querier, uuid.UUID, Case) error
	InsertRevision(context.Context, db.Querier, uuid.UUID, domain.Revision) error
	Revision(context.Context, db.Querier, uuid.UUID, uuid.UUID, uuid.UUID) (domain.Revision, error)
	Revisions(context.Context, db.Querier, uuid.UUID, uuid.UUID, uuid.UUID, int) ([]domain.Revision, error)
}
