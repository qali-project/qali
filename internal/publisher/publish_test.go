package publisher

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/qali-project/qali/internal/platform/secret"
)

func TestOrigins(t *testing.T) {
	for _, u := range []string{"http://example.org", "https://user@host", "https://host/path", "https://host?token=secret", "//host", "http://localhost"} {
		if _, ok := origin(u); ok {
			t.Errorf("accepted %s", u)
		}
	}
	for _, u := range []string{"https://example.org/", "http://[::1]:8181", "http://127.0.0.1:80"} {
		if _, ok := origin(u); !ok {
			t.Errorf("rejected %s", u)
		}
	}
}

func TestNative(t *testing.T) {
	const row = `{"name":"one","status":"passed","durationMs":0}`
	good := `{"results":[` + row + `]}`
	if rows, err := native(strings.NewReader(good)); err != nil || len(rows) != 1 {
		t.Fatal(err)
	}
	for _, bad := range []string{good + "{}", `{"results":[]}`, strings.Replace(good, "passed", "unknown", 1), strings.Replace(good, "durationMs", "extra", 1), strings.Replace(good, ":0", ":null", 1), `{"results":[` + strings.Repeat(row+",", 10000) + row + `]}`} {
		if _, err := native(strings.NewReader(bad)); err == nil {
			t.Error("invalid JSON report accepted")
		}
	}
}

func TestRedirectBlocked(t *testing.T) {
	dst := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { t.Error("followed redirect") }))
	defer dst.Close()
	src := httptest.NewServer(http.RedirectHandler(dst.URL, http.StatusTemporaryRedirect))
	defer src.Close()
	cfg := Config{URL: src.URL, Format: "junit", Name: "CI", Token: secret.New([]byte("qali_ci_" + strings.Repeat("a", 16) + "_" + strings.Repeat("A", 43)))}
	if s := Publish(t.Context(), cfg, strings.NewReader(`<testsuite><testcase name="test"/></testsuite>`)); s.Error != "http_307" || s.Uploaded {
		t.Fatalf("%+v", s)
	}
}
