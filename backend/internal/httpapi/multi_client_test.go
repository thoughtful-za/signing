package httpapi

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"net/http/httptest"

	"github.com/thoughtful-za/signing/internal/config"
	"github.com/thoughtful-za/signing/internal/crypto"
	"github.com/thoughtful-za/signing/internal/notify"
	"github.com/thoughtful-za/signing/internal/signing"
	"github.com/thoughtful-za/signing/internal/store"
)

func mcSamplePNG(t *testing.T) string {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, 80, 28))
	for x := 8; x < 72; x++ {
		img.Set(x, 14, color.NRGBA{R: 17, G: 32, B: 52, A: 255})
		img.Set(x, 15, color.NRGBA{R: 17, G: 32, B: 52, A: 255})
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return "data:image/png;base64," + base64.StdEncoding.EncodeToString(buf.Bytes())
}

func mcDo(t *testing.T, h *harness, method, path string, body any, headers map[string]string) (int, map[string]any, string) {
	t.Helper()
	var rdr bytes.Buffer
	if body != nil {
		if err := json.NewEncoder(&rdr).Encode(body); err != nil {
			t.Fatal(err)
		}
	}
	req, err := http.NewRequest(method, h.srv.URL+path, &rdr)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	if h.csrf != "" && !strings.HasPrefix(path, "/api/v1/sign/") {
		req.Header.Set("X-CSRF-Token", h.csrf)
	}
	for _, c := range h.cookie {
		if !strings.HasPrefix(path, "/api/v1/sign/") {
			req.AddCookie(c)
		}
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	res, err := h.client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	var raw bytes.Buffer
	_, _ = raw.ReadFrom(res.Body)
	var out map[string]any
	_ = json.Unmarshal(raw.Bytes(), &out)
	return res.StatusCode, out, raw.String()
}

func mcEnableSpecimen(t *testing.T, h *harness, biz string) string {
	t.Helper()
	_, me, _ := h.do("GET", "/api/v1/auth/me", nil)
	uid := me["user"].(map[string]any)["id"].(string)
	pngURL := mcSamplePNG(t)
	st, body, _ := h.do("POST", "/api/v1/businesses/"+biz+"/specimen", map[string]any{
		"method":       "draw",
		"signaturePng": pngURL,
		"initialsPng":  pngURL,
	})
	if st != 200 {
		t.Fatalf("capture specimen: %d %v", st, body)
	}
	st, body, _ = h.do("POST", "/api/v1/businesses/"+biz+"/members/"+uid+"/specimen/enable", map[string]any{})
	if st != 200 {
		t.Fatalf("enable specimen: %d %v", st, body)
	}
	mems, _ := h.store.ListMembers(t.Context(), biz)
	if len(mems) > 0 && mems[0].Title != "" {
		return mems[0].Title
	}
	return "Director"
}

func TestMultiClientTemplateOrphanProtection(t *testing.T) {
	h := newHarness(t)
	biz, _ := h.readyAdmin()

	tplBody := map[string]any{
		"name":        "Three Party Lease",
		"kind":        "html",
		"clientCount": 3,
		"clientRoles": []string{"Tenant", "Co-Tenant", "Guarantor"},
		"bodyHtml":    "<p>Lease between {{c1_name}}, {{c2_name}}, {{c3_name}}</p><p>{{c1_sig}} {{c2_sig}} {{c3_sig}} {{co_sig}}</p>",
		"fields": []map[string]any{
			{"id": "c1_name", "type": "fullname", "label": "Tenant Name", "party": "client", "required": true},
			{"id": "c2_name", "type": "fullname", "label": "Co-Tenant Name", "party": "client:2", "required": true},
			{"id": "c3_name", "type": "fullname", "label": "Guarantor Name", "party": "client:3", "required": true},
			{"id": "c1_sig", "type": "signature", "label": "Tenant Signature", "party": "client"},
			{"id": "c2_sig", "type": "signature", "label": "Co-Tenant Signature", "party": "client:2"},
			{"id": "c3_sig", "type": "signature", "label": "Guarantor Signature", "party": "client:3"},
			{"id": "co_sig", "type": "signature", "label": "Landlord Signature", "party": "company"},
		},
	}
	st, body, _ := h.do("POST", "/api/v1/businesses/"+biz+"/templates", tplBody)
	if st != 200 {
		t.Fatalf("save 3-client template: %d %v", st, body)
	}
	tid := body["template"].(map[string]any)["id"].(string)

	// Lowering clientCount to 2 without reassigning/removing Client 3's blocks must fail and name them.
	h.unpublishTemplate(biz, tid)
	tplBody["id"] = tid
	tplBody["clientCount"] = 2
	st, body, _ = h.do("PUT", "/api/v1/businesses/"+biz+"/templates/"+tid, tplBody)
	if st != 400 {
		t.Fatalf("expected 400 lowering clientCount with orphaned blocks, got %d %v", st, body)
	}
	errMsg := fmt.Sprint(body["error"])
	if !strings.Contains(errMsg, "Guarantor Name") || !strings.Contains(errMsg, "Guarantor Signature") {
		t.Fatalf("error should name orphaned blocks, got: %s", errMsg)
	}

	// Reassign Client 3's blocks to Client 2 -> lowering to 2 succeeds.
	fields := tplBody["fields"].([]map[string]any)
	fields[2]["party"] = "client:2"
	fields[5]["party"] = "client:2"
	h.unpublishTemplate(biz, tid)
	st, body, _ = h.do("PUT", "/api/v1/businesses/"+biz+"/templates/"+tid, tplBody)
	if st != 200 {
		t.Fatalf("expected 200 after reassigning blocks, got %d %v", st, body)
	}
}

func TestMultiClientMixedAgreementsAnyOrderPrivacyPINsAndAutoSign(t *testing.T) {
	h := newHarness(t)
	biz, _ := h.readyAdmin()
	adminTitle := mcEnableSpecimen(t, h, biz)
	pngURL := mcSamplePNG(t)

	// Template A: 3 clients + company auto-sign + page initials.
	st, bodyA, _ := h.do("POST", "/api/v1/businesses/"+biz+"/templates", map[string]any{
		"name":                     "Joint Facility Agreement",
		"kind":                     "html",
		"clientCount":              3,
		"clientRoles":              []string{"Primary", "Co-Applicant", "Guarantor"},
		"signingTitles":            []string{adminTitle},
		"autoSign":                 true,
		"requireInitialsEveryPage": true,
		"bodyHtml":                 "<p>Agreement for {{c1_name}} (ID {{c1_id}}), {{c2_name}} (ID {{c2_id}}), {{c3_name}}.</p><p>{{c1_sig}} {{c2_sig}} {{c3_sig}} {{co_sig}}</p>",
		"fields": []map[string]any{
			{"id": "c1_name", "type": "fullname", "label": "Primary Name", "party": "client", "required": true, "safeForAutoSign": true},
			{"id": "c1_id", "type": "idpassport", "label": "Primary ID", "party": "client", "required": true, "safeForAutoSign": true},
			{"id": "c2_name", "type": "fullname", "label": "Co-Applicant Name", "party": "client:2", "required": true, "safeForAutoSign": true},
			{"id": "c2_id", "type": "idpassport", "label": "Co-Applicant ID", "party": "client:2", "required": true, "safeForAutoSign": true},
			{"id": "c3_name", "type": "fullname", "label": "Guarantor Name", "party": "client:3", "required": true, "safeForAutoSign": true},
			{"id": "c1_sig", "type": "signature", "label": "Primary Signature", "party": "client"},
			{"id": "c2_sig", "type": "signature", "label": "Co-Applicant Signature", "party": "client:2"},
			{"id": "c3_sig", "type": "signature", "label": "Guarantor Signature", "party": "client:3"},
			{"id": "co_sig", "type": "signature", "label": "Company Signature", "party": "company"},
		},
	})
	if st != 200 {
		t.Fatalf("save template A: %d %v", st, bodyA)
	}
	tidA := bodyA["template"].(map[string]any)["id"].(string)

	// Template B: 1 client only (Client 1 is the same person across agreements).
	st, bodyB, _ := h.do("POST", "/api/v1/businesses/"+biz+"/templates", map[string]any{
		"name":          "Primary Direct Debit Mandate",
		"kind":          "html",
		"clientCount":   1,
		"signingTitles": []string{adminTitle},
		"autoSign":      true,
		"bodyHtml":      "<p>Mandate for {{b1_bank}}</p><p>{{b1_sig}}</p>",
		"fields": []map[string]any{
			{"id": "b1_bank", "type": "short", "label": "Bank Name", "party": "client", "required": true, "safeForAutoSign": true},
			{"id": "b1_sig", "type": "signature", "label": "Mandate Signature", "party": "client"},
		},
	})
	if st != 200 {
		t.Fatalf("save template B: %d %v", st, bodyB)
	}
	tidB := bodyB["template"].(map[string]any)["id"].(string)

	// Reject ambiguous input (both clients and clientName).
	st, badAmb, _ := h.do("POST", "/api/v1/businesses/"+biz+"/packages", map[string]any{
		"name":        "Ambiguous",
		"templateIds": []string{tidA, tidB},
		"clientName":  "Alice",
		"clients":     []map[string]any{{"name": "Alice"}, {"name": "Bob"}, {"name": "Carol"}},
	})
	if st != 400 || !strings.Contains(fmt.Sprint(badAmb["error"]), "not both") {
		t.Fatalf("expected 400 for ambiguous input, got %d %v", st, badAmb)
	}

	// Reject wrong client count (2 instead of 3).
	st, badCnt, _ := h.do("POST", "/api/v1/businesses/"+biz+"/packages", map[string]any{
		"name":        "Too Few",
		"templateIds": []string{tidA, tidB},
		"clients":     []map[string]any{{"name": "Alice"}, {"name": "Bob"}},
	})
	if st != 400 || !strings.Contains(fmt.Sprint(badCnt["error"]), "require 3 clients") {
		t.Fatalf("expected 400 for wrong client count, got %d %v", st, badCnt)
	}

	// Draft with 3 clients and Idempotency-Key (per-client PINs: C1=1111, C2=2222, C3=none).
	draftPayload := map[string]any{
		"name":        "Joint Pack",
		"templateIds": []string{tidA, tidB},
		"clients": []map[string]any{
			{"name": "Alice Mokoena", "email": "alice@example.com", "phone": "+27820000001", "pin": "1111"},
			{"name": "Bob Ndlovu", "email": "bob@example.com", "phone": "+27820000002", "pin": "2222"},
			{"name": "Carol van Wyk", "email": "carol@example.com", "phone": "+27820000003"},
		},
	}
	st1, d1, _ := mcDo(t, h, "POST", "/api/v1/businesses/"+biz+"/packages", draftPayload, map[string]string{"Idempotency-Key": "mc-idem-1"})
	if st1 != 200 {
		t.Fatalf("draft 3-client package: %d %v", st1, d1)
	}
	st2, d2, _ := mcDo(t, h, "POST", "/api/v1/businesses/"+biz+"/packages", draftPayload, map[string]string{"Idempotency-Key": "mc-idem-1"})
	if st2 != 200 {
		t.Fatalf("idempotent retry: %d %v", st2, d2)
	}
	pkgID := d1["package"].(map[string]any)["id"].(string)
	if pkgID != d2["package"].(map[string]any)["id"].(string) {
		t.Fatalf("idempotency failed: %s != %s", pkgID, d2["package"].(map[string]any)["id"].(string))
	}

	// Send -> 3 distinct short links.
	st, sendOut, _ := h.do("POST", "/api/v1/businesses/"+biz+"/packages/"+pkgID+"/send", map[string]any{})
	if st != 200 {
		t.Fatalf("send: %d %v", st, sendOut)
	}
	links := sendOut["links"].([]any)
	if len(links) != 3 {
		t.Fatalf("expected 3 links, got %d", len(links))
	}
	c1Code := links[0].(map[string]any)["shortCode"].(string)
	c2Code := links[1].(map[string]any)["shortCode"].(string)
	c3Code := links[2].(map[string]any)["shortCode"].(string)
	if c1Code == c2Code || c2Code == c3Code || c1Code == c3Code {
		t.Fatalf("codes must be distinct: %s %s %s", c1Code, c2Code, c3Code)
	}

	// PIN enforcement: C1 fails without PIN or with C2's PIN.
	if code, _, _ := mcDo(t, h, "GET", "/api/v1/sign/"+c1Code, nil, nil); code != 400 {
		t.Fatalf("C1 without PIN should fail, got %d", code)
	}
	if code, _, _ := mcDo(t, h, "GET", "/api/v1/sign/"+c1Code, nil, map[string]string{"X-Signing-Pin": "2222"}); code != 400 {
		t.Fatalf("C1 with C2 PIN should fail, got %d", code)
	}

	// Sign in reverse order: Client 3 first (no PIN)!
	st, c3Body, c3Raw := mcDo(t, h, "GET", "/api/v1/sign/"+c3Code, nil, nil)
	if st != 200 {
		t.Fatalf("C3 open: %d %s", st, c3Raw)
	}
	c3Docs := c3Body["documents"].([]any)
	if len(c3Docs) != 1 || c3Docs[0].(map[string]any)["name"] != "Joint Facility Agreement" {
		t.Fatalf("C3 should only see Joint Facility Agreement, got %v", c3Docs)
	}
	// Privacy: C3 response must NOT leak Alice/Bob emails, phones, or shortCodes.
	if strings.Contains(c3Raw, "alice@example.com") || strings.Contains(c3Raw, "+27820000001") || strings.Contains(c3Raw, c1Code) {
		t.Fatalf("C3 response leaked another client's private metadata!")
	}
	// C3 attempting to write C1's field or mark must be rejected!
	if code, _, raw := mcDo(t, h, "POST", "/api/v1/sign/"+c3Code+"/fields", map[string]any{"fieldId": "c1_name", "value": "Hacked"}, nil); code != 400 {
		t.Fatalf("C3 writing C1 field must fail, got %d %s", code, raw)
	}
	if code, _, raw := mcDo(t, h, "POST", "/api/v1/sign/"+c3Code+"/marks", map[string]any{"fieldId": "c1_sig", "kind": "signature", "method": "draw", "imagePng": pngURL}, nil); code != 400 {
		t.Fatalf("C3 signing C1 box must fail, got %d %s", code, raw)
	}

	// C3 completes their part.
	for _, call := range []struct {
		path string
		body map[string]any
	}{
		{"/consent", map[string]any{}},
		{"/fields", map[string]any{"fieldId": "c3_name", "value": "Carol van Wyk"}},
		{"/marks", map[string]any{"fieldId": "page-initials", "kind": "initials", "method": "draw", "imagePng": pngURL}},
		{"/marks", map[string]any{"fieldId": "c3_sig", "kind": "signature", "method": "draw", "imagePng": pngURL}},
		{"/complete", map[string]any{}},
	} {
		if code, _, raw := mcDo(t, h, "POST", "/api/v1/sign/"+c3Code+call.path, call.body, nil); code != 200 {
			t.Fatalf("C3 %s failed: %d %s", call.path, code, raw)
		}
	}
	pkgAfterC3, _ := h.store.GetPackage(t.Context(), biz, pkgID)
	if pkgAfterC3.Status != store.PkgHalfSigned || pkgAfterC3.ClientCompletedAt != nil {
		t.Fatalf("after C3 only, expected half-signed with nil ClientCompletedAt, got %s %v", pkgAfterC3.Status, pkgAfterC3.ClientCompletedAt)
	}

	// Client 1 opens (sees BOTH agreements A and B!) and fills ID number + fields.
	c1Hdr := map[string]string{"X-Signing-Pin": "1111"}
	st, c1Body, _ := mcDo(t, h, "GET", "/api/v1/sign/"+c1Code, nil, c1Hdr)
	if st != 200 {
		t.Fatalf("C1 open: %d %v", st, c1Body)
	}
	if len(c1Body["documents"].([]any)) != 2 {
		t.Fatalf("C1 should see both agreements, got %d", len(c1Body["documents"].([]any)))
	}
	for _, call := range []struct {
		path string
		body map[string]any
	}{
		{"/consent", map[string]any{}},
		{"/fields", map[string]any{"fieldId": "c1_name", "value": "Alice Mokoena"}},
		{"/fields", map[string]any{"fieldId": "c1_id", "value": "8901015009081"}},
		{"/fields", map[string]any{"fieldId": "b1_bank", "value": "FNB"}},
		{"/marks", map[string]any{"fieldId": "page-initials", "kind": "initials", "method": "draw", "imagePng": pngURL}},
		{"/marks", map[string]any{"fieldId": "c1_sig", "kind": "signature", "method": "draw", "imagePng": pngURL}},
		{"/marks", map[string]any{"fieldId": "b1_sig", "kind": "signature", "method": "draw", "imagePng": pngURL}},
	} {
		if code, _, raw := mcDo(t, h, "POST", "/api/v1/sign/"+c1Code+call.path, call.body, c1Hdr); code != 200 {
			t.Fatalf("C1 %s failed: %d %s", call.path, code, raw)
		}
	}

	// Client 2 opens BEFORE C1 finishes -> C1's SA ID number MUST be masked!
	c2Hdr := map[string]string{"X-Signing-Pin": "2222"}
	st, c2Body, c2Raw := mcDo(t, h, "GET", "/api/v1/sign/"+c2Code, nil, c2Hdr)
	if st != 200 {
		t.Fatalf("C2 open: %d %s", st, c2Raw)
	}
	if strings.Contains(c2Raw, "8901015009081") {
		t.Fatalf("C2 must NOT see C1's raw SA ID number before signing!")
	}
	vals2 := c2Body["values"].(map[string]any)
	if vals2["c1_name"].(map[string]any)["value"] != "Alice Mokoena" {
		t.Fatalf("C2 should see C1 fullname, got %v", vals2["c1_name"])
	}
	if !strings.HasSuffix(vals2["c1_id"].(map[string]any)["value"].(string), "081") {
		t.Fatalf("C2 should see masked c1_id, got %v", vals2["c1_id"])
	}

	// Client 2 prepares fields/marks, then C1 and C2 submit SIMULTANEOUSLY!
	for _, call := range []struct {
		path string
		body map[string]any
	}{
		{"/consent", map[string]any{}},
		{"/fields", map[string]any{"fieldId": "c2_name", "value": "Bob Ndlovu"}},
		{"/fields", map[string]any{"fieldId": "c2_id", "value": "9002026009082"}},
		{"/marks", map[string]any{"fieldId": "page-initials", "kind": "initials", "method": "draw", "imagePng": pngURL}},
		{"/marks", map[string]any{"fieldId": "c2_sig", "kind": "signature", "method": "draw", "imagePng": pngURL}},
	} {
		if code, _, raw := mcDo(t, h, "POST", "/api/v1/sign/"+c2Code+call.path, call.body, c2Hdr); code != 200 {
			t.Fatalf("C2 %s failed: %d %s", call.path, code, raw)
		}
	}

	var wg sync.WaitGroup
	var code1, code2 int
	var raw1, raw2 string
	start := make(chan struct{})
	wg.Add(2)
	go func() {
		defer wg.Done()
		<-start
		code1, _, raw1 = mcDo(t, h, "POST", "/api/v1/sign/"+c1Code+"/complete", map[string]any{}, c1Hdr)
	}()
	go func() {
		defer wg.Done()
		<-start
		code2, _, raw2 = mcDo(t, h, "POST", "/api/v1/sign/"+c2Code+"/complete", map[string]any{}, c2Hdr)
	}()
	close(start)
	wg.Wait()

	if code1 != 200 || code2 != 200 {
		t.Fatalf("simultaneous completes failed: C1=%d (%s) C2=%d (%s)", code1, raw1, code2, raw2)
	}

	finalPkg, err := h.store.GetPackage(t.Context(), biz, pkgID)
	if err != nil {
		t.Fatal(err)
	}
	if finalPkg.Status != store.PkgSigned || finalPkg.SignedPDFKey == "" {
		t.Fatalf("expected signed package with PDF, got status=%s key=%q", finalPkg.Status, finalPkg.SignedPDFKey)
	}
	for _, c := range finalPkg.Clients {
		if c.CompletedAt == nil {
			t.Fatalf("client %d missing CompletedAt", c.Index)
		}
	}
	events, _ := h.store.ListAudit(t.Context(), pkgID)
	sealedCount := 0
	completedCount := 0
	for _, ev := range events {
		if ev.Action == "sealed" {
			sealedCount++
		}
		if ev.Action == "client_completed" {
			completedCount++
		}
	}
	if sealedCount != 1 {
		t.Fatalf("expected exactly 1 sealed event (no double completion), got %d", sealedCount)
	}
	if completedCount != 3 {
		t.Fatalf("expected 3 client_completed events, got %d", completedCount)
	}

	if blob, err := h.store.GetBlob(t.Context(), finalPkg.SignedPDFKey); err == nil && len(blob.Bytes) > 0 {
		outDir := "/workspace/signing-multi-client-notes/pdfs"
		_ = os.MkdirAll(outDir, 0o755)
		_ = os.WriteFile(filepath.Join(outDir, "3-client-signed.pdf"), blob.Bytes, 0o644)
	}
}

func TestMultiClientDeclineAndPerClientExpiryResend(t *testing.T) {
	h := newHarness(t)
	biz, _ := h.readyAdmin()

	st, bodyT, _ := h.do("POST", "/api/v1/businesses/"+biz+"/templates", map[string]any{
		"name":        "Two Party NDA",
		"kind":        "html",
		"clientCount": 2,
		"clientRoles": []string{"Discloser", "Recipient"},
		"bodyHtml":    "<p>NDA {{c1_sig}} {{c2_sig}}</p>",
		"fields": []map[string]any{
			{"id": "c1_sig", "type": "signature", "label": "Discloser Signature", "party": "client"},
			{"id": "c2_sig", "type": "signature", "label": "Recipient Signature", "party": "client:2"},
		},
	})
	if st != 200 {
		t.Fatalf("save template: %d %v", st, bodyT)
	}
	tid := bodyT["template"].(map[string]any)["id"].(string)

	st, draft1, _ := h.do("POST", "/api/v1/businesses/"+biz+"/packages", map[string]any{
		"name":        "NDA Resend Test",
		"templateIds": []string{tid},
		"clients": []map[string]any{
			{"name": "First Person", "email": "first@example.com"},
			{"name": "Second Person", "email": "second@example.com"},
		},
	})
	if st != 200 {
		t.Fatalf("draft: %d %v", st, draft1)
	}
	pkgID := draft1["package"].(map[string]any)["id"].(string)
	st, _, _ = h.do("POST", "/api/v1/businesses/"+biz+"/packages/"+pkgID+"/send", map[string]any{})
	if st != 200 {
		t.Fatalf("send: %d", st)
	}
	pkg, _ := h.store.GetPackage(t.Context(), biz, pkgID)
	c1Code, c2Code := pkg.Clients[0].ShortCode, pkg.Clients[1].ShortCode

	// Expire ONLY Client 2's link.
	pkg.Clients[1].ExpiresAt = time.Now().UTC().Add(-2 * time.Hour)
	_ = h.store.PutPackage(t.Context(), pkg)

	if code, _, _ := mcDo(t, h, "GET", "/api/v1/sign/"+c1Code, nil, nil); code != 200 {
		t.Fatalf("C1 should still open, got %d", code)
	}
	if code, _, raw := mcDo(t, h, "GET", "/api/v1/sign/"+c2Code, nil, nil); code != 400 || !strings.Contains(raw, "expired") {
		t.Fatalf("C2 should be expired, got %d %s", code, raw)
	}

	// Resend ONLY Client 2 -> keeps same ShortCode and reopens!
	st, _, _ = h.do("POST", "/api/v1/businesses/"+biz+"/packages/"+pkgID+"/send", map[string]any{"clientIndex": 2})
	if st != 200 {
		t.Fatalf("resend C2: %d", st)
	}
	if code, _, raw := mcDo(t, h, "GET", "/api/v1/sign/"+c2Code, nil, nil); code != 200 {
		t.Fatalf("C2 should open after resend with same code, got %d %s", code, raw)
	}

	// Client 2 declines -> stops package immediately for Client 1 and records who declined.
	code, _, raw := mcDo(t, h, "POST", "/api/v1/sign/"+c2Code+"/decline", map[string]any{"reason": "Clause 4 needs revision"}, nil)
	if code != 200 {
		t.Fatalf("C2 decline failed: %d %s", code, raw)
	}
	afterDec, _ := h.store.GetPackage(t.Context(), biz, pkgID)
	if afterDec.Status != store.PkgDeclined || !strings.Contains(afterDec.DeclinedBy, "Second Person") {
		t.Fatalf("expected declined by Second Person, got status=%s by=%q", afterDec.Status, afterDec.DeclinedBy)
	}
	if code, _, raw := mcDo(t, h, "POST", "/api/v1/sign/"+c1Code+"/consent", map[string]any{}, nil); code != 400 || !strings.Contains(raw, "declined") {
		t.Fatalf("C1 consent after decline must fail, got %d %s", code, raw)
	}
}

func TestMultiClientMaximum10ClientsAndManualCountersign(t *testing.T) {
	h := newHarness(t)
	biz, _ := h.readyAdmin()
	adminTitle := mcEnableSpecimen(t, h, biz)
	pngURL := mcSamplePNG(t)

	var bodyParts []string
	var fields []map[string]any
	var roles []string
	for i := 1; i <= 10; i++ {
		party := "client"
		if i > 1 {
			party = fmt.Sprintf("client:%d", i)
		}
		roles = append(roles, fmt.Sprintf("Partner %d", i))
		fid := fmt.Sprintf("sig_%d", i)
		bodyParts = append(bodyParts, fmt.Sprintf("<p>Partner %d: {{%s}}</p>", i, fid))
		fields = append(fields, map[string]any{
			"id": fid, "type": "signature", "label": fmt.Sprintf("Partner %d Signature", i), "party": party,
		})
	}
	bodyParts = append(bodyParts, "<p>Company: {{co_sig}}</p>")
	fields = append(fields, map[string]any{"id": "co_sig", "type": "signature", "label": "Company Signature", "party": "company"})

	st, bodyT, _ := h.do("POST", "/api/v1/businesses/"+biz+"/templates", map[string]any{
		"name":          "Ten Partner Resolution",
		"kind":          "html",
		"clientCount":   10,
		"clientRoles":   roles,
		"signingTitles": []string{adminTitle},
		"autoSign":      false,
		"bodyHtml":      strings.Join(bodyParts, ""),
		"fields":        fields,
	})
	if st != 200 {
		t.Fatalf("save 10-client template: %d %v", st, bodyT)
	}
	tid := bodyT["template"].(map[string]any)["id"].(string)

	// 11 clients must be rejected.
	if st11, _, _ := h.do("POST", "/api/v1/businesses/"+biz+"/templates", map[string]any{
		"name": "Eleven", "kind": "html", "clientCount": 11, "bodyHtml": "<p>Too many</p>",
	}); st11 != 400 {
		t.Fatalf("expected 400 for 11 clients, got %d", st11)
	}

	var clientsIn []map[string]any
	for i := 1; i <= 10; i++ {
		clientsIn = append(clientsIn, map[string]any{
			"name":  fmt.Sprintf("Partner %d Name", i),
			"email": fmt.Sprintf("p%d@example.com", i),
		})
	}
	st, dr, _ := h.do("POST", "/api/v1/businesses/"+biz+"/packages", map[string]any{
		"name":        "Board Resolution 10",
		"templateIds": []string{tid},
		"clients":     clientsIn,
	})
	if st != 200 {
		t.Fatalf("draft 10-client package: %d %v", st, dr)
	}
	pkgID := dr["package"].(map[string]any)["id"].(string)

	st, _, _ = h.do("POST", "/api/v1/businesses/"+biz+"/packages/"+pkgID+"/send", map[string]any{})
	if st != 200 {
		t.Fatalf("send: %d", st)
	}
	pkg, _ := h.store.GetPackage(t.Context(), biz, pkgID)
	if len(pkg.Clients) != 10 {
		t.Fatalf("expected 10 clients, got %d", len(pkg.Clients))
	}

	for i := 0; i < 10; i++ {
		code := pkg.Clients[i].ShortCode
		if c, _, raw := mcDo(t, h, "POST", "/api/v1/sign/"+code+"/consent", map[string]any{}, nil); c != 200 {
			t.Fatalf("P%d consent: %d %s", i+1, c, raw)
		}
		if c, _, raw := mcDo(t, h, "POST", "/api/v1/sign/"+code+"/marks", map[string]any{
			"fieldId": fmt.Sprintf("sig_%d", i+1), "kind": "signature", "method": "draw", "imagePng": pngURL,
		}, nil); c != 200 {
			t.Fatalf("P%d mark: %d %s", i+1, c, raw)
		}
		if c, _, raw := mcDo(t, h, "POST", "/api/v1/sign/"+code+"/complete", map[string]any{}, nil); c != 200 {
			t.Fatalf("P%d complete: %d %s", i+1, c, raw)
		}
	}

	waiting, _ := h.store.GetPackage(t.Context(), biz, pkgID)
	if waiting.Status != store.PkgPendingReview {
		t.Fatalf("expected pending_review after 10 clients, got %s", waiting.Status)
	}
	st, cs, _ := h.do("POST", "/api/v1/businesses/"+biz+"/packages/"+pkgID+"/countersign", map[string]any{})
	if st != 200 {
		t.Fatalf("countersign: %d %v", st, cs)
	}
	done, _ := h.store.GetPackage(t.Context(), biz, pkgID)
	if done.Status != store.PkgSigned || done.SignedPDFKey == "" {
		t.Fatalf("expected signed after countersign, got %s", done.Status)
	}
	if blob, err := h.store.GetBlob(t.Context(), done.SignedPDFKey); err == nil && len(blob.Bytes) > 0 {
		outDir := "/workspace/signing-multi-client-notes/pdfs"
		_ = os.MkdirAll(outDir, 0o755)
		_ = os.WriteFile(filepath.Join(outDir, "10-client-signed.pdf"), blob.Bytes, 0o644)
	}
}

func TestMultiClientNamesRequiredBeforeSendAndLegacyNoNameStillWorks(t *testing.T) {
	h := newHarness(t)
	biz, _ := h.readyAdmin()
	pngURL := mcSamplePNG(t)

	// 1. One-client template: draft with blank/spaces-only name succeeds, send is refused naming Client 1.
	st, bodyT1, _ := h.do("POST", "/api/v1/businesses/"+biz+"/templates", map[string]any{
		"name": "Solo Agreement", "kind": "html", "clientCount": 1,
		"bodyHtml": "<p>Solo {{sig1}}</p>",
		"fields":   []map[string]any{{"id": "sig1", "type": "signature", "label": "Signature", "party": "client"}},
	})
	if st != 200 {
		t.Fatalf("save T1: %d %v", st, bodyT1)
	}
	tid1 := bodyT1["template"].(map[string]any)["id"].(string)

	st, dr1, _ := h.do("POST", "/api/v1/businesses/"+biz+"/packages", map[string]any{
		"name": "Blank Solo Draft", "templateIds": []string{tid1}, "clientName": "   ",
	})
	if st != 200 {
		t.Fatalf("draft with blank name should succeed, got %d %v", st, dr1)
	}
	pid1 := dr1["package"].(map[string]any)["id"].(string)

	st, sendErr1, _ := h.do("POST", "/api/v1/businesses/"+biz+"/packages/"+pid1+"/send", map[string]any{})
	if st != 400 || !strings.Contains(fmt.Sprint(sendErr1["error"]), "Client 1") {
		t.Fatalf("send with spaces-only name must fail naming Client 1, got %d %v", st, sendErr1)
	}

	// Fill in Client 1's name via PATCH -> send now succeeds!
	st, _, _ = h.do("PATCH", "/api/v1/businesses/"+biz+"/packages/"+pid1, map[string]any{
		"clientName": "Thabo Mbeki",
	})
	if st != 200 {
		t.Fatalf("PATCH draft clientName failed: %d", st)
	}
	st, sendOk1, _ := h.do("POST", "/api/v1/businesses/"+biz+"/packages/"+pid1+"/send", map[string]any{})
	if st != 200 {
		t.Fatalf("send after adding name failed: %d %v", st, sendOk1)
	}

	// 2. Template grows from 1 client to 2 clients AFTER draft was created -> send refused naming role/Client 2!
	st, drGrow, _ := h.do("POST", "/api/v1/businesses/"+biz+"/packages", map[string]any{
		"name": "Growing Template Draft", "templateIds": []string{tid1}, "clientName": "Lerato Dlamini",
	})
	if st != 200 {
		t.Fatalf("draft before growth: %d %v", st, drGrow)
	}
	pidGrow := drGrow["package"].(map[string]any)["id"].(string)

	// Grow template T1 to 2 clients with roles ["Tenant", "Guarantor"].
	h.unpublishTemplate(biz, tid1)
	st, _, _ = h.do("PUT", "/api/v1/businesses/"+biz+"/templates/"+tid1, map[string]any{
		"id": tid1, "name": "Solo Agreement", "kind": "html", "autoSign": true,
		"clientCount": 2, "clientRoles": []string{"Tenant", "Guarantor"},
		"bodyHtml": "<p>Two {{sig1}} {{sig2}}</p>",
		"fields": []map[string]any{
			{"id": "sig1", "type": "signature", "label": "Tenant Sig", "party": "client"},
			{"id": "sig2", "type": "signature", "label": "Guarantor Sig", "party": "client:2"},
		},
	})
	if st != 200 {
		t.Fatalf("grow template to 2 clients: %d", st)
	}
	h.publishTemplate(biz, tid1)

	// Send must be refused naming Guarantor (Client 2)!
	st, sendGrowErr, _ := h.do("POST", "/api/v1/businesses/"+biz+"/packages/"+pidGrow+"/send", map[string]any{})
	if st != 400 || !strings.Contains(fmt.Sprint(sendGrowErr["error"]), "Guarantor (Client 2)") {
		t.Fatalf("expected 400 naming Guarantor (Client 2), got %d %v", st, sendGrowErr)
	}

	// Add both client names via PATCH -> send succeeds!
	st, _, _ = h.do("PATCH", "/api/v1/businesses/"+biz+"/packages/"+pidGrow, map[string]any{
		"clients": []map[string]any{
			{"name": "Lerato Dlamini"},
			{"name": "Sipho Nkosi"},
		},
	})
	if st != 200 {
		t.Fatalf("PATCH 2 clients failed: %d", st)
	}
	st, sendGrowOk, _ := h.do("POST", "/api/v1/businesses/"+biz+"/packages/"+pidGrow+"/send", map[string]any{})
	if st != 200 {
		t.Fatalf("send after adding 2nd client name failed: %d %v", st, sendGrowOk)
	}

	// 3. Legacy ALREADY-SENT package without a client name keeps working (open, resend, sign)!
	sentPkg, _ := h.store.GetPackage(t.Context(), biz, pid1)
	sentPkg.ClientName = ""
	sentPkg.Clients = nil
	sentPkg.ExpiresAt = time.Now().UTC().Add(-1 * time.Hour)
	_ = h.store.PutPackage(t.Context(), sentPkg)

	// Resend still works on already-sent nameless package!
	st, _, _ = h.do("POST", "/api/v1/businesses/"+biz+"/packages/"+pid1+"/send", map[string]any{})
	if st != 200 {
		t.Fatalf("resend of already-sent nameless package must still work, got %d", st)
	}
	code := sentPkg.ShortCode
	if c, _, raw := mcDo(t, h, "GET", "/api/v1/sign/"+code, nil, nil); c != 200 {
		t.Fatalf("open already-sent nameless package failed: %d %s", c, raw)
	}
	for _, call := range []struct {
		path string
		body map[string]any
	}{
		{"/consent", map[string]any{}},
		{"/marks", map[string]any{"fieldId": "sig1", "kind": "signature", "method": "draw", "imagePng": pngURL}},
		{"/complete", map[string]any{}},
	} {
		if c, _, raw := mcDo(t, h, "POST", "/api/v1/sign/"+code+call.path, call.body, nil); c != 200 {
			t.Fatalf("sign already-sent nameless package %s failed: %d %s", call.path, c, raw)
		}
	}
}

func TestMultiClientDynamoRoundTrip(t *testing.T) {
	st := store.NewFakeDynamo()
	n := notify.NewMemory()
	signer, err := signing.NewLocalSigner()
	if err != nil {
		t.Fatalf("local signer: %v", err)
	}
	cfg := config.Config{
		PublicOrigin: "http://signing.test", SignupCodeSalt: "test-salt",
		SignupCodeHash: crypto.HashSignupCode("test-salt", testCode),
		SessionSecret:  "test-session", OTPPepper: "test-pepper", TOTPKey: "test-totp-key",
		LocalMode: true, RateSignupLimit: 20, RateSignLimit: 100, RateSealLimit: 30,
	}
	h := &harness{t: t, notify: n, client: httptest.NewServer(nil).Client()}
	h.app = New(cfg, st, n, signer)
	h.srv = httptest.NewServer(h.app.Handler())
	t.Cleanup(h.srv.Close)
	h.refreshCSRF()
	bizID, _ := h.readyAdmin()

	status, body, _ := h.do("POST", "/api/v1/businesses/"+bizID+"/templates", map[string]any{
		"name":        "2-Client Dynamo Agreement",
		"kind":        "html",
		"bodyHtml":    "<p>Lease between {{c1_sig}} and {{c2_sig}}</p>",
		"clientCount": 2,
		"clientRoles": []string{"Tenant", "Guarantor"},
		"fields": []map[string]any{
			{"id": "c1_sig", "type": "signature", "party": "client", "label": "Tenant Signature", "required": true},
			{"id": "c2_sig", "type": "signature", "party": "client:2", "label": "Guarantor Signature", "required": true},
		},
	})
	if status != 200 {
		t.Fatalf("create template: %d %v", status, body)
	}
	tmplID := body["template"].(map[string]any)["id"].(string)

	status, body, _ = h.do("POST", "/api/v1/businesses/"+bizID+"/packages", map[string]any{
		"name":        "Dynamo Lease",
		"templateIds": []string{tmplID},
		"clients": []map[string]any{
			{"index": 1, "name": "Alice Dynamo", "pin": "1111"},
			{"index": 2, "name": "Bob Dynamo", "pin": "2222"},
		},
	})
	if status != 200 {
		t.Fatalf("draft package: %d %v", status, body)
	}
	pkgID := body["package"].(map[string]any)["id"].(string)

	status, body, _ = h.do("POST", "/api/v1/businesses/"+bizID+"/packages/"+pkgID+"/send", map[string]any{})
	if status != 200 {
		t.Fatalf("send package: %d %v", status, body)
	}
	links := body["links"].([]any)
	code1 := links[0].(map[string]any)["shortCode"].(string)
	code2 := links[1].(map[string]any)["shortCode"].(string)

	// Verify PIN isolation persisted through DynamoDB (ClientPINHashes)
	sWrong, _, _ := mcDo(t, h, "GET", "/api/v1/sign/"+code2, nil, map[string]string{"X-Signing-Pin": "1111"})
	if sWrong != 400 && sWrong != 401 && sWrong != 403 {
		t.Fatalf("expected PIN rejection when using Client 1 PIN on Client 2 link via DynamoDB, got %d", sWrong)
	}
	sOk, bOk, _ := mcDo(t, h, "GET", "/api/v1/sign/"+code2, nil, map[string]string{"X-Signing-Pin": "2222"})
	if sOk != 200 {
		t.Fatalf("expected 200 with Client 2 PIN via DynamoDB, got %d %v", sOk, bOk)
	}
	if cur := bOk["currentClient"].(map[string]any); cur["name"] != "Bob Dynamo" {
		t.Fatalf("expected Bob Dynamo, got %v", cur)
	}
	s1Ok, b1Ok, _ := mcDo(t, h, "GET", "/api/v1/sign/"+code1, nil, map[string]string{"X-Signing-Pin": "1111"})
	if s1Ok != 200 || b1Ok["currentClient"].(map[string]any)["name"] != "Alice Dynamo" {
		t.Fatalf("expected Alice Dynamo via DynamoDB, got %d %v", s1Ok, b1Ok)
	}
}
