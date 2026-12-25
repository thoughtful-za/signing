package httpapi

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/pquerna/otp/totp"
	"github.com/thoughtful-za/signing/internal/config"
	"github.com/thoughtful-za/signing/internal/crypto"
	"github.com/thoughtful-za/signing/internal/notify"
	"github.com/thoughtful-za/signing/internal/signing"
	"github.com/thoughtful-za/signing/internal/store"
)

type dynHarness struct {
	t      *testing.T
	srv    *httptest.Server
	store  *store.Dynamo
	notify *notify.Memory
	client *http.Client
	csrf   string
	cookie []*http.Cookie
}

func newDynamoHarness(t *testing.T) *dynHarness {
	t.Helper()
	st := store.NewFakeDynamo()
	n := notify.NewMemory()
	signer, err := signing.NewLocalSigner()
	if err != nil {
		t.Fatal(err)
	}
	cfg := config.Config{
		PublicOrigin:    "http://signing.test",
		SignupCodeSalt:  "test-salt",
		SignupCodeHash:  crypto.HashSignupCode("test-salt", testCode),
		SessionSecret:   "test-session",
		OTPPepper:       "test-pepper",
		TOTPKey:         "test-totp-key",
		CookieSecure:    false,
		LocalMode:       true,
		RateSignupLimit: 100,
		RateSignLimit:   100,
		RateSealLimit:   100,
	}
	h := &dynHarness{t: t, store: st, notify: n, client: &http.Client{}}
	h.srv = httptest.NewServer(New(cfg, st, n, signer).Handler())
	t.Cleanup(h.srv.Close)
	h.refreshCSRF()
	return h
}

func (h *dynHarness) newClient() *dynHarness {
	c := &dynHarness{t: h.t, srv: h.srv, store: h.store, notify: h.notify, client: &http.Client{}}
	c.refreshCSRF()
	return c
}

func (h *dynHarness) refreshCSRF() {
	res, err := h.client.Get(h.srv.URL + "/api/v1/auth/csrf")
	if err != nil {
		h.t.Fatal(err)
	}
	defer res.Body.Close()
	h.capture(res)
	var body map[string]string
	_ = json.NewDecoder(res.Body).Decode(&body)
	h.csrf = body["csrf"]
}

func (h *dynHarness) capture(res *http.Response) {
	for _, c := range res.Cookies() {
		replaced := false
		for i, old := range h.cookie {
			if old.Name == c.Name {
				h.cookie[i] = c
				replaced = true
			}
		}
		if !replaced {
			h.cookie = append(h.cookie, c)
		}
		if strings.Contains(c.Name, "csrf") {
			h.csrf = c.Value
		}
	}
}

func (h *dynHarness) cookieVal(substr string) string {
	for _, c := range h.cookie {
		if strings.Contains(c.Name, substr) {
			return c.Value
		}
	}
	return ""
}

func (h *dynHarness) doWithHeader(method, path string, body any, hdrKey, hdrVal string) (int, map[string]any, string) {
	h.t.Helper()
	var rdr *bytes.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rdr = bytes.NewReader(b)
	} else {
		rdr = bytes.NewReader(nil)
	}
	req, err := http.NewRequest(method, h.srv.URL+path, rdr)
	if err != nil {
		h.t.Fatal(err)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if hdrKey != "" {
		req.Header.Set(hdrKey, hdrVal)
	}
	if method != http.MethodGet {
		req.Header.Set("X-CSRF-Token", h.csrf)
	}
	for _, c := range h.cookie {
		req.AddCookie(c)
	}
	res, err := h.client.Do(req)
	if err != nil {
		h.t.Fatal(err)
	}
	defer res.Body.Close()
	h.capture(res)
	var raw bytes.Buffer
	_, _ = raw.ReadFrom(res.Body)
	var parsed map[string]any
	_ = json.Unmarshal(raw.Bytes(), &parsed)
	return res.StatusCode, parsed, raw.String()
}

