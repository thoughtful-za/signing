package httpapi

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/thoughtful-za/signing/internal/limits"
	"github.com/thoughtful-za/signing/internal/store"
)

func TestActiveTemplateLimitBlocksNewAndUnarchive(t *testing.T) {
	h := newHarness(t)
	biz, _ := h.readyAdmin()
	for i := 0; i < limits.DefaultMaxActiveTemplates; i++ {
		id := fmt.Sprintf("tpl%03d", i)
		if err := h.store.PutTemplate(t.Context(), store.Template{
			ID: id, BusinessID: biz, Name: "T" + id, Kind: "html", BodyHTML: "<p>Hi</p>",
		}); err != nil {
			t.Fatal(err)
		}
	}
	st, body, raw := h.do("POST", "/api/v1/businesses/"+biz+"/templates", map[string]any{
		"name": "One more", "kind": "html", "bodyHtml": "<p>Hi</p>",
	})
	if st != 400 || body["code"] != "template_limit" || !strings.Contains(string(raw), "100 active templates") {
		t.Fatalf("create over template limit: %d %s", st, raw)
	}

	h.unpublishTemplate(biz, "tpl000")
	st, _, raw = h.do("PUT", "/api/v1/businesses/"+biz+"/templates/tpl000", map[string]any{
		"name": "Edited", "kind": "html", "bodyHtml": "<p>Still here</p>",
	})
	if st != 200 {
		t.Fatalf("edit existing template over the cap: %d %s", st, raw)
	}

	if err := h.store.PutTemplate(t.Context(), store.Template{
		ID: "old", BusinessID: biz, Name: "Old", Kind: "html", BodyHTML: "<p>Hi</p>", Archived: true,
	}); err != nil {
		t.Fatal(err)
	}
	h.unpublishTemplate(biz, "old")
	st, _, raw = h.do("PUT", "/api/v1/businesses/"+biz+"/templates/old", map[string]any{
		"name": "Old", "kind": "html", "bodyHtml": "<p>Hi</p>", "archived": false,
	})
	if st != 400 || !strings.Contains(string(raw), "active templates") {
		t.Fatalf("unarchive over limit: %d %s", st, raw)
	}

	st, _, raw = h.do("POST", "/api/v1/businesses/"+biz+"/templates/tpl000/archive", map[string]any{})
	if st != 200 {
		t.Fatalf("archive: %d %s", st, raw)
	}
	st, _, raw = h.do("POST", "/api/v1/businesses/"+biz+"/templates", map[string]any{
		"name": "After archive", "kind": "html", "bodyHtml": "<p>Hi</p>",
	})
	if st != 200 {
		t.Fatalf("create after archive: %d %s", st, raw)
	}

	st, _, raw = h.do("POST", "/api/v1/businesses/"+biz+"/limit-feedback", map[string]any{
		"limit": "templates", "answer": "I would like 200 templates.",
	})
	if st != 200 {
		t.Fatalf("template limit feedback: %d %s", st, raw)
	}
}

func TestExistingTemplatesOverLimitStayEditable(t *testing.T) {
	h := newHarness(t)
	biz, _ := h.readyAdmin()
	for i := 0; i < limits.DefaultMaxActiveTemplates+5; i++ {
		id := fmt.Sprintf("keep%03d", i)
		if err := h.store.PutTemplate(t.Context(), store.Template{
			ID: id, BusinessID: biz, Name: "K" + id, Kind: "html", BodyHTML: "<p>Keep</p>",
		}); err != nil {
			t.Fatal(err)
		}
	}
	h.unpublishTemplate(biz, "keep000")
	st, _, raw := h.do("PUT", "/api/v1/businesses/"+biz+"/templates/keep000", map[string]any{
		"name": "Kept", "kind": "html", "bodyHtml": "<p>Keep editing</p>",
	})
	if st != 200 {
		t.Fatalf("legacy over-limit template should stay editable: %d %s", st, raw)
	}
}

func TestMemberLimitIncludesPendingInvites(t *testing.T) {
	h := newHarness(t)
	biz, _ := h.readyAdmin()
	_, me, _ := h.do("GET", "/api/v1/auth/me", nil)
	adminID := me["user"].(map[string]any)["id"].(string)
	for i := 0; i < limits.DefaultMaxMembers-2; i++ {
		uid := fmt.Sprintf("mem%03d", i)
		if err := h.store.PutMember(t.Context(), store.Member{
			BusinessID: biz, UserID: uid, Name: "Member " + uid, Role: store.RoleClerk, Status: store.MemberActive,
		}); err != nil {
			t.Fatal(err)
		}
	}
	_ = adminID
	st, _, raw := h.do("POST", "/api/v1/businesses/"+biz+"/invites", map[string]any{
		"email": "pending@example.co.za", "name": "Pending Person", "role": "Clerk",
	})
	if st != 200 {
		t.Fatalf("invite that fills the last slot: %d %s", st, raw)
	}
	st, body, raw := h.do("POST", "/api/v1/businesses/"+biz+"/invites", map[string]any{
		"email": "extra@example.co.za", "name": "Extra Person", "role": "Clerk",
	})
	if st != 400 || body["code"] != "member_limit" || !strings.Contains(string(raw), "100 members") {
		t.Fatalf("invite over member limit: %d %s", st, raw)
	}
}

