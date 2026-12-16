//go:build integration

package integration_test

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"
)

type object = map[string]any

func mcpCall(s *authServer, token, method string, params object) response {
	return s.client().doWith(http.MethodPost, "/mcp", object{"jsonrpc": "2.0", "method": method, "id": 1, "params": params}, map[string]string{"Authorization": "Bearer " + token})
}

func TestMCP(t *testing.T) {
	s := newAuthServer(t)
	f := s.adminFixture()
	root, cp := attachmentCase(t, f, "MCP")
	other, hidden := attachmentCase(t, f, "ELSE")
	path := root + "/mcp-credentials"
	tester, _, _ := f.member("mcp-tester@example.org", "tester")
	admin, uid, _ := f.member("mcp-admin@example.org", "workspace_admin")
	input := object{"name": "editor"}
	expect(t, tester.do("POST", path, input), 403)
	expect(t, tester.do("GET", f.workspaceP+"/diagnostics", nil), 403)
	expect(t, f.owner.do("GET", f.workspaceP+"/diagnostics", nil), 200)
	expect(t, f.owner.do("POST", path, object{"name": "bad", "scopes": []string{"runs:create"}}), 400)
	for i := range 11 {
		expect(t, f.owner.do("POST", root+"/test-cases", object{"suiteId": nil, "position": i, "content": repositoryContent("Untrusted <script>")}), 201)
	}
	grant := admin.do("POST", path, input)
	if grant.status != 201 || grant.header.Get("Cache-Control") != "no-store" {
		t.Fatal(grant.status)
	}
	token := grant.body["token"].(string)
	id := grant.body["credential"].(object)["id"].(string)
	if !strings.HasPrefix(token, "qali_mcp_") {
		t.Fatal("wrong type")
	}
	expect(t, f.owner.do("DELETE", path+"/"+id, nil), 404)
	expect(t, admin.do("DELETE", other+"/mcp-credentials/"+id, nil), 404)
	expect(t, s.client().doWith("GET", root+"/runs", nil, map[string]string{"Authorization": "Bearer " + token}), 401)
	expect(t, admin.doWith("POST", "/mcp", object{}, map[string]string{"Authorization": "Bearer " + token}), 401)
	expect(t, s.client().doWith("POST", "/mcp", object{}, map[string]string{"Authorization": "Bearer " + token, "Origin": "https://other.invalid"}), 403)
	ci, _ := f.issueCI(root, object{"name": "ci"})
	expect(t, mcpCall(s, ci, "ping", nil), 401)
	for _, method := range []string{"initialize", "tools/list", "resources/list", "resources/templates/list", "ping"} {
		r := mcpCall(s, token, method, object{})
		expect(t, r, 200)
		if r.body["result"] == nil {
			t.Fatal(method)
		}
	}
	for _, name := range []string{"project", "cases", "runs", "results", "reports", "defects"} {
		r := mcpCall(s, token, "resources/read", object{"uri": "qali://project/" + name})
		expect(t, r, 200)
		if len(r.raw) > 65536 || strings.Contains(r.raw, strings.TrimPrefix(hidden, other+"/test-cases/")) || r.body["result"] == nil {
			t.Fatal(name)
		}
	}
	read := func(args object) response {
		return mcpCall(s, token, "tools/call", object{"name": "cases", "arguments": args})
	}
	var page struct {
		Items      []object
		NextCursor string
	}
	parse := func(r response) {
		expect(t, r, 200)
		raw := r.body["result"].(object)["content"].([]any)[0].(object)["text"].(string)
		if err := json.Unmarshal([]byte(raw), &page); err != nil {
			t.Fatal(err)
		}
	}
	parse(read(object{}))
	if len(page.Items) != 10 || page.NextCursor == "" || !strings.Contains(cp, page.Items[0]["id"].(string)) {
		t.Fatal("page one")
	}
	parse(read(object{"cursor": page.NextCursor}))
	if len(page.Items) != 2 {
		t.Fatal("page two")
	}
	if read(object{"projectId": other}).body["error"] == nil || mcpCall(s, token, "tools/call", object{"name": "cases; delete"}).body["error"] == nil {
		t.Fatal("untrusted arguments")
	}
	expect(t, read(object{"cursor": "forged"}), 400)
	expect(t, mcpCall(s, token, "ping", object{"large": strings.Repeat("x", 17000)}), 413)
	conn := connect(t, s.db.admin)
	var count int
	if err := conn.QueryRow(t.Context(), "SELECT count(*) FROM qali.audit_events WHERE workspace_id=$1 AND actor_type='mcp' AND actor_id=$2 AND action='mcp.read'", f.workspace, id).Scan(&count); err != nil || count < 13 || strings.Contains(s.logText(), token) {
		t.Fatal("audit or logging", err)
	}
	expect(t, f.patchMember(f.owner, uid, f.memberVersion(f.owner, uid), object{"status": "deactivated"}), 200)
	expect(t, read(object{}), 401)
	grant = f.owner.do("POST", path, input)
	if grant.status != 201 {
		t.Fatal(grant.status)
	}
	token = grant.body["token"].(string)
	id = grant.body["credential"].(object)["id"].(string)
	expect(t, f.owner.do("DELETE", path+"/"+id, nil), 204)
	expect(t, read(object{}), 401)
}

func TestRestoreDrill(t *testing.T) {
	keys := fixtureKeys{key32(t), key32(t), key32(t)}
	src := openFixture(t, migratedDatabase(t), t.TempDir(), keys, nil, nil)
	f := src.adminFixture()
	root, cp := attachmentCase(t, f, "DRILL")
	plain := []byte("restored confidential evidence")
	created := f.owner.attachmentRequest(http.MethodPost, cp+"/attachments?filename=evidence.txt&mediaType=text%2Fplain", plain, "\"1\"")
	expect(t, created, 201)
	path := cp + "/attachments/" + created.body["attachment"].(object)["id"].(string) + "/content"
	grant := f.owner.do("POST", root+"/mcp-credentials", object{"name": "restore"})
	if grant.status != 201 {
		t.Fatal(grant.status)
	}
	token := grant.body["token"].(string)
	src.srv.Close()
	backup := t.TempDir()
	if err := os.CopyFS(backup, os.DirFS(src.blobDir)); err != nil {
		t.Fatal(err)
	}
	d, err := cluster.RestoreCopy(t.Context(), src.db.name)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cluster.DropDatabase(context.Background(), d.Name) })
	restored := testDatabase{d.Name, d.Admin, d.Migrator, d.App}
	dir := t.TempDir()
	if err = os.CopyFS(dir, os.DirFS(backup)); err != nil {
		t.Fatal(err)
	}
	wrong := openFixture(t, restored, dir, fixtureKeys{key32(t), key32(t), key32(t)}, nil, nil)
	expect(t, mcpCall(wrong, token, "ping", nil), 401)
	expect(t, wrong.client().do("POST", "/api/v1/auth/login", object{"email": "owner@example.org", "password": ownerPassword}), 401)
	wrong.srv.Close()
	good := openFixture(t, restored, dir, keys, nil, nil)
	good.clock.Advance(3 * time.Minute)
	owner := good.login("owner@example.org", ownerPassword, f.ownerTOTP)
	file := owner.attachmentRequest(http.MethodGet, path, nil, "")
	expect(t, file, 200)
	if file.raw != string(plain) {
		t.Fatal("restore mismatch")
	}
	expect(t, mcpCall(good, token, "tools/list", nil), 200)
}
