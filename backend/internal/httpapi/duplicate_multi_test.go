package httpapi

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/thoughtful-za/signing/internal/store"
)

func dmTemplate(t *testing.T, h *harness, biz, name string, count int, roles []string, auto bool, titles []string) string {
	t.Helper()
	fields := []map[string]any{}
	body := "<p>" + name + ".</p>"
	for i := 1; i <= count; i++ {
		party := "client"
		if i > 1 {
			party = fmt.Sprintf("client:%d", i)
		}
		fields = append(fields, map[string]any{"id": fmt.Sprintf("n%d", i), "type": "fullname", "label": fmt.Sprintf("Client %d name", i), "party": party, "safeForAutoSign": true})
		fields = append(fields, map[string]any{"id": fmt.Sprintf("s%d", i), "type": "signature", "label": fmt.Sprintf("Client %d signature", i), "party": party})
		body += fmt.Sprintf("<p>{{n%d}} {{s%d}}</p>", i, i)
	}
	fields = append(fields, map[string]any{"id": "note", "type": "short", "label": "Team note", "party": "company"})
	fields = append(fields, map[string]any{"id": "price", "type": "short", "label": "Price", "party": "company"})
	body += "<p>{{note}} {{price}} {{co}}</p>"
	co := map[string]any{"id": "co", "type": "signature", "label": "Business signature", "party": "company"}
	fields = append(fields, co)
	in := map[string]any{"name": name, "kind": "html", "clientCount": count, "clientRoles": roles, "bodyHtml": body, "fields": fields}
	if auto {
		in["autoSign"] = true
		in["signingTitles"] = titles
	}
	st, res, raw := h.do("POST", "/api/v1/businesses/"+biz+"/templates", in)
	if st != 200 {
		t.Fatalf("template %s: %d %s", name, st, raw)
	}
	return res["template"].(map[string]any)["id"].(string)
}

func dmPkg(t *testing.T, h *harness, biz string, body map[string]any) map[string]any {
	t.Helper()
	st, res, raw := h.do("POST", "/api/v1/businesses/"+biz+"/packages", body)
	if st != 200 {
		t.Fatalf("package: %d %s", st, raw)
	}
	return res["package"].(map[string]any)
}