func TestBusinessLimitPerPerson(t *testing.T) {
	h := newHarness(t)
	h.readyAdmin()
	for i := 1; i < limits.DefaultMaxBusinessesPerPerson; i++ {
		st, _, raw := h.do("POST", "/api/v1/businesses", map[string]any{
			"name": fmt.Sprintf("Business %d", i+1), "title": "Administrator",
		})
		if st != 200 {
			t.Fatalf("create business %d: %d %s", i+1, st, raw)
		}
	}
	st, body, raw := h.do("POST", "/api/v1/businesses", map[string]any{
		"name": "One too many", "title": "Administrator",
	})
	if st != 400 || body["code"] != "business_limit" || !strings.Contains(string(raw), "10 businesses") {
		t.Fatalf("eleventh business: %d %s", st, raw)
	}
	st, _, raw = h.do("POST", "/api/v1/limit-feedback", map[string]any{
		"limit": "businesses", "answer": "Twelve businesses would help.",
	})
	if st != 200 {
		t.Fatalf("business limit feedback: %d %s", st, raw)
	}
}

func TestActiveAPIKeyLimit(t *testing.T) {
	h := newHarness(t)
	biz, _ := h.readyAdmin()
	var lastID string
	for i := 0; i < limits.DefaultMaxActiveAPIKeys; i++ {
		st, body, raw := h.do("POST", "/api/v1/businesses/"+biz+"/apikeys", map[string]any{
			"name": fmt.Sprintf("Key %d", i+1), "role": "Clerk",
		})
		if st != 200 {
			t.Fatalf("create key %d: %d %s", i+1, st, raw)
		}
		lastID = body["key"].(map[string]any)["id"].(string)
	}
	st, body, raw := h.do("POST", "/api/v1/businesses/"+biz+"/apikeys", map[string]any{
		"name": "Too many", "role": "Clerk",
	})
	if st != 400 || body["code"] != "api_key_limit" || !strings.Contains(string(raw), "10 active API keys") {
		t.Fatalf("eleventh key: %d %s", st, raw)
	}
	st, _, raw = h.do("POST", "/api/v1/businesses/"+biz+"/apikeys/"+lastID+"/revoke", map[string]any{})
	if st != 200 {
		t.Fatalf("revoke: %d %s", st, raw)
	}
	st, _, raw = h.do("POST", "/api/v1/businesses/"+biz+"/apikeys", map[string]any{
		"name": "Replacement", "role": "Clerk",
	})
	if st != 200 {
		t.Fatalf("create after revoke: %d %s", st, raw)
	}
	st, body, raw = h.do("POST", "/api/v1/businesses/"+biz+"/apikeys/"+lastID+"/reactivate", map[string]any{})
	if st != 400 || body["code"] != "api_key_limit" {
		t.Fatalf("reactivate over limit: %d %s", st, raw)
	}
}

func TestAPIKeyRateLimitDoesNotThrottleWebsite(t *testing.T) {
	h := newHarness(t)
	biz, _ := h.readyAdmin()
	st, created, raw := h.do("POST", "/api/v1/businesses/"+biz+"/apikeys", map[string]any{
		"name": "Rate", "role": "Admin",
	})
	if st != 200 {
		t.Fatalf("create key: %d %s", st, raw)
	}
	secret := created["secret"].(string)
	for i := 0; i < limits.DefaultAPICallsPerMinute; i++ {
		code, _ := h.doKey("GET", "/api/v1/businesses/"+biz, secret, nil)
		if code != 200 {
			t.Fatalf("api call %d: %d", i+1, code)
		}
	}
	req, _ := http.NewRequest("GET", h.srv.URL+"/api/v1/businesses/"+biz, nil)
	req.Header.Set("Authorization", "Bearer "+secret)
	res, err := h.client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	rawBody, _ := io.ReadAll(res.Body)
	var parsed map[string]any
	_ = json.Unmarshal(rawBody, &parsed)
	if res.StatusCode != 429 || parsed["code"] != "api_rate_limit" || res.Header.Get("Retry-After") == "" {
		t.Fatalf("api rate limit: %d %s retry=%q", res.StatusCode, rawBody, res.Header.Get("Retry-After"))
	}
	if !strings.Contains(string(rawBody), "200 API calls") {
		t.Fatalf("API error should name the limit: %s", rawBody)
	}

	st, _, raw = h.do("GET", "/api/v1/businesses/"+biz, nil)
	if st != 200 {
		t.Fatalf("signed-in website should not share the API key rate limit: %d %s", st, raw)
	}
}