func (h *dynHarness) do(method, path string, body any) (int, map[string]any, string) {
	h.t.Helper()
	var rdr *bytes.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rdr = bytes.NewReader(b)
	} else {
		rdr = bytes.NewReader(nil)
	}
	req, err := http.NewRequest(method, h.srv.URL+path, rdr)
	if err != nil {
		h.t.Fatal(err)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if method != http.MethodGet {
		req.Header.Set("X-CSRF-Token", h.csrf)
	}
	for _, c := range h.cookie {
		req.AddCookie(c)
	}
	res, err := h.client.Do(req)
	if err != nil {
		h.t.Fatal(err)
	}
	defer res.Body.Close()
	h.capture(res)
	var raw bytes.Buffer
	_, _ = raw.ReadFrom(res.Body)
	var parsed map[string]any
	_ = json.Unmarshal(raw.Bytes(), &parsed)
	return res.StatusCode, parsed, raw.String()
}

func (h *dynHarness) doKey(method, path, key string, body any) (int, map[string]any, string) {
	h.t.Helper()
	var rdr *bytes.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rdr = bytes.NewReader(b)
	} else {
		rdr = bytes.NewReader(nil)
	}
	req, err := http.NewRequest(method, h.srv.URL+path, rdr)
	if err != nil {
		h.t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer "+key)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	res, err := h.client.Do(req)
	if err != nil {
		h.t.Fatal(err)
	}
	defer res.Body.Close()
	var raw bytes.Buffer
	_, _ = raw.ReadFrom(res.Body)
	var parsed map[string]any
	_ = json.Unmarshal(raw.Bytes(), &parsed)
	return res.StatusCode, parsed, raw.String()
}

func (h *dynHarness) signupAndVerify(name, email, local, password string) {
	h.t.Helper()
	status, body, _ := h.do("POST", "/api/v1/auth/signup", map[string]string{
		"invitationCode": testCode, "fullName": name, "email": email,
		"countryCode": "+27", "localNumber": local, "password": password,
	})
	if status != 200 {
		h.t.Fatalf("signup %d %v", status, body)
	}
	phone := "+27" + strings.TrimPrefix(local, "0")
	eCode := h.notify.LastEmailOTP(email)
	wCode := h.notify.LastPhoneOTP(phone)
	if st, b, _ := h.do("POST", "/api/v1/auth/otp/email/verify", map[string]string{"code": eCode}); st != 200 {
		h.t.Fatalf("email verify %d %v", st, b)
	}
	if st, b, _ := h.do("POST", "/api/v1/auth/otp/whatsapp/verify", map[string]string{"code": wCode}); st != 200 {
		h.t.Fatalf("whatsapp verify %d %v", st, b)
	}
}

func (h *dynHarness) enable2FA() (secret string, recovery []string) {
	h.t.Helper()
	st, body, _ := h.do("POST", "/api/v1/auth/2fa/setup", map[string]any{})
	if st != 200 {
		h.t.Fatalf("2fa setup %d %v", st, body)
	}
	otpauth, _ := body["otpauth"].(string)
	if !strings.Contains(otpauth, "issuer=Signing.co.za") {
		h.t.Fatalf("expected issuer=Signing.co.za in otpauth URL, got %q", otpauth)
	}
	secret = body["secret"].(string)
	code, err := totp.GenerateCode(secret, time.Now())
	if err != nil {
		h.t.Fatal(err)
	}
	st, body, _ = h.do("POST", "/api/v1/auth/2fa/confirm", map[string]string{"code": code})
	if st != 200 {
		h.t.Fatalf("2fa confirm %d %v", st, body)
	}
	for _, v := range body["recoveryCodes"].([]any) {
		recovery = append(recovery, v.(string))
	}
	return secret, recovery
}

