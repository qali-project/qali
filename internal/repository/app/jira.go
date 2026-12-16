package app

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/qali-project/qali/internal/authz"
	"github.com/qali-project/qali/internal/platform/crypto"
	"github.com/qali-project/qali/internal/platform/db"
	"github.com/qali-project/qali/internal/repository/domain"
)

func jiraAccess(a planningAccess) error {
	for _, perm := range []authz.Permission{"defects.link_external", "defects.read", "runs.read", "results.read"} {
		if err := a.require(perm, uuid.Nil); err != nil {
			return err
		}
	}
	return writable(a.project)
}

func pendingKey(attempt uuid.UUID) string { return "pending:" + attempt.String() }

func (s *Service) Jira(ctx context.Context, r PlanningRequest, attempt uuid.UUID, action, key string) (Issue, error) {
	var i Installation
	var cfg Connection
	var defect Defect
	var link JiraLink
	err := s.readPlanning(ctx, r, "defects.link_external", func(q db.Querier, a planningAccess) error {
		if e := jiraAccess(a); e != nil {
			return e
		}
		target, e := s.cfg.Repo.AttemptTarget(ctx, q, r.Project, attempt)
		if e != nil {
			return e
		}
		if _, _, e = s.executionCase(ctx, q, a, target.RunID, target.CaseID); e != nil {
			return e
		}
		defect, e = s.cfg.Repo.AttemptDefect(ctx, q, r.Project, attempt)
		if e != nil {
			return e
		}
		i, e = s.cfg.Repo.Installation(ctx, q, r.Project, "jira")
		if e != nil {
			return e
		}
		cfg, e = s.open(i)
		if e != nil {
			return e
		}
		link, e = s.cfg.Repo.IssueLink(ctx, q, r.Project, attempt)
		if errors.Is(e, db.ErrNotFound) {
			link = JiraLink{ProjectID: r.Project, InstallationID: i.ID, AttemptID: attempt}
			return nil
		}
		return e
	})
	if err != nil {
		return Issue{}, err
	}
	switch action {
	case "sync":
		key = link.IssueKey
	case "lookup", "link":
	case "create":
		if link.IssueKey != "" {
			return Issue{}, ErrState
		}
		link.IssueKey = pendingKey(attempt)
		// Reserve once before the network call. An ambiguous timeout must not cause a second creation.
		err = s.writePlanning(ctx, r, func(tx *db.WriteTx, a planningAccess) error {
			if e := jiraAccess(a); e != nil {
				return e
			}
			if e := s.cfg.Repo.ReserveIssue(ctx, tx, link); e != nil {
				return e
			}
			return integrationAudit(ctx, tx, "jira.reserve", i.ID)
		})
		if err != nil {
			return Issue{}, err
		}
		key, err = s.cfg.Provider.Create(ctx, cfg, defect.Title)
		if err != nil {
			return Issue{}, ErrProvider
		}
	default:
		return Issue{}, domain.ErrInvalidInput
	}
	if !domain.AllowedIssue(cfg.ProjectKey, key) {
		return Issue{}, domain.ErrInvalidInput
	}
	result, err := s.cfg.Provider.Lookup(ctx, cfg, key)
	if err != nil || result.Key != key {
		return Issue{}, ErrProvider
	}
	if action == "lookup" {
		return result, nil
	}
	fresh := link.IssueKey == ""
	link.IssueKey = key
	err = s.writePlanning(ctx, r, func(tx *db.WriteTx, a planningAccess) error {
		if e := jiraAccess(a); e != nil {
			return e
		}
		return s.applyIssue(ctx, tx, i, link, result, fresh)
	})
	return result, err
}

