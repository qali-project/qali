//go:build integration

package integration_test

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"
)

func versionHeader(n int) map[string]string {
	return map[string]string{"If-Match": fmt.Sprintf("\"%d\"", n)}
}

func TestRepositoryAuthorizationAndIsolation(t *testing.T) {
	s := newAuthServer(t)
	f := s.adminFixture()
	tester, _, _ := f.member("tester@example.org", "tester")
	other, _, _ := f.member("other@example.org", "tester")
	viewer, _, _ := f.member("viewer@example.org", "viewer")
	project := f.project("SEC", "public")
	root := f.workspaceP + "/projects/" + project
	otherRoot := f.workspaceP + "/projects/" + f.project("OTH", "public")
	suite := tester.do(http.MethodPost, root+"/suites", map[string]any{"name": "Suite", "parentId": nil, "position": 3})
	expect(t, suite, http.StatusCreated)
	input := map[string]any{"suiteId": suite.body["id"], "position": 4, "content": repositoryContent("Workspace secret")}
	created := tester.do(http.MethodPost, root+"/test-cases", input)
	expect(t, created, http.StatusCreated)
	id := created.body["id"].(string)
	path := root + "/test-cases/" + id
	expect(t, other.doWith(http.MethodDelete, path, nil, versionHeader(1)), http.StatusForbidden)
	expect(t, other.doWith(http.MethodDelete, root+"/suites/"+suite.body["id"].(string), nil, versionHeader(1)), http.StatusForbidden)
	expect(t, viewer.do(http.MethodPost, root+"/test-cases", input), http.StatusForbidden)
	expect(t, viewer.doWith(http.MethodPut, path, input, versionHeader(1)), http.StatusForbidden)
	expect(t, viewer.doWith(http.MethodDelete, path, nil, versionHeader(1)), http.StatusForbidden)
	expect(t, tester.do(http.MethodGet, otherRoot+"/test-cases/"+id, nil), http.StatusNotFound)
	expect(t, tester.do(http.MethodPost, otherRoot+"/test-cases", input), http.StatusNotFound)
	restricted := f.workspaceP + "/projects/" + f.project("HID", "restricted")
	expect(t, tester.do(http.MethodGet, restricted+"/test-cases?q=secret", nil), http.StatusNotFound)
	ws := f.secondWorkspace(f.ownerID, "owner")
	foreign := "/api/v1/workspaces/" + ws + "/projects/" + project
	for _, suffix := range []string{"/test-cases/" + id, "/test-cases?q=secret", "/test-cases/" + id + "/revisions", "/suites"} {
		expect(t, f.owner.do(http.MethodGet, foreign+suffix, nil), http.StatusNotFound)
	}
	input["suiteId"] = nil
	second := tester.do(http.MethodPost, otherRoot+"/test-cases", input)
	expect(t, second, http.StatusCreated)
	if second.body["displayId"] != "OTH-1" {
		t.Fatalf("independent counter: %s", second.raw)
	}
	expect(t, tester.doWith(http.MethodDelete, path, nil, versionHeader(1)), http.StatusNoContent)
	expect(t, other.doWith(http.MethodPost, path+"/restore", nil, versionHeader(2)), http.StatusForbidden)
	expect(t, tester.doWith(http.MethodPost, path+"/restore", nil, versionHeader(2)), http.StatusOK)
	conn := connect(t, s.db.app)
	if _, e := conn.Exec(t.Context(), "SELECT set_config('qali.workspace_id',$1,false)", f.workspace); e != nil {
		t.Fatal(e)
	}
	for _, sql := range []string{"UPDATE qali.case_revisions SET title='tampered' WHERE case_id=$1", "DELETE FROM qali.case_revisions WHERE case_id=$1"} {
		if _, e := conn.Exec(t.Context(), sql, id); e == nil {
			t.Fatal("runtime role modified immutable history")
		}
	}
	var foreignCount int
	if _, e := conn.Exec(t.Context(), "SELECT set_config('qali.workspace_id',$1,false)", ws); e != nil {
		t.Fatal(e)
	}
	if e := conn.QueryRow(t.Context(), "SELECT count(*) FROM qali.test_cases WHERE id=$1", id).Scan(&foreignCount); e != nil || foreignCount != 0 {
		t.Fatalf("RLS count=%d err=%v", foreignCount, e)
	}
}

