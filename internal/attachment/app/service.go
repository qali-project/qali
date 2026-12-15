package app

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"log/slog"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/qali-project/qali/internal/attachment/domain"
	identity "github.com/qali-project/qali/internal/identity/app"
	"github.com/qali-project/qali/internal/platform/audit"
	"github.com/qali-project/qali/internal/platform/clock"
	"github.com/qali-project/qali/internal/platform/crypto"
	"github.com/qali-project/qali/internal/platform/db"
	"github.com/qali-project/qali/internal/platform/jobs"
	"github.com/qali-project/qali/internal/platform/secret"
	repository "github.com/qali-project/qali/internal/repository/app"
	workspace "github.com/qali-project/qali/internal/workspace/app"
)

type Cases interface {
	AuthenticateCI(context.Context, secret.Value, identity.RequestMeta) (repository.CIPrincipal, error)
	ArtifactWrite(context.Context, db.Querier, repository.CIPrincipal, uuid.UUID, bool) error
	ArtifactRead(context.Context, db.Querier, workspace.Caller, uuid.UUID, uuid.UUID) error
	EvidenceAccess(context.Context, db.Querier, workspace.Caller, uuid.UUID, uuid.UUID, bool, bool) error
	AssetContext(context.Context, db.Querier, workspace.Caller, uuid.UUID, uuid.UUID, bool) (repository.AssetAccess, error)
	AppendAssetRevision(context.Context, *db.WriteTx, workspace.Caller, uuid.UUID, uuid.UUID, *int32) (repository.Case, error)
}
type Config struct {
	Store                    *db.Store
	Repo                     Repository
	Blobs                    Blobs
	Cases                    Cases
	Keys                     *crypto.Keyring
	Jobs                     *jobs.Queue
	Clock                    clock.Clock
	NewID                    func() (uuid.UUID, error)
	MaxFileBytes, QuotaBytes int64
	Logger                   *slog.Logger
}
type Service struct {
	cfg     Config
	uploads chan struct{}
}

func New(cfg Config) *Service {
	if cfg.MaxFileBytes == 0 {
		cfg.MaxFileBytes = domain.DefaultFileBytes
	}
	if cfg.QuotaBytes == 0 {
		cfg.QuotaBytes = domain.DefaultQuotaBytes
	}
	if cfg.Logger == nil {
		cfg.Logger = slog.Default()
	}
	return &Service{cfg: cfg, uploads: make(chan struct{}, 4)}
}

type Upload struct {
	ci              *repository.CIPrincipal
	Name, MediaType string
	Evidence        bool
	Size            int64
	Body            io.Reader
	IfMatch         *int32
}
type Created struct {
	Attachment  Object `json:"attachment"`
	CaseVersion int32  `json:"caseVersion"`
}
type Listing struct {
	Items        []Object `json:"items"`
	CaseVersion  int32    `json:"caseVersion"`
	MaxFileBytes int64    `json:"maxFileBytes"`
}
type CleanupPayload struct {
	ObjectID uuid.UUID `json:"objectId"`
}

func requestScope(ws uuid.UUID, c workspace.Caller, m identity.RequestMeta) (db.Scope, error) {
	if ws == uuid.Nil || c.UserID == uuid.Nil {
		return db.Scope{}, repository.ErrNotFound
	}
	return db.WorkspaceScope(ws, audit.Actor{Type: audit.ActorUser, ID: c.UserID.String()}, db.RequestInfo{RequestID: m.RequestID, SourceIP: m.IP})
}
func keyContext(ws, id uuid.UUID) crypto.Context {
	return crypto.Context{WorkspaceID: ws.String(), OwnerType: "attachment", OwnerID: id.String(), SecretType: "object_key", SchemaVersion: 1}
}
func missing(err error) error {
	if errors.Is(err, db.ErrNotFound) {
		return repository.ErrNotFound
	}
	return err
}

