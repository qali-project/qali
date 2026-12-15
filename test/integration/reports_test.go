//go:build integration

package integration_test

import (
	"encoding/csv"
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestReports(t *testing.T) {
	s := newAuthServer(t)
	f := s.adminFixture()
	tester, _, _ := f.member("reports@example.org", "tester")
	viewer, _, _ := f.member("readonly@example.org", "viewer")
	root, cp := attachmentCase(t, f, "REP")
	cid := strings.TrimPrefix(cp, root+"/test-cases/")
	hidden := f.workspaceP + "/projects/" + f.project("SEC", "restricted")
	foreign := strings.Replace(root, f.workspaceP, "/api/v1/workspaces/"+f.secondWorkspace(f.ownerID, "owner"), 1)
	url := root + "/reports"
	get := func(suffix string) response {
		t.Helper()
		r := tester.do(http.MethodGet, url+suffix, nil)
		expect(t, r, 200)
		if strings.Contains(r.raw, "secret-label") || strings.Contains(r.raw, f.ownerID) || strings.Contains(r.raw, "createdBy") || strings.Contains(r.raw, "@example.org") {
			t.Fatal("report leaked data")
		}
		return r
	}
	first := func(suffix string) map[string]any {
		t.Helper()
		r := get(suffix)
		items := r.body["items"].([]any)
		if len(items) != 1 {
			t.Fatal(r.raw)
		}
		return items[0].(map[string]any)
	}
	start := func(project, name string) (string, string) {
		token, _ := f.issueCI(project, map[string]any{"name": "CI"})
		r := s.ci(token, "start", ciRuns, map[string]any{"name": name})
		expect(t, r, 201)
		return token, ciRuns + "/" + r.body["id"].(string)
	}
	start(hidden, "secret-label")
	for _, suffix := range []string{"/reports", "/reports.csv"} {
		expect(t, tester.do(http.MethodGet, hidden+suffix, nil), 404)
		expect(t, f.owner.do(http.MethodGet, foreign+suffix, nil), 404)
	}
	expect(t, viewer.do(http.MethodGet, url+".csv", nil), 403)
	expect(t, viewer.do(http.MethodGet, url, nil), 200)
	expect(t, tester.do(http.MethodGet, url+"?source=other", nil), 400)
	if len(get("").body["items"].([]any)) != 0 {
		t.Fatal("unexpected history")
	}
	token, path := start(root, "=SUM(1,2)")
	if row := first(""); row["total"] != float64(0) || row["progress"] != nil || row["passRate"] != nil {
		t.Fatal(row)
	}
	results := []map[string]any{
		{"name": "a", "caseId": cid, "status": "failed", "durationMs": 500},
		{"name": "b", "caseId": cid, "status": "passed", "durationMs": 20},
		{"name": "external", "status": "error", "durationMs": 50},
		{"name": "external", "status": "skipped", "durationMs": 1},
	}
	expect(t, s.ci(token, "submit", path+"/results", map[string]any{"results": results}), 200)
	expect(t, s.ci(token, "done", path+"/complete", nil), 200)
	row := first("?state=completed")
	for key, want := range map[string]int{"retryCount": 2, "total": 2, "skipped": 1, "passed": 1, "failed": 0, "automated": 2, "manual": 0, "durationMs": 21, "passRate": 10000, "progress": 10000} {
		if row[key] != float64(want) {
			t.Fatalf("%s: %v", key, row)
		}
	}
	create := tester.do(http.MethodPost, root+"/runs", map[string]any{"name": "Manual", "mode": "express", "caseIds": []string{cid}})
	expect(t, create, 201)
	if row := first("?source=manual"); row["untested"] != float64(1) || row["progress"] != float64(0) {
		t.Fatal(row)
	}
	for i, status := range []string{"failed", "passed"} {
		r := tester.doWith(http.MethodPost, root+"/runs/"+create.body["id"].(string)+"/cases/"+cid+"/attempts", map[string]any{"status": status, "durationMs": 100 + i, "steps": []map[string]string{{"status": status, "comment": "check"}}}, map[string]string{"Idempotency-Key": status})
		expect(t, r, 201)
		if i == 0 {
			expect(t, tester.do(http.MethodPost, root+"/attempts/"+r.body["id"].(string)+"/defect", map[string]any{"title": "secret-label"}), 201)
		}
	}
	if row := first("?source=manual"); row["passed"] != float64(1) || row["failed"] != float64(0) || row["durationMs"] != float64(101) || row["defects"] != float64(1) || row["manual"] != float64(1) {
		t.Fatal(row)
	}
	s.clock.Advance(3 * time.Second)
	expect(t, tester.doWith(http.MethodPost, root+"/runs/"+create.body["id"].(string)+"/transition", map[string]any{"state": "completed"}, versionHeader(1)), 200)
	if row := first("?source=manual&state=completed"); row["elapsedMs"] != float64(3000) {
		t.Fatal(row)
	}
	cur := ""
	seen := map[string]bool{}
	for range 2 {
		suffix := "?limit=1&cursor=" + cur
		data := get(suffix)
		id := data.body["items"].([]any)[0].(map[string]any)["id"].(string)
		file := get(".csv" + suffix)
		rows, err := csv.NewReader(strings.NewReader(file.raw)).ReadAll()
		if err != nil || len(rows) != 2 || rows[1][0] != id || seen[id] || !strings.HasPrefix(file.header.Get("Content-Type"), "text/csv") {
			t.Fatal(file.raw)
		}
		if rows[1][1] != "Manual" && (rows[1][1] != "'=SUM(1,2)" || rows[1][13] != "21") {
			t.Fatal(rows)
		}
		seen[id] = true
		cur, _ = data.body["nextCursor"].(string)
		if file.header.Get("X-Next-Cursor") != cur {
			t.Fatal("CSV cursor mismatch")
		}
		if len(seen) == 1 {
			if cur == "" {
				t.Fatal("missing next cursor")
			}
			expect(t, tester.do(http.MethodGet, url+".csv?source=manual&cursor="+cur, nil), 400)
			expect(t, f.owner.do(http.MethodGet, url+"?cursor="+cur, nil), 400)
		}
	}
	if cur != "" {
		t.Fatal("unexpected page")
	}
}
