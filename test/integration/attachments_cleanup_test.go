//go:build integration

package integration_test

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"

	attachment "github.com/qali-project/qali/internal/attachment/app"
	"github.com/qali-project/qali/internal/attachment/domain"
	identity "github.com/qali-project/qali/internal/identity/app"
	"github.com/qali-project/qali/internal/platform/secret"
	workspace "github.com/qali-project/qali/internal/workspace/app"
)

// Fault injection surrounds real encrypted filesystem operations. It models a
// failure after publication plus a temporarily unavailable deletion operation.
type interruptedPublication struct {
	attachment.Blobs
	blocked atomic.Bool
}

func (b *interruptedPublication) Put(ctx context.Context, ws, id uuid.UUID, k secret.Value, r io.Reader, n int64) ([32]byte, error) {
	sum, err := b.Blobs.Put(ctx, ws, id, k, r, n)
	if err != nil {
		return sum, err
	}
	return sum, errors.New("publication interrupted")
}
func (b *interruptedPublication) Remove(ctx context.Context, ws, id uuid.UUID) error {
	if b.blocked.Load() {
		return errors.New("storage temporarily busy")
	}
	return b.Blobs.Remove(ctx, ws, id)
}

func TestAttachmentsOrphanCleanupAndForeignReferenceGuard(t *testing.T) {
	var storage *interruptedPublication
	s := newAuthServerWithAttachments(t, func(c *attachment.Config) {
		storage = &interruptedPublication{Blobs: c.Blobs}
		storage.blocked.Store(true)
		c.Blobs = storage
	})
	f := s.adminFixture()
	root, path := attachmentCase(t, f, "CRASH")
	parts := strings.Split(path, "/")
	caseID := uuid.MustParse(parts[len(parts)-1])
	project := uuid.MustParse(strings.TrimPrefix(root, f.workspaceP+"/projects/"))
	ws := uuid.MustParse(f.workspace)
	caller := workspace.Caller{UserID: uuid.MustParse(f.ownerID), RecentMFA: true}
	version := int32(1)
	payload := []byte("encrypted abandoned object")
	if _, err := s.attachments.Upload(t.Context(), caller, ws, project, caseID, attachment.Upload{Name: "crash.txt", MediaType: "text/plain", Size: int64(len(payload)), Body: bytes.NewReader(payload), IfMatch: &version}, identity.RequestMeta{}); err == nil {
		t.Fatal("injected failure not returned")
	}
	conn := connect(t, s.db.admin)
	var oid uuid.UUID
	var used int64
	if err := conn.QueryRow(t.Context(), "SELECT id FROM qali.attachment_objects WHERE workspace_id=$1 AND state='pending'", ws).Scan(&oid); err != nil {
		t.Fatal("crash lost pending metadata", err)
	}
	file := filepath.Join(s.blobDir, ws.String(), oid.String()+".blob")
	if _, err := os.Stat(file); err != nil {
		t.Fatal("fixture did not publish ciphertext", err)
	}
	storage.blocked.Store(false)
	if err := s.attachments.Cleanup(t.Context(), ws, oid); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(file); err != nil {
		t.Fatal("unexpired orphan removed")
	}
	s.clock.Advance(domain.OrphanTTL + time.Second)
	// A future reference type may have its own FK. Even if it is absent from the
	// explicit reference query, a failed metadata deletion must leave bytes intact.
	if _, err := conn.Exec(t.Context(), "CREATE TABLE qali.test_future_reference(workspace_id uuid,object_id uuid,FOREIGN KEY(workspace_id,object_id) REFERENCES qali.attachment_objects(workspace_id,id))"); err != nil {
		t.Fatal(err)
	}
	if _, err := conn.Exec(t.Context(), "INSERT INTO qali.test_future_reference VALUES($1,$2)", ws, oid); err != nil {
		t.Fatal(err)
	}
	if err := s.attachments.Cleanup(t.Context(), ws, oid); err == nil {
		t.Fatal("foreign reference bypassed")
	}
	if _, err := os.Stat(file); err != nil {
		t.Fatal("cleanup deleted referenced bytes before the FK rejected metadata deletion", err)
	}
	if _, err := conn.Exec(t.Context(), "DELETE FROM qali.test_future_reference"); err != nil {
		t.Fatal(err)
	}
	if err := s.attachments.Cleanup(t.Context(), ws, oid); err != nil {
		t.Fatal(err)
	}
	if err := s.attachments.Cleanup(t.Context(), ws, oid); err != nil {
		t.Fatal("cleanup not idempotent", err)
	}
	if _, err := os.Stat(file); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("expired orphan not removed")
	}
	if err := conn.QueryRow(t.Context(), "SELECT used_bytes FROM qali.attachment_quotas WHERE workspace_id=$1", ws).Scan(&used); err != nil || used != 0 {
		t.Fatalf("orphan quota not released: %d %v", used, err)
	}
}
