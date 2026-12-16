package app

import (
	"context"
	"errors"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/qali-project/qali/internal/identity/domain"
	"github.com/qali-project/qali/internal/platform/audit"
	"github.com/qali-project/qali/internal/platform/crypto"
	"github.com/qali-project/qali/internal/platform/db"
	"github.com/qali-project/qali/internal/platform/secret"
)

// SetupRequired reports whether no owner exists yet.
func (s *Service) SetupRequired(ctx context.Context) (bool, error) {
	var exists bool
	err := s.cfg.Store.Read(ctx, s.systemScope(anonymous, RequestMeta{}), func(ctx context.Context, q db.Querier) error {
		var err error
		exists, err = s.cfg.Repo.InstallationExists(ctx, q)
		return err
	})
	return !exists, err
}

func cleanName(s string, maxLen int) (string, error) {
	s = strings.TrimSpace(s)
	if s == "" || utf8.RuneCountInString(s) > maxLen {
		return "", ErrInvalidInput
	}
	return s, nil
}

// Bootstrap creates the first owner, workspace, and membership, and returns
// a session that must enroll in TOTP. Concurrent calls create exactly one
// owner; later calls fail with ErrAlreadyBootstrapped.
func (s *Service) Bootstrap(ctx context.Context, in BootstrapInput, m RequestMeta) (Grant, error) {
	email, err := domain.NormalizeEmail(in.Email)
	if err != nil {
		return Grant{}, err
	}
	pw := in.Password.Expose()
	defer clear(pw)
	if err := domain.ValidatePassword(string(pw), email); err != nil {
		return Grant{}, err
	}
	name, err := cleanName(in.DisplayName, 200)
	if err != nil {
		return Grant{}, err
	}
	workspaceName, err := cleanName(in.WorkspaceName, 120)
	if err != nil {
		return Grant{}, err
	}
	if required, err := s.SetupRequired(ctx); err != nil {
		return Grant{}, err
	} else if !required {
		return Grant{}, ErrAlreadyBootstrapped
	}
	// Check the operator's token before the deliberately slow hash.
	if err := s.cfg.Store.Read(ctx, s.systemScope(anonymous, m), func(ctx context.Context, q db.Querier) error {
		_, err := s.setupToken(ctx, q, in.SetupToken)
		return err
	}); err != nil {
		return Grant{}, err
	}
	hash, err := s.cfg.Passwords.Hash(in.Password)
	if err != nil {
		return Grant{}, err
	}
	userID, err := s.cfg.NewID()
	if err != nil {
		return Grant{}, err
	}
	workspaceID, err := s.cfg.NewID()
	if err != nil {
		return Grant{}, err
	}
	scope, err := db.WorkspaceScope(workspaceID, userActor(userID), m.info())
	if err != nil {
		return Grant{}, err
	}
	user := User{ID: userID, Email: email, DisplayName: name, PasswordHash: hash, Active: true}
	var grant Grant
	err = s.cfg.Store.Write(ctx, scope, func(ctx context.Context, tx *db.WriteTx) error {
		now := s.now()
		tok, err := s.setupToken(ctx, tx, in.SetupToken)
		if err != nil {
			return err
		}
		if used, err := s.cfg.Repo.UseSetupToken(ctx, tx, tok.ID, now); err != nil {
			return err
		} else if !used {
			return ErrInvalidSetupToken // a concurrent bootstrap used it
		}
		if err := s.cfg.Repo.InsertInstallation(ctx, tx, userID, workspaceID, now); err != nil {
			if errors.Is(db.MapError(err), db.ErrConflict) {
				return ErrAlreadyBootstrapped
			}
			return err
		}
		if err := s.cfg.Repo.InsertUser(ctx, tx, user, now); err != nil {
			return err
		}
		if err := s.cfg.Workspaces().BootstrapOwner(ctx, tx, userID, workspaceName, now); err != nil {
			return err
		}
		if grant, err = s.issueSession(ctx, tx, user, domain.StateMFAEnrollment, "bootstrap", nil, m); err != nil {
			return err
		}
		return tx.Audit(ctx, audit.Entry{Action: "auth.bootstrap", TargetType: "user", TargetID: userID.String(), Outcome: audit.Success,
			Metadata: map[string]any{"workspace_id": workspaceID.String()}})
	})
	return grant, err
}

// setupToken finds and verifies an unused, unexpired setup token. Every
// failure is ErrInvalidSetupToken.
func (s *Service) setupToken(ctx context.Context, q db.Querier, token secret.Value) (SetupToken, error) {
	lookup, err := crypto.LookupID(crypto.TokenSetup, token)
	if err != nil {
		return SetupToken{}, ErrInvalidSetupToken
	}
	tok, err := s.cfg.Repo.SetupTokenByLookup(ctx, q, lookup)
	if errors.Is(err, db.ErrNotFound) {
		return SetupToken{}, ErrInvalidSetupToken
	}
	if err != nil {
		return SetupToken{}, err
	}
	if s.cfg.Tokens.Verify(crypto.TokenSetup, token, crypto.TokenRecord{
		Type: crypto.TokenSetup.Name, LookupID: tok.LookupID, Verifier: tok.Verifier, KeyVersion: tok.KeyVersion,
	}) != nil || tok.UsedAt != nil || !s.now().Before(tok.ExpiresAt) {
		return SetupToken{}, ErrInvalidSetupToken
	}
	return tok, nil
}

// IssueSetupToken returns, once, a single-use token that authorizes the
// first-owner bootstrap for one hour (operator CLI, REVIEW-001). It fails
// once the installation has an owner.
func (s *Service) IssueSetupToken(ctx context.Context, operator string) (secret.Value, time.Time, error) {
	if required, err := s.SetupRequired(ctx); err != nil {
		return secret.Value{}, time.Time{}, err
	} else if !required {
		return secret.Value{}, time.Time{}, ErrAlreadyBootstrapped
	}
	raw, rec, err := s.cfg.Tokens.Issue(crypto.TokenSetup)
	if err != nil {
		return secret.Value{}, time.Time{}, err
	}
	id, err := s.cfg.NewID()
	if err != nil {
		return secret.Value{}, time.Time{}, err
	}
	now := s.now()
	expires := now.Add(setupLifetime)
	actor := audit.Actor{Type: audit.ActorOperator, ID: operator}
	err = s.cfg.Store.Write(ctx, s.systemScope(actor, RequestMeta{}), func(ctx context.Context, tx *db.WriteTx) error {
		if err := s.cfg.Repo.InsertSetupToken(ctx, tx, SetupToken{
			ID: id, LookupID: rec.LookupID, Verifier: rec.Verifier, KeyVersion: rec.KeyVersion,
			IssuedBy: operator, CreatedAt: now, ExpiresAt: expires,
		}); err != nil {
			return err
		}
		return tx.Audit(ctx, audit.Entry{Action: "auth.setup_token_issued", TargetType: "installation", TargetID: id.String(), Outcome: audit.Success})
	})
	if err != nil {
		return secret.Value{}, time.Time{}, err
	}
	return raw, expires, nil
}
