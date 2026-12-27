package httpapi

import (
	"strings"
	"testing"
	"time"
)

func TestSignedDocumentsMatchVerifiedIdentityAndStayPrivate(t *testing.T) {
	h := newHarness(t)
	biz, tmpl := signedDocBiz(t, h)
	pkgID, code := sendSignedDocPackage(t, h, biz, tmpl, "Lease", "Lerato Nkosi", "lerato@example.co.za", "071 234 5678")
	finishClientSign(t, h, code)

	h.cookie = nil
	h.refreshCSRF()
	h.signup("Lerato Nkosi", "lerato@example.co.za", "0712345678")
	st, body, _ := h.do("GET", "/api/v1/signed-documents", nil)
	if st != 403 {
		t.Fatalf("unverified account must not see signed documents, got %d %v", st, body)
	}
	h.verifyBoth("lerato@example.co.za", "+27712345678")
	st, body, _ = h.do("GET", "/api/v1/signed-documents", nil)
	if st != 200 {
		t.Fatalf("list %d %v", st, body)
	}
	docs := body["documents"].([]any)
	if len(docs) != 1 {
		t.Fatalf("want 1 document, got %v", body)
	}
	got := docs[0].(map[string]any)
	if got["packageId"] != pkgID {
		t.Fatalf("package %v", got)
	}
	st, _, raw := h.do("GET", "/api/v1/signed-documents/"+biz+"/"+pkgID+"/pdf", nil)
	if st != 200 || len(raw) < 20 || !strings.Contains(string(raw[:8]), "%PDF") {
		t.Fatalf("download signed pdf %d %s", st, raw[:min(40, len(raw))])
	}

	h.cookie = nil
	h.refreshCSRF()
	h.signup("Sipho Dlamini", "sipho@example.co.za", "0821112233")
	h.verifyBoth("sipho@example.co.za", "+27821112233")
	st, body, _ = h.do("GET", "/api/v1/signed-documents", nil)
	if st != 200 {
		t.Fatalf("other list %d %v", st, body)
	}
	if docs := body["documents"].([]any); len(docs) != 0 {
		t.Fatalf("another signer must not see Lerato's document: %v", body)
	}
	st, body, _ = h.do("GET", "/api/v1/signed-documents/"+biz+"/"+pkgID, nil)
	if st != 404 {
		t.Fatalf("another signer must not open the document, got %d %v", st, body)
	}
}

func TestSignedDocumentsIncludeEarlierPackagesAndSurviveTrashFlag(t *testing.T) {
	h := newHarness(t)
	biz, tmpl := signedDocBiz(t, h)
	pkgID, code := sendSignedDocPackage(t, h, biz, tmpl, "Earlier lease", "Naledi Mokoena", "naledi@example.co.za", "0834445566")
	finishClientSign(t, h, code)

	p, err := h.store.GetPackage(t.Context(), biz, pkgID)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	p.DeletedAt = &now
	if err := h.store.PutPackage(t.Context(), p); err != nil {
		t.Fatal(err)
	}
	if err := h.store.ClearSignerIndexForTest(t.Context()); err != nil {
		t.Fatal(err)
	}

	h.cookie = nil
	h.refreshCSRF()
	h.signup("Naledi Mokoena", "naledi@example.co.za", "0834445566")
	h.verifyBoth("naledi@example.co.za", "+27834445566")
	st, body, _ := h.do("GET", "/api/v1/signed-documents", nil)
	if st != 200 {
		t.Fatalf("list %d %v", st, body)
	}
	docs := body["documents"].([]any)
	if len(docs) != 1 || docs[0].(map[string]any)["packageId"] != pkgID {
		t.Fatalf("earlier signed document missing: %v", body)
	}
	st, _, raw := h.do("GET", "/api/v1/signed-documents/"+biz+"/"+pkgID+"/pdf", nil)
	if st != 200 || !strings.Contains(string(raw[:8]), "%PDF") {
		t.Fatalf("signed pdf must remain after an old delete flag, got %d", st)
	}
}