func TestRepositoryTreeAndRevisions(t *testing.T) {
	s := newAuthServer(t)
	f := s.adminFixture()
	root := f.workspaceP + "/projects/" + f.project("TREE", "public")
	create := func(name string, parent any) response {
		t.Helper()
		r := f.owner.do(http.MethodPost, root+"/suites", map[string]any{"name": name, "parentId": parent, "position": 0})
		expect(t, r, http.StatusCreated)
		return r
	}
	a := create("A", nil)
	aid := a.body["id"].(string)
	b := create("B", aid)
	bid := b.body["id"].(string)
	expect(t, f.owner.doWith(http.MethodPut, root+"/suites/"+aid, map[string]any{"name": "Cycle", "parentId": bid, "position": 0}, versionHeader(1)), http.StatusConflict)
	expect(t, f.owner.doWith(http.MethodPut, root+"/suites/"+aid, map[string]any{"name": "Self", "parentId": aid, "position": 0}, versionHeader(1)), http.StatusConflict)
	input := map[string]any{"suiteId": bid, "position": 2, "content": repositoryContent("Original")}
	c := f.owner.do(http.MethodPost, root+"/test-cases", input)
	expect(t, c, http.StatusCreated)
	path := root + "/test-cases/" + c.body["id"].(string)
	history := f.owner.do(http.MethodGet, path+"/revisions", nil)
	expect(t, history, http.StatusOK)
	revision := history.body["items"].([]any)[0].(map[string]any)["id"].(string)
	input["content"] = repositoryContent("Changed")
	expect(t, f.owner.doWith(http.MethodPut, path, input, versionHeader(1)), http.StatusOK)
	restored := f.owner.doWith(http.MethodPost, path+"/revisions/"+revision+"/restore", nil, versionHeader(2))
	expect(t, restored, http.StatusOK)
	if restored.body["content"].(map[string]any)["title"] != "Original" || restored.body["version"] != float64(3) {
		t.Fatalf("restore snapshot: %s", restored.raw)
	}
	h := f.owner.do(http.MethodGet, path+"/revisions", nil)
	expect(t, h, http.StatusOK)
	if len(h.body["items"].([]any)) != 3 {
		t.Fatalf("history rewritten: %s", h.raw)
	}
	expect(t, f.owner.doWith(http.MethodDelete, path, nil, versionHeader(3)), http.StatusNoContent)
	expect(t, f.owner.doWith(http.MethodDelete, root+"/suites/"+bid, nil, versionHeader(1)), http.StatusNoContent)
	expect(t, f.owner.doWith(http.MethodPost, path+"/restore", nil, versionHeader(4)), http.StatusConflict)
	expect(t, f.owner.doWith(http.MethodDelete, root+"/suites/"+aid, nil, versionHeader(1)), http.StatusNoContent)
	expect(t, f.owner.doWith(http.MethodPost, root+"/suites/"+bid+"/restore", nil, versionHeader(2)), http.StatusConflict)
	expect(t, f.owner.doWith(http.MethodPost, root+"/suites/"+aid+"/restore", nil, versionHeader(2)), http.StatusOK)
	expect(t, f.owner.doWith(http.MethodPost, root+"/suites/"+bid+"/restore", nil, versionHeader(2)), http.StatusOK)
	expect(t, f.owner.doWith(http.MethodPost, path+"/restore", nil, versionHeader(4)), http.StatusOK)
}

