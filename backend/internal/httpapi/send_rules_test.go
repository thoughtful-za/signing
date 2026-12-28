package httpapi

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/thoughtful-za/signing/internal/crypto"
	"github.com/thoughtful-za/signing/internal/store"
)

type srEnv struct {
	h     *harness
	biz   string
	tmpl  string
	admin store.User
}

func newSREnv(t *testing.T, h *harness) *srEnv {
	t.Helper()
	biz, _ := h.readyAdmin()
	st, body, _ := h.do("POST", "/api/v1/businesses/"+biz+"/templates", map[string]any{
		"name": "Service Agreement", "kind": "html", "bodyHtml": "<p>Body</p>", "footerHtml": "Page", "expiryDays": 20,
		"fields": []map[string]any{{"id": "sig", "type": "signature", "party": "client", "label": "Signature"}},
	})
	if st != 200 {
		t.Fatalf("template %d %v", st, body)
	}
	_, me, _ := h.do("GET", "/api/v1/auth/me", nil)
	adminID := ""
	if u, ok := me["user"].(map[string]any); ok {
		adminID, _ = u["id"].(string)
	}
	admin := store.User{ID: adminID}
	return &srEnv{h: h, biz: biz, tmpl: body["template"].(map[string]any)["id"].(string), admin: admin}
}

func (e *srEnv) draft(t *testing.T, name string, pin string) string {
	t.Helper()
	in := map[string]any{"name": name, "templateIds": []string{e.tmpl}, "clientName": "Lerato Nkosi", "clientEmail": "lerato@example.co.za", "clientPhone": "+27821234567"}
	if pin != "" {
		in["pin"] = pin
	}
	st, body, _ := e.h.do("POST", "/api/v1/businesses/"+e.biz+"/packages", in)
	if st != 200 {
		t.Fatalf("draft %d %v", st, body)
	}
	return body["package"].(map[string]any)["id"].(string)
}

func (e *srEnv) path(id string) string { return "/api/v1/businesses/" + e.biz + "/packages/" + id }

func (e *srEnv) send(t *testing.T, id string) (int, map[string]any) {
	t.Helper()
	st, body, _ := e.h.do("POST", e.path(id)+"/send", map[string]any{})
	return st, body
}

func (e *srEnv) pkg(t *testing.T, id string) store.Package {
	t.Helper()
	st, body, _ := e.h.do("GET", e.path(id), nil)
	if st != 200 {
		t.Fatalf("get package %d %v", st, body)
	}
	raw, _ := json.Marshal(body["package"])
	var p store.Package
	_ = json.Unmarshal(raw, &p)
	return p
}

func (e *srEnv) sent(t *testing.T, name string) (string, string) {
	t.Helper()
	id := e.draft(t, name, "")
	st, body := e.send(t, id)
	if st != 200 {
		t.Fatalf("send %d %v", st, body)
	}
	return id, body["package"].(map[string]any)["shortCode"].(string)
}

func signAsClient(t *testing.T, h *harness, code, pin string) (int, map[string]any) {
	t.Helper()
	call := func(m, p string, b any) (int, map[string]any) {
		st, body, _ := h.doWithHeader(m, p, b, "X-Signing-Pin", pin)
		return st, body
	}
	call("POST", "/api/v1/sign/"+code+"/consent", map[string]any{})
	call("POST", "/api/v1/sign/"+code+"/marks", map[string]any{"fieldId": "sig", "kind": "signature", "method": "draw", "imagePng": makeTestPNGDataURL(t, 60, 20, false)})
	return call("POST", "/api/v1/sign/"+code+"/complete", map[string]any{})
}

