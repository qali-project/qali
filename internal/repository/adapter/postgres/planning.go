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

func templateRow(row repodb.QaliRunTemplate) app.Template {
	return app.Template{ID: row.ID, Name: row.Name, CaseIDs: row.CaseIds, CreatedBy: row.CreatedBy, CreatedAt: row.CreatedAt, Version: row.Version}
}

func (Repository) Templates(ctx context.Context, q db.Querier, p uuid.UUID, kind string, after uuid.UUID, limit int) ([]app.Template, error) {
	rows, err := queries(q).Templates(ctx, repodb.TemplatesParams{ProjectID: p, Kind: kind, After: after, RowLimit: int32(limit)}) //nolint:gosec // page limit plus one is at most 201.
	out := make([]app.Template, 0, len(rows))
	for _, r := range rows {
		out = append(out, templateRow(r))
	}
	return out, db.MapError(err)
}

func (Repository) Template(ctx context.Context, q db.Querier, p uuid.UUID, kind string, id uuid.UUID) (app.Template, error) {
	row, err := queries(q).Template(ctx, repodb.TemplateParams{ProjectID: p, Kind: kind, ID: id})
	return templateRow(row), db.MapError(err)
}

func (Repository) InsertTemplate(ctx context.Context, q db.Querier, p uuid.UUID, kind string, t app.Template) (app.Template, error) {
	row, err := queries(q).InsertTemplate(ctx, repodb.InsertTemplateParams{ProjectID: p, ID: t.ID, Kind: kind, Name: t.Name, CaseIds: t.CaseIDs, CreatedBy: t.CreatedBy, CreatedAt: t.CreatedAt})
	return templateRow(row), db.MapError(err)
}

func (Repository) SaveTemplate(ctx context.Context, q db.Querier, p uuid.UUID, t app.Template, deleted *time.Time) (app.Template, error) {
	row, err := queries(q).SaveTemplate(ctx, repodb.SaveTemplateParams{ProjectID: p, ID: t.ID, Name: t.Name, CaseIds: t.CaseIDs, DeletedAt: deleted})
	return templateRow(row), db.MapError(err)
}

func (Repository) CurrentSelection(ctx context.Context, q db.Querier, p uuid.UUID, ids []uuid.UUID) (map[uuid.UUID]app.Case, error) {
	rows, err := queries(q).CurrentSelection(ctx, repodb.CurrentSelectionParams{ProjectID: p, Ids: ids})
	out := make(map[uuid.UUID]app.Case, len(rows))
	for _, r := range rows {
		out[r.ID] = app.Case{ID: r.ID, Number: r.Number, Version: r.Version, DeletedAt: r.DeletedAt}
	}
	return out, db.MapError(err)
}

func runRow(r repodb.QaliTestRun) app.Run {
	return app.Run{ID: r.ID, Name: r.Name, Mode: r.Mode, State: r.State, PlanID: r.PlanID, EnvironmentID: r.EnvironmentID, EnvironmentName: r.EnvironmentName, CreatedBy: r.CreatedBy, CreatedAt: r.CreatedAt, Version: r.Version}
}

func (Repository) Runs(ctx context.Context, q db.Querier, p, after uuid.UUID, limit int) ([]app.Run, error) {
	rows, err := queries(q).Runs(ctx, repodb.RunsParams{ProjectID: p, After: after, RowLimit: int32(limit)}) //nolint:gosec // page limit plus one is at most 201.
	out := make([]app.Run, 0, len(rows))
	for _, r := range rows {
		out = append(out, runRow(r))
	}
	return out, db.MapError(err)
}

func (Repository) Run(ctx context.Context, q db.Querier, p, id uuid.UUID) (app.RunDetail, error) {
	rows, err := queries(q).RunSnapshot(ctx, repodb.RunSnapshotParams{ProjectID: p, ID: id})
	if err != nil {
		return app.RunDetail{}, db.MapError(err)
	}
	if len(rows) == 0 {
		return app.RunDetail{}, db.ErrNotFound
	}
	out := app.RunDetail{Run: runRow(rows[0].QaliTestRun), Cases: make([]app.RunCase, 0, len(rows))}
	for _, r := range rows {
		item := app.RunCase{Current: domain.CurrentResult{Sequence: r.Seq, Status: r.ResultStatus, DurationMs: r.DurationMs}, CaseID: r.CaseID, Version: r.Version, DisplayID: r.DisplayID, AssigneeID: r.AssigneeID}
		if err := json.Unmarshal(r.Content, &item.Content); err != nil {
			return app.RunDetail{}, err
		}
		out.Cases = append(out.Cases, item)
	}
	return out, nil
}

func (Repository) InsertRun(ctx context.Context, q db.Querier, p uuid.UUID, r app.Run, cases []app.RunCase) error {
	repo := queries(q)
	err := repo.InsertRun(ctx, repodb.InsertRunParams{ProjectID: p, ID: r.ID, Name: r.Name, Mode: r.Mode, State: r.State, PlanID: r.PlanID, EnvironmentID: r.EnvironmentID, EnvironmentName: r.EnvironmentName, CreatedBy: r.CreatedBy, CreatedAt: r.CreatedAt})
	if err != nil {
		return db.MapError(err)
	}
	for i, c := range cases {
		err = repo.InsertRunCase(ctx, repodb.InsertRunCaseParams{ProjectID: p, RunID: r.ID, CaseID: c.CaseID, Version: c.Version, Position: int32(i), DisplayID: c.DisplayID, AssigneeID: c.AssigneeID}) //nolint:gosec // selection is bounded to 100.
		if err != nil {
			return db.MapError(err)
		}
	}
	return nil
}

func (Repository) SaveRun(ctx context.Context, q db.Querier, p uuid.UUID, r app.Run, deleted *time.Time) error {
	return db.MapError(queries(q).SaveRun(ctx, repodb.SaveRunParams{CompletedAt: r.CompletedAt, ProjectID: p, ID: r.ID, State: r.State, DeletedAt: deleted}))
}

func (Repository) AssignRunCase(ctx context.Context, q db.Querier, p, run, id uuid.UUID, user *uuid.UUID) error {
	n, err := queries(q).AssignRunCase(ctx, repodb.AssignRunCaseParams{ProjectID: p, RunID: run, CaseID: id, AssigneeID: user})
	if err != nil {
		return db.MapError(err)
	}
	if n != 1 {
		return db.ErrNotFound
	}
	return nil
}
