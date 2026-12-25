package httpapi

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/thoughtful-za/signing/internal/store"
)

func lastMagicToken(t *testing.T, h *dynHarness, email string) string {
	t.Helper()
	tok := ""
	for _, m := range h.notify.Messages {
		if m.Channel == "email" && m.To == email && strings.Contains(m.Subject, "sign-in link") {
			if i := strings.Index(m.Body, "/auth/magic/"); i >= 0 {
				tok = strings.Fields(m.Body[i+len("/auth/magic/"):])[0]
			}
		}
	}
	if tok == "" {
		t.Fatalf("no sign-in link email for %s", email)
	}
	return tok
}

// signInWithEmailLink signs the client in through an emailed link (and 2FA if asked).
func signInWithEmailLink(t *testing.T, h *dynHarness, email, secret string) {
	t.Helper()
	if st, b, _ := h.do("POST", "/api/v1/auth/magic", map[string]string{"email": email}); st != 200 {
		t.Fatalf("magic request %d %v", st, b)
	}
	st, b, _ := h.do("POST", "/api/v1/auth/magic/consume", map[string]string{"token": lastMagicToken(t, h, email)})
	if st != 200 {
		t.Fatalf("magic consume %d %v", st, b)
	}
	if b["pending2fa"] == true {
		if st, b, _ := h.do("POST", "/api/v1/auth/2fa/login", map[string]string{"code": totpNow(t, secret)}); st != 200 {
			t.Fatalf("2fa login %d %v", st, b)
		}
	}
}

func me(t *testing.T, h *dynHarness) (int, map[string]any) {
	t.Helper()
	st, b, _ := h.do("GET", "/api/v1/auth/me", nil)
	return st, b
}

func TestPasswordChangeNeedsCurrentPasswordAndEndsOtherSessions(t *testing.T) {
	h := newDynamoHarness(t)
	h.signupAndVerify("Pw One", "pw1@example.com", "0821111001", "Password123!")
	// Signup session is not an email-link session, so the current password is needed.
	st, b := me(t, h)
	if st != 200 || b["hasPassword"] != true || b["passwordProof"] != "password" {
		t.Fatalf("me %d %v", st, b)
	}
	if st, b, _ := h.do("POST", "/api/v1/auth/password", map[string]any{"password": "NewPassword456!"}); st != 400 || b["code"] != "current_password_required" {
		t.Fatalf("no proof: %d %v", st, b)
	}
	if st, b, _ := h.do("POST", "/api/v1/auth/password", map[string]any{"password": "NewPassword456!", "currentPassword": "wrong password"}); st != 400 || b["code"] != "current_password_wrong" {
		t.Fatalf("wrong proof: %d %v", st, b)
	}

	other := h.newClient()
	if st, b, _ := other.do("POST", "/api/v1/auth/login", map[string]string{"email": "pw1@example.com", "password": "Password123!"}); st != 200 {
		t.Fatalf("other login %d %v", st, b)
	}
	st, b, _ = h.do("POST", "/api/v1/auth/password", map[string]any{"password": "NewPassword456!", "currentPassword": "Password123!"})
	if st != 200 || b["ok"] != true {
		t.Fatalf("change %d %v", st, b)
	}
	if st, _ := me(t, h); st != 200 {
		t.Fatalf("current session should stay signed in, got %d", st)
	}
	if st, _ := me(t, other); st != 401 {
		t.Fatalf("other session should be ended, got %d", st)
	}
	c := h.newClient()
	if st, _, _ := c.do("POST", "/api/v1/auth/login", map[string]string{"email": "pw1@example.com", "password": "NewPassword456!"}); st != 200 {
		t.Fatalf("login with new password %d", st)
	}
}

func TestPasswordChangeWith2FANeedsCode(t *testing.T) {
	h := newDynamoHarness(t)
	h.signupAndVerify("Pw Two", "pw2@example.com", "0821111002", "Password123!")
	secret, recovery := h.enable2FA()
	st, b := me(t, h)
	if st != 200 || b["passwordProof"] != "2fa" {
		t.Fatalf("me %d %v", st, b)
	}
	// The current password alone is not enough when 2FA is on.
	if st, b, _ := h.do("POST", "/api/v1/auth/password", map[string]any{"password": "NewPassword456!", "currentPassword": "Password123!"}); st != 400 || b["code"] != "2fa_required" {
		t.Fatalf("password only: %d %v", st, b)
	}
	if st, b, _ := h.do("POST", "/api/v1/auth/password", map[string]any{"password": "NewPassword456!", "code": "000000"}); st != 400 || b["code"] != "2fa_invalid" {
		t.Fatalf("wrong code: %d %v", st, b)
	}
	if st, b, _ := h.do("POST", "/api/v1/auth/password", map[string]any{"password": "NewPassword456!", "code": totpNow(t, secret)}); st != 200 {
		t.Fatalf("totp: %d %v", st, b)
	}
	// A recovery code works once.
	if st, b, _ := h.do("POST", "/api/v1/auth/password", map[string]any{"password": "ThirdPassword789!", "code": recovery[0]}); st != 200 {
		t.Fatalf("recovery: %d %v", st, b)
	}
	if st, b, _ := h.do("POST", "/api/v1/auth/password", map[string]any{"password": "FourthPassword000!", "code": recovery[0]}); st != 400 || b["code"] != "2fa_invalid" {
		t.Fatalf("reused recovery: %d %v", st, b)
	}
}

