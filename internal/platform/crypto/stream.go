package crypto

import (
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"io"

	"github.com/qali-project/qali/internal/platform/secret"
)

const MaxStreamBytes int64 = 64 << 20
const streamChunk = 64 << 10
const streamMagic = "QALIBL01"

var ErrStreamSize = errors.New("crypto: invalid stream size")

func streamAEAD(key secret.Value) (cipher.AEAD, error) {
	raw := key.Expose()
	defer clear(raw)
	if len(raw) != 32 {
		return nil, errors.New("crypto: stream key must have256bits")
	}
	block, err := aes.NewCipher(raw)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCMWithRandomNonce(block)
}
func streamHeader(size int64) []byte {
	if size < 0 {
		return nil
	}
	return binary.BigEndian.AppendUint64([]byte(streamMagic), uint64(size))
} //nolint:gosec // caller validates nonnegative bounded size.
func streamAAD(binding, header []byte, index uint32, final bool) []byte {
	aad := binary.BigEndian.AppendUint32(nil, uint32(len(binding))) //nolint:gosec // binding length validated <=1024.
	aad = append(aad, binding...)
	aad = append(aad, header...)
	aad = binary.BigEndian.AppendUint32(aad, index)
	if final {
		return append(aad, 1)
	}
	return append(aad, 0)
}
func streamWrite(w io.Writer, b []byte) error {
	n, e := w.Write(b)
	if e == nil && n != len(b) {
		return io.ErrShortWrite
	}
	return e
}
func streamEnd(r io.Reader) error {
	var extra [1]byte
	n, err := io.ReadFull(r, extra[:])
	if n != 0 || err != io.EOF {
		return ErrStreamSize
	}
	return nil
}

// EncryptStream writes bounded authenticated records and an authenticated final
// marker. Every record uses the standard library's random-nonce AES256GCM.
func EncryptStream(ctx context.Context, key secret.Value, binding []byte, src io.Reader, dst io.Writer, size int64) ([32]byte, error) {
	var sum [32]byte
	if size < 0 || size > MaxStreamBytes || len(binding) == 0 || len(binding) > 1024 {
		return sum, ErrStreamSize
	}
	if err := ctx.Err(); err != nil {
		return sum, err
	}
	aead, err := streamAEAD(key)
	if err != nil {
		return sum, err
	}
	header := streamHeader(size)
	if err := streamWrite(dst, header); err != nil {
		return sum, err
	}
	plain := make([]byte, streamChunk)
	defer clear(plain)
	hash := sha256.New()
	remaining := size
	var index uint32
	for remaining > 0 {
		if err := ctx.Err(); err != nil {
			return sum, err
		}
		n := int(min(remaining, int64(streamChunk)))
		if _, err := io.ReadFull(src, plain[:n]); err != nil {
			return sum, ErrStreamSize
		}
		if err := ctx.Err(); err != nil {
			return sum, err
		}
		hash.Write(plain[:n])
		sealed := aead.Seal(nil, nil, plain[:n], streamAAD(binding, header, index, false)) //nolint:gosec // G407: NewGCMWithRandomNonce generates/prepends a random nonce and requires nil here.
		if err := streamWrite(dst, sealed); err != nil {
			return sum, err
		}
		remaining -= int64(n)
		index++
	}
	if err := ctx.Err(); err != nil {
		return sum, err
	}
	if err := streamEnd(src); err != nil {
		return sum, err
	}
	if err := streamWrite(dst, aead.Seal(nil, nil, nil, streamAAD(binding, header, index, true))); err != nil { //nolint:gosec // G407: standard random-nonce AEAD requires nil, it does not use a constant IV.
		return sum, err
	}
	copy(sum[:], hash.Sum(nil))
	return sum, nil
}

// DecryptStream authenticates every record before writing it, checks the final
// marker, trailing bytes and SHA256. Callers serving HTTP first verify to Discard
// before sending headers, then stream the same open immutable object descriptor.
func DecryptStream(ctx context.Context, key secret.Value, binding []byte, src io.Reader, dst io.Writer, size int64, want [32]byte) error {
	if size < 0 || size > MaxStreamBytes || len(binding) == 0 || len(binding) > 1024 {
		return ErrDecrypt
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	aead, err := streamAEAD(key)
	if err != nil {
		return ErrDecrypt
	}
	header := make([]byte, 16)
	if _, err := io.ReadFull(src, header); err != nil || !bytes.Equal(header, streamHeader(size)) {
		return ErrDecrypt
	}
	sealed := make([]byte, streamChunk+aead.Overhead())
	buffer := make([]byte, streamChunk)
	plain := buffer[:0]
	defer clear(buffer)
	remaining := size
	var index uint32
	hash := sha256.New()
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		n := int(min(remaining, int64(streamChunk)))
		final := remaining == 0
		if _, err := io.ReadFull(src, sealed[:n+aead.Overhead()]); err != nil {
			return ErrDecrypt
		}
		plain, err = aead.Open(plain[:0], nil, sealed[:n+aead.Overhead()], streamAAD(binding, header, index, final))
		if err != nil {
			return ErrDecrypt
		}
		if final {
			break
		}
		hash.Write(plain)
		if err := streamWrite(dst, plain); err != nil {
			return err
		}
		remaining -= int64(n)
		index++
	}
	if err := streamEnd(src); err != nil {
		return ErrDecrypt
	}
	if !bytes.Equal(hash.Sum(nil), want[:]) {
		return ErrDecrypt
	}
	return ctx.Err()
}
