// Package httpapi implements the generated attachment contract.
package httpapi

import (
	"context"
	"errors"
	"log/slog"
	"mime"
	"net/http"
	"strconv"
	"strings"

	"github.com/google/uuid"

	"github.com/qali-project/qali/internal/attachment/app"
	"github.com/qali-project/qali/internal/attachment/domain"
	identity "github.com/qali-project/qali/internal/identity/app"
	"github.com/qali-project/qali/internal/platform/crypto"
	"github.com/qali-project/qali/internal/platform/httpserver"
	"github.com/qali-project/qali/internal/platform/httpserver/openapi"
	"github.com/qali-project/qali/internal/platform/secret"
	repository "github.com/qali-project/qali/internal/repository/app"
	caseDomain "github.com/qali-project/qali/internal/repository/domain"
	workspace "github.com/qali-project/qali/internal/workspace/app"
)

type Handler struct {
	svc    *app.Service
	logger *slog.Logger
}

func New(svc *app.Service, logger *slog.Logger) *Handler { return &Handler{svc: svc, logger: logger} }
func caller(r *http.Request) workspace.Caller {
	c, _ := identity.CurrentFrom(r.Context())
	return workspace.CallerFrom(c)
}
func meta(r *http.Request) identity.RequestMeta {
	return identity.RequestMeta{IP: httpserver.ClientAddr(r.Context()), RequestID: httpserver.RequestID(r.Context())}
}
func match(raw *string) *int32 {
	if raw == nil || *raw == "" {
		return nil
	}
	n := int32(-1)
	if len(*raw) >= 3 {
		v, err := strconv.ParseInt((*raw)[1:len(*raw)-1], 10, 32)
		if err == nil && v > 0 && *raw == `"`+strconv.FormatInt(v, 10)+`"` {
			n = int32(v)
		}
	}
	return &n
}
func (h *Handler) fail(w http.ResponseWriter, r *http.Request, err error) {
	status, code := http.StatusInternalServerError, "internal_error"
	switch {
	case errors.Is(err, crypto.ErrInvalidToken):
		status, code = http.StatusUnauthorized, "unauthenticated"
	case errors.Is(err, context.Canceled):
		status, code = httpserver.StatusClientClosedRequest, "request_canceled"
	case errors.Is(err, repository.ErrNotFound), errors.Is(err, workspace.ErrNotFound):
		status, code = http.StatusNotFound, "not_found"
	case errors.Is(err, repository.ErrForbidden), errors.Is(err, workspace.ErrForbidden):
		status, code = http.StatusForbidden, "forbidden"
	case errors.Is(err, caseDomain.ErrIfMatchRequired):
		status, code = http.StatusPreconditionRequired, "if_match_required"
	case errors.Is(err, caseDomain.ErrVersionMismatch):
		status, code = http.StatusPreconditionFailed, "version_mismatch"
	case errors.Is(err, domain.ErrInput):
		status, code = http.StatusBadRequest, "invalid_input"
	case errors.Is(err, domain.ErrSize), errors.Is(err, crypto.ErrStreamSize):
		status, code = http.StatusRequestEntityTooLarge, "attachment_size"
	case errors.Is(err, domain.ErrType):
		status, code = http.StatusUnsupportedMediaType, "attachment_type"
	case errors.Is(err, domain.ErrQuota):
		status, code = http.StatusConflict, "attachment_quota"
	case errors.Is(err, caseDomain.ErrArchived), errors.Is(err, repository.ErrState):
		status, code = http.StatusConflict, "state_conflict"
	case errors.Is(err, domain.ErrCapacity):
		status, code = http.StatusTooManyRequests, "upload_capacity"
	}
	if status == http.StatusInternalServerError {
		h.logger.Error("attachment request failed", "request_id", httpserver.RequestID(r.Context()), "cause", err)
	}
	httpserver.WriteProblem(w, r, status, code)
}
func (h *Handler) UploadAttachment(w http.ResponseWriter, r *http.Request, ws, p, id uuid.UUID, params openapi.UploadAttachmentParams) {
	h.upload(w, r, ws, p, id, app.Upload{Name: params.Filename, MediaType: params.MediaType, IfMatch: match(params.IfMatch)})
}
func (h *Handler) UploadEvidence(w http.ResponseWriter, r *http.Request, ws, p, id uuid.UUID, params openapi.UploadEvidenceParams) {
	h.upload(w, r, ws, p, id, app.Upload{Name: params.Filename, MediaType: params.MediaType, Evidence: true})
}
func (h *Handler) ListEvidence(w http.ResponseWriter, r *http.Request, ws, p, id uuid.UUID) {
	rows, err := h.svc.ListEvidence(r.Context(), caller(r), ws, p, id, meta(r))
	if err != nil {
		h.fail(w, r, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	httpserver.WriteJSON(w, http.StatusOK, map[string]any{"items": rows})
}
func (h *Handler) upload(w http.ResponseWriter, r *http.Request, ws, p, id uuid.UUID, in app.Upload) {
	kind, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || kind != "application/octet-stream" {
		httpserver.WriteProblem(w, r, http.StatusUnsupportedMediaType, "attachment_type")
		return
	}
	if r.ContentLength < 0 {
		httpserver.WriteProblem(w, r, http.StatusLengthRequired, "content_length_required")
		return
	}
	in.Size = r.ContentLength
	in.Body = r.Body
	var out app.Created
	if r.Method == http.MethodPut {
		raw := secret.New([]byte(strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")))
		out, err = h.svc.UploadArtifact(r.Context(), raw, id, in, meta(r))
	} else {
		out, err = h.svc.Upload(r.Context(), caller(r), ws, p, id, in, meta(r))
	}
	if err != nil {
		h.fail(w, r, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	if r.Method == http.MethodPut {
		httpserver.WriteJSON(w, http.StatusOK, out.Attachment)
		return
	}
	if in.Evidence {
		httpserver.WriteJSON(w, http.StatusCreated, out.Attachment)
		return
	}
	w.Header().Set("ETag", `"`+strconv.FormatInt(int64(out.CaseVersion), 10)+`"`)
	httpserver.WriteJSON(w, http.StatusCreated, out)
}
func (h *Handler) ListAttachments(w http.ResponseWriter, r *http.Request, ws, p, id uuid.UUID, params openapi.ListAttachmentsParams) {
	out, err := h.svc.List(r.Context(), caller(r), ws, p, id, params.Version, meta(r))
	if err != nil {
		h.fail(w, r, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	httpserver.WriteJSON(w, http.StatusOK, out)
}
func (h *Handler) RemoveAttachment(w http.ResponseWriter, r *http.Request, ws, p, id, oid uuid.UUID, params openapi.RemoveAttachmentParams) {
	version, err := h.svc.Remove(r.Context(), caller(r), ws, p, id, oid, match(params.IfMatch), meta(r))
	if err != nil {
		h.fail(w, r, err)
		return
	}
	w.Header().Set("ETag", `"`+strconv.FormatInt(int64(version), 10)+`"`)
	httpserver.WriteJSON(w, http.StatusOK, openapi.AttachmentRemoved{CaseVersion: version})
}
func (h *Handler) DownloadAttachment(w http.ResponseWriter, r *http.Request, ws, p, id, oid uuid.UUID, params openapi.DownloadAttachmentParams) {
	object, content, err := h.svc.Download(r.Context(), caller(r), ws, p, id, oid, params.Version, meta(r))
	if err != nil {
		h.fail(w, r, err)
		return
	}
	h.stream(w, r, object, content)
}
func (h *Handler) DownloadEvidence(w http.ResponseWriter, r *http.Request, ws, p, id, oid uuid.UUID) {
	object, content, err := h.svc.DownloadEvidence(r.Context(), caller(r), ws, p, id, oid, meta(r))
	if err != nil {
		h.fail(w, r, err)
		return
	}
	h.stream(w, r, object, content)
}
func (h *Handler) stream(w http.ResponseWriter, r *http.Request, object app.Object, content app.Content) {
	defer func() {
		if err := content.Close(); err != nil {
			h.logger.Warn("attachment reader close failed", "cause", err)
		}
	}()
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": object.Name}))
	w.Header().Set("Content-Length", strconv.FormatInt(object.Size, 10))
	w.Header().Set("Cache-Control", "private, no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Security-Policy", "sandbox; default-src 'none'")
	w.Header().Set("Referrer-Policy", "no-referrer")
	if err := content.WriteTo(r.Context(), w); err != nil {
		h.logger.Warn("attachment stream interrupted", "request_id", httpserver.RequestID(r.Context()), "cause", err)
		panic(http.ErrAbortHandler)
	}
}

func (h *Handler) UploadArtifact(w http.ResponseWriter, r *http.Request, id uuid.UUID, params openapi.UploadArtifactParams) {
	h.upload(w, r, uuid.Nil, uuid.Nil, id, app.Upload{Name: params.Filename, MediaType: params.MediaType})
}
func (h *Handler) DownloadArtifact(w http.ResponseWriter, r *http.Request, ws, p, id uuid.UUID) {
	object, content, err := h.svc.DownloadArtifact(r.Context(), caller(r), ws, p, id, meta(r))
	if err != nil {
		h.fail(w, r, err)
		return
	}
	h.stream(w, r, object, content)
}
