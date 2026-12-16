//go:build integration

package integration_test

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	attachment "github.com/qali-project/qali/internal/attachment/app"
	identity "github.com/qali-project/qali/internal/identity/app"
	"github.com/qali-project/qali/internal/platform/crypto"
	"github.com/qali-project/qali/internal/platform/secret"
)

const ciRuns = "/api/v1/automation/runs"

func (s *authServer) ci(token, key, path string, body any) response {
	return s.client().doWith(http.MethodPost, path, body, map[string]string{"Authorization": "Bearer " + token, "Idempotency-Key": key})
}

func (s *authServer) artifact(token, id string, data []byte) response {
	req, err := http.NewRequestWithContext(s.t.Context(), http.MethodPut, s.srv.URL+"/api/v1/automation/results/"+id+"/artifact?filename=output.txt&mediaType=text%2Fplain", bytes.NewReader(data))
	if err != nil {
		s.t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/octet-stream")
	res, err := s.client().http.Do(req)
	if err != nil {
		s.t.Fatal(err)
	}
	defer func() { _ = res.Body.Close() }()
	raw, err := io.ReadAll(res.Body)
	if err != nil {
		s.t.Fatal(err)
	}
	r := response{status: res.StatusCode, raw: string(raw)}
	if err := json.Unmarshal(raw, &r.body); err != nil {
		s.t.Fatal(err)
	}
	return r
}

func (f *adminFixture) issueCI(root string, input map[string]any) (string, string) {
	t := f.s.t
	t.Helper()
	r := f.owner.do(http.MethodPost, root+"/ci-credentials", input)
	if r.status != 201 || r.header.Get("Cache-Control") != "no-store" {
		t.Fatalf("credential issuance status %d", r.status)
	}
	token := r.body["token"].(string)
	if !strings.HasPrefix(token, "qali_ci_") {
		t.Fatal("wrong credential class")
	}
	return token, r.body["credential"].(map[string]any)["id"].(string)
}

func TestAutomationJourney(t *testing.T) {
	var tokens *crypto.Tokens
	s := newAuthServerWithAttachments(t, func(cfg *attachment.Config) { cfg.MaxFileBytes = 2 << 20 }, func(cfg *identity.Config) { tokens = cfg.Tokens })
	f := s.adminFixture()
	root, cp := attachmentCase(t, f, "AUTO")
	other, foreign := attachmentCase(t, f, "ALT")
	cid := strings.TrimPrefix(cp, root+"/test-cases/")
	token, cred := f.issueCI(root, map[string]any{"name": "pipeline"})
	wrong, _ := f.issueCI(other, map[string]any{"name": "other"})
	start := map[string]any{"name": "Nightly"}
	r := s.ci(token, "run", ciRuns, start)
	expect(t, r, 201)
	run := r.body["id"].(string)
	replay := s.ci(token, "run", ciRuns, start)
	expect(t, replay, 201)
	if !reflect.DeepEqual(replay.body, r.body) {
		t.Fatal("run replay mismatch")
	}
	expect(t, s.ci(token, "run", ciRuns, map[string]any{"name": "Different"}), 409)
	path := ciRuns + "/" + run
	expect(t, s.ci(wrong, "pulse", path+"/heartbeat", nil), 404)
	expect(t, s.ci(token, "pulse", path+"/heartbeat", nil), 200)
	batch := map[string]any{"results": []map[string]any{
		{"name": "login", "status": "error", "caseId": cid, "durationMs": 11},
		{"name": "invalid", "status": "untested", "durationMs": 0},
		{"name": "orphan", "status": "skipped", "caseId": strings.TrimPrefix(foreign, other+"/test-cases/"), "durationMs": 0},
		{"name": "login", "status": "passed", "caseId": cid, "durationMs": 14},
	}}
	submit := path + "/results"
	partial := s.ci(token, "missing", submit, map[string]any{"results": []any{map[string]string{"name": "missing duration", "status": "passed"}}})
	expect(t, partial, 200)
	if len(partial.body["rejected"].([]any)) != 1 {
		t.Fatal("missing duration silently accepted")
	}
	expect(t, s.ci(wrong, "batch", submit, batch), 404)
	expect(t, s.ci(token, "limit", submit, map[string]any{"results": make([]map[string]any, 101)}), 400)
	conn := connect(t, s.db.admin)
	if _, err := conn.Exec(t.Context(), "ALTER TABLE qali.automation_results ADD CONSTRAINT fail_second CHECK(seq<>2)"); err != nil {
		t.Fatal(err)
	}
	expect(t, s.ci(token, "batch", submit, batch), 500)
	if _, err := conn.Exec(t.Context(), "ALTER TABLE qali.automation_results DROP CONSTRAINT fail_second"); err != nil {
		t.Fatal(err)
	}
	human := root + "/automation-runs/" + run + "/results"
	empty := f.owner.do(http.MethodGet, human, nil)
	expect(t, empty, 200)
	if len(ids(empty, "id")) != 0 {
		t.Fatal("partial commit")
	}
	var wg sync.WaitGroup
	replies := make(chan response, 3)
	for _, key := range []string{"batch", "batch", "concurrent"} {
		wg.Go(func() { replies <- s.ci(token, key, submit, batch) })
	}
	wg.Wait()
	close(replies)
	saved := s.ci(token, "batch", submit, batch)
	expect(t, saved, 200)
	count := 0
	for reply := range replies {
		expect(t, reply, 200)
		if reflect.DeepEqual(reply.body, saved.body) {
			count++
		}
	}
	if count != 2 {
		t.Fatal("retry changed receipt")
	}
	accepted := saved.body["accepted"].([]any)
	if len(accepted) != 3 || len(saved.body["rejected"].([]any)) != 1 || accepted[0].(map[string]any)["matched"] != true || accepted[1].(map[string]any)["matched"] != false {
		t.Fatal(saved.raw)
	}
	result := accepted[0].(map[string]any)["id"].(string)
	files := bytes.Repeat([]byte("a"), (1<<20)+1)
	expect(t, s.artifact(wrong, result, files), 404)
	expect(t, s.artifact(token, result, nil), 413)
	expect(t, s.artifact(token, result, bytes.Repeat([]byte("a"), (2<<20)+1)), 413)
	expect(t, s.artifact(token, result, []byte("<html>invalid</html>")), 415)
	uploaded := s.artifact(token, result, files)
	expect(t, uploaded, 200)
	duplicate := s.artifact(token, result, files)
	expect(t, duplicate, 200)
	if duplicate.body["id"] != uploaded.body["id"] {
		t.Fatal("duplicate artifact")
	}
	expect(t, s.artifact(token, result, []byte("changed")), 409)
	download := root + "/automation-results/" + result + "/artifact"
	file := f.owner.attachmentRequest(http.MethodGet, download, nil, "")
	expect(t, file, 200)
	if file.raw != string(files) {
		t.Fatal("wrong artifact")
	}
	expect(t, f.owner.attachmentRequest(http.MethodGet, strings.Replace(download, root, other, 1), nil, ""), 404)
	done := s.ci(token, "done", path+"/complete", nil)
	expect(t, done, 200)
	if done.body["resultCount"] != float64(6) || done.body["unmatched"] != float64(2) || done.body["completedAt"] == nil {
		t.Fatal(done.raw)
	}
	expect(t, s.ci(token, "done", path+"/complete", nil), 200)
	expect(t, s.ci(token, "after", submit, batch), 409)
	expect(t, s.ci(token, "batch", submit, batch), 200)
	expect(t, s.artifact(token, result, files), 409)
	list := f.owner.do(http.MethodGet, root+"/automation-runs", nil)
	expect(t, list, 200)
	if got := ids(list, "id"); len(got) != 1 || got[0] != run {
		t.Fatal(list.raw)
	}
	rows := f.owner.do(http.MethodGet, human, nil)
	expect(t, rows, 200)
	if len(ids(rows, "id")) != 6 || strings.Contains(rows.raw, strings.TrimPrefix(foreign, other+"/test-cases/")) {
		t.Fatal(rows.raw)
	}
	for _, v := range rows.body["items"].([]any) {
		row := v.(map[string]any)
		if row["sequence"] == float64(1) && (row["failureKind"] != "error" || row["status"] != "failed" || row["caseId"] != cid) {
			t.Fatal(rows.raw)
		}
	}
	expect(t, f.owner.do(http.MethodGet, strings.Replace(human, f.workspaceP, "/api/v1/workspaces/"+f.secondWorkspace(f.ownerID, "owner"), 1), nil), 404)
	creds := f.owner.do(http.MethodGet, root+"/ci-credentials", nil)
	expect(t, creds, 200)
	if strings.Contains(creds.raw, "verifier") || strings.Contains(creds.raw, "token") || strings.Contains(creds.raw, token) || strings.Contains(s.logText(), token) {
		t.Fatal("credential disclosure")
	}
	var rec crypto.TokenRecord
	rec.Type = crypto.TokenCI.Name
	if err := conn.QueryRow(t.Context(), "SELECT lookup_id,verifier,key_version FROM qali.ci_credentials WHERE id=$1", cred).Scan(&rec.LookupID, &rec.Verifier, &rec.KeyVersion); err != nil || tokens.Verify(crypto.TokenCI, secret.New([]byte(token)), rec) != nil {
		t.Fatal("stored verifier is not keyed for CI", err)
	}
	var valid bool
	if err := conn.QueryRow(t.Context(), "SELECT length(verifier)=32 AND key_version>0 AND last_used_at IS NOT NULL FROM qali.ci_credentials WHERE id=$1", cred).Scan(&valid); err != nil || !valid {
		t.Fatal("missing keyed verifier or last-use time", err)
	}
	var leaked bool
	if err := conn.QueryRow(t.Context(), `SELECT EXISTS(
 SELECT FROM qali.ci_credentials c WHERE to_jsonb(c)::text LIKE $1
 UNION ALL SELECT FROM qali.audit_events a WHERE to_jsonb(a)::text LIKE $1
 UNION ALL SELECT FROM qali.jobs j WHERE to_jsonb(j)::text LIKE $1
 UNION ALL SELECT FROM qali.automation_replays r WHERE to_jsonb(r)::text LIKE $1)`, "%"+token+"%").Scan(&leaked); err != nil || leaked {
		t.Fatal("credential in database", err)
	}
}

func TestAutomationCredentials(t *testing.T) {
	s := newAuthServer(t)
	f := s.adminFixture()
	root := f.workspaceP + "/projects/" + f.project("BOT", "public")
	path := root + "/ci-credentials"
	tester, _, _ := f.member("bot-test@example.org", "tester")
	input := map[string]any{"name": "ci"}
	expect(t, tester.do(http.MethodPost, path, input), 403)
	for _, bad := range []any{nil, []string{}} {
		rejected := f.owner.do(http.MethodPost, path, map[string]any{"name": "invalid", "scopes": bad})
		if rejected.status != 400 {
			t.Fatalf("invalid scopes status %d", rejected.status)
		}
	}
	expect(t, f.owner.do(http.MethodPost, path, map[string]any{"name": "bad", "days": 366}), 400)
	expect(t, f.owner.do(http.MethodPost, path, map[string]any{"name": "bad", "scopes": []string{"users:read"}}), 400)
	token, id := f.issueCI(root, map[string]any{"name": "create", "days": 1, "scopes": []string{"runs:create"}})
	expect(t, f.owner.doWith(http.MethodPost, ciRuns, input, map[string]string{"Idempotency-Key": "cookie"}), 401)
	expect(t, s.ci(f.owner.cookie(), "cookie", ciRuns, input), 401)
	expect(t, s.client().doWith(http.MethodGet, root+"/test-cases", nil, map[string]string{"Authorization": "Bearer " + token}), 401)
	expect(t, s.ci(token, "key", ciRuns, input), 201)
	expect(t, s.ci(token, "oversized", ciRuns, map[string]any{"name": strings.Repeat("a", 1<<20)}), 413)
	expect(t, s.ci(token, "echo", ciRuns, map[string]any{"name": token}), 400)
	expect(t, s.ci(token, "unknown", ciRuns, map[string]any{"name": "test", "projectId": uuid.NewString()}), 400)
	expect(t, s.ci(token, "limited", ciRuns+"/"+uuid.NewString()+"/complete", nil), 403)
	rotated := f.owner.do(http.MethodPost, path+"/"+id+"/rotate", nil)
	if rotated.status != 201 {
		t.Fatalf("rotation %d", rotated.status)
	}
	expect(t, s.ci(token, "key", ciRuns, input), 401)
	fresh := rotated.body["token"].(string)
	next := rotated.body["credential"].(map[string]any)["id"].(string)
	expect(t, s.ci(fresh, "rotate", ciRuns, input), 201)
	expect(t, tester.do(http.MethodDelete, path+"/"+next, nil), 403)
	expect(t, f.owner.do(http.MethodDelete, path+"/"+next, nil), 204)
	expect(t, s.ci(fresh, "revoke", ciRuns, input), 401)
	expires, _ := f.issueCI(root, map[string]any{"name": "short", "days": 1})
	s.clock.Advance(11 * time.Minute)
	expect(t, f.owner.do(http.MethodPost, path, input), 403)
	s.clock.Advance(24 * time.Hour)
	expect(t, s.ci(expires, "expired", ciRuns, input), 401)
	if err := s.repository.CleanupCI(t.Context(), uuid.MustParse(f.workspace)); err != nil {
		t.Fatal(err)
	}
	var n int
	if err := connect(t, s.db.admin).QueryRow(t.Context(), "SELECT count(*) FROM qali.ci_credentials WHERE verifier IS NOT NULL").Scan(&n); err != nil || n != 0 {
		t.Fatal("verifiers retained", err)
	}
}

func TestAutomationMembershipAndTenancy(t *testing.T) {
	s := newAuthServer(t)
	f := s.adminFixture()
	root := f.workspaceP + "/projects/" + f.project("ACCESS", "public")
	admin, uid, _ := f.member("automation-admin@example.org", "workspace_admin")
	grant := admin.do(http.MethodPost, root+"/ci-credentials", map[string]any{"name": "bound"})
	if grant.status != 201 {
		t.Fatalf("grant status %d", grant.status)
	}
	token := grant.body["token"].(string)
	created := s.ci(token, "start", ciRuns, map[string]any{"name": "bound"})
	expect(t, created, 201)
	path := ciRuns + "/" + created.body["id"].(string) + "/heartbeat"
	ws := "/api/v1/workspaces/" + f.secondWorkspace(f.ownerID, "owner")
	other := f.owner.do(http.MethodPost, ws+"/projects", map[string]any{"name": "Second", "code": "SECOND", "visibility": "public"})
	expect(t, other, 201)
	outside, _ := f.issueCI(ws+"/projects/"+other.body["id"].(string), map[string]any{"name": "second"})
	expect(t, s.ci(outside, "other", path, nil), 404)
	expect(t, f.patchMember(f.owner, uid, f.memberVersion(f.owner, uid), map[string]any{"status": "deactivated"}), 200)
	expect(t, s.ci(token, "stale", path, nil), 401)
}
