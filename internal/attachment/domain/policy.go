// Package domain defines attachment validation and retention policy.
package domain

import (
	"bytes"
	"errors"
	"mime"
	"path"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

const DefaultFileBytes int64 = 10 << 20
const DefaultQuotaBytes int64 = 1 << 30
const OrphanTTL = 24 * time.Hour
const MaxPerCase = 200

var (
	ErrInput    = errors.New("attachment: invalid input")
	ErrSize     = errors.New("attachment: invalid size")
	ErrType     = errors.New("attachment: unsupported or mismatched type")
	ErrQuota    = errors.New("attachment: workspace quota exceeded")
	ErrCapacity = errors.New("attachment: upload capacity reached")
)

func Validate(name, declared string, prefix []byte, size, limit int64) (string, error) {
	if size <= 0 || size > limit {
		return "", ErrSize
	}
	if !utf8.ValidString(name) || name == "" || name != strings.TrimSpace(name) || utf8.RuneCountInString(name) > 200 || name == "." || name == ".." || strings.ContainsAny(name, "/\\:") {
		return "", ErrInput
	}
	for _, r := range name {
		if unicode.IsControl(r) || unicode.Is(unicode.Cf, r) {
			return "", ErrInput
		}
	}
	declared, _, err := mime.ParseMediaType(declared)
	if err != nil {
		return "", ErrType
	}
	ext := strings.ToLower(path.Ext(name))
	detected := ""
	switch {
	case bytes.HasPrefix(prefix, []byte{137, 80, 78, 71, 13, 10, 26, 10}):
		detected = "image/png"
	case bytes.HasPrefix(prefix, []byte{255, 216, 255}):
		detected = "image/jpeg"
	case bytes.HasPrefix(prefix, []byte("%PDF-")):
		detected = "application/pdf"
	default:
		// A sniffing prefix may end in an incomplete UTF8 rune; invalid complete
		// sequences and NUL remain forbidden. Active markup is never classified as text.
		text := prefix
		for i := 0; i < len(text); {
			if !utf8.FullRune(text[i:]) {
				if int64(len(prefix)) >= size {
					return "", ErrType
				}
				text = text[:i]
				break
			}
			r, n := utf8.DecodeRune(text[i:])
			if r == utf8.RuneError && n == 1 {
				return "", ErrType
			}
			i += n
		}
		start := strings.ToLower(strings.TrimSpace(strings.TrimPrefix(string(text), "\ufeff")))
		if !utf8.Valid(text) || bytes.IndexByte(prefix, 0) >= 0 {
			return "", ErrType
		}
		for _, active := range []string{"<!doctype", "<html", "<head", "<script", "<svg", "<?xml"} {
			if strings.HasPrefix(start, active) {
				return "", ErrType
			}
		}
		detected = "text/plain"
	}
	switch ext {
	case ".png":
		if detected == "image/png" && declared == detected {
			return detected, nil
		}
	case ".jpg", ".jpeg":
		if detected == "image/jpeg" && declared == detected {
			return detected, nil
		}
	case ".pdf":
		if detected == "application/pdf" && declared == detected {
			return detected, nil
		}
	case ".txt", ".log":
		if detected == "text/plain" && declared == detected {
			return detected, nil
		}
	case ".csv":
		if detected == "text/plain" && (declared == "text/csv" || declared == "text/plain") {
			return "text/csv", nil
		}
	}
	return "", ErrType
}
