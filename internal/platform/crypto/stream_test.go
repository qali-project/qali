package crypto_test

import (
	"bytes"
	"context"
	"errors"
	"io"
	"strconv"
	"testing"

	"github.com/qali-project/qali/internal/platform/crypto"
	"github.com/qali-project/qali/internal/platform/secret"
)

func TestEncryptedStreamContract(t *testing.T) {
	key := secret.New(bytes.Repeat([]byte{7}, 32))
	binding := []byte("workspace/object/schema1")
	for _, size := range []int{0, 1, 65535, 65536, 65537, 200000} {
		t.Run(stringSize(size), func(t *testing.T) {
			plain := bytes.Repeat([]byte("private evidence payload!"), size/25+1)[:size]
			var sealed bytes.Buffer
			sum, err := crypto.EncryptStream(t.Context(), key, binding, bytes.NewReader(plain), &sealed, int64(size))
			if err != nil {
				t.Fatal(err)
			}
			if size > 100 && bytes.Contains(sealed.Bytes(), plain[:100]) {
				t.Fatal("plaintext in ciphertext")
			}
			var repeated bytes.Buffer
			if _, err := crypto.EncryptStream(t.Context(), key, binding, bytes.NewReader(plain), &repeated, int64(size)); err != nil {
				t.Fatal(err)
			}
			if bytes.Equal(repeated.Bytes(), sealed.Bytes()) {
				t.Fatal("encryption reused nonce/ciphertext")
			}
			var opened bytes.Buffer
			if err := crypto.DecryptStream(t.Context(), key, binding, bytes.NewReader(sealed.Bytes()), &opened, int64(size), sum); err != nil || !bytes.Equal(plain, opened.Bytes()) {
				t.Fatalf("roundtrip: %v", err)
			}
			for _, mutate := range []func([]byte) []byte{
				func(b []byte) []byte { b[len(b)/2] ^= 1; return b }, func(b []byte) []byte { return b[:len(b)-1] }, func(b []byte) []byte { return append(b, 0) }, func(b []byte) []byte { b[0] ^= 1; return b },
			} {
				bad := mutate(bytes.Clone(sealed.Bytes()))
				if err := crypto.DecryptStream(t.Context(), key, binding, bytes.NewReader(bad), io.Discard, int64(size), sum); !errors.Is(err, crypto.ErrDecrypt) {
					t.Fatalf("tampering accepted: %v", err)
				}
			}
			for _, badBinding := range [][]byte{[]byte("other workspace/object/schema1"), []byte("workspace/other object/schema1")} {
				if err := crypto.DecryptStream(t.Context(), key, badBinding, bytes.NewReader(sealed.Bytes()), io.Discard, int64(size), sum); !errors.Is(err, crypto.ErrDecrypt) {
					t.Fatal("context swap accepted")
				}
			}
			wrong := secret.New(bytes.Repeat([]byte{8}, 32))
			if err := crypto.DecryptStream(t.Context(), wrong, binding, bytes.NewReader(sealed.Bytes()), io.Discard, int64(size), sum); !errors.Is(err, crypto.ErrDecrypt) {
				t.Fatal("wrong key accepted")
			}
			sum[0] ^= 1
			if err := crypto.DecryptStream(t.Context(), key, binding, bytes.NewReader(sealed.Bytes()), io.Discard, int64(size), sum); !errors.Is(err, crypto.ErrDecrypt) {
				t.Fatal("wrong checksum accepted")
			}
		})
	}
}

func stringSize(n int) string { return strconv.Itoa(n) }

func TestEncryptedStreamRejectsSizeAndCancellation(t *testing.T) {
	key := secret.New(bytes.Repeat([]byte{9}, 32))
	b := []byte("binding")
	for _, size := range []int64{-1, crypto.MaxStreamBytes + 1, 2, 4} {
		if _, err := crypto.EncryptStream(t.Context(), key, b, bytes.NewReader([]byte("abc")), io.Discard, size); err == nil {
			t.Fatalf("invalid length%d accepted", size)
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := crypto.EncryptStream(ctx, key, b, bytes.NewReader(nil), io.Discard, 0); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if _, err := crypto.EncryptStream(t.Context(), secret.New([]byte("short")), b, bytes.NewReader(nil), io.Discard, 0); err == nil {
		t.Fatal("weak key accepted")
	}
}

type boundedStreamWriter struct{ left int }

func (w *boundedStreamWriter) Write(b []byte) (int, error) {
	if len(b) > w.left {
		return 0, io.ErrClosedPipe
	}
	w.left -= len(b)
	return len(b), nil
}

type shortStreamWriter struct{}

func (shortStreamWriter) Write(b []byte) (int, error) { return len(b) - 1, nil }

func TestEncryptedStreamRejectsIncompleteOutputAndInvalidEnvelope(t *testing.T) {
	key := secret.New(bytes.Repeat([]byte{3}, 32))
	binding := []byte("context")
	data := []byte("evidence")
	for _, limit := range []int{0, 16, 16 + len(data) + 28} {
		if _, err := crypto.EncryptStream(t.Context(), key, binding, bytes.NewReader(data), &boundedStreamWriter{left: limit}, int64(len(data))); !errors.Is(err, io.ErrClosedPipe) {
			t.Fatalf("output failure hidden at%d: %v", limit, err)
		}
	}
	if _, err := crypto.EncryptStream(t.Context(), key, binding, bytes.NewReader(data), shortStreamWriter{}, int64(len(data))); !errors.Is(err, io.ErrShortWrite) {
		t.Fatal("short output accepted", err)
	}
	var encrypted bytes.Buffer
	sum, err := crypto.EncryptStream(t.Context(), key, binding, bytes.NewReader(data), &encrypted, int64(len(data)))
	if err != nil {
		t.Fatal(err)
	}
	if err := crypto.DecryptStream(t.Context(), key, binding, bytes.NewReader(encrypted.Bytes()), &boundedStreamWriter{}, int64(len(data)), sum); !errors.Is(err, io.ErrClosedPipe) {
		t.Fatal("download failure hidden", err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if err := crypto.DecryptStream(ctx, key, binding, bytes.NewReader(encrypted.Bytes()), io.Discard, int64(len(data)), sum); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	for _, size := range []int64{-1, crypto.MaxStreamBytes + 1, int64(len(data) + 1)} {
		if err := crypto.DecryptStream(t.Context(), key, binding, bytes.NewReader(encrypted.Bytes()), io.Discard, size, sum); !errors.Is(err, crypto.ErrDecrypt) {
			t.Fatal("invalid envelope size accepted", err)
		}
	}
	for _, bad := range [][]byte{nil, bytes.Repeat([]byte("a"), 1025)} {
		if _, err := crypto.EncryptStream(t.Context(), key, bad, bytes.NewReader(data), io.Discard, int64(len(data))); err == nil {
			t.Fatal("unbound stream accepted")
		}
		if err := crypto.DecryptStream(t.Context(), key, bad, bytes.NewReader(encrypted.Bytes()), io.Discard, int64(len(data)), sum); !errors.Is(err, crypto.ErrDecrypt) {
			t.Fatal("unbound ciphertext opened")
		}
	}
	if err := crypto.DecryptStream(t.Context(), secret.New([]byte("bad")), binding, bytes.NewReader(encrypted.Bytes()), io.Discard, int64(len(data)), sum); !errors.Is(err, crypto.ErrDecrypt) {
		t.Fatal("invalid key accepted")
	}
}
