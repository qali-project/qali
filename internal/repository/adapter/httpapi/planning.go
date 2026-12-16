package httpapi

import (
	"net/http"

	"github.com/google/uuid"

	"github.com/qali-project/qali/internal/platform/httpserver"
	"github.com/qali-project/qali/internal/platform/httpserver/openapi"
	"github.com/qali-project/qali/internal/repository/app"
)

func planning(r *http.Request, ws, p uuid.UUID) app.PlanningRequest {
	return app.PlanningRequest{Caller: caller(r), Workspace: ws, Project: p, Meta: meta(r)}
}

func (h *Handler) templateReply(w http.ResponseWriter, r *http.Request, out app.Template, err error, status int) {
	if err != nil {
		h.fail(w, r, err)
		return
	}
	if status == http.StatusNoContent {
		w.WriteHeader(status)
		return
	}
	reply(w, status, out.Version, out)
}

func (h *Handler) ListPlans(w http.ResponseWriter, r *http.Request, ws, p uuid.UUID, params openapi.ListPlansParams) {
	out, err := h.svc.Templates(r.Context(), planning(r, ws, p), "plan", page(params.Limit, params.Cursor))
	if err != nil {
		h.fail(w, r, err)
		return
	}
	httpserver.WriteJSON(w, http.StatusOK, out)
}

func (h *Handler) GetPlan(w http.ResponseWriter, r *http.Request, ws, p, id uuid.UUID) {
	out, err := h.svc.GetTemplate(r.Context(), planning(r, ws, p), "plan", id)
	h.templateReply(w, r, out, err, http.StatusOK)
}

func (h *Handler) CreatePlan(w http.ResponseWriter, r *http.Request, ws, p uuid.UUID) {
	var body openapi.PlanInput
	if !httpserver.DecodeJSON(w, r, &body) {
		return
	}
	in := app.Template{Name: body.Name, CaseIDs: body.CaseIds}
	out, err := h.svc.ChangeTemplate(r.Context(), planning(r, ws, p), "plan", "create", in, nil)
	h.templateReply(w, r, out, err, http.StatusCreated)
}

func (h *Handler) ReplacePlan(w http.ResponseWriter, r *http.Request, ws, p, id uuid.UUID, params openapi.ReplacePlanParams) {
	var body openapi.PlanInput
	if !httpserver.DecodeJSON(w, r, &body) {
		return
	}
	in := app.Template{ID: id, Name: body.Name, CaseIDs: body.CaseIds}
	out, err := h.svc.ChangeTemplate(r.Context(), planning(r, ws, p), "plan", "update", in, match(params.IfMatch))
	h.templateReply(w, r, out, err, http.StatusOK)
}

func (h *Handler) DeletePlan(w http.ResponseWriter, r *http.Request, ws, p, id uuid.UUID, params openapi.DeletePlanParams) {

	in := app.Template{ID: id}
	out, err := h.svc.ChangeTemplate(r.Context(), planning(r, ws, p), "plan", "delete", in, match(params.IfMatch))
	h.templateReply(w, r, out, err, http.StatusNoContent)
}

func (h *Handler) ListEnvironments(w http.ResponseWriter, r *http.Request, ws, p uuid.UUID, params openapi.ListEnvironmentsParams) {
	out, err := h.svc.Templates(r.Context(), planning(r, ws, p), "environment", page(params.Limit, params.Cursor))
	if err != nil {
		h.fail(w, r, err)
		return
	}
	httpserver.WriteJSON(w, http.StatusOK, out)
}

func (h *Handler) GetEnvironment(w http.ResponseWriter, r *http.Request, ws, p, id uuid.UUID) {
	out, err := h.svc.GetTemplate(r.Context(), planning(r, ws, p), "environment", id)
	h.templateReply(w, r, out, err, http.StatusOK)
}

func (h *Handler) CreateEnvironment(w http.ResponseWriter, r *http.Request, ws, p uuid.UUID) {
	var body openapi.EnvironmentInput
	if !httpserver.DecodeJSON(w, r, &body) {
		return
	}
	in := app.Template{Name: body.Name}
	out, err := h.svc.ChangeTemplate(r.Context(), planning(r, ws, p), "environment", "create", in, nil)
	h.templateReply(w, r, out, err, http.StatusCreated)
}

