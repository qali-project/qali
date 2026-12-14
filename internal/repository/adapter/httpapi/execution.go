package httpapi

import (
	"net/http"

	"github.com/google/uuid"

	"github.com/qali-project/qali/internal/platform/httpserver"
	"github.com/qali-project/qali/internal/platform/httpserver/openapi"
	"github.com/qali-project/qali/internal/repository/domain"
)

func (h *Handler) GetAttempt(w http.ResponseWriter, r *http.Request, ws, p, run, c uuid.UUID, params openapi.GetAttemptParams) {
	out, err := h.svc.GetAttempt(r.Context(), planning(r, ws, p), run, c, params.Sequence)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	httpserver.WriteJSON(w, http.StatusOK, out)
}
func (h *Handler) SubmitAttempt(w http.ResponseWriter, r *http.Request, ws, p, run, c uuid.UUID, params openapi.SubmitAttemptParams) {
	var body openapi.ManualResult
	if !httpserver.DecodeJSON(w, r, &body) {
		return
	}
	in := domain.ManualResult{Status: string(body.Status), DurationMs: body.DurationMs, Comment: body.Comment}
	for _, step := range body.Steps {
		in.Steps = append(in.Steps, domain.StepResult{Status: string(step.Status), Comment: step.Comment})
	}
	out, err := h.svc.SubmitAttempt(r.Context(), planning(r, ws, p), run, c, params.IdempotencyKey, in)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	httpserver.WriteJSON(w, http.StatusCreated, out)
}
func (h *Handler) FileDefect(w http.ResponseWriter, r *http.Request, ws, p, id uuid.UUID) {
	var body openapi.DefectInput
	if !httpserver.DecodeJSON(w, r, &body) {
		return
	}
	out, err := h.svc.FileDefect(r.Context(), planning(r, ws, p), id, body.Title)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	reply(w, http.StatusCreated, out.Version, out)
}
func (h *Handler) ChangeDefect(w http.ResponseWriter, r *http.Request, ws, p, id uuid.UUID, params openapi.ChangeDefectParams) {
	var body openapi.DefectChange
	if !httpserver.DecodeJSON(w, r, &body) {
		return
	}
	out, err := h.svc.ChangeDefect(r.Context(), planning(r, ws, p), id, string(body.State), match(params.IfMatch))
	if err != nil {
		h.fail(w, r, err)
		return
	}
	reply(w, http.StatusOK, out.Version, out)
}
