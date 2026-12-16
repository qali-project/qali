package app

import (
	"context"
	"encoding/json"
	"errors"
	"strconv"
	"time"

	"github.com/google/uuid"

	"github.com/qali-project/qali/internal/platform/audit"
	"github.com/qali-project/qali/internal/platform/db"
	"github.com/qali-project/qali/internal/platform/jobs"
	"github.com/qali-project/qali/internal/repository/domain"
)

type integrationJob struct {
	Project, ID, Attempt, Installation uuid.UUID
	Generation                         int32
}

func (s *Service) enqueueIntegration(ctx context.Context, tx *db.WriteTx, kind string, job integrationJob, at time.Time) error {
	ws := tx.Scope().Workspace()
	_, _, err := s.cfg.Jobs.Enqueue(ctx, tx, jobs.EnqueueParams{Kind: kind, WorkspaceID: &ws, Payload: job, RunAt: at, IdempotencyKey: job.ID.String() + ":" + strconv.Itoa(int(job.Generation))})
	return err
}

// emit shares the result transaction. No network call is made until commit.
func (s *Service) emit(ctx context.Context, tx *db.WriteTx, p uuid.UUID, event string, target uuid.UUID) error {
	id, err := s.cfg.NewID()
	if err != nil {
		return err
	}
	now := s.cfg.Clock.Now()
	err = s.cfg.Repo.QueueHook(ctx, tx, Delivery{ID: id, ProjectID: p, Event: event, TargetID: target, CreatedAt: now})
	if errors.Is(err, db.ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	job := integrationJob{Project: p, ID: id, Generation: 1}
	if err = s.enqueueIntegration(ctx, tx, "integration.send", job, time.Time{}); err != nil {
		return err
	}
	return s.enqueueIntegration(ctx, tx, "integration.purge", job, now.Add(retention))
}

func integrationScope(ws uuid.UUID) (db.Scope, error) {
	return db.WorkspaceScope(ws, audit.Actor{Type: audit.ActorIntegration, ID: "integration-worker"}, db.RequestInfo{})
}

func (s *Service) ProcessIntegration(ctx context.Context, j jobs.Job) error {
	var job integrationJob
	if j.WorkspaceID == nil || json.Unmarshal(j.Payload, &job) != nil || job.Project == uuid.Nil || job.ID == uuid.Nil {
		return ErrState
	}
	sc, err := integrationScope(*j.WorkspaceID)
	if err != nil {
		return err
	}
	switch j.Kind {
	case "integration.purge":
		return s.cfg.Store.Write(ctx, sc, func(ctx context.Context, tx *db.WriteTx) error {
			cutoff := s.cfg.Clock.Now().Add(-retention)
			if e := s.cfg.Repo.PurgeCallbacks(ctx, tx, job.Project, cutoff); e != nil {
				return e
			}
			if e := s.cfg.Repo.PurgeDeliveries(ctx, tx, job.Project, cutoff); e != nil {
				return e
			}
			return integrationAudit(ctx, tx, "integration.purge", job.Project)
		})
	case "integration.sync":
		err = s.syncIssue(ctx, sc, job)
	case "integration.send":
		err = s.sendHook(ctx, sc, job, j.Attempts)
	default:
		return ErrState
	}
	if errors.Is(err, db.ErrNotFound) {
		return nil
	}
	return err
}

func (s *Service) sendHook(ctx context.Context, sc db.Scope, job integrationJob, attempt int) error {
	var d Delivery
	var cfg Connection
	err := s.cfg.Store.Read(ctx, sc, func(ctx context.Context, q db.Querier) error {
		var e error
		d, e = s.cfg.Repo.Delivery(ctx, q, job.Project, job.ID, job.Generation)
		if e != nil {
			return e
		}
		i, e := s.cfg.Repo.Installation(ctx, q, job.Project, "webhook")
		if e != nil {
			return e
		}
		if i.ID != d.InstallationID {
			return db.ErrNotFound
		}
		cfg, e = s.open(i)
		return e
	})
	if err != nil {
		return err
	}
	body, err := json.Marshal(map[string]any{"id": d.ID, "event": d.Event, "projectId": d.ProjectID, "targetId": d.TargetID, "createdAt": d.CreatedAt.UTC()})
	if err != nil {
		return err
	}
	code := s.cfg.Provider.Send(ctx, cfg, strconv.FormatInt(s.cfg.Clock.Now().Unix(), 10), body)
	d.State = domain.DeliveryState(code, attempt)
	d.Attempts = int32(attempt) //nolint:gosec // platform queue caps attempts at 100
	d.Code = int32(code)        //nolint:gosec // HTTP status or zero
	err = s.cfg.Store.Write(ctx, sc, func(ctx context.Context, tx *db.WriteTx) error {
		n, e := s.cfg.Repo.SaveDelivery(ctx, tx, d)
		if e != nil {
			return e
		}
		if n == 0 {
			return db.ErrNotFound
		}
		return integrationAudit(ctx, tx, "integration."+d.State, d.ID)
	})
	if err == nil && d.State == "retry" {
		return ErrProvider
	}
	return err
}