func TestRepositorySearchPaginationAndRollback(t *testing.T) {
	s := newAuthServer(t)
	f := s.adminFixture()
	root := f.workspaceP + "/projects/" + f.project("PAGE", "public")
	for i := range 3 {
		input := map[string]any{"suiteId": nil, "position": i, "content": repositoryContent(fmt.Sprintf("Needle %d", i))}
		expect(t, f.owner.do(http.MethodPost, root+"/test-cases", input), http.StatusCreated)
	}
	first := f.owner.do(http.MethodGet, root+"/test-cases?q=needle&limit=1", nil)
	expect(t, first, http.StatusOK)
	cursor := first.body["nextCursor"].(string)
	second := f.owner.do(http.MethodGet, root+"/test-cases?q=needle&limit=1&cursor="+url.QueryEscape(cursor), nil)
	expect(t, second, http.StatusOK)
	if ids(first, "id")[0] >= ids(second, "id")[0] {
		t.Fatal("unstable cursor ordering")
	}
	for _, query := range []string{"q=other", "q=needle&deleted=true", "q=needle&tag=other", "q=needle&status=ready"} {
		expect(t, f.owner.do(http.MethodGet, root+"/test-cases?"+query+"&cursor="+url.QueryEscape(cursor), nil), http.StatusBadRequest)
	}
	empty := f.owner.do(http.MethodGet, root+"/test-cases?status=ready", nil)
	expect(t, empty, http.StatusOK)
	if len(ids(empty, "id")) != 0 {
		t.Fatal("status filter ignored")
	}
	for _, query := range []string{"limit=201", "q=" + strings.Repeat("x", 201), "status=unknown"} {
		expect(t, f.owner.do(http.MethodGet, root+"/test-cases?"+query, nil), http.StatusBadRequest)
	}
	// Force the immutable-revision insert to fail after the case and counter
	// writes. The HTTP failure must roll the complete unit of work back.
	conn := connect(t, s.db.admin)
	if _, e := conn.Exec(t.Context(), "REVOKE INSERT ON qali.case_revisions FROM qali_app"); e != nil {
		t.Fatal(e)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if _, e := conn.Exec(ctx, "GRANT INSERT ON qali.case_revisions TO qali_app"); e != nil {
			t.Error(e)
		}
	})
	input := map[string]any{"suiteId": nil, "position": 0, "content": repositoryContent("Rollback sentinel")}
	expect(t, f.owner.do(http.MethodPost, root+"/test-cases", input), http.StatusInternalServerError)
	if _, e := conn.Exec(t.Context(), "GRANT INSERT ON qali.case_revisions TO qali_app"); e != nil {
		t.Fatal(e)
	}
	all := f.owner.do(http.MethodGet, root+"/test-cases", nil)
	expect(t, all, http.StatusOK)
	if len(ids(all, "id")) != 3 {
		t.Fatalf("partial write: %s", all.raw)
	}
	next := f.owner.do(http.MethodPost, root+"/test-cases", input)
	expect(t, next, http.StatusCreated)
	if next.body["displayId"] != "PAGE-4" {
		t.Fatalf("counter not rolled back: %s", next.raw)
	}
}

func TestRepositoryProjectLifecycle(t *testing.T) {
	s := newAuthServer(t)
	f := s.adminFixture()
	root := f.workspaceP + "/projects/" + f.project("LIFE", "public")
	edit := map[string]any{"code": "LIFE", "name": "Renamed", "description": "Details", "visibility": "public"}
	expect(t, f.owner.do(http.MethodPut, root, edit), http.StatusPreconditionRequired)
	expect(t, f.owner.doWith(http.MethodPut, root, edit, versionHeader(2)), http.StatusPreconditionFailed)
	for _, raw := range []string{"1", "\"01\"", "\"+1\"", "W/\"1\""} {
		expect(t, f.owner.doWith(http.MethodPut, root, edit, map[string]string{"If-Match": raw}), http.StatusPreconditionFailed)
	}
	expect(t, f.owner.doWith(http.MethodPut, root, edit, versionHeader(1)), http.StatusOK)
	expect(t, f.owner.doWith(http.MethodPost, root+"/archive", nil, versionHeader(2)), http.StatusOK)
	expect(t, f.owner.do(http.MethodPost, root+"/suites", map[string]any{"name": "Blocked", "parentId": nil, "position": 0}), http.StatusConflict)
	expect(t, f.owner.do(http.MethodGet, root+"/test-cases", nil), http.StatusOK)
	expect(t, f.owner.doWith(http.MethodPost, root+"/unarchive", nil, versionHeader(3)), http.StatusOK)
	expect(t, f.stepUp(f.owner, f.ownerTOTP), http.StatusOK)
	expect(t, f.owner.doWith(http.MethodDelete, root, nil, versionHeader(4)), http.StatusNoContent)
	expect(t, f.owner.do(http.MethodGet, root, nil), http.StatusNotFound)
	expect(t, f.owner.do(http.MethodGet, root+"/test-cases", nil), http.StatusNotFound)
	list := f.owner.do(http.MethodGet, f.workspaceP+"/projects", nil)
	expect(t, list, http.StatusOK)
	if len(ids(list, "id")) != 0 {
		t.Fatal("deleted project listed")
	}
	trash := f.owner.do(http.MethodGet, f.workspaceP+"/projects?deleted=true", nil)
	expect(t, trash, http.StatusOK)
	if len(ids(trash, "id")) != 1 || trash.body["items"].([]any)[0].(map[string]any)["version"] != float64(5) {
		t.Fatalf("project trash missing restore version: %s", trash.raw)
	}
	expect(t, f.owner.doWith(http.MethodPost, root+"/restore", nil, versionHeader(5)), http.StatusOK)
	expect(t, f.owner.do(http.MethodGet, root, nil), http.StatusOK)
}
