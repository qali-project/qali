package httpapi

import (
	"bytes"
	"context"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestStrongVersionPreconditions(t *testing.T) {
	for _, raw := range []string{"1", "W/\"1\"", "*", "\"01\"", "\"+1\"", "\"1\", \"2\"", "\"2147483648\"", "\"0\""} {
		if v := match(&raw); v == nil || *v != -1 {
			t.Fatalf("accepted noncanonical ETag %q", raw)
		}
	}
	raw := "\"1\""
	if v := match(&raw); v == nil || *v != 1 {
		t.Fatal("valid strong version rejected")
	}
	if match(nil) != nil {
		t.Fatal("missing precondition was synthesized")
	}
}

func TestCancellationDoesNotHideServerErrors(t *testing.T) {
	var logs bytes.Buffer
	h := New(nil, slog.New(slog.NewJSONHandler(&logs, nil)))
	w := httptest.NewRecorder()
	h.fail(w, httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/", nil), context.Canceled)
	if w.Code != 499 || strings.Contains(logs.String(), `"level":"ERROR"`) {
		t.Fatalf("cancellation status=%d logs=%s", w.Code, logs.String())
	}
}
