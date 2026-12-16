package app

import (
	"context"
	"encoding/json"
	"errors"
	"net/url"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/qali-project/qali/internal/authz"
	"github.com/qali-project/qali/internal/platform/audit"
	"github.com/qali-project/qali/internal/platform/crypto"
	"github.com/qali-project/qali/internal/platform/db"
	"github.com/qali-project/qali/internal/platform/secret"
	"github.com/qali-project/qali/internal/repository/domain"
	workspace "github.com/qali-project/qali/internal/workspace/app"
)

var ErrProvider = errors.New("provider unavailable")

type encryptedConfig struct {
	Key  crypto.WrappedDEK
	Data crypto.Sealed
}
type configData struct {
	Destination, ProjectKey, IssueType string
	Token, Callback                    []byte
}

func (i Installation) aad() crypto.Context {
	return crypto.Context{WorkspaceID: i.WorkspaceID.String(), OwnerType: "integration", OwnerID: i.ProjectID.String() + "/" + i.ID.String(), SecretType: i.Kind, SchemaVersion: 1}
}

func (s *Service) seal(i Installation, c Connection) ([]byte, error) {
	raw := configData{c.Destination, c.ProjectKey, c.IssueType, c.Secret.Expose(), c.CallbackKey.Expose()}
	defer clear(raw.Token)
	defer clear(raw.Callback)
	if len(raw.Token) < 32 || len(raw.Token) > 4096 || strings.ContainsAny(string(raw.Token), "\r\n") {
		return nil, domain.ErrInvalidInput
	}
	switch i.Kind {
	case "webhook":
		if !domain.HookURL(c.Destination) || c.ProjectKey != "" || c.IssueType != "" || len(raw.Callback) > 0 {
			return nil, domain.ErrInvalidInput
		}
	case "jira":
		cloud, e := uuid.Parse(c.Destination)
		if e != nil || cloud == uuid.Nil || !domain.Mapping(c.ProjectKey, c.IssueType) || len(raw.Callback) < 32 || len(raw.Callback) > 256 || c.Secret.Equal(c.CallbackKey) {
			return nil, domain.ErrInvalidInput
		}
	default:
		return nil, domain.ErrInvalidInput
	}
	b, err := json.Marshal(raw)
	if err != nil {
		return nil, ErrProvider
	}
	defer clear(b)
	key, err := s.cfg.Keys.NewDEK(i.WorkspaceID.String())
	if err != nil {
		return nil, ErrProvider
	}
	data, err := s.cfg.Keys.Seal(key, i.aad(), secret.New(b))
	if err != nil {
		return nil, ErrProvider
	}
	return json.Marshal(encryptedConfig{key, data})
}

func (s *Service) open(i Installation) (Connection, error) {
	var enc encryptedConfig
	var raw configData
	if json.Unmarshal(i.Sealed, &enc) != nil {
		return Connection{}, ErrProvider
	}
	v, err := s.cfg.Keys.Open(enc.Key, i.aad(), enc.Data)
	if err != nil {
		return Connection{}, ErrProvider
	}
	b := v.Expose()
	defer clear(b)
	if json.Unmarshal(b, &raw) != nil {
		return Connection{}, ErrProvider
	}
	defer clear(raw.Token)
	defer clear(raw.Callback)
	return Connection{i.Kind, raw.Destination, raw.ProjectKey, raw.IssueType, secret.New(raw.Token), secret.New(raw.Callback)}, nil
}

type InstallationView struct {
	ID         uuid.UUID `json:"id"`
	Kind       string    `json:"kind"`
	Host       string    `json:"host"`
	ProjectKey string    `json:"projectKey"`
}
type IntegrationHistory struct {
	Installations []InstallationView `json:"installations"`
	Deliveries    []Delivery         `json:"deliveries"`
}

const retention = 30 * 24 * time.Hour

func (s *Service) Integrations(ctx context.Context, r PlanningRequest) (IntegrationHistory, error) {
	out := IntegrationHistory{Installations: []InstallationView{}}
	err := s.readPlanning(ctx, r, "integrations.read", func(q db.Querier, _ planningAccess) error {
		rows, e := s.cfg.Repo.Installations(ctx, q, r.Project)
		if e != nil {
			return e
		}
		for _, i := range rows {
			cfg, e := s.open(i)
			if e != nil {
				return e
			}
			host := "api.atlassian.com"
			if i.Kind == "webhook" {
				u, err := url.Parse(cfg.Destination)
				if err != nil {
					return ErrProvider
				}
				host = u.Hostname()
			}
			out.Installations = append(out.Installations, InstallationView{i.ID, i.Kind, host, cfg.ProjectKey})
		}
		out.Deliveries, e = s.cfg.Repo.Deliveries(ctx, q, r.Project, s.cfg.Clock.Now().Add(-retention))
		return e
	})
	return out, err
}

func (s *Service) ManageIntegration(ctx context.Context, r PlanningRequest, action string, id uuid.UUID, c Connection) error {
	return s.writePlanning(ctx, r, func(tx *db.WriteTx, a planningAccess) error {
		perm := authz.Permission("integrations." + action)
		switch authz.Decide(a.principal, perm, authz.Resource{}) {
		case authz.Allow:
		case authz.RecentMFARequired:
			return workspace.ErrRecentMFARequired
		default:
			return ErrForbidden
		}
		if !r.Caller.RecentMFA {
			return workspace.ErrRecentMFARequired
		}
		var err error
		switch action {
		case "install":
			if err = a.require("integrations.configure", uuid.Nil); err != nil {
				return err
			}
			id, err = s.cfg.NewID()
			if err != nil {
				return err
			}
			i := Installation{WorkspaceID: r.Workspace, ProjectID: r.Project, ID: id, Kind: c.Kind}
			i.Sealed, err = s.seal(i, c)
			if err == nil {
				err = s.cfg.Repo.AddInstallation(ctx, tx, i)
			}
		case "rotate_secret":
			rows, e := s.cfg.Repo.Installations(ctx, tx, r.Project)
			if e != nil {
				return e
			}
			err = ErrNotFound
			for _, i := range rows {
				if id != i.ID {
					continue
				}
				cfg, e := s.open(i)
				if e != nil {
					return e
				}
				cfg.Secret, cfg.CallbackKey = c.Secret, c.CallbackKey
				i.Sealed, err = s.seal(i, cfg)
				if err == nil {
					err = s.cfg.Repo.RotateInstallation(ctx, tx, i)
				}
				break
			}
		case "remove":
			err = s.cfg.Repo.RemoveInstallation(ctx, tx, r.Project, id)
		case "retry_delivery":
			var gen int32
			gen, err = s.cfg.Repo.ResetDelivery(ctx, tx, r.Project, id)
			if err == nil {
				err = s.enqueueIntegration(ctx, tx, "integration.send", integrationJob{Project: r.Project, ID: id, Generation: gen}, time.Time{})
			}
		default:
			return ErrForbidden
		}
		if err != nil {
			return err
		}
		return integrationAudit(ctx, tx, "integration."+action, id)
	})
}
func integrationAudit(ctx context.Context, tx *db.WriteTx, action string, id uuid.UUID) error {
	return tx.Audit(ctx, audit.Entry{Action: action, TargetType: "integration", TargetID: id.String(), Outcome: audit.Success})
}
