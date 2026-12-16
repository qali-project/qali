package domain_test

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/qali-project/qali/internal/repository/domain"
)

func draft() domain.Content {
	return domain.Content{SchemaVersion: 1, Title: "Sign in", Status: domain.Draft, Priority: "normal", Severity: "major", Type: "functional", Steps: []domain.Step{{}}}
}

func TestContentValidationAndTransitions(t *testing.T) {
	for _, tc := range []struct {
		name   string
		change func(*domain.Content)
	}{
		{"empty title", func(c *domain.Content) { c.Title = " " }},
		{"long title", func(c *domain.Content) { c.Title = strings.Repeat("界", 201) }},
		{"bad UTF8", func(c *domain.Content) { c.Title = string([]byte{0xff}) }},
		{"NUL", func(c *domain.Content) { c.Description = "a\x00b" }},
		{"long text", func(c *domain.Content) { c.Preconditions = strings.Repeat("界", 10001) }},
		{"schema", func(c *domain.Content) { c.SchemaVersion = 2 }},
		{"status", func(c *domain.Content) { c.Status = "unknown" }},
		{"priority", func(c *domain.Content) { c.Priority = "urgent" }},
		{"severity", func(c *domain.Content) { c.Severity = "unknown" }},
		{"type", func(c *domain.Content) { c.Type = "unknown" }},
		{"no steps", func(c *domain.Content) { c.Steps = nil }},
		{"too many steps", func(c *domain.Content) { c.Steps = make([]domain.Step, 201) }},
		{"too many tags", func(c *domain.Content) {
			for range 21 {
				c.Tags = append(c.Tags, "tag")
			}
		}},
		{"empty tag", func(c *domain.Content) { c.Tags = []string{" "} }},
		{"invalid UTF8 tag", func(c *domain.Content) { c.Tags = []string{string([]byte{0xff})} }},
		{"long tag", func(c *domain.Content) { c.Tags = []string{strings.Repeat("界", 51)} }},
		{"oversized document", func(c *domain.Content) {
			c.Steps = make([]domain.Step, 200)
			for i := range c.Steps {
				c.Steps[i].Data = strings.Repeat("x", 10000)
			}
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := draft()
			tc.change(&c)
			if _, err := c.Normalize(); !errors.Is(err, domain.ErrInvalidInput) {
				t.Fatalf("invalid content accepted: %v", err)
			}
		})
	}
	c := draft()
	if _, err := c.Normalize(); err != nil {
		t.Fatal(err)
	}
	c.Status = domain.Ready
	if _, err := c.Normalize(); !errors.Is(err, domain.ErrInvalidInput) {
		t.Fatal("empty ready step accepted")
	}
	c.Steps = []domain.Step{{Action: "Enter credentials", ExpectedResult: "Home page"}}
	if _, err := c.Normalize(); err != nil {
		t.Fatal(err)
	}
	c.Status = domain.Deprecated
	if _, err := c.Normalize(); err != nil {
		t.Fatal(err)
	}
	c.Status = domain.Draft
	if _, err := c.Normalize(); err != nil {
		t.Fatal(err)
	}
}

func TestRevisionPreservesContentAndStepOrder(t *testing.T) {
	c := draft()
	c.Title = "  Sign in  "
	c.Tags = []string{" Z ", "a", "A"}
	c.Steps = []domain.Step{{Action: "first"}, {Action: "second"}}
	r, err := domain.NewRevision(uuid.New(), uuid.New(), 1, c, uuid.New(), time.Date(2026, 11, 8, 0, 0, 0, 0, time.UTC), "create")
	if err != nil {
		t.Fatal(err)
	}
	c.Steps[0].Action = "changed"
	c.Tags[0] = "changed"
	if r.Content.Title != "Sign in" || r.Content.Steps[0].Action != "first" || r.Content.Steps[1].Action != "second" || len(r.Content.Tags) != 2 || r.Content.Tags[0] != "a" || r.Content.Tags[1] != "z" {
		t.Fatalf("revision mutated or reordered: %+v", r.Content)
	}
	restored, err := domain.NewRevision(uuid.New(), r.CaseID, 2, r.Content, uuid.New(), r.CreatedAt, "revision_restore")
	if err != nil {
		t.Fatal(err)
	}
	restored.Content.Steps[0].Action = "new edit"
	if r.Content.Steps[0].Action != "first" || restored.Version != 2 {
		t.Fatal("restoration rewrote history")
	}
}

