//go:build integration

package integration_test

import (
	"net/http"
	"testing"
)

func TestAttachmentsHistoricalLinksAreImmutable(t *testing.T) {
	s := newAuthServer(t)
	f := s.adminFixture()
	_, path := attachmentCase(t, f, "IMM")
	created := f.owner.attachmentRequest(http.MethodPost, path+"/attachments?filename=immutable.txt&mediaType=text%2Fplain", []byte("immutable snapshot evidence"), "\"1\"")
	expect(t, created, 201)
	oid := created.body["attachment"].(map[string]any)["id"].(string)
	conn := connect(t, s.db.app)
	if _, err := conn.Exec(t.Context(), "SELECT set_config('qali.workspace_id',$1,false)", f.workspace); err != nil {
		t.Fatal(err)
	}
	if _, err := conn.Exec(t.Context(), "DELETE FROM qali.case_revision_attachments WHERE workspace_id=$1 AND object_id=$2", f.workspace, oid); err == nil {
		t.Fatal("runtime role rewrote retained attachment references")
	}
	if _, err := conn.Exec(t.Context(), "INSERT INTO qali.case_revision_attachments(workspace_id,project_id,case_id,version,object_id) SELECT workspace_id,project_id,case_id,1,object_id FROM qali.case_revision_attachments WHERE object_id=$1", oid); err == nil {
		t.Fatal("runtime role added evidence to an old revision")
	}
	if _, err := conn.Exec(t.Context(), "UPDATE qali.case_revision_attachments SET version=1 WHERE object_id=$1", oid); err == nil {
		t.Fatal("runtime role moved evidence between revisions")
	}
}
