package httpapi

import (
	"encoding/json"
	"net/http"
	"testing"

	"github.com/thoughtful-za/signing/internal/store"
)

func TestClientsAIOrganizeConsentHTTP(t *testing.T) {
	h := newHarness(t)
	bizID, _ := h.readyAdmin()

	code, body, raw := h.do("GET", "/api/v1/businesses/"+bizID+"/clients/ai-organize", nil)
	if code != http.StatusOK {
		t.Fatalf("get consent: %d %s", code, raw)
	}
	if body["enabled"] != false || body["decided"] != false {
		t.Fatalf("expected off by default: %s", raw)
	}

	code, _, raw = h.do("POST", "/api/v1/businesses/"+bizID+"/clients", map[string]any{
		"displayName": "Sample Client", "email": "sample@example.test",
	})
	if code != http.StatusOK {
		t.Fatalf("create client: %d %s", code, raw)
	}

	code, list, raw := h.do("GET", "/api/v1/businesses/"+bizID+"/clients?q=no-direct-match&ai=1", nil)
	if code != http.StatusOK {
		t.Fatalf("ai search while off: %d %s", code, raw)
	}
	if list["aiStatus"] != "opt_in_required" {
		t.Fatalf("AI search must be blocked while off: %s", raw)
	}

	code, tidy, raw := h.do("GET", "/api/v1/businesses/"+bizID+"/clients/tidy-report", nil)
	if code != http.StatusOK {
		t.Fatalf("tidy while off: %d %s", code, raw)
	}
	rep, _ := tidy["report"].(map[string]any)
	if rep["status"] != "off" {
		t.Fatalf("tidy report should be off: %s", raw)
	}

	code, org, raw := h.do("GET", "/api/v1/businesses/"+bizID+"/clients/organize", nil)
	if code != http.StatusOK || org["enabled"] != false {
		t.Fatalf("organize while off: %d %s", code, raw)
	}

	code, _, raw = h.do("PATCH", "/api/v1/businesses/"+bizID+"/clients/ai-organize", map[string]any{
		"enabled": true,
	})
	if code != http.StatusBadRequest {
		t.Fatalf("enable without confirmation: %d %s", code, raw)
	}

	code, on, raw := h.do("PATCH", "/api/v1/businesses/"+bizID+"/clients/ai-organize", map[string]any{
		"enabled": true, "confirmedPermission": true,
	})
	if code != http.StatusOK || on["enabled"] != true {
		t.Fatalf("admin enable: %d %s", code, raw)
	}

	hist, err := h.store.ListClientHistory(t.Context(), bizID, store.ClientsAIHistoryID, 10)
	if err != nil || len(hist) == 0 || hist[0].Action != "clients_ai_on" {
		t.Fatalf("audit trail missing enable: %+v %v", hist, err)
	}

	code, keyBody, rawKey := h.do("POST", "/api/v1/businesses/"+bizID+"/apikeys", map[string]any{
		"name": "Admin key", "role": store.RoleAdmin,
	})
	if code != http.StatusOK {
		t.Fatalf("create admin key: %d %s", code, string(rawKey))
	}
	secret := keyBody["secret"].(string)
	if c, m := h.doKey("PATCH", "/api/v1/businesses/"+bizID+"/clients/ai-organize", secret, map[string]any{
		"enabled": false,
	}); c != http.StatusForbidden {
		t.Fatalf("API key must not change consent, got %d %v", c, m)
	}
	if c, m := h.doKey("PATCH", "/api/v1/businesses/"+bizID+"/clients/ai-organize", secret, map[string]any{
		"enabled": true, "confirmedPermission": true,
	}); c != http.StatusForbidden {
		t.Fatalf("API key must not grant consent, got %d %v", c, m)
	}

	clerkEmail := "clerk.ai@example.test"
	code, invM, rawInv := h.do("POST", "/api/v1/businesses/"+bizID+"/invites", map[string]any{
		"email": clerkEmail, "role": store.RoleClerk, "title": "Sales",
	})
	if code != http.StatusOK {
		t.Fatalf("invite clerk: %d %s", code, string(rawInv))
	}
	savedCookie := h.cookie
	savedCSRF := h.csrf
	h.cookie = nil
	h.csrf = ""
	h.refreshCSRF()
	h.signup("Cleo Clerk", clerkEmail, "0820001199")
	h.verifyBoth(clerkEmail, "+27820001199")
	if c, _, raw := h.do("POST", "/api/v1/invites/"+invM["token"].(string)+"/accept", nil); c != http.StatusOK {
		t.Fatalf("accept clerk: %d %s", c, string(raw))
	}
	if c, _, raw := h.do("PATCH", "/api/v1/businesses/"+bizID+"/clients/ai-organize", map[string]any{
		"enabled": false,
	}); c != http.StatusForbidden {
		t.Fatalf("clerk must not change consent: %d %s", c, string(raw))
	}
	h.cookie = savedCookie
	h.csrf = savedCSRF

	code, _, raw = h.do("PATCH", "/api/v1/businesses/"+bizID+"/clients/ai-organize", map[string]any{
		"enabled": false,
	})
	if code != http.StatusOK {
		t.Fatalf("admin disable: %d %s", code, raw)
	}

	// Isolation: a second business stays off and cannot see the first list.
	code, biz2Body, raw := h.do("POST", "/api/v1/businesses", map[string]any{"name": "Second Business", "title": "Administrator"})
	if code != http.StatusOK {
		t.Fatalf("second business: %d %s", code, raw)
	}
	var created struct {
		Business store.Business `json:"business"`
	}
	_ = json.Unmarshal(raw, &created)
	biz2 := created.Business.ID
	if biz2 == "" {
		biz2 = biz2Body["business"].(map[string]any)["id"].(string)
	}
	code, view2, raw := h.do("GET", "/api/v1/businesses/"+biz2+"/clients/ai-organize", nil)
	if code != http.StatusOK || view2["enabled"] != false {
		t.Fatalf("second business must stay off: %d %s", code, raw)
	}
	code, list2, raw := h.do("GET", "/api/v1/businesses/"+biz2+"/clients", nil)
	if code != http.StatusOK {
		t.Fatalf("list second: %d %s", code, raw)
	}
	clients, _ := list2["clients"].([]any)
	if len(clients) != 0 {
		t.Fatalf("second business must not see first business clients: %s", raw)
	}
}
