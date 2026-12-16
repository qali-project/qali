//go:build integration

package integration_test

import (
	"net/http"
	"testing"
)

func TestRunSnapshots(t *testing.T) {
	f := newAuthServer(t).adminFixture()
	project := f.project("RUN", "public")
	root := f.workspaceP + "/projects/" + project
	other := f.workspaceP + "/projects/" + f.project("ALT", "public")
	create := func(path string, input map[string]any) string {
		r := f.owner.do(http.MethodPost, path, input)
		expect(t, r, http.StatusCreated)
		return r.body["id"].(string)
	}
	input := map[string]any{"suiteId": nil, "position": 0, "content": repositoryContent("Original")}
	first := create(root+"/test-cases", input)
	second := create(root+"/test-cases", input)
	foreign := create(other+"/test-cases", input)
	for _, ids := range [][]string{{first, foreign}, {first, first}, {}} {
		r := f.owner.do(http.MethodPost, root+"/runs", map[string]any{"name": "Invalid", "mode": "express", "caseIds": ids})
		if r.status != 400 && r.status != 404 {
			t.Fatalf("invalid selection: %d", r.status)
		}
	}
	empty := f.owner.do(http.MethodGet, root+"/runs", nil)
	expect(t, empty, 200)
	if len(ids(empty, "id")) != 0 {
		t.Fatal("partial run committed")
	}
	plan := create(root+"/plans", map[string]any{"name": "Smoke", "caseIds": []string{second, first}})
	env := create(root+"/environments", map[string]any{"name": "Staging"})
	run := create(root+"/runs", map[string]any{"name": "Release", "mode": "configured", "planId": plan, "environmentId": env})
	path := root + "/runs/" + run
	expect(t, f.owner.do(http.MethodGet, other+"/runs/"+run, nil), 404)
	expect(t, f.owner.do(http.MethodGet, "/api/v1/workspaces/"+f.secondWorkspace(f.ownerID, "owner")+"/projects/"+project+"/runs/"+run, nil), 404)
	expect(t, f.owner.doWith(http.MethodPut, root+"/environments/"+env, map[string]any{"name": "Production"}, versionHeader(1)), 200)
	input["content"] = repositoryContent("Edited")
	expect(t, f.owner.doWith(http.MethodPut, root+"/test-cases/"+first, input, versionHeader(1)), 200)
	expect(t, f.owner.doWith(http.MethodDelete, root+"/test-cases/"+second, nil, versionHeader(1)), 204)
	got := f.owner.do(http.MethodGet, path, nil)
	expect(t, got, 200)
	rows := got.body["cases"].([]any)
	if len(rows) != 2 || rows[0].(map[string]any)["caseId"] != second || got.body["environmentName"] != "Staging" {
		t.Fatal(got.raw)
	}
	for _, item := range rows {
		row := item.(map[string]any)
		if row["version"] != float64(1) || row["content"].(map[string]any)["title"] != "Original" {
			t.Fatal(got.raw)
		}
	}
	change := func(state string, v int) response {
		return f.owner.doWith(http.MethodPost, path+"/transition", map[string]any{"state": state}, versionHeader(v))
	}
	expect(t, change("active", 1), 200)
	expect(t, change("paused", 1), 412)
	expect(t, change("completed", 2), 200)
	expect(t, change("active", 3), 409)
}

func TestRunPermissionsAndLifecycle(t *testing.T) {
	s := newAuthServer(t)
	f := s.adminFixture()
	tester, user, _ := f.member("runner@example.org", "tester")
	viewer, reader, _ := f.member("reader@example.org", "viewer")
	root := f.workspaceP + "/projects/" + f.project("ACL", "public")
	c := tester.do(http.MethodPost, root+"/test-cases", map[string]any{"suiteId": nil, "position": 0, "content": repositoryContent("Access")})
	expect(t, c, 201)
	id := c.body["id"].(string)
	payload := map[string]any{"name": "Quick", "mode": "express", "caseIds": []string{id}}
	expect(t, viewer.do(http.MethodPost, root+"/runs", payload), 403)
	expect(t, tester.do(http.MethodGet, root+"/run-assignees", nil), 403)
	candidates := f.owner.do(http.MethodGet, root+"/run-assignees", nil)
	expect(t, candidates, 200)
	if len(ids(candidates, "id")) != 2 {
		t.Fatal(candidates.raw)
	}
	restricted := f.workspaceP + "/projects/" + f.project("LOCK", "restricted")
	limited := f.owner.do(http.MethodGet, restricted+"/run-assignees", nil)
	expect(t, limited, 200)
	if got := ids(limited, "id"); len(got) != 1 || got[0] != f.ownerID {
		t.Fatal("restricted project exposed nonmembers")
	}
	expect(t, tester.do(http.MethodGet, restricted+"/runs", nil), 404)
	payload["assigneeId"] = reader
	expect(t, f.owner.do(http.MethodPost, root+"/runs", payload), 400)
	payload["assigneeId"] = user
	expect(t, tester.do(http.MethodPost, root+"/runs", payload), 403)
	created := f.owner.do(http.MethodPost, root+"/runs", payload)
	expect(t, created, 201)
	if created.body["state"] != "active" {
		t.Fatal(created.raw)
	}
	runID := created.body["id"].(string)
	path := root + "/runs/" + runID
	expect(t, viewer.do(http.MethodGet, path, nil), 200)
	change := map[string]any{"state": "paused"}
	expect(t, viewer.doWith(http.MethodPost, path+"/transition", change, versionHeader(1)), 403)
	expect(t, tester.doWith(http.MethodPost, path+"/transition", change, versionHeader(1)), 200)
	assign := map[string]any{"caseId": id, "assigneeId": f.ownerID}
	expect(t, tester.doWith(http.MethodPut, path+"/assignment", assign, versionHeader(2)), 403)
	expect(t, f.owner.do(http.MethodPut, path+"/assignment", assign), 428)
	expect(t, f.owner.doWith(http.MethodPut, path+"/assignment", assign, versionHeader(2)), 200)
	expect(t, tester.doWith(http.MethodPost, path+"/transition", map[string]any{"state": "active"}, versionHeader(3)), 403)
	expect(t, f.owner.doWith(http.MethodPost, path+"/transition", map[string]any{"state": "aborted"}, versionHeader(3)), 200)
	expect(t, f.owner.doWith(http.MethodPut, path+"/assignment", assign, versionHeader(4)), 409)
	conn := connect(t, s.db.app)
	if _, err := conn.Exec(t.Context(), "SELECT set_config('qali.workspace_id',$1,false)", f.workspace); err != nil {
		t.Fatal(err)
	}
	for _, stmt := range []string{"UPDATE qali.run_cases SET version=version WHERE run_id=$1", "DELETE FROM qali.run_cases WHERE run_id=$1"} {
		if _, err := conn.Exec(t.Context(), stmt, runID); err == nil {
			t.Fatal("runtime role rewrote run snapshot")
		}
	}
	expect(t, f.owner.doWith(http.MethodDelete, path, nil, versionHeader(4)), 204)
	expect(t, f.owner.do(http.MethodGet, path, nil), 404)
}

