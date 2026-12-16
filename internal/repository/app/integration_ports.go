package app

import (
	"context"
	"time"

	"github.com/google/uuid"

	"github.com/qali-project/qali/internal/platform/db"

	"github.com/qali-project/qali/internal/platform/secret"
)

type Installation struct {
	WorkspaceID, ProjectID, ID uuid.UUID
	Kind                       string
	Sealed                     []byte
	Revision                   int32
}
type Delivery struct {
	WorkspaceID    uuid.UUID `json:"-"`
	ProjectID      uuid.UUID `json:"-"`
	InstallationID uuid.UUID `json:"-"`
	ID             uuid.UUID `json:"id"`
	Event          string    `json:"event"`
	TargetID       uuid.UUID `json:"-"`
	CreatedAt      time.Time `json:"createdAt"`
	State          string    `json:"state"`
	Attempts       int32     `json:"attempts"`
	Code           int32     `json:"code"`
	Generation     int32     `json:"-"`
}
type JiraLink struct {
	WorkspaceID, ProjectID, InstallationID, AttemptID uuid.UUID
	IssueKey                                          string
	RemoteAt                                          *time.Time
}
type IntegrationRepository interface {
	Installations(ctx context.Context, q db.Querier, p uuid.UUID) ([]Installation, error)
	Installation(ctx context.Context, q db.Querier, p uuid.UUID, kind string) (Installation, error)
	AddInstallation(ctx context.Context, q db.Querier, i Installation) error
	RotateInstallation(ctx context.Context, q db.Querier, i Installation) error
	RemoveInstallation(ctx context.Context, q db.Querier, p, id uuid.UUID) error
	QueueHook(ctx context.Context, q db.Querier, v Delivery) error
	Delivery(ctx context.Context, q db.Querier, p, id uuid.UUID, generation int32) (Delivery, error)
	Deliveries(ctx context.Context, q db.Querier, p uuid.UUID, since time.Time) ([]Delivery, error)
	SaveDelivery(ctx context.Context, q db.Querier, v Delivery) (int64, error)
	ResetDelivery(ctx context.Context, q db.Querier, p, id uuid.UUID) (int32, error)
	ReserveIssue(ctx context.Context, q db.Querier, l JiraLink) error
	IssueLink(ctx context.Context, q db.Querier, p, attempt uuid.UUID) (JiraLink, error)
	RemoteLink(ctx context.Context, q db.Querier, p, id uuid.UUID, key string) (JiraLink, error)
	UpdateLink(ctx context.Context, q db.Querier, l JiraLink, pending string, updated time.Time) (int64, error)
	RecordCallback(ctx context.Context, q db.Querier, p, installation, id uuid.UUID, at time.Time) (int64, error)
	PurgeCallbacks(ctx context.Context, q db.Querier, p uuid.UUID, cutoff time.Time) error
	PurgeDeliveries(ctx context.Context, q db.Querier, p uuid.UUID, cutoff time.Time) error
}
type Connection struct {
	Kind, Destination, ProjectKey, IssueType string
	Secret, CallbackKey                      secret.Value
}
type Issue struct {
	Key     string    `json:"issueKey"`
	State   string    `json:"state"`
	Updated time.Time `json:"-"`
}
type Provider interface {
	Send(context.Context, Connection, string, []byte) int
	Lookup(context.Context, Connection, string) (Issue, error)
	Create(context.Context, Connection, string) (string, error)
}
