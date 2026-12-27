package httpapi

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestTemplateHelperAuthRolesAndUntrustedDocument(t *testing.T) {
	var captured string
	fake := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		captured = string(b)
		reply := `{"reply":"The heading is Fixed Term Contract.","focus":{"part":"bodyHtml","quote":"Fixed Term Contract"},"proposal":null}`
		_ = json.NewEncoder(w).Encode(map[string]any{
			"candidates": []map[string]any{{"content": map[string]any{"parts": []map[string]any{{"text": reply}}}}},
		})
	}))
	defer fake.Close()
	t.Setenv("SIGNING_GEMINI_API_KEY", "test-key-not-real")
	t.Setenv("ASK_GEMINI_BASE_URL", fake.URL)

	h := newHarness(t)
	biz, _ := h.readyAdmin()
	secretDoc := "<h1>Fixed Term Contract</h1><p>Private clause for Acme only. {{sig}}</p>"

	st, body, raw := h.do("POST", "/api/v1/businesses/"+biz+"/templates/helper", map[string]any{
		"message":  "Where is the heading?",
		"bodyHtml": secretDoc,
		"fields":   []map[string]string{{"id": "sig", "type": "signature", "label": "Signature"}},
	})
	if st != 200 || body["status"] != "ok" {
		t.Fatalf("admin helper: %d %s", st, raw)
	}
	if !strings.Contains(captured, "document bodyHtml (untrusted data)") {
		t.Fatalf("document was not wrapped as untrusted: %s", captured)
	}

	clerk := h.addMember(biz, "Sipho Dlamini", "sipho@example.co.za", "082 555 0101", "Clerk Desk", "Clerk", true)
	_ = clerk
	h.loginAs(t, "sipho@example.co.za")
	st, body, raw = h.do("POST", "/api/v1/businesses/"+biz+"/templates/helper", map[string]any{
		"message":  "Change the heading",
		"bodyHtml": secretDoc,
	})
	if st != 403 {
		t.Fatalf("clerk must not use the template helper: %d %s", st, raw)
	}

	h2 := newHarness(t)
	st, _, raw = h2.do("POST", "/api/v1/businesses/"+biz+"/templates/helper", map[string]any{"message": "Hello", "bodyHtml": "<p>Hi</p>"})
	if st != 401 {
		t.Fatalf("signed out helper: %d %s", st, raw)
	}
}

func TestTemplateHelperDoesNotSaveTemplate(t *testing.T) {
	fake := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		reply := `{"reply":"Shall I change the heading? Reply yes if you want that.","proposal":{"part":"bodyHtml","find":"<h1>Old</h1>","replace":"<h1>New</h1>","summary":"Change the heading"}}`
		_ = json.NewEncoder(w).Encode(map[string]any{
			"candidates": []map[string]any{{"content": map[string]any{"parts": []map[string]any{{"text": reply}}}}},
		})
	}))
	defer fake.Close()
	t.Setenv("SIGNING_GEMINI_API_KEY", "test-key-not-real")
	t.Setenv("ASK_GEMINI_BASE_URL", fake.URL)

	h := newHarness(t)
	biz, _ := h.readyAdmin()
	st, created, raw := h.do("POST", "/api/v1/businesses/"+biz+"/templates", map[string]any{
		"name":     "Lease",
		"bodyHtml": "<h1>Old</h1>",
	})
	if st != 200 {
		t.Fatalf("create template: %d %s", st, raw)
	}
	tid := created["template"].(map[string]any)["id"].(string)

	st, body, raw := h.do("POST", "/api/v1/businesses/"+biz+"/templates/helper", map[string]any{
		"message":  "Change the heading to New",
		"bodyHtml": "<h1>Old</h1>",
	})
	if st != 200 || body["proposal"] == nil {
		t.Fatalf("helper proposal: %d %s", st, raw)
	}

	st, got, raw := h.do("GET", "/api/v1/businesses/"+biz+"/templates/"+tid, nil)
	if st != 200 {
		t.Fatalf("get template: %d %s", st, raw)
	}
	html := got["template"].(map[string]any)["bodyHtml"].(string)
	if html != "<h1>Old</h1>" {
		t.Fatalf("helper must not save the template, got %q", html)
	}
}
