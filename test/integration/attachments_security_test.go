//go:build integration

package integration_test

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	attachment "github.com/qali-project/qali/internal/attachment/app"
	"github.com/qali-project/qali/internal/attachment/domain"
	identity "github.com/qali-project/qali/internal/identity/app"
	workspace "github.com/qali-project/qali/internal/workspace/app"
)

func TestAttachmentsAuthorizationLimitsAndEncryption(t *testing.T) {
	s := newAuthServerWithAttachments(t, func(c *attachment.Config) { c.MaxFileBytes = 2 << 20; c.QuotaBytes = 4 << 20 })
	f := s.adminFixture()
	tester, _, _ := f.member("files-tester@example.org", "tester")
	viewer, _, _ := f.member("files-viewer@example.org", "viewer")
	root, caseURL := attachmentCase(t, f, "SAFE")
	path := caseURL + "/attachments"
	payload := []byte("attachment-secret-marker-20261110")
	expect(t, viewer.attachmentRequest(http.MethodPost, path+"?filename=x.txt&mediaType=text%2Fplain", payload, "\"1\""), http.StatusForbidden)
	expect(t, tester.attachmentRequest(http.MethodPost, path+"?filename=x.txt&mediaType=text%2Fplain", payload, ""), http.StatusPreconditionRequired)
	expect(t, tester.attachmentRequest(http.MethodPost, path+"?filename=x.txt&mediaType=text%2Fplain", payload, "\"9\""), http.StatusPreconditionFailed)
	expect(t, tester.attachmentRequest(http.MethodPost, path+"?filename=..%2Fx.txt&mediaType=text%2Fplain", payload, "\"1\""), http.StatusBadRequest)
	expect(t, tester.attachmentRequest(http.MethodPost, path+"?filename=x.png&mediaType=image%2Fpng", payload, "\"1\""), http.StatusUnsupportedMediaType)
	expect(t, tester.attachmentRequest(http.MethodPost, path+"?filename=x.txt&mediaType=text%2Fplain", bytes.Repeat([]byte("x"), (2<<20)+1), "\"1\""), http.StatusRequestEntityTooLarge)
	big := bytes.Repeat([]byte("bounded encrypted evidence\n"), 50000)
	created := tester.attachmentRequest(http.MethodPost, path+"?filename=x.txt&mediaType=text%2Fplain", big, "\"1\"")
	expect(t, created, http.StatusCreated)
	oid := created.body["attachment"].(map[string]any)["id"].(string)
	downloaded := viewer.attachmentRequest(http.MethodGet, path+"/"+oid+"/content", nil, "")
	expect(t, downloaded, http.StatusOK)
	if downloaded.raw != string(big) {
		t.Fatal("large upload was truncated by JSON body limit")
	}
	expect(t, viewer.attachmentRequest(http.MethodDelete, path+"/"+oid, nil, "\"2\""), http.StatusForbidden)
	otherRoot := f.workspaceP + "/projects/" + f.project("OTHER", "public")
	expect(t, tester.attachmentRequest(http.MethodGet, strings.Replace(path, root, otherRoot, 1)+"/"+oid+"/content", nil, ""), http.StatusNotFound)
	foreignWS := f.secondWorkspace(f.ownerID, "owner")
	expect(t, f.owner.attachmentRequest(http.MethodGet, strings.Replace(path, f.workspaceP, "/api/v1/workspaces/"+foreignWS, 1)+"/"+oid+"/content", nil, ""), http.StatusNotFound)
	workspaceID, err := uuid.Parse(f.workspace)
	if err != nil || workspaceID.String() != f.workspace {
		t.Fatal("expected a canonical workspace UUID")
	}
	objectID, err := uuid.Parse(oid)
	if err != nil || objectID.String() != oid {
		t.Fatal("expected a canonical attachment UUID")
	}
	blobs, err := os.OpenRoot(s.blobDir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = blobs.Close() })
	blobPath := filepath.Join(workspaceID.String(), objectID.String()+".blob")
	raw, err := blobs.ReadFile(blobPath)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(raw, big[:100]) {
		t.Fatal("raw blob contains plaintext")
	}
	conn := connect(t, s.db.admin)
	var dump string
	if err := conn.QueryRow(t.Context(), "SELECT coalesce(json_agg(o)::text,'[]') FROM qali.attachment_objects o").Scan(&dump); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(dump, string(big[:100])) {
		t.Fatal("database contains attachment content")
	}
	raw[len(raw)/2] ^= 1
	if err := blobs.WriteFile(blobPath, raw, 0600); err != nil {
		t.Fatal(err)
	}
	corrupted := viewer.attachmentRequest(http.MethodGet, path+"/"+oid+"/content", nil, "")
	expect(t, corrupted, http.StatusInternalServerError)
	if strings.Contains(corrupted.raw, string(big[:100])) {
		t.Fatal("corrupted response released plaintext")
	}
}

