//go:build integration

package integration_test

import (
	"fmt"
	"net/http"
	"testing"

	"github.com/google/uuid"
)

func TestRepositoryDepthAndValidation(t *testing.T) {
	s := newAuthServer(t)
	f := s.adminFixture()
	root := f.workspaceP + "/projects/" + f.project("DEPTH", "public")
	var parent any
	var ids []string
	for depth := 1; depth <= 32; depth++ {
		r := f.owner.do(http.MethodPost, root+"/suites", map[string]any{"name": fmt.Sprintf("Level %d", depth), "parentId": parent, "position": depth})
		expect(t, r, http.StatusCreated)
		parent = r.body["id"]
		ids = append(ids, parent.(string))
	}
	expect(t, f.owner.do(http.MethodPost, root+"/suites", map[string]any{"name": "Too deep", "parentId": parent, "position": 0}), http.StatusConflict)
	expect(t, f.owner.do(http.MethodGet, root+"/suites/"+ids[31], nil), http.StatusOK)
	input := map[string]any{"suiteId": parent, "position": 0, "content": repositoryContent("Deepest case")}
	created := f.owner.do(http.MethodPost, root+"/test-cases", input)
	expect(t, created, http.StatusCreated)
	expect(t, f.owner.do(http.MethodGet, root+"/test-cases/"+created.body["id"].(string), nil), http.StatusOK)
	separate := f.owner.do(http.MethodPost, root+"/suites", map[string]any{"name": "Separate", "parentId": nil, "position": 0})
	expect(t, separate, http.StatusCreated)
	expect(t, f.owner.doWith(http.MethodPut, root+"/suites/"+ids[0], map[string]any{"name": "Too deep subtree", "parentId": separate.body["id"], "position": 0}, versionHeader(1)), http.StatusConflict)
	expect(t, f.owner.doWith(http.MethodPut, root+"/suites/"+ids[31], map[string]any{"name": "Moved", "parentId": nil, "position": 4}, versionHeader(1)), http.StatusOK)
	expect(t, f.owner.doWith(http.MethodPut, root+"/suites/"+ids[31], map[string]any{"name": "Stale", "parentId": nil, "position": 0}, versionHeader(1)), http.StatusPreconditionFailed)
	expect(t, f.owner.do(http.MethodPut, root+"/suites/"+ids[31], map[string]any{"name": "Missing version", "parentId": nil, "position": 0}), http.StatusPreconditionRequired)
	expect(t, f.owner.do(http.MethodGet, root+"/suites?limit=0", nil), http.StatusBadRequest)
	expect(t, f.owner.do(http.MethodGet, root+"/suites?cursor=invalid", nil), http.StatusBadRequest)
	for _, b := range []map[string]any{{"name": "", "parentId": nil, "position": 0}, {"name": "Negative", "parentId": nil, "position": -1}, {"name": "Unknown", "parentId": nil, "position": 0, "unexpected": true}} {
		expect(t, f.owner.do(http.MethodPost, root+"/suites", b), http.StatusBadRequest)
	}
	for _, header := range []string{"1", "W/\"1\"", "*", "\"1\", \"2\"", "\"+1\""} {
		expect(t, f.owner.doWith(http.MethodDelete, root+"/suites/"+ids[31], nil, map[string]string{"If-Match": header}), http.StatusPreconditionFailed)
	}
	input["position"] = -1
	expect(t, f.owner.do(http.MethodPost, root+"/test-cases", input), http.StatusBadRequest)
	input["position"] = 0
	input["content"] = map[string]any{}
	expect(t, f.owner.do(http.MethodPost, root+"/test-cases", input), http.StatusBadRequest)
	input["content"] = repositoryContent("Invalid field")
	input["unexpected"] = true
	expect(t, f.owner.do(http.MethodPost, root+"/test-cases", input), http.StatusBadRequest)
	path := root + "/test-cases/" + created.body["id"].(string)
	expect(t, f.owner.doWith(http.MethodPost, path+"/restore", nil, versionHeader(1)), http.StatusConflict)
	expect(t, f.owner.doWith(http.MethodPost, path+"/revisions/"+uuid.NewString()+"/restore", nil, versionHeader(1)), http.StatusNotFound)
	expect(t, f.owner.do(http.MethodGet, root+"/suites/"+uuid.NewString(), nil), http.StatusNotFound)
	expect(t, f.owner.doWith(http.MethodDelete, path, nil, versionHeader(1)), http.StatusNoContent)
	expect(t, f.owner.doWith(http.MethodDelete, root+"/suites/"+ids[31], nil, versionHeader(2)), http.StatusNoContent)
	expect(t, f.owner.do(http.MethodGet, root+"/suites/"+ids[31], nil), http.StatusNotFound)
	trash := f.owner.do(http.MethodGet, root+"/suites?deleted=true", nil)
	expect(t, trash, http.StatusOK)
	if len(trash.body["items"].([]any)) != 1 {
		t.Fatalf("suite trash: %s", trash.raw)
	}
}
