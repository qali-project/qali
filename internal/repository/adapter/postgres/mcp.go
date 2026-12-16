package postgres

import (
	"context"
	"math"
	"time"

	"github.com/google/uuid"

	"github.com/qali-project/qali/internal/platform/crypto"
	"github.com/qali-project/qali/internal/platform/db"
	"github.com/qali-project/qali/internal/repository/adapter/postgres/repodb"
	"github.com/qali-project/qali/internal/repository/app"
)

func mcpCredential(r repodb.QaliMcpCredential) app.Credential {
	return app.Credential{ID: r.ID, Name: r.Name, Scopes: []string{r.Scope}, Holder: r.Holder, CreatedAt: r.CreatedAt.UTC(), ExpiresAt: r.ExpiresAt.UTC(), LastUsedAt: r.LastUsedAt}
}
func (Repository) LookupMCP(ctx context.Context, q db.Querier, lookup string) (app.MCPRecord, error) {
	r, err := queries(q).LookupMCP(ctx, lookup)
	if err != nil {
		return app.MCPRecord{}, db.MapError(err)
	}
	if r.KeyVersion < 1 {
		return app.MCPRecord{}, crypto.ErrInvalidToken
	}
	return app.MCPRecord{Credential: mcpCredential(r), Project: r.ProjectID, RevokedAt: r.RevokedAt, Token: crypto.TokenRecord{Type: crypto.TokenMCP.Name, LookupID: lookup, Verifier: r.Verifier, KeyVersion: uint32(r.KeyVersion)}}, nil
}
func (Repository) AddMCP(ctx context.Context, q db.Querier, r app.MCPRecord) error {
	if r.Token.KeyVersion > math.MaxInt32 {
		return crypto.ErrInvalidToken
	}
	if err := queries(q).AddCIRoute(ctx, r.Token.LookupID); err != nil {
		return db.MapError(err)
	}
	return db.MapError(queries(q).AddMCP(ctx, repodb.AddMCPParams{ID: r.ID, ProjectID: r.Project, Holder: r.Holder, Name: r.Name, LookupID: r.Token.LookupID, Verifier: r.Token.Verifier, KeyVersion: int32(r.Token.KeyVersion), CreatedAt: r.CreatedAt, ExpiresAt: r.ExpiresAt}))
}

func (Repository) ListMCP(ctx context.Context, q db.Querier, p, holder uuid.UUID, now time.Time) ([]app.Credential, error) {
	rows, err := queries(q).ListMCP(ctx, repodb.ListMCPParams{ProjectID: p, Holder: holder, At: now})
	out := make([]app.Credential, 0, len(rows))
	for _, row := range rows {
		out = append(out, mcpCredential(row))
	}
	return out, db.MapError(err)
}
func (Repository) RevokeMCP(ctx context.Context, q db.Querier, p, holder, id uuid.UUID, now time.Time) error {
	_, err := queries(q).RevokeMCP(ctx, repodb.RevokeMCPParams{ProjectID: p, Holder: holder, ID: id, At: &now})
	return db.MapError(err)
}
func (Repository) TouchMCP(ctx context.Context, q db.Querier, p, id uuid.UUID, now time.Time) error {
	_, err := queries(q).TouchMCP(ctx, repodb.TouchMCPParams{ProjectID: p, ID: id, At: &now})
	return db.MapError(err)
}
func (Repository) MCPRows(ctx context.Context, q db.Querier, p, after uuid.UUID, section string) ([]app.MCPItem, error) {
	rows, err := queries(q).MCPRows(ctx, repodb.MCPRowsParams{ProjectID: p, After: after, Section: section})
	out := make([]app.MCPItem, 0, len(rows))
	for _, row := range rows {
		out = append(out, app.MCPItem(row))
	}
	return out, db.MapError(err)
}
