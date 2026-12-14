package app

import (
	"context"
	"errors"

	"github.com/google/uuid"

	"github.com/qali-project/qali/internal/identity/domain"
	"github.com/qali-project/qali/internal/platform/audit"
	"github.com/qali-project/qali/internal/platform/crypto"
	"github.com/qali-project/qali/internal/platform/db"
	"github.com/qali-project/qali/internal/platform/secret"
)

func totpContext(user uuid.UUID) crypto.Context {
	return crypto.Context{WorkspaceID: installationScope, OwnerType: "user", OwnerID: user.String(), SecretType: "totp_secret", SchemaVersion: 1}
}

// installationDEK returns the installation DEK, creating it on first use.
func (s *Service) installationDEK(ctx context.Context, q db.Querier) (crypto.WrappedDEK, error) {
	dek, err := s.cfg.Repo.DEK(ctx, q, installationScope)
	if err == nil {
		return dek, nil
	}
	if !errors.Is(err, db.ErrNotFound) {
		return crypto.WrappedDEK{}, err
	}
	fresh, err := s.cfg.Keyring.NewDEK(installationScope)
	if err != nil {
		return crypto.WrappedDEK{}, err
	}
	if err := s.cfg.Repo.InsertDEK(ctx, q, installationScope, fresh, s.now()); err != nil {
		return crypto.WrappedDEK{}, err
	}
	return s.cfg.Repo.DEK(ctx, q, installationScope)
}

func (s *Service) totpSecret(ctx context.Context, q db.Querier, u User) ([]byte, error) {
	if u.TOTP == nil {
		return nil, ErrEnrollmentNotStarted
	}
	dek, err := s.cfg.Repo.DEK(ctx, q, installationScope)
	if err != nil {
		return nil, err
	}
	plain, err := s.cfg.Keyring.Open(dek, totpContext(u.ID), *u.TOTP)
	if err != nil {
		return nil, err
	}
	return plain.Expose(), nil
}

// verifyTOTP checks a code against the user's secret and stored last step.
func (s *Service) verifyTOTP(ctx context.Context, u User, code string, m RequestMeta) (int64, error) {
	var secretBytes []byte
	err := s.cfg.Store.Read(ctx, s.systemScope(userActor(u.ID), m), func(ctx context.Context, q db.Querier) error {
		var err error
		secretBytes, err = s.totpSecret(ctx, q, u)
		return err
	})
	if err != nil {
		return 0, err
	}
	defer clear(secretBytes)
	step, ok := domain.VerifyTOTP(secretBytes, code, s.now(), u.TOTPLastStep)
	if !ok {
		return 0, ErrInvalidCode
	}
	return step, nil
}

// mfaFailure audits a wrong TOTP code; reserveMFAAttempt already counted it.
func (s *Service) mfaFailure(ctx context.Context, u User, m RequestMeta, action string) error {
	err := s.cfg.Store.Write(ctx, s.systemScope(userActor(u.ID), m), func(ctx context.Context, tx *db.WriteTx) error {
		return tx.Audit(ctx, audit.Entry{Action: action, TargetType: "user", TargetID: u.ID.String(), Outcome: audit.Failure})
	})
	if err != nil {
		return err
	}
	return ErrInvalidCode
}

// CompleteMFAChallenge activates an mfa_challenge session with a TOTP code.
func (s *Service) CompleteMFAChallenge(ctx context.Context, c Current, code string, m RequestMeta) (Grant, error) {
	if c.View.State != domain.StateMFAChallenge {
		return Grant{}, ErrUnauthenticated
	}
	key, err := s.reserveMFAAttempt(ctx, c.View.UserID)
	if err != nil {
		return Grant{}, err
	}
	u, err := s.user(ctx, c.View.UserID)
	if err != nil {
		return Grant{}, err
	}
	step, err := s.verifyTOTP(ctx, u, code, m)
	if errors.Is(err, ErrInvalidCode) {
		return Grant{}, s.mfaFailure(ctx, u, m, "auth.mfa_challenge_failed")
	}
	if err != nil {
		return Grant{}, err
	}
	var grant Grant
	err = s.cfg.Store.Write(ctx, s.systemScope(userActor(u.ID), m), func(ctx context.Context, tx *db.WriteTx) error {
		if advanced, err := s.cfg.Repo.AdvanceTOTPStep(ctx, tx, u.ID, step); err != nil {
			return err
		} else if !advanced {
			return ErrInvalidCode // a concurrent request used this code
		}
		if err := s.clearThrottle(ctx, tx, key, "account"); err != nil {
			return err
		}
		var err error
		if grant, err = s.rotate(ctx, tx, c, u, domain.StateActive, m); err != nil {
			return err
		}
		return tx.Audit(ctx, audit.Entry{Action: "auth.mfa_challenge", TargetType: "user", TargetID: u.ID.String(), Outcome: audit.Success})
	})
	return grant, err
}