func TestDuplicateMultiClientTwoAndThree(t *testing.T) {
	h := newHarness(t)
	biz, _ := h.readyAdmin()
	title := mcEnableSpecimen(t, h, biz)
	png := mcSamplePNG(t)
	base := "/api/v1/businesses/" + biz + "/packages/"

	tA := dmTemplate(t, h, biz, "Lease", 3, []string{"Tenant", "Co-tenant", "Guarantor"}, true, []string{title})
	tB := dmTemplate(t, h, biz, "Rules", 1, nil, true, []string{title})

	// Original 3-client package, sent, with team values and client-filled values.
	orig := dmPkg(t, h, biz, map[string]any{
		"name": "Lease for Alice Mokoena", "templateIds": []string{tA, tB},
		"clients": []map[string]any{
			{"name": "Alice Mokoena", "email": "alice@example.com", "phone": "+27820000001", "pin": "1111"},
			{"name": "Bob Ndlovu", "email": "bob@example.com", "phone": "+27820000002", "pin": "2222"},
			{"name": "Carol van Wyk", "email": "carol@example.com", "phone": "+27820000003"},
		},
		"fields": map[string]any{"note": map[string]any{"value": "Call Bob Ndlovu about parking"}, "price": map[string]any{"value": "R5000"}},
	})
	oid := orig["id"].(string)
	st, sent, raw := h.do("POST", base+oid+"/send", map[string]any{})
	if st != 200 {
		t.Fatalf("send original %d %s", st, raw)
	}
	olinks := sent["links"].([]any)
	// Client 2 signs something so we can check it is not copied.
	c2 := olinks[1].(map[string]any)["shortCode"].(string)
	for _, call := range []struct{ p string; b map[string]any }{
		{"/consent", map[string]any{}},
		{"/fields", map[string]any{"fieldId": "n2", "value": "Bob Ndlovu"}},
		{"/marks", map[string]any{"fieldId": "s2", "kind": "signature", "method": "draw", "imagePng": png}},
	} {
		if code, _, r := mcDo(t, h, "POST", "/api/v1/sign/"+c2+call.p, call.b, map[string]string{"X-Signing-Pin": "2222"}); code != 200 {
			t.Fatalf("orig c2 %s: %d %s", call.p, code, r)
		}
	}

	st, prev, raw := h.do("GET", base+oid+"/duplicate", nil)
	if st != 200 {
		t.Fatalf("preview %d %s", st, raw)
	}
	pc := prev["clients"].([]any)
	if len(pc) != 3 || pc[1].(map[string]any)["role"] != "Co-tenant" || pc[1].(map[string]any)["pinRequired"] != true || pc[2].(map[string]any)["pinRequired"] == true {
		t.Fatalf("preview clients %v", pc)
	}
	if strings.Contains(string(raw), "Bob") || strings.Contains(string(raw), "bob@") {
		t.Fatalf("preview leaked old client: %s", raw)
	}

	// Wrong count refused.
	st, bad, _ := h.do("POST", base+oid+"/duplicate", map[string]any{"clients": []map[string]any{{"name": "X"}}})
	if st != 400 || bad["code"] != "client_count" {
		t.Fatalf("wrong count %d %v", st, bad)
	}
	st, bad, _ = h.do("POST", base+oid+"/duplicate", map[string]any{"clientName": "X"})
	if st != 400 {
		t.Fatalf("legacy on multi %d %v", st, bad)
	}

	// Duplicate with Client 2 name blank (spaces), pins for 1 and 2.
	st, dup, raw := h.do("POST", base+oid+"/duplicate", map[string]any{"clients": []map[string]any{
		{"name": "Dan Botha", "email": "dan@example.com", "phone": "+27830000001", "pin": "3333"},
		{"name": "   ", "pin": "4444"},
		{"name": "Eve Adams", "email": "eve@example.com"},
	}})
	if st != 201 {
		t.Fatalf("duplicate %d %s", st, raw)
	}
	np := dup["package"].(map[string]any)
	nid := np["id"].(string)
	cls := np["clients"].([]any)
	if len(cls) != 3 || np["clientName"] != "Dan Botha" {
		t.Fatalf("dup clients %v", np)
	}
	if np["name"] != "Lease for Alice Mokoena" {
		t.Logf("name %v", np["name"])
	}
	stored, _ := h.store.GetPackage(t.Context(), biz, nid)
	if len(stored.Marks) != 0 {
		t.Fatalf("marks copied")
	}
	if _, ok := stored.Fields["n2"]; ok {
		t.Fatalf("client-filled value copied: %v", stored.Fields)
	}
	if stored.Clients[0].PINHash == "" || stored.Clients[1].PINHash == "" || stored.Clients[2].PINHash != "" {
		t.Fatalf("pins not stored per client")
	}
	osrc, _ := h.store.GetPackage(t.Context(), biz, oid)
	if stored.Clients[1].PINHash == osrc.Clients[1].PINHash {
		t.Fatalf("old pin copied")
	}
	if stored.PINHash != stored.Clients[0].PINHash {
		t.Fatalf("top-level pin hash not synced")
	}

	st, ck, raw := h.do("GET", base+nid+"/duplicate-check", nil)
	if st != 200 {
		t.Fatalf("check %d %s", st, raw)
	}
	flagged := false
	for _, v := range ck["teamValues"].([]any) {
		m := v.(map[string]any)
		if m["fieldId"] == "note" && m["mentionsOldClient"] == true {
			flagged = true
		}
	}
	if !flagged {
		t.Fatalf("team note mentioning old Client 2 not flagged: %s", raw)
	}
	st, ck, _ = h.do("POST", base+nid+"/duplicate-check", map[string]any{"confirm": true})
	if st != 400 {
		t.Fatalf("confirm should fail %d %v", st, ck)
	}
	// Clear the old name, still missing Client 2 name.
	st, ck, _ = h.do("POST", base+nid+"/duplicate-check", map[string]any{"confirm": false, "fields": map[string]any{"note": map[string]any{"value": "Call about parking"}}})
	if st != 200 {
		t.Fatalf("save note %d %v", st, ck)
	}
	st, ck, _ = h.do("POST", base+nid+"/duplicate-check", map[string]any{"confirm": true, "fields": map[string]any{"note": map[string]any{"value": "Call about parking"}}})
	msg, _ := ck["error"].(string)
	if st != 400 || ck["code"] != "client_name_missing" || !strings.Contains(msg, "Co-tenant") {
		t.Fatalf("blank client 2 confirm: %d %v", st, ck)
	}
	if st, b, _ := h.do("POST", base+nid+"/send", map[string]any{}); st == 200 {
		t.Fatalf("sent unchecked %v", b)
	}
	st, ck, raw = h.do("POST", base+nid+"/duplicate-check", map[string]any{"confirm": true, "clients": []map[string]any{{"index": 2, "name": "Frank Mahlangu"}}})
	if st != 200 {
		t.Fatalf("confirm after naming %d %s", st, raw)
	}
	stored, _ = h.store.GetPackage(t.Context(), biz, nid)
	if stored.Clients[1].Name != "Frank Mahlangu" || stored.Clients[0].Name != "Dan Botha" || stored.Clients[1].PINHash == "" {
		t.Fatalf("client 2 name not saved or pin lost: %+v", stored.Clients)
	}
	st, s2, raw := h.do("POST", base+nid+"/send", map[string]any{})
	if st != 200 {
		t.Fatalf("send dup %d %s", st, raw)
	}
	links := s2["links"].([]any)
	if len(links) != 3 {
		t.Fatalf("links %v", links)
	}
	codes := []string{}
	for i, l := range links {
		c := l.(map[string]any)["shortCode"].(string)
		for _, o := range olinks {
			if o.(map[string]any)["shortCode"] == c {
				t.Fatalf("link %d reused original code", i)
			}
		}
		codes = append(codes, c)
	}
	if codes[0] == codes[1] || codes[1] == codes[2] {
		t.Fatalf("codes not distinct")
	}
	// PINs: new pins work, old pins do not.
	if code, _, _ := mcDo(t, h, "GET", "/api/v1/sign/"+codes[1], nil, map[string]string{"X-Signing-Pin": "2222"}); code == 200 {
		t.Fatalf("old pin opened duplicate")
	}
	if code, _, r := mcDo(t, h, "GET", "/api/v1/sign/"+codes[1], nil, map[string]string{"X-Signing-Pin": "4444"}); code != 200 {
		t.Fatalf("new pin c2 %d %s", code, r)
	}
	pins := []string{"3333", "4444", ""}
	fields := []string{"n1", "n2", "n3"}
	names := []string{"Dan Botha", "Frank Mahlangu", "Eve Adams"}
	// Reverse order: 3, 2, 1.
	for _, i := range []int{2, 1, 0} {
		hdr := map[string]string{}
		if pins[i] != "" {
			hdr["X-Signing-Pin"] = pins[i]
		}
		if code, _, r := mcDo(t, h, "GET", "/api/v1/sign/"+codes[i], nil, hdr); code != 200 {
			t.Fatalf("open %d: %d %s", i, code, r)
		}
		calls := []struct{ p string; b map[string]any }{
			{"/consent", map[string]any{}},
			{"/fields", map[string]any{"fieldId": fields[i], "value": names[i]}},
			{"/marks", map[string]any{"fieldId": "s" + fmt.Sprint(i+1), "kind": "signature", "method": "draw", "imagePng": png}},
		}
		if i == 0 {
			calls = append(calls, struct{ p string; b map[string]any }{"/fields", map[string]any{"fieldId": "b?", "value": ""}})
			calls = calls[:3]
		}
		for _, call := range calls {
			if code, _, r := mcDo(t, h, "POST", "/api/v1/sign/"+codes[i]+call.p, call.b, hdr); code != 200 {
				t.Fatalf("client %d %s: %d %s", i+1, call.p, code, r)
			}
		}
		if i == 0 {
			if code, _, r := mcDo(t, h, "POST", "/api/v1/sign/"+codes[i]+"/fields", map[string]any{"fieldId": "n1", "value": names[i]}, hdr); code != 200 {
				t.Fatalf("c1 %d %s", code, r)
			}
		}
		if code, _, r := mcDo(t, h, "POST", "/api/v1/sign/"+codes[i]+"/complete", map[string]any{}, hdr); code != 200 {
			t.Fatalf("complete %d: %d %s", i, code, r)
		}
	}
	done, _ := h.store.GetPackage(t.Context(), biz, nid)
	if done.Status != store.PkgSigned {
		t.Fatalf("expected auto-signed, got %s", done.Status)
	}
	if len(done.DocumentPDFs) != 2 {
		t.Fatalf("expected split PDFs, got %d", len(done.DocumentPDFs))
	}
	_ = json.Marshal
}

