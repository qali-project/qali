package httpapi

import (
	"net/http"
	"strings"

	"github.com/google/uuid"

	"github.com/qali-project/qali/internal/platform/httpserver"
	"github.com/qali-project/qali/internal/platform/httpserver/openapi"
	"github.com/qali-project/qali/internal/platform/secret"
	"github.com/qali-project/qali/internal/repository/app"
	"github.com/qali-project/qali/internal/repository/domain"
)

func (h *Handler) ListCiCredentials(w http.ResponseWriter, r *http.Request, ws, p uuid.UUID) {
	out, err := h.svc.Credentials(r.Context(), planning(r, ws, p))
	if err != nil {
		h.fail(w, r, err)
		return
	}
	httpserver.WriteJSON(w, http.StatusOK, map[string]any{"items": out})
}
func (h *Handler) IssueCiCredential(w http.ResponseWriter, r *http.Request, ws, p uuid.UUID) {
	defaults := domain.DefaultScopes()
	days := int32(90)
	body := openapi.CiInput{Scopes: &defaults, Days: &days}
	if !httpserver.DecodeJSON(w, r, &body) {
		return
	}
	if body.Scopes == nil || body.Days == nil {
		h.fail(w, r, domain.ErrInvalidInput)
		return
	}
	in := app.CIInput{Name: body.Name, Days: body.Days, Scopes: *body.Scopes}
	h.issue(w, r, ws, p, in, nil)
}
func (h *Handler) RotateCiCredential(w http.ResponseWriter, r *http.Request, ws, p, id uuid.UUID) {
	h.issue(w, r, ws, p, app.CIInput{}, &id)
}
func (h *Handler) issue(w http.ResponseWriter, r *http.Request, ws, p uuid.UUID, in app.CIInput, rotate *uuid.UUID) {
	out, err := h.svc.IssueCI(r.Context(), planning(r, ws, p), in, rotate)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	raw := out.Token.Expose()
	defer clear(raw)
	httpserver.WriteJSON(w, http.StatusCreated, map[string]any{"credential": out.Credential, "token": string(raw)})
}
func (h *Handler) RevokeCiCredential(w http.ResponseWriter, r *http.Request, ws, p, id uuid.UUID) {
	if err := h.svc.RevokeCI(r.Context(), planning(r, ws, p), id); err != nil {
		h.fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
func (h *Handler) ListAutomationRuns(w http.ResponseWriter, r *http.Request, ws, p uuid.UUID, params openapi.ListAutomationRunsParams) {
	out, err := h.svc.AutomationRuns(r.Context(), planning(r, ws, p), page(params.Limit, params.Cursor))
	if err != nil {
		h.fail(w, r, err)
		return
	}
	httpserver.WriteJSON(w, http.StatusOK, out)
}
func (h *Handler) ListAutomationResults(w http.ResponseWriter, r *http.Request, ws, p, id uuid.UUID, params openapi.ListAutomationResultsParams) {
	out, err := h.svc.AutomationResults(r.Context(), planning(r, ws, p), id, page(params.Limit, params.Cursor))
	if err != nil {
		h.fail(w, r, err)
		return
	}
	httpserver.WriteJSON(w, http.StatusOK, out)
}

func (h *Handler) StartAutomation(w http.ResponseWriter, r *http.Request, params openapi.StartAutomationParams) {
	h.automate(w, r, app.AutomationCommand{Operation: "start", Key: params.IdempotencyKey})
}
func (h *Handler) SubmitAutomation(w http.ResponseWriter, r *http.Request, id uuid.UUID, params openapi.SubmitAutomationParams) {
	h.automate(w, r, app.AutomationCommand{Operation: "submit", RunID: id, Key: params.IdempotencyKey})
}
func (h *Handler) HeartbeatAutomation(w http.ResponseWriter, r *http.Request, id uuid.UUID, params openapi.HeartbeatAutomationParams) {
	h.automate(w, r, app.AutomationCommand{Operation: "heartbeat", RunID: id, Key: params.IdempotencyKey})
}
func (h *Handler) CompleteAutomation(w http.ResponseWriter, r *http.Request, id uuid.UUID, params openapi.CompleteAutomationParams) {
	h.automate(w, r, app.AutomationCommand{Operation: "complete", RunID: id, Key: params.IdempotencyKey})
}
func (h *Handler) automate(w http.ResponseWriter, r *http.Request, cmd app.AutomationCommand) {
	raw := secret.New([]byte(strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")))
	c, err := h.svc.AuthenticateCI(r.Context(), raw, meta(r))
	if err != nil {
		h.fail(w, r, err)
		return
	}
	status := http.StatusOK
	switch cmd.Operation {
	case "start":
		var input openapi.AutomationStart
		if !httpserver.DecodeJSON(w, r, &input) {
			return
		}
		cmd.Name = input.Name
		status = http.StatusCreated
	case "submit":
		var batch openapi.AutomationBatch
		if !httpserver.DecodeJSON(w, r, &batch) {
			return
		}
		for _, v := range batch.Results {
			// Missing/null duration is a per-item error. Zero is a valid duration.
			duration := int64(-1)
			if v.DurationMs != nil {
				duration = *v.DurationMs
			}
			cmd.Results = append(cmd.Results, domain.AutomationInput{CaseID: v.CaseId, Name: v.Name, Status: v.Status, DurationMs: duration})
		}
	}
	out, err := h.svc.Automate(r.Context(), c, cmd)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	httpserver.WriteJSON(w, status, out)
}
