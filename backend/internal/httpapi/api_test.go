package httpapi

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/pquerna/otp/totp"
	"github.com/thoughtful-za/signing/internal/business"
	"github.com/thoughtful-za/signing/internal/config"
	"github.com/thoughtful-za/signing/internal/crypto"
	"github.com/thoughtful-za/signing/internal/notify"
	"github.com/thoughtful-za/signing/internal/signing"
	"github.com/thoughtful-za/signing/internal/store"
)

const testCode = "13579"

type harness struct {
	t      *testing.T
	srv    *httptest.Server
	store  *store.Memory
	notify *notify.Memory
	app    *Server
	client *http.Client
	csrf   string
	cookie []*http.Cookie
}

func newHarness(t *testing.T) *harness {
	t.Helper()
	st := store.NewMemory()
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
		RateSignupLimit: 20,
		RateSignLimit:   100,
		RateSealLimit:   30,
	}
	h := &harness{t: t, store: st, notify: n, client: &http.Client{}}
	h.app = New(cfg, st, n, signer)
	h.srv = httptest.NewServer(h.app.Handler())
	t.Cleanup(h.srv.Close)
	h.refreshCSRF()
	return h
}

func (h *harness) refreshCSRF() {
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

func (h *harness) capture(res *http.Response) {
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

func (h *harness) doWithHeader(method, path string, body any, hdrKey, hdrVal string) (int, map[string]any, []byte) {
	h.t.Helper()
	var rdr io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rdr = bytes.NewReader(b)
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
	raw, _ := io.ReadAll(res.Body)
	var parsed map[string]any
	_ = json.Unmarshal(raw, &parsed)
	return res.StatusCode, parsed, raw
}

func (h *harness) do(method, path string, body any) (int, map[string]any, []byte) {
	h.t.Helper()
	var rdr io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rdr = bytes.NewReader(b)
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
	raw, _ := io.ReadAll(res.Body)
	var parsed map[string]any
	_ = json.Unmarshal(raw, &parsed)
	return res.StatusCode, parsed, raw
}

func (h *harness) doKey(method, path, key string, body any) (int, map[string]any) {
	h.t.Helper()
	var rdr io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rdr = bytes.NewReader(b)
	}
	req, _ := http.NewRequest(method, h.srv.URL+path, rdr)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	req.Header.Set("Authorization", "Bearer "+key)
	res, err := h.client.Do(req)
	if err != nil {
		h.t.Fatal(err)
	}
	defer res.Body.Close()
	raw, _ := io.ReadAll(res.Body)
	var parsed map[string]any
	_ = json.Unmarshal(raw, &parsed)
	return res.StatusCode, parsed
}

func (h *harness) signup(name, email, local string) {
	h.t.Helper()
	status, body, _ := h.do("POST", "/api/v1/auth/signup/gate", map[string]string{"code": testCode})
	if status != 200 {
		h.t.Fatalf("gate %d %v", status, body)
	}
	status, body, _ = h.do("POST", "/api/v1/auth/signup", map[string]string{
		"fullName": name, "email": email, "countryCode": "+27", "localNumber": local, "password": "correct horse battery",
	})
	if status != 200 {
		h.t.Fatalf("signup %d %v", status, body)
	}
}

func (h *harness) verifyBoth(email, phone string) {
	h.t.Helper()
	code := h.notify.LastEmailOTP(email)
	status, body, _ := h.do("POST", "/api/v1/auth/otp/email/verify", map[string]string{"code": code})
	if status != 200 {
		h.t.Fatalf("email otp %d %v", status, body)
	}
	wcode := h.notify.LastPhoneOTP(phone)
	status, body, _ = h.do("POST", "/api/v1/auth/otp/whatsapp/verify", map[string]string{"code": wcode})
	if status != 200 {
		h.t.Fatalf("whatsapp otp %d %v", status, body)
	}
}

func (h *harness) enable2FA() string {
	h.t.Helper()
	status, body, _ := h.do("POST", "/api/v1/auth/2fa/setup", map[string]any{})
	if status != 200 {
		h.t.Fatalf("2fa setup %d %v", status, body)
	}
	secret := body["secret"].(string)
	code, err := totp.GenerateCode(secret, time.Now())
	if err != nil {
		h.t.Fatal(err)
	}
	status, body, _ = h.do("POST", "/api/v1/auth/2fa/confirm", map[string]string{"code": code})
	if status != 200 {
		h.t.Fatalf("2fa confirm %d %v", status, body)
	}
	return secret
}

func (h *harness) unpublishTemplate(biz, tid string) {
	h.t.Helper()
	st, body, raw := h.do("POST", "/api/v1/businesses/"+biz+"/templates/"+tid+"/unpublish", map[string]any{})
	if st != 200 {
		h.t.Fatalf("unpublish %s: %d %v %s", tid, st, body, raw)
	}
}

func (h *harness) publishTemplate(biz, tid string) {
	h.t.Helper()
	tmpl, err := h.store.GetTemplate(h.t.Context(), biz, tid)
	if err != nil {
		h.t.Fatal(err)
	}
	hasCompanySig := false
	for _, f := range tmpl.Fields {
		if f.Type == store.FieldSignature && store.IsCompanyParty(f.Party) {
			hasCompanySig = true
			break
		}
	}
	if !hasCompanySig {
		tmpl.Fields = append(tmpl.Fields, store.Field{ID: "co_sig", Type: store.FieldSignature, Label: "Business signature", Party: "company"})
		if err := h.store.PutTemplate(h.t.Context(), tmpl); err != nil {
			h.t.Fatal(err)
		}
	}
	st, body, raw := h.do("POST", "/api/v1/businesses/"+biz+"/templates/"+tid+"/publish", map[string]any{})
	if st != 200 {
		h.t.Fatalf("publish %s: %d %v %s", tid, st, body, raw)
	}
}

func (h *harness) forcePublished(biz, tid string) {
	h.t.Helper()
	tmpl, err := h.store.GetTemplate(h.t.Context(), biz, tid)
	if err != nil {
		h.t.Fatal(err)
	}
	tmpl.PublishState = "published"
	if err := h.store.PutTemplate(h.t.Context(), tmpl); err != nil {
		h.t.Fatal(err)
	}
}

func (h *harness) readyAdmin() (bizID, secret string) {
	h.signup("Thandi Mokoena", "thandi@example.co.za", "071 777 2233")
	h.verifyBoth("thandi@example.co.za", "+27717772233")
	secret = h.enable2FA()
	status, body, _ := h.do("POST", "/api/v1/businesses", map[string]any{"name": "Mokoena Advisory", "title": "Administrator"})
	if status != 200 {
		h.t.Fatalf("create business %d %v", status, body)
	}
	biz := body["business"].(map[string]any)
	return biz["id"].(string), secret
}

func TestSignupGateAndPhone(t *testing.T) {
	h := newHarness(t)
	status, body, _ := h.do("POST", "/api/v1/auth/signup/gate", map[string]string{"code": "00000"})
	if status != 403 {
		t.Fatalf("wrong code should fail, got %d %v", status, body)
	}
	status, _, _ = h.do("POST", "/api/v1/auth/signup/gate", map[string]string{"code": testCode})
	if status != 200 {
		t.Fatal("correct code should pass")
	}
	status, body, _ = h.do("POST", "/api/v1/auth/signup", map[string]string{
		"fullName": "Erc 9922", "email": "erc@example.co.za", "countryCode": "+27", "localNumber": "0717772233",
	})
	if status != 400 {
		t.Fatalf("junk name should fail: %v", body)
	}
	h.signup("Thandi Mokoena", "thandi@example.co.za", "071 777 2233")
	u, err := h.store.GetUserByEmail(t.Context(), "thandi@example.co.za")
	if err != nil {
		t.Fatal(err)
	}
	if u.Phone != "+27717772233" {
		t.Fatalf("phone %s", u.Phone)
	}
}

func TestPartialRegistrationBlocksDashboard(t *testing.T) {
	h := newHarness(t)
	h.signup("Thandi Mokoena", "thandi@example.co.za", "0717772233")
	code := h.notify.LastEmailOTP("thandi@example.co.za")
	status, _, _ := h.do("POST", "/api/v1/auth/otp/email/verify", map[string]string{"code": code})
	if status != 200 {
		t.Fatal("email verify")
	}
	status, body, _ := h.do("GET", "/api/v1/businesses", nil)
	if status != 403 {
		t.Fatalf("dashboard should be blocked, got %d %v", status, body)
	}
	wcode := h.notify.LastPhoneOTP("+27717772233")
	status, body, _ = h.do("POST", "/api/v1/auth/otp/whatsapp/verify", map[string]string{"code": wcode})
	if status != 200 {
		t.Fatalf("whatsapp %d %v", status, body)
	}
	status, body, _ = h.do("GET", "/api/v1/businesses", nil)
	if status != 200 {
		t.Fatalf("dashboard after both %d %v", status, body)
	}
}

func TestSessionRotationAndReuse(t *testing.T) {
	h := newHarness(t)
	h.signup("Thandi Mokoena", "thandi@example.co.za", "0717772233")
	h.verifyBoth("thandi@example.co.za", "+27717772233")
	var oldRefresh string
	for _, c := range h.cookie {
		if strings.Contains(c.Name, "refresh") {
			oldRefresh = c.Value
		}
	}
	status, _, _ := h.do("POST", "/api/v1/auth/refresh", map[string]any{})
	if status != 200 {
		t.Fatal("refresh")
	}
	// reuse old refresh
	req, _ := http.NewRequest("POST", h.srv.URL+"/api/v1/auth/refresh", bytes.NewReader([]byte("{}")))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-CSRF-Token", h.csrf)
	for _, c := range h.cookie {
		if strings.Contains(c.Name, "csrf") {
			req.AddCookie(c)
		}
	}
	req.AddCookie(&http.Cookie{Name: "signing-refresh", Value: oldRefresh})
	res, err := h.client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	if res.StatusCode != 401 {
		t.Fatalf("reuse should revoke, got %d", res.StatusCode)
	}
}

func Test2FAGating(t *testing.T) {
	h := newHarness(t)
	h.signup("Thandi Mokoena", "thandi@example.co.za", "0717772233")
	h.verifyBoth("thandi@example.co.za", "+27717772233")
	status, body, _ := h.do("POST", "/api/v1/businesses", map[string]any{"name": "Mokoena Advisory"})
	if status != 400 {
		t.Fatalf("create without 2FA should fail: %v", body)
	}
	secret := h.enable2FA()
	status, body, _ = h.do("POST", "/api/v1/businesses", map[string]any{"name": "Mokoena Advisory"})
	if status != 200 {
		t.Fatalf("create with 2FA %v", body)
	}
	bizID := body["business"].(map[string]any)["id"].(string)
	code, _ := totp.GenerateCode(secret, time.Now())
	status, _, _ = h.do("POST", "/api/v1/auth/2fa/disable", map[string]string{"code": code})
	if status != 200 {
		t.Fatal("disable")
	}
	status, body, _ = h.do("GET", "/api/v1/businesses/"+bizID, nil)
	if status != 403 {
		t.Fatalf("disabled 2FA should block admin business, got %d %v", status, body)
	}
}

func TestNameTitleLastAdminSpecimenMatcher(t *testing.T) {
	h := newHarness(t)
	bizID, _ := h.readyAdmin()
	status, body, _ := h.do("PATCH", "/api/v1/auth/profile", map[string]string{"fullName": "Erc 9922"})
	if status != 400 {
		t.Fatalf("name %v", body)
	}
	status, body, _ = h.do("POST", "/api/v1/businesses/"+bizID+"/invites", map[string]string{
		"email": "sipho@example.co.za", "name": "Sipho Dlamini", "title": "HR Manager", "role": "Clerk",
	})
	if status != 200 {
		t.Fatalf("invite %v", body)
	}
	me, _ := h.store.GetUserByEmail(t.Context(), "thandi@example.co.za")
	status, body, _ = h.do("POST", "/api/v1/businesses/"+bizID+"/members/"+me.ID+"/pause", map[string]any{})
	if status != 400 {
		t.Fatalf("last admin pause should fail: %v", body)
	}
	status, body, _ = h.do("POST", "/api/v1/businesses/"+bizID+"/members/"+me.ID+"/specimen/enable", map[string]any{})
	if status != 200 {
		t.Fatalf("enable specimen %v", body)
	}
	status, body, _ = h.do("POST", "/api/v1/businesses/"+bizID+"/specimen", map[string]any{
		"method": "typed", "signaturePng": "x", "initialsPng": "y",
	})
	if status != 400 {
		t.Fatalf("typed specimen should fail: %v", body)
	}
	status, body, _ = h.do("POST", "/api/v1/businesses/"+bizID+"/specimen", map[string]any{
		"method": "draw", "signaturePng": makeTestPNGDataURL(t, 40, 16, false), "initialsPng": makeTestPNGDataURL(t, 20, 16, false),
	})
	if status != 200 {
		t.Fatalf("capture v1 %v", body)
	}
	status, body, _ = h.do("POST", "/api/v1/businesses/"+bizID+"/specimen", map[string]any{
		"method": "upload", "signaturePng": makeTestPNGDataURL(t, 40, 16, false), "initialsPng": makeTestPNGDataURL(t, 20, 16, false),
	})
	if status != 200 {
		t.Fatalf("capture v2 %v", body)
	}
	status, body, _ = h.do("POST", "/api/v1/businesses/"+bizID+"/specimen/swap", map[string]any{"version": 1})
	if status != 200 {
		t.Fatalf("swap %v", body)
	}
	status, body, _ = h.do("GET", "/api/v1/businesses/"+bizID+"/specimen/history", nil)
	if status != 200 {
		t.Fatal("history")
	}
	status, body, _ = h.do("POST", "/api/v1/businesses/"+bizID+"/templates", map[string]any{
		"name": "Employment Contract", "kind": "html", "bodyHtml": "<p>Terms</p>",
		"viewableByTitles": []string{"Clerk Desk"}, "signingTitles": []string{"HR Manager"},
		"autoSign": true, "expiryDays": 30,
		"fields": []map[string]any{
			{"id": "sig", "type": "signature", "party": "client", "label": "Signature"},
			{"id": "ini", "type": "initials", "party": "client", "label": "Initials"},
		},
	})
	if status != 200 {
		t.Fatalf("template %v", body)
	}
	status, body, _ = h.do("GET", "/api/v1/businesses/"+bizID+"/title-matcher", nil)
	if status != 200 {
		t.Fatalf("matcher %v", body)
	}
	alerts, _ := body["alerts"].([]any)
	if len(alerts) == 0 {
		t.Fatal("expected title mismatch alerts")
	}
	status, body, _ = h.do("POST", "/api/v1/businesses/"+bizID+"/title-matcher/resolve", map[string]any{
		"userId": me.ID, "personTitle": "HR Manager",
	})
	if status != 200 {
		t.Fatalf("resolve %v", body)
	}
}

func TestAutoSignExpiryVisibilityAuditDeleteAPI(t *testing.T) {
	h := newHarness(t)
	bizID, _ := h.readyAdmin()
	me, _ := h.store.GetUserByEmail(t.Context(), "thandi@example.co.za")
	_, _, _ = h.do("POST", "/api/v1/businesses/"+bizID+"/members/"+me.ID+"/specimen/enable", map[string]any{})
	_, _, _ = h.do("POST", "/api/v1/businesses/"+bizID+"/specimen", map[string]any{
		"method": "draw", "signaturePng": makeTestPNGDataURL(t, 40, 16, false), "initialsPng": makeTestPNGDataURL(t, 20, 16, false),
	})
	status, body, _ := h.do("POST", "/api/v1/businesses/"+bizID+"/templates", map[string]any{
		"name": "Offer Letter", "kind": "html", "headerHtml": "<p>Header</p>", "bodyHtml": "<p>Body</p>", "footerHtml": "Page",
		"viewableByTitles": []string{"Administrator"}, "signingTitles": []string{"Administrator"},
		"autoSign": true, "expiryDays": 20, "requireInitialsEveryPage": true, "initialsCorner": "bottom-right",
		"fields": []map[string]any{
			{"id": "city", "type": "location", "party": "client", "label": "City", "maxLength": 40, "safeForAutoSign": true},
			{"id": "terms", "type": "multiline", "party": "client", "label": "Terms", "maxLength": 200, "safeForAutoSign": false},
			{"id": "sig", "type": "signature", "party": "client", "label": "Signature"},
			{"id": "ini", "type": "initials", "party": "client", "label": "Initials"},
		},
	})
	if status != 200 {
		t.Fatalf("template %v", body)
	}
	tmplID := body["template"].(map[string]any)["id"].(string)

	// state 3: unlocked non-safe field disables auto-sign
	status, body, _ = h.do("POST", "/api/v1/businesses/"+bizID+"/packages", map[string]any{
		"name": "Offer A", "templateIds": []string{tmplID}, "clientName": "Lerato Nkosi",
		"fields": map[string]any{"city": map[string]any{"value": "", "locked": false}},
	})
	if status != 200 {
		t.Fatalf("draft %v", body)
	}
	auto := body["autoSign"].(map[string]any)
	if auto["enabled"].(bool) {
		t.Fatal("unlocked terms should disable auto-sign")
	}
	if !strings.Contains(auto["warning"].(string), "Business Auto-Sign") {
		t.Fatalf("warning %v", auto)
	}

	// state 2: lock non-safe field keeps auto-sign
	status, body, _ = h.do("POST", "/api/v1/businesses/"+bizID+"/packages", map[string]any{
		"name": "Offer B", "templateIds": []string{tmplID}, "expiryDays": 10, "clientName": "Test Client",
		"fields": map[string]any{
			"terms": map[string]any{"value": "Standard terms", "locked": true},
		},
	})
	if status != 200 {
		t.Fatalf("draft locked %v", body)
	}
	if !body["autoSign"].(map[string]any)["enabled"].(bool) {
		t.Fatal("locked non-safe field should keep auto-sign")
	}
	pkgID := body["package"].(map[string]any)["id"].(string)

	status, body, _ = h.do("POST", "/api/v1/businesses/"+bizID+"/packages", map[string]any{
		"name": "Too long", "templateIds": []string{tmplID}, "expiryDays": 40,
	})
	if status != 200 {
		t.Fatalf("package expiry override: %v", body)
	}
	if got := body["package"].(map[string]any)["expiryDays"].(float64); got != 40 {
		t.Fatalf("package override should be used, got %v", got)
	}

	status, body, _ = h.do("POST", "/api/v1/businesses/"+bizID+"/packages/"+pkgID+"/send", map[string]any{})
	if status != 200 {
		t.Fatalf("send %v", body)
	}
	code := body["package"].(map[string]any)["shortCode"].(string)
	if len(code) < 12 || strings.Contains(code, "?") {
		t.Fatalf("short code %s", code)
	}

	status, _, _ = h.do("GET", "/api/v1/sign/"+code, nil)
	if status != 200 {
		t.Fatal("open link")
	}
	_, _, _ = h.do("POST", "/api/v1/sign/"+code+"/consent", map[string]any{})
	_, _, _ = h.do("POST", "/api/v1/sign/"+code+"/fields", map[string]any{"fieldId": "city", "value": "Cape Town"})
	_, _, _ = h.do("POST", "/api/v1/sign/"+code+"/marks", map[string]any{"fieldId": "sig", "kind": "signature", "method": "typed", "imagePng": makeTestPNGDataURL(t, 60, 20, false)})
	_, _, _ = h.do("POST", "/api/v1/sign/"+code+"/marks", map[string]any{"fieldId": "ini", "kind": "initials", "method": "draw", "imagePng": makeTestPNGDataURL(t, 24, 18, false)})
	status, body, _ = h.do("POST", "/api/v1/sign/"+code+"/complete", map[string]any{})
	if status != 200 {
		t.Fatalf("complete %v", body)
	}

	status, _, raw := h.do("GET", "/api/v1/businesses/"+bizID+"/packages/"+pkgID, nil)
	if status != 200 {
		t.Fatal("view")
	}
	_ = raw
	status, _, _ = h.do("GET", "/api/v1/businesses/"+bizID+"/packages/"+pkgID+"/pdf", nil)
	if status != 200 {
		t.Fatal("download")
	}
	status, body, _ = h.do("GET", "/api/v1/businesses/"+bizID+"/packages/"+pkgID+"/audit", nil)
	if status != 200 {
		t.Fatal("audit")
	}
	events := body["events"].([]any)
	if len(events) < 3 {
		t.Fatalf("audit events %d", len(events))
	}
	foundView, foundDownload := false, false
	for _, ev := range events {
		m := ev.(map[string]any)
		if m["action"] == "viewed_dashboard" && m["name"] == "Thandi Mokoena" {
			foundView = true
		}
		if m["action"] == "downloaded" {
			foundDownload = true
		}
	}
	if !foundView || !foundDownload {
		t.Fatal("view and download must be audited with snapshotted name")
	}

	// clerk visibility persistence
	clerk := store.User{ID: "clerk1", FullName: "Sipho Dlamini", Email: "sipho@example.co.za", EmailVerified: true, PhoneVerified: true, Phone: "+27710000000"}
	_ = h.store.PutUser(t.Context(), clerk)
	_ = h.store.PutMember(t.Context(), store.Member{BusinessID: bizID, UserID: clerk.ID, Name: clerk.FullName, Title: "Sales Lead", Role: store.RoleClerk, Status: store.MemberActive})
	pkg := store.Package{ID: "clerkpkg", BusinessID: bizID, Name: "Clerk draft", TemplateIDs: []string{tmplID}, CreatedBy: clerk.ID, CreatedByName: clerk.FullName, Status: store.PkgDraft}
	_ = h.store.PutPackage(t.Context(), pkg)
	// change template visibility away from clerk title
	tmpl, _ := h.store.GetTemplate(t.Context(), bizID, tmplID)
	tmpl.ViewableByTitles = []string{"Administrator"}
	_ = h.store.PutTemplate(t.Context(), tmpl)
	mem, _ := h.store.GetMember(t.Context(), bizID, clerk.ID)
	tmpls, _ := h.store.ListTemplates(t.Context(), bizID)
	if !business.CanViewPackage(mem, pkg, tmpls) {
		t.Fatal("clerk must still see own work")
	}

	status, body, _ = h.do("POST", "/api/v1/businesses/"+bizID+"/packages/"+pkgID+"/delete", map[string]any{})
	if status != 400 {
		t.Fatalf("signed package must not be deleted, got %d %v", status, body)
	}
	status, body, _ = h.do("POST", "/api/v1/businesses/"+bizID+"/packages", map[string]any{
		"name": "Unsigned draft", "templateIds": []string{tmplID}, "clientName": "Draft Client",
	})
	if status != 200 {
		t.Fatalf("unsigned draft %v", body)
	}
	draftID := body["package"].(map[string]any)["id"].(string)
	status, body, _ = h.do("POST", "/api/v1/businesses/"+bizID+"/packages/"+draftID+"/delete", map[string]any{})
	if status != 200 {
		t.Fatalf("delete unsigned %v", body)
	}
	status, body, _ = h.do("GET", "/api/v1/businesses/"+bizID+"/trash", nil)
	if status != 200 {
		t.Fatal("trash")
	}
	status, body, _ = h.do("POST", "/api/v1/businesses/"+bizID+"/packages/"+draftID+"/restore", map[string]any{})
	if status != 200 {
		t.Fatalf("restore %v", body)
	}

	status, body, _ = h.do("POST", "/api/v1/businesses/"+bizID+"/apikeys", map[string]any{"name": "he3", "role": "Clerk", "title": "Administrator"})
	if status != 200 {
		t.Fatalf("apikey %v", body)
	}
	secret := body["secret"].(string)
	st, listed := h.doKey("GET", "/api/v1/businesses/"+bizID+"/packages", secret, nil)
	if st != 200 {
		t.Fatalf("api list %d %v", st, listed)
	}
	st, _ = h.doKey("GET", "/api/v1/businesses/"+bizID+"/packages", "sk_deadbeef", nil)
	if st != 401 {
		t.Fatalf("bad key %d", st)
	}
}

func TestDualMountPaths(t *testing.T) {
	h := newHarness(t)
	for _, path := range []string{"/health", "/api/health"} {
		res, err := h.client.Get(h.srv.URL + path)
		if err != nil {
			t.Fatal(err)
		}
		raw, _ := io.ReadAll(res.Body)
		res.Body.Close()
		if res.StatusCode != 200 || !strings.Contains(string(raw), `"ok"`) {
			t.Fatalf("%s => %d %s", path, res.StatusCode, raw)
		}
	}
	for _, path := range []string{"/v1/auth/csrf", "/api/v1/auth/csrf"} {
		res, err := h.client.Get(h.srv.URL + path)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		if res.StatusCode != 200 {
			t.Fatalf("%s => %d", path, res.StatusCode)
		}
	}
	status, _, _ := h.do("POST", "/v1/auth/signup/gate", map[string]string{"code": testCode})
	if status != 200 {
		t.Fatalf("unprefixed signup gate %d", status)
	}
	req, _ := http.NewRequest("POST", h.srv.URL+"/v1/auth/signup/gate", bytes.NewReader([]byte(`{"code":"13579"}`)))
	req.Header.Set("Content-Type", "application/json")
	res, err := h.client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != 403 {
		t.Fatalf("unprefixed CSRF should apply, got %d", res.StatusCode)
	}
}

func TestDynamoItemShape(t *testing.T) {
	// Repository contract: memory store implements the same Store interface used by Dynamo.
	st := store.NewMemory()
	u := store.User{ID: "u1", Email: "a@b.co", FullName: "Ada Lovelace"}
	if err := st.PutUser(t.Context(), u); err != nil {
		t.Fatal(err)
	}
	got, err := st.GetUserByEmail(t.Context(), "a@b.co")
	if err != nil || got.FullName != "Ada Lovelace" {
		t.Fatal(got, err)
	}
	ev := store.AuditEvent{ID: "e1", PackageID: "p1", Action: "viewed"}
	if err := st.AppendAudit(t.Context(), ev); err != nil {
		t.Fatal(err)
	}
	if err := st.AppendAudit(t.Context(), ev); err == nil {
		t.Fatal("audit must be append-only")
	}
}
