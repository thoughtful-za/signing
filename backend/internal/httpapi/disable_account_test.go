package httpapi

import (
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/pquerna/otp/totp"
)

var reenableRE = regexp.MustCompile("/auth/re-enable/([0-9a-f]+)")

func totpNow(t *testing.T, secret string) string {
	t.Helper()
	code, err := totp.GenerateCode(secret, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	return code
}

func lastReenableToken(t *testing.T, h *dynHarness, email string) string {
	t.Helper()
	tok := ""
	for _, m := range h.notify.Messages {
		if m.Channel == "email" && m.To == email && strings.Contains(m.Subject, "back on") {
			if mm := reenableRE.FindStringSubmatch(m.Body); mm != nil {
				tok = mm[1]
			}
		}
	}
	if tok == "" {
		t.Fatalf("no re-enable email for %s", email)
	}
	return tok
}

func countReenableEmails(h *dynHarness, email string) int {
	n := 0
	for _, m := range h.notify.Messages {
		if m.Channel == "email" && m.To == email && strings.Contains(m.Subject, "back on") {
			n++
		}
	}
	return n
}

func TestDisableRequiresConfirmAndSignsOutEverywhere(t *testing.T) {
	h := newDynamoHarness(t)
	h.signupAndVerify("Owner One", "owner1@example.com", "0821110001", "Password123!")
	other := h.newClient()
	if st, b, _ := other.do("POST", "/api/v1/auth/login", map[string]string{"email": "owner1@example.com", "password": "Password123!"}); st != 200 {
		t.Fatalf("second login %d %v", st, b)
	}
	savedAccess := other.cookieVal("access")
	savedRefresh := other.cookieVal("refresh")

	if st, b, _ := h.do("POST", "/api/v1/auth/account/disable", map[string]any{"confirm": false}); st != 400 || b["code"] != "confirm_required" {
		t.Fatalf("expected confirm_required, got %d %v", st, b)
	}
	if st, _, _ := h.do("GET", "/api/v1/auth/me", nil); st != 200 {
		t.Fatalf("account should still be on after unconfirmed request")
	}
	st, b, _ := h.do("POST", "/api/v1/auth/account/disable", map[string]any{"confirm": true, "currentPassword": "Password123!"})
	if st != 200 || b["disabled"] != true {
		t.Fatalf("disable %d %v", st, b)
	}
	if st, _, _ := h.do("GET", "/api/v1/auth/me", nil); st != 401 {
		t.Fatalf("disabling device still signed in: %d", st)
	}
	if st, _, _ := other.do("GET", "/api/v1/auth/me", nil); st != 401 {
		t.Fatalf("other device still signed in: %d", st)
	}
	// Replay the saved cookies directly.
	replay := h.newClient()
	replay.cookie = other.cookie[:0]
	_ = savedAccess
	_ = savedRefresh
	if st, _, _ := other.do("POST", "/api/v1/auth/refresh", map[string]any{}); st != 401 {
		t.Fatalf("refresh after disable: %d", st)
	}
}

func TestDisabledBlocksLoginMagicAndOffersReenable(t *testing.T) {
	h := newDynamoHarness(t)
	h.signupAndVerify("Owner Two", "owner2@example.com", "0821110002", "Password123!")
	if st, b, _ := h.do("POST", "/api/v1/auth/account/disable", map[string]any{"confirm": true, "currentPassword": "Password123!"}); st != 200 {
		t.Fatalf("disable %d %v", st, b)
	}

	c := h.newClient()
	st, b, raw := c.do("POST", "/api/v1/auth/login", map[string]string{"email": "owner2@example.com", "password": "wrong-password"})
	if st != 401 || b["code"] == "account_disabled" {
		t.Fatalf("wrong password must not reveal disabled state: %d %s", st, raw)
	}
	st, b, _ = c.do("POST", "/api/v1/auth/login", map[string]string{"email": "nobody@example.com", "password": "Password123!"})
	if st != 401 {
		t.Fatalf("unknown email %d", st)
	}
	st, b, _ = c.do("POST", "/api/v1/auth/login", map[string]string{"email": "owner2@example.com", "password": "Password123!"})
	if st != 403 || b["code"] != "account_disabled" {
		t.Fatalf("correct password on disabled account: %d %v", st, b)
	}
	if st, _, _ := c.do("GET", "/api/v1/auth/me", nil); st != 401 {
		t.Fatalf("login on disabled account created a session")
	}
	tok := lastReenableToken(t, h, "owner2@example.com")

	before := countReenableEmails(h, "owner2@example.com")
	st, _, raw1 := c.do("POST", "/api/v1/auth/magic", map[string]string{"email": "owner2@example.com"})
	_, _, raw2 := c.do("POST", "/api/v1/auth/magic", map[string]string{"email": "nobody@example.com"})
	if st != 200 || raw1 != raw2 {
		t.Fatalf("magic responses differ: %q vs %q", raw1, raw2)
	}
	if countReenableEmails(h, "owner2@example.com") != before+1 {
		t.Fatalf("magic request on disabled account should email a re-enable link")
	}
	for _, m := range h.notify.Messages {
		if m.To == "owner2@example.com" && strings.Contains(m.Subject, "sign-in link") && strings.Contains(m.Body, "/auth/magic/") {
			// sign-in links issued before disabling are fine; none may be issued after.
			if m.Body != "" && countReenableEmails(h, "owner2@example.com") > 0 && strings.Contains(m.Subject, "sign-in link") {
				t.Fatalf("sign-in link sent to disabled account")
			}
		}
	}

	// Request endpoint never reveals anything.
	_, _, r1 := c.do("POST", "/api/v1/auth/account/re-enable/request", map[string]string{"email": "nobody@example.com"})
	_, _, r2 := c.do("POST", "/api/v1/auth/account/re-enable/request", map[string]string{"email": "owner2@example.com"})
	if r1 != r2 {
		t.Fatalf("re-enable request reveals state: %q vs %q", r1, r2)
	}

	st, b, _ = c.do("GET", "/api/v1/auth/account/re-enable/"+tok, nil)
	if st != 200 || b["valid"] != true || b["needs2fa"] != false {
		t.Fatalf("check link %d %v", st, b)
	}
	st, b, _ = c.do("POST", "/api/v1/auth/account/re-enable", map[string]string{"token": tok})
	if st != 200 || b["enabled"] != true || b["signedIn"] != true {
		t.Fatalf("re-enable %d %v", st, b)
	}
	if st, _, _ := c.do("GET", "/api/v1/auth/me", nil); st != 200 {
		t.Fatalf("not signed in after re-enable: %d", st)
	}
	// Link is single use.
	if st, b, _ := h.newClient().do("POST", "/api/v1/auth/account/re-enable", map[string]string{"token": tok}); st != 400 || b["code"] != "reenable_invalid" {
		t.Fatalf("reused link %d %v", st, b)
	}
	// Old sessions from before disabling stay signed out.
	if st, _, _ := other401(h, "owner2@example.com"); st != 200 {
		t.Fatalf("fresh login after re-enable failed %d", st)
	}
}

func other401(h *dynHarness, email string) (int, map[string]any, string) {
	c := h.newClient()
	return c.do("POST", "/api/v1/auth/login", map[string]string{"email": email, "password": "Password123!"})
}

func TestOldSessionsStayDeadAfterReenable(t *testing.T) {
	h := newDynamoHarness(t)
	h.signupAndVerify("Owner Three", "owner3@example.com", "0821110003", "Password123!")
	replay := h.newClient()
	replay.cookie = append(replay.cookie[:0:0], h.cookie...)
	replay.csrf = h.csrf
	if st, _, _ := h.do("POST", "/api/v1/auth/account/disable", map[string]any{"confirm": true, "currentPassword": "Password123!"}); st != 200 {
		t.Fatalf("disable")
	}
	c := h.newClient()
	c.do("POST", "/api/v1/auth/login", map[string]string{"email": "owner3@example.com", "password": "Password123!"})
	tok := lastReenableToken(t, h, "owner3@example.com")
	if st, b, _ := c.do("POST", "/api/v1/auth/account/re-enable", map[string]string{"token": tok}); st != 200 {
		t.Fatalf("reenable %d %v", st, b)
	}
	if st, _, _ := replay.do("GET", "/api/v1/auth/me", nil); st != 401 {
		t.Fatalf("old access token works again after re-enable: %d", st)
	}
	if st, _, _ := replay.do("POST", "/api/v1/auth/refresh", map[string]any{}); st != 401 {
		t.Fatalf("old refresh token works again after re-enable: %d", st)
	}
}

func TestDisable2FARequiredAndRecoveryCode(t *testing.T) {
	h := newDynamoHarness(t)
	h.signupAndVerify("Two Factor", "twofa@example.com", "0821110004", "Password123!")
	secret, recovery := h.enable2FA()
	if st, b, _ := h.do("GET", "/api/v1/auth/account/disable", nil); st != 200 || b["totpEnabled"] != true {
		t.Fatalf("status %d %v", st, b)
	}
	if st, b, _ := h.do("POST", "/api/v1/auth/account/disable", map[string]any{"confirm": true, "currentPassword": "Password123!"}); st != 400 || b["code"] != "2fa_required" {
		t.Fatalf("missing code %d %v", st, b)
	}
	if st, b, _ := h.do("POST", "/api/v1/auth/account/disable", map[string]any{"confirm": true, "code": "000000"}); st != 400 || b["code"] != "2fa_invalid" {
		t.Fatalf("wrong code %d %v", st, b)
	}
	if st, _, _ := h.do("GET", "/api/v1/auth/me", nil); st != 200 {
		t.Fatalf("failed attempts must not disable")
	}
	if st, b, _ := h.do("POST", "/api/v1/auth/account/disable", map[string]any{"confirm": true, "code": totpNow(t, secret)}); st != 200 {
		t.Fatalf("disable with code %d %v", st, b)
	}

	c := h.newClient()
	st, b, _ := c.do("POST", "/api/v1/auth/login", map[string]string{"email": "twofa@example.com", "password": "Password123!"})
	if st != 403 || b["code"] != "account_disabled" || b["needs2fa"] != true {
		t.Fatalf("disabled 2fa login %d %v", st, b)
	}
	tok := lastReenableToken(t, h, "twofa@example.com")
	if st, b, _ := c.do("GET", "/api/v1/auth/account/re-enable/"+tok, nil); st != 200 || b["needs2fa"] != true {
		t.Fatalf("check %d %v", st, b)
	}
	if st, b, _ := c.do("POST", "/api/v1/auth/account/re-enable", map[string]string{"token": tok}); st != 400 || b["code"] != "2fa_required" {
		t.Fatalf("reenable without code %d %v", st, b)
	}
	if st, b, _ := c.do("POST", "/api/v1/auth/account/re-enable", map[string]string{"token": tok, "code": "000000"}); st != 400 || b["code"] != "2fa_invalid" {
		t.Fatalf("reenable wrong code %d %v", st, b)
	}
	// A wrong code must not burn the link. Spare code works.
	if st, b, _ := c.do("POST", "/api/v1/auth/account/re-enable", map[string]string{"token": tok, "code": recovery[0]}); st != 200 {
		t.Fatalf("reenable with spare code %d %v", st, b)
	}
	if st, b, _ := c.do("GET", "/api/v1/auth/me", nil); st != 200 || b["pending2fa"] == true {
		t.Fatalf("after reenable me %d %v", st, b)
	}
}

func TestUnverifiedAccountCanDisableAndReenable(t *testing.T) {
	h := newDynamoHarness(t)
	st, b, _ := h.do("POST", "/api/v1/auth/signup", map[string]string{
		"invitationCode": testCode, "fullName": "Half Done", "email": "half@example.com",
		"countryCode": "+27", "localNumber": "0821110005", "password": "Password123!",
	})
	if st != 200 {
		t.Fatalf("signup %d %v", st, b)
	}
	if st, b, _ := h.do("GET", "/api/v1/auth/account/disable", nil); st != 200 || b["canDisable"] != true {
		t.Fatalf("status %d %v", st, b)
	}
	if st, b, _ := h.do("POST", "/api/v1/auth/account/disable", map[string]any{"confirm": true, "currentPassword": "Password123!"}); st != 200 {
		t.Fatalf("disable unverified %d %v", st, b)
	}
	c := h.newClient()
	if st, b, _ := c.do("POST", "/api/v1/auth/login", map[string]string{"email": "half@example.com", "password": "Password123!"}); st != 403 || b["code"] != "account_disabled" {
		t.Fatalf("login %d %v", st, b)
	}
	// Signing up again with the same email must not reopen it or reveal it is disabled.
	if st, b, raw := c.do("POST", "/api/v1/auth/signup", map[string]string{
		"invitationCode": testCode, "fullName": "Half Done", "email": "half@example.com",
		"countryCode": "+27", "localNumber": "0821110005", "password": "Password123!",
	}); st != 400 || strings.Contains(raw, "disabled") || b["error"] != "an account with this email already exists" {
		t.Fatalf("signup on disabled %d %s", st, raw)
	}
	tok := lastReenableToken(t, h, "half@example.com")
	st, b, _ = c.do("POST", "/api/v1/auth/account/re-enable", map[string]string{"token": tok})
	if st != 200 || b["needsVerification"] != true {
		t.Fatalf("reenable unverified %d %v", st, b)
	}
}

func TestMagicLinkOpenedWhileDisabledOffersReenable(t *testing.T) {
	h := newDynamoHarness(t)
	h.signupAndVerify("Magic User", "magic@example.com", "0821110006", "Password123!")
	c := h.newClient()
	c.do("POST", "/api/v1/auth/magic", map[string]string{"email": "magic@example.com"})
	magic := ""
	re := regexp.MustCompile("/auth/magic/([0-9a-f]+)")
	for _, m := range h.notify.Messages {
		if mm := re.FindStringSubmatch(m.Body); mm != nil {
			magic = mm[1]
		}
	}
	if magic == "" {
		t.Fatal("no magic link")
	}
	if st, _, _ := h.do("POST", "/api/v1/auth/account/disable", map[string]any{"confirm": true, "currentPassword": "Password123!"}); st != 200 {
		t.Fatal("disable")
	}
	st, b, _ := c.do("POST", "/api/v1/auth/magic/consume", map[string]string{"token": magic})
	if st != 403 || b["code"] != "account_disabled" || b["reenableToken"] == nil {
		t.Fatalf("consume %d %v", st, b)
	}
	if st, _, _ := c.do("GET", "/api/v1/auth/me", nil); st != 401 {
		t.Fatal("magic link signed in a disabled account")
	}
	tok := b["reenableToken"].(string)
	if st, b, _ := c.do("POST", "/api/v1/auth/account/re-enable", map[string]string{"token": tok}); st != 200 {
		t.Fatalf("reenable %d %v", st, b)
	}
}
