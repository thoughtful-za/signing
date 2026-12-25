package httpapi

import (
	"bytes"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/pquerna/otp/totp"
	"github.com/thoughtful-za/signing/internal/auth"
)

// fakeClock is a controllable clock shared by the auth service.
type fakeClock struct {
	mu sync.Mutex
	t  time.Time
}

func (c *fakeClock) now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.t
}

func (c *fakeClock) advance(d time.Duration) {
	c.mu.Lock()
	c.t = c.t.Add(d)
	c.mu.Unlock()
}

func lastingHarness(t *testing.T) (*harness, *fakeClock) {
	t.Helper()
	h := newHarness(t)
	clk := &fakeClock{t: time.Now().UTC()}
	h.app.Auth.Now = clk.now
	return h, clk
}

func cookieNamed(h *harness, part string) *http.Cookie {
	for _, c := range h.cookie {
		if strings.Contains(c.Name, part) {
			return c
		}
	}
	return nil
}

// dropAccess models the browser forgetting the 15 minute access cookie.
func dropAccess(h *harness) {
	var kept []*http.Cookie
	for _, c := range h.cookie {
		if !strings.Contains(c.Name, "access") {
			kept = append(kept, c)
		}
	}
	h.cookie = kept
}

func meStatus(h *harness) int {
	st, _, _ := h.do("GET", "/api/v1/auth/me", nil)
	return st
}

const day = 24 * time.Hour
const want400 = 400 * 24 * 60 * 60

func TestLastingLoginCookiesArePersistent(t *testing.T) {
	h, _ := lastingHarness(t)
	h.signup("Thandi Mokoena", "thandi@example.co.za", "0717772233")
	h.verifyBoth("thandi@example.co.za", "+27717772233")
	ref := cookieNamed(h, "refresh")
	csrf := cookieNamed(h, "csrf")
	if ref == nil || ref.MaxAge != want400 {
		t.Fatalf("refresh cookie MaxAge = %v, want %d", ref, want400)
	}
	if !ref.HttpOnly {
		t.Fatal("refresh cookie must stay HttpOnly")
	}
	if ref.SameSite != http.SameSiteLaxMode {
		t.Fatalf("refresh SameSite changed: %v", ref.SameSite)
	}
	if csrf == nil || csrf.MaxAge != want400 {
		t.Fatalf("csrf cookie MaxAge = %v, want %d", csrf, want400)
	}
}

func TestLastingLoginSurvivesIdlePeriods(t *testing.T) {
	for _, idle := range []time.Duration{1 * day, 31 * day, 200 * day, 399 * day} {
		h, clk := lastingHarness(t)
		h.signup("Thandi Mokoena", "thandi@example.co.za", "0717772233")
		h.verifyBoth("thandi@example.co.za", "+27717772233")
		before := cookieNamed(h, "refresh").Value
		clk.advance(idle)
		dropAccess(h) // browser dropped the short access cookie long ago
		if st := meStatus(h); st != 200 {
			t.Fatalf("idle %v: /me = %d, want 200", idle, st)
		}
		after := cookieNamed(h, "refresh")
		if after.Value != before {
			t.Fatalf("idle %v: silent renewal replaced the refresh token", idle)
		}
		if after.MaxAge != want400 {
			t.Fatalf("idle %v: refresh cookie not renewed, MaxAge %d", idle, after.MaxAge)
		}
		// A form submitted right after coming back works too.
		if st, b, _ := h.do("PATCH", "/api/v1/auth/profile", map[string]string{"fullName": "Thandi M"}); st != 200 {
			t.Fatalf("idle %v: profile save %d %v", idle, st, b)
		}
	}
}

func TestLastingLoginSurvivesYearsOfRegularUse(t *testing.T) {
	h, clk := lastingHarness(t)
	h.signup("Thandi Mokoena", "thandi@example.co.za", "0717772233")
	h.verifyBoth("thandi@example.co.za", "+27717772233")
	for i := 0; i < 12; i++ { // every 300 days for about 10 years
		clk.advance(300 * day)
		dropAccess(h)
		if st := meStatus(h); st != 200 {
			t.Fatalf("visit %d: /me = %d", i, st)
		}
	}
}

func TestLastingLoginEndsOnLogout(t *testing.T) {
	h, clk := lastingHarness(t)
	h.signup("Thandi Mokoena", "thandi@example.co.za", "0717772233")
	h.verifyBoth("thandi@example.co.za", "+27717772233")
	saved := append([]*http.Cookie(nil), h.cookie...)
	if st, _, _ := h.do("POST", "/api/v1/auth/logout", map[string]any{}); st != 200 {
		t.Fatal("logout")
	}
	for _, c := range h.cookie {
		if (strings.Contains(c.Name, "refresh") || strings.Contains(c.Name, "access")) && c.Value != "" && c.MaxAge >= 0 {
			t.Fatalf("logout left cookie %s", c.Name)
		}
	}
	// Even a copy of the cookies taken before logout no longer works.
	h.cookie = saved
	clk.advance(2 * day)
	if st := meStatus(h); st != 401 {
		t.Fatalf("after logout /me = %d, want 401", st)
	}
}

