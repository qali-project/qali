package config_test

import (
	"path/filepath"
	"testing"
)

func TestAttachmentConfiguration(t *testing.T) {
	f := validFixture(t)
	f.env["QALI_BLOB_DIR"] = t.TempDir()
	f.env["QALI_ATTACHMENT_MAX_BYTES"] = "2097152"
	f.env["QALI_ATTACHMENT_QUOTA_BYTES"] = "4194304"
	c, err := load(t, f)
	if err != nil {
		t.Fatal(err)
	}
	if !filepath.IsAbs(c.BlobDir) || c.AttachmentMaxBytes != 2097152 || c.AttachmentQuotaBytes != 4194304 {
		t.Fatal("attachment configuration not applied")
	}
	for _, tc := range []struct{ key, value string }{{"QALI_ATTACHMENT_MAX_BYTES", "0"}, {"QALI_ATTACHMENT_MAX_BYTES", "67108865"}, {"QALI_ATTACHMENT_QUOTA_BYTES", "1"}, {"QALI_ATTACHMENT_QUOTA_BYTES", "invalid"}, {"QALI_BLOB_DIR", "relative/path"}} {
		copy := validFixture(t)
		copy.env[tc.key] = tc.value
		mustFail(t, copy, tc.key)
	}
}