func TestDynamoFullAuth2FASessionFlow(t *testing.T) {
	h := newDynamoHarness(t)
	h.signupAndVerify("Thandi Mokoena", "thandi@example.co.za", "0717772233", "StrongPass!23")

	// Create Business without 2FA must fail with code 2fa_required.
	st, body, _ := h.do("POST", "/api/v1/businesses", map[string]any{"name": "Mokoena Advisory"})
	if st != 400 || body["code"] != "2fa_required" {
		t.Fatalf("expected 400 2fa_required, got %d %v", st, body)
	}

	// Password sign-in works against DynamoDB store.
	dev2 := h.newClient()
	st, body, _ = dev2.do("POST", "/api/v1/auth/login", map[string]string{
		"email": "thandi@example.co.za", "password": "StrongPass!23",
	})
	if st != 200 {
		t.Fatalf("password login failed: %d %v", st, body)
	}

	// Enable 2FA on dev1 and create business.
	secret, recovery := h.enable2FA()
	if len(recovery) != 8 {
		t.Fatalf("expected 8 recovery codes, got %d", len(recovery))
	}
	st, body, _ = h.do("POST", "/api/v1/businesses", map[string]any{"name": "Mokoena Advisory"})
	if st != 200 {
		t.Fatalf("create business with 2FA failed: %d %v", st, body)
	}

	// Login on dev3 -> Pending2FA session.
	dev3 := h.newClient()
	st, body, _ = dev3.do("POST", "/api/v1/auth/login", map[string]string{
		"email": "thandi@example.co.za", "password": "StrongPass!23",
	})
	if st != 200 || body["pending2fa"] != true {
		t.Fatalf("expected pending2fa=true on login: %d %v", st, body)
	}

	// While Pending2FA is true, only /me (without memberships), /2fa/login, and /logout work.
	st, body, _ = dev3.do("GET", "/api/v1/auth/me", nil)
	if st != 200 || body["pending2fa"] != true {
		t.Fatalf("me while pending2fa: %d %v", st, body)
	}
	if body["memberships"] != nil {
		t.Fatalf("me should not expose memberships while pending2fa: %v", body["memberships"])
	}
	for _, blocked := range []struct {
		method, path string
		payload      any
	}{
		{"POST", "/api/v1/auth/logout-all", map[string]any{}},
		{"POST", "/api/v1/auth/otp/email", map[string]any{}},
		{"POST", "/api/v1/auth/otp/whatsapp", map[string]any{"countryCode": "+27", "localNumber": "0711112222"}},
		{"POST", "/api/v1/invites/fake-tok/accept", map[string]any{}},
		{"GET", "/api/v1/businesses", nil},
		{"POST", "/api/v1/businesses", map[string]any{"name": "Blocked"}},
	} {
		st, body, _ = dev3.do(blocked.method, blocked.path, blocked.payload)
		if st != 403 || body["code"] != "2fa_pending" {
			t.Fatalf("%s %s while pending2fa should return 403 2fa_pending, got %d %v", blocked.method, blocked.path, st, body)
		}
	}

	// Complete 2FA with TOTP -> subsequent requests must immediately see Pending2FA=false.
	code, _ := totp.GenerateCode(secret, time.Now())
	st, body, _ = dev3.do("POST", "/api/v1/auth/2fa/login", map[string]string{"code": code})
	if st != 200 {
		t.Fatalf("2fa login failed: %d %v", st, body)
	}
	st, body, _ = dev3.do("GET", "/api/v1/businesses", nil)
	if st != 200 {
		t.Fatalf("businesses after 2fa login failed (stale ACCESS# Pending2FA?): %d %v", st, body)
	}

	// Recovery code single use.
	dev4 := h.newClient()
	st, _, _ = dev4.do("POST", "/api/v1/auth/login", map[string]string{
		"email": "thandi@example.co.za", "password": "StrongPass!23",
	})
	if st != 200 {
		t.Fatalf("dev4 login %d", st)
	}
	st, body, _ = dev4.do("POST", "/api/v1/auth/2fa/login", map[string]string{"code": recovery[0]})
	if st != 200 {
		t.Fatalf("recovery code first use failed: %d %v", st, body)
	}
	dev5 := h.newClient()
	_, _, _ = dev5.do("POST", "/api/v1/auth/login", map[string]string{
		"email": "thandi@example.co.za", "password": "StrongPass!23",
	})
	st, body, _ = dev5.do("POST", "/api/v1/auth/2fa/login", map[string]string{"code": recovery[0]})
	if st != 400 {
		t.Fatalf("reused recovery code should fail with 400, got %d %v", st, body)
	}

	// Single-session logout must immediately revoke both access and refresh tokens.
	savedCookies := append([]*http.Cookie(nil), dev4.cookie...)
	savedCSRF := dev4.csrf
	st, _, _ = dev4.do("POST", "/api/v1/auth/logout", map[string]any{})
	if st != 200 {
		t.Fatalf("logout %d", st)
	}
	dev4.cookie = savedCookies
	dev4.csrf = savedCSRF
	st, _, _ = dev4.do("GET", "/api/v1/businesses", nil)
	if st != 401 {
		t.Fatalf("logged-out access cookie still worked: %d", st)
	}
	st, _, _ = dev4.do("POST", "/api/v1/auth/refresh", map[string]any{})
	if st != 401 {
		t.Fatalf("logged-out refresh cookie still worked: %d", st)
	}

	// Refresh rotation & reuse detection must revoke the whole family.
	oldRefresh := dev3.cookieVal("refresh")
	st, _, _ = dev3.do("POST", "/api/v1/auth/refresh", map[string]any{})
	if st != 200 {
		t.Fatalf("refresh failed: %d", st)
	}
	req, _ := http.NewRequest("POST", h.srv.URL+"/api/v1/auth/refresh", bytes.NewReader([]byte("{}")))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-CSRF-Token", dev3.csrf)
	req.AddCookie(&http.Cookie{Name: "signing-csrf", Value: dev3.csrf})
	req.AddCookie(&http.Cookie{Name: "signing-refresh", Value: oldRefresh})
	res, err := dev3.client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != 401 {
		t.Fatalf("refresh reuse should return 401, got %d", res.StatusCode)
	}
	// New access token on dev3 must now be revoked too.
	st, _, _ = dev3.do("GET", "/api/v1/businesses", nil)
	if st != 401 {
		t.Fatalf("family revocation did not invalidate active access cookie: %d", st)
	}

	// Logout-all on dev1 must immediately revoke dev2.
	st, _, _ = h.do("POST", "/api/v1/auth/logout-all", map[string]any{})
	if st != 200 {
		t.Fatalf("logout-all %d", st)
	}
	st, _, _ = dev2.do("GET", "/api/v1/businesses", nil)
	if st != 401 {
		t.Fatalf("logout-all did not revoke dev2 access cookie: %d", st)
	}
}