func TestSendRulesAfterSigningAndOtherStates(t *testing.T) {
	e := newSREnv(t, newHarness(t))
	h := e.h

	// Signed: resend refused, nothing changes.
	id, code := e.sent(t, "Signed one")
	if st, body := signAsClient(t, h, code, ""); st != 200 || body["package"].(map[string]any)["status"] != "signed" {
		t.Fatalf("complete %d %v", st, body)
	}
	before := e.pkg(t, id)
	st, body := e.send(t, id)
	if st != 400 || !strings.Contains(body["error"].(string), "already signed") {
		t.Fatalf("resend signed: %d %v", st, body)
	}
	after := e.pkg(t, id)
	if after.Status != store.PkgSigned || after.PDFHash != before.PDFHash || after.ShortCode != before.ShortCode || after.PDFKey != before.PDFKey {
		t.Fatalf("signed package changed on refused resend: %+v", after)
	}

	// Declined: resend refused.
	id, _ = e.sent(t, "Declined one")
	if st, _, _ := h.do("POST", e.path(id)+"/decline", map[string]any{"reason": "no"}); st != 200 {
		t.Fatalf("decline %d", st)
	}
	if st, body := e.send(t, id); st != 400 || !strings.Contains(body["error"].(string), "declined") {
		t.Fatalf("resend declined: %d %v", st, body)
	}
	if e.pkg(t, id).Status != store.PkgDeclined {
		t.Fatal("declined package changed")
	}

	// Trash: resend refused, stays in trash with same code.
	id, code = e.sent(t, "Trashed one")
	h.do("POST", e.path(id)+"/delete", map[string]any{})
	if st, body := e.send(t, id); st != 400 || !strings.Contains(body["error"].(string), "Trash") {
		t.Fatalf("send trashed: %d %v", st, body)
	}
	if p := e.pkg(t, id); p.ShortCode != code || p.DeletedAt == nil {
		t.Fatal("trashed package changed")
	}

	// pending_review: resend refused.
	st, body, _ = h.do("POST", "/api/v1/businesses/"+e.biz+"/templates", map[string]any{
		"name": "Company Agreement", "kind": "html", "bodyHtml": "<p>Body</p>", "expiryDays": 20,
		"signingTitles": []string{"Director"},
		"fields":        []map[string]any{{"id": "sig", "type": "signature", "party": "client", "label": "Signature"}},
	})
	t2 := body["template"].(map[string]any)["id"].(string)
	_, body, _ = h.do("POST", "/api/v1/businesses/"+e.biz+"/packages", map[string]any{"name": "pr", "templateIds": []string{t2}, "clientName": "Test Client"})
	pid := body["package"].(map[string]any)["id"].(string)
	_, body = e.send(t, pid)
	pcode := body["package"].(map[string]any)["shortCode"].(string)
	if st, body := signAsClient(t, h, pcode, ""); st != 200 || body["package"].(map[string]any)["status"] != "pending_review" {
		t.Fatalf("pending complete %d %v", st, body)
	}
	if st, body := e.send(t, pid); st != 400 || e.pkg(t, pid).Status != store.PkgPendingReview {
		t.Fatalf("resend pending_review: %d %v", st, body)
	}

	// Legacy sent package without snapshot: refused.
	legacy := store.Package{ID: "legacypkg", BusinessID: e.biz, Name: "Legacy", TemplateIDs: []string{e.tmpl}, CreatedBy: e.admin.ID, Status: store.PkgSent, ShortCode: "LegacyCode12"}
	_ = h.store.PutPackage(t.Context(), legacy)
	if st, body := e.send(t, "legacypkg"); st != 400 || !strings.Contains(body["error"].(string), "older version") {
		t.Fatalf("resend legacy: %d %v", st, body)
	}

	// Cancelled (reserved): refused.
	canc := legacy
	canc.ID = "cancelledpkg"
	canc.Status = store.PkgCancelled
	canc.SnapshotKey = "x"
	_ = h.store.PutPackage(t.Context(), canc)
	if st, body := e.send(t, "cancelledpkg"); st != 400 {
		t.Fatalf("resend cancelled: %d %v", st, body)
	}
}

