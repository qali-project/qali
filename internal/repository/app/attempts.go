package app

import (
	"context"
	"crypto/sha256"
	"errors"
	"slices"
	"time"

	"github.com/google/uuid"

	"github.com/qali-project/qali/internal/authz"
	"github.com/qali-project/qali/internal/platform/audit"
	"github.com/qali-project/qali/internal/platform/db"
	"github.com/qali-project/qali/internal/platform/jobs"
	"github.com/qali-project/qali/internal/repository/domain"
	workspace "github.com/qali-project/qali/internal/workspace/app"
)

var ErrReplay = errors.New("repository: idempotency conflict")

type Attempt struct {
	domain.ManualResult
	ID        uuid.UUID `json:"id"`
	RunID     uuid.UUID `json:"runId"`
	CaseID    uuid.UUID `json:"caseId"`
	Sequence  int32     `json:"sequence"`
	CreatedBy uuid.UUID `json:"createdBy"`
	CreatedAt time.Time `json:"createdAt"`
}

type AttemptDetail struct {
	CanLink     bool    `json:"canLink,omitempty"`
	JiraKey     string  `json:"jiraKey,omitempty"`
	JiraPending bool    `json:"jiraPending,omitempty"`
	Attempt     Attempt `json:"attempt"`
	Defect      *Defect `json:"defect,omitempty"`
	CanAttach   bool    `json:"canAttach"`
	CanFile     bool    `json:"canFile"`
	CanChange   bool    `json:"canChange"`
}

type ExecutionRepository interface {
	InsertAttempt(context.Context, db.Querier, uuid.UUID, Attempt, []byte, time.Time) error
	ExpireReplayKeys(context.Context, db.Querier, time.Time) (int64, error)
	ReplayAttempt(context.Context, db.Querier, uuid.UUID, []byte) (Attempt, error)
	ReadAttempt(context.Context, db.Querier, uuid.UUID, uuid.UUID, uuid.UUID, int32) (Attempt, error)
	AttemptTarget(context.Context, db.Querier, uuid.UUID, uuid.UUID) (Attempt, error)
	AttemptDefect(context.Context, db.Querier, uuid.UUID, uuid.UUID) (Defect, error)
	SaveDefect(context.Context, db.Querier, uuid.UUID, Defect) (Defect, error)
}

func (a planningAccess) execute(run RunDetail, c RunCase, perm authz.Permission) error {
	res := resource(a.project, run.CreatedBy)
	res.Assignee = c.AssigneeID
	if authz.Decide(a.principal, "runs.execute", res) != authz.Allow || authz.Decide(a.principal, perm, res) != authz.Allow {
		return ErrForbidden
	}
	if run.State != "active" {
		return ErrState
	}
	return writable(a.project)
}

func (a planningAccess) decorateRun(run *RunDetail) {
	run.Actions = a.actions(*run)
	results := make([]domain.CurrentResult, len(run.Cases))
	for i, c := range run.Cases {
		results[i] = c.Current
		run.Cases[i].CanSubmit = a.execute(*run, c, "results.submit_manual") == nil
	}
	run.Progress = domain.ProgressOf(results)
}

func (s *Service) executionCase(ctx context.Context, q db.Querier, a planningAccess, runID, caseID uuid.UUID) (RunDetail, RunCase, error) {
	for _, p := range []authz.Permission{"runs.read", "results.read"} {
		if err := a.require(p, uuid.Nil); err != nil {
			return RunDetail{}, RunCase{}, err
		}
	}
	run, err := s.cfg.Repo.Run(ctx, q, a.project.ID, runID)
	if err != nil {
		return run, RunCase{}, missing(err)
	}
	for _, c := range run.Cases {
		if c.CaseID == caseID {
			return run, c, nil
		}
	}
	return run, RunCase{}, ErrNotFound
}