// Upload reserves bounded quota before streaming and publishes a reference only
// after a second authorization/version check. No database lock spans body reads.
func (s *Service) Upload(ctx context.Context, c workspace.Caller, ws, p, id uuid.UUID, in Upload, m identity.RequestMeta) (Created, error) {
	select {
	case s.uploads <- struct{}{}:
		defer func() { <-s.uploads }()
	default:
		return Created{}, domain.ErrCapacity
	}
	sc, err := requestScope(ws, c, m)
	if in.ci != nil {
		sc, err = in.ci.Scope()
	}
	if err != nil {
		return Created{}, err
	}
	var existing Object
	err = s.cfg.Store.Read(ctx, sc, func(ctx context.Context, q db.Querier) error {
		if in.ci != nil {
			if e := s.cfg.Cases.ArtifactWrite(ctx, q, *in.ci, id, false); e != nil {
				return e
			}
			var e error
			existing, e = s.cfg.Repo.Artifact(ctx, q, p, id)
			if errors.Is(e, db.ErrNotFound) {
				return nil
			}
			return e
		}
		if in.Evidence {
			return s.cfg.Cases.EvidenceAccess(ctx, q, c, p, id, true, false)
		}
		a, e := s.cfg.Cases.AssetContext(ctx, q, c, p, id, false)
		if e != nil {
			return e
		}
		if e := a.CheckWrite(); e != nil {
			return e
		}
		return a.CheckVersion(in.IfMatch)
	})
	if err != nil {
		return Created{}, err
	}
	if in.Size <= 0 || in.Size > s.cfg.MaxFileBytes || in.Size > crypto.MaxStreamBytes {
		return Created{}, domain.ErrSize
	}
	if existing.ID != uuid.Nil {
		if existing.Size != in.Size || existing.Name != in.Name || existing.MediaType != in.MediaType {
			return Created{}, repository.ErrState
		}
		hash := sha256.New()
		if n, e := io.Copy(hash, io.LimitReader(in.Body, in.Size+1)); e != nil || n != in.Size || existing.Checksum != hex.EncodeToString(hash.Sum(nil)) {
			return Created{}, repository.ErrState
		}
		return Created{Attachment: existing}, nil
	}
	prefix := make([]byte, min(in.Size, 512))
	if _, err := io.ReadFull(in.Body, prefix); err != nil {
		return Created{}, domain.ErrSize
	}
	media, err := domain.Validate(in.Name, in.MediaType, prefix, in.Size, s.cfg.MaxFileBytes)
	if err != nil {
		return Created{}, err
	}
	oid, err := s.cfg.NewID()
	if err != nil {
		return Created{}, err
	}
	raw := make([]byte, 32)
	defer clear(raw)
	if _, err := rand.Read(raw); err != nil {
		return Created{}, err
	}
	objectKey := secret.New(raw)
	object := Object{ID: oid, Name: in.Name, MediaType: media, Size: in.Size, CreatedBy: c.UserID, CreatedAt: s.cfg.Clock.Now(), State: "pending"}
	err = s.cfg.Store.Write(ctx, sc, func(ctx context.Context, tx *db.WriteTx) error {
		if e := s.checkUpload(ctx, tx, c, p, id, in); e != nil {
			return e
		}
		if e := s.cfg.Repo.ReserveQuota(ctx, tx, in.Size, s.cfg.QuotaBytes); e != nil {
			return e
		}
		key, e := s.cfg.Repo.WorkspaceKey(ctx, tx)
		if errors.Is(e, db.ErrNotFound) {
			key, e = s.cfg.Keys.NewDEK(ws.String())
			if e == nil {
				e = s.cfg.Repo.InsertWorkspaceKey(ctx, tx, key, object.CreatedAt)
			}
		}
		if e != nil {
			return e
		}
		object.Key, e = s.cfg.Keys.Seal(key, keyContext(ws, oid), objectKey)
		if e != nil {
			return e
		}
		if e := s.cfg.Repo.InsertObject(ctx, tx, object); e != nil {
			return e
		}
		if _, _, e := s.cfg.Jobs.Enqueue(ctx, tx, jobs.EnqueueParams{Kind: "attachments.cleanup", Payload: CleanupPayload{ObjectID: oid}, WorkspaceID: &ws, RunAt: object.CreatedAt.Add(domain.OrphanTTL), IdempotencyKey: "attachment/" + oid.String()}); e != nil {
			return e
		}
		return tx.Audit(ctx, audit.Entry{Action: "attachment.reserve", TargetType: "attachment", TargetID: oid.String(), Outcome: audit.Success, Metadata: map[string]any{"bytes": in.Size}})
	})
	if err != nil {
		return Created{}, err
	}
	published := false
	defer func() {
		if !published {
			cleanupCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
			defer cancel()
			if e := s.cleanup(cleanupCtx, ws, oid, true); e != nil {
				s.cfg.Logger.Warn("attachment cleanup deferred", "object_id", oid.String(), "cause", e)
			}
		}
	}()
	sum, err := s.cfg.Blobs.Put(ctx, ws, oid, objectKey, io.MultiReader(bytes.NewReader(prefix), in.Body), in.Size)
	if err != nil {
		return Created{}, err
	}
	object.Checksum = hex.EncodeToString(sum[:])
	var out Created
	err = s.cfg.Store.Write(ctx, sc, func(ctx context.Context, tx *db.WriteTx) error {
		if e := s.checkUpload(ctx, tx, c, p, id, in); e != nil {
			return e
		}
		stored, e := s.cfg.Repo.Object(ctx, tx, oid, true)
		if e != nil {
			return e
		}
		if stored.State != "pending" || !s.cfg.Clock.Now().Before(stored.CreatedAt.Add(domain.OrphanTTL)) {
			return repository.ErrState
		}
		if in.ci != nil {
			prev, e := s.cfg.Repo.Artifact(ctx, tx, p, id)
			if e == nil {
				if prev.Checksum != object.Checksum || prev.Name != object.Name || prev.MediaType != object.MediaType {
					return repository.ErrState
				}
				out.Attachment = prev
				return tx.Audit(ctx, audit.Entry{Action: "artifact.replay", TargetType: "attachment", TargetID: prev.ID.String(), Outcome: audit.Success})
			}
			if !errors.Is(e, db.ErrNotFound) {
				return e
			}
			if e := s.cfg.Repo.MarkReady(ctx, tx, oid, object.Checksum); e != nil {
				return e
			}
			if e := s.cfg.Repo.AttachArtifact(ctx, tx, p, id, oid); e != nil {
				return e
			}
			object.State = "ready"
			out.Attachment = object
			return tx.Audit(ctx, audit.Entry{Action: "artifact.upload", TargetType: "attachment", TargetID: oid.String(), Outcome: audit.Success, Metadata: map[string]any{"bytes": in.Size}})
		}
		if in.Evidence {
			if e := s.cfg.Repo.MarkReady(ctx, tx, oid, object.Checksum); e != nil {
				return e
			}
			if e := s.cfg.Repo.LinkEvidence(ctx, tx, p, id, oid); e != nil {
				return e
			}
			object.State = "ready"
			out.Attachment = object
			return tx.Audit(ctx, audit.Entry{Action: "result.attach", TargetType: "attachment", TargetID: oid.String(), Outcome: audit.Success, Metadata: map[string]any{"attempt_id": id.String(), "bytes": in.Size}})
		}
		current, e := s.cfg.Cases.AppendAssetRevision(ctx, tx, c, p, id, in.IfMatch)
		if e != nil {
			return e
		}
		if e := s.cfg.Repo.MarkReady(ctx, tx, oid, object.Checksum); e != nil {
			return e
		}
		if e := s.cfg.Repo.Link(ctx, tx, p, id, current.Version, oid); e != nil {
			return e
		}
		object.State = "ready"
		out = Created{Attachment: object, CaseVersion: current.Version}
		return tx.Audit(ctx, audit.Entry{Action: "attachment.upload", TargetType: "attachment", TargetID: oid.String(), Outcome: audit.Success, Metadata: map[string]any{"case_id": id.String(), "version": current.Version, "bytes": in.Size}})
	})
	if err != nil {
		return Created{}, err
	}
	published = out.Attachment.ID == oid
	return out, nil
}

