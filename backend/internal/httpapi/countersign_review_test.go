package httpapi

import (
	"bytes"
	"strings"
	"testing"

	"github.com/thoughtful-za/signing/internal/store"
)

func (f csFixture) review(t *testing.T, pkgID string) (int, map[string]any) {
	t.Helper()
	st, b, _ := f.h.do("GET", "/api/v1/businesses/"+f.bizID+"/packages/"+pkgID+"/review", nil)
	return st, b
}

func blockerCodes(b map[string]any) []string {
	cs, _ := b["countersign"].(map[string]any)
	var out []string
	if cs == nil {
		return out
	}
	list, _ := cs["blockers"].([]any)
	for _, x := range list {
		out = append(out, x.(map[string]any)["code"].(string))
	}
	return out
}

func hasCode(codes []string, c string) bool {
	for _, x := range codes {
		if x == c {
			return true
		}
	}
	return false
}

func (f csFixture) enableSpecimen(t *testing.T) {
	t.Helper()
	f.h.do("POST", "/api/v1/businesses/"+f.bizID+"/members/"+f.uid+"/specimen/enable", map[string]any{})
	st, b, _ := f.h.do("POST", "/api/v1/businesses/"+f.bizID+"/specimen", map[string]any{
		"method": "draw", "signaturePng": makeTestPNGDataURL(t, 40, 16, false), "initialsPng": makeTestPNGDataURL(t, 20, 16, false),
	})
	if st != 200 {
		t.Fatalf("specimen %d %v", st, b)
	}
}

func TestCountersignRefusesBeforeClientFinished(t *testing.T) {
	f := setupCountersignBiz(t)
	f.enableSpecimen(t)
	tmpl := f.template(t, false, []string{"Administrator"})

	// sent, client has not started
	pkgID, code := f.sendDraft(t, tmpl, "Not started")
	st, b, _ := f.h.do("POST", "/api/v1/businesses/"+f.bizID+"/packages/"+pkgID+"/countersign", map[string]any{})
	if st != 400 {
		t.Fatalf("countersign on sent package should fail, got %d %v", st, b)
	}

	// half-signed: client placed one mark but has not pressed finish
	f.clientPartial(t, code)
	if got := f.pkg(t, pkgID); got["status"] != store.PkgHalfSigned || got["completed"].(bool) {
		t.Fatalf("expected half-signed and not completed, got %v", got)
	}
	_, rv := f.review(t, pkgID)
	if rv["countersign"].(map[string]any)["canSign"].(bool) {
		t.Fatal("review must not allow signing while the client is partway")
	}
	if !hasCode(blockerCodes(rv), "client_not_finished") {
		t.Fatalf("expected client_not_finished blocker, got %v", blockerCodes(rv))
	}
	st, b, _ = f.h.do("POST", "/api/v1/businesses/"+f.bizID+"/packages/"+pkgID+"/countersign", map[string]any{})
	if st != 400 || !strings.Contains(b["error"].(string), "client has not finished") {
		t.Fatalf("countersign while client partway should fail, got %d %v", st, b)
	}
	if got := f.pkg(t, pkgID); got["status"] == store.PkgSigned || got["signedKey"] != "" {
		t.Fatalf("package must not be sealed before the client finished: %v", got)
	}
	// the client can still finish afterwards
	f.h.do("POST", "/api/v1/sign/"+code+"/marks", map[string]any{"fieldId": "client_ini", "kind": "initials", "method": "draw", "imagePng": makeTestPNGDataURL(t, 24, 18, false)})
	st, b, _ = f.h.do("POST", "/api/v1/sign/"+code+"/complete", map[string]any{})
	if st != 200 {
		t.Fatalf("client complete %d %v", st, b)
	}
	_, rv = f.review(t, pkgID)
	if !rv["countersign"].(map[string]any)["canSign"].(bool) {
		t.Fatalf("review should allow signing after the client finished: %v", rv["countersign"])
	}
	st, b, _ = f.h.do("POST", "/api/v1/businesses/"+f.bizID+"/packages/"+pkgID+"/countersign", map[string]any{})
	if st != 200 {
		t.Fatalf("countersign after finish %d %v", st, b)
	}
	if got := f.pkg(t, pkgID); got["status"] != store.PkgSigned {
		t.Fatalf("expected signed, got %v", got)
	}
	// second countersign is refused
	st, _, _ = f.h.do("POST", "/api/v1/businesses/"+f.bizID+"/packages/"+pkgID+"/countersign", map[string]any{})
	if st != 400 {
		t.Fatalf("second countersign should fail, got %d", st)
	}
}