// StepUp verifies a TOTP code for a sensitive action, records recent MFA,
// and rotates the session (RBAC.md: session IDs rotate on step-up).
func (s *Service) StepUp(ctx context.Context, c Current, code string, m RequestMeta) (Grant, error) {
	key, err := s.reserveMFAAttempt(ctx, c.View.UserID)
	if err != nil {
		return Grant{}, err
	}
	u, err := s.user(ctx, c.View.UserID)
	if err != nil {
		return Grant{}, err
	}
	if u.TOTPConfirmedAt == nil {
		return Grant{}, ErrEnrollmentNotStarted
	}
	step, err := s.verifyTOTP(ctx, u, code, m)
	if errors.Is(err, ErrInvalidCode) {
		return Grant{}, s.mfaFailure(ctx, u, m, "auth.mfa_step_up_failed")
	}
	if err != nil {
		return Grant{}, err
	}
	var grant Grant
	err = s.cfg.Store.Write(ctx, s.systemScope(userActor(u.ID), m), func(ctx context.Context, tx *db.WriteTx) error {
		if advanced, err := s.cfg.Repo.AdvanceTOTPStep(ctx, tx, u.ID, step); err != nil {
			return err
		} else if !advanced {
			return ErrInvalidCode
		}
		if err := s.clearThrottle(ctx, tx, key, "account"); err != nil {
			return err
		}
		var err error
		if grant, err = s.rotate(ctx, tx, c, u, domain.StateActive, m); err != nil {
			return err
		}
		return tx.Audit(ctx, audit.Entry{Action: "auth.mfa_step_up", TargetType: "user", TargetID: u.ID.String(), Outcome: audit.Success})
	})
	return grant, err
}

// BeginTOTPEnrollment stores a new unconfirmed secret and returns it once.
func (s *Service) BeginTOTPEnrollment(ctx context.Context, c Current, m RequestMeta) (TOTPEnrollment, error) {
	u, err := s.user(ctx, c.View.UserID)
	if err != nil {
		return TOTPEnrollment{}, err
	}
	if u.TOTPConfirmedAt != nil {
		return TOTPEnrollment{}, ErrAlreadyEnrolled
	}
	raw := domain.NewTOTPSecret()
	defer clear(raw)
	err = s.cfg.Store.Write(ctx, s.systemScope(userActor(u.ID), m), func(ctx context.Context, tx *db.WriteTx) error {
		dek, err := s.installationDEK(ctx, tx)
		if err != nil {
			return err
		}
		sealed, err := s.cfg.Keyring.Seal(dek, totpContext(u.ID), secret.New(raw))
		if err != nil {
			return err
		}
		if err := s.cfg.Repo.SetTOTPSecret(ctx, tx, u.ID, dek.ID, sealed, s.now()); err != nil {
			return err
		}
		return tx.Audit(ctx, audit.Entry{Action: "auth.mfa_enroll_start", TargetType: "user", TargetID: u.ID.String(), Outcome: audit.Success})
	})
	if err != nil {
		return TOTPEnrollment{}, err
	}
	return TOTPEnrollment{Secret: domain.EncodeTOTPSecret(raw), URI: domain.TOTPURI(s.cfg.Issuer, u.Email, raw)}, nil
}

