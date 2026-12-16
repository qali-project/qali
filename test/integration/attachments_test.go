//go:build integration

package integration_test

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"
)

func (c *client) attachmentRequest(method, path string, body []byte, match string) response {
	c.s.t.Helper()
	req, err := http.NewRequestWithContext(c.s.t.Context(), method, c.s.srv.URL+path, bytes.NewReader(body))
	if err != nil {
		c.s.t.Fatal(err)
	}
	req.Header.Set("Origin", "https://qali.example.org")
	req.Header.Set("Content-Type", "application/octet-stream")
	req.Header.Set("X-CSRF-Token", c.csrf)
	if match != "" {
		req.Header.Set("If-Match", match)
	}
	u, _ := url.Parse(c.s.srv.URL)
	for _, cookie := range c.http.Jar.Cookies(&url.URL{Scheme: "https", Host: u.Host}) {
		req.AddCookie(cookie)
	}
	res, err := c.http.Do(req)
	if err != nil {
		c.s.t.Fatal(err)
	}
	defer func() { _ = res.Body.Close() }()
	raw, err := io.ReadAll(res.Body)
	if err != nil {
		c.s.t.Fatal(err)
	}
	out := response{status: res.StatusCode, header: res.Header, raw: string(raw)}
	if strings.Contains(res.Header.Get("Content-Type"), "json") {
		if err := json.Unmarshal(raw, &out.body); err != nil {
			c.s.t.Fatal(err)
		}
	}
	return out
}
func attachmentCase(t *testing.T, f *adminFixture, code string) (string, string) {
	t.Helper()
	root := f.workspaceP + "/projects/" + f.project(code, "public")
	r := f.owner.do(http.MethodPost, root+"/test-cases", map[string]any{"suiteId": nil, "position": 0, "content": repositoryContent("Attachment case")})
	expect(t, r, http.StatusCreated)
	return root, root + "/test-cases/" + r.body["id"].(string)
}

func TestAttachmentsJourneyAndRevisionRetention(t *testing.T) {
	s := newAuthServer(t)
	f := s.adminFixture()
	_, caseURL := attachmentCase(t, f, "FILES")
	path := caseURL + "/attachments"
	plain := []byte("sensitive local test evidence\n")
	created := f.owner.attachmentRequest(http.MethodPost, path+"?filename=evidence.txt&mediaType=text%2Fplain", plain, "\"1\"")
	expect(t, created, http.StatusCreated)
	oid := created.body["attachment"].(map[string]any)["id"].(string)
	if created.body["caseVersion"] != float64(2) {
		t.Fatal("attachment did not create case revision")
	}
	list := f.owner.do(http.MethodGet, path, nil)
	expect(t, list, http.StatusOK)
	if len(list.body["items"].([]any)) != 1 {
		t.Fatal("attachment missing")
	}
	downloaded := f.owner.attachmentRequest(http.MethodGet, path+"/"+oid+"/content", nil, "")
	expect(t, downloaded, http.StatusOK)
	if downloaded.raw != string(plain) || downloaded.header.Get("Content-Type") != "application/octet-stream" || !strings.Contains(downloaded.header.Get("Content-Disposition"), "attachment;") || !strings.Contains(downloaded.header.Get("Cache-Control"), "no-store") || downloaded.header.Get("X-Content-Type-Options") != "nosniff" {
		t.Fatalf("unsafe or incorrect download: %v", downloaded.header)
	}
	expect(t, f.owner.attachmentRequest(http.MethodDelete, path+"/"+oid, nil, "\"2\""), http.StatusOK)
	expect(t, f.owner.attachmentRequest(http.MethodGet, path+"/"+oid+"/content", nil, ""), http.StatusNotFound)
	old := f.owner.attachmentRequest(http.MethodGet, path+"/"+oid+"/content?version=2", nil, "")
	expect(t, old, http.StatusOK)
	if old.raw != string(plain) {
		t.Fatal("history lost attachment")
	}
}