func TestDynamoMagicLinkAndInviteSingleUse(t *testing.T) {
	h := newDynamoHarness(t)
	h.signupAndVerify("Thandi Mokoena", "thandi@example.co.za", "0717772233", "StrongPass!23")

	// Magic link single use.
	st, _, _ := h.do("POST", "/api/v1/auth/magic", map[string]string{"email": "thandi@example.co.za"})
	if st != 200 {
		t.Fatalf("magic issue %d", st)
	}
	var magicTok string
	for _, em := range h.notify.Messages {
		if idx := strings.Index(em.Body, "/auth/magic/"); idx >= 0 {
			magicTok = strings.TrimSpace(em.Body[idx+len("/auth/magic/"):])
		}
	}
	if magicTok == "" {
		t.Fatal("magic token not found in email")
	}
	c1 := h.newClient()
	st, body, _ := c1.do("POST", "/api/v1/auth/magic/consume", map[string]string{"token": magicTok})
	if st != 200 {
		t.Fatalf("first magic consume failed: %d %v", st, body)
	}
	c2 := h.newClient()
	st, body, _ = c2.do("POST", "/api/v1/auth/magic/consume", map[string]string{"token": magicTok})
	if st != 400 {
		t.Fatalf("second magic consume should fail with 400, got %d %v", st, body)
	}

	// Invite single use + 2FA gating on invite acceptance.
	h.enable2FA()
	st, body, _ = h.do("POST", "/api/v1/businesses", map[string]any{"name": "Mokoena Advisory"})
	if st != 200 {
		t.Fatalf("create biz %d %v", st, body)
	}
	bizID := body["business"].(map[string]any)["id"].(string)

	st, body, _ = h.do("POST", "/api/v1/businesses/"+bizID+"/invites", map[string]string{
		"email": "sipho@example.co.za", "name": "Sipho Dlamini", "title": "Operations Manager", "role": "Manager",
	})
	if st != 200 {
		t.Fatalf("invite %d %v", st, body)
	}
	invTok := body["token"].(string)

	sipho := h.newClient()
	sipho.signupAndVerify("Sipho Dlamini", "sipho@example.co.za", "0718881111", "StrongPass!23")

	// Without 2FA, accepting a Manager invite must fail with 2fa_required.
	st, body, _ = sipho.do("POST", "/api/v1/invites/"+invTok+"/accept", map[string]string{"title": "Operations Manager"})
	if st != 400 || body["code"] != "2fa_required" {
		t.Fatalf("Manager invite without 2FA should fail with 2fa_required, got %d %v", st, body)
	}

	sipho.enable2FA()
	st, body, _ = sipho.do("POST", "/api/v1/invites/"+invTok+"/accept", map[string]string{"title": "Operations Manager"})
	if st != 200 {
		t.Fatalf("first invite accept failed: %d %v", st, body)
	}
	// Second accept of same token must fail.
	st, body, _ = sipho.do("POST", "/api/v1/invites/"+invTok+"/accept", map[string]string{"title": "Operations Manager"})
	if st != 400 {
		t.Fatalf("reused invite token should fail with 400, got %d %v", st, body)
	}
}

