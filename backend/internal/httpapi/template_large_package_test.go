package httpapi

import (
	"fmt"
	"strings"
	"testing"
)

func longContractHTML(pages int) string {
	var b strings.Builder
	b.WriteString("<h1>SERVICE AGREEMENT</h1>")
	for p := 0; p < pages; p++ {
		for i := 0; i < 40; i++ {
			fmt.Fprintf(&b, "<p><strong>Clause %d.%d</strong> The tenant shall pay the monthly rent on or before the first day of each month, and the landlord shall keep the premises in good repair.</p>", p+1, i+1)
		}
		if p < pages-1 {
			b.WriteString(`<div class="page-break"></div>`)
		}
	}
	return b.String()
}

func TestLongTemplatesPackageSendSignPDF(t *testing.T) {
	h := newHarness(t)
	biz, _ := h.readyAdmin()
	body := longContractHTML(12)
	t.Logf("body chars %d", len([]rune(body)))
	var ids []string
	for i := 0; i < 2; i++ {
		st, created, raw := h.do("POST", "/api/v1/businesses/"+biz+"/templates", map[string]any{
			"name": fmt.Sprintf("Long agreement %d", i+1), "kind": "html", "bodyHtml": body, "footerHtml": "Page X of Y",
			"fields": []map[string]any{{"id": "sig", "type": "signature", "party": "client", "label": "Signature"}},
		})
		if st != 200 {
			t.Fatalf("save: %d %.300s", st, raw)
		}
		ids = append(ids, created["template"].(map[string]any)["id"].(string))
	}
	st, draft, raw := h.do("POST", "/api/v1/businesses/"+biz+"/packages", map[string]any{"name": "Long package", "templateIds": ids, "clientName": "Lerato Nkosi", "clientEmail": "lerato@example.co.za", "clientPhone": "+27821234567"})
	if st != 200 {
		t.Fatalf("draft: %d %.300s", st, raw)
	}
	pid := draft["package"].(map[string]any)["id"].(string)
	st, sent, raw := h.do("POST", "/api/v1/businesses/"+biz+"/packages/"+pid+"/send", map[string]any{})
	if st != 200 {
		t.Fatalf("send: %d %.300s", st, raw)
	}
	code := sent["package"].(map[string]any)["shortCode"].(string)
	st, view, raw := h.do("GET", "/api/v1/sign/"+code, nil)
	if st != 200 {
		t.Fatalf("sign view: %d %.300s", st, raw)
	}
	if !strings.Contains(string(raw), "Clause 12.40") {
		t.Fatal("signing view missing end of long agreement")
	}
	t.Logf("sign view bytes %d", len(raw))
	_ = view
	st, _, raw = h.do("GET", "/api/v1/sign/"+code+"/document.pdf", nil)
	if st != 200 || !strings.HasPrefix(string(raw), "%PDF") {
		t.Fatalf("sent pdf: %d %.100s", st, raw)
	}
	if st, done := signAsClient(t, h, code, ""); st != 200 {
		t.Fatalf("complete: %d %v", st, done)
	}
	st, _, raw = h.do("GET", "/api/v1/businesses/"+biz+"/packages/"+pid+"/signed.pdf", nil)
	if st != 200 {
		st, _, raw = h.do("GET", "/api/v1/sign/"+code+"/document.pdf", nil)
	}
	if st != 200 || !strings.HasPrefix(string(raw), "%PDF") {
		t.Fatalf("finished pdf: %d %.100s", st, raw)
	}
	t.Logf("pdf bytes %d", len(raw))
}
