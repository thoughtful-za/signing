package httpapi

import (
	"net/http"
	"strings"
	"testing"
)

func TestPINProtectedSigningPicturesLogoAndDuplicateOriginalWording(t *testing.T) {
	h := newHarness(t)
	biz, _ := h.readyAdmin()

	// Upload business logo
	st, _, raw := h.doRaw("PUT", "/api/v1/businesses/"+biz+"/logo", testPNG(t, 80, 40), "image/png")
	if st != 200 {
		t.Fatalf("upload logo: %d %s", st, raw)
	}

	// Upload template picture
	st, up, raw := h.doRaw("POST", "/api/v1/businesses/"+biz+"/pictures", testPNG(t, 80, 40), "image/png")
	if st != 200 {
		t.Fatalf("upload picture: %d %s", st, raw)
	}
	pid := up["picture"].(map[string]any)["id"].(string)

	// Save template with picture in header and body
	st, tmpl, raw := h.do("POST", "/api/v1/businesses/"+biz+"/templates", map[string]any{
		"name":       "PIN Picture Template",
		"kind":       "html",
		"headerHtml": "<img data-pic=\"" + pid + "\" width=\"30\" data-align=\"left\" alt=\"Logo\" /><p>Header</p>",
		"bodyHtml":   "<p>Agreement with picture.</p><p><img data-pic=\"" + pid + "\" width=\"50\" data-align=\"center\" alt=\"Pic\" /></p>",
		"footerHtml": "<p>Footer</p>",
		"fields": []map[string]any{
			{"id": "sig1", "type": "signature", "label": "Signature", "party": "client", "required": true},
		},
	})
	if st != 200 {
		t.Fatalf("save template: %d %s", st, raw)
	}
	tid := tmpl["template"].(map[string]any)["id"].(string)

	// Create and send a PIN-protected package
	st, draft, raw := h.do("POST", "/api/v1/businesses/"+biz+"/packages", map[string]any{
		"name":        "PIN Pkg",
		"templateIds": []string{tid},
		"clientName":  "Alice",
		"clientEmail": "alice@example.co.za",
		"clientPhone": "+27821234567",
		"pin":         "2468",
	})
	if st != 200 {
		t.Fatalf("create package: %d %s", st, raw)
	}
	pkgID := draft["package"].(map[string]any)["id"].(string)

	st, sent, raw := h.do("POST", "/api/v1/businesses/"+biz+"/packages/"+pkgID+"/send", map[string]any{})
	if st != 200 {
		t.Fatalf("send package: %d %s", st, raw)
	}
	code := sent["package"].(map[string]any)["shortCode"].(string)

	// 1. Without PIN or cookie, picture and logo MUST be blocked.
	client := &http.Client{}
	resp, err := client.Get(h.srv.URL + "/api/v1/sign/" + code + "/pictures/" + pid)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode == 200 {
		t.Fatalf("expected PIN-protected picture blocked without PIN, got 200")
	}
	resp, err = client.Get(h.srv.URL + "/api/v1/sign/" + code + "/logo")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode == 200 {
		t.Fatalf("expected PIN-protected logo blocked without PIN, got 200")
	}

	// 2. Open with valid PIN -> sets signing_pin_ok cookie.
	openReq, _ := http.NewRequest("GET", h.srv.URL+"/api/v1/sign/"+code, nil)
	openReq.Header.Set("X-Signing-Pin", "2468")
	openRes, err := client.Do(openReq)
	if err != nil {
		t.Fatal(err)
	}
	openRes.Body.Close()
	if openRes.StatusCode != 200 {
		t.Fatalf("open with PIN: %d", openRes.StatusCode)
	}
	var pinCookie *http.Cookie
	for _, c := range openRes.Cookies() {
		if strings.Contains(c.Name, "signing_pin_ok") {
			pinCookie = c
		}
	}
	if pinCookie == nil {
		t.Fatal("expected signing_pin_ok cookie to be set after PIN unlock")
	}

	// 3. Browser <img> requests with ONLY the cookie (no X-Signing-Pin header) MUST succeed!
	picReq, _ := http.NewRequest("GET", h.srv.URL+"/api/v1/sign/"+code+"/pictures/"+pid, nil)
	picReq.AddCookie(pinCookie)
	picRes, err := client.Do(picReq)
	if err != nil {
		t.Fatal(err)
	}
	picRes.Body.Close()
	if picRes.StatusCode != 200 {
		t.Fatalf("picture with PIN cookie: %d", picRes.StatusCode)
	}

	logoReq, _ := http.NewRequest("GET", h.srv.URL+"/api/v1/sign/"+code+"/logo", nil)
	logoReq.AddCookie(pinCookie)
	logoRes, err := client.Do(logoReq)
	if err != nil {
		t.Fatal(err)
	}
	logoRes.Body.Close()
	if logoRes.StatusCode != 200 {
		t.Fatalf("logo with PIN cookie: %d", logoRes.StatusCode)
	}
	if !strings.Contains(logoRes.Header.Get("Cache-Control"), "no-cache") {
		t.Errorf("expected no-cache on logo, got %q", logoRes.Header.Get("Cache-Control"))
	}

	// 4. Duplicate sent package with "original" wording and send -> pictures must survive!
	st, dup, raw := h.do("POST", "/api/v1/businesses/"+biz+"/packages/"+pkgID+"/duplicate", map[string]any{
		"name":        "Dup Original Pkg",
		"wording":     "original",
		"clientName":  "Bob",
		"clientEmail": "bob@example.co.za",
		"clientPhone": "+27827654321",
	})
	if st != 201 && st != 200 {
		t.Fatalf("duplicate package: %d %s", st, raw)
	}
	dupID := dup["package"].(map[string]any)["id"].(string)
	st, _, raw = h.do("POST", "/api/v1/businesses/"+biz+"/packages/"+dupID+"/duplicate-check", map[string]any{"confirm": true, "pin": "1111"})
	if st != 200 {
		t.Fatalf("duplicate-check: %d %s", st, raw)
	}

	st, dupSent, raw := h.do("POST", "/api/v1/businesses/"+biz+"/packages/"+dupID+"/send", map[string]any{})
	if st != 200 {
		t.Fatalf("send duplicated package: %d %s", st, raw)
	}
	dupCode := dupSent["package"].(map[string]any)["shortCode"].(string)

	dupPicReq, _ := http.NewRequest("GET", h.srv.URL+"/api/v1/sign/"+dupCode+"/pictures/"+pid, nil)
	dupPicReq.Header.Set("X-Signing-Pin", "1111")
	dupPicRes, err := client.Do(dupPicReq)
	if err != nil {
		t.Fatal(err)
	}
	dupPicRes.Body.Close()
	if dupPicRes.StatusCode != 200 {
		t.Fatalf("duplicated package picture failed: %d", dupPicRes.StatusCode)
	}
}