func TestResendKeepsSameLinkAndDocument(t *testing.T) {
	e := newSREnv(t, newHarness(t))
	h := e.h
	id, code := e.sent(t, "Resend")
	first := e.pkg(t, id)

	// Client starts: consents and signs the box.
	h.do("POST", "/api/v1/sign/"+code+"/consent", map[string]any{})
	h.do("POST", "/api/v1/sign/"+code+"/marks", map[string]any{"fieldId": "sig", "kind": "signature", "method": "draw", "imagePng": makeTestPNGDataURL(t, 60, 20, false)})
	started := e.pkg(t, id)
	if started.Status != store.PkgHalfSigned {
		t.Fatalf("expected half-signed, got %s", started.Status)
	}

	// Template changes after sending must not change the document already sent.
	h.unpublishTemplate(e.biz, e.tmpl)
	h.do("PUT", "/api/v1/businesses/"+e.biz+"/templates/"+e.tmpl, map[string]any{"name": "Service Agreement", "kind": "html", "bodyHtml": "<p>Changed body</p>", "expiryDays": 20})

	st, body := e.send(t, id)
	if st != 200 {
		t.Fatalf("resend %d %v", st, body)
	}
	if body["link"] != "https://signing.co.za/s/"+code {
		t.Fatalf("resend returned a different link: %v", body["link"])
	}
	p := e.pkg(t, id)
	if p.ShortCode != code || p.PDFHash != first.PDFHash || p.PDFKey != first.PDFKey || p.SnapshotKey != first.SnapshotKey {
		t.Fatal("resend changed the link or the frozen document")
	}
	if p.Status != store.PkgHalfSigned || !p.Consented || len(p.Marks) != 1 || !p.ExpiresAt.Equal(started.ExpiresAt) {
		t.Fatalf("resend disturbed the client's progress: %+v", p)
	}
	if st, _, _ := h.do("GET", "/api/v1/sign/"+code, nil); st != 200 {
		t.Fatalf("link after resend %d", st)
	}

	// Expired: same link gets a new expiry period.
	p.ExpiresAt = time.Now().UTC().Add(-time.Hour)
	_ = h.store.PutPackage(t.Context(), p)
	if st, _, _ := h.do("GET", "/api/v1/sign/"+code, nil); st != 400 {
		t.Fatalf("expired link should not open, got %d", st)
	}
	st, body = e.send(t, id)
	p = e.pkg(t, id)
	if st != 200 || p.ShortCode != code || !p.ExpiresAt.After(time.Now()) || len(p.Marks) != 1 {
		t.Fatalf("expired resend %d code=%s exp=%v", st, p.ShortCode, p.ExpiresAt)
	}
	if st, _, _ := h.do("GET", "/api/v1/sign/"+code, nil); st != 200 {
		t.Fatalf("renewed link should open, got %d", st)
	}
	ev, _ := h.store.ListAudit(t.Context(), id)
	resent := 0
	for _, x := range ev {
		if x.Action == "resent" {
			resent++
		}
	}
	if resent != 1 {
		t.Fatalf("expected one resent audit event, got %d", resent)
	}
}

func TestConcurrentSendsMakeOneLink(t *testing.T) {
	e := newSREnv(t, newHarness(t))
	id := e.draft(t, "Race", "")
	const n = 6
	var wg sync.WaitGroup
	codes := make([]string, n)
	stats := make([]int, n)
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			st, body := e.send(t, id)
			stats[i] = st
			if p, ok := body["package"].(map[string]any); ok {
				codes[i], _ = p["shortCode"].(string)
			}
		}(i)
	}
	wg.Wait()
	final := e.pkg(t, id)
	for i := 0; i < n; i++ {
		if stats[i] != 200 || codes[i] != final.ShortCode {
			t.Fatalf("send %d: status %d code %s, stored %s", i, stats[i], codes[i], final.ShortCode)
		}
	}
	ev, _ := e.h.store.ListAudit(t.Context(), id)
	sentCount := 0
	for _, x := range ev {
		if x.Action == "sent" {
			sentCount++
		}
	}
	if sentCount != 1 {
		t.Fatalf("expected one sent event, got %d", sentCount)
	}
	if st, _, _ := e.h.do("GET", "/api/v1/sign/"+final.ShortCode, nil); st != 200 {
		t.Fatalf("final link %d", st)
	}
}

