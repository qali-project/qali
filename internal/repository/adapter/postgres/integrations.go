package postgres

import (
	"context"
	"time"

	"github.com/google/uuid"

	"github.com/qali-project/qali/internal/platform/db"
	"github.com/qali-project/qali/internal/repository/adapter/postgres/repodb"
	"github.com/qali-project/qali/internal/repository/app"
)

func (Repository) Installations(ctx context.Context, q db.Querier, p uuid.UUID) ([]app.Installation, error) {
	rows, err := queries(q).Installations(ctx, p)
	out := make([]app.Installation, 0, len(rows))
	for _, row := range rows {
		out = append(out, app.Installation(row))
	}
	return out, db.MapError(err)
}

func (Repository) Installation(ctx context.Context, q db.Querier, p uuid.UUID, kind string) (app.Installation, error) {
	v, err := queries(q).Installation(ctx, repodb.InstallationParams{ProjectID: p, Kind: kind})
	return app.Installation(v), db.MapError(err)
}

func (Repository) AddInstallation(ctx context.Context, q db.Querier, i app.Installation) error {
	return db.MapError(queries(q).AddInstallation(ctx, repodb.AddInstallationParams{ProjectID: i.ProjectID, ID: i.ID, Kind: i.Kind, Sealed: i.Sealed}))
}

func (Repository) RotateInstallation(ctx context.Context, q db.Querier, i app.Installation) error {
	_, err := queries(q).RotateInstallation(ctx, repodb.RotateInstallationParams{ProjectID: i.ProjectID, ID: i.ID, Sealed: i.Sealed})
	return db.MapError(err)
}

func (Repository) RemoveInstallation(ctx context.Context, q db.Querier, p, id uuid.UUID) error {
	_, err := queries(q).RemoveInstallation(ctx, repodb.RemoveInstallationParams{ProjectID: p, ID: id})
	return db.MapError(err)
}

func (Repository) QueueHook(ctx context.Context, q db.Querier, v app.Delivery) error {
	_, err := queries(q).QueueHook(ctx, repodb.QueueHookParams{ProjectID: v.ProjectID, ID: v.ID, TargetID: v.TargetID, Event: v.Event, CreatedAt: v.CreatedAt})
	return db.MapError(err)
}

func (Repository) Delivery(ctx context.Context, q db.Querier, p, id uuid.UUID, generation int32) (app.Delivery, error) {
	v, err := queries(q).Delivery(ctx, repodb.DeliveryParams{ProjectID: p, ID: id, Generation: generation})
	return app.Delivery(v), db.MapError(err)
}

func (Repository) Deliveries(ctx context.Context, q db.Querier, p uuid.UUID, since time.Time) ([]app.Delivery, error) {
	rows, err := queries(q).Deliveries(ctx, repodb.DeliveriesParams{ProjectID: p, Since: since})
	out := make([]app.Delivery, 0, len(rows))
	for _, row := range rows {
		out = append(out, app.Delivery(row))
	}
	return out, db.MapError(err)
}

func (Repository) SaveDelivery(ctx context.Context, q db.Querier, v app.Delivery) (int64, error) {
	n, err := queries(q).SaveDelivery(ctx, repodb.SaveDeliveryParams{ProjectID: v.ProjectID, ID: v.ID, Generation: v.Generation, Code: v.Code, Attempts: v.Attempts, State: v.State})
	return n, db.MapError(err)
}

func (Repository) ResetDelivery(ctx context.Context, q db.Querier, p, id uuid.UUID) (int32, error) {
	v, err := queries(q).ResetDelivery(ctx, repodb.ResetDeliveryParams{ProjectID: p, ID: id})
	return v, db.MapError(err)
}

func (Repository) ReserveIssue(ctx context.Context, q db.Querier, l app.JiraLink) error {
	return db.MapError(queries(q).ReserveIssue(ctx, repodb.ReserveIssueParams{ProjectID: l.ProjectID, InstallationID: l.InstallationID, AttemptID: l.AttemptID, IssueKey: l.IssueKey}))
}

func (Repository) IssueLink(ctx context.Context, q db.Querier, p, attempt uuid.UUID) (app.JiraLink, error) {
	v, err := queries(q).IssueLink(ctx, repodb.IssueLinkParams{ProjectID: p, AttemptID: attempt})
	return app.JiraLink(v), db.MapError(err)
}

func (Repository) RemoteLink(ctx context.Context, q db.Querier, p, id uuid.UUID, key string) (app.JiraLink, error) {
	v, err := queries(q).RemoteLink(ctx, repodb.RemoteLinkParams{ProjectID: p, InstallationID: id, IssueKey: key})
	return app.JiraLink(v), db.MapError(err)
}

func (Repository) UpdateLink(ctx context.Context, q db.Querier, l app.JiraLink, pending string, updated time.Time) (int64, error) {
	v, err := queries(q).UpdateLink(ctx, repodb.UpdateLinkParams{ProjectID: l.ProjectID, InstallationID: l.InstallationID, AttemptID: l.AttemptID, IssueKey: l.IssueKey, Updated: updated, Pending: pending})
	return v, db.MapError(err)
}

func (Repository) RecordCallback(ctx context.Context, q db.Querier, p, installation, id uuid.UUID, at time.Time) (int64, error) {
	v, err := queries(q).RecordCallback(ctx, repodb.RecordCallbackParams{ProjectID: p, InstallationID: installation, ID: id, ReceivedAt: at})
	return v, db.MapError(err)
}

func (Repository) PurgeCallbacks(ctx context.Context, q db.Querier, p uuid.UUID, cutoff time.Time) error {
	return db.MapError(queries(q).PurgeCallbacks(ctx, repodb.PurgeCallbacksParams{ProjectID: p, Cutoff: cutoff}))
}

func (Repository) PurgeDeliveries(ctx context.Context, q db.Querier, p uuid.UUID, cutoff time.Time) error {
	return db.MapError(queries(q).PurgeDeliveries(ctx, repodb.PurgeDeliveriesParams{ProjectID: p, Cutoff: cutoff}))
}