func TestSignedPackageCannotBeDeletedAndPartialCounts(t *testing.T) {
	h := newHarness(t)
	biz, tmpl := signedDocBiz(t, h)
	pkgID, code := sendSignedDocPackage(t, h, biz, tmpl, "Partial", "Amina Patel", "amina@example.co.za", "0845556677")
	h.do("POST", "/api/v1/sign/"+code+"/consent", map[string]any{})
	h.do("POST", "/api/v1/sign/"+code+"/marks", map[string]any{"fieldId": "sig", "kind": "signature", "method": "draw", "imagePng": makeTestPNGDataURL(t, 60, 20, false)})
	st, body, _ := h.do("POST", "/api/v1/businesses/"+biz+"/packages/"+pkgID+"/delete", map[string]any{})
	if st != 400 || !strings.Contains(body["error"].(string), "kept forever") {
		t.Fatalf("partly signed delete: %d %v", st, body)
	}
	finishClientSign(t, h, code)
	st, body, _ = h.do("POST", "/api/v1/businesses/"+biz+"/packages/"+pkgID+"/delete", map[string]any{})
	if st != 400 {
		t.Fatalf("signed delete: %d %v", st, body)
	}
	st, body, _ = h.do("GET", "/api/v1/businesses/"+biz+"/packages/"+pkgID+"/review", nil)
	if st != 200 {
		t.Fatalf("review %d %v", st, body)
	}
	if body["canMoveToTrash"] != false {
		t.Fatalf("canMoveToTrash %v", body["canMoveToTrash"])
	}
	if !strings.Contains(fmtString(body["trashBlockedReason"]), "kept forever") {
		t.Fatalf("reason %v", body["trashBlockedReason"])
	}

	st, body, _ = h.do("POST", "/api/v1/businesses/"+biz+"/packages", map[string]any{
		"name": "Unsigned", "templateIds": []string{tmpl}, "clientName": "Nobody Signed",
	})
	if st != 200 {
		t.Fatalf("draft %v", body)
	}
	draft := body["package"].(map[string]any)["id"].(string)
	st, body, _ = h.do("POST", "/api/v1/businesses/"+biz+"/packages/"+draft+"/delete", map[string]any{})
	if st != 200 {
		t.Fatalf("unsigned delete %d %v", st, body)
	}
}

func TestMultiClientSignerSeesOnlyOwnPackage(t *testing.T) {
	h := newHarness(t)
	biz, _ := h.readyAdmin()
	st, body, _ := h.do("POST", "/api/v1/businesses/"+biz+"/templates", map[string]any{
		"name": "Two party", "kind": "html", "clientCount": 2,
		"bodyHtml": "<p>{{c1_sig}} {{c2_sig}}</p>",
		"fields": []map[string]any{
			{"id": "c1_sig", "type": "signature", "party": "client", "label": "Client 1"},
			{"id": "c2_sig", "type": "signature", "party": "client:2", "label": "Client 2"},
		},
		"viewableByTitles": []string{"Administrator"}, "signingTitles": []string{},
		"autoSign": false,
	})
	if st != 200 {
		t.Fatalf("template %v", body)
	}
	tmpl := body["template"].(map[string]any)["id"].(string)
	st, body, _ = h.do("POST", "/api/v1/businesses/"+biz+"/packages", map[string]any{
		"name": "Joint", "templateIds": []string{tmpl},
		"clients": []map[string]any{
			{"name": "First Client", "email": "first@example.co.za", "phone": "0710001111"},
			{"name": "Second Client", "email": "second@example.co.za", "phone": "0710002222"},
		},
	})
	if st != 200 {
		t.Fatalf("draft %v", body)
	}
	pkgID := body["package"].(map[string]any)["id"].(string)
	st, body, _ = h.do("POST", "/api/v1/businesses/"+biz+"/packages/"+pkgID+"/send", map[string]any{})
	if st != 200 {
		t.Fatalf("send %v", body)
	}
	links := body["links"].([]any)
	code1 := links[0].(map[string]any)["shortCode"].(string)
	code2 := links[1].(map[string]any)["shortCode"].(string)
	h.do("POST", "/api/v1/sign/"+code1+"/consent", map[string]any{})
	h.do("POST", "/api/v1/sign/"+code1+"/marks", map[string]any{"fieldId": "c1_sig", "kind": "signature", "method": "draw", "imagePng": makeTestPNGDataURL(t, 60, 20, false)})
	st, body, _ = h.do("POST", "/api/v1/sign/"+code1+"/complete", map[string]any{})
	if st != 200 {
		t.Fatalf("first complete %d %v", st, body)
	}
	h.do("POST", "/api/v1/sign/"+code2+"/consent", map[string]any{})
	h.do("POST", "/api/v1/sign/"+code2+"/marks", map[string]any{"fieldId": "c2_sig", "kind": "signature", "method": "draw", "imagePng": makeTestPNGDataURL(t, 60, 20, false)})
	st, body, _ = h.do("POST", "/api/v1/sign/"+code2+"/complete", map[string]any{})
	if st != 200 {
		t.Fatalf("second complete %d %v", st, body)
	}

	h.cookie = nil
	h.refreshCSRF()
	h.signup("First Client", "first@example.co.za", "0710001111")
	h.verifyBoth("first@example.co.za", "+27710001111")
	st, body, _ = h.do("GET", "/api/v1/signed-documents", nil)
	if st != 200 {
		t.Fatalf("list %d %v", st, body)
	}
	docs := body["documents"].([]any)
	if len(docs) != 1 {
		t.Fatalf("first client docs %v", body)
	}
	indexes := docs[0].(map[string]any)["clientIndexes"].([]any)
	if len(indexes) != 1 || indexes[0].(float64) != 1 {
		t.Fatalf("first client indexes %v", indexes)
	}

	h.cookie = nil
	h.refreshCSRF()
	h.signup("Second Client", "second@example.co.za", "0710002222")
	h.verifyBoth("second@example.co.za", "+27710002222")
	st, body, _ = h.do("GET", "/api/v1/signed-documents/"+biz+"/"+pkgID, nil)
	if st != 200 {
		t.Fatalf("second get %d %v", st, body)
	}
	indexes = body["document"].(map[string]any)["clientIndexes"].([]any)
	if len(indexes) != 1 || indexes[0].(float64) != 2 {
		t.Fatalf("second client indexes %v", indexes)
	}
}

