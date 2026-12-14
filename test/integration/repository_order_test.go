//go:build integration

package integration_test

import (
	"net/http"
	"slices"
	"strings"
	"testing"
)

func TestRepositoryPositionPages(t *testing.T) {
	f := newAuthServer(t).adminFixture()
	root := f.workspaceP + "/projects/" + f.project("ORD", "public")
	for _, kind := range []string{"suites", "test-cases"} {
		path := root + "/" + kind
		input := func(position int) map[string]any {
			if kind == "suites" {
				return map[string]any{"name": "Suite", "parentId": nil, "position": position}
			}
			return map[string]any{"suiteId": nil, "position": position, "content": repositoryContent("Ordered")}
		}
		var keys []string
		for range 3 {
			r := f.owner.do(http.MethodPost, path, input(0))
			expect(t, r, http.StatusCreated)
			keys = append(keys, r.body["id"].(string))
		}
		slices.Sort(keys)
		expect(t, f.owner.doWith(http.MethodPut, path+"/"+keys[0], input(1), versionHeader(1)), http.StatusOK)
		page := path + "?limit=1"
		for i, want := range []string{keys[1], keys[2], keys[0]} {
			r := f.owner.do(http.MethodGet, page, nil)
			expect(t, r, http.StatusOK)
			if !slices.Equal(ids(r, "id"), []string{want}) {
				t.Errorf("%s page %d: expected %s, got %v", kind, i, want, ids(r, "id"))
			}
			next, _ := r.body["nextCursor"].(string)
			if (next == "") != (i == 2) {
				t.Fatalf("unexpected cursor on page %d", i)
			}
			if i == 0 {
				_, signature, ok := strings.Cut(next, ".")
				if !ok {
					t.Fatal("missing position in cursor")
				}
				expect(t, f.owner.do(http.MethodGet, path+"?limit=1&cursor=1."+signature, nil), http.StatusBadRequest)
			}
			page = path + "?limit=1&cursor=" + next
		}
	}
}
