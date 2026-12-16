// Package httpapi exposes repository use cases through the generated contract.
package httpapi

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"strconv"
	"strings"

	"github.com/google/uuid"

	identity "github.com/qali-project/qali/internal/identity/app"
	"github.com/qali-project/qali/internal/platform/crypto"
	"github.com/qali-project/qali/internal/platform/db"
	"github.com/qali-project/qali/internal/platform/httpserver"
	"github.com/qali-project/qali/internal/platform/httpserver/openapi"
	"github.com/qali-project/qali/internal/platform/pagination"
	"github.com/qali-project/qali/internal/repository/app"
	"github.com/qali-project/qali/internal/repository/domain"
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
func page(limit *int, cursor *string) workspace.PageRequest {
	p := workspace.PageRequest{Limit: limit}
	if cursor != nil {
		p.Cursor = *cursor
	}
	return p
}
func match(raw *string) *int32 {
	if raw == nil || *raw == "" {
		return nil
	}
	v := int64(-1)
	if len(*raw) >= 3 && strings.HasPrefix(*raw, `"`) && strings.HasSuffix(*raw, `"`) {
		n, e := strconv.ParseInt((*raw)[1:len(*raw)-1], 10, 32)
		if e == nil && n > 0 && strconv.FormatInt(n, 10) == (*raw)[1:len(*raw)-1] {
			v = n
		}
	}
	n := int32(v)
	return &n
}
func reply(w http.ResponseWriter, status int, v int32, body any) {
	w.Header().Set("ETag", `"`+strconv.FormatInt(int64(v), 10)+`"`)
	httpserver.WriteJSON(w, status, body)
}
func (h *Handler) fail(w http.ResponseWriter, r *http.Request, err error) {
	status, code := http.StatusInternalServerError, "internal_error"
	switch {
	case errors.Is(err, app.ErrProvider):
		status, code = http.StatusBadGateway, "provider_unavailable"
	case errors.Is(err, context.Canceled):
		status, code = httpserver.StatusClientClosedRequest, "request_canceled"
	case errors.Is(err, app.ErrNotFound), errors.Is(err, workspace.ErrNotFound), errors.Is(err, db.ErrNotFound):
		status, code = http.StatusNotFound, "not_found"
	case errors.Is(err, crypto.ErrInvalidToken):
		status, code = http.StatusUnauthorized, "unauthenticated"
	case errors.Is(err, workspace.ErrRecentMFARequired):
		status, code = http.StatusForbidden, "recent_mfa_required"
	case errors.Is(err, app.ErrForbidden), errors.Is(err, workspace.ErrForbidden):
		status, code = http.StatusForbidden, "forbidden"
	case errors.Is(err, domain.ErrIfMatchRequired):
		status, code = http.StatusPreconditionRequired, "if_match_required"
	case errors.Is(err, domain.ErrVersionMismatch):
		status, code = http.StatusPreconditionFailed, "version_mismatch"
	case errors.Is(err, domain.ErrInvalidInput), errors.Is(err, pagination.ErrInvalidCursor), errors.Is(err, pagination.ErrInvalidLimit):
		status, code = http.StatusBadRequest, "invalid_input"
	case errors.Is(err, app.ErrReplay):
		status, code = http.StatusConflict, "idempotency_conflict"
	case errors.Is(err, domain.ErrSuiteCycle), errors.Is(err, domain.ErrSuiteDepth), errors.Is(err, domain.ErrArchived), errors.Is(err, domain.ErrNotEmpty), errors.Is(err, app.ErrState), errors.Is(err, db.ErrConflict):
		status, code = http.StatusConflict, "state_conflict"
	}
	if status == http.StatusInternalServerError {
		h.logger.Error("repository request failed", "request_id", httpserver.RequestID(r.Context()), "error", err)
	}
	httpserver.WriteProblem(w, r, status, code)
}
func content(in openapi.CaseContent) domain.Content {
	steps := make([]domain.Step, len(in.Steps))
	for i, s := range in.Steps {
		steps[i] = domain.Step{Action: s.Action, Data: s.Data, ExpectedResult: s.ExpectedResult}
	}
	return domain.Content{SchemaVersion: int(in.SchemaVersion), Title: in.Title, Description: in.Description, Preconditions: in.Preconditions, Status: domain.Status(in.Status), Priority: string(in.Priority), Severity: string(in.Severity), Type: string(in.Type), Tags: in.Tags, Steps: steps}
}
func publicContent(c domain.Content) openapi.CaseContent {
	steps := make([]openapi.CaseStep, len(c.Steps))
	for i, s := range c.Steps {
		steps[i] = openapi.CaseStep{Action: s.Action, Data: s.Data, ExpectedResult: s.ExpectedResult}
	}
	return openapi.CaseContent{SchemaVersion: openapi.CaseContentSchemaVersion(c.SchemaVersion), Title: c.Title, Description: c.Description, Preconditions: c.Preconditions, Status: openapi.CaseContentStatus(c.Status), Priority: openapi.CaseContentPriority(c.Priority), Severity: openapi.CaseContentSeverity(c.Severity), Type: openapi.CaseContentType(c.Type), Tags: c.Tags, Steps: steps}
}

