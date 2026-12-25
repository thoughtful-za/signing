package httpapi

import (
	"archive/zip"
	"bytes"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestSplitPDF_HTTPRoutes_PIN_Expiry_Trash_LegacyAndCombined(t *testing.T) {
	f := setupCountersignBiz(t)
	f.enableSpecimen(t)

	t1 := f.template(t, false, []string{"Administrator"})
	t2 := f.template(t, false, []string{"Administrator"})

	// Draft a 2-agreement PIN-protected package.
	st, b, _ := f.h.do("POST", "/api/v1/businesses/"+f.bizID+"/packages", map[string]any{
		"name":        "Two-Doc HTTP Pack",
		"templateIds": []string{t1, t2},
		"clientName":  "Lerato Nkosi",
		"clientEmail": "lerato@example.co.za",
		"pin":         "2468",
	})
	if st != 200 {
		t.Fatalf("draft: %d %v", st, b)
	}
	pkgID := b["package"].(map[string]any)["id"].(string)

	st, b, _ = f.h.do("POST", "/api/v1/businesses/"+f.bizID+"/packages/"+pkgID+"/send", map[string]any{})
	if st != 200 {
		t.Fatalf("send: %d %v", st, b)
	}
	code := b["package"].(map[string]any)["shortCode"].(string)

	// 1. Team documents list endpoint
	st, docsResp, _ := f.h.do("GET", "/api/v1/businesses/"+f.bizID+"/packages/"+pkgID+"/documents", nil)
	if st != 200 {
		t.Fatalf("list docs: %d %v", st, docsResp)
	}
	if docsResp["separateDocumentPdfs"] != true || docsResp["kind"] != "sent" {
		t.Fatalf("unexpected docs meta: %v", docsResp)
	}
	docItems := docsResp["documents"].([]any)
	if len(docItems) != 2 {
		t.Fatalf("expected 2 docs, got %d", len(docItems))
	}

	// 2. Public PIN gate on /documents/{n}/pdf and /documents.zip
	st, _, _ = f.h.do("GET", "/api/v1/sign/"+code+"/documents/1/pdf", nil)
	if st == 200 {
		t.Fatal("expected PIN rejection on public /documents/1/pdf without PIN")
	}
	st, _, _ = f.h.do("GET", "/api/v1/sign/"+code+"/documents.zip", nil)
	if st == 200 {
		t.Fatal("expected PIN rejection on public /documents.zip without PIN")
	}

	doRaw := func(method, path string, headers map[string]string, withAuth bool) (*http.Response, []byte) {
		t.Helper()
		req, err := http.NewRequest(method, f.h.srv.URL+path, nil)
		if err != nil {
			t.Fatal(err)
		}
		for k, v := range headers {
			req.Header.Set(k, v)
		}
		if withAuth {
			for _, c := range f.h.cookie {
				req.AddCookie(c)
			}
		}
		resp, err := f.h.client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		raw, _ := io.ReadAll(resp.Body)
		return resp, raw
	}

	// 3. Public /sign/{code} returns separateDocumentPdfs=true and NO storage keys.
	resp, raw := doRaw("GET", "/api/v1/sign/"+code, map[string]string{"X-Signing-Pin": "2468"}, false)
	if resp.StatusCode != 200 {
		t.Fatalf("public open with PIN: %d %s", resp.StatusCode, string(raw))
	}
	rawJSON := string(raw)
	if !strings.Contains(rawJSON, `"separateDocumentPdfs":true`) {
		t.Fatalf("public open missing separateDocumentPdfs: %s", rawJSON)
	}
	if strings.Contains(rawJSON, "pdfKey") || strings.Contains(rawJSON, "signedPdfKey") || strings.Contains(rawJSON, "frozen-doc-") {
		t.Fatalf("public open leaked internal storage keys: %s", rawJSON)
	}

	// 4. Public /documents/1/pdf with PIN returns sent PDF with headers.
	resp, raw = doRaw("GET", "/api/v1/sign/"+code+"/documents/1/pdf", map[string]string{"X-Signing-Pin": "2468"}, false)
	if resp.StatusCode != 200 || resp.Header.Get("X-Signing-Pdf-Kind") != "sent" || resp.Header.Get("X-Signing-Pdf-Scope") != "document" {
		t.Fatalf("public doc1 sent: code=%d kind=%s scope=%s", resp.StatusCode, resp.Header.Get("X-Signing-Pdf-Kind"), resp.Header.Get("X-Signing-Pdf-Scope"))
	}
	if !bytes.HasPrefix(raw, []byte("%PDF-")) {
		t.Fatal("expected valid PDF bytes")
	}
	// Out-of-range returns 404.
	resp, _ = doRaw("GET", "/api/v1/sign/"+code+"/documents/3/pdf", map[string]string{"X-Signing-Pin": "2468"}, false)
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("expected 404 for doc 3, got %d", resp.StatusCode)
	}

	// 5. Public /documents.zip with PIN returns valid 2-file ZIP.
	resp, raw = doRaw("GET", "/api/v1/sign/"+code+"/documents.zip", map[string]string{"X-Signing-Pin": "2468"}, false)
	if resp.StatusCode != 200 || resp.Header.Get("Content-Type") != "application/zip" {
		t.Fatalf("public zip: code=%d ct=%s", resp.StatusCode, resp.Header.Get("Content-Type"))
	}
	zr, err := zip.NewReader(bytes.NewReader(raw), int64(len(raw)))
	if err != nil || len(zr.File) != 2 {
		t.Fatalf("expected 2 files in public zip, err=%v len=%d", err, len(zr.File))
	}

	// 6. Legacy team /pdf endpoint returns combined PDF with X-Signing-Pdf-Scope: combined.
	resp, _ = doRaw("GET", "/api/v1/businesses/"+f.bizID+"/packages/"+pkgID+"/pdf", nil, true)
	if resp.StatusCode != 200 || resp.Header.Get("X-Signing-Pdf-Scope") != "combined" {
		t.Fatalf("team combined pdf: code=%d scope=%s", resp.StatusCode, resp.Header.Get("X-Signing-Pdf-Scope"))
	}

	// 7. Team /documents/1/pdf and /documents.zip work for authenticated member, fail 401 unauthenticated.
	resp, _ = doRaw("GET", "/api/v1/businesses/"+f.bizID+"/packages/"+pkgID+"/documents/1/pdf", nil, false)
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401 unauthenticated on team doc pdf, got %d", resp.StatusCode)
	}
	resp, _ = doRaw("GET", "/api/v1/businesses/"+f.bizID+"/packages/"+pkgID+"/documents/1/pdf?download=1", nil, true)
	if resp.StatusCode != 200 || !strings.HasPrefix(resp.Header.Get("Content-Disposition"), "attachment;") {
		t.Fatalf("team doc1 download: code=%d cd=%s", resp.StatusCode, resp.Header.Get("Content-Disposition"))
	}
	resp, raw = doRaw("GET", "/api/v1/businesses/"+f.bizID+"/packages/"+pkgID+"/documents.zip", nil, true)
	if resp.StatusCode != 200 || resp.Header.Get("Content-Type") != "application/zip" {
		t.Fatalf("team zip: code=%d ct=%s", resp.StatusCode, resp.Header.Get("Content-Type"))
	}

	// 8. Trash check: trashed package rejected on public /documents/1/pdf.
	pCur, _ := f.h.store.GetPackage(t.Context(), f.bizID, pkgID)
	now := time.Now().UTC()
	pCur.DeletedAt = &now
	_ = f.h.store.PutPackage(t.Context(), pCur)
	resp, _ = doRaw("GET", "/api/v1/sign/"+code+"/documents/1/pdf", map[string]string{"X-Signing-Pin": "2468"}, false)
	if resp.StatusCode == 200 {
		t.Fatal("trashed package must be rejected on public /documents/1/pdf")
	}

	// 9. Expiry check: expired package rejected on public /documents/1/pdf.
	pCur.DeletedAt = nil
	pCur.ExpiresAt = time.Now().UTC().Add(-time.Hour)
	_ = f.h.store.PutPackage(t.Context(), pCur)
	resp, _ = doRaw("GET", "/api/v1/sign/"+code+"/documents/1/pdf", map[string]string{"X-Signing-Pin": "2468"}, false)
	if resp.StatusCode == 200 {
		t.Fatal("expired package must be rejected on public /documents/1/pdf")
	}
}
