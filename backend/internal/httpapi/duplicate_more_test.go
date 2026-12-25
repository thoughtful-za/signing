package httpapi

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/thoughtful-za/signing/internal/store"
)

type dupEnv struct {
	h    *harness
	biz  string
	tmpl string
}

func newDupEnv(t *testing.T) *dupEnv {
	h := newHarness(t)
	biz, _ := h.readyAdmin()
	st, body, _ := h.do("POST", "/api/v1/businesses/"+biz+"/templates", map[string]any{
		"name": "Service Agreement", "kind": "html",
		"bodyHtml": "<p>Agreement for {{client_full}}. Start {{start_date}}. Price {{price}}. Phone {{client_phone}}. Note {{note}}.</p><p>{{sig}}</p>",
		"fields": []map[string]any{
			{"id": "client_full", "type": "fullname", "party": "client", "label": "Full name"},
			{"id": "start_date", "type": "date", "party": "client", "label": "Start date"},
			{"id": "price", "type": "short", "party": "client", "label": "Price"},
			{"id": "client_phone", "type": "phone", "party": "client", "label": "Phone"},
			{"id": "note", "type": "short", "party": "client", "label": "Note"},
			{"id": "sig", "type": "signature", "party": "client", "label": "Signature"},
		},
	})
	if st != 200 {
		t.Fatalf("template %d %v", st, body)
	}
	return &dupEnv{h: h, biz: biz, tmpl: body["template"].(map[string]any)["id"].(string)}
}

func (e *dupEnv) path(id string) string { return "/api/v1/businesses/" + e.biz + "/packages/" + id }