func (h *Handler) ListSuites(w http.ResponseWriter, r *http.Request, ws, p uuid.UUID, params openapi.ListSuitesParams) {
	out, e := h.svc.ListSuites(r.Context(), caller(r), ws, p, params.Deleted != nil && *params.Deleted, page(params.Limit, params.Cursor), meta(r))
	if e != nil {
		h.fail(w, r, e)
		return
	}
	httpserver.WriteJSON(w, http.StatusOK, out)
}
func (h *Handler) GetSuite(w http.ResponseWriter, r *http.Request, ws, p, id uuid.UUID) {
	out, e := h.svc.GetSuite(r.Context(), caller(r), ws, p, id, meta(r))
	if e != nil {
		h.fail(w, r, e)
		return
	}
	reply(w, http.StatusOK, out.Version, out)
}
func (h *Handler) changeSuite(w http.ResponseWriter, r *http.Request, ws, p, id uuid.UUID, action string, raw *string) {
	var in app.SuiteInput
	if action == "create" || action == "update" {
		var b openapi.SuiteInput
		if !httpserver.DecodeJSON(w, r, &b) {
			return
		}
		in = app.SuiteInput{ParentID: b.ParentId, Name: b.Name, Position: b.Position}
	}
	out, e := h.svc.ChangeSuite(r.Context(), caller(r), ws, p, id, action, in, match(raw), meta(r))
	if e != nil {
		h.fail(w, r, e)
		return
	}
	if action == "delete" {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	status := http.StatusOK
	if action == "create" {
		status = http.StatusCreated
	}
	reply(w, status, out.Version, out)
}
func (h *Handler) CreateSuite(w http.ResponseWriter, r *http.Request, ws, p uuid.UUID) {
	h.changeSuite(w, r, ws, p, uuid.Nil, "create", nil)
}
func (h *Handler) ReplaceSuite(w http.ResponseWriter, r *http.Request, ws, p, id uuid.UUID, params openapi.ReplaceSuiteParams) {
	h.changeSuite(w, r, ws, p, id, "update", params.IfMatch)
}
func (h *Handler) DeleteSuite(w http.ResponseWriter, r *http.Request, ws, p, id uuid.UUID, params openapi.DeleteSuiteParams) {
	h.changeSuite(w, r, ws, p, id, "delete", params.IfMatch)
}
func (h *Handler) RestoreSuite(w http.ResponseWriter, r *http.Request, ws, p, id uuid.UUID, params openapi.RestoreSuiteParams) {
	h.changeSuite(w, r, ws, p, id, "restore", params.IfMatch)
}

func (h *Handler) ListCases(w http.ResponseWriter, r *http.Request, ws, p uuid.UUID, params openapi.ListCasesParams) {
	f := app.Filter{Deleted: params.Deleted != nil && *params.Deleted, SuiteID: params.SuiteId}
	if params.Q != nil {
		f.Search = *params.Q
	}
	if params.Tag != nil {
		f.Tag = *params.Tag
	}
	if params.Status != nil {
		f.Status = string(*params.Status)
	}
	out, e := h.svc.ListCases(r.Context(), caller(r), ws, p, f, page(params.Limit, params.Cursor), meta(r))
	if e != nil {
		h.fail(w, r, e)
		return
	}
	httpserver.WriteJSON(w, http.StatusOK, out)
}
func (h *Handler) GetCase(w http.ResponseWriter, r *http.Request, ws, p, id uuid.UUID) {
	out, e := h.svc.GetCase(r.Context(), caller(r), ws, p, id, meta(r))
	if e != nil {
		h.fail(w, r, e)
		return
	}
	reply(w, http.StatusOK, out.Version, out)
}
func (h *Handler) changeCase(w http.ResponseWriter, r *http.Request, ws, p, id, rev uuid.UUID, action string, raw *string) {
	var in app.CaseInput
	if action == "create" || action == "update" {
		var b openapi.CaseInput
		if !httpserver.DecodeJSON(w, r, &b) {
			return
		}
		in = app.CaseInput{SuiteID: b.SuiteId, Position: b.Position, Content: content(b.Content)}
	}
	out, e := h.svc.ChangeCase(r.Context(), caller(r), ws, p, id, action, in, rev, match(raw), meta(r))
	if e != nil {
		h.fail(w, r, e)
		return
	}
	if action == "delete" {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	status := http.StatusOK
	if action == "create" {
		status = http.StatusCreated
	}
	reply(w, status, out.Version, out)
}
func (h *Handler) CreateCase(w http.ResponseWriter, r *http.Request, ws, p uuid.UUID) {
	h.changeCase(w, r, ws, p, uuid.Nil, uuid.Nil, "create", nil)
}
func (h *Handler) ReplaceCase(w http.ResponseWriter, r *http.Request, ws, p, id uuid.UUID, params openapi.ReplaceCaseParams) {
	h.changeCase(w, r, ws, p, id, uuid.Nil, "update", params.IfMatch)
}
func (h *Handler) DeleteCase(w http.ResponseWriter, r *http.Request, ws, p, id uuid.UUID, params openapi.DeleteCaseParams) {
	h.changeCase(w, r, ws, p, id, uuid.Nil, "delete", params.IfMatch)
}
func (h *Handler) RestoreCase(w http.ResponseWriter, r *http.Request, ws, p, id uuid.UUID, params openapi.RestoreCaseParams) {
	h.changeCase(w, r, ws, p, id, uuid.Nil, "restore", params.IfMatch)
}
func (h *Handler) RestoreCaseRevision(w http.ResponseWriter, r *http.Request, ws, p, id, rev uuid.UUID, params openapi.RestoreCaseRevisionParams) {
	h.changeCase(w, r, ws, p, id, rev, "revision_restore", params.IfMatch)
}
func (h *Handler) ListCaseRevisions(w http.ResponseWriter, r *http.Request, ws, p, id uuid.UUID, params openapi.ListCaseRevisionsParams) {
	out, e := h.svc.Revisions(r.Context(), caller(r), ws, p, id, page(params.Limit, params.Cursor), meta(r))
	if e != nil {
		h.fail(w, r, e)
		return
	}
	items := make([]openapi.CaseRevision, 0, len(out.Items))
	for _, v := range out.Items {
		items = append(items, openapi.CaseRevision{Id: v.ID, Version: v.Version, Content: publicContent(v.Content), CreatedBy: v.CreatedBy, CreatedAt: v.CreatedAt, Change: v.Change})
	}
	httpserver.WriteJSON(w, http.StatusOK, openapi.CaseRevisionList{Items: items, NextCursor: out.NextCursor})
}