func TestLastingLoginEndsOnLogoutEverywhere(t *testing.T) {
	h, _ := lastingHarness(t)
	h.signup("Thandi Mokoena", "thandi@example.co.za", "0717772233")
	h.verifyBoth("thandi@example.co.za", "+27717772233")
	saved := append([]*http.Cookie(nil), h.cookie...)
	if st, _, _ := h.do("POST", "/api/v1/auth/logout-all", map[string]any{}); st != 200 {
		t.Fatal("logout-all")
	}
	h.cookie = saved
	if st := meStatus(h); st != 401 {
		t.Fatalf("after logout-all /me = %d, want 401", st)
	}
}

func TestLastingLoginEndsWhenAccountDisabled(t *testing.T) {
	h, clk := lastingHarness(t)
	h.signup("Owner One", "owner1@example.com", "0821110001")
	h.verifyBoth("owner1@example.com", "+27821110001")
	saved := append([]*http.Cookie(nil), h.cookie...)
	if st, b, _ := h.do("POST", "/api/v1/auth/account/disable", map[string]any{"confirm": true, "currentPassword": "correct horse battery"}); st != 200 {
		t.Fatalf("disable %d %v", st, b)
	}
	h.cookie = saved
	clk.advance(40 * day)
	dropAccess(h)
	if st := meStatus(h); st != 401 {
		t.Fatalf("disabled account /me = %d, want 401", st)
	}
}

func TestLastingLoginPasswordChangeEndsOtherBrowsers(t *testing.T) {
	h, clk := lastingHarness(t)
	h.signup("Owner One", "owner1@example.com", "0821110001")
	h.verifyBoth("owner1@example.com", "+27821110001")
	other := append([]*http.Cookie(nil), h.cookie...)
	otherRefresh := cookieNamed(h, "refresh").Value
	h.cookie = nil
	h.refreshCSRF()
	if st, b, _ := h.do("POST", "/api/v1/auth/login", map[string]string{"email": "owner1@example.com", "password": "correct horse battery"}); st != 200 {
		t.Fatalf("second browser login %d %v", st, b)
	}
	if cookieNamed(h, "refresh").Value == otherRefresh {
		t.Fatal("second login reused the first session")
	}
	clk.advance(10 * day)
	if st, b, _ := h.do("POST", "/api/v1/auth/password", map[string]any{"password": "another long password", "currentPassword": "correct horse battery"}); st != 200 {
		t.Fatalf("password change %d %v", st, b)
	}
	if st := meStatus(h); st != 200 {
		t.Fatalf("browser that changed the password was signed out: %d", st)
	}
	mine := h.cookie
	h.cookie = other
	dropAccess(h)
	if st := meStatus(h); st != 401 {
		t.Fatalf("other browser after password change /me = %d, want 401", st)
	}
	h.cookie = mine
}

func TestLastingLoginReuseDetectionStillWorks(t *testing.T) {
	h, _ := lastingHarness(t)
	h.signup("Thandi Mokoena", "thandi@example.co.za", "0717772233")
	h.verifyBoth("thandi@example.co.za", "+27717772233")
	old := cookieNamed(h, "refresh").Value
	if st, _, _ := h.do("POST", "/api/v1/auth/refresh", map[string]any{}); st != 200 {
		t.Fatal("refresh")
	}
	csrf := h.csrf
	req, _ := http.NewRequest("POST", h.srv.URL+"/api/v1/auth/refresh", bytes.NewReader([]byte("{}")))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-CSRF-Token", csrf)
	req.AddCookie(&http.Cookie{Name: "signing-csrf", Value: csrf})
	req.AddCookie(&http.Cookie{Name: "signing-refresh", Value: old})
	res, err := h.client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != 401 {
		t.Fatalf("reuse should revoke, got %d", res.StatusCode)
	}
	if st := meStatus(h); st != 401 {
		t.Fatalf("family should be revoked after reuse, /me = %d", st)
	}
}

