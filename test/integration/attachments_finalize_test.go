//go:build integration

package integration_test

import (
	"bytes"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/google/uuid"

	attachment "github.com/qali-project/qali/internal/attachment/app"
	identity "github.com/qali-project/qali/internal/identity/app"
	caseDomain "github.com/qali-project/qali/internal/repository/domain"
	workspace "github.com/qali-project/qali/internal/workspace/app"
)

type midUpload struct {
	r      io.Reader
	reads  int
	change func()
}

func (m *midUpload) Read(p []byte) (int, error) {
	m.reads++
	if m.reads == 2 {
		m.change()
	}
	return m.r.Read(p)
}

func TestAttachmentsFinalizeRechecksVersionAndAccess(t *testing.T) {
	for _, revoke := range []bool{false, true} {
		name := "version"
		if revoke {
			name = "access"
		}
		t.Run(name, func(t *testing.T) {
			s := newAuthServer(t)
			f := s.adminFixture()
			root, path := attachmentCase(t, f, "FINAL")
			_, testerID, _ := f.member("upload-author@example.org", "tester")
			ws := uuid.MustParse(f.workspace)
			project := uuid.MustParse(strings.TrimPrefix(root, f.workspaceP+"/projects/"))
			parts := strings.Split(path, "/")
			caseID := uuid.MustParse(parts[len(parts)-1])
			match := int32(1)
			reader := &midUpload{r: bytes.NewReader(bytes.Repeat([]byte("x"), 1024)), change: func() {
				if revoke {
					expect(t, f.patchMember(f.owner, testerID, "\"1\"", map[string]any{"status": "deactivated"}), http.StatusOK)
				} else {
					expect(t, f.owner.doWith(http.MethodPut, path, map[string]any{"suiteId": nil, "position": 0, "content": repositoryContent("Concurrent edit")}, versionHeader(1)), http.StatusOK)
				}
			}}
			_, err := s.attachments.Upload(t.Context(), workspace.Caller{UserID: uuid.MustParse(testerID)}, ws, project, caseID, attachment.Upload{Name: "concurrent.txt", MediaType: "text/plain", Size: 1024, Body: reader, IfMatch: &match}, identity.RequestMeta{})
			if revoke {
				if !errors.Is(err, workspace.ErrNotFound) {
					t.Fatalf("revoked upload finalized: %v", err)
				}
			} else if !errors.Is(err, caseDomain.ErrVersionMismatch) {
				t.Fatalf("stale upload finalized: %v", err)
			}
			conn := connect(t, s.db.admin)
			var count int
			if err := conn.QueryRow(t.Context(), "SELECT count(*) FROM qali.attachment_objects WHERE workspace_id=$1", ws).Scan(&count); err != nil || count != 0 {
				t.Fatalf("rejected upload retained metadata: %d %v", count, err)
			}
			var used int64
			if err := conn.QueryRow(t.Context(), "SELECT used_bytes FROM qali.attachment_quotas WHERE workspace_id=$1", ws).Scan(&used); err != nil || used != 0 {
				t.Fatalf("rejected upload retained quota: %d %v", used, err)
			}
		})
	}
}