func TestBusinessUserSeesDocumentsTheySigned(t *testing.T) {
	h := newHarness(t)
	biz, tmpl := signedDocBiz(t, h)
	_, code := sendSignedDocPackage(t, h, biz, tmpl, "Own sign", "Thandi Mokoena", "thandi@example.co.za", "0717772233")
	finishClientSign(t, h, code)
	st, body, _ := h.do("GET", "/api/v1/signed-documents", nil)
	if st != 200 {
		t.Fatalf("list %d %v", st, body)
	}
	if docs := body["documents"].([]any); len(docs) == 0 {
		t.Fatal("business user who signed should see that document")
	}
}

func signedDocBiz(t *testing.T, h *harness) (string, string) {
	t.Helper()
	biz, _ := h.readyAdmin()
	st, body, _ := h.do("POST", "/api/v1/businesses/"+biz+"/templates", map[string]any{
		"name": "Simple sign", "kind": "html", "bodyHtml": "<p>Please sign</p>",
		"fields":           []map[string]any{{"id": "sig", "type": "signature", "party": "client", "label": "Signature"}},
		"viewableByTitles": []string{"Administrator"}, "signingTitles": []string{},
		"autoSign": false,
	})
	if st != 200 {
		t.Fatalf("template %v", body)
	}
	return biz, body["template"].(map[string]any)["id"].(string)
}

func sendSignedDocPackage(t *testing.T, h *harness, biz, tmpl, name, client, email, phone string) (string, string) {
	t.Helper()
	st, body, _ := h.do("POST", "/api/v1/businesses/"+biz+"/packages", map[string]any{
		"name": name, "templateIds": []string{tmpl}, "clientName": client, "clientEmail": email, "clientPhone": phone,
	})
	if st != 200 {
		t.Fatalf("draft %v", body)
	}
	pkgID := body["package"].(map[string]any)["id"].(string)
	st, body, _ = h.do("POST", "/api/v1/businesses/"+biz+"/packages/"+pkgID+"/send", map[string]any{})
	if st != 200 {
		t.Fatalf("send %v", body)
	}
	return pkgID, body["package"].(map[string]any)["shortCode"].(string)
}

func finishClientSign(t *testing.T, h *harness, code string) {
	t.Helper()
	h.do("POST", "/api/v1/sign/"+code+"/consent", map[string]any{})
	h.do("POST", "/api/v1/sign/"+code+"/marks", map[string]any{"fieldId": "sig", "kind": "signature", "method": "draw", "imagePng": makeTestPNGDataURL(t, 60, 20, false)})
	st, body, _ := h.do("POST", "/api/v1/sign/"+code+"/complete", map[string]any{})
	if st != 200 {
		t.Fatalf("complete %d %v", st, body)
	}
}

func fmtString(v any) string {
	s, _ := v.(string)
	return s
}

func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}
