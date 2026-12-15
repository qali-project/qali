package domain

import (
	"bytes"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
)

func DefaultScopes() []string {
	return []string{"runs:create", "results:submit", "artifacts:upload", "runs:complete"}
}

func ValidScopes(scopes []string) bool {
	if len(scopes) == 0 || len(scopes) > 4 {
		return false
	}
	for i, scope := range scopes {
		if !slices.Contains(DefaultScopes(), scope) || slices.Contains(scopes[:i], scope) {
			return false
		}
	}
	return true
}

func CIAllowed(scopes []string, scope string, revoked *time.Time, expires, now time.Time) bool {
	return revoked == nil && now.Before(expires) && ValidScopes(scopes) && slices.Contains(scopes, scope)
}

func ValidLifetime(days int32) bool { return days > 0 && days <= 365 }

func CIName(s string) bool {
	return strings.TrimSpace(s) != "" && validText(s, 200) && !strings.Contains(s, "qali_ci_")
}

type AutomationInput struct {
	Name       string     `json:"name"`
	CaseID     *uuid.UUID `json:"caseId,omitempty"`
	Status     string     `json:"status"`
	DurationMs int64      `json:"durationMs"`
}

func (in AutomationInput) Normalize() (status, kind string, ok bool) {
	if !CIName(in.Name) || in.DurationMs < 0 || in.DurationMs > 900719925474 {
		return "", "", false
	}
	switch in.Status {
	case "error":
		return "failed", "error", true
	case "failed":
		return "failed", "failure", true
	default:
		return in.Status, "", finalStatus(in.Status)
	}
}

func MatchesCase(id *uuid.UUID, version int32, deleted bool) bool {
	return id != nil && *id != uuid.Nil && version > 0 && !deleted
}

func CanIngest(done bool, count int32, size int) bool {
	return !done && size > 0 && size <= 100 && int(count)+size <= 10000
}

func ReplayConflict(existing, incoming []byte) bool { return !bytes.Equal(existing, incoming) }
