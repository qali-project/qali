//go:build integration

package integration_test

import (
	"bytes"
	"errors"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	attachment "github.com/qali-project/qali/internal/attachment/app"
	identity "github.com/qali-project/qali/internal/identity/app"
	repository "github.com/qali-project/qali/internal/repository/app"
	workspace "github.com/qali-project/qali/internal/workspace/app"
)

func TestManualExecution(t *testing.T) {
	s := newAuthServer(t)
	f := s.adminFixture()
	tester, _, _ := f.member("execute@example.org", "tester")
	viewer, _, _ := f.member("view@example.org", "viewer")
	root, cp := attachmentCase(t, f, "EXEC")
	cid := strings.TrimPrefix(cp, root+"/test-cases/")
	create := tester.do(http.MethodPost, root+"/runs", map[string]any{"name": "Manual", "mode": "express", "caseIds": []string{cid}})
	expect(t, create, 201)
	run := root + "/runs/" + create.body["id"].(string)
	path := run + "/cases/" + cid + "/attempts"
	headers := func(key string) map[string]string { return map[string]string{"Idempotency-Key": key} }
	result := func(status string, duration int) map[string]any {
		return map[string]any{"status": status, "durationMs": duration, "comment": "notes", "steps": []map[string]string{{"status": status, "comment": "reason"}}}
	}
	fail := result("failed", 100)
	expect(t, viewer.doWith(http.MethodPost, path, fail, headers("first")), 403)
	expect(t, tester.doWith(http.MethodPost, path, result("untested", 0), headers("first")), 400)
	var wg sync.WaitGroup
	replies := make(chan response, 2)
	for range 2 {
		browser := *tester
		wg.Go(func() { replies <- browser.doWith(http.MethodPost, path, fail, headers("first")) })
	}
	wg.Wait()
	first, replay := <-replies, <-replies
	expect(t, first, 201)
	expect(t, replay, 201)
	if first.raw != replay.raw || first.body["sequence"] != float64(1) {
		t.Fatal(first.raw, replay.raw)
	}
	pass := result("passed", 42)
	expect(t, tester.doWith(http.MethodPost, path, pass, headers("first")), 409)
	target := root + "/attempts/" + first.body["id"].(string)
	evidence := target + "/evidence"
	upload := evidence + "?filename=report.txt&mediaType=text%2Fplain"
	content := []byte("execution report")
	expect(t, viewer.attachmentRequest(http.MethodPost, upload, content, ""), 403)
	file := tester.attachmentRequest(http.MethodPost, upload, content, "")
	expect(t, file, 201)
	listed := tester.do(http.MethodGet, evidence, nil)
	expect(t, listed, 200)
	if objects := ids(listed, "id"); len(objects) != 1 || objects[0] != file.body["id"] {
		t.Fatal(listed.raw)
	}
	download := evidence + "/" + file.body["id"].(string)
	got := viewer.attachmentRequest(http.MethodGet, download, nil, "")
	expect(t, got, 200)
	if got.raw != string(content) {
		t.Fatal("evidence corrupted")
	}
	other := f.workspaceP + "/projects/" + f.project("OTHER", "public")
	expect(t, f.owner.attachmentRequest(http.MethodGet, strings.Replace(download, root, other, 1), nil, ""), 404)
	foreign := "/api/v1/workspaces/" + f.secondWorkspace(f.ownerID, "owner")
	for _, url := range []string{download, path + "?sequence=1"} {
		expect(t, f.owner.do(http.MethodGet, strings.Replace(url, f.workspaceP, foreign, 1), nil), 404)
	}
	defect := target + "/defect"
	issue := map[string]any{"title": "Regression"}
	expect(t, viewer.do(http.MethodPost, defect, issue), 403)
	expect(t, tester.do(http.MethodPost, defect, issue), 201)
	expect(t, tester.do(http.MethodPost, defect, issue), 409)
	resolve := map[string]any{"state": "resolved"}
	expect(t, tester.doWith(http.MethodPut, defect, resolve, versionHeader(1)), 200)
	expect(t, tester.doWith(http.MethodPut, defect, resolve, versionHeader(1)), 412)
	for _, key := range []string{"second", "third"} {
		browser := *tester
		wg.Go(func() { replies <- browser.doWith(http.MethodPost, path, pass, headers(key)) })
	}
	wg.Wait()
	seen := map[float64]bool{}
	for range 2 {
		r := <-replies
		expect(t, r, 201)
		seen[r.body["sequence"].(float64)] = true
		positive := root + "/attempts/" + r.body["id"].(string)
		expect(t, tester.do(http.MethodPost, positive+"/defect", issue), 409)
		expect(t, tester.attachmentRequest(http.MethodGet, positive+"/evidence/"+file.body["id"].(string), nil, ""), 404)
	}
	if !seen[2] || !seen[3] {
		t.Fatal(seen)
	}
	history := tester.do(http.MethodGet, path+"?sequence=1", nil)
	expect(t, history, 200)
	if history.body["attempt"].(map[string]any)["status"] != "failed" || history.body["defect"].(map[string]any)["attemptId"] != first.body["id"] {
		t.Fatal(history.raw)
	}
	current := tester.do(http.MethodGet, run, nil)
	progress := current.body["progress"].(map[string]any)
	if progress["durationMs"] != float64(42) || progress["basisPoints"] != float64(10000) {
		t.Fatal(current.raw)
	}
	conn := connect(t, s.db.app)
	if _, err := conn.Exec(t.Context(), "SELECT set_config('qali.workspace_id',$1,false)", f.workspace); err != nil {
		t.Fatal(err)
	}
	for _, stmt := range []string{"UPDATE qali.result_attempts SET status='passed' WHERE id=$1", "DELETE FROM qali.result_attempts WHERE id=$1", "DELETE FROM qali.result_evidence WHERE attempt_id=$1"} {
		if _, err := conn.Exec(t.Context(), stmt, first.body["id"]); err == nil {
			t.Fatal("runtime role changed history")
		}
	}
	expect(t, tester.doWith(http.MethodPost, run+"/transition", map[string]any{"state": "completed"}, versionHeader(1)), 200)
	expect(t, tester.doWith(http.MethodPost, path, pass, headers("closed")), 409)
	expect(t, tester.attachmentRequest(http.MethodPost, upload, content, ""), 409)
	expect(t, tester.doWith(http.MethodPost, path, fail, headers("first")), 201)
	ws := uuid.MustParse(f.workspace)
	if err := s.repository.CleanupReplayKeys(t.Context(), ws); err != nil {
		t.Fatal(err)
	}
	expect(t, tester.doWith(http.MethodPost, path, fail, headers("first")), 201)
	s.clock.Advance(24 * time.Hour)
	if err := s.repository.CleanupReplayKeys(t.Context(), ws); err != nil {
		t.Fatal(err)
	}
	var keys, attempts int
	if err := conn.QueryRow(t.Context(), "SELECT (SELECT count(*) FROM qali.result_replay_keys),(SELECT count(*) FROM qali.result_attempts)").Scan(&keys, &attempts); err != nil || keys != 0 || attempts != 3 {
		t.Fatalf("cleanup keys=%d attempts=%d err=%v", keys, attempts, err)
	}
}

