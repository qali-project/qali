package app

import (
	"context"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/qali-project/qali/internal/authz"
	"github.com/qali-project/qali/internal/platform/audit"
	"github.com/qali-project/qali/internal/platform/db"
	"github.com/qali-project/qali/internal/platform/pagination"
	"github.com/qali-project/qali/internal/repository/domain"
	workspace "github.com/qali-project/qali/internal/workspace/app"
)

type ReportQuery struct {
	Source, State string
	Before        time.Time
	ID            uuid.UUID
	Limit         int
}

type ReportRow struct {
	ID        uuid.UUID     `json:"id"`
	Name      string        `json:"name"`
	State     string        `json:"state"`
	Source    string        `json:"source"`
	CreatedAt time.Time     `json:"createdAt"`
	ElapsedMS *int64        `json:"elapsedMs"`
	Defects   int           `json:"defects"`
	Stats     domain.Counts `json:"-"`
}

type RunReport struct {
	ReportRow
	domain.Metrics
	Manual    int `json:"manual"`
	Automated int `json:"automated"`
}

func (s *Service) Reports(ctx context.Context, r PlanningRequest, source, state string, pr workspace.PageRequest, export bool) (Page[RunReport], error) {
	var out Page[RunReport]
	if source != "" && source != "manual" && source != "automated" {
		return out, domain.ErrInvalidInput
	}
	switch state {
	case "", "planned", "active", "paused", "completed", "aborted":
	default:
		return out, domain.ErrInvalidInput
	}
	read := func(q db.Querier, a planningAccess) error {
		return s.reportPage(ctx, q, a, r, source, state, pr, &out)
	}
	var err error
	if !export {
		err = s.readPlanning(ctx, r, "reports.read", read)
		return out, err
	}
	sc, err := scope(r.Workspace, r.Caller, r.Meta)
	if err != nil {
		return out, err
	}
	err = s.cfg.Store.Write(ctx, sc, func(ctx context.Context, tx *db.WriteTx) error {
		principal, project, e := s.project(ctx, tx, r.Caller, r.Project, false)
		if e != nil {
			return e
		}
		a := planningAccess{principal, project}
		for _, perm := range []authz.Permission{"reports.read", "reports.export"} {
			if e := a.require(perm, uuid.Nil); e != nil {
				return e
			}
		}
		if e := read(tx, a); e != nil {
			return e
		}
		return tx.Audit(ctx, audit.Entry{Action: "report.export", TargetType: "project", TargetID: r.Project.String(), Outcome: audit.Success, Metadata: map[string]any{"rows": len(out.Items)}})
	})
	return out, err
}
func (s *Service) reportPage(ctx context.Context, q db.Querier, a planningAccess, r PlanningRequest, source, state string, pr workspace.PageRequest, out *Page[RunReport]) error {
	b := binding(r.Workspace, r.Project, r.Caller.UserID, "reports|"+source+"|"+state, Filter{})
	limit, err := pagination.Limit(pr.Limit)
	if err != nil {
		return err
	}
	query := ReportQuery{Source: source, State: state, Before: time.Date(9999, 12, 31, 0, 0, 0, 0, time.UTC), Limit: limit + 1}
	if pr.Cursor != "" {
		raw, token, ok := strings.Cut(pr.Cursor, ".")
		stamp, e := strconv.ParseInt(raw, 10, 64)
		if !ok || token == "" || e != nil {
			return pagination.ErrInvalidCursor
		}
		query.Before = time.UnixMicro(stamp)
		query.ID, err = s.cursors.Decode(b+"|"+raw, token)
		if err != nil {
			return err
		}
	}

	for _, perm := range []authz.Permission{"runs.read", "results.read", "defects.read"} {
		if e := a.require(perm, uuid.Nil); e != nil {
			return e
		}
	}
	rows, e := s.cfg.Repo.ReportRows(ctx, q, r.Project, query)
	if e != nil {
		return e
	}
	if len(rows) > limit {
		last := rows[limit-1]
		stamp := strconv.FormatInt(last.CreatedAt.UnixMicro(), 10)
		next := stamp + "." + s.cursors.Encode(b+"|"+stamp, last.ID)
		out.NextCursor = &next
		rows = rows[:limit]
	}
	out.Items = make([]RunReport, 0, len(rows))
	for _, row := range rows {
		item := RunReport{ReportRow: row, Metrics: row.Stats.Metrics()}
		executed := item.Total - row.Stats.Untested
		if row.Source == "manual" {
			item.Manual = executed
		} else {
			item.Automated = executed
		}
		out.Items = append(out.Items, item)
	}
	return nil

}