func TestDeclineRules(t *testing.T) {
	e := newSREnv(t, newHarness(t))
	h := e.h

	// Signed cannot be declined; signed PDF stays.
	id, code := e.sent(t, "Signed")
	signAsClient(t, h, code, "")
	before := e.pkg(t, id)
	st, body, _ := h.do("POST", e.path(id)+"/decline", map[string]any{"reason": "x"})
	if st != 400 || !strings.Contains(body["error"].(string), "already signed") {
		t.Fatalf("decline signed %d %v", st, body)
	}
	if p := e.pkg(t, id); p.Status != store.PkgSigned || p.SignedPDFKey != before.SignedPDFKey {
		t.Fatal("signed package changed")
	}

	// Draft cannot be declined.
	d := e.draft(t, "Draft", "")
	if st, _, _ := h.do("POST", e.path(d)+"/decline", map[string]any{}); st != 400 || e.pkg(t, d).Status != store.PkgDraft {
		t.Fatalf("decline draft %d", st)
	}

	// Declined twice.
	id, _ = e.sent(t, "Twice")
	h.do("POST", e.path(id)+"/decline", map[string]any{})
	if st, body, _ := h.do("POST", e.path(id)+"/decline", map[string]any{}); st != 400 || !strings.Contains(body["error"].(string), "already declined") {
		t.Fatalf("decline twice %d %v", st, body)
	}

	// Trash.
	id, _ = e.sent(t, "Trash")
	h.do("POST", e.path(id)+"/delete", map[string]any{})
	if st, _, _ := h.do("POST", e.path(id)+"/decline", map[string]any{}); st != 400 || e.pkg(t, id).Status != store.PkgSent {
		t.Fatalf("decline trashed %d", st)
	}

	// Roles: a Clerk or Filer key owned by someone who did not create it cannot decline.
	other := store.User{ID: "otheruser", FullName: "Other Person", Email: "other@example.co.za", EmailVerified: true, PhoneVerified: true, TOTPEnabled: true}
	_ = h.store.PutUser(t.Context(), other)
	_ = h.store.PutMember(t.Context(), store.Member{BusinessID: e.biz, UserID: other.ID, Name: other.FullName, Title: "Sales", Role: store.RoleClerk, Status: store.MemberActive})
	mkKey := func(role string) string {
		// Keys owned by the other user: create directly so the owner is not the Admin.
		secret := "sk_test" + role + "0123456789"
		_ = h.store.PutAPIKey(t.Context(), store.APIKey{ID: "k" + role, BusinessID: e.biz, Name: role, Hash: crypto.SHA256Hex(strings.TrimPrefix(secret, "sk_")), Role: role, Title: "Sales", UserID: other.ID})
		return secret
	}
	id, code = e.sent(t, "Roles")
	for _, role := range []string{"Clerk", "Filer"} {
		st, b := h.doKey("POST", e.path(id)+"/decline", mkKey(role), map[string]any{"reason": role})
		// 400 from the service, or 403 when the review page branch refuses earlier
		// because the caller cannot see the package. Either way it is refused.
		if (st != 400 && st != 403) || e.pkg(t, id).Status != store.PkgSent {
			t.Fatalf("%s who did not create it declined: %d %v", role, st, b)
		}
	}
	// A Manager key may decline.
	st, b := h.doKey("POST", e.path(id)+"/decline", mkKey("Manager"), map[string]any{"reason": "m"})
	if st != 200 || e.pkg(t, id).Status != store.PkgDeclined {
		t.Fatalf("manager decline %d %v", st, b)
	}
	// After decline the client link says declined and cannot be signed.
	if st, _, _ := h.do("POST", "/api/v1/sign/"+code+"/consent", map[string]any{}); st != 400 {
		t.Fatalf("consent after decline %d", st)
	}

	// The creator, even as a Clerk, may decline their own package.
	own := store.Package{ID: "clerkown", BusinessID: e.biz, Name: "Own", CreatedBy: other.ID, Status: store.PkgSent, ShortCode: "ClerkOwnCode", SnapshotKey: "s"}
	_ = h.store.PutPackage(t.Context(), own)
	if st, b := h.doKey("POST", e.path("clerkown")+"/decline", "sk_testClerk0123456789", map[string]any{}); st != 200 {
		t.Fatalf("creator clerk decline %d %v", st, b)
	}
}

func TestDeclineRacesWithSigning(t *testing.T) {
	e := newSREnv(t, newHarness(t))
	h := e.h
	for i := 0; i < 15; i++ {
		id, code := e.sent(t, "Race")
		h.do("POST", "/api/v1/sign/"+code+"/consent", map[string]any{})
		h.do("POST", "/api/v1/sign/"+code+"/marks", map[string]any{"fieldId": "sig", "kind": "signature", "method": "draw", "imagePng": makeTestPNGDataURL(t, 60, 20, false)})
		var wg sync.WaitGroup
		wg.Add(2)
		var completeSt, declineSt int
		go func() {
			defer wg.Done()
			completeSt, _, _ = h.do("POST", "/api/v1/sign/"+code+"/complete", map[string]any{})
		}()
		go func() {
			defer wg.Done()
			declineSt, _, _ = h.do("POST", e.path(id)+"/decline", map[string]any{"reason": "r"})
		}()
		wg.Wait()
		p := e.pkg(t, id)
		switch p.Status {
		case store.PkgSigned:
			if declineSt == 200 {
				t.Fatalf("round %d: decline succeeded but package is signed", i)
			}
		case store.PkgDeclined:
			if completeSt == 200 && p.SignedPDFKey != "" {
				t.Fatalf("round %d: declined package has a signed PDF recorded", i)
			}
		default:
			t.Fatalf("round %d: unexpected status %s (complete %d decline %d)", i, p.Status, completeSt, declineSt)
		}
	}
}