func TestRunTemplateReuseAndAtomicFailure(t *testing.T) {
	s := newAuthServer(t)
	f := s.adminFixture()
	root := f.workspaceP + "/projects/" + f.project("TPL", "public")
	input := map[string]any{"suiteId": nil, "position": 0, "content": repositoryContent("Initial")}
	c := f.owner.do(http.MethodPost, root+"/test-cases", input)
	expect(t, c, 201)
	id := c.body["id"].(string)
	planInput := map[string]any{"name": "Daily", "caseIds": []string{id}}
	plan := f.owner.do(http.MethodPost, root+"/plans", planInput)
	expect(t, plan, 201)
	planID := plan.body["id"].(string)
	planPath := root + "/plans/" + planID
	expect(t, f.owner.do(http.MethodGet, planPath, nil), 200)
	expect(t, f.owner.do(http.MethodGet, root+"/environments/"+planID, nil), 404)
	expect(t, f.owner.do(http.MethodGet, root+"/plans?limit=1", nil), 200)
	expect(t, f.owner.do(http.MethodGet, root+"/environments", nil), 200)
	planInput["name"] = "Weekly"
	expect(t, f.owner.doWith(http.MethodPut, planPath, planInput, versionHeader(1)), 200)
	expect(t, f.owner.doWith(http.MethodPut, planPath, planInput, versionHeader(1)), 412)
	payload := map[string]any{"name": "Regression", "mode": "configured", "planId": planID}
	// Reject the snapshot insert after the header was written in this disposable database.
	conn := connect(t, s.db.admin)
	if _, err := conn.Exec(t.Context(), "ALTER TABLE qali.run_cases ADD CONSTRAINT fail_snapshot CHECK (position < 0)"); err != nil {
		t.Fatal(err)
	}
	failed := f.owner.do(http.MethodPost, root+"/runs", payload)
	if _, err := conn.Exec(t.Context(), "ALTER TABLE qali.run_cases DROP CONSTRAINT fail_snapshot"); err != nil {
		t.Fatal(err)
	}
	expect(t, failed, 500)
	list := f.owner.do(http.MethodGet, root+"/runs", nil)
	expect(t, list, 200)
	if len(ids(list, "id")) != 0 {
		t.Fatal("run header survived a failed snapshot insert")
	}
	for version := 1; version <= 2; version++ {
		if version == 2 {
			input["content"] = repositoryContent("Updated")
			expect(t, f.owner.doWith(http.MethodPut, root+"/test-cases/"+id, input, versionHeader(1)), 200)
		}
		run := f.owner.do(http.MethodPost, root+"/runs", payload)
		expect(t, run, 201)
		if run.body["cases"].([]any)[0].(map[string]any)["version"] != float64(version) {
			t.Fatal(run.raw)
		}
	}
	expect(t, f.owner.doWith(http.MethodDelete, planPath, nil, versionHeader(2)), 204)
	expect(t, f.owner.do(http.MethodPost, root+"/runs", payload), 404)
	list = f.owner.do(http.MethodGet, root+"/runs?limit=1", nil)
	expect(t, list, 200)
	cursor := list.body["nextCursor"].(string)
	expect(t, f.owner.do(http.MethodGet, root+"/plans?cursor="+cursor, nil), 400)
	expect(t, f.owner.do(http.MethodGet, root+"/runs?cursor="+cursor, nil), 200)
}