func selectedVersion(current int32, version *int32) (int32, error) {
	if version == nil {
		return current, nil
	}
	if *version < 1 || *version > current {
		return 0, repository.ErrNotFound
	}
	return *version, nil
}
func (s *Service) List(ctx context.Context, c workspace.Caller, ws, p, id uuid.UUID, version *int32, m identity.RequestMeta) (Listing, error) {
	sc, err := requestScope(ws, c, m)
	if err != nil {
		return Listing{}, err
	}
	out := Listing{MaxFileBytes: s.cfg.MaxFileBytes}
	err = s.cfg.Store.Read(ctx, sc, func(ctx context.Context, q db.Querier) error {
		a, e := s.cfg.Cases.AssetContext(ctx, q, c, p, id, false)
		if e != nil {
			return e
		}
		v, e := selectedVersion(a.Case.Version, version)
		if e != nil {
			return e
		}
		out.CaseVersion = a.Case.Version
		out.Items, e = s.cfg.Repo.List(ctx, q, p, id, v)
		return e
	})
	return out, err
}
func (s *Service) Download(ctx context.Context, c workspace.Caller, ws, p, id, oid uuid.UUID, version *int32, m identity.RequestMeta) (Object, Content, error) {
	return s.download(ctx, c, ws, p, id, oid, version, m, "case")
}
func (s *Service) DownloadEvidence(ctx context.Context, c workspace.Caller, ws, p, id, oid uuid.UUID, m identity.RequestMeta) (Object, Content, error) {
	return s.download(ctx, c, ws, p, id, oid, nil, m, "evidence")
}
func (s *Service) download(ctx context.Context, c workspace.Caller, ws, p, id, oid uuid.UUID, version *int32, m identity.RequestMeta, kind string) (Object, Content, error) {
	sc, err := requestScope(ws, c, m)
	if err != nil {
		return Object{}, nil, err
	}
	var object Object
	var key secret.Value
	err = s.cfg.Store.Read(ctx, sc, func(ctx context.Context, q db.Querier) error {
		if kind == "artifact" {
			if err := s.cfg.Cases.ArtifactRead(ctx, q, c, p, id); err != nil {
				return err
			}
			var e error
			object, e = s.cfg.Repo.Artifact(ctx, q, p, id)
			if e != nil {
				return missing(e)
			}
			oid = object.ID
		} else if kind == "evidence" {
			rows, e := s.evidence(ctx, q, c, p, id)
			if e != nil {
				return e
			}
			for _, o := range rows {
				if o.ID == oid {
					object = o
					break
				}
			}
			if object.ID == uuid.Nil {
				return repository.ErrNotFound
			}
		} else {
			a, e := s.cfg.Cases.AssetContext(ctx, q, c, p, id, false)
			if e != nil {
				return e
			}
			v, e := selectedVersion(a.Case.Version, version)
			if e != nil {
				return e
			}
			object, e = s.cfg.Repo.Linked(ctx, q, p, id, v, oid)
			if e != nil {
				return missing(e)
			}
		}
		workspaceKey, e := s.cfg.Repo.WorkspaceKey(ctx, q)
		if e != nil {
			return e
		}
		key, e = s.cfg.Keys.Open(workspaceKey, keyContext(ws, oid), object.Key)
		return e
	})
	if err != nil {
		return Object{}, nil, err
	}
	raw, err := hex.DecodeString(object.Checksum)
	if err != nil || len(raw) != 32 {
		return Object{}, nil, crypto.ErrDecrypt
	}
	var sum [32]byte
	copy(sum[:], raw)
	content, err := s.cfg.Blobs.Open(ctx, ws, oid, key, object.Size, sum)
	return object, content, err
}
func (s *Service) Remove(ctx context.Context, c workspace.Caller, ws, p, id, oid uuid.UUID, match *int32, m identity.RequestMeta) (int32, error) {
	sc, err := requestScope(ws, c, m)
	if err != nil {
		return 0, err
	}
	var version int32
	err = s.cfg.Store.Write(ctx, sc, func(ctx context.Context, tx *db.WriteTx) error {
		a, e := s.cfg.Cases.AssetContext(ctx, tx, c, p, id, true)
		if e != nil {
			return e
		}
		if e := a.CheckVersion(match); e != nil {
			return e
		}
		if _, e := s.cfg.Repo.Linked(ctx, tx, p, id, a.Case.Version, oid); e != nil {
			return missing(e)
		}
		current, e := s.cfg.Cases.AppendAssetRevision(ctx, tx, c, p, id, match)
		if e != nil {
			return e
		}
		version = current.Version
		if e := s.cfg.Repo.Unlink(ctx, tx, p, id, version, oid); e != nil {
			return e
		}
		return tx.Audit(ctx, audit.Entry{Action: "attachment.unlink", TargetType: "attachment", TargetID: oid.String(), Outcome: audit.Success, Metadata: map[string]any{"case_id": id.String(), "version": version}})
	})
	return version, err
}