// newRecoveryCodes generates a set and its hashes.
func (s *Service) newRecoveryCodes() ([]string, []RecoveryRecord, error) {
	codes := domain.NewRecoveryCodes()
	display := make([]string, 0, len(codes))
	records := make([]RecoveryRecord, 0, len(codes))
	for _, c := range codes {
		hash, err := s.cfg.Passwords.Hash(secret.New([]byte(c.Secret)))
		if err != nil {
			return nil, nil, err
		}
		id, err := s.cfg.NewID()
		if err != nil {
			return nil, nil, err
		}
		display = append(display, c.Display)
		records = append(records, RecoveryRecord{ID: id, Lookup: c.Lookup, Hash: hash})
	}
	return display, records, nil
}

// ConfirmTOTPEnrollment enables TOTP, rotates the session to active, and
// returns recovery codes once.
func (s *Service) ConfirmTOTPEnrollment(ctx context.Context, c Current, code string, m RequestMeta) (Grant, []string, error) {
	u, err := s.user(ctx, c.View.UserID)
	if err != nil {
		return Grant{}, nil, err
	}
	if u.TOTPConfirmedAt != nil {
		return Grant{}, nil, ErrAlreadyEnrolled
	}
	key, err := s.reserveMFAAttempt(ctx, u.ID)
	if err != nil {
		return Grant{}, nil, err
	}
	step, err := s.verifyTOTP(ctx, u, code, m)
	if errors.Is(err, ErrInvalidCode) {
		return Grant{}, nil, s.mfaFailure(ctx, u, m, "auth.mfa_enroll_failed")
	}
	if err != nil {
		return Grant{}, nil, err
	}
	display, records, err := s.newRecoveryCodes()
	if err != nil {
		return Grant{}, nil, err
	}
	var grant Grant
	err = s.cfg.Store.Write(ctx, s.systemScope(userActor(u.ID), m), func(ctx context.Context, tx *db.WriteTx) error {
		now := s.now()
		if confirmed, err := s.cfg.Repo.ConfirmTOTP(ctx, tx, u.ID, step, now); err != nil {
			return err
		} else if !confirmed {
			return ErrAlreadyEnrolled
		}
		if err := s.cfg.Repo.ReplaceRecoveryCodes(ctx, tx, u.ID, records, now); err != nil {
			return err
		}
		if err := s.clearThrottle(ctx, tx, key, "account"); err != nil {
			return err
		}
		u.TOTPConfirmedAt = &now
		var err error
		if grant, err = s.rotate(ctx, tx, c, u, domain.StateActive, m); err != nil {
			return err
		}
		return tx.Audit(ctx, audit.Entry{Action: "auth.mfa_enroll", TargetType: "user", TargetID: u.ID.String(), Outcome: audit.Success})
	})
	if err != nil {
		return Grant{}, nil, err
	}
	return grant, display, nil
}

// RegenerateRecoveryCodes replaces the user's codes after a TOTP check.
func (s *Service) RegenerateRecoveryCodes(ctx context.Context, c Current, code string, m RequestMeta) ([]string, error) {
	u, err := s.user(ctx, c.View.UserID)
	if err != nil {
		return nil, err
	}
	if u.TOTPConfirmedAt == nil {
		return nil, ErrEnrollmentNotStarted
	}
	key, err := s.reserveMFAAttempt(ctx, u.ID)
	if err != nil {
		return nil, err
	}
	step, err := s.verifyTOTP(ctx, u, code, m)
	if errors.Is(err, ErrInvalidCode) {
		return nil, s.mfaFailure(ctx, u, m, "auth.recovery_codes_failed")
	}
	if err != nil {
		return nil, err
	}
	display, records, err := s.newRecoveryCodes()
	if err != nil {
		return nil, err
	}
	err = s.cfg.Store.Write(ctx, s.systemScope(userActor(u.ID), m), func(ctx context.Context, tx *db.WriteTx) error {
		if advanced, err := s.cfg.Repo.AdvanceTOTPStep(ctx, tx, u.ID, step); err != nil {
			return err
		} else if !advanced {
			return ErrInvalidCode
		}
		if err := s.cfg.Repo.ReplaceRecoveryCodes(ctx, tx, u.ID, records, s.now()); err != nil {
			return err
		}
		if err := s.clearThrottle(ctx, tx, key, "account"); err != nil {
			return err
		}
		return tx.Audit(ctx, audit.Entry{Action: "auth.recovery_codes_regenerated", TargetType: "user", TargetID: u.ID.String(), Outcome: audit.Success})
	})
	if err != nil {
		return nil, err
	}
	return display, nil
}