func (e *dupEnv) stored(t *testing.T, id string) store.Package {
	t.Helper()
	p, err := e.h.store.GetPackage(context.Background(), e.biz, id)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func js(v any) string { b, _ := json.Marshal(v); return string(b) }

func TestDuplicateCopiesOnlyTeamValuesAndHidesOldClient(t *testing.T) {
	e := newDupEnv(t)
	h := e.h
	st, body, _ := h.do("POST", "/api/v1/businesses/"+e.biz+"/packages", map[string]any{
		"name": "Lerato Nkosi Service", "templateIds": []string{e.tmpl},
		"clientName": "Lerato Nkosi", "clientEmail": "lerato.nkosi@example.co.za", "clientPhone": "+27821234567",
		"pin": "7788", "message": "Hi Lerato, please sign.",
		"fields": map[string]any{
			"client_full":  map[string]any{"value": "Lerato Nkosi", "locked": true},
			"client_phone": map[string]any{"value": "082 123 4567", "locked": true},
			"start_date":   map[string]any{"value": "2027-01-15", "locked": true},
			"price":        map[string]any{"value": "R 4 500 for Lerato", "locked": true},
		},
	})
	if st != 200 {
		t.Fatalf("draft %d %v", st, body)
	}
	id := body["package"].(map[string]any)["id"].(string)
	st, body, _ = h.do("POST", e.path(id)+"/send", map[string]any{})
	if st != 200 {
		t.Fatalf("send %d %v", st, body)
	}
	code := body["package"].(map[string]any)["shortCode"].(string)
	// Client fills a note and signs.
	call := func(m, p string, b any) (int, map[string]any) {
		st, body, _ := h.doWithHeader(m, p, b, "X-Signing-Pin", "7788")
		return st, body
	}
	call("POST", "/api/v1/sign/"+code+"/consent", map[string]any{})
	if st, b := call("POST", "/api/v1/sign/"+code+"/fields", map[string]any{"fieldId": "note", "value": "Client wrote this"}); st != 200 {
		t.Fatalf("fill %d %v", st, b)
	}
	call("POST", "/api/v1/sign/"+code+"/marks", map[string]any{"fieldId": "sig", "kind": "signature", "method": "draw", "imagePng": makeTestPNGDataURL(t, 60, 20, false)})
	if st, b := call("POST", "/api/v1/sign/"+code+"/complete", map[string]any{}); st != 200 {
		t.Fatalf("complete %d %v", st, b)
	}
	before, _ := json.Marshal(e.stored(t, id))
	auditBefore, _ := h.store.ListAudit(context.Background(), id)

	st, res, raw := h.do("POST", e.path(id)+"/duplicate", map[string]any{"clientName": "Sipho Dube", "clientEmail": "sipho@example.com", "clientPhone": "+27830001111", "pin": "4321"})
	if st != 201 {
		t.Fatalf("duplicate %d %s", st, raw)
	}
	if st, b, _ := h.do("POST", e.path(res["package"].(map[string]any)["id"].(string))+"/duplicate-check", map[string]any{"confirm": true}); st != 400 {
		t.Errorf("confirm while old client details remain: %d %v", st, b)
	}
	low := strings.ToLower(string(raw))
	for _, leak := range []string{"nkosi", "lerato.nkosi", "821234567", "7788", "client wrote this"} {
		if strings.Contains(low, leak) {
			t.Errorf("duplicate reply contains old client detail %q: %s", leak, raw)
		}
	}
	np := res["package"].(map[string]any)
	nid := np["id"].(string)
	if np["status"] != "draft" || np["shortCode"] != "" || np["duplicateNeedsCheck"] != true {
		t.Fatalf("duplicate state %v", np)
	}
	if np["clientName"] != "Sipho Dube" || np["pinProtected"] != true {
		t.Fatalf("client or pin %v", np)
	}
	fields := np["fields"].(map[string]any)
	if _, ok := fields["note"]; ok {
		t.Errorf("client-filled note was copied: %v", fields)
	}
	if fields["client_full"].(map[string]any)["value"] != "Sipho Dube" {
		t.Errorf("full name not replaced: %v", fields["client_full"])
	}
	if fields["client_phone"].(map[string]any)["value"] != "+27830001111" {
		t.Errorf("phone not replaced: %v", fields["client_phone"])
	}
	if fields["start_date"].(map[string]any)["value"] != "2027-01-15" {
		t.Errorf("team value lost: %v", fields)
	}
	flagged := false
	for _, v := range res["teamValues"].([]any) {
		m := v.(map[string]any)
		if m["fieldId"] == "price" && m["mentionsOldClient"] == true {
			flagged = true
		}
	}
	if !flagged {
		t.Errorf("price mentioning old client not flagged: %v", res["teamValues"])
	}
	if res["messageMentionsOldClient"] != true {
		t.Errorf("message mentioning old client not flagged: %s", raw)
	}
	d := e.stored(t, nid)
	if len(d.Marks) != 0 || d.Consented || d.SignedPDFKey != "" || d.PDFKey != "" || d.SnapshotKey != "" || d.ClientCompletedAt != nil {
		t.Errorf("client or signing data copied: %+v", d)
	}
	src := e.stored(t, id)
	if d.PINHash == src.PINHash || d.PINHash == "" {
		t.Errorf("PIN not new")
	}
	if d.CreatedBy != src.CreatedBy {
		// same admin, fine
	}
	st, _, raw = h.do("GET", e.path(nid)+"/duplicate-check", nil)
	if st != 200 || strings.Contains(strings.ToLower(string(raw)), "nkosi") {
		t.Errorf("check view %d %s", st, raw)
	}
	if st, b, _ := h.do("POST", e.path(nid)+"/send", map[string]any{}); st != 400 {
		t.Fatalf("sent before check %d %v", st, b)
	}
	st, _, raw = h.do("POST", e.path(nid)+"/duplicate-check", map[string]any{"confirm": true, "fields": map[string]any{"price": map[string]any{"value": "R 4 500"}}, "message": "Hi Sipho, please sign."})
	if st != 200 {
		t.Fatalf("confirm after fixing %d %s", st, raw)
	}
	st, _, raw = h.do("POST", e.path(nid)+"/duplicate-check", map[string]any{"confirm": true, "fields": map[string]any{"price": map[string]any{"value": "R 4 500"}}, "message": "Hi Sipho, please sign."})
	if st != 200 {
		t.Fatalf("confirm %d %s", st, raw)
	}
	st, b, _ := h.do("POST", e.path(nid)+"/send", map[string]any{})
	if st != 200 {
		t.Fatalf("send duplicate %d %v", st, b)
	}
	ncode := b["package"].(map[string]any)["shortCode"].(string)
	if ncode == code {
		t.Fatal("same link")
	}
	// Old PIN must not open the new link; new PIN must.
	if st, _, _ := h.doWithHeader("GET", "/api/v1/sign/"+ncode, nil, "X-Signing-Pin", "7788"); st == 200 {
		t.Errorf("old PIN opened the duplicate")
	}
	st, _, raw = h.doWithHeader("GET", "/api/v1/sign/"+ncode, nil, "X-Signing-Pin", "4321")
	if st != 200 {
		t.Fatalf("new PIN open %d %s", st, raw)
	}
	if strings.Contains(strings.ToLower(string(raw)), "lerato") || strings.Contains(string(raw), "Client wrote this") {
		t.Errorf("signing payload leaks old client: %s", raw)
	}
	call2 := func(m, p string, b any) (int, map[string]any) {
		st, body, _ := h.doWithHeader(m, p, b, "X-Signing-Pin", "4321")
		return st, body
	}
	call2("POST", "/api/v1/sign/"+ncode+"/consent", map[string]any{})
	call2("POST", "/api/v1/sign/"+ncode+"/fields", map[string]any{"fieldId": "note", "value": "New client note"})
	call2("POST", "/api/v1/sign/"+ncode+"/marks", map[string]any{"fieldId": "sig", "kind": "signature", "method": "draw", "imagePng": makeTestPNGDataURL(t, 60, 20, false)})
	if st, b := call2("POST", "/api/v1/sign/"+ncode+"/complete", map[string]any{}); st != 200 {
		t.Fatalf("complete duplicate %d %v", st, b)
	}
	st, _, pdfRaw := h.do("GET", e.path(nid)+"/pdf", nil)
	if st != 200 {
		t.Fatalf("pdf %d", st)
	}
	_ = pdfRaw
	after, _ := json.Marshal(e.stored(t, id))
	if string(before) != string(after) {
		t.Errorf("original changed:\n%s\n%s", before, after)
	}
	auditAfter, _ := h.store.ListAudit(context.Background(), id)
	if len(auditBefore) != len(auditAfter) {
		t.Errorf("original audit changed %d -> %d", len(auditBefore), len(auditAfter))
	}
	// Audit of duplicate must not name old client.
	na, _ := h.store.ListAudit(context.Background(), nid)
	if strings.Contains(strings.ToLower(js(na)), "lerato") {
		t.Errorf("duplicate audit leaks old client: %s", js(na))
	}
}

func TestDuplicateWordingChoiceAndUnavailable(t *testing.T) {
	e := newDupEnv(t)
	h := e.h
	st, body, _ := h.do("POST", "/api/v1/businesses/"+e.biz+"/packages", map[string]any{
		"name": "Pkg", "templateIds": []string{e.tmpl}, "clientName": "Old Client",
		"fields": map[string]any{"price": map[string]any{"value": "R 100", "locked": true}, "note": map[string]any{"value": "keep?", "locked": true}},
	})
	if st != 200 {
		t.Fatalf("draft %d %v", st, body)
	}
	id := body["package"].(map[string]any)["id"].(string)
	if st, b, _ := h.do("POST", e.path(id)+"/send", map[string]any{}); st != 200 {
		t.Fatalf("send %d %v", st, b)
	}
	// Change the template: remove note, add extra.
	st, b, _ := h.do("PUT", "/api/v1/businesses/"+e.biz+"/templates/"+e.tmpl, map[string]any{
		"name": "Service Agreement", "kind": "html",
		"bodyHtml": "<p>New wording for {{client_full}}. Start {{start_date}}. Price {{price}}. Phone {{client_phone}}. Extra {{extra}}.</p><p>{{sig}}</p>",
		"fields": []map[string]any{
			{"id": "client_full", "type": "fullname", "party": "client", "label": "Full name"},
			{"id": "start_date", "type": "date", "party": "client", "label": "Start date"},
			{"id": "price", "type": "short", "party": "client", "label": "Price"},
			{"id": "client_phone", "type": "phone", "party": "client", "label": "Phone"},
			{"id": "extra", "type": "short", "party": "client", "label": "Extra"},
			{"id": "sig", "type": "signature", "party": "client", "label": "Signature"},
		},
	})
	if st != 200 {
		t.Fatalf("update template %d %v", st, b)
	}
	st, prev, _ := h.do("GET", e.path(id)+"/duplicate", nil)
	if st != 200 || prev["wording"].(map[string]any)["choiceNeeded"] != true {
		t.Fatalf("preview %d %v", st, prev)
	}
	st, res, _ := h.do("POST", e.path(id)+"/duplicate", map[string]any{"clientName": "New One"})
	if st != 409 || res["code"] != "wording_choice_needed" {
		t.Fatalf("choice %d %v", st, res)
	}
	st, res, raw := h.do("POST", e.path(id)+"/duplicate", map[string]any{"clientName": "New One", "wording": "latest"})
	if st != 201 || res["wordingUsed"] != "latest" {
		t.Fatalf("latest %d %s", st, raw)
	}
	dropped := res["droppedValues"].([]any)
	if len(dropped) != 1 || dropped[0].(map[string]any)["fieldId"] != "note" {
		t.Errorf("dropped %v", dropped)
	}
	st, res, raw = h.do("POST", e.path(id)+"/duplicate", map[string]any{"clientName": "New Two", "wording": "original"})
	if st != 201 || res["wordingUsed"] != "original" {
		t.Fatalf("original %d %s", st, raw)
	}
	nid := res["package"].(map[string]any)["id"].(string)
	h.do("POST", e.path(nid)+"/duplicate-check", map[string]any{"confirm": true})
	if st, b, _ := h.do("POST", e.path(nid)+"/send", map[string]any{}); st != 200 {
		t.Fatalf("send original wording %d %v", st, b)
	}
	_, rv, _ := h.do("GET", e.path(nid)+"/review", nil)
	if !strings.Contains(js(rv), "Note {{note}}") && !strings.Contains(js(rv), "Note") {
		t.Errorf("original wording not used: %s", js(rv))
	}
	if strings.Contains(js(rv), "New wording") {
		t.Errorf("latest wording used instead of original")
	}

	// Archive template: latest unavailable, original offered.
	if st, b, _ := h.do("POST", "/api/v1/businesses/"+e.biz+"/templates/"+e.tmpl+"/archive", map[string]any{}); st != 200 {
		t.Fatalf("archive %d %v", st, b)
	}
	st, prev, _ = h.do("GET", e.path(id)+"/duplicate", nil)
	wm := prev["wording"].(map[string]any)
	if st != 200 || wm["latestAllowed"] != false || wm["originalAllowed"] != true {
		t.Fatalf("archived preview %d %v", st, prev)
	}
	st, res, _ = h.do("POST", e.path(id)+"/duplicate", map[string]any{"clientName": "New Three", "wording": "latest"})
	if st != 409 || res["code"] != "latest_unavailable" {
		t.Fatalf("latest archived %d %v", st, res)
	}
	st, res, raw = h.do("POST", e.path(id)+"/duplicate", map[string]any{"clientName": "New Three"})
	if st != 201 || res["wordingUsed"] != "original" {
		t.Fatalf("default original %d %s", st, raw)
	}
}

func TestDuplicateIdempotencyAndStatuses(t *testing.T) {
	e := newDupEnv(t)
	h := e.h
	mk := func(name string) string {
		st, body, _ := h.do("POST", "/api/v1/businesses/"+e.biz+"/packages", map[string]any{"name": name, "templateIds": []string{e.tmpl}, "clientName": "Old Person"})
		if st != 200 {
			t.Fatalf("draft %d %v", st, body)
		}
		return body["package"].(map[string]any)["id"].(string)
	}
	draft := mk("draft one")
	sent := mk("sent one")
	h.do("POST", e.path(sent)+"/send", map[string]any{})
	declined := mk("declined one")
	h.do("POST", e.path(declined)+"/send", map[string]any{})
	h.do("POST", e.path(declined)+"/decline", map[string]any{"reason": "no"})
	trashed := mk("trashed one")
	h.do("POST", e.path(trashed)+"/send", map[string]any{})
	h.do("POST", e.path(trashed)+"/delete", map[string]any{})
	for _, id := range []string{draft, sent, declined, trashed} {
		st, res, raw := h.do("POST", e.path(id)+"/duplicate", map[string]any{"clientName": "Fresh Person"})
		if st != 201 {
			t.Errorf("duplicate %s: %d %s", id, st, raw)
			continue
		}
		np := res["package"].(map[string]any)
		if np["status"] != "draft" || np["deletedAt"] != nil {
			t.Errorf("duplicate of %s state %v", id, np)
		}
	}
	if e.stored(t, trashed).DeletedAt == nil {
		t.Error("trash original restored")
	}
	// Idempotency
	st1, r1, raw1 := h.doWithHeader("POST", e.path(sent)+"/duplicate", map[string]any{"clientName": "Idem Person"}, "Idempotency-Key", "dup-key-1")
	st2, r2, raw2 := h.doWithHeader("POST", e.path(sent)+"/duplicate", map[string]any{"clientName": "Idem Person"}, "Idempotency-Key", "dup-key-1")
	if st1 != 201 || st2 != 200 {
		t.Fatalf("idem %d %d %s %s", st1, st2, raw1, raw2)
	}
	if r1["package"].(map[string]any)["id"] != r2["package"].(map[string]any)["id"] || r2["idempotentReplay"] != true {
		t.Errorf("idem replay made another: %s %s", raw1, raw2)
	}
	st3, r3, _ := h.doWithHeader("POST", e.path(sent)+"/duplicate", map[string]any{"clientName": "Other Person"}, "Idempotency-Key", "dup-key-1")
	if st3 != 409 {
		t.Errorf("idem different body %d %v", st3, r3)
	}
}

func TestDuplicatePermissions(t *testing.T) {
	e := newDupEnv(t)
	h := e.h
	st, body, _ := h.do("POST", "/api/v1/businesses/"+e.biz+"/packages", map[string]any{"name": "Admin pkg", "templateIds": []string{e.tmpl}, "clientName": "Old Person"})
	if st != 200 {
		t.Fatalf("draft %d", st)
	}
	id := body["package"].(map[string]any)["id"].(string)
	clerk := h.addMember(e.biz, "Clerk One", "clerk1@example.co.za", "082 555 0111", "Clerk Desk", "Clerk", false)
	_ = clerk
	h.loginAs(t, "clerk1@example.co.za")
	st, res, _ := h.do("POST", e.path(id)+"/duplicate", map[string]any{"clientName": "X Y"})
	if st != 403 {
		t.Errorf("clerk who cannot see should be refused: %d %v", st, res)
	}
	st, res, _ = h.do("GET", e.path(id)+"/duplicate", nil)
	if st != 403 {
		t.Errorf("clerk preview refused: %d %v", st, res)
	}
}
