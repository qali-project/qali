package app

import (
	"context"
	"encoding/base64"
	"net/netip"
	"sync"
	"time"

	"github.com/google/uuid"

	"github.com/qali-project/qali/internal/identity/domain"
	"github.com/qali-project/qali/internal/identity/oidc"
	"github.com/qali-project/qali/internal/platform/audit"
	"github.com/qali-project/qali/internal/platform/clock"
	"github.com/qali-project/qali/internal/platform/crypto"
	"github.com/qali-project/qali/internal/platform/db"
	"github.com/qali-project/qali/internal/platform/secret"
)

const (
	installationScope = "installation"
	resetLifetime     = 30 * time.Minute
	setupLifetime     = time.Hour
)

// Config wires the service.
type Config struct {
	Store      *db.Store
	Repo       Repository
	Workspaces func() WorkspaceAccess
	Passwords  *crypto.Passwords
	Tokens     *crypto.Tokens
	Keyring    *crypto.Keyring
	Clock      clock.Clock
	NewID      func() (uuid.UUID, error)
	// Issuer labels TOTP entries in authenticator apps.
	Issuer               string
	OIDC                 oidc.Config
	Security             SecurityAuthorizer
	SecurityMember       func(context.Context, db.Querier, uuid.UUID) error
	AcceptOIDCInvitation OIDCInvitationAcceptor
}

// Service implements the identity use cases.
type Service struct {
	cfg            Config
	dummyHash      string
	oidcMu         sync.Mutex
	oidcClient     *oidc.Client
	oidcProviderID uuid.UUID
	oidcVersion    int32
}

// New returns a service. It precomputes a dummy password hash so that
// unknown accounts cost the same verification time as known ones.
func New(cfg Config) *Service {
	dummy, err := cfg.Passwords.Hash(secret.New([]byte("dummy password for timing equalization")))
	if err != nil {
		panic(err) // crypto/rand failure
	}
	return &Service{cfg: cfg, dummyHash: dummy}
}

// RequestMeta is request attribution.
type RequestMeta struct {
	IP        netip.Addr
	RequestID string
}

func (m RequestMeta) info() db.RequestInfo {
	return db.RequestInfo{RequestID: m.RequestID, SourceIP: m.IP}
}

// SessionView is what a client may know about its session.
type SessionView struct {
	UserID      uuid.UUID
	Email       string
	DisplayName string
	MFAEnrolled bool
	State       domain.SessionState
	ExpiresAt   time.Time
}

// Grant is a newly issued session. Token and CSRF are shown once.
type Grant struct {
	Token secret.Value
	CSRF  secret.Value
	View  SessionView
}

// Current is an authenticated session for one request.
type Current struct {
	SessionID uuid.UUID
	View      SessionView
	// RecentMFA reports a TOTP verification within domain.RecentMFAWindow.
	RecentMFA     bool
	mfaVerifiedAt *time.Time
	csrf          []byte
	csrfToken     secret.Value
	authMethod    string
}

type currentKey struct{}

// WithCurrent returns ctx carrying the authenticated session. Adapters of
// other modules read it with CurrentFrom.
func WithCurrent(ctx context.Context, c Current) context.Context {
	return context.WithValue(ctx, currentKey{}, c)
}

// CurrentFrom returns the authenticated session of the request, if any.
func CurrentFrom(ctx context.Context) (Current, bool) {
	c, ok := ctx.Value(currentKey{}).(Current)
	return c, ok
}

// CSRFToken returns the session's CSRF token so a reloaded page can obtain
// it again with the cookie alone.
func (c Current) CSRFToken() secret.Value { return c.csrfToken }

// csrfFor derives the session's CSRF token from its bearer token. It is
// session-bound, rotates with the session, and is never stored in clear.
func (s *Service) csrfFor(token secret.Value) []byte {
	raw := token.Expose()
	defer clear(raw)
	return []byte(base64.RawURLEncoding.EncodeToString(s.cfg.Tokens.Digest("csrf-token", raw)))
}

// TOTPEnrollment carries a new secret for display.
type TOTPEnrollment struct {
	Secret string
	URI    string
}

// BootstrapInput is the first owner's data and the operator's setup token.
type BootstrapInput struct {
	Email         string
	DisplayName   string
	Password      secret.Value
	WorkspaceName string
	SetupToken    secret.Value
}

func userActor(id uuid.UUID) audit.Actor { return audit.Actor{Type: audit.ActorUser, ID: id.String()} }

var anonymous = audit.Actor{Type: audit.ActorSystem, ID: "auth"}

func (s *Service) systemScope(actor audit.Actor, m RequestMeta) db.Scope {
	sc, err := db.SystemScope(actor, m.info())
	if err != nil {
		panic(err) // actors are constructed in this package and always valid
	}
	return sc
}

func (s *Service) now() time.Time { return s.cfg.Clock.Now() }

func (s *Service) user(ctx context.Context, id uuid.UUID) (User, error) {
	var u User
	err := s.cfg.Store.Read(ctx, s.systemScope(userActor(id), RequestMeta{}), func(ctx context.Context, q db.Querier) error {
		var err error
		u, err = s.cfg.Repo.UserByID(ctx, q, id)
		return err
	})
	return u, err
}
