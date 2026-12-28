package httpapi

import (
	"bytes"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func geminiStub(t *testing.T, outOfLine bool) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		if strings.Contains(string(body), "8001015009087") {
			t.Errorf("raw ID number was sent to Gemini")
		}
		text := `{"outOfLine":false,"summary":"","findings":[]}`
		if outOfLine {
			text = `{"outOfLine":true,"summary":"A package needs a look.","findings":[{"block":"Duration","value":"60 months","usual":"12 months","why":"Duration is much longer than usual","surrounding":"This agreement lasts for 60 months."}]}`
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"candidates": []map[string]any{{
				"content": map[string]any{"parts": []map[string]string{{"text": text}}},
			}},
		})
	}))
}

func TestSecurityOffByDefaultDoesNotCheck(t *testing.T) {
	h := newHarness(t)
	biz, _ := h.readyAdmin()
	status, body, _ := h.do("GET", "/api/v1/businesses/"+biz+"/security", nil)
	if status != 200 {
		t.Fatalf("get security %d %v", status, body)
	}
	if body["enabled"] == true {
		t.Fatal("Security should be off by default")
	}
}

func TestSecurityAlertOnSendAndHold(t *testing.T) {
	stub := geminiStub(t, true)
	defer stub.Close()
	t.Setenv("SIGNING_GEMINI_API_KEY", "test-key")
	t.Setenv("ASK_GEMINI_BASE_URL", stub.URL)
	t.Setenv("ASK_DAILY_BUDGET_USD", "2")

	h := newHarness(t)
	biz, _ := h.readyAdmin()
	status, _, _ := h.do("PATCH", "/api/v1/businesses/"+biz+"/security", map[string]any{"enabled": true})
	if status != 200 {
		t.Fatalf("enable %d", status)
	}
	status, body, _ := h.do("POST", "/api/v1/businesses/"+biz+"/security/checks", map[string]any{
		"name": "Lease watch", "rules": "Flag unusual contract durations.", "response": "hold",
	})
	if status != 200 {
		t.Fatalf("save check %d %v", status, body)
	}
	status, tmpl, _ := h.do("POST", "/api/v1/businesses/"+biz+"/templates", map[string]any{
		"name": "Lease", "bodyHtml": "<p>This agreement lasts for {{duration}}.</p>",
		"fields":           []map[string]any{{"id": "duration", "type": "short", "label": "Duration", "party": "company", "maxLength": 40}},
		"viewableByTitles": []string{"Administrator"}, "signingTitles": []string{"Administrator"},
	})
	if status != 200 {
		t.Fatalf("template %d %v", status, tmpl)
	}
	tid := tmpl["template"].(map[string]any)["id"].(string)
	status, draft, _ := h.do("POST", "/api/v1/businesses/"+biz+"/packages", map[string]any{
		"name": "Lease for Sam", "templateIds": []string{tid}, "clientName": "Sam Client",
		"fields": map[string]any{"duration": map[string]any{"value": "60 months", "locked": true, "filledBy": ""}},
	})
	if status != 200 {
		t.Fatalf("draft %d %v", status, draft)
	}
	pid := draft["package"].(map[string]any)["id"].(string)
	status, sent, raw := h.do("POST", "/api/v1/businesses/"+biz+"/packages/"+pid+"/send", map[string]any{})
	if status != 200 {
		t.Fatalf("send %d %s", status, raw)
	}
	pkg := sent["package"].(map[string]any)
	if pkg["securityHold"] != true {
		t.Fatalf("expected hold, got %v", pkg)
	}
	code := pkg["shortCode"].(string)
	status, _, _ = h.do("GET", "/api/v1/sign/"+code, nil)
	if status == 200 {
		t.Fatal("held package should not open for signing")
	}
	status, alerts, _ := h.do("GET", "/api/v1/businesses/"+biz+"/security/alerts?open=1", nil)
	if status != 200 {
		t.Fatalf("alerts %d", status)
	}
	list := alerts["alerts"].([]any)
	if len(list) != 1 {
		t.Fatalf("alerts %v", alerts)
	}
	aid := list[0].(map[string]any)["id"].(string)
	status, detail, _ := h.do("GET", "/api/v1/alerts/"+aid, nil)
	if status != 200 {
		t.Fatalf("alert page %d %v", status, detail)
	}
	if detail["snippetUrl"] == nil || detail["snippetUrl"] == "" {
		t.Fatal("expected snippet url")
	}
	status, _, _ = h.do("POST", "/api/v1/alerts/"+aid+"/clear", map[string]any{})
	if status != 200 {
		t.Fatalf("clear %d", status)
	}
	status, _, _ = h.do("GET", "/api/v1/sign/"+code, nil)
	if status != 200 {
		t.Fatalf("after clear signing should open, got %d", status)
	}
}

