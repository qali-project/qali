package outbound

import (
	"context"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/qali-project/qali/internal/platform/secret"
	"github.com/qali-project/qali/internal/repository/app"
	"github.com/qali-project/qali/internal/repository/domain"
)

func TestCheckedDial(t *testing.T) {
	ips := []netip.Addr{netip.MustParseAddr("93.184.216.34")}
	calls := 0
	dial := checked(func(context.Context, string, string) ([]netip.Addr, error) { return ips, nil }, func(_ context.Context, _, addr string) (net.Conn, error) {
		calls++
		if addr != "93.184.216.34:443" {
			t.Fatal("DNS name was not pinned")
		}
		return nil, errUnavailable
	})
	_, _ = dial(t.Context(), "tcp", "hooks.example.org:443")
	for _, bad := range []string{"127.0.0.1", "10.0.0.1", "169.254.169.254", "::1", "::ffff:192.168.1.1", "fd00::1", "100.64.0.1", "64:ff9b::7f00:1", "168.63.129.16"} {
		ips = []netip.Addr{netip.MustParseAddr("93.184.216.34"), netip.MustParseAddr(bad)}
		if _, err := dial(t.Context(), "tcp", "hooks.example.org:443"); err == nil {
			t.Fatal(bad)
		}
	}
	if calls != 1 {
		t.Fatal("rebound or mixed addresses dialed")
	}
}

func TestProviderContracts(t *testing.T) {
	token := strings.Repeat("s", 32)
	cloud := uuid.NewString()
	cfg := app.Connection{ProjectKey: "APP", Destination: cloud, IssueType: "10001", Secret: secret.New([]byte(token))}
	base := "/ex/jira/" + cloud + "/rest/api/3/issue"
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/hook" {
			raw, _ := io.ReadAll(r.Body)
			if r.Header.Get("Authorization") != "" || r.Header.Get("X-Qali-Signature") != "sha256="+domain.Signature([]byte(token), "123", raw) {
				t.Error("signature contract")
			}
			http.Redirect(w, r, "/unexpected", http.StatusTemporaryRedirect)
			return
		}
		if r.Header.Get("Authorization") != "Bearer "+token {
			t.Error("credential missing")
		}
		switch r.URL.Path {
		case base:
			raw, _ := io.ReadAll(r.Body)
			if !strings.Contains(string(raw), `"project":{"key":"APP"}`) || r.Method != http.MethodPost {
				t.Error("incorrect create")
			}
			_, _ = io.WriteString(w, `{"key":"APP-1"}`)
		case base + "/APP-1":
			_, _ = io.WriteString(w, `{"key":"APP-1","fields":{"project":{"key":"APP"},"updated":"2026-10-15T10:20:30.000+0000","status":{"statusCategory":{"key":"done"}}}}`)
		case base + "/APP-2":
			w.WriteHeader(http.StatusTooManyRequests)
		case base + "/APP-3":
			w.WriteHeader(http.StatusUnauthorized)
		case base + "/APP-4":
			_, _ = io.WriteString(w, "{")
		case base + "/APP-5":
			_, _ = io.WriteString(w, strings.Repeat(" ", 65537)+`{"key":"APP-5"}`)
		case base + "/APP-6":
			<-r.Context().Done()
		case base + "/APP-7":
			http.Redirect(w, r, "/unexpected", http.StatusFound)
		case base + "/APP-8":
			_, _ = io.WriteString(w, `{"key":"APP-8","fields":{"project":{"key":"OTHER"},"updated":"2026-10-15T10:20:30.000+0000","status":{"statusCategory":{"key":"done"}}}}`)
		default:
			t.Error("unexpected provider request")
		}
	}))
	defer server.Close()
	client := New()
	transport := server.Client().Transport.(*http.Transport).Clone()
	transport.DialContext = func(ctx context.Context, network, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, network, server.Listener.Addr().String())
	}
	transport.TLSClientConfig.ServerName = "example.com"
	client.http.Transport = transport
	defer client.http.CloseIdleConnections()
	if key, e := client.Create(t.Context(), cfg, "Title"); e != nil || key != "APP-1" {
		t.Fatal(key, e)
	}
	if issue, e := client.Lookup(t.Context(), cfg, "APP-1"); e != nil || issue.State != "resolved" {
		t.Fatal(issue, e)
	}
	for _, id := range []string{"APP-2", "APP-3", "APP-4", "APP-5", "APP-7", "APP-8", "OTHER-1"} {
		if _, e := client.Lookup(t.Context(), cfg, id); e == nil || strings.Contains(e.Error(), token) {
			t.Fatal(id)
		}
	}
	cfg.Destination = "https://hooks.example.org/hook"
	if client.Send(t.Context(), cfg, "123", []byte("event")) != 307 {
		t.Fatal("hook redirect")
	}
	cfg.Destination = cloud
	client.http.Timeout = 100 * time.Millisecond
	if _, e := client.Lookup(t.Context(), cfg, "APP-6"); e == nil {
		t.Fatal("timeout")
	}
}
