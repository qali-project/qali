package domain

import (
	"testing"
	"time"
)

func TestIntegrationPolicy(t *testing.T) {
	now := time.Unix(1700000000, 0)
	body := []byte(`{"id":"1"}`)
	key := []byte("0123456789abcdef0123456789abcdef")
	sig := Signature(key, "1700000000", body)
	if !Verified(key, "1700000000", body, sig, now) || Verified(key, "1700000000", body, sig, now.Add(301*time.Second)) || Verified(key, "1700000000", []byte("changed"), sig, now) {
		t.Fatal("signature or freshness")
	}
	for _, bad := range []string{"http://example.org", "https://localhost", "https://127.0.0.1", "https://0x7f000001", "https://user@host.org/", "https://hooks.example.org:8080", "https://hooks.example.org/#x"} {
		if HookURL(bad) {
			t.Fatal(bad)
		}
	}
	if !HookURL("https://hooks.example.org/events") || !AllowedIssue("APP", "APP-123") || AllowedIssue("APP", "APPX-1") || AllowedIssue("APP", "APP-1/other") {
		t.Fatal("mapping")
	}
	if RemoteState("done") != "resolved" || RemoteState("indeterminate") != "open" || RemoteState("unknown") != "" {
		t.Fatal("normalization")
	}
	if Newer(now, now) || Newer(now.Add(-time.Second), now) || !Newer(now.Add(time.Second), now) {
		t.Fatal("stale update")
	}
	if DeliveryState(429, 1) != "retry" || DeliveryState(503, 5) != "dead" || DeliveryState(401, 1) != "dead" || DeliveryState(204, 1) != "delivered" {
		t.Fatal("retry policy")
	}
}
