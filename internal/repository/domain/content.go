// Package domain defines plain-text case content and immutable revisions.
package domain

import (
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
)

var (
	ErrInvalidInput    = errors.New("repository: invalid input")
	ErrSuiteCycle      = errors.New("repository: suite cycle")
	ErrSuiteDepth      = errors.New("repository: suite depth exceeded")
	ErrIfMatchRequired = errors.New("repository: If-Match required")
	ErrVersionMismatch = errors.New("repository: version mismatch")
	ErrArchived        = errors.New("repository: project is archived")
	ErrNotEmpty        = errors.New("repository: suite is not empty")
)

type Status string

const (
	Draft                Status = "draft"
	Ready                Status = "ready"
	Deprecated           Status = "deprecated"
	MaxTextRunes                = 10000
	MaxSuiteDepth               = 32
	MaxDocumentTextBytes        = 256 << 10
	MaxDocumentJSONBytes        = 512 << 10
)

type Step struct {
	Action         string `json:"action"`
	Data           string `json:"data"`
	ExpectedResult string `json:"expectedResult"`
}

type Content struct {
	SchemaVersion int      `json:"schemaVersion"`
	Title         string   `json:"title"`
	Description   string   `json:"description"`
	Preconditions string   `json:"preconditions"`
	Status        Status   `json:"status"`
	Priority      string   `json:"priority"`
	Severity      string   `json:"severity"`
	Type          string   `json:"type"`
	Tags          []string `json:"tags"`
	Steps         []Step   `json:"steps"`
}

func validText(text string, limit int) bool {
	return utf8.ValidString(text) && !strings.ContainsRune(text, 0) && utf8.RuneCountInString(text) <= limit
}

// Normalize returns an independent canonical value. Drafts permit an unfinished
// step for quick capture; ready cases require action and expected result.
func (c Content) Normalize() (Content, error) {
	c.Title = strings.TrimSpace(c.Title)
	if c.SchemaVersion != 1 || c.Title == "" || !validText(c.Title, 200) || !slices.Contains([]Status{Draft, Ready, Deprecated}, c.Status) ||
		!slices.Contains([]string{"low", "normal", "high"}, c.Priority) || !slices.Contains([]string{"trivial", "minor", "major", "critical", "blocker"}, c.Severity) ||
		!slices.Contains([]string{"functional", "regression", "smoke", "other"}, c.Type) || len(c.Steps) < 1 || len(c.Steps) > 200 || len(c.Tags) > 20 {
		return Content{}, ErrInvalidInput
	}
	total := len(c.Title)
	texts := []string{c.Description, c.Preconditions}
	for _, s := range c.Steps {
		if c.Status == Ready && (strings.TrimSpace(s.Action) == "" || strings.TrimSpace(s.ExpectedResult) == "") {
			return Content{}, ErrInvalidInput
		}
		texts = append(texts, s.Action, s.Data, s.ExpectedResult)
	}
	for _, text := range texts {
		if !validText(text, MaxTextRunes) {
			return Content{}, ErrInvalidInput
		}
		total += len(text)
		if total > MaxDocumentTextBytes {
			return Content{}, ErrInvalidInput
		}
	}
	tags := make([]string, 0, len(c.Tags))
	for _, tag := range c.Tags {
		if !utf8.ValidString(tag) {
			return Content{}, ErrInvalidInput
		}
		tag = strings.ToLower(strings.TrimSpace(tag))
		if tag == "" || !validText(tag, 50) {
			return Content{}, ErrInvalidInput
		}
		tags = append(tags, tag)
	}
	slices.Sort(tags)
	c.Tags = slices.Compact(tags)
	c.Steps = slices.Clone(c.Steps)
	raw, err := json.Marshal(c)
	if err != nil || len(raw) > MaxDocumentJSONBytes {
		return Content{}, ErrInvalidInput
	}
	return c, nil
}

type Revision struct {
	ID        uuid.UUID
	CaseID    uuid.UUID
	Version   int32
	Content   Content
	CreatedBy uuid.UUID
	CreatedAt time.Time
	Change    string
}

func NewRevision(id, caseID uuid.UUID, version int32, content Content, actor uuid.UUID, at time.Time, change string) (Revision, error) {
	if id == uuid.Nil || caseID == uuid.Nil || actor == uuid.Nil || version < 1 || at.IsZero() || !slices.Contains([]string{"create", "update", "delete", "restore", "revision_restore"}, change) {
		return Revision{}, ErrInvalidInput
	}
	normal, err := content.Normalize()
	if err != nil {
		return Revision{}, err
	}
	return Revision{ID: id, CaseID: caseID, Version: version, Content: normal, CreatedBy: actor, CreatedAt: at.UTC(), Change: change}, nil
}

// CheckParent validates the proposed parent's ancestor chain, including the
// parent itself. The application serializes tree writes and loads this chain.
func CheckParent(id uuid.UUID, ancestors []uuid.UUID) error {
	return CheckPlacement(id, ancestors, 1)
}

// CheckPlacement accounts for the whole subtree. A case adds no suite level.
func CheckPlacement(id uuid.UUID, ancestors []uuid.UUID, height int32) error {
	if height < 0 || height > MaxSuiteDepth || len(ancestors) > MaxSuiteDepth-int(height) {
		return ErrSuiteDepth
	}
	seen := map[uuid.UUID]bool{id: true}
	for _, ancestor := range ancestors {
		if ancestor == uuid.Nil || seen[ancestor] {
			return ErrSuiteCycle
		}
		seen[ancestor] = true
	}
	return nil
}

func CheckVersion(current int32, want *int32) error {
	if want == nil {
		return ErrIfMatchRequired
	}
	if *want != current {
		return ErrVersionMismatch
	}
	return nil
}

func SuiteName(name string) (string, error) {
	name = strings.TrimSpace(name)
	if name == "" || !validText(name, 200) {
		return "", ErrInvalidInput
	}
	return name, nil
}
