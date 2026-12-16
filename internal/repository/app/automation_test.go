package app

import (
	"context"
	"testing"

	"github.com/google/uuid"

	"github.com/qali-project/qali/internal/platform/db"
	"github.com/qali-project/qali/internal/repository/domain"
)

// Record only the two persistence calls used by batch. Transaction rollback,
// authorization and tenant isolation are verified against PostgreSQL.
type batchRecorder struct {
	Repository
	selected uuid.UUID
	saved    []AutomationResult
}

func (b *batchRecorder) CurrentSelection(_ context.Context, _ db.Querier, _ uuid.UUID, ids []uuid.UUID) (map[uuid.UUID]Case, error) {
	rows := map[uuid.UUID]Case{}
	for _, id := range ids {
		if id == b.selected {
			rows[id] = Case{ID: id, Version: 3}
		}
	}
	return rows, nil
}
func (b *batchRecorder) AddAutomationResult(_ context.Context, _ db.Querier, _, _ uuid.UUID, result AutomationResult) error {
	b.saved = append(b.saved, result)
	return nil
}

func TestAutomationPartialBatch(t *testing.T) {
	repo := &batchRecorder{selected: uuid.New()}
	svc := Service{cfg: Config{Repo: repo, NewID: uuid.NewV7}}
	run := AutomationRun{ID: uuid.New(), ResultCount: 7}
	inputs := []domain.AutomationInput{
		{Name: "checkout", Status: "error", CaseID: &repo.selected},
		{Name: "invalid", Status: "untested"},
		{Name: "checkout", Status: "passed", CaseID: &repo.selected},
		{Name: "unmapped", Status: "blocked"},
	}
	out, err := svc.batch(t.Context(), nil, uuid.New(), &run, inputs)
	if err != nil {
		t.Fatal(err)
	}
	if len(out.Accepted) != 3 || len(repo.saved) != 3 || len(out.Rejected) != 1 || out.Rejected[0].Index != 1 || out.Rejected[0].Code != "invalid_result" {
		t.Fatalf("unexpected receipt %+v", out)
	}
	for i, index := range []int{0, 2, 3} {
		item := repo.saved[i]
		if out.Accepted[i].Index != index || item.ID != out.Accepted[i].ID || int(item.Sequence) != 8+i {
			t.Fatalf("incorrect source index or sequence %+v", item)
		}
	}
	if repo.saved[0].FailureKind != "error" || repo.saved[1].Status != "passed" || repo.saved[1].Version == nil || *repo.saved[1].Version != 3 || repo.saved[2].CaseID != nil || run.Unmatched != 1 || run.ResultCount != 10 {
		t.Fatal("incorrect retry mapping or totals")
	}
}
