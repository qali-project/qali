//go:build integration

package integration_test

import (
	"net/http"
	"testing"
)

func repositoryContent(title string) map[string]any {
	return map[string]any{"schemaVersion": 1, "title": title, "description": "", "preconditions": "", "status": "draft", "priority": "normal", "severity": "major", "type": "functional", "tags": []string{"login"}, "steps": []map[string]string{{"action": "Open sign in", "data": "", "expectedResult": "Form appears"}}}
}

func TestRepositoryJourneyAndConflicts(t *testing.T) {
	s := newAuthServer(t)
	f := s.adminFixture()
	tester, _, _ := f.member("author@example.org", "tester")
	root := f.workspaceP + "/projects/" + f.project("REP", "public")
	suite := tester.do(http.MethodPost, root+"/suites", map[string]any{"name": "Authentication", "parentId": nil, "position": 0})
	expect(t, suite, http.StatusCreated)
	suiteID := suite.body["id"].(string)
	input := map[string]any{"suiteId": suiteID, "position": 0, "content": repositoryContent("Login succeeds")}
	created := tester.do(http.MethodPost, root+"/test-cases", input)
	expect(t, created, http.StatusCreated)
	caseURL := root + "/test-cases/" + created.body["id"].(string)
	if created.body["displayId"] != "REP-1" {
		t.Fatalf("display ID: %s", created.raw)
	}
	input["content"] = repositoryContent("Secure login succeeds")
	expect(t, tester.do(http.MethodPut, caseURL, input), http.StatusPreconditionRequired)
	expect(t, tester.doWith(http.MethodPut, caseURL, input, map[string]string{"If-Match": "\"9\""}), http.StatusPreconditionFailed)
	expect(t, tester.doWith(http.MethodPut, caseURL, input, map[string]string{"If-Match": "\"1\""}), http.StatusOK)
	history := tester.do(http.MethodGet, caseURL+"/revisions", nil)
	expect(t, history, http.StatusOK)
	if len(history.body["items"].([]any)) != 2 {
		t.Fatalf("history: %s", history.raw)
	}
	found := tester.do(http.MethodGet, root+"/test-cases?q=secure&tag=login&status=draft", nil)
	expect(t, found, http.StatusOK)
	if len(ids(found, "id")) != 1 {
		t.Fatalf("search: %s", found.raw)
	}
	expect(t, tester.doWith(http.MethodDelete, root+"/suites/"+suiteID, nil, map[string]string{"If-Match": "\"1\""}), http.StatusConflict)
	expect(t, tester.doWith(http.MethodDelete, caseURL, nil, map[string]string{"If-Match": "\"2\""}), http.StatusNoContent)
	expect(t, tester.do(http.MethodGet, caseURL, nil), http.StatusNotFound)
	trash := tester.do(http.MethodGet, root+"/test-cases?deleted=true", nil)
	expect(t, trash, http.StatusOK)
	if len(ids(trash, "id")) != 1 {
		t.Fatalf("trash: %s", trash.raw)
	}
	expect(t, tester.doWith(http.MethodPost, caseURL+"/restore", nil, map[string]string{"If-Match": "\"3\""}), http.StatusOK)
	expect(t, tester.doWith(http.MethodPut, root, map[string]any{"code": "REP", "name": "Changed", "description": "", "visibility": "public"}, map[string]string{"If-Match": "\"1\""}), http.StatusForbidden)
}
