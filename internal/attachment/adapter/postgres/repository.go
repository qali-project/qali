// Package postgres persists attachment metadata inside scoped transactions.
package postgres

import (
	"context"
	"errors"
	"math"
	"time"

	"github.com/google/uuid"

	"github.com/qali-project/qali/internal/attachment/adapter/postgres/attachmentdb"
	"github.com/qali-project/qali/internal/attachment/app"
	"github.com/qali-project/qali/internal/attachment/domain"
	"github.com/qali-project/qali/internal/platform/crypto"
	"github.com/qali-project/qali/internal/platform/db"
)

type Repository struct{}

var _ app.Repository = Repository{}

func q(tx db.Querier) *attachmentdb.Queries { return attachmentdb.New(tx) }
func (Repository) ReserveQuota(ctx context.Context, tx db.Querier, size, quota int64) error {
	_, err := q(tx).ReserveQuota(ctx, attachmentdb.ReserveQuotaParams{Size: size, Quota: quota})
	if errors.Is(db.MapError(err), db.ErrNotFound) {
		return domain.ErrQuota
	}
	return db.MapError(err)
}
func (Repository) ReleaseQuota(ctx context.Context, tx db.Querier, size int64) error {
	return db.MapError(q(tx).ReleaseQuota(ctx, size))
}
func (Repository) WorkspaceKey(ctx context.Context, tx db.Querier) (crypto.WrappedDEK, error) {
	r, err := q(tx).WorkspaceKey(ctx)
	if err != nil {
		return crypto.WrappedDEK{}, db.MapError(err)
	}
	if r.KekVersion <= 0 {
		return crypto.WrappedDEK{}, crypto.ErrUnknownKeyVersion
	}
	return crypto.WrappedDEK{ID: r.ID, KEKVersion: uint32(r.KekVersion), Nonce: r.Nonce, Ciphertext: r.Ciphertext}, nil
} //nolint:gosec // schema enforces positive key version.
func (Repository) InsertWorkspaceKey(ctx context.Context, tx db.Querier, k crypto.WrappedDEK, at time.Time) error {
	if k.KEKVersion == 0 || k.KEKVersion > math.MaxInt32 {
		return crypto.ErrUnknownKeyVersion
	}
	return db.MapError(q(tx).InsertWorkspaceKey(ctx, attachmentdb.InsertWorkspaceKeyParams{ID: k.ID, KekVersion: int32(k.KEKVersion), Nonce: k.Nonce, Ciphertext: k.Ciphertext, At: at}))
} //nolint:gosec // configured positive key version fits int32.
func object(r attachmentdb.QaliAttachmentObject) app.Object {
	return app.Object{ID: r.ID, Name: r.Name, MediaType: r.MediaType, Size: r.SizeBytes, Checksum: r.Checksum, State: r.State, Key: crypto.Sealed{Algorithm: crypto.AlgorithmAES256GCM, DEKID: r.DekID, Nonce: r.KeyNonce, Ciphertext: r.KeyCiphertext}, CreatedBy: r.CreatedBy, CreatedAt: r.CreatedAt}
}
func (Repository) InsertObject(ctx context.Context, tx db.Querier, o app.Object) error {
	return db.MapError(q(tx).InsertObject(ctx, attachmentdb.InsertObjectParams{ID: o.ID, Name: o.Name, MediaType: o.MediaType, SizeBytes: o.Size, DekID: o.Key.DEKID, KeyNonce: o.Key.Nonce, KeyCiphertext: o.Key.Ciphertext, CreatedBy: o.CreatedBy, At: o.CreatedAt}))
}
func (Repository) Object(ctx context.Context, tx db.Querier, id uuid.UUID, lock bool) (app.Object, error) {
	var r attachmentdb.QaliAttachmentObject
	var err error
	if lock {
		r, err = q(tx).LockObject(ctx, id)
	} else {
		r, err = q(tx).Object(ctx, id)
	}
	return object(r), db.MapError(err)
}
func (Repository) MarkReady(ctx context.Context, tx db.Querier, id uuid.UUID, sum string) error {
	return db.MapError(q(tx).MarkReady(ctx, attachmentdb.MarkReadyParams{ID: id, Checksum: sum}))
}
func (Repository) DeleteObject(ctx context.Context, tx db.Querier, id uuid.UUID) error {
	return db.MapError(q(tx).DeleteObject(ctx, id))
}
func (Repository) Referenced(ctx context.Context, tx db.Querier, id uuid.UUID) (bool, error) {
	r, err := q(tx).Referenced(ctx, id)
	return r, db.MapError(err)
}
func (Repository) List(ctx context.Context, tx db.Querier, p, c uuid.UUID, v int32) ([]app.Object, error) {
	rows, err := q(tx).List(ctx, attachmentdb.ListParams{ProjectID: p, CaseID: c, Version: v})
	out := make([]app.Object, 0, len(rows))
	for _, r := range rows {
		out = append(out, object(r))
	}
	return out, db.MapError(err)
}
func (Repository) Linked(ctx context.Context, tx db.Querier, p, c uuid.UUID, v int32, id uuid.UUID) (app.Object, error) {
	r, err := q(tx).Linked(ctx, attachmentdb.LinkedParams{ProjectID: p, CaseID: c, Version: v, ID: id})
	return object(r), db.MapError(err)
}
func (Repository) Copy(ctx context.Context, tx db.Querier, p, c uuid.UUID, from, to int32) error {
	return db.MapError(q(tx).Copy(ctx, attachmentdb.CopyParams{ProjectID: p, CaseID: c, FromVersion: from, ToVersion: to}))
}
func (Repository) Link(ctx context.Context, tx db.Querier, p, c uuid.UUID, v int32, id uuid.UUID) error {
	return db.MapError(q(tx).Link(ctx, attachmentdb.LinkParams{ProjectID: p, CaseID: c, Version: v, ID: id}))
}
func (Repository) Unlink(ctx context.Context, tx db.Querier, p, c uuid.UUID, v int32, id uuid.UUID) error {
	return db.MapError(q(tx).Unlink(ctx, attachmentdb.UnlinkParams{ProjectID: p, CaseID: c, Version: v, ID: id}))
}
func (Repository) Evidence(ctx context.Context, tx db.Querier, p, id uuid.UUID) ([]app.Object, error) {
	rows, err := q(tx).Evidence(ctx, attachmentdb.EvidenceParams{ProjectID: p, AttemptID: id})
	out := make([]app.Object, 0, len(rows))
	for _, r := range rows {
		out = append(out, object(r))
	}
	return out, db.MapError(err)
}
func (Repository) LinkEvidence(ctx context.Context, tx db.Querier, p, id, oid uuid.UUID) error {
	return db.MapError(q(tx).LinkEvidence(ctx, attachmentdb.LinkEvidenceParams{ProjectID: p, AttemptID: id, ObjectID: oid}))
}

func (Repository) Artifact(ctx context.Context, tx db.Querier, p, id uuid.UUID) (app.Object, error) {
	r, err := q(tx).Artifact(ctx, attachmentdb.ArtifactParams{ProjectID: p, ResultID: id})
	return object(r), db.MapError(err)
}
func (Repository) AttachArtifact(ctx context.Context, tx db.Querier, p, id, oid uuid.UUID) error {
	return db.MapError(q(tx).AttachArtifact(ctx, attachmentdb.AttachArtifactParams{ProjectID: p, ResultID: id, ObjectID: oid}))
}
