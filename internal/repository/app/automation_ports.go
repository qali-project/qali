package app

import (
	"context"
	"time"

	"github.com/google/uuid"

	"github.com/qali-project/qali/internal/platform/crypto"
	"github.com/qali-project/qali/internal/platform/db"
)

type Credential struct {
	ID         uuid.UUID  `json:"id"`
	Name       string     `json:"name"`
	Holder     uuid.UUID  `json:"holder"`
	Scopes     []string   `json:"scopes"`
	CreatedAt  time.Time  `json:"createdAt"`
	ExpiresAt  time.Time  `json:"expiresAt"`
	LastUsedAt *time.Time `json:"lastUsedAt"`
}

type CIRecord struct {
	Credential
	Project   uuid.UUID
	RevokedAt *time.Time
	Token     crypto.TokenRecord
}

type AutomationRun struct {
	RunURL      string     `json:"runUrl,omitempty"`
	ID          uuid.UUID  `json:"id"`
	Name        string     `json:"name"`
	CreatedAt   time.Time  `json:"createdAt"`
	HeartbeatAt time.Time  `json:"heartbeatAt"`
	CompletedAt *time.Time `json:"completedAt"`
	ResultCount int32      `json:"resultCount"`
	Unmatched   int32      `json:"unmatched"`
}

type AutomationResult struct {
	HasArtifact bool       `json:"hasArtifact"`
	ID          uuid.UUID  `json:"id"`
	Sequence    int32      `json:"sequence"`
	Name        string     `json:"name"`
	Status      string     `json:"status"`
	DurationMs  int64      `json:"durationMs"`
	FailureKind string     `json:"failureKind"`
	CaseID      *uuid.UUID `json:"caseId"`
	Version     *int32     `json:"version"`
	CreatedAt   time.Time  `json:"createdAt"`
}
type ReplayKey struct {
	Project, Credential uuid.UUID
	Operation           string
	Hash                []byte
}
type CIReplay struct{ Fingerprint, Response []byte }

type AutomationRepository interface {
	CIWorkspace(context.Context, db.Querier, string) (uuid.UUID, error)
	LookupCI(context.Context, db.Querier, string) (CIRecord, error)
	AddCI(context.Context, db.Querier, CIRecord) error
	ListCI(context.Context, db.Querier, uuid.UUID, time.Time) ([]Credential, error)
	RevokeCI(context.Context, db.Querier, uuid.UUID, uuid.UUID, time.Time) (Credential, error)
	TouchCI(context.Context, db.Querier, uuid.UUID, uuid.UUID, time.Time) error
	ExpireCI(context.Context, db.Querier, time.Time) (int64, error)
	FindCIReplay(context.Context, db.Querier, ReplayKey) (CIReplay, error)
	StoreCIReplay(context.Context, db.Querier, ReplayKey, CIReplay, time.Time) error
	InsertAutomationRun(context.Context, db.Querier, uuid.UUID, uuid.UUID, AutomationRun) error
	UpdateAutomationRun(context.Context, db.Querier, uuid.UUID, AutomationRun) error
	AutomationRun(context.Context, db.Querier, uuid.UUID, uuid.UUID) (AutomationRun, error)
	AutomationRuns(context.Context, db.Querier, uuid.UUID, uuid.UUID, int) ([]AutomationRun, error)
	AddAutomationResult(context.Context, db.Querier, uuid.UUID, uuid.UUID, AutomationResult) error
	AutomationResults(context.Context, db.Querier, uuid.UUID, uuid.UUID, uuid.UUID, int) ([]AutomationResult, error)
	AutomationResultRun(context.Context, db.Querier, uuid.UUID, uuid.UUID) (uuid.UUID, error)
}