func TestAttachmentsQuotaConcurrencyAndDuplicateContent(t *testing.T) {
	s := newAuthServerWithAttachments(t, func(c *attachment.Config) { c.MaxFileBytes = 100; c.QuotaBytes = 100 })
	f := s.adminFixture()
	_, first := attachmentCase(t, f, "QUOTA")
	_, second := attachmentCase(t, f, "QUOTAB")
	body := bytes.Repeat([]byte("x"), 60)
	results := make(chan response, 2)
	var wg sync.WaitGroup
	for _, path := range []string{first, second} {
		browser := *f.owner
		wg.Go(func() {
			results <- browser.attachmentRequest(http.MethodPost, path+"/attachments?filename=quota.txt&mediaType=text%2Fplain", body, "\"1\"")
		})
	}
	wg.Wait()
	close(results)
	counts := map[int]int{}
	for r := range results {
		counts[r.status]++
	}
	if counts[201] != 1 || counts[409] != 1 {
		t.Fatalf("quota oversubscription: %v", counts)
	}
	conn := connect(t, s.db.admin)
	var used int64
	if err := conn.QueryRow(t.Context(), "SELECT used_bytes FROM qali.attachment_quotas WHERE workspace_id=$1", f.workspace).Scan(&used); err != nil || used != 60 {
		t.Fatalf("reserved bytes=%d error=%v", used, err)
	}
	// A new workspace cannot learn/deduplicate another workspace's ciphertext.
	// Duplicate content within one case also receives a separate object/key.
	s2 := newAuthServer(t)
	f2 := s2.adminFixture()
	_, path := attachmentCase(t, f2, "DUP")
	a := f2.owner.attachmentRequest(http.MethodPost, path+"/attachments?filename=a.txt&mediaType=text%2Fplain", body, "\"1\"")
	expect(t, a, 201)
	b := f2.owner.attachmentRequest(http.MethodPost, path+"/attachments?filename=b.txt&mediaType=text%2Fplain", body, "\"2\"")
	expect(t, b, 201)
	aid := a.body["attachment"].(map[string]any)["id"].(string)
	bid := b.body["attachment"].(map[string]any)["id"].(string)
	if aid == bid {
		t.Fatal("objects deduplicated")
	}
	ar, err := os.ReadFile(filepath.Join(s2.blobDir, f2.workspace, aid+".blob"))
	if err != nil {
		t.Fatal(err)
	}
	br, err := os.ReadFile(filepath.Join(s2.blobDir, f2.workspace, bid+".blob"))
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Equal(ar, br) {
		t.Fatal("duplicate content reused ciphertext")
	}
}

type brokenUpload struct{ data *bytes.Reader }

func (b brokenUpload) Read(p []byte) (int, error) {
	n, err := b.data.Read(p)
	if errors.Is(err, io.EOF) {
		return n, errors.New("interrupted upload")
	}
	return n, err
}