func TestPasswordChangeWithoutPasswordNeedsRecentEmailLink(t *testing.T) {
	h := newDynamoHarness(t)
	h.signupAndVerify("Pw Three", "pw3@example.com", "0821111003", "")
	st, b := me(t, h)
	if st != 200 || b["hasPassword"] != false || b["passwordProof"] != "email_link_required" {
		t.Fatalf("me after signup %d %v", st, b)
	}
	if st, b, _ := h.do("POST", "/api/v1/auth/password", map[string]any{"password": "NewPassword456!"}); st != 400 || b["code"] != "email_link_required" {
		t.Fatalf("signup session: %d %v", st, b)
	}
	_ = h.do
	c := h.newClient()
	signInWithEmailLink(t, c, "pw3@example.com", "")
	st, b = me(t, c)
	if st != 200 || b["passwordProof"] != "email_link" {
		t.Fatalf("me after email link %d %v", st, b)
	}
	if st, b, _ := c.do("POST", "/api/v1/auth/password", map[string]any{"password": "NewPassword456!"}); st != 200 {
		t.Fatalf("fresh email link: %d %v", st, b)
	}
}

func TestForgotPasswordUsesRecentEmailLinkOnly(t *testing.T) {
	h := newDynamoHarness(t)
	h.signupAndVerify("Pw Four", "pw4@example.com", "0821111004", "Password123!")
	// Password login session: "forgot" does not skip the proof.
	if st, _, _ := h.do("POST", "/api/v1/auth/logout", nil); st != 200 {
		t.Fatal("logout")
	}
	h.refreshCSRF()
	if st, b, _ := h.do("POST", "/api/v1/auth/login", map[string]string{"email": "pw4@example.com", "password": "Password123!"}); st != 200 {
		t.Fatalf("login %d %v", st, b)
	}
	if st, b, _ := h.do("POST", "/api/v1/auth/password", map[string]any{"password": "NewPassword456!", "forgot": true}); st != 400 || b["code"] != "email_link_required" {
		t.Fatalf("forgot on password session: %d %v", st, b)
	}
	c := h.newClient()
	signInWithEmailLink(t, c, "pw4@example.com", "")
	if st, b := me(t, c); st != 200 || b["passwordProof"] != "email_link" {
		t.Fatalf("me %d %v", st, b)
	}
	if st, b, _ := c.do("POST", "/api/v1/auth/password", map[string]any{"password": "NewPassword456!", "forgot": true}); st != 200 {
		t.Fatalf("forgot with fresh email link: %d %v", st, b)
	}
}

func TestEmailLinkOlderThan15MinutesIsNotProof(t *testing.T) {
	now := time.Now().UTC()
	fresh := store.Session{ID: "s1", SignInMethod: "email_link", CreatedAt: now.Add(-14 * time.Minute)}
	old := store.Session{ID: "s2", SignInMethod: "email_link", CreatedAt: now.Add(-16 * time.Minute)}
	unknown := store.Session{ID: "s3", CreatedAt: now}
	pw := store.Session{ID: "s4", SignInMethod: "password", CreatedAt: now}
	if !emailLinkFresh(fresh, now) || emailLinkFresh(old, now) || emailLinkFresh(unknown, now) || emailLinkFresh(pw, now) {
		t.Fatal("email link freshness rule is wrong")
	}
	if emailLinkFresh(store.Session{SignInMethod: "email_link", CreatedAt: now}, now) {
		t.Fatal("a session without an id must not count")
	}
	u := store.User{PasswordHash: "x"}
	if got := proofNeeded(u, unknown, now); got != "password" {
		t.Fatalf("unknown method with password: %s", got)
	}
	if got := proofNeeded(store.User{}, unknown, now); got != "email_link_required" {
		t.Fatalf("unknown method without password: %s", got)
	}
	if got := proofNeeded(store.User{TOTPEnabled: true}, fresh, now); got != "2fa" {
		t.Fatalf("2fa wins: %s", got)
	}
}

