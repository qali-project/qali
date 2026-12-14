package domain

import (
	"testing"

	"github.com/google/uuid"
)

func TestRunSelectionAndSnapshot(t *testing.T) {
	a, b := uuid.New(), uuid.New()
	for _, bad := range [][]uuid.UUID{nil, {a, a}, {uuid.Nil}, make([]uuid.UUID, 101)} {
		if ValidateSelection(bad) == nil {
			t.Errorf("accepted invalid selection of size %d", len(bad))
		}
	}
	if err := ValidateSelection([]uuid.UUID{b, a}); err != nil {
		t.Fatal(err)
	}
	for _, v := range []int32{0, -1} {
		if ValidateSnapshot(a, v, false) == nil {
			t.Fatal("invalid version")
		}
	}
	if ValidateSnapshot(a, 1, true) == nil || ValidateSnapshot(uuid.Nil, 1, false) == nil || ValidateSnapshot(a, 2, false) != nil {
		t.Fatal("snapshot must identify an active revision")
	}
}

func TestRunLifecycleAndAssignment(t *testing.T) {
	for _, pair := range [][2]string{{"planned", "active"}, {"active", "paused"}, {"paused", "active"}, {"active", "completed"}, {"planned", "aborted"}, {"paused", "aborted"}} {
		if !CanTransition(pair[0], pair[1]) {
			t.Errorf("rejected %v", pair)
		}
	}
	for _, pair := range [][2]string{{"completed", "active"}, {"planned", "completed"}, {"aborted", "paused"}, {"paused", "paused"}, {"active", "unknown"}} {
		if CanTransition(pair[0], pair[1]) {
			t.Errorf("accepted %v", pair)
		}
	}
	id := uuid.New()
	if !CanAssign("planned", &id, true) || !CanAssign("paused", nil, false) || CanAssign("active", &id, false) || CanAssign("completed", &id, true) || CanAssign("aborted", nil, true) {
		t.Fatal("assignment eligibility")
	}
}

func TestRunModes(t *testing.T) {
	id := uuid.New()
	ids := []uuid.UUID{id}
	if state, err := InitialRunState("express", nil, nil, ids); err != nil || state != "active" {
		t.Fatal("express run must start immediately")
	}
	if state, err := InitialRunState("configured", &id, &id, nil); err != nil || state != "planned" {
		t.Fatal("configured run must begin planned")
	}
	if _, err := InitialRunState("configured", &id, nil, ids); err == nil {
		t.Fatal("two selection sources")
	}
	if _, err := InitialRunState("express", nil, nil, nil); err == nil {
		t.Fatal("empty express run")
	}
	if _, err := InitialRunState("express", nil, &id, ids); err == nil {
		t.Fatal("express run with environment")
	}
}
