//go:build integration

package integration_test

import (
	"net/http"
	"sync"
	"testing"
)

func TestRepositoryConcurrentWrites(t *testing.T) {
	s := newAuthServer(t)
	f := s.adminFixture()
	root := f.workspaceP + "/projects/" + f.project("RACE", "public")
	input := map[string]any{"suiteId": nil, "position": 0, "content": repositoryContent("Concurrent case")}
	results := make(chan response, 8)
	var wg sync.WaitGroup
	for range 8 {
		browser := *f.owner
		wg.Go(func() { results <- browser.do(http.MethodPost, root+"/test-cases", input) })
	}
	wg.Wait()
	close(results)
	seen := map[float64]bool{}
	var created response
	for r := range results {
		expect(t, r, http.StatusCreated)
		n := r.body["number"].(float64)
		if seen[n] {
			t.Fatal("duplicate project number")
		}
		seen[n] = true
		created = r
	}
	if len(seen) != 8 {
		t.Fatalf("created %d cases, want8", len(seen))
	}
	path := root + "/test-cases/" + created.body["id"].(string)
	updates := make(chan response, 2)
	for range 2 {
		browser := *f.owner
		wg.Go(func() { updates <- browser.doWith(http.MethodPut, path, input, versionHeader(1)) })
	}
	wg.Wait()
	close(updates)
	counts := map[int]int{}
	for r := range updates {
		counts[r.status]++
	}
	if counts[http.StatusOK] != 1 || counts[http.StatusPreconditionFailed] != 1 {
		t.Fatalf("lost-update protection: %v", counts)
	}
	history := f.owner.do(http.MethodGet, path+"/revisions", nil)
	expect(t, history, http.StatusOK)
	if len(history.body["items"].([]any)) != 2 {
		t.Fatalf("losing write left history: %s", history.raw)
	}
}