func TestDuplicateMultiClientKeepSameAndPinLater(t *testing.T) {
	h := newHarness(t)
	biz, _ := h.readyAdmin()
	base := "/api/v1/businesses/" + biz + "/packages/"
	tA := dmTemplate(t, h, biz, "Pair", 2, []string{"Buyer", "Seller"}, false, nil)
	orig := dmPkg(t, h, biz, map[string]any{
		"name": "Pair deal", "templateIds": []string{tA},
		"clients": []map[string]any{
			{"name": "Grace Khumalo", "pin": "5555"},
			{"name": "Henry Sithole"},
		},
		"fields": map[string]any{"note": map[string]any{"value": "Henry Sithole keeps the keys"}},
	})
	oid := orig["id"].(string)
	// Keep Client 2 the same: their name in a team value is fine.
	st, dup, raw := h.do("POST", base+oid+"/duplicate", map[string]any{"clients": []map[string]any{
		{"name": "Ivy Naidoo"}, {"keepSame": true},
	}})
	if st != 201 {
		t.Fatalf("dup %d %s", st, raw)
	}
	nid := dup["package"].(map[string]any)["id"].(string)
	if dup["pinNeeded"] != true {
		t.Fatalf("pin should be needed: %s", raw)
	}
	st, ck, raw := h.do("GET", base+nid+"/duplicate-check", nil)
	cc := ck["clients"].([]any)
	if cc[0].(map[string]any)["pinNeeded"] != true || cc[1].(map[string]any)["pinNeeded"] == true || cc[1].(map[string]any)["name"] != "Henry Sithole" {
		t.Fatalf("check clients %s", raw)
	}
	for _, v := range ck["teamValues"].([]any) {
		if v.(map[string]any)["mentionsOldClient"] == true {
			t.Fatalf("kept client flagged: %s", raw)
		}
	}
	st, ck, _ = h.do("POST", base+nid+"/duplicate-check", map[string]any{"confirm": true})
	if st != 400 || ck["code"] != "pin_needed" {
		t.Fatalf("confirm without pin %d %v", st, ck)
	}
	st, ck, raw = h.do("POST", base+nid+"/duplicate-check", map[string]any{"confirm": true, "clients": []map[string]any{{"index": 1, "name": "Ivy Naidoo", "pin": "6666"}, {"index": 2, "name": "Henry Sithole"}}})
	if st != 200 {
		t.Fatalf("confirm with pin %d %s", st, raw)
	}
	st, s, raw := h.do("POST", base+nid+"/send", map[string]any{})
	if st != 200 || len(s["links"].([]any)) != 2 {
		t.Fatalf("send %d %s", st, raw)
	}
	c1 := s["links"].([]any)[0].(map[string]any)["shortCode"].(string)
	if code, _, _ := mcDo(t, h, "GET", "/api/v1/sign/"+c1, nil, map[string]string{"X-Signing-Pin": "6666"}); code != 200 {
		t.Fatalf("pin set at check does not open: %d", code)
	}
}