func TestSuiteParentAndVersionPolicy(t *testing.T) {
	id, parent := uuid.New(), uuid.New()
	if err := domain.CheckParent(id, []uuid.UUID{parent}); err != nil {
		t.Fatal(err)
	}
	if err := domain.CheckParent(id, []uuid.UUID{parent, id}); !errors.Is(err, domain.ErrSuiteCycle) {
		t.Fatal("cycle accepted")
	}
	if err := domain.CheckParent(id, []uuid.UUID{parent, parent}); !errors.Is(err, domain.ErrSuiteCycle) {
		t.Fatal("corrupt ancestry accepted")
	}
	chain := make([]uuid.UUID, 32)
	for i := range chain {
		chain[i] = uuid.New()
	}
	if err := domain.CheckParent(id, chain); !errors.Is(err, domain.ErrSuiteDepth) {
		t.Fatal("unbounded depth accepted")
	}
	if err := domain.CheckVersion(1, nil); !errors.Is(err, domain.ErrIfMatchRequired) {
		t.Fatal(err)
	}
	stale := int32(0)
	if err := domain.CheckVersion(1, &stale); !errors.Is(err, domain.ErrVersionMismatch) {
		t.Fatal(err)
	}
	current := int32(1)
	if err := domain.CheckVersion(1, &current); err != nil {
		t.Fatal(err)
	}
}

func TestRevisionRejectsInvalidAttributionAndContent(t *testing.T) {
	id, caseID, actor := uuid.New(), uuid.New(), uuid.New()
	at := time.Date(2026, 11, 8, 0, 0, 0, 0, time.UTC)
	for _, tc := range []struct {
		name              string
		id, caseID, actor uuid.UUID
		version           int32
		at                time.Time
		change            string
		content           domain.Content
	}{
		{"missing revision id", uuid.Nil, caseID, actor, 1, at, "create", draft()},
		{"missing case", id, uuid.Nil, actor, 1, at, "create", draft()},
		{"missing actor", id, caseID, uuid.Nil, 1, at, "create", draft()},
		{"invalid version", id, caseID, actor, 0, at, "create", draft()},
		{"missing timestamp", id, caseID, actor, 1, time.Time{}, "create", draft()},
		{"invalid change", id, caseID, actor, 1, at, "purge", draft()},
		{"invalid snapshot", id, caseID, actor, 1, at, "create", domain.Content{}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := domain.NewRevision(tc.id, tc.caseID, tc.version, tc.content, tc.actor, tc.at, tc.change); !errors.Is(err, domain.ErrInvalidInput) {
				t.Fatalf("accepted invalid revision: %v", err)
			}
		})
	}
}

func TestSuitePlacementBoundariesAndNames(t *testing.T) {
	chain := make([]uuid.UUID, 32)
	for i := range chain {
		chain[i] = uuid.New()
	}
	for _, tc := range []struct {
		ancestors []uuid.UUID
		height    int32
		want      error
	}{
		{chain, 0, nil}, {chain[:31], 1, nil}, {chain[:31], 2, domain.ErrSuiteDepth}, {nil, -1, domain.ErrSuiteDepth}, {nil, 33, domain.ErrSuiteDepth}, {[]uuid.UUID{uuid.Nil}, 1, domain.ErrSuiteCycle},
	} {
		if err := domain.CheckPlacement(uuid.New(), tc.ancestors, tc.height); !errors.Is(err, tc.want) {
			t.Fatalf("placement height%d: %v", tc.height, err)
		}
	}
	for _, name := range []string{"", " ", strings.Repeat("я", 201), "bad\x00name", string([]byte{0xff})} {
		if _, err := domain.SuiteName(name); !errors.Is(err, domain.ErrInvalidInput) {
			t.Fatalf("invalid suite name accepted: %q", name)
		}
	}
	if name, err := domain.SuiteName("  Valid  "); err != nil || name != "Valid" {
		t.Fatal("suite name not normalized")
	}
}

func TestContentTextAndJSONBudgets(t *testing.T) {
	c := draft()
	c.Description = strings.Repeat("я", 10000)
	if _, err := c.Normalize(); err != nil {
		t.Fatalf("boundary rejected: %v", err)
	}
	c.Steps = []domain.Step{{Action: "bad\x00action"}}
	if _, err := c.Normalize(); !errors.Is(err, domain.ErrInvalidInput) {
		t.Fatal("NUL step accepted")
	}
	c = draft()
	c.Steps = make([]domain.Step, 10)
	for i := range c.Steps {
		c.Steps[i].Data = strings.Repeat("<", 10000)
	}
	if _, err := c.Normalize(); !errors.Is(err, domain.ErrInvalidInput) {
		t.Fatal("oversized escaped JSON accepted")
	}
}
