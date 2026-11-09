package filesystem_test

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"testing"

	"github.com/google/uuid"

	"github.com/qali-project/qali/internal/attachment/adapter/filesystem"
	"github.com/qali-project/qali/internal/platform/crypto"
	"github.com/qali-project/qali/internal/platform/secret"
)

func TestEncryptedBlobContract(t *testing.T) {
	dir := t.TempDir()
	s, err := filesystem.New(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := s.Close(); err != nil {
			t.Error(err)
		}
	})
	ws, id := uuid.New(), uuid.New()
	key := secret.New(bytes.Repeat([]byte{5}, 32))
	plain := bytes.Repeat([]byte("private attachment content\n"), 5000)
	sum, err := s.Put(t.Context(), ws, id, key, bytes.NewReader(plain), int64(len(plain)))
	if err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(dir, ws.String(), id.String()+".blob")
	raw, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(raw, plain[:100]) {
		t.Fatal("plaintext on disk")
	}
	r, err := s.Open(t.Context(), ws, id, key, int64(len(plain)), sum)
	if err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	if err := r.WriteTo(t.Context(), &out); err != nil {
		t.Fatal(err)
	}
	if err := r.Close(); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(out.Bytes(), plain) {
		t.Fatal("roundtrip mismatch")
	}
	if _, err := s.Put(t.Context(), ws, id, key, bytes.NewReader(plain), int64(len(plain))); err == nil {
		t.Fatal("existing object overwritten")
	}
	other := uuid.New()
	if _, err := s.Open(t.Context(), other, id, key, int64(len(plain)), sum); err == nil {
		t.Fatal("wrong workspace opened")
	}
	raw[len(raw)/2] ^= 1
	if err := os.WriteFile(file, raw, 0600); err != nil { //nolint:gosec // G703: fixed UUID-only path in t.TempDir, intentionally corrupting a test object.
		t.Fatal(err)
	}
	if _, err := s.Open(t.Context(), ws, id, key, int64(len(plain)), sum); !errors.Is(err, crypto.ErrDecrypt) {
		t.Fatalf("tampering not rejected before download: %v", err)
	}
	interrupted := uuid.New()
	if _, err := s.Put(t.Context(), ws, interrupted, key, io.LimitReader(bytes.NewReader(plain), 5), int64(len(plain))); err == nil {
		t.Fatal("partial upload published")
	}
	if _, err := os.Stat(filepath.Join(dir, ws.String(), interrupted.String()+".blob")); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("incomplete final object exists")
	}
	if err := s.Remove(t.Context(), ws, id); err != nil {
		t.Fatal(err)
	}
	if err := s.Remove(t.Context(), ws, id); err != nil {
		t.Fatal("cleanup not idempotent")
	}
}

func TestEncryptedBlobRejectsInvalidScopeAndIO(t *testing.T) {
	dir := t.TempDir()
	s, err := filesystem.New(dir)
	if err != nil {
		t.Fatal(err)
	}
	ws, id := uuid.New(), uuid.New()
	key := secret.New(bytes.Repeat([]byte{4}, 32))
	for _, scope := range [][2]uuid.UUID{{uuid.Nil, id}, {ws, uuid.Nil}} {
		if _, err := s.Put(t.Context(), scope[0], scope[1], key, bytes.NewReader([]byte("x")), 1); err == nil {
			t.Fatal("invalid scope published")
		}
		if _, err := s.Open(t.Context(), scope[0], scope[1], key, 1, [32]byte{}); err == nil {
			t.Fatal("invalid scope opened")
		}
		if err := s.Remove(t.Context(), scope[0], scope[1]); err == nil {
			t.Fatal("invalid cleanup scope accepted")
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if err := s.Remove(ctx, ws, id); !errors.Is(err, context.Canceled) {
		t.Fatal("canceled cleanup proceeded")
	}
	if _, err := s.Put(ctx, ws, id, key, bytes.NewReader([]byte("x")), 1); !errors.Is(err, context.Canceled) {
		t.Fatal("canceled upload proceeded")
	}
	if _, err := s.Open(t.Context(), ws, uuid.New(), key, 1, [32]byte{}); err == nil {
		t.Fatal("missing file opened")
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Put(t.Context(), ws, id, key, bytes.NewReader([]byte("x")), 1); err == nil {
		t.Fatal("closed store published")
	}
	blocker := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(blocker, []byte("x"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := filesystem.New(blocker); err == nil {
		t.Fatal("file accepted as storage directory")
	}
}
