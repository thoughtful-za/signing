package main

import "testing"

func TestIsSPAShellPath(t *testing.T) {
	yes := []string{"/login", "/login/", "/signup", "/verify", "/app", "/app/", "/app/b/123", "/app/sessions", "/auth/magic/abc", "/invite/tok", "/s/testcode1234", "/p/abcdefghijklmnopqrstuvwxyz012345", "/p/abc/"}
	no := []string{"/", "/api/health", "/api/v1/auth/magic/consume", "/features", "/docs", "/toolkit/ui", "/whitepaper", "/health", "/v1/auth/me", "/auth/", "/s/", "/loginx", "/application", "/p/", "/preview"}
	for _, p := range yes {
		if !isSPAShellPath(p) {
			t.Errorf("want SPA path: %s", p)
		}
	}
	for _, p := range no {
		if isSPAShellPath(p) {
			t.Errorf("want passthrough: %s", p)
		}
	}
}