func TestDuplicateMultiClientCountChangedInLatest(t *testing.T) {
	h := newHarness(t)
	biz, _ := h.readyAdmin()
	base := "/api/v1/businesses/" + biz + "/packages/"
	tA := dmTemplate(t, h, biz, "Grow", 2, []string{"One", "Two"}, false, nil)
	orig := dmPkg(t, h, biz, map[string]any{
		"name": "Grow deal", "templateIds": []string{tA},
		"clients": []map[string]any{{"name": "Jack Old"}, {"name": "Kim Old", "pin": "7777"}},
	})
	oid := orig["id"].(string)
	if st, _, raw := h.do("POST", base+oid+"/send", map[string]any{}); st != 200 {
		t.Fatalf("send %d %s", st, raw)
	}
	// Change the template to 3 clients and change its text.
	fields := []map[string]any{}
	body := "<p>Changed.</p>"
	for i := 1; i <= 3; i++ {
		party := "client"
		if i > 1 {
			party = fmt.Sprintf("client:%d", i)
		}
		fields = append(fields, map[string]any{"id": fmt.Sprintf("n%d", i), "type": "fullname", "label": fmt.Sprintf("Client %d name", i), "party": party})
		fields = append(fields, map[string]any{"id": fmt.Sprintf("s%d", i), "type": "signature", "label": fmt.Sprintf("Client %d signature", i), "party": party})
		body += fmt.Sprintf("<p>{{n%d}} {{s%d}}</p>", i, i)
	}
	fields = append(fields, map[string]any{"id": "note", "type": "short", "label": "Team note", "party": "company"}, map[string]any{"id": "price", "type": "short", "label": "Price", "party": "company"}, map[string]any{"id": "co", "type": "signature", "label": "Business signature", "party": "company"})
	body += "<p>{{note}} {{price}} {{co}}</p>"
	h.unpublishTemplate(biz, tA)
	st, _, raw := h.do("PUT", "/api/v1/businesses/"+biz+"/templates/"+tA, map[string]any{"name": "Grow", "kind": "html", "clientCount": 3, "clientRoles": []string{"One", "Two", "Three"}, "bodyHtml": body, "fields": fields})
	if st != 200 {
		t.Fatalf("update template %d %s", st, raw)
	}
	h.publishTemplate(biz, tA)
	st, prev, raw := h.do("GET", base+oid+"/duplicate", nil)
	if st != 200 || prev["wording"].(map[string]any)["choiceNeeded"] != true {
		t.Fatalf("preview %d %s", st, raw)
	}
	if len(prev["clients"].([]any)) != 2 || len(prev["latestClients"].([]any)) != 3 || prev["latestClients"].([]any)[2].(map[string]any)["role"] != "Three" {
		t.Fatalf("preview counts %s", raw)
	}
	// Original wording keeps 2 clients.
	st, d1, raw := h.do("POST", base+oid+"/duplicate", map[string]any{"wording": "original", "clients": []map[string]any{{"name": "Leo New"}, {"name": "Mia New", "pin": "8888"}}})
	if st != 201 || len(d1["package"].(map[string]any)["clients"].([]any)) != 2 {
		t.Fatalf("original wording %d %s", st, raw)
	}
	// Latest wording needs 3.
	st, d2, _ := h.do("POST", base+oid+"/duplicate", map[string]any{"wording": "latest", "clients": []map[string]any{{"name": "Leo New"}, {"name": "Mia New", "pin": "8888"}}})
	if st != 400 || d2["code"] != "client_count" {
		t.Fatalf("latest with 2 %d %v", st, d2)
	}
	st, d3, raw := h.do("POST", base+oid+"/duplicate", map[string]any{"wording": "latest", "clients": []map[string]any{{"name": "Leo New"}, {"name": "Mia New", "pin": "8888"}, {"name": "Ned New"}}})
	if st != 201 {
		t.Fatalf("latest with 3 %d %s", st, raw)
	}
	nid := d3["package"].(map[string]any)["id"].(string)
	cls := d3["package"].(map[string]any)["clients"].([]any)
	if len(cls) != 3 || cls[2].(map[string]any)["role"] != "Three" {
		t.Fatalf("latest clients %s", raw)
	}
	st, _, raw = h.do("POST", base+nid+"/duplicate-check", map[string]any{"confirm": true})
	if st != 200 {
		t.Fatalf("confirm %d %s", st, raw)
	}
	st, s, raw := h.do("POST", base+nid+"/send", map[string]any{})
	if st != 200 || len(s["links"].([]any)) != 3 {
		t.Fatalf("send latest %d %s", st, raw)
	}
}

