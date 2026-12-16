package httpapi

import (
	"io"
	"mime"
	"net/http"

	"github.com/google/uuid"

	"github.com/qali-project/qali/internal/platform/httpserver"
	"github.com/qali-project/qali/internal/platform/httpserver/openapi"
	"github.com/qali-project/qali/internal/platform/secret"
	"github.com/qali-project/qali/internal/repository/app"
)

func (h *Handler) ListIntegrations(w http.ResponseWriter, r *http.Request, ws, p uuid.UUID) {
	out, err := h.svc.Integrations(r.Context(), planning(r, ws, p))
	if err != nil {
		h.fail(w, r, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	httpserver.WriteJSON(w, http.StatusOK, out)
}
func (h *Handler) manageIntegration(w http.ResponseWriter, r *http.Request, ws, p, id uuid.UUID, action string, c app.Connection) {
	if err := h.svc.ManageIntegration(r.Context(), planning(r, ws, p), action, id, c); err != nil {
		h.fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
func credential(value *string) secret.Value { return secret.New([]byte(filterValue(value))) }

func (h *Handler) InstallIntegration(w http.ResponseWriter, r *http.Request, ws, p uuid.UUID) {
	var in openapi.InstallationInput
	if !httpserver.DecodeJSON(w, r, &in) {
		return
	}
	h.manageIntegration(w, r, ws, p, uuid.Nil, "install", app.Connection{Kind: in.Kind, Destination: in.Destination, ProjectKey: filterValue(in.ProjectKey), IssueType: filterValue(in.IssueType), Secret: credential(in.Secret), CallbackKey: credential(in.CallbackKey)})
}
func (h *Handler) RotateIntegration(w http.ResponseWriter, r *http.Request, ws, p, id uuid.UUID) {
	var in openapi.IntegrationRotation
	if !httpserver.DecodeJSON(w, r, &in) {
		return
	}
	h.manageIntegration(w, r, ws, p, id, "rotate_secret", app.Connection{Secret: credential(in.Secret), CallbackKey: credential(in.CallbackKey)})
}
func (h *Handler) RemoveIntegration(w http.ResponseWriter, r *http.Request, ws, p, id uuid.UUID) {
	h.manageIntegration(w, r, ws, p, id, "remove", app.Connection{})
}
func (h *Handler) RetryDelivery(w http.ResponseWriter, r *http.Request, ws, p, id uuid.UUID) {
	h.manageIntegration(w, r, ws, p, id, "retry_delivery", app.Connection{})
}
func (h *Handler) JiraIssue(w http.ResponseWriter, r *http.Request, ws, p, attempt uuid.UUID) {
	var in openapi.JiraCommand
	if !httpserver.DecodeJSON(w, r, &in) {
		return
	}
	out, err := h.svc.Jira(r.Context(), planning(r, ws, p), attempt, in.Action, filterValue(in.IssueKey))
	if err != nil {
		h.fail(w, r, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	httpserver.WriteJSON(w, http.StatusOK, out)
}
func (h *Handler) JiraCallback(w http.ResponseWriter, r *http.Request, ws, p, id uuid.UUID) {
	media, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || media != "application/json" {
		httpserver.WriteProblem(w, r, 415, "unsupported_media_type")
		return
	}
	b, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 4096))
	if err != nil {
		httpserver.WriteBodyError(w, r, err)
		return
	}
	if err = h.svc.Callback(r.Context(), ws, p, id, r.Header.Get("Authorization"), b); err != nil {
		h.fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