func TestDynamoPINProtectionAndFailClosed(t *testing.T) {
	h := newDynamoHarness(t)
	h.signupAndVerify("Thandi Mokoena", "thandi@example.co.za", "0717772233", "StrongPass!23")
	h.enable2FA()
	st, body, _ := h.do("POST", "/api/v1/businesses", map[string]any{"name": "Mokoena Advisory"})
	if st != 200 {
		t.Fatalf("biz %d %v", st, body)
	}
	bizID := body["business"].(map[string]any)["id"].(string)

	st, body, _ = h.do("POST", "/api/v1/businesses/"+bizID+"/templates", map[string]any{
		"name": "NDA", "kind": "html", "bodyHtml": "<p>Confidential</p>",
	})
	if st != 200 {
		t.Fatalf("tmpl %d %v", st, body)
	}
	tmplID := body["template"].(map[string]any)["id"].(string)

	st, body, _ = h.do("POST", "/api/v1/businesses/"+bizID+"/packages", map[string]any{
		"name": "Client NDA", "templateIds": []string{tmplID}, "clientName": "Lerato", "pin": "4829",
	})
	if st != 200 {
		t.Fatalf("draft %d %v", st, body)
	}
	pkgID := body["package"].(map[string]any)["id"].(string)
	st, body, _ = h.do("POST", "/api/v1/businesses/"+bizID+"/packages/"+pkgID+"/send", map[string]any{})
	if st != 200 {
		t.Fatalf("send %d %v", st, body)
	}
	code := body["package"].(map[string]any)["shortCode"].(string)

	// Without PIN -> rejected.
	st, _, _ = h.do("GET", "/api/v1/sign/"+code, nil)
	if st != 400 {
		t.Fatalf("PIN-protected link opened without PIN: %d", st)
	}
	// URL query ?pin= must be rejected even with the right PIN.
	st, _, _ = h.do("GET", "/api/v1/sign/"+code+"?pin=4829", nil)
	if st != 400 {
		t.Fatalf("URL ?pin= query must be rejected, got %d", st)
	}
	// Wrong PIN header -> rejected.
	st, _, _ = h.doWithHeader("GET", "/api/v1/sign/"+code, nil, "X-Signing-Pin", "0000")
	if st != 400 {
		t.Fatalf("PIN-protected link opened with wrong PIN: %d", st)
	}
	// Correct PIN header -> opens.
	st, _, _ = h.doWithHeader("GET", "/api/v1/sign/"+code, nil, "X-Signing-Pin", "4829")
	if st != 200 {
		t.Fatalf("PIN-protected link failed with right PIN: %d", st)
	}

	// Fail closed if PINProtected is true and PINHash is missing.
	pkg, err := h.store.GetPackage(t.Context(), bizID, pkgID)
	if err != nil {
		t.Fatal(err)
	}
	pkg.PINHash = ""
	pkg.PINProtected = true
	if err := h.store.PutPackage(t.Context(), pkg); err != nil {
		t.Fatal(err)
	}
	st, _, _ = h.doWithHeader("GET", "/api/v1/sign/"+code, nil, "X-Signing-Pin", "4829")
	if st != 400 {
		t.Fatalf("lost PINHash must fail closed, got %d", st)
	}
}