func TestManualEvidenceReassignment(t *testing.T) {
	s := newAuthServer(t)
	f := s.adminFixture()
	tester, uid, _ := f.member("assigned@example.org", "tester")
	root, cp := attachmentCase(t, f, "ASSIGN")
	cid := strings.TrimPrefix(cp, root+"/test-cases/")
	run := f.owner.do(http.MethodPost, root+"/runs", map[string]any{"name": "Assigned", "mode": "express", "caseIds": []string{cid}, "assigneeId": uid})
	expect(t, run, 201)
	path := root + "/runs/" + run.body["id"].(string)
	attempts := path + "/cases/" + cid + "/attempts"
	input := map[string]any{"status": "blocked", "durationMs": 0, "comment": "offline", "steps": []map[string]string{{"status": "blocked", "comment": "offline"}}}
	attempt := tester.doWith(http.MethodPost, attempts, input, map[string]string{"Idempotency-Key": "assigned"})
	expect(t, attempt, 201)
	ws := uuid.MustParse(f.workspace)
	project := uuid.MustParse(strings.TrimPrefix(root, f.workspaceP+"/projects/"))
	id := uuid.MustParse(attempt.body["id"].(string))
	reader := &midUpload{r: bytes.NewReader(bytes.Repeat([]byte("x"), 1024)), change: func() {
		expect(t, f.owner.doWith(http.MethodPut, path+"/assignment", map[string]any{"caseId": cid, "assigneeId": f.ownerID}, versionHeader(1)), 200)
	}}
	_, err := s.attachments.Upload(t.Context(), workspace.Caller{UserID: uuid.MustParse(uid)}, ws, project, id, attachment.Upload{Name: "test.txt", MediaType: "text/plain", Size: 1024, Body: reader, Evidence: true}, identity.RequestMeta{})
	if !errors.Is(err, repository.ErrForbidden) {
		t.Fatalf("unexpected upload outcome %v", err)
	}
	expect(t, tester.doWith(http.MethodPost, attempts, input, map[string]string{"Idempotency-Key": "second"}), 403)
	files := tester.do(http.MethodGet, root+"/attempts/"+id.String()+"/evidence", nil)
	expect(t, files, 200)
	if len(ids(files, "id")) != 0 {
		t.Fatal("published unauthorized evidence")
	}
	conn := connect(t, s.db.admin)
	var used int64
	if err := conn.QueryRow(t.Context(), "SELECT used_bytes FROM qali.attachment_quotas WHERE workspace_id=$1", ws).Scan(&used); err != nil || used != 0 {
		t.Fatalf("retained quota: %d %v", used, err)
	}
}