func TestReviewShowsClientMarksAndSpecimen(t *testing.T) {
	f := setupCountersignBiz(t)
	f.enableSpecimen(t)
	tmpl := f.template(t, false, []string{"Administrator"})
	pkgID, code := f.sendDraft(t, tmpl, "Review data")
	f.clientFinish(t, code)
	st, rv := f.review(t, pkgID)
	if st != 200 {
		t.Fatalf("review %d %v", st, rv)
	}
	docs := rv["documents"].([]any)
	if len(docs) != 1 || !strings.Contains(docs[0].(map[string]any)["bodyHtml"].(string), "Agreement for") {
		t.Fatalf("documents %v", docs)
	}
	marks := rv["marks"].([]any)
	if len(marks) != 2 {
		t.Fatalf("marks %d", len(marks))
	}
	for _, m := range marks {
		img, _ := m.(map[string]any)["imagePng"].(string)
		if !strings.HasPrefix(img, "data:image/png;base64,") {
			t.Fatalf("mark image missing: %v", m)
		}
	}
	v := rv["viewer"].(map[string]any)
	if !strings.HasPrefix(v["signaturePng"].(string), "data:image/") {
		t.Fatal("viewer signature image missing")
	}
	if v["specimenVersion"].(float64) < 1 {
		t.Fatal("specimen version missing")
	}
	pkg := rv["package"].(map[string]any)
	fields := pkg["fields"].(map[string]any)
	if fields["client_name"].(map[string]any)["value"] != "Lerato Nkosi" {
		t.Fatalf("client value missing %v", fields)
	}
}

