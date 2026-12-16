// Package app orchestrates authorized, encrypted attachment operations.
package app

import (
	"context"
	"io"
	"time"

	"github.com/google/uuid"

	"github.com/qali-project/qali/internal/platform/crypto"
	"github.com/qali-project/qali/internal/platform/db"
	"github.com/qali-project/qali/internal/platform/secret"
)

type Content interface {
	WriteTo(context.Context, io.Writer) error
	Close() error
}
type Blobs interface {
	Put(context.Context, uuid.UUID, uuid.UUID, secret.Value, io.Reader, int64) ([32]byte, error)
	Open(context.Context, uuid.UUID, uuid.UUID, secret.Value, int64, [32]byte) (Content, error)
	Remove(context.Context, uuid.UUID, uuid.UUID) error
}
type Object struct {
	ID        uuid.UUID     `json:"id"`
	Name      string        `json:"name"`
	MediaType string        `json:"mediaType"`
	Size      int64         `json:"size"`
	Checksum  string        `json:"checksum"`
	CreatedBy uuid.UUID     `json:"createdBy"`
	CreatedAt time.Time     `json:"createdAt"`
	State     string        `json:"-"`
	Key       crypto.Sealed `json:"-"`
}
type Repository interface {
	Artifact(context.Context, db.Querier, uuid.UUID, uuid.UUID) (Object, error)
	AttachArtifact(context.Context, db.Querier, uuid.UUID, uuid.UUID, uuid.UUID) error
	Evidence(context.Context, db.Querier, uuid.UUID, uuid.UUID) ([]Object, error)
	LinkEvidence(context.Context, db.Querier, uuid.UUID, uuid.UUID, uuid.UUID) error
	ReserveQuota(context.Context, db.Querier, int64, int64) error
	ReleaseQuota(context.Context, db.Querier, int64) error
	WorkspaceKey(context.Context, db.Querier) (crypto.WrappedDEK, error)
	InsertWorkspaceKey(context.Context, db.Querier, crypto.WrappedDEK, time.Time) error
	InsertObject(context.Context, db.Querier, Object) error
	Object(context.Context, db.Querier, uuid.UUID, bool) (Object, error)
	MarkReady(context.Context, db.Querier, uuid.UUID, string) error
	DeleteObject(context.Context, db.Querier, uuid.UUID) error
	Referenced(context.Context, db.Querier, uuid.UUID) (bool, error)
	List(context.Context, db.Querier, uuid.UUID, uuid.UUID, int32) ([]Object, error)
	Linked(context.Context, db.Querier, uuid.UUID, uuid.UUID, int32, uuid.UUID) (Object, error)
	Copy(context.Context, db.Querier, uuid.UUID, uuid.UUID, int32, int32) error
	Link(context.Context, db.Querier, uuid.UUID, uuid.UUID, int32, uuid.UUID) error
	Unlink(context.Context, db.Querier, uuid.UUID, uuid.UUID, int32, uuid.UUID) error
}