func TestSignerDownloadsSignedPDFWithPIN(t *testing.T) {
	e := newSREnv(t, newHarness(t))
	h := e.h
	id := e.draft(t, "PIN signed", "2468")
	_, body := e.send(t, id)
	code := body["package"].(map[string]any)["shortCode"].(string)
	_, _, sentPDF := h.doWithHeader("GET", "/api/v1/sign/"+code+"/document.pdf", nil, "X-Signing-Pin", "2468")
	if st, b := signAsClient(t, h, code, "2468"); st != 200 {
		t.Fatalf("complete %d %v", st, b)
	}
	_, _, bizPDF := h.do("GET", e.path(id)+"/pdf", nil)
	st, _, got := h.doWithHeader("GET", "/api/v1/sign/"+code+"/document.pdf", nil, "X-Signing-Pin", "2468")
	if st != 200 || !bytes.Equal(got, bizPDF) || bytes.Equal(got, sentPDF) {
		t.Fatalf("signer should get the signed PDF, status %d", st)
	}
	if st, _, _ := h.do("GET", "/api/v1/sign/"+code+"/document.pdf", nil); st != 400 {
		t.Fatalf("signed PDF without PIN should be refused, got %d", st)
	}
	if st, _, _ := h.doWithHeader("GET", "/api/v1/sign/"+code+"/document.pdf", nil, "X-Signing-Pin", "0000"); st != 400 {
		t.Fatalf("signed PDF with wrong PIN should be refused, got %d", st)
	}
	st, body, _ = h.doWithHeader("GET", "/api/v1/sign/"+code, nil, "X-Signing-Pin", "2468")
	if st != 200 || body["package"].(map[string]any)["signedPdfAvailable"] != true {
		t.Fatalf("signedPdfAvailable missing: %v", body["package"])
	}
}

func TestPublicSignResponsesHidePrivateFields(t *testing.T) {
	e := newSREnv(t, newHarness(t))
	h := e.h
	id, code := e.sent(t, "Private")
	check := func(label string, raw []byte) {
		for _, k := range []string{"clientEmail", "clientPhone", "createdBy", "createdByName", "createdByTitle", "pdfKey", "snapshotKey", "signedPdfKey", "imageKey", "businessId", "companySignedBy", "deletedBy", "templateIds"} {
			if bytes.Contains(raw, []byte(`"`+k+`"`)) {
				t.Errorf("%s exposes %s: %s", label, k, raw)
			}
		}
		for _, v := range []string{"lerato@example.co.za", "+27821234567", "Thandi Mokoena", "packages/"} {
			if bytes.Contains(raw, []byte(v)) {
				t.Errorf("%s exposes value %s", label, v)
			}
		}
	}
	_, _, raw := h.do("GET", "/api/v1/sign/"+code, nil)
	check("GET /sign", raw)
	var parsed map[string]any
	_ = json.Unmarshal(raw, &parsed)
	pkg := parsed["package"].(map[string]any)
	for _, k := range []string{"id", "name", "status", "shortCode", "expiresAt", "clientName", "consented"} {
		if _, ok := pkg[k]; !ok {
			t.Errorf("GET /sign package missing %s", k)
		}
	}
	h.do("POST", "/api/v1/sign/"+code+"/consent", map[string]any{})
	h.do("POST", "/api/v1/sign/"+code+"/marks", map[string]any{"fieldId": "sig", "kind": "signature", "method": "draw", "imagePng": makeTestPNGDataURL(t, 60, 20, false)})
	_, _, raw = h.do("GET", "/api/v1/sign/"+code, nil)
	check("GET /sign after mark", raw)
	_, _, raw = h.do("POST", "/api/v1/sign/"+code+"/complete", map[string]any{})
	check("POST complete", raw)
	_ = id
}

