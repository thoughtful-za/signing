package httpapi

import (
	"net/http"
	"testing"

	"github.com/thoughtful-za/signing/internal/auth"
)

func setDeviceCookie(h *harness, id string) {
	var kept []*http.Cookie
	for _, c := range h.cookie {
		if c.Name != auth.DeviceCookie {
			kept = append(kept, c)
		}
	}
	h.cookie = append(kept, &http.Cookie{Name: auth.DeviceCookie, Value: id})
}

func sessionCount(t *testing.T, h *harness) (int, map[string]any) {
	t.Helper()
	st, body, raw := h.do("GET", "/api/v1/auth/sessions", nil)
	if st != 200 {
		t.Fatalf("sessions %d %s", st, raw)
	}
	list, _ := body["sessions"].([]any)
	return len(list), body
}

func TestSignInAgainSameBrowserReplacesSession(t *testing.T) {
	h := newHarness(t)
	dev := "0123456789abcdef0123456789abcdef"
	setDeviceCookie(h, dev)
	h.signup("Sample Person", "devices@example.com", "821234567")
	h.verifyBoth("devices@example.com", "+27821234567")

	// Same browser, still holding its cookies, signs in again.
	h.do("POST", "/api/v1/auth/login", map[string]string{"email": "devices@example.com", "password": "correct horse battery"})
	if n, _ := sessionCount(t, h); n != 1 {
		t.Fatalf("after signing in again with cookies: %d sessions, want 1", n)
	}

	// Same browser, cookies gone (for example after clearing them), same device id.
	h.cookie = csrfOnly(h.cookie)
	setDeviceCookie(h, dev)
	h.do("POST", "/api/v1/auth/login", map[string]string{"email": "devices@example.com", "password": "correct horse battery"})
	h.cookie = csrfOnly(h.cookie)
	setDeviceCookie(h, dev)
	h.do("POST", "/api/v1/auth/login", map[string]string{"email": "devices@example.com", "password": "correct horse battery"})
	if n, _ := sessionCount(t, h); n != 1 {
		t.Fatalf("same device id without cookies: %d sessions, want 1", n)
	}

	// A different browser gets its own session.
	h.cookie = csrfOnly(h.cookie)
	setDeviceCookie(h, "fedcba9876543210fedcba9876543210")
	h.do("POST", "/api/v1/auth/login", map[string]string{"email": "devices@example.com", "password": "correct horse battery"})
	n, body := sessionCount(t, h)
	if n != 2 {
		t.Fatalf("different browser: %d sessions, want 2", n)
	}
	groups, _ := body["groups"].([]any)
	if len(groups) != 2 {
		t.Fatalf("groups %d, want 2", len(groups))
	}
	for _, s := range body["sessions"].([]any) {
		m := s.(map[string]any)
		if _, ok := m["deviceId"]; ok {
			t.Errorf("device id leaked in sessions list")
		}
		if m["deviceName"] == "" || m["deviceName"] == nil {
			t.Errorf("missing deviceName")
		}
	}
}
