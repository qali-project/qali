package httpapi

import (
	"net/http"

	"github.com/google/uuid"

	"github.com/qali-project/qali/internal/authz"
	"github.com/qali-project/qali/internal/platform/httpserver"
	"github.com/qali-project/qali/internal/platform/httpserver/openapi"
	"github.com/qali-project/qali/internal/workspace/app"
)

func projectMatch(raw *string) *int32 {
	version := ifMatch(raw)
	if raw != nil && version != nil && *raw != etag(*version) {
		invalid := int32(-1)
		return &invalid
	}
	return version
}

func (h *Handler) changeProject(w http.ResponseWriter, r *http.Request, ws, id uuid.UUID, action string, raw *string) {
	var in app.ProjectEdit
	if action == "update" {
		var b openapi.ProjectEdit
		if !httpserver.DecodeJSON(w, r, &b) {
			return
		}
		in = app.ProjectEdit{NewProject: app.NewProject{Code: b.Code, Name: b.Name, Visibility: authz.Visibility(b.Visibility)}, Description: b.Description}
	}
	p, e := h.svc.ChangeProject(r.Context(), caller(r), ws, id, action, in, projectMatch(raw), meta(r))
	if e != nil {
		h.fail(w, r, e)
		return
	}
	if action == "delete" {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	w.Header().Set("ETag", etag(p.Version))
	httpserver.WriteJSON(w, http.StatusOK, projectBody(p))
}
func (h *Handler) ReplaceProject(w http.ResponseWriter, r *http.Request, ws, id uuid.UUID, p openapi.ReplaceProjectParams) {
	h.changeProject(w, r, ws, id, "update", p.IfMatch)
}
func (h *Handler) DeleteProject(w http.ResponseWriter, r *http.Request, ws, id uuid.UUID, p openapi.DeleteProjectParams) {
	h.changeProject(w, r, ws, id, "delete", p.IfMatch)
}
func (h *Handler) ArchiveProject(w http.ResponseWriter, r *http.Request, ws, id uuid.UUID, p openapi.ArchiveProjectParams) {
	h.changeProject(w, r, ws, id, "archive", p.IfMatch)
}
func (h *Handler) UnarchiveProject(w http.ResponseWriter, r *http.Request, ws, id uuid.UUID, p openapi.UnarchiveProjectParams) {
	h.changeProject(w, r, ws, id, "unarchive", p.IfMatch)
}
func (h *Handler) RestoreProject(w http.ResponseWriter, r *http.Request, ws, id uuid.UUID, p openapi.RestoreProjectParams) {
	h.changeProject(w, r, ws, id, "restore", p.IfMatch)
}
