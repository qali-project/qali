package domain

import "testing"

func TestMCPBoundary(t *testing.T) {
	for _, name := range []string{"project", "cases", "runs", "results", "reports", "defects"} {
		if !MCPRead(name) {
			t.Fatal(name)
		}
	}
	for _, bad := range []string{"", "create", "cases/../users", "cases; DROP TABLE", "reports?project=other", "cases\x00"} {
		if MCPRead(bad) {
			t.Fatal(bad)
		}
	}
	if !MCPLifetime(1) || !MCPLifetime(90) || MCPLifetime(0) || MCPLifetime(91) {
		t.Fatal("lifetime")
	}
}
