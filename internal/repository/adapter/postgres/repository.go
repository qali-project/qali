// Package postgres implements repository persistence using generated SQL queries.
package postgres

import (
	"context"
	"encoding/json"
	"strings"

	"github.com/google/uuid"

	"github.com/qali-project/qali/internal/platform/db"
	"github.com/qali-project/qali/internal/repository/adapter/postgres/repodb"
	"github.com/qali-project/qali/internal/repository/app"
	"github.com/qali-project/qali/internal/repository/domain"
)

type Repository struct{}

var _ app.Repository = Repository{}

func queries(q db.Querier) *repodb.Queries { return repodb.New(q) }
func suite(r repodb.QaliSuite) app.Suite {
	return app.Suite{ID: r.ID, ParentID: r.ParentID, Name: r.Name, Position: r.Position, Version: r.Version, CreatedBy: r.CreatedBy, CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt, DeletedAt: r.DeletedAt}
}
func (Repository) Suite(ctx context.Context, q db.Querier, p, id uuid.UUID) (app.Suite, error) {
	r, e := queries(q).Suite(ctx, repodb.SuiteParams{ProjectID: p, ID: id})
	return suite(r), db.MapError(e)
}
func (Repository) Suites(ctx context.Context, q db.Querier, p uuid.UUID, deleted bool, after app.PositionKey, limit int) ([]app.Suite, error) {
	rows, e := queries(q).Suites(ctx, repodb.SuitesParams{ProjectID: p, Deleted: deleted, AfterPosition: after.Position, After: after.ID, RowLimit: int32(limit)}) //nolint:gosec // limit is validated by pagination (at most201).
	out := make([]app.Suite, 0, len(rows))
	for _, r := range rows {
		out = append(out, suite(r))
	}
	return out, db.MapError(e)
}
func (Repository) InsertSuite(ctx context.Context, q db.Querier, p uuid.UUID, s app.Suite) error {
	return db.MapError(queries(q).InsertSuite(ctx, repodb.InsertSuiteParams{ID: s.ID, ProjectID: p, ParentID: s.ParentID, Name: s.Name, Position: s.Position, CreatedBy: s.CreatedBy, At: s.CreatedAt}))
}
func (Repository) SaveSuite(ctx context.Context, q db.Querier, p uuid.UUID, s app.Suite) error {
	return db.MapError(queries(q).SaveSuite(ctx, repodb.SaveSuiteParams{ID: s.ID, ProjectID: p, ParentID: s.ParentID, Name: s.Name, Position: s.Position, DeletedAt: s.DeletedAt, At: s.UpdatedAt}))
}
func (Repository) SuiteNotEmpty(ctx context.Context, q db.Querier, p, id uuid.UUID) (bool, error) {
	r, e := queries(q).SuiteNotEmpty(ctx, repodb.SuiteNotEmptyParams{ProjectID: p, ID: &id})
	return r != nil && *r, db.MapError(e)
}
func (Repository) SuiteHeight(ctx context.Context, q db.Querier, p, id uuid.UUID) (int32, error) {
	r, e := queries(q).SuiteHeight(ctx, repodb.SuiteHeightParams{ProjectID: p, ID: id})
	return r, db.MapError(e)
}
func (Repository) NextNumber(ctx context.Context, q db.Querier, p uuid.UUID) (int64, error) {
	r, e := queries(q).NextNumber(ctx, p)
	return r, db.MapError(e)
}
func caseRow(r repodb.GetCaseRow) (app.Case, error) {
	c := app.Case{ID: r.ID, SuiteID: r.SuiteID, Number: r.Number, Position: r.Position, Version: r.Version, CreatedBy: r.CreatedBy, CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt, DeletedAt: r.DeletedAt}
	e := json.Unmarshal(r.Content, &c.Content)
	return c, e
}
func (Repository) Case(ctx context.Context, q db.Querier, p, id uuid.UUID) (app.Case, error) {
	r, e := queries(q).GetCase(ctx, repodb.GetCaseParams{ProjectID: p, ID: id})
	if e != nil {
		return app.Case{}, db.MapError(e)
	}
	return caseRow(r)
}
func (Repository) Cases(ctx context.Context, q db.Querier, p uuid.UUID, f app.Filter, after app.PositionKey, limit int) ([]app.Case, error) {
	rows, e := queries(q).Cases(ctx, repodb.CasesParams{ProjectID: p, Deleted: f.Deleted, Search: f.Search, Status: f.Status, Tag: f.Tag, SuiteID: f.SuiteID, AfterPosition: after.Position, After: after.ID, RowLimit: int32(limit)}) //nolint:gosec // validated pagination limit (at most201).
	if e != nil {
		return nil, db.MapError(e)
	}
	out := make([]app.Case, 0, len(rows))
	for _, r := range rows {
		c, e := caseRow(repodb.GetCaseRow(r))
		if e != nil {
			return nil, e
		}
		out = append(out, c)
	}
	return out, nil
}
func (Repository) InsertCase(ctx context.Context, q db.Querier, p uuid.UUID, c app.Case) error {
	return db.MapError(queries(q).InsertCase(ctx, repodb.InsertCaseParams{ID: c.ID, ProjectID: p, SuiteID: c.SuiteID, Number: c.Number, Position: c.Position, CreatedBy: c.CreatedBy, At: c.CreatedAt}))
}
func (Repository) SaveCase(ctx context.Context, q db.Querier, p uuid.UUID, c app.Case) error {
	return db.MapError(queries(q).SaveCase(ctx, repodb.SaveCaseParams{ID: c.ID, ProjectID: p, SuiteID: c.SuiteID, Position: c.Position, DeletedAt: c.DeletedAt, At: c.UpdatedAt}))
}
func (Repository) InsertRevision(ctx context.Context, q db.Querier, p uuid.UUID, r domain.Revision) error {
	raw, e := json.Marshal(r.Content)
	if e != nil {
		return e
	}
	texts := []string{r.Content.Title, r.Content.Description, r.Content.Preconditions, strings.Join(r.Content.Tags, " ")}
	for _, s := range r.Content.Steps {
		texts = append(texts, s.Action, s.Data, s.ExpectedResult)
	}
	return db.MapError(queries(q).InsertRevision(ctx, repodb.InsertRevisionParams{ID: r.ID, ProjectID: p, CaseID: r.CaseID, Version: r.Version, Content: raw, Title: r.Content.Title, Status: string(r.Content.Status), Tags: r.Content.Tags, SearchText: strings.Join(texts, " "), CreatedBy: r.CreatedBy, At: r.CreatedAt, Change: r.Change}))
}
func revision(r repodb.QaliCaseRevision) (domain.Revision, error) {
	v := domain.Revision{ID: r.ID, CaseID: r.CaseID, Version: r.Version, CreatedBy: r.CreatedBy, CreatedAt: r.CreatedAt, Change: r.Change}
	e := json.Unmarshal(r.Content, &v.Content)
	return v, e
}
func (Repository) Revision(ctx context.Context, q db.Querier, p, c, id uuid.UUID) (domain.Revision, error) {
	r, e := queries(q).Revision(ctx, repodb.RevisionParams{ProjectID: p, CaseID: c, ID: id})
	if e != nil {
		return domain.Revision{}, db.MapError(e)
	}
	return revision(r)
}
func (Repository) Revisions(ctx context.Context, q db.Querier, p, c, after uuid.UUID, limit int) ([]domain.Revision, error) {
	rows, e := queries(q).Revisions(ctx, repodb.RevisionsParams{ProjectID: p, CaseID: c, After: after, RowLimit: int32(limit)}) //nolint:gosec // validated pagination limit (at most201).
	if e != nil {
		return nil, db.MapError(e)
	}
	out := make([]domain.Revision, 0, len(rows))
	for _, r := range rows {
		v, e := revision(r)
		if e != nil {
			return nil, e
		}
		out = append(out, v)
	}
	return out, nil
}