func (s *Service) SubmitAttempt(ctx context.Context, r PlanningRequest, runID, caseID uuid.UUID, key string, in domain.ManualResult) (Attempt, error) {
	var out Attempt
	if len(key) < 1 || len(key) > 255 {
		return out, domain.ErrInvalidInput
	}
	for _, ch := range key {
		if ch < 33 || ch > 126 {
			return out, domain.ErrInvalidInput
		}
	}
	hash := sha256.Sum256([]byte(key))
	err := s.writePlanning(ctx, r, func(tx *db.WriteTx, a planningAccess) error {
		run, c, err := s.executionCase(ctx, tx, a, runID, caseID)
		if err != nil {
			return err
		}
		access := a.execute(run, c, "results.submit_manual")
		if access != nil && !errors.Is(access, ErrState) {
			return access
		}
		now := s.cfg.Clock.Now().UTC().Truncate(time.Microsecond)
		if _, err := s.cfg.Repo.ExpireReplayKeys(ctx, tx, now); err != nil {
			return err
		}
		prev, err := s.cfg.Repo.ReplayAttempt(ctx, tx, r.Caller.UserID, hash[:])
		if err == nil {
			if prev.RunID != runID || prev.CaseID != caseID || prev.Status != in.Status || prev.DurationMs != in.DurationMs || prev.Comment != in.Comment || !slices.Equal(prev.Steps, in.Steps) {
				return ErrReplay
			}
			out = prev
			return tx.Audit(ctx, audit.Entry{Action: "result.replay", TargetType: "result", TargetID: out.ID.String(), Outcome: audit.Success})
		}
		if !errors.Is(err, db.ErrNotFound) {
			return err
		}
		if access != nil {
			return access
		}
		if err := in.Validate(len(c.Content.Steps)); err != nil {
			return err
		}
		id, err := s.cfg.NewID()
		if err != nil {
			return err
		}
		out = Attempt{ManualResult: in, ID: id, RunID: runID, CaseID: caseID, Sequence: c.Current.Supersede(in).Sequence, CreatedBy: r.Caller.UserID, CreatedAt: now}
		expires := now.Add(24 * time.Hour)
		if err := s.cfg.Repo.InsertAttempt(ctx, tx, r.Project, out, hash[:], expires); err != nil {
			return err
		}
		if _, _, err := s.cfg.Jobs.Enqueue(ctx, tx, jobs.EnqueueParams{Kind: "results.expire_keys", WorkspaceID: &r.Workspace, RunAt: expires}); err != nil {
			return err
		}
		if err := s.emit(ctx, tx, r.Project, "result.submitted", id); err != nil {
			return err
		}
		return tx.Audit(ctx, audit.Entry{Action: "result.submit", TargetType: "result", TargetID: id.String(), Outcome: audit.Success})
	})
	return out, err
}

func (s *Service) GetAttempt(ctx context.Context, r PlanningRequest, runID, caseID uuid.UUID, seq int32) (AttemptDetail, error) {
	var out AttemptDetail
	err := s.readPlanning(ctx, r, "results.read", func(q db.Querier, a planningAccess) error {
		run, c, err := s.executionCase(ctx, q, a, runID, caseID)
		if err != nil {
			return err
		}
		out.Attempt, err = s.cfg.Repo.ReadAttempt(ctx, q, r.Project, runID, caseID, seq)
		if err != nil {
			return err
		}
		out.CanAttach = a.execute(run, c, "results.attach") == nil
		if a.require("defects.read", uuid.Nil) != nil || !domain.Negative(out.Attempt.Status) {
			return nil
		}
		d, err := s.cfg.Repo.AttemptDefect(ctx, q, r.Project, out.Attempt.ID)
		if errors.Is(err, db.ErrNotFound) {
			out.CanFile = writable(a.project) == nil && a.require("defects.create", uuid.Nil) == nil
			return nil
		}
		if err != nil {
			return err
		}
		out.Defect = &d
		if jiraAccess(a) == nil {
			_, e := s.cfg.Repo.Installation(ctx, q, r.Project, "jira")
			if e != nil && !errors.Is(e, db.ErrNotFound) {
				return e
			}
			out.CanLink = e == nil
			if out.CanLink {
				link, e := s.cfg.Repo.IssueLink(ctx, q, r.Project, out.Attempt.ID)
				if e != nil && !errors.Is(e, db.ErrNotFound) {
					return e
				}
				if e == nil {
					out.JiraPending = link.IssueKey == pendingKey(out.Attempt.ID)
					if !out.JiraPending {
						out.JiraKey = link.IssueKey
					}
				}
			}
		}
		out.CanChange = writable(a.project) == nil && a.require("defects.update", d.CreatedBy) == nil
		return nil
	})
	return out, err
}

// EvidenceAccess rechecks membership, snapshot scope and the live assignment
// before storage reservation and again when publishing the encrypted file.
func (s *Service) EvidenceAccess(ctx context.Context, q db.Querier, caller workspace.Caller, p, id uuid.UUID, write, lock bool) error {
	principal, project, err := s.project(ctx, q, caller, p, lock)
	if err != nil {
		return err
	}
	a := planningAccess{principal, project}
	attempt, err := s.cfg.Repo.AttemptTarget(ctx, q, p, id)
	if err != nil {
		return missing(err)
	}
	run, c, err := s.executionCase(ctx, q, a, attempt.RunID, attempt.CaseID)
	if err != nil || !write {
		return err
	}
	return a.execute(run, c, "results.attach")
}

func (s *Service) CleanupReplayKeys(ctx context.Context, ws uuid.UUID) error {
	sc, err := db.WorkspaceScope(ws, audit.Actor{Type: audit.ActorSystem, ID: "result-cleanup"}, db.RequestInfo{})
	if err != nil {
		return err
	}
	return s.cfg.Store.Write(ctx, sc, func(ctx context.Context, tx *db.WriteTx) error {
		n, err := s.cfg.Repo.ExpireReplayKeys(ctx, tx, s.cfg.Clock.Now())
		if err != nil {
			return err
		}
		return tx.Audit(ctx, audit.Entry{Action: "result.expire_keys", TargetType: "workspace", TargetID: ws.String(), Outcome: audit.Success, Metadata: map[string]any{"count": n}})
	})
}