func TestReviewBlockedStates(t *testing.T) {
	f := setupCountersignBiz(t)
	h := f.h
	tmpl := f.template(t, false, []string{"Administrator"})
	pkgID, code := f.sendDraft(t, tmpl, "Blocked states")
	f.clientFinish(t, code)

	// Neither enabled nor saved
	_, rv := f.review(t, pkgID)
	if !hasCode(blockerCodes(rv), "specimen_not_enabled_not_saved") {
		t.Fatalf("expected specimen_not_enabled_not_saved, got %v", blockerCodes(rv))
	}
	// Saved before being enabled: a Specimen that is not enabled is never used
	st, b, _ := h.do("POST", "/api/v1/businesses/"+f.bizID+"/specimen", map[string]any{
		"method": "draw", "signaturePng": makeTestPNGDataURL(t, 40, 16, false), "initialsPng": makeTestPNGDataURL(t, 20, 16, false),
	})
	if st != 200 {
		t.Fatalf("save before enable %d %v", st, b)
	}
	_, rv = f.review(t, pkgID)
	codes := blockerCodes(rv)
	if !hasCode(codes, "specimen_not_enabled") || hasCode(codes, "specimen_not_saved") || hasCode(codes, "specimen_not_enabled_not_saved") {
		t.Fatalf("expected only specimen_not_enabled when saved but not enabled, got %v", codes)
	}
	if rv["countersign"].(map[string]any)["canSign"].(bool) {
		t.Fatal("saved but not enabled must not be able to sign")
	}
	st, b, _ = h.do("POST", "/api/v1/businesses/"+f.bizID+"/packages/"+pkgID+"/countersign", map[string]any{})
	if st != 400 {
		t.Fatalf("countersign with Specimen not enabled should fail, got %d %v", st, b)
	}
	// Enabled and saved
	h.do("POST", "/api/v1/businesses/"+f.bizID+"/members/"+f.uid+"/specimen/enable", map[string]any{})
	_, rv = f.review(t, pkgID)
	if !rv["countersign"].(map[string]any)["canSign"].(bool) {
		t.Fatalf("enabled and saved should be able to sign: %v", rv["countersign"])
	}

	// Enabled but not saved: another business owner
	g := setupCountersignBiz2(t)
	tmplG := g.template(t, false, []string{"Administrator"})
	pkgG, codeG := g.sendDraft(t, tmplG, "Enabled not saved")
	g.clientFinish(t, codeG)
	g.h.do("POST", "/api/v1/businesses/"+g.bizID+"/members/"+g.uid+"/specimen/enable", map[string]any{})
	_, rv = g.review(t, pkgG)
	if !hasCode(blockerCodes(rv), "specimen_not_saved") {
		t.Fatalf("expected specimen_not_saved, got %v", blockerCodes(rv))
	}
	h.do("POST", "/api/v1/businesses/"+f.bizID+"/specimen", map[string]any{
		"method": "draw", "signaturePng": makeTestPNGDataURL(t, 40, 16, false),
	})
	_, rv = f.review(t, pkgID)
	if !rv["countersign"].(map[string]any)["canSign"].(bool) {
		t.Fatalf("should be able to sign now: %v", rv["countersign"])
	}

	// Wrong title: package routed to Director
	tmpl2 := f.template(t, false, []string{"Director"})
	pkg2, code2 := f.sendDraft(t, tmpl2, "Director only")
	f.clientFinish(t, code2)
	_, rv = f.review(t, pkg2)
	if !hasCode(blockerCodes(rv), "wrong_title") {
		t.Fatalf("expected wrong_title, got %v", blockerCodes(rv))
	}
	st, _, _ = h.do("POST", "/api/v1/businesses/"+f.bizID+"/packages/"+pkg2+"/countersign", map[string]any{})
	if st != 400 {
		t.Fatalf("wrong title countersign should fail, got %d", st)
	}
}

func TestRoutedSignerWithoutSpecimenCanSeePackage(t *testing.T) {
	f := setupCountersignBiz(t)
	h := f.h
	tmpl := f.template(t, false, []string{"Director"})
	// make template not viewable by Director title
	tm, _ := h.store.GetTemplate(t.Context(), f.bizID, tmpl)
	tm.ViewableByTitles = []string{"Administrator"}
	_ = h.store.PutTemplate(t.Context(), tm)
	pkgID, code := f.sendDraft(t, tmpl, "Routed to Director")
	f.clientFinish(t, code)

	adminCookies := h.cookie
	h.cookie = nil
	h.refreshCSRF()
	h.signup("Director Person", "director@example.co.za", "071 000 2222")
	h.verifyBoth("director@example.co.za", "+27710002222")
	dir, _ := h.store.GetUserByEmail(t.Context(), "director@example.co.za")
	_ = h.store.PutMember(t.Context(), store.Member{BusinessID: f.bizID, UserID: dir.ID, Name: dir.FullName, Title: "Director", Role: store.RoleClerk, Status: store.MemberActive})

	st, b, _ := h.do("GET", "/api/v1/businesses/"+f.bizID+"/packages", nil)
	if st != 200 {
		t.Fatalf("list %d %v", st, b)
	}
	found := false
	for _, x := range b["packages"].([]any) {
		if x.(map[string]any)["id"] == pkgID {
			found = true
		}
	}
	if !found {
		t.Fatal("routed signer with Specimen off should see the package in the list")
	}
	st, rv := f.review(t, pkgID)
	if st != 200 {
		t.Fatalf("routed signer review %d %v", st, rv)
	}
	codes := blockerCodes(rv)
	if !hasCode(codes, "specimen_not_enabled_not_saved") || !hasCode(codes, "no_2fa") {
		t.Fatalf("expected specimen_not_enabled_not_saved and no_2fa, got %v", codes)
	}
	h.cookie = adminCookies
}