func TestDynamoAPIKeyRevocationWebhookAnd2FAGating(t *testing.T) {
	h := newDynamoHarness(t)
	h.signupAndVerify("Thandi Mokoena", "thandi@example.co.za", "0717772233", "StrongPass!23")
	h.enable2FA()
	st, body, _ := h.do("POST", "/api/v1/businesses", map[string]any{"name": "Mokoena Advisory"})
	if st != 200 {
		t.Fatalf("biz %d %v", st, body)
	}
	bizID := body["business"].(map[string]any)["id"].(string)

	// Create API key, use it, revoke it, verify immediate 401.
	st, body, _ = h.do("POST", "/api/v1/businesses/"+bizID+"/apikeys", map[string]any{"name": "ERP", "role": "Admin"})
	if st != 200 {
		t.Fatalf("create key %d %v", st, body)
	}
	keyID := body["key"].(map[string]any)["id"].(string)
	secretKey := body["secret"].(string)

	st, _, _ = h.doKey("GET", "/api/v1/businesses/"+bizID, secretKey, nil)
	if st != 200 {
		t.Fatalf("active API key failed: %d", st)
	}
	st, _, _ = h.do("POST", "/api/v1/businesses/"+bizID+"/apikeys/"+keyID+"/revoke", map[string]any{})
	if st != 200 {
		t.Fatalf("revoke key %d", st)
	}
	st, _, _ = h.doKey("GET", "/api/v1/businesses/"+bizID, secretKey, nil)
	if st != 401 {
		t.Fatalf("revoked API key still worked: %d", st)
	}

	// API key with Admin role when owner's membership is Clerk and TOTPEnabled is false must be blocked with 2fa_required.
	st, body, _ = h.do("POST", "/api/v1/businesses/"+bizID+"/invites", map[string]string{
		"email": "clerk@example.co.za", "name": "Naledi Clerk", "title": "Clerk", "role": "Clerk",
	})
	if st != 200 {
		t.Fatalf("invite clerk %d %v", st, body)
	}
	clerkInv := body["token"].(string)
	clerk := h.newClient()
	clerk.signupAndVerify("Naledi Clerk", "clerk@example.co.za", "0719990000", "StrongPass!23")
	st, body, _ = clerk.do("POST", "/api/v1/invites/"+clerkInv+"/accept", map[string]string{"title": "Clerk"})
	if st != 200 {
		t.Fatalf("clerk accept %d %v", st, body)
	}
	clerkUID := body["member"].(map[string]any)["userId"].(string)

	// Role change of Clerk without 2FA to Manager/Filer/Admin -> 400 2fa_required.
	for _, role := range []string{"Manager", "Filer", "Admin"} {
		st, body, _ = h.do("PATCH", "/api/v1/businesses/"+bizID+"/members/"+clerkUID, map[string]string{"role": role})
		if st != 400 || body["code"] != "2fa_required" {
			t.Fatalf("change role to %s without 2FA should return 400 2fa_required, got %d %v", role, st, body)
		}
	}
	// Enable Specimen for Clerk without 2FA -> 400 2fa_required.
	st, body, _ = h.do("POST", "/api/v1/businesses/"+bizID+"/members/"+clerkUID+"/specimen/enable", map[string]any{})
	if st != 400 || body["code"] != "2fa_required" {
		t.Fatalf("enable specimen without 2FA should return 400 2fa_required, got %d %v", st, body)
	}

	// Simulate an API key owned by a Clerk without 2FA that carries Admin role -> must be rejected with 403 2fa_required.
	rawKey := "abcdef0123456789abcdef0123456789abcdef0123456789"
	if err := h.store.PutAPIKey(t.Context(), store.APIKey{
		ID: "k-esc", BusinessID: bizID, Name: "Esc", Prefix: rawKey[:8], Hash: crypto.SHA256Hex(rawKey),
		Role: store.RoleAdmin, Title: "Clerk", UserID: clerkUID, CreatedAt: time.Now().UTC(),
	}); err != nil {
		t.Fatal(err)
	}
	st, body, _ = h.doKey("GET", "/api/v1/businesses/"+bizID, "sk_"+rawKey, nil)
	if st != 403 || body["code"] != "2fa_required" {
		t.Fatalf("Admin API key for user without 2FA should return 403 2fa_required, got %d %v", st, body)
	}

	// Webhook secret is persisted in DynamoDB and never leaked on GET /webhooks.
	st, body, _ = h.do("POST", "/api/v1/businesses/"+bizID+"/webhooks", map[string]any{
		"url": "https://example.co.za/hook", "events": []string{"package.signed"},
	})
	if st != 200 {
		t.Fatalf("create webhook %d %v", st, body)
	}
	whSecret := body["secret"].(string)
	whID := body["webhook"].(map[string]any)["id"].(string)
	storedWH, err := h.store.GetWebhook(t.Context(), bizID, whID)
	if err != nil || storedWH.Secret != whSecret {
		t.Fatalf("webhook secret not persisted: %+v %v", storedWH, err)
	}
	st, _, rawList := h.do("GET", "/api/v1/businesses/"+bizID+"/webhooks", nil)
	if st != 200 || strings.Contains(rawList, whSecret) {
		t.Fatalf("webhook list leaked secret or failed: %d %s", st, rawList)
	}
}

