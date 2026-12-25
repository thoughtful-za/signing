package httpapi

import (
	"testing"
)

func TestAutoSignRuleIdempotencyReplayMixed(t *testing.T) {
	h := newHarness(t)
	bizID, _ := h.readyAdmin()
	mk := func(name string, auto bool) string {
		st, body, _ := h.do("POST", "/api/v1/businesses/"+bizID+"/templates", map[string]any{
			"name": name, "kind": "html", "bodyHtml": "<p>" + name + "</p>", "footerHtml": "Page",
			"signingTitles": []string{"Administrator"}, "autoSign": auto,
			"fields":        []map[string]any{{"id": "sig", "type": "signature", "party": "client", "label": "Signature"}},
		})
		if st != 200 {
			t.Fatalf("template %d %v", st, body)
		}
		return body["template"].(map[string]any)["id"].(string)
	}
	a := mk("Auto One", true)
	b := mk("Manual Two", false)
	path := "/api/v1/businesses/" + bizID + "/packages"
	body := map[string]any{"name": "Mixed", "templateIds": []string{a, b}, "clientName": "Test Client"}
	st, b1, _ := h.doKeyHeader("POST", path, "", "Idempotency-Key", "mixed-1", body)
	if st != 200 {
		t.Fatalf("create %d %v", st, b1)
	}
	if b1["autoSign"].(map[string]any)["enabled"].(bool) {
		t.Fatalf("mixed package should not be auto-sign: %v", b1["autoSign"])
	}
	st, b2, hdr := h.doKeyHeader("POST", path, "", "Idempotency-Key", "mixed-1", body)
	if st != 200 || hdr.Get("Idempotent-Replayed") != "true" {
		t.Fatalf("replay %d %v", st, b2)
	}
	if b2["package"].(map[string]any)["id"] != b1["package"].(map[string]any)["id"] {
		t.Fatal("replay created a different package")
	}
	if b2["autoSign"].(map[string]any)["enabled"].(bool) {
		t.Fatalf("replay should report auto-sign off: %v", b2["autoSign"])
	}
	if b2["autoSign"].(map[string]any)["warning"] != b1["autoSign"].(map[string]any)["warning"] {
		t.Fatalf("replay warning differs: %v vs %v", b2["autoSign"], b1["autoSign"])
	}

	// Both auto-sign: replay still reports auto-sign on.
	c := mk("Auto Three", true)
	body2 := map[string]any{"name": "Both", "templateIds": []string{a, c}, "clientName": "Test Client"}
	st, c1, _ := h.doKeyHeader("POST", path, "", "Idempotency-Key", "both-1", body2)
	st2, c2, hdr2 := h.doKeyHeader("POST", path, "", "Idempotency-Key", "both-1", body2)
	if st != 200 || st2 != 200 || hdr2.Get("Idempotent-Replayed") != "true" {
		t.Fatalf("both %d %d", st, st2)
	}
	if !c1["autoSign"].(map[string]any)["enabled"].(bool) || !c2["autoSign"].(map[string]any)["enabled"].(bool) {
		t.Fatalf("both auto should be enabled: %v %v", c1["autoSign"], c2["autoSign"])
	}
}