func (s *Service) Cleanup(ctx context.Context, ws, id uuid.UUID) error {
	return s.cleanup(ctx, ws, id, false)
}
func (s *Service) cleanup(ctx context.Context, ws, id uuid.UUID, abort bool) error {
	sc, err := db.WorkspaceScope(ws, audit.Actor{Type: audit.ActorSystem, ID: "attachment-cleanup"}, db.RequestInfo{})
	if err != nil {
		return err
	}
	return s.cfg.Store.Write(ctx, sc, func(ctx context.Context, tx *db.WriteTx) error {
		removed := false
		object, e := s.cfg.Repo.Object(ctx, tx, id, true)
		if e != nil && !errors.Is(e, db.ErrNotFound) {
			return e
		}
		if e == nil && ((abort && object.State == "pending") || !s.cfg.Clock.Now().Before(object.CreatedAt.Add(domain.OrphanTTL))) {
			refs, e := s.cfg.Repo.Referenced(ctx, tx, id)
			if e != nil {
				return e
			}
			if !refs {
				if e := s.cfg.Repo.DeleteObject(ctx, tx, id); e != nil {
					return e
				}
				// FK checks run before bytes are removed, including reference types
				// introduced by later modules. A storage error rolls metadata back.
				if e := s.cfg.Blobs.Remove(ctx, ws, id); e != nil {
					return e
				}
				if e := s.cfg.Repo.ReleaseQuota(ctx, tx, object.Size); e != nil {
					return e
				}
				removed = true
			}
		}
		return tx.Audit(ctx, audit.Entry{Action: "attachment.cleanup", TargetType: "attachment", TargetID: id.String(), Outcome: audit.Success, Metadata: map[string]any{"removed": removed}})
	})
}

