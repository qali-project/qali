//go:build integration

package integration_test

import (
	"context"
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/qali-project/qali/internal/platform/jobs"
	"github.com/qali-project/qali/internal/platform/secret"
	"github.com/qali-project/qali/internal/repository/app"
	"github.com/qali-project/qali/internal/repository/domain"
)

type fixtureProvider struct {
	code    int
	sent    secret.Value
	updated time.Time
	state   string
	creates int
}

func (p *fixtureProvider) Send(_ context.Context, c app.Connection, _ string, _ []byte) int {
	p.sent = c.Secret
	return p.code
}
func (p *fixtureProvider) Lookup(_ context.Context, c app.Connection, key string) (app.Issue, error) {
	if p.state == "" || !domain.AllowedIssue(c.ProjectKey, key) {
		return app.Issue{}, app.ErrProvider
	}
	return app.Issue{Key: key, State: p.state, Updated: p.updated}, nil
}
func (p *fixtureProvider) Create(_ context.Context, _ app.Connection, _ string) (string, error) {
	p.creates++
	return "APP-1", nil
}

func TestIntegrations(t *testing.T) {
	provider := &fixtureProvider{code: 503, state: "open", updated: time.Unix(1700000000, 0)}
	s := newProviderServer(t, provider, nil)
	f := s.adminFixture()
	tester, _, _ := f.member("integrate@example.org", "tester")
	root, cp := attachmentCase(t, f, "INT")
	cid := strings.TrimPrefix(cp, root+"/test-cases/")
	other := f.workspaceP + "/projects/" + f.project("ALT", "public")
	path := root + "/integrations"
	token, callback, hook, rotated := uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString()
	jira := map[string]any{"kind": "jira", "projectKey": "APP", "issueType": "10001", "destination": uuid.NewString(), "secret": token, "callbackKey": callback}
	webhook := map[string]any{"kind": "webhook", "destination": "https://hooks.example.org/private-path", "secret": hook}
	expect(t, tester.do(http.MethodPost, path, jira), 403)
	expect(t, tester.do(http.MethodGet, path, nil), 403)
	expect(t, f.owner.do(http.MethodPost, path, jira), 204)
	expect(t, f.owner.do(http.MethodPost, path, webhook), 204)
	history := func() response {
		t.Helper()
		r := f.owner.do(http.MethodGet, path, nil)
		expect(t, r, 200)
		for _, v := range []string{token, callback, hook, rotated, "private-path"} {
			if strings.Contains(r.raw+s.logText(), v) {
				t.Fatal("secret exposed")
			}
		}
		return r
	}
	list := history().body["installations"].([]any)
	jiraID := list[0].(map[string]any)["id"].(string)
	hookID := list[1].(map[string]any)["id"].(string)
	for _, id := range []string{jiraID, hookID} {
		expect(t, tester.do(http.MethodDelete, path+"/"+id, nil), 403)
		expect(t, tester.do(http.MethodPost, path+"/"+id+"/rotate", map[string]any{"secret": rotated}), 403)
		expect(t, f.owner.do(http.MethodDelete, other+"/integrations/"+id, nil), 404)
	}
	foreign := strings.Replace(path, f.workspaceP, "/api/v1/workspaces/"+f.secondWorkspace(f.ownerID, "owner"), 1)
	expect(t, f.owner.do(http.MethodGet, foreign, nil), 404)
	create := tester.do(http.MethodPost, root+"/runs", map[string]any{"name": "Manual", "mode": "express", "caseIds": []string{cid}})
	expect(t, create, 201)
	attempts := root + "/runs/" + create.body["id"].(string) + "/cases/" + cid + "/attempts"
	submit := func() response {
		return tester.doWith(http.MethodPost, attempts, map[string]any{"status": "failed", "durationMs": 50, "steps": []map[string]string{{"status": "failed", "comment": "check"}}}, map[string]string{"Idempotency-Key": "once"})
	}
	first := submit()
	expect(t, first, 201)
	expect(t, submit(), 201)
	if len(history().body["deliveries"].([]any)) != 1 {
		t.Fatal("duplicate event")
	}
	conn := connect(t, s.db.admin)
	ws := uuid.MustParse(f.workspace)
	job := func(kind string) jobs.Job {
		t.Helper()
		j := jobs.Job{WorkspaceID: &ws, Kind: kind, Attempts: 1, MaxAttempts: 5}
		if err := conn.QueryRow(t.Context(), "SELECT payload FROM qali.jobs WHERE workspace_id=$1 AND kind=$2 ORDER BY id DESC LIMIT 1", ws, kind).Scan(&j.Payload); err != nil {
			t.Fatal(err)
		}
		return j
	}
	delivery := job("integration.send")
	for i := 1; i <= 5; i++ {
		delivery.Attempts = i
		err := s.repository.ProcessIntegration(t.Context(), delivery)
		if (err != nil) != (i < 5) {
			t.Fatalf("attempt %d: %v", i, err)
		}
	}
	dead := history().body["deliveries"].([]any)[0].(map[string]any)
	if dead["state"] != "dead" || dead["attempts"] != float64(5) {
		t.Fatal(dead)
	}
	expect(t, tester.do(http.MethodGet, attempts+"?sequence=1", nil), 200)
	retry := path + "/deliveries/" + dead["id"].(string) + "/retry"
	expect(t, tester.do(http.MethodPost, retry, nil), 403)
	expect(t, f.owner.do(http.MethodPost, path+"/"+hookID+"/rotate", map[string]any{"secret": rotated}), 204)
	expect(t, f.owner.do(http.MethodPost, retry, nil), 204)
	provider.code = 204
	if err := s.repository.ProcessIntegration(t.Context(), job("integration.send")); err != nil || !provider.sent.Equal(secret.New([]byte(rotated))) {
		t.Fatal("rotation or retry failed", err)
	}
	if history().body["deliveries"].([]any)[0].(map[string]any)["state"] != "delivered" {
		t.Fatal("missing delivery")
	}
	attempt := root + "/attempts/" + first.body["id"].(string)
	expect(t, tester.do(http.MethodPost, attempt+"/defect", map[string]any{"title": "Payment"}), 201)
	issue := func(action, key string) response {
		return tester.do(http.MethodPost, attempt+"/jira", map[string]any{"action": action, "issueKey": key})
	}
	expect(t, issue("lookup", "OTHER-1"), 400)
	expect(t, issue("lookup", "APP-1"), 200)
	expect(t, issue("create", ""), 200)
	expect(t, issue("create", ""), 409)
	if provider.creates != 1 {
		t.Fatal("duplicate Jira create")
	}
	expect(t, issue("link", "APP-1"), 200)
	expect(t, issue("link", "APP-2"), 409)
	provider.state = "resolved"
	provider.updated = provider.updated.Add(time.Minute)
	notify := func(key string) response {
		body := map[string]any{"installationId": jiraID, "issueKey": "APP-1", "deliveryId": hookID}
		raw, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		stamp := strconv.FormatInt(s.clock.Now().Unix(), 10)
		return s.client().doWith(http.MethodPost, path+"/"+jiraID+"/callback", body, map[string]string{"Authorization": "Qali-HMAC " + stamp + ":" + domain.Signature([]byte(key), stamp, raw)})
	}
	expect(t, notify(hook), 401)
	expect(t, notify(callback), 204)
	expect(t, notify(callback), 409)
	count := len(history().body["deliveries"].([]any))
	if err := s.repository.ProcessIntegration(t.Context(), job("integration.sync")); err != nil {
		t.Fatal(err)
	}
	provider.updated = provider.updated.Add(-time.Hour)
	provider.state = "open"
	expect(t, issue("sync", ""), 200)
	detail := tester.do(http.MethodGet, attempts+"?sequence=1", nil)
	expect(t, detail, 200)
	if detail.body["jiraKey"] != "APP-1" || detail.body["canLink"] != true {
		t.Fatal("missing issue link")
	}
	provider.state = ""
	expect(t, issue("sync", ""), 502)
	afterFailure := tester.do(http.MethodGet, attempts+"?sequence=1", nil)
	expect(t, afterFailure, 200)
	if afterFailure.body["defect"].(map[string]any)["state"] != "resolved" || afterFailure.body["attempt"].(map[string]any)["status"] != "failed" {
		t.Fatal("outage changed local result")
	}
	if detail.body["defect"].(map[string]any)["state"] != "resolved" || len(history().body["deliveries"].([]any)) != count {
		t.Fatal("stale change or echo")
	}
	var exposed bool
	if err := conn.QueryRow(t.Context(), `SELECT EXISTS(SELECT 1 FROM qali.project_integrations WHERE workspace_id=$1 AND (position($2::bytea in sealed)>0 OR position($3::bytea in sealed)>0))`, ws, []byte(token), []byte(callback)).Scan(&exposed); err != nil || exposed {
		t.Fatal("plaintext provider credentials", err)
	}
	s.clock.Advance(11 * time.Minute)
	expect(t, f.owner.do(http.MethodDelete, path+"/"+jiraID, nil), 403)
	expect(t, f.stepUp(f.owner, f.ownerTOTP), 200)
	expect(t, f.owner.do(http.MethodPost, path+"/"+jiraID+"/rotate", map[string]any{"secret": uuid.NewString(), "callbackKey": uuid.NewString()}), 204)
	expect(t, notify(callback), 401)
	expect(t, f.owner.do(http.MethodDelete, path+"/"+jiraID, nil), 204)
	expect(t, notify(callback), 401)
	expect(t, issue("lookup", "APP-1"), 404)
	expect(t, f.owner.do(http.MethodDelete, path+"/"+hookID, nil), 204)
	if len(history().body["installations"].([]any)) != 0 {
		t.Fatal("uninstall")
	}
}
