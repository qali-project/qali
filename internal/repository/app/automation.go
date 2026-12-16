package app

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"time"

	"github.com/google/uuid"

	"github.com/qali-project/qali/internal/platform/audit"
	"github.com/qali-project/qali/internal/platform/db"
	"github.com/qali-project/qali/internal/platform/pagination"
	"github.com/qali-project/qali/internal/repository/domain"
	workspace "github.com/qali-project/qali/internal/workspace/app"
)

type Receipt struct {
	Index   int       `json:"index"`
	ID      uuid.UUID `json:"id"`
	Matched bool      `json:"matched"`
}
type Rejection struct {
	Index int    `json:"index"`
	Code  string `json:"code"`
}
type Summary struct {
	Accepted []Receipt   `json:"accepted"`
	Rejected []Rejection `json:"rejected"`
}

type AutomationCommand struct {
	Operation, Key, Name string
	RunID                uuid.UUID
	Results              []domain.AutomationInput
}

func (s *Service) Automate(ctx context.Context, c CIPrincipal, cmd AutomationCommand) (json.RawMessage, error) {
	scope := map[string]string{"start": "runs:create", "submit": "results:submit", "heartbeat": "results:submit", "complete": "runs:complete"}[cmd.Operation]
	if scope == "" || len(cmd.Key) < 1 || len(cmd.Key) > 255 {
		return nil, domain.ErrInvalidInput
	}
	for _, ch := range cmd.Key {
		if ch < 33 || ch > 126 {
			return nil, domain.ErrInvalidInput
		}
	}
	sc, err := c.Scope()
	if err != nil {
		return nil, err
	}
	sum := sha256.Sum256([]byte(cmd.Key))
	key := ReplayKey{Project: c.project, Credential: c.id, Operation: cmd.Operation, Hash: sum[:]}
	cmd.Key = ""
	payload, err := json.Marshal(cmd)
	if err != nil {
		return nil, err
	}
	hash := sha256.Sum256(payload)
	var out json.RawMessage
	err = s.cfg.Store.Write(ctx, sc, func(ctx context.Context, tx *db.WriteTx) error {
		if err := s.checkCI(ctx, tx, c, scope, true); err != nil {
			return err
		}
		now := s.cfg.Clock.Now().UTC().Truncate(time.Microsecond)
		if _, err := s.cfg.Repo.ExpireCI(ctx, tx, now); err != nil {
			return err
		}
		replay, err := s.cfg.Repo.FindCIReplay(ctx, tx, key)
		if err == nil {
			if domain.ReplayConflict(replay.Fingerprint, hash[:]) {
				return ErrReplay
			}
			out = replay.Response
			return tx.Audit(ctx, audit.Entry{Action: "ci.replay", TargetType: "credential", TargetID: c.id.String(), Outcome: audit.Success})
		}
		if !errors.Is(err, db.ErrNotFound) {
			return err
		}
		run, body, err := s.applyAutomation(ctx, tx, c, cmd, now)
		if err != nil {
			return err
		}
		out, err = json.Marshal(body)
		if err != nil {
			return err
		}
		expires := now.Add(24 * time.Hour)
		if err := s.cfg.Repo.StoreCIReplay(ctx, tx, key, CIReplay{Fingerprint: hash[:], Response: out}, expires); err != nil {
			return err
		}
		if err := s.scheduleCI(ctx, tx, c.workspace, expires); err != nil {
			return err
		}
		if cmd.Operation == "complete" {
			if err := s.emit(ctx, tx, c.project, "automation.completed", run); err != nil {
				return err
			}
		}
		return tx.Audit(ctx, audit.Entry{Action: "automation." + cmd.Operation, TargetType: "automation_run", TargetID: run.String(), Outcome: audit.Success})
	})
	return out, err
}

func automationURL(ws, project, run uuid.UUID) string {
	return "/w/" + ws.String() + "/projects/" + project.String() + "?automationRun=" + run.String()
}

func (s *Service) applyAutomation(ctx context.Context, tx *db.WriteTx, c CIPrincipal, cmd AutomationCommand, now time.Time) (uuid.UUID, any, error) {
	if cmd.Operation == "start" {
		if !domain.CIName(cmd.Name) {
			return uuid.Nil, nil, domain.ErrInvalidInput
		}
		id, err := s.cfg.NewID()
		if err != nil {
			return uuid.Nil, nil, err
		}
		run := AutomationRun{ID: id, RunURL: automationURL(c.workspace, c.project, id), Name: cmd.Name, CreatedAt: now, HeartbeatAt: now}
		return id, run, s.cfg.Repo.InsertAutomationRun(ctx, tx, c.project, c.id, run)
	}
	run, err := s.cfg.Repo.AutomationRun(ctx, tx, c.project, cmd.RunID)
	if err != nil {
		return uuid.Nil, nil, err
	}
	if run.CompletedAt != nil {
		return uuid.Nil, nil, ErrState
	}
	run.RunURL = automationURL(c.workspace, c.project, run.ID)
	run.HeartbeatAt = now
	if cmd.Operation == "complete" {
		run.CompletedAt = &now
	}
	if cmd.Operation == "submit" {
		summary, err := s.batch(ctx, tx, c.project, &run, cmd.Results)
		if err != nil {
			return uuid.Nil, nil, err
		}
		return run.ID, summary, s.cfg.Repo.UpdateAutomationRun(ctx, tx, c.project, run)
	}
	return run.ID, run, s.cfg.Repo.UpdateAutomationRun(ctx, tx, c.project, run)
}

