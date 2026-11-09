// Package filesystem stores encrypted blobs inside a traversal-resistant root.
package filesystem

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"

	"github.com/google/uuid"

	"github.com/qali-project/qali/internal/attachment/app"
	"github.com/qali-project/qali/internal/platform/crypto"
	"github.com/qali-project/qali/internal/platform/secret"
)

type Store struct{ root *os.Root }

var _ app.Blobs = (*Store)(nil)

func New(dir string) (*Store, error) {
	if err := os.MkdirAll(dir, 0700); err != nil {
		return nil, errors.New("attachments: cannot create storage root")
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, errors.New("attachments: cannot open storage root")
	}
	return &Store{root: root}, nil
}
func (s *Store) Close() error { return s.root.Close() }
func key(ws, id uuid.UUID) (string, error) {
	if ws == uuid.Nil || id == uuid.Nil {
		return "", errors.New("attachments: missing object scope")
	}
	return filepath.Join(ws.String(), id.String()+".blob"), nil
}
func binding(ws, id uuid.UUID) []byte {
	return []byte("qali/attachment/v1/" + ws.String() + "/" + id.String())
}
func (s *Store) Put(ctx context.Context, ws, id uuid.UUID, dek secret.Value, src io.Reader, size int64) ([32]byte, error) {
	var empty [32]byte
	name, err := key(ws, id)
	if err != nil {
		return empty, err
	}
	if err := s.root.Mkdir(ws.String(), 0700); err != nil && !errors.Is(err, os.ErrExist) {
		return empty, errors.New("attachments: cannot create workspace directory")
	}
	if err := syncDirectory(s.root, "."); err != nil {
		return empty, err
	}
	// Pending files contain ciphertext only. Exclusive creation also prevents a
	// same-object retry from replacing an object or racing an active writer.
	tmp := name + ".pending"
	f, err := s.root.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return empty, errors.New("attachments: cannot create pending object")
	}
	defer func() { _ = f.Close(); _ = s.root.Remove(tmp) }()
	sum, err := crypto.EncryptStream(ctx, dek, binding(ws, id), src, f, size)
	if err != nil {
		return empty, err
	}
	if err := f.Sync(); err != nil {
		return empty, err
	}
	if err := f.Close(); err != nil {
		return empty, err
	}
	// Link publishes atomically without replacing an existing destination.
	if err := s.root.Link(tmp, name); err != nil {
		return empty, errors.New("attachments: cannot publish encrypted object")
	}
	if err := syncDirectory(s.root, ws.String()); err != nil {
		return empty, err
	}
	if err := s.root.Remove(tmp); err != nil {
		return empty, err
	}
	return sum, nil
}

type download struct {
	file    *os.File
	key     secret.Value
	binding []byte
	size    int64
	sum     [32]byte
}

func (d *download) WriteTo(ctx context.Context, w io.Writer) error {
	if _, err := d.file.Seek(0, io.SeekStart); err != nil {
		return err
	}
	return crypto.DecryptStream(ctx, d.key, d.binding, d.file, w, d.size, d.sum)
}
func (d *download) Close() error { return d.file.Close() }
func (s *Store) Open(ctx context.Context, ws, id uuid.UUID, dek secret.Value, size int64, sum [32]byte) (app.Content, error) {
	name, err := key(ws, id)
	if err != nil {
		return nil, err
	}
	f, err := s.root.Open(name)
	if err != nil {
		return nil, errors.New("attachments: encrypted object unavailable")
	}
	d := &download{file: f, key: dek, binding: binding(ws, id), size: size, sum: sum}
	if err := crypto.DecryptStream(ctx, dek, d.binding, f, io.Discard, size, sum); err != nil {
		_ = f.Close()
		return nil, err
	}
	return d, nil
}
func (s *Store) Remove(ctx context.Context, ws, id uuid.UUID) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	name, err := key(ws, id)
	if err != nil {
		return err
	}
	for _, p := range []string{name, name + ".pending"} {
		if err := s.root.Remove(p); err != nil && !errors.Is(err, os.ErrNotExist) {
			return errors.New("attachments: encrypted object removal failed")
		}
	}
	return nil
}