func (h *harness) doKeyHeader(method, path, key, hdr, val string, body any) (int, map[string]any, http.Header) {
	h.t.Helper()
	var rdr io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rdr = bytes.NewReader(b)
	}
	req, _ := http.NewRequest(method, h.srv.URL+path, rdr)
	req.Header.Set("Content-Type", "application/json")
	if key != "" {
		req.Header.Set("Authorization", "Bearer "+key)
	} else {
		req.Header.Set("X-CSRF-Token", h.csrf)
		for _, c := range h.cookie {
			req.AddCookie(c)
		}
	}
	if hdr != "" {
		req.Header.Set(hdr, val)
	}
	res, err := h.client.Do(req)
	if err != nil {
		h.t.Fatal(err)
	}
	defer res.Body.Close()
	raw, _ := io.ReadAll(res.Body)
	var parsed map[string]any
	_ = json.Unmarshal(raw, &parsed)
	return res.StatusCode, parsed, res.Header
}

func TestIdempotentPackageCreate(t *testing.T) {
	e := newSREnv(t, newHarness(t))
	h := e.h
	path := "/api/v1/businesses/" + e.biz + "/packages"
	body := map[string]any{"name": "Idem", "templateIds": []string{e.tmpl}, "clientName": "A"}

	st, b1, _ := h.doKeyHeader("POST", path, "", "Idempotency-Key", "order-1", body)
	if st != 200 {
		t.Fatalf("create %d %v", st, b1)
	}
	id1 := b1["package"].(map[string]any)["id"].(string)
	st, b2, hdr := h.doKeyHeader("POST", path, "", "Idempotency-Key", "order-1", map[string]any{"clientName": "A", "templateIds": []string{e.tmpl}, "name": "Idem"})
	if st != 200 || b2["package"].(map[string]any)["id"] != id1 || hdr.Get("Idempotent-Replayed") != "true" {
		t.Fatalf("replay %d %v", st, b2)
	}
	st, b3, _ := h.doKeyHeader("POST", path, "", "Idempotency-Key", "order-1", map[string]any{"name": "Different", "templateIds": []string{e.tmpl}})
	if st != 409 {
		t.Fatalf("same key different body should be 409, got %d %v", st, b3)
	}
	// No key: unchanged behaviour, each call makes a new draft.
	_, b4, _ := h.do("POST", path, body)
	_, b5, _ := h.do("POST", path, body)
	if b4["package"].(map[string]any)["id"] == b5["package"].(map[string]any)["id"] {
		t.Fatal("requests without a key should still create separate drafts")
	}

	// Different callers may use the same key independently.
	_, kb, _ := h.do("POST", "/api/v1/businesses/"+e.biz+"/apikeys", map[string]any{"name": "k", "role": "Admin", "title": "Administrator"})
	secret, _ := kb["secret"].(string)
	st, b6, _ := h.doKeyHeader("POST", path, secret, "Idempotency-Key", "order-1", body)
	if st != 200 || b6["package"].(map[string]any)["id"] == id1 {
		t.Fatalf("another caller with same key should get its own package: %d %v", st, b6)
	}
	st, b7, _ := h.doKeyHeader("POST", path, secret, "Idempotency-Key", "order-1", body)
	if st != 200 || b7["package"].(map[string]any)["id"] != b6["package"].(map[string]any)["id"] {
		t.Fatalf("api key replay %d %v", st, b7)
	}

	// A failed create does not burn the key.
	st, _, _ = h.doKeyHeader("POST", path, "", "Idempotency-Key", "order-2", map[string]any{"name": "bad"})
	if st != 400 {
		t.Fatalf("bad create %d", st)
	}
	st, b8, _ := h.doKeyHeader("POST", path, "", "Idempotency-Key", "order-2", body)
	if st != 200 {
		t.Fatalf("retry after failure %d %v", st, b8)
	}

	// Concurrent repeats make one draft.
	var wg sync.WaitGroup
	ids := make([]string, 8)
	for i := range ids {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			_, b, _ := h.doKeyHeader("POST", path, "", "Idempotency-Key", "order-3", body)
			if p, ok := b["package"].(map[string]any); ok {
				ids[i], _ = p["id"].(string)
			}
		}(i)
	}
	wg.Wait()
	for _, id := range ids {
		if id == "" || id != ids[0] {
			t.Fatalf("concurrent idempotent creates differ: %v", ids)
		}
	}
	list, _ := h.store.ListPackages(t.Context(), e.biz)
	n := 0
	for _, p := range list {
		if p.ID == ids[0] {
			n++
		}
	}
	if n != 1 {
		t.Fatalf("expected one package, found %d", n)
	}
}
