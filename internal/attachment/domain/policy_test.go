package domain_test

import (
	"bytes"
	"strings"
	"testing"

	"github.com/qali-project/qali/internal/attachment/domain"
)

func TestAttachmentPolicy(t *testing.T) {
	for _, name := range []string{"../secret.txt", "C:\\secret.txt", "/root.txt", "a/b.txt", "a\\b.txt", "a\r\n.txt", ".", "..", strings.Repeat("a", 201) + ".txt", "hidden.html", "x.svg", "archive.zip", "script.exe", "bad\x00.txt"} {
		if _, err := domain.Validate(name, "text/plain", []byte("hello"), 5, 10); err == nil {
			t.Errorf("unsafe name/type accepted: %q", name)
		}
	}
	for _, tc := range []struct {
		name, mime string
		data       []byte
	}{
		{"evidence.txt", "text/plain", []byte("hello")}, {"notes.log", "text/plain", []byte("log")}, {"rows.csv", "text/csv", []byte("a,b\n1,2")}, {"report.pdf", "application/pdf", []byte("%PDF-1.7\n")}, {"photo.png", "image/png", append([]byte{137, 80, 78, 71, 13, 10, 26, 10}, bytes.Repeat([]byte{0}, 32)...)},
	} {
		if _, err := domain.Validate(tc.name, tc.mime, tc.data, int64(len(tc.data)), 1024); err != nil {
			t.Errorf("valid attachment %s: %v", tc.name, err)
		}
	}
	if _, err := domain.Validate("fake.png", "image/png", []byte("text"), 4, 10); err == nil {
		t.Fatal("MIME mismatch accepted")
	}
	if _, err := domain.Validate("big.txt", "text/plain", []byte("hello"), 11, 10); err == nil {
		t.Fatal("oversize accepted")
	}
	if _, err := domain.Validate("empty.txt", "text/plain", nil, 0, 10); err == nil {
		t.Fatal("empty attachment accepted")
	}
	if _, err := domain.Validate("binary.txt", "text/plain", []byte{0xff}, 1, 10); err == nil {
		t.Fatal("invalid UTF8 bytes classified as text")
	}
}

func TestAttachmentPolicyBoundaries(t *testing.T) {
	for _, name := range []string{"", " bad.txt", "bad.txt ", "bad\u202etxt.txt", string([]byte{0xff}) + ".txt"} {
		if _, err := domain.Validate(name, "text/plain", []byte("a"), 1, 10); err == nil {
			t.Fatalf("invalid name accepted %q", name)
		}
	}
	for _, tc := range []struct {
		name, mime string
		prefix     []byte
		size       int64
	}{
		{"x.txt", "invalid mime", []byte("x"), 1}, {"x.txt", "text/plain", []byte{0}, 1}, {"x.txt", "text/plain", []byte("<html>test"), 10}, {"x.txt", "text/plain", []byte{0xc2}, 1}, {"x.txt", "text/plain", []byte("<svg>"), 5},
	} {
		if _, err := domain.Validate(tc.name, tc.mime, tc.prefix, tc.size, 1024); err == nil {
			t.Fatal("invalid text or MIME accepted")
		}
	}
	if _, err := domain.Validate("image.jpeg", "image/jpeg", []byte{255, 216, 255, 224}, 4, 10); err != nil {
		t.Fatal("JPEG rejected", err)
	}
	if _, err := domain.Validate("split.txt", "text/plain", []byte{'a', 0xc2}, 3, 10); err != nil {
		t.Fatal("valid split UTF8 sniff prefix rejected", err)
	}
}
