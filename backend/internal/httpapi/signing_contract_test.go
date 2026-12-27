package httpapi

import (
	"bytes"
	"encoding/base64"
	"image"
	"image/color"
	"image/png"
	"strings"
	"testing"

	"github.com/thoughtful-za/signing/internal/store"
)

func makeTestPNGDataURL(t *testing.T, w, h int, transparent bool) string {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	if !transparent {
		ink := color.NRGBA{R: 17, G: 32, B: 52, A: 255}
		for x := 1; x < w-1; x++ {
			img.SetNRGBA(x, h/2, ink)
		}
		img.SetNRGBA(0, 0, ink)
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatalf("png encode: %v", err)
	}
	return "data:image/png;base64," + base64.StdEncoding.EncodeToString(buf.Bytes())
}

func TestPublicSigningContractPINHTMLSanitizationAndMarks(t *testing.T) {
	h := newHarness(t)
	bizID, _ := h.readyAdmin()
	me, _ := h.store.GetUserByEmail(t.Context(), "thandi@example.co.za")
	_, _, _ = h.do("POST", "/api/v1/businesses/"+bizID+"/members/"+me.ID+"/specimen/enable", map[string]any{})
	st, body, _ := h.do("POST", "/api/v1/businesses/"+bizID+"/specimen", map[string]any{
		"method":       "draw",
		"signaturePng": makeTestPNGDataURL(t, 80, 24, false),
		"initialsPng":  makeTestPNGDataURL(t, 30, 20, false),
	})
	if st != 200 {
		t.Fatalf("specimen %d %v", st, body)
	}

	// Template includes script/onclick/javascript URL to verify server-side allowlist sanitisation.
	st, body, _ = h.do("POST", "/api/v1/businesses/"+bizID+"/templates", map[string]any{
		"name":       "PIN Protected Agreement",
		"kind":       "html",
		"headerHtml": "<p>Header</p><script>alert('x')</script>",
		"bodyHtml":   "<h2>Agreement</h2><p onclick=\"steal()\">Hello <strong>Client</strong></p><a href=\"javascript:alert(1)\">Bad</a>",
		"footerHtml": "Page X of Y",
		"viewableByTitles":         []string{"Administrator"},
		"signingTitles":            []string{"Administrator"},
		"autoSign":                 false,
		"expiryDays":               15,
		"requireInitialsEveryPage": true,
		"initialsCorner":           "bottom-right",
		"fields": []map[string]any{
			{"id": "city", "type": "location", "party": "client", "label": "City", "required": true},
			{"id": "sig1", "type": "signature", "party": "client", "label": "Primary Signature"},
			{"id": "sig2", "type": "signature", "party": "client", "label": "Secondary Signature"},
			{"id": "ini1", "type": "initials", "party": "client", "label": "Initials"},
		},
	})
	if st != 200 {
		t.Fatalf("template %d %v", st, body)
	}
	tmplID := body["template"].(map[string]any)["id"].(string)

	st, body, _ = h.do("POST", "/api/v1/businesses/"+bizID+"/packages", map[string]any{
		"name": "PIN Contract", "templateIds": []string{tmplID}, "clientName": "Ngũgĩ wa Thiong'o", "pin": "4321",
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

	// Without PIN: every public signing endpoint must refuse.
	for _, tc := range []struct {
		method, path string
		payload      any
	}{
		{"GET", "/api/v1/sign/" + code, nil},
		{"GET", "/api/v1/sign/" + code + "/document.pdf", nil},
		{"POST", "/api/v1/sign/" + code + "/consent", map[string]any{}},
		{"POST", "/api/v1/sign/" + code + "/fields", map[string]any{"fieldId": "city", "value": "Durban"}},
		{"POST", "/api/v1/sign/" + code + "/marks", map[string]any{"fieldId": "sig1", "kind": "signature", "method": "draw", "imagePng": makeTestPNGDataURL(t, 60, 20, false)}},
		{"POST", "/api/v1/sign/" + code + "/complete", map[string]any{}},
	} {
		st, _, _ = h.do(tc.method, tc.path, tc.payload)
		if st != 400 {
			t.Fatalf("%s %s without PIN expected 400, got %d", tc.method, tc.path, st)
		}
	}

	// URL ?pin= query must be rejected even with the valid PIN.
	st, _, _ = h.do("GET", "/api/v1/sign/"+code+"?pin=4321", nil)
	if st != 400 {
		t.Fatalf("GET /sign with ?pin= query must be rejected, got %d", st)
	}
	st, _, _ = h.do("GET", "/api/v1/sign/"+code+"/document.pdf?pin=4321", nil)
	if st != 400 {
		t.Fatalf("GET /document.pdf with ?pin= query must be rejected, got %d", st)
	}

	// With PIN header: GET /api/v1/sign/{code} returns sanitised documents, values, marks.
	st, body, raw := h.doWithHeader("GET", "/api/v1/sign/"+code, nil, "X-Signing-Pin", "4321")
	if st != 200 {
		t.Fatalf("sign open with PIN %d %v", st, body)
	}
	if strings.Contains(string(raw), "<script") || strings.Contains(string(raw), "onclick") || strings.Contains(string(raw), "javascript:") {
		t.Fatalf("GET /sign/{code} leaked unsanitised HTML: %s", raw)
	}
	docs, ok := body["documents"].([]any)
	if !ok || len(docs) != 1 {
		t.Fatalf("expected 1 document in response, got %v", body["documents"])
	}
	if _, ok := body["values"].(map[string]any); !ok {
		t.Fatalf("expected values object in response, got %v", body["values"])
	}
	if _, ok := body["marks"].([]any); !ok {
		t.Fatalf("expected marks array in response, got %v", body["marks"])
	}

	// With PIN: GET /api/v1/sign/{code}/document.pdf returns frozen.pdf.
	st, _, rawPDF := h.doWithHeader("GET", "/api/v1/sign/"+code+"/document.pdf", nil, "X-Signing-Pin", "4321")
	if st != 200 || !bytes.HasPrefix(rawPDF, []byte( "%PDF-")) {
		t.Fatalf("document.pdf expected 200 PDF, got %d", st)
	}

	// Reject client-supplied imageKey.
	st, _, _ = h.doWithHeader("POST", "/api/v1/sign/"+code+"/marks", map[string]any{
		"fieldId": "sig1", "kind": "signature", "method": "draw",
		"imageKey": "specimens/stolen.png", "imagePng": makeTestPNGDataURL(t, 60, 20, false),
	}, "X-Signing-Pin", "4321")
	if st != 400 {
		t.Fatalf("client-supplied imageKey must be rejected, got %d", st)
	}

	// Reject transparent blank PNG.
	st, _, _ = h.doWithHeader("POST", "/api/v1/sign/"+code+"/marks", map[string]any{
		"fieldId": "sig1", "kind": "signature", "method": "draw",
		"imagePng": makeTestPNGDataURL(t, 60, 20, true),
	}, "X-Signing-Pin", "4321")
	if st != 400 {
		t.Fatalf("transparent PNG must be rejected, got %d", st)
	}

	// Complete signing flow with PIN.
	st, _, _ = h.do("POST", "/api/v1/sign/"+code+"/consent", map[string]any{"pin": "4321"})
	if st != 200 {
		t.Fatalf("consent %d", st)
	}
	st, _, _ = h.do("POST", "/api/v1/sign/"+code+"/fields", map[string]any{"fieldId": "city", "value": "Johannesburg", "pin": "4321"})
	if st != 200 {
		t.Fatalf("field %d", st)
	}
	sigPNG := makeTestPNGDataURL(t, 80, 24, false)
	iniPNG := makeTestPNGDataURL(t, 30, 20, false)
	st, _, _ = h.doWithHeader("POST", "/api/v1/sign/"+code+"/marks", map[string]any{
		"fieldId": "sig1", "kind": "signature", "method": "drawn", "imagePng": sigPNG,
	}, "X-Signing-Pin", "4321")
	if st != 200 {
		t.Fatalf("sig1 %d", st)
	}
	// Apply remaining signature via /marks/all.
	st, _, _ = h.doWithHeader("POST", "/api/v1/sign/"+code+"/marks/all", map[string]any{
		"kind": "signature", "method": "upload", "imagePng": sigPNG,
	}, "X-Signing-Pin", "4321")
	if st != 200 {
		t.Fatalf("marks/all %d", st)
	}
	st, _, _ = h.doWithHeader("POST", "/api/v1/sign/"+code+"/marks", map[string]any{
		"fieldId": "ini1", "kind": "initials", "method": "typed", "imagePng": iniPNG,
	}, "X-Signing-Pin", "4321")
	// Refresh GET /sign/{code} and verify all three methods (draw, upload, typed) persisted cleanly.
	st, body, _ = h.doWithHeader("GET", "/api/v1/sign/"+code, nil, "X-Signing-Pin", "4321")
	if st != 200 {
		t.Fatalf("refresh sign %d", st)
	}
	methodByField := map[string]string{}
	for _, rawM := range body["marks"].([]any) {
		m := rawM.(map[string]any)
		methodByField[m["fieldId"].(string)] = m["method"].(string)
	}
	if methodByField["sig1"] != "draw" || methodByField["sig2"] != "upload" || methodByField["ini1"] != "typed" {
		t.Fatalf("methods after refresh mismatch: %+v", methodByField)
	}
	if st != 200 {
		t.Fatalf("ini1 %d", st)
	}
	st, body, _ = h.do("POST", "/api/v1/sign/"+code+"/complete", map[string]any{"pin": "4321"})
	if st != 200 {
		t.Fatalf("complete %d %v", st, body)
	}

	// Marks and field edits refused after completion.
	st, _, _ = h.doWithHeader("POST", "/api/v1/sign/"+code+"/fields", map[string]any{"fieldId": "city", "value": "Pretoria"}, "X-Signing-Pin", "4321")
	if st != 400 {
		t.Fatalf("field after complete must be refused, got %d", st)
	}
	st, _, _ = h.doWithHeader("POST", "/api/v1/sign/"+code+"/marks", map[string]any{
		"fieldId": "sig1", "kind": "signature", "method": "draw", "imagePng": sigPNG,
	}, "X-Signing-Pin", "4321")
	if st != 400 {
		t.Fatalf("mark after complete must be refused, got %d", st)
	}

	// Company countersigns and downloads finished PDF.
	st, body, _ = h.do("POST", "/api/v1/businesses/"+bizID+"/packages/"+pkgID+"/countersign", map[string]any{})
	if st != 200 {
		t.Fatalf("countersign %d %v", st, body)
	}
	st, _, signedRaw := h.do("GET", "/api/v1/businesses/"+bizID+"/packages/"+pkgID+"/pdf", nil)
	if st != 200 || !bytes.HasPrefix(signedRaw, []byte( "%PDF-")) {
		t.Fatalf("download signed PDF %d", st)
	}
}

func TestLegacyPackageReturnsPlainOlderVersionMessage(t *testing.T) {
	h := newHarness(t)
	bizID, _ := h.readyAdmin()

	// Seed a pre-release sent package with no SnapshotKey.
	legacy := store.Package{
		ID:         "legacy-pkg-1",
		BusinessID: bizID,
		Name:       "Old Sent Contract",
		Status:     store.PkgSent,
		ShortCode:  "OLDLINK12345",
		PDFKey:     "packages/" + bizID + "/legacy-pkg-1/frozen.pdf",
	}
	if err := h.store.PutPackage(t.Context(), legacy); err != nil {
		t.Fatal(err)
	}
	st, body, _ := h.do("GET", "/api/v1/sign/OLDLINK12345", nil)
	if st != 410 {
		t.Fatalf("legacy package expected 410, got %d %v", st, body)
	}
	if body["code"] != "legacy_package" {
		t.Fatalf("expected code=legacy_package, got %v", body["code"])
	}
	if !strings.Contains(strings.ToLower(body["error"].(string)), "older version") {
		t.Fatalf("expected plain older-version message, got %v", body["error"])
	}
}

func TestUnsupportedTemplateFailsClosedBeforeSend(t *testing.T) {
	h := newHarness(t)
	bizID, _ := h.readyAdmin()

	// 1. Saving a PDF-upload template or a template with <img> is rejected with a clear message.
	st, body, _ := h.do("POST", "/api/v1/businesses/"+bizID+"/templates", map[string]any{
		"name": "Uploaded PDF", "kind": "pdf", "bodyHtml": "",
		"viewableByTitles": []string{"Administrator"}, "signingTitles": []string{"Administrator"},
	})
	if st != 400 || !strings.Contains(strings.ToLower(body["error"].(string)), "pdf") {
		t.Fatalf("PDF template save must fail clearly: %d %v", st, body)
	}
	st, body, _ = h.do("POST", "/api/v1/businesses/"+bizID+"/templates", map[string]any{
		"name": "Image Template", "kind": "html", "bodyHtml": "<p>Logo: <img src='x.png'></p>",
		"viewableByTitles": []string{"Administrator"}, "signingTitles": []string{"Administrator"},
	})
	if st != 400 || !strings.Contains(strings.ToLower(body["error"].(string)), "picture") {
		t.Fatalf("unsafe picture template save must fail clearly: %d %v", st, body)
	}

	// 2. If a pre-existing template in storage has <img> or kind=pdf, sending fails BEFORE creating a link or half-sent package.
	badTmpl := store.Template{
		ID:               "bad-img-tmpl",
		BusinessID:       bizID,
		Name:             "Stored Image Template",
		Kind:             "html",
		BodyHTML:         "<p>Terms <img src='https://example.com/a.png'></p>",
		ViewableByTitles: []string{"Administrator"},
		SigningTitles:    []string{"Administrator"},
		ExpiryDays:       14,
	}
	if err := h.store.PutTemplate(t.Context(), badTmpl); err != nil {
		t.Fatal(err)
	}
	st, body, _ = h.do("POST", "/api/v1/businesses/"+bizID+"/packages", map[string]any{
		"name": "Blocked Package", "templateIds": []string{"bad-img-tmpl"}, "clientName": "Naledi",
	})
	if st != 200 {
		t.Fatalf("draft %d %v", st, body)
	}
	pkgID := body["package"].(map[string]any)["id"].(string)

	st, body, _ = h.do("POST", "/api/v1/businesses/"+bizID+"/packages/"+pkgID+"/send", map[string]any{})
	if st != 400 || !strings.Contains(strings.ToLower(body["error"].(string)), "picture") {
		t.Fatalf("send must fail clearly on a picture that cannot be used: %d %v", st, body)
	}
	// Package must still be draft, with NO shortCode, NO PDFKey, NO SnapshotKey.
	p, err := h.store.GetPackage(t.Context(), bizID, pkgID)
	if err != nil {
		t.Fatal(err)
	}
	if p.Status != store.PkgDraft || p.ShortCode != "" || p.PDFKey != "" || p.SnapshotKey != "" {
		t.Fatalf("failed send left half-sent package behind: %+v", p)
	}
}