func TestNoAPIResponseLeaksHiddenFields(t *testing.T) {
	h := newDynamoHarness(t)
	h.signupAndVerify("Thandi Mokoena", "thandi@example.co.za", "0717772233", "StrongPass!23")
	h.enable2FA()
	st, body, _ := h.do("POST", "/api/v1/businesses", map[string]any{"name": "Mokoena Advisory"})
	if st != 200 {
		t.Fatalf("biz %d %v", st, body)
	}
	bizID := body["business"].(map[string]any)["id"].(string)

	st, body, _ = h.do("POST", "/api/v1/businesses/"+bizID+"/templates", map[string]any{
		"name": "Agreement", "kind": "html", "bodyHtml": "<p>Hi</p>",
	})
	tmplID := body["template"].(map[string]any)["id"].(string)
	st, body, _ = h.do("POST", "/api/v1/businesses/"+bizID+"/packages", map[string]any{
		"name": "Pkg", "templateIds": []string{tmplID}, "clientName": "Lerato", "pin": "9876",
	})
	pkgID := body["package"].(map[string]any)["id"].(string)
	_, _, _ = h.do("POST", "/api/v1/businesses/"+bizID+"/packages/"+pkgID+"/send", map[string]any{})
	_, _, _ = h.do("POST", "/api/v1/businesses/"+bizID+"/apikeys", map[string]any{"name": "Key", "role": "Clerk"})
	_, _, _ = h.do("POST", "/api/v1/businesses/"+bizID+"/webhooks", map[string]any{"url": "https://example.co.za/w"})

	forbiddenKeys := []string{
		"passwordHash", "totpSecretEnc", "recoveryHashes",
		"accessHash", "refreshHash", "prevRefreshHash",
		"tokenHash", "pinHash",
	}
	endpoints := []string{
		"/api/v1/auth/me",
		"/api/v1/auth/sessions",
		"/api/v1/businesses",
		"/api/v1/businesses/" + bizID,
		"/api/v1/businesses/" + bizID + "/members",
		"/api/v1/businesses/" + bizID + "/packages",
		"/api/v1/businesses/" + bizID + "/packages/" + pkgID,
		"/api/v1/businesses/" + bizID + "/apikeys",
		"/api/v1/businesses/" + bizID + "/webhooks",
	}
	for _, ep := range endpoints {
		st, _, raw := h.do("GET", ep, nil)
		if st != 200 {
			t.Fatalf("GET %s failed: %d", ep, st)
		}
		for _, k := range forbiddenKeys {
			if strings.Contains(raw, `"`+k+`"`) {
				t.Fatalf("GET %s leaked hidden field %q: %s", ep, k, raw)
			}
		}
		if strings.Contains(raw, `"secret"`) || strings.Contains(raw, `"hash"`) {
			t.Fatalf("GET %s leaked secret/hash field: %s", ep, raw)
		}
	}
}
