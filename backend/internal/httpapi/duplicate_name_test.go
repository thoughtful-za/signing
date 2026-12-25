package httpapi

import (
	"strings"
	"testing"
)

func TestDuplicateNeedsClientNameBeforeConfirmAndSend(t *testing.T) {
	e := newDupEnv(t)
	h := e.h
	st, body, _ := h.do("POST", "/api/v1/businesses/"+e.biz+"/packages", map[string]any{"name": "Named original", "templateIds": []string{e.tmpl}, "clientName": "Old Person"})
	if st != 200 {
		t.Fatalf("draft %d %v", st, body)
	}
	id := body["package"].(map[string]any)["id"].(string)

	for _, blank := range []any{nil, "", "   "} {
		in := map[string]any{}
		if blank != nil {
			in["clientName"] = blank
		}
		st, res, raw := h.do("POST", e.path(id)+"/duplicate", in)
		if st != 201 {
			t.Fatalf("duplicate %d %s", st, raw)
		}
		nid := res["package"].(map[string]any)["id"].(string)
		st, ck, _ := h.do("POST", e.path(nid)+"/duplicate-check", map[string]any{"confirm": true})
		msg, _ := ck["error"].(string)
		if st != 400 || ck["code"] != "client_name_missing" || !strings.Contains(msg, "new client's name") {
			t.Errorf("confirm with blank name %q: %d %v", blank, st, ck)
		}
		if st, b, _ := h.do("POST", e.path(nid)+"/send", map[string]any{}); st == 200 {
			t.Errorf("sent with blank name %q: %v", blank, b)
		}
		// Give the name in the check step, then confirm and send.
		st, ck, _ = h.do("POST", e.path(nid)+"/duplicate-check", map[string]any{"confirm": true, "clientName": "  Sipho Dube "})
		if st != 200 {
			t.Fatalf("confirm with name %d %v", st, ck)
		}
		if e.stored(t, nid).ClientName != "Sipho Dube" {
			t.Errorf("name not saved: %q", e.stored(t, nid).ClientName)
		}
		if st, b, _ := h.do("POST", e.path(nid)+"/send", map[string]any{}); st != 200 {
			t.Errorf("send after naming %d %v", st, b)
		}
	}
}
