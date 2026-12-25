package httpapi

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestDuplicateBasic(t *testing.T) {
	e := newSREnv(t, newHarness(t))
	h := e.h
	id, code := e.sent(t, "Lerato Nkosi agreement")
	_ = code
	st, prev, _ := h.do("GET", e.path(id)+"/duplicate", nil)
	if st != 200 {
		t.Fatalf("preview %d %v", st, prev)
	}
	pj, _ := json.Marshal(prev)
	t.Logf("preview %s", pj)
	st, res, _ := h.do("POST", e.path(id)+"/duplicate", map[string]any{"clientName": "Sipho Dube", "clientEmail": "sipho@example.com", "clientPhone": "+27830000000"})
	rj, _ := json.Marshal(res)
	t.Logf("dup %d %s", st, rj)
	if st != 201 {
		t.Fatalf("dup failed")
	}
	np := res["package"].(map[string]any)
	nid := np["id"].(string)
	if st, body := e.send(t, nid); st == 200 {
		t.Fatalf("sent before check: %v", body)
	} else {
		t.Logf("send before check %d %v", st, body)
	}
	st, ck, _ := h.do("POST", e.path(nid)+"/duplicate-check", map[string]any{"confirm": true})
	t.Logf("check %d %v", st, ck)
	st, body := e.send(t, nid)
	t.Logf("send %d %v", st, body)
	if strings.Contains(string(rj), "Lerato") {
		t.Fatalf("old client leaked")
	}
}