func TestDeclinePermissionChecks(t *testing.T) {
	f := setupCountersignBiz(t)
	h := f.h
	tmpl := f.template(t, false, []string{"Administrator"})
	pkgID, code := f.sendDraft(t, tmpl, "Decline checks")
	f.clientFinish(t, code)

	adminCookies := h.cookie
	h.cookie = nil
	h.refreshCSRF()
	h.signup("Sipho Dlamini", "sipho@example.co.za", "071 000 1111")
	h.verifyBoth("sipho@example.co.za", "+27710001111")
	clerk, _ := h.store.GetUserByEmail(t.Context(), "sipho@example.co.za")
	_ = h.store.PutMember(t.Context(), store.Member{BusinessID: f.bizID, UserID: clerk.ID, Name: clerk.FullName, Title: "Sales", Role: store.RoleClerk, Status: store.MemberActive})
	st, _, _ := h.do("GET", "/api/v1/businesses/"+f.bizID+"/packages/"+pkgID, nil)
	if st != 403 {
		t.Fatalf("clerk should not view, got %d", st)
	}
	st, b, _ := h.do("POST", "/api/v1/businesses/"+f.bizID+"/packages/"+pkgID+"/decline", map[string]any{"reason": "clerk declined"})
	// Refused by the send rules (400) or by an earlier visibility check (403).
	if st != 403 && st != 400 {
		t.Fatalf("clerk who cannot view must not decline, got %d %v", st, b)
	}
	h.cookie = adminCookies
	h.refreshCSRF()
	if got := f.pkg(t, pkgID); got["status"] != store.PkgPendingReview {
		t.Fatalf("status changed: %v", got)
	}

	// admin declines with a reason
	_, rv := f.review(t, pkgID)
	if !rv["canDecline"].(bool) {
		t.Fatal("pending package should be declinable")
	}
	st, b, _ = h.do("POST", "/api/v1/businesses/"+f.bizID+"/packages/"+pkgID+"/decline", map[string]any{"reason": "Wrong client details"})
	if st != 200 {
		t.Fatalf("admin decline %d %v", st, b)
	}

	// a signed package cannot be declined
	f.enableSpecimen(t)
	pkg2, code2 := f.sendDraft(t, tmpl, "Signed decline")
	f.clientFinish(t, code2)
	st, b, _ = h.do("POST", "/api/v1/businesses/"+f.bizID+"/packages/"+pkg2+"/countersign", map[string]any{})
	if st != 200 {
		t.Fatalf("countersign %d %v", st, b)
	}
	st, _, _ = h.do("POST", "/api/v1/businesses/"+f.bizID+"/packages/"+pkg2+"/decline", map[string]any{"reason": "late"})
	if st != 400 {
		t.Fatalf("declining a signed package should fail, got %d", st)
	}
	if got := f.pkg(t, pkg2); got["status"] != store.PkgSigned {
		t.Fatalf("signed package changed: %v", got)
	}
}

