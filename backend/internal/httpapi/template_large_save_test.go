package httpapi

import (
	"strings"
	"testing"
)

func TestSaveAndListLongTemplates(t *testing.T) {
	h := newHarness(t)
	biz, _ := h.readyAdmin()
	var b strings.Builder
	for i := 0; i < 18; i++ {
		b.WriteString(`<hr style="page-break-before: always" />`)
		for j := 0; j < 8; j++ {
			b.WriteString("<p style=\"text-align: justify\"><strong>Clause.</strong> The tenant shall pay the monthly rent on or before the first day of each month, and the landlord shall keep the premises in good repair for the whole term of this agreement.</p>")
		}
	}
	for b.Len() < 80000 {
		b.WriteString("<p>The parties record that this clause is part of the same agreement and does not add a new page by itself when it stays short.</p>")
	}
	body := b.String()
	st, created, raw := h.do("POST", "/api/v1/businesses/"+biz+"/templates", map[string]any{"name": "Long lease", "kind": "html", "bodyHtml": body})
	if st != 200 {
		t.Fatalf("save long template: %d %.300s", st, raw)
	}
	id := created["template"].(map[string]any)["id"].(string)
	st, got, raw := h.do("GET", "/api/v1/businesses/"+biz+"/templates/"+id, nil)
	if st != 200 || got["template"].(map[string]any)["bodyHtml"].(string) != body {
		t.Fatalf("get long template: %d %.200s", st, raw)
	}
	st, _, raw = h.do("GET", "/api/v1/businesses/"+biz+"/templates/"+id+"/preview", nil)
	if st != 200 {
		t.Fatalf("preview long template: %d %.200s", st, raw)
	}

	// Enough long templates to pass the list response limit.
	for i := 0; i < 60; i++ {
		st, _, raw = h.do("POST", "/api/v1/businesses/"+biz+"/templates", map[string]any{"name": "Long copy", "kind": "html", "bodyHtml": body})
		if st != 200 {
			t.Fatalf("save copy: %d %.200s", st, raw)
		}
	}
	st, _, raw = h.do("GET", "/api/v1/businesses/"+biz+"/templates", nil)
	if st != 200 {
		t.Fatalf("list: %d", st)
	}
	if len(raw) > 5_000_000 {
		t.Fatalf("list response too large: %d", len(raw))
	}
	if !strings.Contains(string(raw), "\"htmlOmitted\":true") {
		t.Fatalf("expected htmlOmitted in large list, size %d", len(raw))
	}
}
