package httpserver_test

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/qali-project/qali/internal/platform/httpserver"
)

func TestAttachmentUploadHasIsolatedBodyLimit(t *testing.T) {
	const base = "/api/v1/workspaces/00000000-0000-4000-8000-000000000001/projects/00000000-0000-4000-8000-000000000002/test-cases/00000000-0000-4000-8000-000000000003/attachments"
	handler := httpserver.LimitBodyWithUploads(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if _, err := io.Copy(io.Discard, r.Body); err != nil {
			httpserver.WriteBodyError(w, r, err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}), 16, 32)
	for _, tc := range []struct {
		method, path string
		size         int
		unknown      bool
		want         int
	}{{"POST", base, 20, false, 204}, {"POST", base, 33, false, 413}, {"POST", base, 33, true, 413}, {"PUT", base, 20, false, 413}, {"POST", base + "/other", 20, false, 413}, {"POST", strings.Replace(base, "workspaces/00000000-0000-4000-8000-000000000001", "workspaces/invalid", 1), 20, false, 413}, {"POST", "/api/v1/auth/login", 20, false, 413}} {
		req := httptest.NewRequestWithContext(t.Context(), tc.method, tc.path, strings.NewReader(strings.Repeat("a", tc.size)))
		if tc.unknown {
			req.ContentLength = -1
		}
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, req)
		if w.Code != tc.want {
			t.Fatalf("%s %s: got%d want%d", tc.method, tc.path, w.Code, tc.want)
		}
	}
}

func TestEvidenceUploadHasIsolatedBodyLimit(t *testing.T) {
	const base = "/api/v1/workspaces/00000000-0000-4000-8000-000000000001/projects/00000000-0000-4000-8000-000000000002/attempts/00000000-0000-4000-8000-000000000003/"
	h := httpserver.LimitBodyWithUploads(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if _, err := io.Copy(io.Discard, r.Body); err != nil {
			httpserver.WriteBodyError(w, r, err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}), 16, 32)
	for _, tc := range []struct {
		path       string
		size, want int
	}{{"evidence", 20, 204}, {"evidence", 33, 413}, {"defect", 20, 413}, {"evidence/extra", 20, 413}} {
		req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, base+tc.path, strings.NewReader(strings.Repeat("a", tc.size)))
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		if w.Code != tc.want {
			t.Fatalf("%s: got %d want %d", tc.path, w.Code, tc.want)
		}
	}
}