func TestCountersignDeletedPackageRefused(t *testing.T) {
	f := setupCountersignBiz(t)
	f.enableSpecimen(t)
	tmpl := f.template(t, false, []string{"Administrator"})
	pkgID, code := f.sendDraft(t, tmpl, "Deleted")
	f.clientFinish(t, code)
	st, body, _ := f.h.do("POST", "/api/v1/businesses/"+f.bizID+"/packages/"+pkgID+"/delete", map[string]any{})
	if st != 400 {
		t.Fatalf("a package the client has signed cannot be moved to Trash, got %d %v", st, body)
	}
	// An older delete flag on a package that is not fully signed keeps it in Trash,
	// so the business signature stays blocked.
	p, err := f.h.store.GetPackage(t.Context(), f.bizID, pkgID)
	if err != nil {
		t.Fatal(err)
	}
	now := p.UpdatedAt
	p.DeletedAt = &now
	if err := f.h.store.PutPackage(t.Context(), p); err != nil {
		t.Fatal(err)
	}
	st, _, _ = f.h.do("POST", "/api/v1/businesses/"+f.bizID+"/packages/"+pkgID+"/countersign", map[string]any{})
	if st == 200 {
		t.Fatalf("countersign of a package waiting for the business with an old Trash flag must stay blocked, got %d", st)
	}
}

// API keys: documents the current behaviour. A key can countersign using the
// key owner's stored Specimen, with no person confirming on screen. Left as is
// on purpose; whether to change it is Eric's decision.
func TestAPIKeyCountersignUsesOwnerSpecimen(t *testing.T) {
	f := setupCountersignBiz(t)
	h := f.h
	f.enableSpecimen(t)
	tmpl := f.template(t, false, []string{"Administrator"})
	pkgID, code := f.sendDraft(t, tmpl, "Key countersign")
	f.clientFinish(t, code)

	st, b, _ := h.do("POST", "/api/v1/businesses/"+f.bizID+"/apikeys", map[string]any{"name": "integration", "role": "Admin", "title": "Administrator"})
	if st != 200 {
		t.Fatalf("apikey %d %v", st, b)
	}
	secret := b["secret"].(string)
	st, rb := h.doKey("GET", "/api/v1/businesses/"+f.bizID+"/packages/"+pkgID+"/review", secret, nil)
	if st != 200 || rb["viewer"].(map[string]any)["viaApiKey"] != true {
		t.Fatalf("review with key %d %v", st, rb["viewer"])
	}
	st, cb := h.doKey("POST", "/api/v1/businesses/"+f.bizID+"/packages/"+pkgID+"/countersign", secret, map[string]any{})
	if st != 200 {
		t.Fatalf("API key countersign currently succeeds without a person confirming; got %d %v", st, cb)
	}
	p, _ := h.store.GetPackage(t.Context(), f.bizID, pkgID)
	if p.Status != store.PkgSigned || p.CompanySignedBy != f.uid {
		t.Fatalf("expected signed by key owner, got %s %s", p.Status, p.CompanySignedBy)
	}
	events, _ := h.store.ListAudit(t.Context(), pkgID)
	found := false
	for _, e := range events {
		if e.Action == "countersigned" && e.UserID == f.uid {
			found = true
		}
	}
	if !found {
		t.Fatal("countersigned audit event missing")
	}
	blob, err := h.store.GetBlob(t.Context(), p.SignedPDFKey)
	if err != nil || !bytes.HasPrefix(blob.Bytes, []byte("%PDF")) {
		t.Fatalf("signed pdf missing: %v", err)
	}
}

type csFixture struct {
	h     *harness
	bizID string
	uid   string
}

func setupCountersignBiz2(t *testing.T) csFixture {
	t.Helper()
	h := newHarness(t)
	h.signup("Owner Two", "owner2@example.co.za", "071 777 2244")
	h.verifyBoth("owner2@example.co.za", "+27717772244")
	h.enable2FA()
	status, body, _ := h.do("POST", "/api/v1/businesses", map[string]any{"name": "Second Advisory", "title": "Administrator"})
	if status != 200 {
		t.Fatalf("create business %d %v", status, body)
	}
	me, _ := h.store.GetUserByEmail(t.Context(), "owner2@example.co.za")
	return csFixture{h: h, bizID: body["business"].(map[string]any)["id"].(string), uid: me.ID}
}

func setupCountersignBiz(t *testing.T) csFixture {
	t.Helper()
	h := newHarness(t)
	bizID, _ := h.readyAdmin()
	me, _ := h.store.GetUserByEmail(t.Context(), "thandi@example.co.za")
	return csFixture{h: h, bizID: bizID, uid: me.ID}
}

