package postgres

import (
	"context"

	"github.com/google/uuid"

	"github.com/qali-project/qali/internal/platform/db"
	"github.com/qali-project/qali/internal/repository/adapter/postgres/repodb"
	"github.com/qali-project/qali/internal/repository/app"
)

func automationRun(r repodb.QaliAutomationRun) app.AutomationRun {
	return app.AutomationRun{ID: r.ID, Name: r.Name, CreatedAt: r.CreatedAt.UTC(), HeartbeatAt: r.HeartbeatAt.UTC(), CompletedAt: r.CompletedAt, ResultCount: r.ResultCount, Unmatched: r.Unmatched}
}
func (Repository) InsertAutomationRun(ctx context.Context, q db.Querier, p, credential uuid.UUID, r app.AutomationRun) error {
	return db.MapError(queries(q).InsertAutomationRun(ctx, repodb.InsertAutomationRunParams{ProjectID: p, ID: r.ID, CredentialID: credential, Name: r.Name, At: r.CreatedAt}))
}
func (Repository) UpdateAutomationRun(ctx context.Context, q db.Querier, p uuid.UUID, r app.AutomationRun) error {
	return db.MapError(queries(q).UpdateAutomationRun(ctx, repodb.UpdateAutomationRunParams{ProjectID: p, ID: r.ID, HeartbeatAt: r.HeartbeatAt, CompletedAt: r.CompletedAt, ResultCount: r.ResultCount, Unmatched: r.Unmatched}))
}
func (Repository) AutomationRun(ctx context.Context, q db.Querier, p, id uuid.UUID) (app.AutomationRun, error) {
	r, err := queries(q).AutomationRun(ctx, repodb.AutomationRunParams{ProjectID: p, ID: id})
	return automationRun(r), db.MapError(err)
}
func (Repository) AutomationRuns(ctx context.Context, q db.Querier, p, after uuid.UUID, n int) ([]app.AutomationRun, error) {
	rows, err := queries(q).AutomationRuns(ctx, repodb.AutomationRunsParams{ProjectID: p, After: after, RowLimit: int32(n)}) //nolint:gosec // bounded by pagination
	out := make([]app.AutomationRun, 0, len(rows))
	for _, r := range rows {
		out = append(out, automationRun(r))
	}
	return out, db.MapError(err)
}
func (Repository) AddAutomationResult(ctx context.Context, q db.Querier, p, run uuid.UUID, r app.AutomationResult) error {
	return db.MapError(queries(q).AddAutomationResult(ctx, repodb.AddAutomationResultParams{ProjectID: p, RunID: run, ID: r.ID, Seq: r.Sequence, Name: r.Name, Status: r.Status, DurationMs: r.DurationMs, FailureKind: r.FailureKind, CaseID: r.CaseID, Version: r.Version, At: r.CreatedAt}))
}
func (Repository) AutomationResults(ctx context.Context, q db.Querier, p, run, after uuid.UUID, n int) ([]app.AutomationResult, error) {
	rows, err := queries(q).AutomationResults(ctx, repodb.AutomationResultsParams{ProjectID: p, RunID: run, After: after, RowLimit: int32(n)}) //nolint:gosec // bounded by pagination
	out := make([]app.AutomationResult, 0, len(rows))
	for _, r := range rows {
		out = append(out, app.AutomationResult{HasArtifact: r.HasArtifact, ID: r.ID, Sequence: r.Seq, Name: r.Name, Status: r.Status, DurationMs: r.DurationMs, FailureKind: r.FailureKind, CaseID: r.CaseID, Version: r.Version, CreatedAt: r.CreatedAt.UTC()})
	}
	return out, db.MapError(err)
}
func (Repository) AutomationResultRun(ctx context.Context, q db.Querier, p, id uuid.UUID) (uuid.UUID, error) {
	run, err := queries(q).AutomationResultRun(ctx, repodb.AutomationResultRunParams{ProjectID: p, ID: id})
	return run, db.MapError(err)
}
