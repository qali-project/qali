package postgres

import (
	"context"

	"github.com/google/uuid"

	"github.com/qali-project/qali/internal/platform/db"
	"github.com/qali-project/qali/internal/repository/adapter/postgres/repodb"
	"github.com/qali-project/qali/internal/repository/app"
)

func (Repository) ReportRows(ctx context.Context, q db.Querier, p uuid.UUID, in app.ReportQuery) ([]app.ReportRow, error) {
	rows, err := queries(q).ReportPage(ctx, repodb.ReportPageParams{
		ProjectID: p, SourceFilter: in.Source, StateFilter: in.State, BeforeTime: in.Before, BeforeID: in.ID,
		RowLimit: int32(in.Limit), //nolint:gosec // bounded by pagination.Limit plus one
	})
	if err != nil {
		return nil, db.MapError(err)
	}
	out := make([]app.ReportRow, 0, in.Limit)
	for _, r := range rows {
		if len(out) == 0 || out[len(out)-1].ID != r.ID || out[len(out)-1].Source != r.Source {
			row := app.ReportRow{ID: r.ID, Name: r.Name, State: r.State, Source: r.Source, CreatedAt: r.CreatedAt.UTC(), Defects: int(r.Defects)}
			if r.ElapsedMs >= 0 {
				row.ElapsedMS = &r.ElapsedMs
			}
			out = append(out, row)
		}
		out[len(out)-1].Stats.Add(r.Outcome, int(r.Cases), r.DurationMs, int(r.Retries))
	}
	return out, nil
}