func TestSecuritySkipsWhenAIUnavailable(t *testing.T) {
	h := newHarness(t)
	biz, _ := h.readyAdmin()
	h.do("PATCH", "/api/v1/businesses/"+biz+"/security", map[string]any{"enabled": true})
	h.do("POST", "/api/v1/businesses/"+biz+"/security/checks", map[string]any{
		"name": "Watch", "rules": "Flag odd quantities.", "response": "hold",
	})
	status, tmpl, _ := h.do("POST", "/api/v1/businesses/"+biz+"/templates", map[string]any{
		"name": "Order", "bodyHtml": "<p>Quantity {{qty}}</p>",
		"fields":           []map[string]any{{"id": "qty", "type": "short", "label": "Quantity", "party": "company", "maxLength": 20}},
		"viewableByTitles": []string{"Administrator"}, "signingTitles": []string{"Administrator"},
	})
	if status != 200 {
		t.Fatalf("template %d %v", status, tmpl)
	}
	tid := tmpl["template"].(map[string]any)["id"].(string)
	_, draft, _ := h.do("POST", "/api/v1/businesses/"+biz+"/packages", map[string]any{
		"name": "Order 1", "templateIds": []string{tid}, "clientName": "Sam Client",
	})
	pid := draft["package"].(map[string]any)["id"].(string)
	status, sent, raw := h.do("POST", "/api/v1/businesses/"+biz+"/packages/"+pid+"/send", map[string]any{})
	if status != 200 {
		t.Fatalf("send should succeed when AI is unavailable: %d %s", status, raw)
	}
	pkg := sent["package"].(map[string]any)
	if pkg["securityHold"] == true {
		t.Fatal("skipped check must not keep the hold")
	}
}

func TestSecurityAPIKeyCannotConfigure(t *testing.T) {
	h := newHarness(t)
	biz, _ := h.readyAdmin()
	status, body, _ := h.do("POST", "/api/v1/businesses/"+biz+"/apikeys", map[string]any{
		"name": "Office", "role": "Admin", "title": "Administrator",
	})
	if status != 200 {
		t.Fatalf("key %d %v", status, body)
	}
	secret := body["secret"].(string)
	st, _ := h.doKey("PATCH", "/api/v1/businesses/"+biz+"/security", secret, map[string]any{"enabled": true})
	if st != 403 {
		t.Fatalf("API key should not configure Security, got %d", st)
	}
}

func TestRespondWebhookAnswersOnlyPingedPhone(t *testing.T) {
	h := newHarness(t)
	h.app.Cfg.RespondWebhookKey = "hook-secret"
	payload := map[string]any{
		"event_type": "message.received",
		"contact":    map[string]any{"phone": "+27717772233"},
		"message":    map[string]any{"channelId": 590854, "message": map[string]any{"type": "text", "text": "Show details"}},
		"channel":    map[string]any{"id": 590854},
	}
	raw, _ := json.Marshal(payload)
	mac := hmac.New(sha256.New, []byte("hook-secret"))
	mac.Write(raw)
	sig := base64.StdEncoding.EncodeToString(mac.Sum(nil))
	req, _ := http.NewRequest("POST", h.srv.URL+"/api/v1/hooks/respond", bytes.NewReader(raw))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Webhook-Signature", sig)
	res, err := h.client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		t.Fatalf("webhook %d", res.StatusCode)
	}
	for _, m := range h.notify.Messages {
		if m.Channel == "whatsapp-session" {
			t.Fatal("must not answer a phone that was not sent an alert")
		}
		if m.Channel == "whatsapp-security" {
			t.Fatal("tests must not send real WhatsApp; memory capture only")
		}
	}
}

func TestRespondWebhookRejectsBadSignature(t *testing.T) {
	h := newHarness(t)
	h.app.Cfg.RespondWebhookKey = "hook-secret"
	req, _ := http.NewRequest("POST", h.srv.URL+"/api/v1/hooks/respond", strings.NewReader(`{}`))
	req.Header.Set("X-Webhook-Signature", "nope")
	res, err := h.client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	if res.StatusCode != 401 {
		t.Fatalf("got %d", res.StatusCode)
	}
}
