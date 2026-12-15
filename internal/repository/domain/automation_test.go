package domain

import (
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestAutomationPolicy(t *testing.T) {
	now := time.Unix(0, 0)
	if !CIAllowed([]string{"runs:create"}, "runs:create", nil, now.Add(time.Hour), now) || CIAllowed([]string{"runs:create"}, "results:submit", nil, now.Add(time.Hour), now) || CIAllowed([]string{"runs:create"}, "runs:create", &now, now.Add(time.Hour), now) || CIAllowed([]string{"runs:create"}, "runs:create", nil, now, now) {
		t.Fatal("scopes or lifetime")
	}
	for _, bad := range [][]string{{}, {"users:create"}, {"runs:create", "runs:create"}} {
		if ValidScopes(bad) {
			t.Fatal(bad)
		}
	}
	if !ValidScopes(DefaultScopes()) || ValidLifetime(366) || !ValidLifetime(90) || ValidLifetime(-1) {
		t.Fatal("credential policy")
	}
	id := uuid.New()
	for _, tc := range []struct{ input, status, kind string }{{"error", "failed", "error"}, {"failed", "failed", "failure"}, {"passed", "passed", ""}, {"blocked", "blocked", ""}, {"skipped", "skipped", ""}} {
		r := AutomationInput{Name: "checkout", Status: tc.input, CaseID: &id}
		status, kind, ok := r.Normalize()
		if !ok || status != tc.status || kind != tc.kind {
			t.Fatal(tc)
		}
	}
	for _, r := range []AutomationInput{{Name: "", Status: "passed"}, {Name: "broken", Status: "untested"}, {Name: "test", Status: "passed", DurationMs: -1}} {
		if _, _, ok := r.Normalize(); ok {
			t.Fatal(r)
		}
	}
	if !MatchesCase(&id, 1, false) || MatchesCase(nil, 1, false) || MatchesCase(&id, 0, false) || MatchesCase(&id, 2, true) {
		t.Fatal("mapping")
	}
	if CanIngest(true, 0, 1) || CanIngest(false, 0, 101) || CanIngest(false, 10000, 1) || !CanIngest(false, 9999, 1) {
		t.Fatal("run limits")
	}
	if ReplayConflict([]byte("x"), []byte("x")) || !ReplayConflict([]byte("x"), []byte("y")) {
		t.Fatal("retry")
	}
}