func (s *Service) checkUpload(ctx context.Context, tx *db.WriteTx, c workspace.Caller, p, id uuid.UUID, in Upload) error {
	if in.ci != nil {
		return s.cfg.Cases.ArtifactWrite(ctx, tx, *in.ci, id, true)
	}
	var links []Object
	var err error
	if in.Evidence {
		if err := s.cfg.Cases.EvidenceAccess(ctx, tx, c, p, id, true, true); err != nil {
			return err
		}
		links, err = s.cfg.Repo.Evidence(ctx, tx, p, id)
	} else {
		a, e := s.cfg.Cases.AssetContext(ctx, tx, c, p, id, true)
		if e != nil {
			return e
		}
		if e := a.CheckVersion(in.IfMatch); e != nil {
			return e
		}
		links, err = s.cfg.Repo.List(ctx, tx, p, id, a.Case.Version)
	}
	if err != nil {
		return err
	}
	if len(links) >= domain.MaxPerCase {
		return domain.ErrQuota
	}
	return nil
}

func (s *Service) evidence(ctx context.Context, q db.Querier, c workspace.Caller, p, id uuid.UUID) ([]Object, error) {
	if err := s.cfg.Cases.EvidenceAccess(ctx, q, c, p, id, false, false); err != nil {
		return nil, err
	}
	return s.cfg.Repo.Evidence(ctx, q, p, id)
}
func (s *Service) ListEvidence(ctx context.Context, c workspace.Caller, ws, p, id uuid.UUID, m identity.RequestMeta) ([]Object, error) {
	sc, err := requestScope(ws, c, m)
	if err != nil {
		return nil, err
	}
	var rows []Object
	err = s.cfg.Store.Read(ctx, sc, func(ctx context.Context, q db.Querier) error {
		var e error
		rows, e = s.evidence(ctx, q, c, p, id)
		return e
	})
	return rows, err
}

func (s *Service) UploadArtifact(ctx context.Context, raw secret.Value, id uuid.UUID, in Upload, m identity.RequestMeta) (Created, error) {
	ci, err := s.cfg.Cases.AuthenticateCI(ctx, raw, m)
	if err != nil {
		return Created{}, err
	}
	if strings.Contains(in.Name, "qali_ci_") {
		return Created{}, domain.ErrInput
	}
	in.ci = &ci
	return s.Upload(ctx, workspace.Caller{UserID: ci.Holder()}, ci.Workspace(), ci.Project(), id, in, m)
}
func (s *Service) DownloadArtifact(ctx context.Context, c workspace.Caller, ws, p, id uuid.UUID, m identity.RequestMeta) (Object, Content, error) {
	return s.download(ctx, c, ws, p, id, uuid.Nil, nil, m, "artifact")
}