func TestAuthSendLimits(t *testing.T) {
	h := newHarness(t)
	h.signup("Thandi Mokoena", "thandi@example.co.za", "071 777 2233")
	// Signup sent one email code and one WhatsApp code (separate channel allowances).
	for i := 0; i < limits.DefaultAuthSendsPerHour-1; i++ {
		st, _, raw := h.do("POST", "/api/v1/auth/otp/email", map[string]any{})
		if st != 200 {
			t.Fatalf("email otp resend %d: %d %s", i+1, st, raw)
		}
	}
	st, body, raw := h.do("POST", "/api/v1/auth/otp/email", map[string]any{})
	if st != 429 || body["code"] != "auth_send_limit" || !strings.Contains(string(raw), "try again") {
		t.Fatalf("email otp over limit: %d %s", st, raw)
	}

	h2 := newHarness(t)
	h2.readyAdmin()
	// Signup already sent one email code to thandi@example.co.za.
	for i := 0; i < limits.DefaultAuthSendsPerHour-1; i++ {
		st, _, raw := h2.do("POST", "/api/v1/auth/magic", map[string]string{"email": "thandi@example.co.za"})
		if st != 200 {
			t.Fatalf("magic %d: %d %s", i+1, st, raw)
		}
	}
	st, body, raw = h2.do("POST", "/api/v1/auth/magic", map[string]string{"email": "thandi@example.co.za"})
	if st != 429 || !strings.Contains(string(raw), "try again") {
		t.Fatalf("magic over limit: %d %s", st, raw)
	}
	st, body, raw = h2.do("POST", "/api/v1/auth/magic", map[string]string{"email": "nobody@example.co.za"})
	if st != 200 {
		t.Fatalf("unknown email should still look the same until its own recipient cap: %d %s", st, raw)
	}
	_ = body

	h3 := newHarness(t)
	for i := 0; i < limits.DefaultAuthSendsPerHour; i++ {
		st, _, raw := h3.do("POST", "/api/v1/auth/magic", map[string]string{"email": "ghost@example.co.za"})
		if st != 200 {
			t.Fatalf("unknown magic %d: %d %s", i+1, st, raw)
		}
	}
	st, _, raw = h3.do("POST", "/api/v1/auth/magic", map[string]string{"email": "ghost@example.co.za"})
	if st != 429 {
		t.Fatalf("unknown email magic should also rate limit: %d %s", st, raw)
	}

	h4 := newHarness(t)
	for i := 0; i < limits.DefaultAuthSendsPerIPPerHour; i++ {
		email := fmt.Sprintf("spray%d@example.co.za", i)
		st, _, raw := h4.do("POST", "/api/v1/auth/magic", map[string]string{"email": email})
		if st != 200 {
			t.Fatalf("ip spray %d: %d %s", i+1, st, raw)
		}
	}
	st, body, raw = h4.do("POST", "/api/v1/auth/magic", map[string]string{"email": "spray-more@example.co.za"})
	if st != 429 || !strings.Contains(string(raw), "this connection") {
		t.Fatalf("ip guard: %d %s", st, raw)
	}
}

func TestPackageTemplateLimit(t *testing.T) {
	h := newHarness(t)
	biz, _ := h.readyAdmin()
	var ids []string
	for i := 0; i < limits.DefaultMaxTemplatesPerPackage+1; i++ {
		st, created, raw := h.do("POST", "/api/v1/businesses/"+biz+"/templates", map[string]any{
			"name": fmt.Sprintf("Agreement %d", i+1), "kind": "html", "bodyHtml": "<p>Hi</p>",
		})
		if st != 200 {
			t.Fatalf("template %d: %d %s", i+1, st, raw)
		}
		ids = append(ids, created["template"].(map[string]any)["id"].(string))
	}
	st, body, raw := h.do("POST", "/api/v1/businesses/"+biz+"/packages", map[string]any{
		"name": "Too many agreements", "templateIds": ids, "clientName": "Lerato", "clientEmail": "lerato@example.co.za", "clientPhone": "+27821234567",
	})
	if st != 400 || body["code"] != "package_template_limit" || !strings.Contains(string(raw), "10 agreements") {
		t.Fatalf("package over agreement limit: %d %s", st, raw)
	}
	st, draft, raw := h.do("POST", "/api/v1/businesses/"+biz+"/packages", map[string]any{
		"name": "Ten agreements", "templateIds": ids[:10], "clientName": "Lerato", "clientEmail": "lerato@example.co.za", "clientPhone": "+27821234567",
	})
	if st != 200 {
		t.Fatalf("package at the limit: %d %s", st, raw)
	}
	_ = draft
}