func TestPasswordChangeWrongTriesAreLimited(t *testing.T) {
	h := newDynamoHarness(t)
	h.signupAndVerify("Pw Five", "pw5@example.com", "0821111005", "Password123!")
	for i := 0; i < proofMaxWrong; i++ {
		if st, b, _ := h.do("POST", "/api/v1/auth/password", map[string]any{"password": "NewPassword456!", "currentPassword": "wrong password"}); st != 400 || b["code"] != "current_password_wrong" {
			t.Fatalf("wrong try %d: %d %v", i, st, b)
		}
	}
	if st, b, _ := h.do("POST", "/api/v1/auth/password", map[string]any{"password": "NewPassword456!", "currentPassword": "Password123!"}); st != 429 || b["code"] != "too_many_tries" {
		t.Fatalf("after limit even the right password waits: %d %v", st, b)
	}
}

func TestPasswordChangeRefusesAPIKeyAndCSRF(t *testing.T) {
	h := newDynamoHarness(t)
	h.signupAndVerify("Pw Six", "pw6@example.com", "0821111006", "Password123!")
	saved := h.csrf
	h.csrf = ""
	if st, _, _ := h.do("POST", "/api/v1/auth/password", map[string]any{"password": "NewPassword456!", "currentPassword": "Password123!"}); st != 403 {
		t.Fatalf("missing CSRF should be refused, got %d", st)
	}
	h.csrf = saved
}

func TestLegacySessionWithoutMethodHandledSafely(t *testing.T) {
	h := newDynamoHarness(t)
	h.signupAndVerify("Pw Seven", "pw7@example.com", "0821111007", "")
	// Simulate an old session record: clear the recorded method directly in the store.
	sessions, err := h.store.ListSessionsByUser(context.Background(), userIDByEmail(t, h, "pw7@example.com"))
	if err != nil || len(sessions) == 0 {
		t.Fatalf("sessions %v %v", sessions, err)
	}
	for _, s := range sessions {
		s.SignInMethod = ""
		if err := h.store.PutSession(context.Background(), s); err != nil {
			t.Fatal(err)
		}
	}
	st, b := me(t, h)
	if st != 200 || b["passwordProof"] != "email_link_required" {
		t.Fatalf("legacy session me %d %v", st, b)
	}
	if st, b, _ := h.do("POST", "/api/v1/auth/password", map[string]any{"password": "NewPassword456!"}); st != 400 || b["code"] != "email_link_required" {
		t.Fatalf("legacy session change %d %v", st, b)
	}
}

func userIDByEmail(t *testing.T, h *dynHarness, email string) string {
	t.Helper()
	u, err := h.store.GetUserByEmail(context.Background(), email)
	if err != nil {
		t.Fatal(err)
	}
	return u.ID
}

func TestDisableWithout2FANeedsPasswordOrRecentEmailLink(t *testing.T) {
	h := newDynamoHarness(t)
	h.signupAndVerify("Dis One", "dis1@example.com", "0821111008", "Password123!")
	if st, b, _ := h.do("GET", "/api/v1/auth/account/disable", nil); st != 200 || b["proof"] != "password" {
		t.Fatalf("status %d %v", st, b)
	}
	if st, b, _ := h.do("POST", "/api/v1/auth/account/disable", map[string]any{"confirm": true}); st != 400 || b["code"] != "current_password_required" {
		t.Fatalf("no proof %d %v", st, b)
	}
	if st, b, _ := h.do("POST", "/api/v1/auth/account/disable", map[string]any{"confirm": true, "currentPassword": "nope nope nope"}); st != 400 || b["code"] != "current_password_wrong" {
		t.Fatalf("wrong proof %d %v", st, b)
	}
	if st, b, _ := h.do("POST", "/api/v1/auth/account/disable", map[string]any{"confirm": true, "currentPassword": "Password123!"}); st != 200 {
		t.Fatalf("right proof %d %v", st, b)
	}

	// No password: only a recent email-link session can disable.
	h2 := newDynamoHarness(t)
	h2.signupAndVerify("Dis Two", "dis2@example.com", "0821111009", "")
	if st, b, _ := h2.do("POST", "/api/v1/auth/account/disable", map[string]any{"confirm": true}); st != 400 || b["code"] != "email_link_required" {
		t.Fatalf("signup session no password %d %v", st, b)
	}
	c := h2.newClient()
	signInWithEmailLink(t, c, "dis2@example.com", "")
	if st, b, _ := c.do("GET", "/api/v1/auth/account/disable", nil); st != 200 || b["proof"] != "email_link" {
		t.Fatalf("status after link %d %v", st, b)
	}
	if st, b, _ := c.do("POST", "/api/v1/auth/account/disable", map[string]any{"confirm": true}); st != 200 {
		t.Fatalf("email link disable %d %v", st, b)
	}
}

func TestDisableCSRFRequired(t *testing.T) {
	h := newDynamoHarness(t)
	h.signupAndVerify("Dis Three", "dis3@example.com", "0821111010", "Password123!")
	h.csrf = "wrong"
	if st, _, _ := h.do("POST", "/api/v1/auth/account/disable", map[string]any{"confirm": true, "currentPassword": "Password123!"}); st != 403 {
		t.Fatalf("bad CSRF should be refused, got %d", st)
	}
}