func (f csFixture) template(t *testing.T, autoSign bool, titles []string) string {
	t.Helper()
	status, body, _ := f.h.do("POST", "/api/v1/businesses/"+f.bizID+"/templates", map[string]any{
		"name": "Service Agreement", "kind": "html", "headerHtml": "<p>Header</p>",
		"bodyHtml":   "<p>Agreement for {{client_name}}. {{client_sig}} {{client_ini}}</p>",
		"footerHtml": "Page X of Y", "viewableByTitles": []string{"Administrator"}, "signingTitles": titles,
		"autoSign": autoSign, "expiryDays": 20, "requireInitialsEveryPage": false,
		"fields": []map[string]any{
			{"id": "client_name", "type": "fullname", "party": "client", "label": "Client name", "required": true},
			{"id": "client_sig", "type": "signature", "party": "client", "label": "Client signature"},
			{"id": "client_ini", "type": "initials", "party": "client", "label": "Client initials"},
			{"id": "company_sig", "type": "signature", "party": "company", "label": "Business signature"},
		},
	})
	if status != 200 {
		t.Fatalf("template %d %v", status, body)
	}
	return body["template"].(map[string]any)["id"].(string)
}

func (f csFixture) sendDraft(t *testing.T, tmplID, name string) (pkgID, code string) {
	t.Helper()
	status, body, _ := f.h.do("POST", "/api/v1/businesses/"+f.bizID+"/packages", map[string]any{
		"name": name, "templateIds": []string{tmplID}, "clientName": "Lerato Nkosi",
	})
	if status != 200 {
		t.Fatalf("draft %d %v", status, body)
	}
	pkgID = body["package"].(map[string]any)["id"].(string)
	status, body, _ = f.h.do("POST", "/api/v1/businesses/"+f.bizID+"/packages/"+pkgID+"/send", map[string]any{})
	if status != 200 {
		t.Fatalf("send %d %v", status, body)
	}
	if body["package"].(map[string]any)["autoSign"] == true {
		t.Fatalf("test package should need a manual business signature")
	}
	return pkgID, body["package"].(map[string]any)["shortCode"].(string)
}

func (f csFixture) clientPartial(t *testing.T, code string) {
	t.Helper()
	f.h.do("POST", "/api/v1/sign/"+code+"/consent", map[string]any{})
	f.h.do("POST", "/api/v1/sign/"+code+"/fields", map[string]any{"fieldId": "client_name", "value": "Lerato Nkosi"})
	st, b, _ := f.h.do("POST", "/api/v1/sign/"+code+"/marks", map[string]any{"fieldId": "client_sig", "kind": "signature", "method": "draw", "imagePng": makeTestPNGDataURL(t, 60, 20, false)})
	if st != 200 {
		t.Fatalf("mark %d %v", st, b)
	}
}

func (f csFixture) clientFinish(t *testing.T, code string) {
	t.Helper()
	f.clientPartial(t, code)
	f.h.do("POST", "/api/v1/sign/"+code+"/marks", map[string]any{"fieldId": "client_ini", "kind": "initials", "method": "draw", "imagePng": makeTestPNGDataURL(t, 24, 18, false)})
	st, b, _ := f.h.do("POST", "/api/v1/sign/"+code+"/complete", map[string]any{})
	if st != 200 {
		t.Fatalf("complete %d %v", st, b)
	}
}

func (f csFixture) pkg(t *testing.T, pkgID string) map[string]any {
	t.Helper()
	p, err := f.h.store.GetPackage(t.Context(), f.bizID, pkgID)
	if err != nil {
		t.Fatal(err)
	}
	return map[string]any{"status": p.Status, "completed": p.ClientCompletedAt != nil, "signedKey": p.SignedPDFKey}
}