func TestAttachmentsInterruptedUploadAndOrphanCleanup(t *testing.T) {
	s := newAuthServer(t)
	f := s.adminFixture()
	root, caseURL := attachmentCase(t, f, "GC")
	parts := strings.Split(caseURL, "/")
	caseID := uuid.MustParse(parts[len(parts)-1])
	project := uuid.MustParse(strings.TrimPrefix(root, f.workspaceP+"/projects/"))
	ws := uuid.MustParse(f.workspace)
	owner := workspace.Caller{UserID: uuid.MustParse(f.ownerID), RecentMFA: true}
	version := int32(1)
	_, err := s.attachments.Upload(t.Context(), owner, ws, project, caseID, attachment.Upload{Name: "interrupted.txt", MediaType: "text/plain", Size: 1024, Body: brokenUpload{bytes.NewReader(bytes.Repeat([]byte("x"), 600))}, IfMatch: &version}, identity.RequestMeta{})
	if err == nil {
		t.Fatal("interrupted upload published")
	}
	conn := connect(t, s.db.admin)
	var count, used int64
	if err := conn.QueryRow(t.Context(), "SELECT count(*) FROM qali.attachment_objects WHERE workspace_id=$1", ws).Scan(&count); err != nil || count != 0 {
		t.Fatalf("partial metadata retained after abort: %d %v", count, err)
	}
	if err := conn.QueryRow(t.Context(), "SELECT used_bytes FROM qali.attachment_quotas WHERE workspace_id=$1", ws).Scan(&used); err != nil || used != 0 {
		t.Fatalf("aborted quota: %d %v", used, err)
	}
	// Simulate a process crash after encrypted file publication but before the
	// metadata transaction committed; the pending row and durable job survive.
	created := f.owner.attachmentRequest(http.MethodPost, caseURL+"/attachments?filename=orphan.txt&mediaType=text%2Fplain", []byte("retained evidence"), "\"1\"")
	expect(t, created, 201)
	oid := uuid.MustParse(created.body["attachment"].(map[string]any)["id"].(string))
	expect(t, f.owner.doWith(http.MethodPut, caseURL, map[string]any{"suiteId": nil, "position": 0, "content": repositoryContent("Attachment shared across revisions")}, versionHeader(2)), http.StatusOK)
	expect(t, f.owner.attachmentRequest(http.MethodDelete, caseURL+"/attachments/"+oid.String(), nil, "\"3\""), http.StatusOK)
	var references int
	if err := conn.QueryRow(t.Context(), "SELECT count(*) FROM qali.case_revision_attachments WHERE workspace_id=$1 AND object_id=$2", ws, oid).Scan(&references); err != nil || references != 2 {
		t.Fatalf("shared references=%d error=%v", references, err)
	}
	s.clock.Advance(domain.OrphanTTL + time.Second)
	if err := s.attachments.Cleanup(t.Context(), ws, oid); err != nil {
		t.Fatal(err)
	}
	_, retained, err := s.attachments.Download(t.Context(), owner, ws, project, caseID, oid, func() *int32 { v := int32(2); return &v }(), identity.RequestMeta{})
	if err != nil {
		t.Fatal("referenced content unavailable after cleanup", err)
	}
	var evidence bytes.Buffer
	if err := retained.WriteTo(t.Context(), &evidence); err != nil {
		t.Fatal(err)
	}
	if err := retained.Close(); err != nil {
		t.Fatal(err)
	}
	if evidence.String() != "retained evidence" {
		t.Fatal("shared reference content changed")
	}
	if _, err := os.Stat(filepath.Join(s.blobDir, ws.String(), oid.String()+".blob")); err != nil {
		t.Fatal("shared-reference file removed", err)
	}
	var jobs int
	if err := conn.QueryRow(context.WithoutCancel(t.Context()), "SELECT count(*) FROM qali.jobs WHERE kind='attachments.cleanup'").Scan(&jobs); err != nil || jobs < 1 {
		t.Fatalf("durable cleanup not scheduled: %d %v", jobs, err)
	}
}
