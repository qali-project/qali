//go:build integration

package integration_test

import (
	"fmt"
	"net/http"
	"sync"
	"testing"
)

func TestParallelAccountLimits(t *testing.T) {
	s := newAuthServer(t)
	s.enrolledOwner()
	for path, body := range map[string]map[string]any{
		"login":    {"email": "owner@example.org", "password": "wrong password value"},
		"recovery": {"email": "owner@example.org", "recoveryCode": "invalid", "newPassword": "recovery attempt passphrase"},
	} {
		var wg sync.WaitGroup
		results := make([]response, 9)
		for i := range results {
			wg.Go(func() { results[i] = s.client().do(http.MethodPost, "/api/v1/auth/"+path, body) })
		}
		wg.Wait()
		checked := 0
		for _, r := range results {
			switch r.status {
			case http.StatusUnauthorized:
				checked++
			case http.StatusTooManyRequests:
				if r.header.Get("Retry-After") != "1" {
					t.Errorf("unexpected delay: %s", r.header.Get("Retry-After"))
				}
			default:
				t.Fatalf("%s: %d %s", path, r.status, r.raw)
			}
		}
		if checked != 5 {
			t.Errorf("%s checked %d attempts, want 5", path, checked)
		}
	}
}

func TestLoginSuccessPreservesSharedIPFailures(t *testing.T) {
	s := newAuthServer(t)
	s.enrolledOwner()
	login := func(email, password string) response {
		return s.client().do(http.MethodPost, "/api/v1/auth/login", map[string]any{"email": email, "password": password})
	}
	for i := range 19 {
		expect(t, login(fmt.Sprintf("unknown%d@example.org", i), "wrong password value"), http.StatusUnauthorized)
	}
	expect(t, login("owner@example.org", ownerPassword), http.StatusOK)
	expect(t, login("other@example.org", "wrong password value"), http.StatusUnauthorized)
	expect(t, login("owner@example.org", ownerPassword), http.StatusTooManyRequests)
}