func TestBusinessAIRequestLimitSharedAndTidyExcluded(t *testing.T) {
	fake := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		reply := `{"reply":"The heading is Lease.","focus":null,"proposal":null}`
		_ = json.NewEncoder(w).Encode(map[string]any{
			"candidates": []map[string]any{{"content": map[string]any{"parts": []map[string]any{{"text": reply}}}}},
		})
	}))
	defer fake.Close()
	t.Setenv("SIGNING_GEMINI_API_KEY", "test-key-not-real")
	t.Setenv("ASK_GEMINI_BASE_URL", fake.URL)
	t.Setenv("ASK_DAILY_BUDGET_USD", "2")

	h := newHarness(t)
	biz, _ := h.readyAdmin()
	st, _, raw := h.do("PATCH", "/api/v1/businesses/"+biz+"/clients/ai-organize", map[string]any{
		"enabled": true, "confirmedPermission": true,
	})
	if st != 200 {
		t.Fatalf("opt in clients AI: %d %s", st, raw)
	}
	st, _, raw = h.do("POST", "/api/v1/businesses/"+biz+"/clients", map[string]any{
		"displayName": "Lerato Mokoena", "email": "lerato@example.co.za",
	})
	if st != 200 {
		t.Fatalf("create client: %d %s", st, raw)
	}
	now := time.Now()
	for i := 0; i < limits.DefaultMaxAIRequestsPerDay; i++ {
		if _, err := h.store.IncrRate(t.Context(), limits.AIRequestKey(biz, now), 48*time.Hour, limits.DefaultMaxAIRequestsPerDay); err != nil {
			t.Fatal(err)
		}
	}
	st, body, raw := h.do("POST", "/api/v1/businesses/"+biz+"/templates/helper", map[string]any{
		"message": "Where is the heading?", "bodyHtml": "<h1>Lease</h1>",
	})
	if st != 400 || body["code"] != "ai_limit" || !strings.Contains(string(raw), "100 AI requests") {
		t.Fatalf("helper over AI limit: %d %s", st, raw)
	}
	st, sug, raw := h.do("GET", "/api/v1/businesses/"+biz+"/clients/suggestions?ai=1", nil)
	if st != 200 || sug["aiStatus"] != "ai_limit" || !strings.Contains(fmt.Sprint(sug["aiMessage"]), "100 AI requests") {
		t.Fatalf("clients AI should share the same daily allowance: %d %s", st, raw)
	}

	st, report, raw := h.do("GET", "/api/v1/businesses/"+biz+"/clients/tidy-report", nil)
	if st != 200 {
		t.Fatalf("weekly tidy should still run when the user AI allowance is used: %d %s", st, raw)
	}
	if report["report"] == nil {
		t.Fatalf("tidy report missing: %s", raw)
	}
}

func TestWhatsAppResendAllowanceIndependentAndFailureDoesNotConsume(t *testing.T) {
	h := newHarness(t)
	h.signup("Thandi Mokoena", "thandi@example.co.za", "071 777 2233")
	// Even after hitting the email limit, WhatsApp still has its own 4 resends left (1 from signup + 4 = 5).
	for i := 0; i < limits.DefaultAuthSendsPerHour-1; i++ {
		st, _, raw := h.do("POST", "/api/v1/auth/otp/email", map[string]any{})
		if st != 200 {
			t.Fatalf("email %d: %d %s", i+1, st, raw)
		}
	}
	for i := 0; i < limits.DefaultAuthSendsPerHour-1; i++ {
		st, _, raw := h.do("POST", "/api/v1/auth/otp/whatsapp", map[string]any{})
		if st != 200 {
			t.Fatalf("whatsapp %d: %d %s", i+1, st, raw)
		}
	}
	st, body, raw := h.do("POST", "/api/v1/auth/otp/whatsapp", map[string]any{})
	if st != 429 || body["code"] != "auth_send_limit" || !strings.Contains(string(raw), "try again") {
		t.Fatalf("whatsapp over limit should return 429 auth_send_limit, not generic failure: %d %s", st, raw)
	}
}