func TestLastingLoginSimultaneousRenewalsDoNotSignOut(t *testing.T) {
	h, clk := lastingHarness(t)
	h.signup("Thandi Mokoena", "thandi@example.co.za", "0717772233")
	h.verifyBoth("thandi@example.co.za", "+27717772233")
	clk.advance(3 * day)
	cookies := append([]*http.Cookie(nil), h.cookie...)
	var kept []*http.Cookie
	for _, c := range cookies {
		if !strings.Contains(c.Name, "access") {
			kept = append(kept, c)
		}
	}
	const n = 8
	var wg sync.WaitGroup
	codes := make([]int, n)
	sets := make([][]*http.Cookie, n)
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			method, path := "GET", "/api/v1/auth/me"
			var body *bytes.Reader = bytes.NewReader(nil)
			if i%2 == 1 {
				method, path = "PATCH", "/api/v1/auth/profile"
				body = bytes.NewReader([]byte(`{"fullName":"Thandi Mokoena"}`))
			}
			req, _ := http.NewRequest(method, h.srv.URL+path, body)
			if method != "GET" {
				req.Header.Set("Content-Type", "application/json")
				req.Header.Set("X-CSRF-Token", h.csrf)
			}
			for _, c := range kept {
				req.AddCookie(c)
			}
			res, err := h.client.Do(req)
			if err != nil {
				codes[i] = -1
				return
			}
			defer res.Body.Close()
			codes[i] = res.StatusCode
			sets[i] = res.Cookies()
		}(i)
	}
	wg.Wait()
	for i, c := range codes {
		if c != 200 {
			t.Fatalf("parallel request %d = %d, want 200", i, c)
		}
	}
	// Whichever response the browser stored last, the next visit still works.
	for i, set := range sets {
		h.cookie = append([]*http.Cookie(nil), kept...)
		for _, c := range set {
			if strings.Contains(c.Name, "access") || strings.Contains(c.Name, "refresh") {
				h.cookie = append(h.cookie, c)
			}
		}
		if st := meStatus(h); st != 200 {
			t.Fatalf("after storing response %d, /me = %d", i, st)
		}
	}
}

func TestLastingLoginLostRenewalResponseKeepsLogin(t *testing.T) {
	h, clk := lastingHarness(t)
	h.signup("Thandi Mokoena", "thandi@example.co.za", "0717772233")
	h.verifyBoth("thandi@example.co.za", "+27717772233")
	saved := append([]*http.Cookie(nil), h.cookie...)
	clk.advance(5 * day)
	dropAccess(h)
	if st := meStatus(h); st != 200 {
		t.Fatal("renew")
	}
	// The response never reached the browser: it still has the old cookies.
	h.cookie = saved
	clk.advance(9 * day)
	dropAccess(h)
	if st := meStatus(h); st != 200 {
		t.Fatalf("retry after lost renewal response /me = %d, want 200", st)
	}
}

func TestLastingLoginIsNotFreshProof(t *testing.T) {
	h, clk := lastingHarness(t)
	h.signup("Owner One", "owner1@example.com", "0821110001")
	h.verifyBoth("owner1@example.com", "+27821110001")
	clk.advance(60 * day)
	dropAccess(h)
	st, b, _ := h.do("GET", "/api/v1/auth/me", nil)
	if st != 200 {
		t.Fatalf("me %d", st)
	}
	if b["passwordProof"] == "email_link" {
		t.Fatalf("long-lived password session counted as email-link proof: %v", b)
	}
	if st, b, _ := h.do("POST", "/api/v1/auth/password", map[string]any{"password": "another long password"}); st == 200 {
		t.Fatalf("password change without proof succeeded: %v", b)
	}
}

func TestLastingLoginPending2FAKeepsSessionCookies(t *testing.T) {
	h, _ := lastingHarness(t)
	h.signup("Two Fa", "twofa@example.com", "0821110002")
	h.verifyBoth("twofa@example.com", "+27821110002")
	secret := h.enable2FA()
	if st, _, _ := h.do("POST", "/api/v1/auth/logout", map[string]any{}); st != 200 {
		t.Fatal("logout")
	}
	h.refreshCSRF()
	st, b, _ := h.do("POST", "/api/v1/auth/login", map[string]string{"email": "twofa@example.com", "password": "correct horse battery"})
	if st != 200 || b["pending2fa"] != true {
		t.Fatalf("login %d %v", st, b)
	}
	if c := cookieNamed(h, "refresh"); c == nil || c.MaxAge != 0 {
		t.Fatalf("pending 2FA refresh cookie should stay a browser-session cookie, got %+v", c)
	}
	// Visiting while still pending does not make it lasting.
	_, _, _ = h.do("GET", "/api/v1/auth/me", nil)
	if c := cookieNamed(h, "refresh"); c == nil || c.MaxAge != 0 {
		t.Fatalf("pending 2FA refresh cookie became lasting, got %+v", c)
	}
	code, err := totp.GenerateCode(secret, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if st, b, _ := h.do("POST", "/api/v1/auth/2fa/login", map[string]string{"code": code}); st != 200 {
		t.Fatalf("2fa %d %v", st, b)
	}
	if c := cookieNamed(h, "refresh"); c == nil || c.MaxAge != want400 {
		t.Fatalf("after 2FA the refresh cookie should last 400 days, got %+v", c)
	}
}

var _ = auth.CookieTTL
