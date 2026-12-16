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

func (Repository) CIWorkspace(ctx context.Context, q db.Querier, lookup string) (uuid.UUID, error) {
	if err := queries(q).SetCILookup(ctx, lookup); err != nil {
		return uuid.Nil, db.MapError(err)
	}
	ws, err := queries(q).CIWorkspace(ctx, lookup)
	return ws, db.MapError(err)
}
func credential(r repodb.QaliCiCredential) app.Credential {
	return app.Credential{ID: r.ID, Name: r.Name, Scopes: r.Scopes, Holder: r.Holder, CreatedAt: r.CreatedAt.UTC(), ExpiresAt: r.ExpiresAt.UTC(), LastUsedAt: r.LastUsedAt}
}
func (Repository) LookupCI(ctx context.Context, q db.Querier, lookup string) (app.CIRecord, error) {
	r, err := queries(q).LookupCI(ctx, lookup)
	if err != nil {
		return app.CIRecord{}, db.MapError(err)
	}
	if r.KeyVersion < 1 {
		return app.CIRecord{}, crypto.ErrInvalidToken
	}
	return app.CIRecord{Credential: credential(r), Project: r.ProjectID, RevokedAt: r.RevokedAt, Token: crypto.TokenRecord{Type: crypto.TokenCI.Name, LookupID: lookup, Verifier: r.Verifier, KeyVersion: uint32(r.KeyVersion)}}, nil
}
func (Repository) AddCI(ctx context.Context, q db.Querier, r app.CIRecord) error {
	if r.Token.KeyVersion > math.MaxInt32 {
		return crypto.ErrInvalidToken
	}
	if err := queries(q).AddCIRoute(ctx, r.Token.LookupID); err != nil {
		return db.MapError(err)
	}
	return db.MapError(queries(q).AddCI(ctx, repodb.AddCIParams{ID: r.ID, ProjectID: r.Project, Holder: r.Holder, Name: r.Name, Scopes: r.Scopes, LookupID: r.Token.LookupID, Verifier: r.Token.Verifier, KeyVersion: int32(r.Token.KeyVersion), CreatedAt: r.CreatedAt, ExpiresAt: r.ExpiresAt}))
}
func (Repository) ListCI(ctx context.Context, q db.Querier, p uuid.UUID, at time.Time) ([]app.Credential, error) {
	rows, err := queries(q).ListCI(ctx, repodb.ListCIParams{ProjectID: p, At: at})
	out := make([]app.Credential, 0, len(rows))
	for _, r := range rows {
		out = append(out, credential(r))
	}
	return out, db.MapError(err)
}
func (Repository) RevokeCI(ctx context.Context, q db.Querier, p, id uuid.UUID, at time.Time) (app.Credential, error) {
	r, err := queries(q).RevokeCI(ctx, repodb.RevokeCIParams{ProjectID: p, ID: id, At: at})
	return credential(r), db.MapError(err)
}
func (Repository) TouchCI(ctx context.Context, q db.Querier, p, id uuid.UUID, at time.Time) error {
	return db.MapError(queries(q).TouchCI(ctx, repodb.TouchCIParams{ProjectID: p, ID: id, At: at}))
}
func (Repository) ExpireCI(ctx context.Context, q db.Querier, at time.Time) (int64, error) {
	if err := queries(q).ExpireMCP(ctx, at); err != nil {
		return 0, db.MapError(err)
	}
	if err := queries(q).ExpireCI(ctx, at); err != nil {
		return 0, db.MapError(err)
	}
	n, err := queries(q).ExpireCIReplay(ctx, at)
	return n, db.MapError(err)
}
func (Repository) FindCIReplay(ctx context.Context, q db.Querier, k app.ReplayKey) (app.CIReplay, error) {
	r, err := queries(q).FindCIReplay(ctx, repodb.FindCIReplayParams{ProjectID: k.Project, CredentialID: k.Credential, Operation: k.Operation, KeyHash: k.Hash})
	return app.CIReplay{Fingerprint: r.Fingerprint, Response: r.Response}, db.MapError(err)
}
func (Repository) StoreCIReplay(ctx context.Context, q db.Querier, k app.ReplayKey, v app.CIReplay, expires time.Time) error {
	return db.MapError(queries(q).StoreCIReplay(ctx, repodb.StoreCIReplayParams{ProjectID: k.Project, CredentialID: k.Credential, Operation: k.Operation, KeyHash: k.Hash, Fingerprint: v.Fingerprint, Response: v.Response, ExpiresAt: expires}))
}