func (h *Handler) ReplaceEnvironment(w http.ResponseWriter, r *http.Request, ws, p, id uuid.UUID, params openapi.ReplaceEnvironmentParams) {
	var body openapi.EnvironmentInput
	if !httpserver.DecodeJSON(w, r, &body) {
		return
	}
	in := app.Template{ID: id, Name: body.Name}
	out, err := h.svc.ChangeTemplate(r.Context(), planning(r, ws, p), "environment", "update", in, match(params.IfMatch))
	h.templateReply(w, r, out, err, http.StatusOK)
}

func (h *Handler) DeleteEnvironment(w http.ResponseWriter, r *http.Request, ws, p, id uuid.UUID, params openapi.DeleteEnvironmentParams) {

	in := app.Template{ID: id}
	out, err := h.svc.ChangeTemplate(r.Context(), planning(r, ws, p), "environment", "delete", in, match(params.IfMatch))
	h.templateReply(w, r, out, err, http.StatusNoContent)
}

func (h *Handler) ListRuns(w http.ResponseWriter, r *http.Request, ws, p uuid.UUID, params openapi.ListRunsParams) {
	out, err := h.svc.Runs(r.Context(), planning(r, ws, p), page(params.Limit, params.Cursor))
	if err != nil {
		h.fail(w, r, err)
		return
	}
	httpserver.WriteJSON(w, http.StatusOK, out)
}

func (h *Handler) ListRunAssignees(w http.ResponseWriter, r *http.Request, ws, p uuid.UUID, params openapi.ListRunAssigneesParams) {
	out, err := h.svc.ListRunAssignees(r.Context(), planning(r, ws, p), page(params.Limit, params.Cursor))
	if err != nil {
		h.fail(w, r, err)
		return
	}
	httpserver.WriteJSON(w, http.StatusOK, out)
}

func (h *Handler) GetRun(w http.ResponseWriter, r *http.Request, ws, p, id uuid.UUID) {
	out, err := h.svc.GetRun(r.Context(), planning(r, ws, p), id)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	reply(w, http.StatusOK, out.Version, out)
}

func (h *Handler) CreateRun(w http.ResponseWriter, r *http.Request, ws, p uuid.UUID) {
	var body openapi.RunInput
	if !httpserver.DecodeJSON(w, r, &body) {
		return
	}
	in := app.RunInput{Name: body.Name, Mode: string(body.Mode), PlanID: body.PlanId, EnvironmentID: body.EnvironmentId, AssigneeID: body.AssigneeId}
	if body.CaseIds != nil {
		in.CaseIDs = *body.CaseIds
	}
	out, err := h.svc.CreateRun(r.Context(), planning(r, ws, p), in)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	reply(w, http.StatusCreated, out.Version, out)
}

func (h *Handler) changeRun(w http.ResponseWriter, r *http.Request, ws, p, id uuid.UUID, in app.RunChange, raw *string) {
	out, err := h.svc.ChangeRun(r.Context(), planning(r, ws, p), id, in, match(raw))
	if err != nil {
		h.fail(w, r, err)
		return
	}
	if in.Action == "delete" {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	reply(w, http.StatusOK, out.Version, out)
}

func (h *Handler) DeleteRun(w http.ResponseWriter, r *http.Request, ws, p, id uuid.UUID, params openapi.DeleteRunParams) {
	h.changeRun(w, r, ws, p, id, app.RunChange{Action: "delete"}, params.IfMatch)
}

func (h *Handler) AssignRunCase(w http.ResponseWriter, r *http.Request, ws, p, id uuid.UUID, params openapi.AssignRunCaseParams) {
	var body openapi.RunAssignment
	if !httpserver.DecodeJSON(w, r, &body) {
		return
	}
	h.changeRun(w, r, ws, p, id, app.RunChange{Action: "assign", CaseID: body.CaseId, AssigneeID: body.AssigneeId}, params.IfMatch)
}

func (h *Handler) TransitionRun(w http.ResponseWriter, r *http.Request, ws, p, id uuid.UUID, params openapi.TransitionRunParams) {
	var body openapi.RunTransition
	if !httpserver.DecodeJSON(w, r, &body) {
		return
	}
	h.changeRun(w, r, ws, p, id, app.RunChange{Action: "transition", State: string(body.State)}, params.IfMatch)
}