func (s *Service) batch(ctx context.Context, tx *db.WriteTx, p uuid.UUID, run *AutomationRun, inputs []domain.AutomationInput) (Summary, error) {
	out := Summary{Accepted: []Receipt{}, Rejected: []Rejection{}}
	if len(inputs) < 1 || len(inputs) > 100 {
		return out, domain.ErrInvalidInput
	}
	ids := make([]uuid.UUID, 0, len(inputs))
	for _, in := range inputs {
		if in.CaseID != nil {
			ids = append(ids, *in.CaseID)
		}
	}
	cases, err := s.cfg.Repo.CurrentSelection(ctx, tx, p, ids)
	if err != nil {
		return out, err
	}
	for i, in := range inputs {
		status, kind, valid := in.Normalize()
		if !valid {
			out.Rejected = append(out.Rejected, Rejection{Index: i, Code: "invalid_result"})
			continue
		}
		if !domain.CanIngest(run.CompletedAt != nil, run.ResultCount, 1) {
			return out, ErrState
		}
		id, err := s.cfg.NewID()
		if err != nil {
			return out, err
		}
		run.ResultCount++
		result := AutomationResult{ID: id, Sequence: run.ResultCount, Name: in.Name, Status: status, DurationMs: in.DurationMs, FailureKind: kind, CreatedAt: run.HeartbeatAt}
		if in.CaseID != nil {
			item := cases[*in.CaseID]
			if domain.MatchesCase(in.CaseID, item.Version, item.DeletedAt != nil) {
				result.CaseID = in.CaseID
				result.Version = &item.Version
			}
		}
		if result.CaseID == nil {
			run.Unmatched++
		}
		if err := s.cfg.Repo.AddAutomationResult(ctx, tx, p, run.ID, result); err != nil {
			return out, err
		}
		out.Accepted = append(out.Accepted, Receipt{Index: i, ID: id, Matched: result.CaseID != nil})
	}
	return out, nil
}

func (s *Service) AutomationRuns(ctx context.Context, r PlanningRequest, pr workspace.PageRequest) (Page[AutomationRun], error) {
	b := binding(r.Workspace, r.Project, r.Caller.UserID, "automation", Filter{})
	after, limit, err := s.page(b, pr)
	var out Page[AutomationRun]
	if err != nil {
		return out, err
	}
	err = s.readPlanning(ctx, r, "runs.read", func(q db.Querier, a planningAccess) error {
		rows, err := s.cfg.Repo.AutomationRuns(ctx, q, r.Project, after, limit+1)
		for i := range rows {
			rows[i].RunURL = automationURL(r.Workspace, r.Project, rows[i].ID)
		}
		out.Items, out.NextCursor = pagination.Page(s.cursors, b, rows, limit, func(v AutomationRun) uuid.UUID { return v.ID })
		return err
	})
	return out, err
}
func (s *Service) AutomationResults(ctx context.Context, r PlanningRequest, run uuid.UUID, pr workspace.PageRequest) (Page[AutomationResult], error) {
	b := binding(r.Workspace, r.Project, r.Caller.UserID, "automation/"+run.String(), Filter{})
	after, limit, err := s.page(b, pr)
	var out Page[AutomationResult]
	if err != nil {
		return out, err
	}
	err = s.readPlanning(ctx, r, "results.read", func(q db.Querier, a planningAccess) error {
		if _, err := s.cfg.Repo.AutomationRun(ctx, q, r.Project, run); err != nil {
			return err
		}
		rows, err := s.cfg.Repo.AutomationResults(ctx, q, r.Project, run, after, limit+1)
		out.Items, out.NextCursor = pagination.Page(s.cursors, b, rows, limit, func(v AutomationResult) uuid.UUID { return v.ID })
		return err
	})
	return out, err
}

func (s *Service) ArtifactWrite(ctx context.Context, q db.Querier, c CIPrincipal, id uuid.UUID, lock bool) error {
	if err := s.checkCI(ctx, q, c, "artifacts:upload", lock); err != nil {
		return err
	}
	runID, err := s.cfg.Repo.AutomationResultRun(ctx, q, c.project, id)
	if err != nil {
		return missing(err)
	}
	run, err := s.cfg.Repo.AutomationRun(ctx, q, c.project, runID)
	if err != nil {
		return missing(err)
	}
	if run.CompletedAt != nil {
		return ErrState
	}
	return nil
}

func (s *Service) ArtifactRead(ctx context.Context, q db.Querier, c workspace.Caller, p, id uuid.UUID) error {
	principal, project, err := s.project(ctx, q, c, p, false)
	if err != nil {
		return err
	}
	if err := allow(principal, project, "results.read", uuid.Nil); err != nil {
		return err
	}
	_, err = s.cfg.Repo.AutomationResultRun(ctx, q, p, id)
	return missing(err)
}
