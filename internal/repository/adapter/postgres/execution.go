package postgres

import (
	"context"
	"encoding/json"
	"time"

	"github.com/google/uuid"

	"github.com/qali-project/qali/internal/platform/db"
	"github.com/qali-project/qali/internal/repository/adapter/postgres/repodb"
	"github.com/qali-project/qali/internal/repository/app"
	"github.com/qali-project/qali/internal/repository/domain"
)

func (Repository) InsertAttempt(ctx context.Context, q db.Querier, p uuid.UUID, a app.Attempt, key []byte, expires time.Time) error {
	steps, err := json.Marshal(a.Steps)
	if err != nil {
		return err
	}
	if err := queries(q).InsertAttempt(ctx, repodb.InsertAttemptParams{ProjectID: p, RunID: a.RunID, CaseID: a.CaseID, ID: a.ID, Seq: a.Sequence, Status: a.Status, DurationMs: a.DurationMs, Comment: a.Comment, Steps: steps, CreatedBy: a.CreatedBy, CreatedAt: a.CreatedAt}); err != nil {
		return db.MapError(err)
	}
	return db.MapError(queries(q).SaveReplayKey(ctx, repodb.SaveReplayKeyParams{ProjectID: p, AttemptID: a.ID, CreatedBy: a.CreatedBy, KeyHash: key, ExpiresAt: expires}))
}
func attemptRow(r repodb.QaliResultAttempt, err error) (app.Attempt, error) {
	if err != nil {
		return app.Attempt{}, db.MapError(err)
	}
	a := app.Attempt{ID: r.ID, RunID: r.RunID, CaseID: r.CaseID, Sequence: r.Seq, CreatedBy: r.CreatedBy, CreatedAt: r.CreatedAt.UTC(), ManualResult: domain.ManualResult{Status: r.Status, DurationMs: r.DurationMs, Comment: r.Comment}}
	err = json.Unmarshal(r.Steps, &a.Steps)
	return a, err
}
func (Repository) ReplayAttempt(ctx context.Context, q db.Querier, user uuid.UUID, key []byte) (app.Attempt, error) {
	return attemptRow(queries(q).ReplayAttempt(ctx, repodb.ReplayAttemptParams{CreatedBy: user, KeyHash: key}))
}
func (Repository) ReadAttempt(ctx context.Context, q db.Querier, p, run, c uuid.UUID, seq int32) (app.Attempt, error) {
	return attemptRow(queries(q).ReadAttempt(ctx, repodb.ReadAttemptParams{ProjectID: p, RunID: run, CaseID: c, Seq: seq}))
}
func (Repository) AttemptTarget(ctx context.Context, q db.Querier, p, id uuid.UUID) (app.Attempt, error) {
	return attemptRow(queries(q).AttemptTarget(ctx, repodb.AttemptTargetParams{ProjectID: p, ID: id}))
}
func defectRow(r repodb.QaliDefect, err error) (app.Defect, error) {
	return app.Defect{ID: r.ID, AttemptID: r.AttemptID, Title: r.Title, State: r.State, Version: r.Version, CreatedBy: r.CreatedBy, CreatedAt: r.CreatedAt.UTC()}, db.MapError(err)
}
func (Repository) AttemptDefect(ctx context.Context, q db.Querier, p, id uuid.UUID) (app.Defect, error) {
	return defectRow(queries(q).AttemptDefect(ctx, repodb.AttemptDefectParams{ProjectID: p, AttemptID: id}))
}
func (Repository) SaveDefect(ctx context.Context, q db.Querier, p uuid.UUID, d app.Defect) (app.Defect, error) {
	if d.Version == 0 {
		return defectRow(queries(q).CreateDefect(ctx, repodb.CreateDefectParams{ProjectID: p, AttemptID: d.AttemptID, ID: d.ID, Title: d.Title, CreatedBy: d.CreatedBy, CreatedAt: d.CreatedAt}))
	}
	return defectRow(queries(q).ChangeDefect(ctx, repodb.ChangeDefectParams{ProjectID: p, AttemptID: d.AttemptID, Version: d.Version, State: d.State}))
}
func (Repository) ExpireReplayKeys(ctx context.Context, q db.Querier, cutoff time.Time) (int64, error) {
	n, err := queries(q).ExpireReplayKeys(ctx, cutoff)
	return n, db.MapError(err)
}