// Remote changes do not emit a local webhook. Only a newer provider revision may change a defect.
func (s *Service) applyIssue(ctx context.Context, tx *db.WriteTx, i Installation, link JiraLink, result Issue, fresh bool) error {
	current, err := s.cfg.Repo.Installation(ctx, tx, i.ProjectID, "jira")
	if err != nil {
		return err
	}
	if current.ID != i.ID || current.Revision != i.Revision || link.InstallationID != i.ID || result.Key != link.IssueKey {
		return ErrState
	}
	if fresh {
		if err = s.cfg.Repo.ReserveIssue(ctx, tx, link); err != nil {
			return err
		}
	}
	existing, err := s.cfg.Repo.IssueLink(ctx, tx, i.ProjectID, link.AttemptID)
	if err != nil {
		return err
	}
	if existing.IssueKey != link.IssueKey && existing.IssueKey != pendingKey(link.AttemptID) {
		return ErrState
	}
	if existing.RemoteAt != nil && !domain.Newer(result.Updated, *existing.RemoteAt) {
		return integrationAudit(ctx, tx, "jira.unchanged", i.ID)
	}
	n, err := s.cfg.Repo.UpdateLink(ctx, tx, link, pendingKey(link.AttemptID), result.Updated)
	if err != nil {
		return err
	}
	if n != 1 {
		return ErrState
	}
	d, err := s.cfg.Repo.AttemptDefect(ctx, tx, i.ProjectID, link.AttemptID)
	if err != nil {
		return err
	}
	if d.State != result.State {
		if !domain.DefectTransition(d.State, result.State) {
			return ErrState
		}
		d.State = result.State
		if _, err = s.cfg.Repo.SaveDefect(ctx, tx, i.ProjectID, d); err != nil {
			return err
		}
	}
	return integrationAudit(ctx, tx, "jira.reconciled", i.ID)
}

func (s *Service) Callback(ctx context.Context, ws, p, id uuid.UUID, auth string, body []byte) error {
	stamp, sig, ok := strings.Cut(strings.TrimPrefix(auth, "Qali-HMAC "), ":")
	if !ok || !strings.HasPrefix(auth, "Qali-HMAC ") {
		return crypto.ErrInvalidToken
	}
	sc, err := integrationScope(ws)
	if err != nil {
		return crypto.ErrInvalidToken
	}
	return s.cfg.Store.Write(ctx, sc, func(ctx context.Context, tx *db.WriteTx) error {
		i, e := s.cfg.Repo.Installation(ctx, tx, p, "jira")
		if e != nil || i.ID != id {
			return crypto.ErrInvalidToken
		}
		cfg, e := s.open(i)
		if e != nil {
			return crypto.ErrInvalidToken
		}
		key := cfg.CallbackKey.Expose()
		defer clear(key)
		now := s.cfg.Clock.Now()
		if !domain.Verified(key, stamp, body, sig, now) {
			return crypto.ErrInvalidToken
		}
		var notification struct {
			InstallationID uuid.UUID `json:"installationId"`
			DeliveryID     uuid.UUID `json:"deliveryId"`
			IssueKey       string    `json:"issueKey"`
		}
		if json.Unmarshal(body, &notification) != nil || notification.InstallationID != i.ID || notification.DeliveryID == uuid.Nil || !domain.AllowedIssue(cfg.ProjectKey, notification.IssueKey) {
			return domain.ErrInvalidInput
		}
		link, e := s.cfg.Repo.RemoteLink(ctx, tx, p, id, notification.IssueKey)
		if e != nil {
			return e
		}
		n, e := s.cfg.Repo.RecordCallback(ctx, tx, p, id, notification.DeliveryID, now)
		if e != nil {
			return e
		}
		if n == 0 {
			return ErrReplay
		}
		jobID, e := s.cfg.NewID()
		if e != nil {
			return e
		}
		job := integrationJob{ID: jobID, Project: p, Attempt: link.AttemptID, Installation: i.ID}
		if e = s.enqueueIntegration(ctx, tx, "integration.sync", job, time.Time{}); e != nil {
			return e
		}
		if e = s.enqueueIntegration(ctx, tx, "integration.purge", job, now.Add(retention)); e != nil {
			return e
		}
		return integrationAudit(ctx, tx, "jira.notification", id)
	})
}

func (s *Service) syncIssue(ctx context.Context, sc db.Scope, job integrationJob) error {
	var i Installation
	var link JiraLink
	var cfg Connection
	err := s.cfg.Store.Read(ctx, sc, func(ctx context.Context, q db.Querier) error {
		var e error
		i, e = s.cfg.Repo.Installation(ctx, q, job.Project, "jira")
		if e != nil {
			return e
		}
		if i.ID != job.Installation {
			return db.ErrNotFound
		}
		link, e = s.cfg.Repo.IssueLink(ctx, q, job.Project, job.Attempt)
		if e != nil {
			return e
		}
		cfg, e = s.open(i)
		return e
	})
	if err != nil {
		return err
	}
	if link.InstallationID != i.ID || !domain.AllowedIssue(cfg.ProjectKey, link.IssueKey) {
		return ErrState
	}
	result, err := s.cfg.Provider.Lookup(ctx, cfg, link.IssueKey)
	if err != nil {
		return ErrProvider
	}
	return s.cfg.Store.Write(ctx, sc, func(ctx context.Context, tx *db.WriteTx) error { return s.applyIssue(ctx, tx, i, link, result, false) })
}
