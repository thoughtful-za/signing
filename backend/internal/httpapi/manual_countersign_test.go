package httpapi

import (
	"time"

	"github.com/thoughtful-za/signing/internal/crypto"
	"bytes"
	"context"
	"fmt"
	"strings"
	"sync"
	"testing"

	"github.com/thoughtful-za/signing/internal/store"
)

// mcSetupSpecimen saves and enables the signed-in member's Specimen.
func mcSetupSpecimen(t *testing.T, h *harness, biz, uid string) {
	t.Helper()
	pngURL := mcSamplePNG(t)
	if st, body, _ := h.do("POST", "/api/v1/businesses/"+biz+"/specimen", map[string]any{"method": "draw", "signaturePng": pngURL, "initialsPng": pngURL}); st != 200 {
		t.Fatalf("save specimen %d %v", st, body)
	}
	admin := h.cookie
	_ = admin
	if st, body, _ := h.do("POST", "/api/v1/businesses/"+biz+"/members/"+uid+"/specimen/enable", map[string]any{}); st != 200 {
		t.Fatalf("enable specimen %d %v", st, body)
	}
}

type mcTeam struct {
	biz      string
	admin    string
	hr, dir  string
	clerk    string
	hrMail   string
	dirMail  string
	clerkMai string
	hrSec, dirSec, clerkSec, adminSec string
}

func mcMakeTeam(t *testing.T) (*harness, mcTeam) {
	h := newHarness(t)
	biz, adminSec := h.readyAdmin()
	admin := h.memberID(biz, "thandi@example.co.za")
	mcSetupSpecimen(t, h, biz, admin)
	team := mcTeam{biz: biz, admin: admin, adminSec: adminSec, hrMail: "hr@example.co.za", dirMail: "director@example.co.za", clerkMai: "clerk@example.co.za"}
	team.hrSec = h.addMemberSecret(biz, "Hana HR", team.hrMail, "082 555 0101", "HR Manager", "Manager")
	team.dirSec = h.addMemberSecret(biz, "Dineo Director", team.dirMail, "082 555 0102", "Director", "Manager")
	team.clerkSec = h.addMemberSecret(biz, "Sipho Clerk", team.clerkMai, "082 555 0103", "Clerk Desk", "Clerk")
	team.hr = h.memberID(biz, team.hrMail)
	team.dir = h.memberID(biz, team.dirMail)
	team.clerk = h.memberID(biz, team.clerkMai)
	for _, m := range []struct{ id, mail, sec string }{{team.hr, team.hrMail, team.hrSec}, {team.dir, team.dirMail, team.dirSec}, {team.clerk, team.clerkMai, team.clerkSec}} {
		signInAs(t, h, m.mail, m.sec)
		pngURL := mcSamplePNG(t)
		if st, body, _ := h.do("POST", "/api/v1/businesses/"+biz+"/specimen", map[string]any{"method": "draw", "signaturePng": pngURL, "initialsPng": pngURL}); st != 200 {
			t.Fatalf("save specimen %d %v", st, body)
		}
	}
	signInAs(t, h, "thandi@example.co.za", team.adminSec)
	for _, id := range []string{team.hr, team.dir, team.clerk} {
		if st, body, _ := h.do("POST", "/api/v1/businesses/"+biz+"/members/"+id+"/specimen/enable", map[string]any{}); st != 200 {
			t.Fatalf("enable %d %v", st, body)
		}
	}
	return h, team
}

func mcTemplate(t *testing.T, h *harness, biz, name string, titles []string, extra map[string]any) string {
	t.Helper()
	body := map[string]any{
		"name": name, "kind": "html", "signingTitles": titles, "autoSign": false,
		"bodyHtml": "<p>" + name + " for the staff member.</p><p>Company: {{co_" + strings.ReplaceAll(strings.ToLower(name), " ", "_") + "}}</p>",
		"fields":   []map[string]any{{"id": "sig_" + strings.ReplaceAll(strings.ToLower(name), " ", "_"), "type": "signature", "party": "client", "label": "Signature"}, {"id": "co_" + strings.ReplaceAll(strings.ToLower(name), " ", "_"), "type": "signature", "party": "company", "label": "Business signature"}},
	}
	for k, v := range extra {
		body[k] = v
	}
	st, res, _ := h.do("POST", "/api/v1/businesses/"+biz+"/templates", body)
	if st != 200 {
		t.Fatalf("template %d %v", st, res)
	}
	return res["template"].(map[string]any)["id"].(string)
}

// mcSendAndClientSigns creates, sends and has every client sign a package.
func mcSendAndClientSigns(t *testing.T, h *harness, biz string, tmpls []string, clients []map[string]any) (string, string) {
	t.Helper()
	body := map[string]any{"name": "Made-up package", "templateIds": tmpls}
	if len(clients) == 0 {
		body["clientName"] = "Lerato Dube"
	} else {
		body["clients"] = clients
	}
	st, res, _ := h.do("POST", "/api/v1/businesses/"+biz+"/packages", body)
	if st != 200 {
		t.Fatalf("draft %d %v", st, res)
	}
	pkgID := res["package"].(map[string]any)["id"].(string)
	st, res, _ = h.do("POST", "/api/v1/businesses/"+biz+"/packages/"+pkgID+"/send", map[string]any{})
	if st != 200 {
		t.Fatalf("send %d %v", st, res)
	}
	pkg, _ := h.store.GetPackage(context.Background(), biz, pkgID)
	codes := []string{}
	for _, c := range pkg.EffectiveClients() {
		if c.ShortCode != "" {
			codes = append(codes, c.ShortCode)
		}
	}
	if len(codes) == 0 {
		codes = append(codes, pkg.ShortCode)
	}
	snap, err := h.app.Packages.LoadSnapshot(context.Background(), pkg)
	if err != nil {
		t.Fatal(err)
	}
	for ci, code := range codes {
		idx := ci + 1
		h.do("POST", "/api/v1/sign/"+code+"/consent", map[string]any{})
		for _, d := range snap.Documents {
			for _, f := range d.Fields {
				if f.Type != store.FieldSignature && f.Type != store.FieldInitials {
					continue
				}
				if store.PartyClientIndex(f.Party) != idx || strings.EqualFold(f.Party, "company") {
					continue
				}
				st, res, _ := h.do("POST", "/api/v1/sign/"+code+"/marks", map[string]any{"fieldId": f.ID, "kind": f.Type, "method": "draw", "imagePng": mcSamplePNG(t)})
				if st != 200 {
					t.Fatalf("mark %s %d %v", f.ID, st, res)
				}
			}
		}
		st, res, _ = h.do("POST", "/api/v1/sign/"+code+"/complete", map[string]any{})
		if st != 200 {
			t.Fatalf("complete client %d: %d %v", idx, st, res)
		}
	}
	pkg, _ = h.store.GetPackage(context.Background(), biz, pkgID)
	return pkgID, pkg.Status
}

func mcStatus(t *testing.T, h *harness, biz, pkg string) store.Package {
	t.Helper()
	p, err := h.store.GetPackage(context.Background(), biz, pkg)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func mcPDFText(t *testing.T, h *harness, path string) string {
	t.Helper()
	st, _, raw := h.do("GET", path, nil)
	if st != 200 || !bytes.HasPrefix(raw, []byte("%PDF-")) {
		t.Fatalf("pdf %s %d", path, st)
	}
	return pdfText(t, raw)
}

func TestManualCountersignSingleAgreementUnchanged(t *testing.T) {
	h, tm := mcMakeTeam(t)
	tpl := mcTemplate(t, h, tm.biz, "Solo Agreement", []string{"HR Manager"}, nil)
	pkg, status := mcSendAndClientSigns(t, h, tm.biz, []string{tpl}, nil)
	if status != "pending_review" {
		t.Fatalf("status %s", status)
	}
	signInAs(t, h, tm.clerkMai, tm.clerkSec)
	if st, body, _ := h.do("POST", "/api/v1/businesses/"+tm.biz+"/packages/"+pkg+"/countersign", map[string]any{}); st == 200 || !strings.Contains(fmt.Sprint(body["error"]), "not routed to your Title") {
		t.Fatalf("clerk countersign %d %v", st, body)
	}
	signInAs(t, h, tm.hrMail, tm.hrSec)
	st, body, _ := h.do("POST", "/api/v1/businesses/"+tm.biz+"/packages/"+pkg+"/countersign", map[string]any{})
	if st != 200 {
		t.Fatalf("hr countersign %d %v", st, body)
	}
	p := mcStatus(t, h, tm.biz, pkg)
	if p.Status != "signed" || p.CompanySignedBy != tm.hr || len(p.CompanyDocSigns) != 0 || p.CompanySpecimenSigKey == "" {
		t.Fatalf("single agreement should be recorded as before: %+v", p)
	}
	txt := mcPDFText(t, h, "/api/v1/businesses/"+tm.biz+"/packages/"+pkg+"/pdf")
	if !strings.Contains(txt, "Hana HR") {
		t.Fatalf("pdf missing signer: %s", txt)
	}
}

func TestManualCountersignSameTitleOneClick(t *testing.T) {
	h, tm := mcMakeTeam(t)
	a := mcTemplate(t, h, tm.biz, "HR One", []string{"HR Manager"}, nil)
	b := mcTemplate(t, h, tm.biz, "HR Two", []string{"HR Manager", "Director"}, nil)
	pkg, status := mcSendAndClientSigns(t, h, tm.biz, []string{a, b}, nil)
	if status != "pending_review" {
		t.Fatalf("status %s", status)
	}
	signInAs(t, h, tm.hrMail, tm.hrSec)
	st, body, _ := h.do("POST", "/api/v1/businesses/"+tm.biz+"/packages/"+pkg+"/countersign", map[string]any{})
	if st != 200 {
		t.Fatalf("hr %d %v", st, body)
	}
	p := mcStatus(t, h, tm.biz, pkg)
	if p.Status != "signed" || p.CompanySignedBy != tm.hr || len(p.CompanyDocSigns) != 0 {
		t.Fatalf("same title should sign both at once as before: status %s signer %s docs %v", p.Status, p.CompanySignedBy, p.CompanyDocSigns)
	}
}

func TestManualCountersignDifferentTitles(t *testing.T) {
	h, tm := mcMakeTeam(t)
	a := mcTemplate(t, h, tm.biz, "Staff Contract", []string{"HR Manager"}, nil)
	b := mcTemplate(t, h, tm.biz, "Director Undertaking", []string{"Director"}, nil)
	pkg, status := mcSendAndClientSigns(t, h, tm.biz, []string{a, b}, nil)
	if status != "pending_review" {
		t.Fatalf("status %s", status)
	}
	base := "/api/v1/businesses/" + tm.biz + "/packages/" + pkg

	// Clerk cannot sign, and the error names the agreements and titles.
	signInAs(t, h, tm.clerkMai, tm.clerkSec)
	st, body, _ := h.do("POST", base+"/countersign", map[string]any{})
	msg := fmt.Sprint(body["error"])
	if st == 200 || !strings.Contains(msg, "HR Manager") || !strings.Contains(msg, "Director") {
		t.Fatalf("clerk %d %v", st, body)
	}

	// Review for HR shows agreement 1 signable, agreement 2 needs Director.
	signInAs(t, h, tm.hrMail, tm.hrSec)
	st, rev, _ := h.do("GET", base+"/review", nil)
	if st != 200 || rev["countersign"].(map[string]any)["canSign"] != true {
		t.Fatalf("hr review %d %v", st, rev["countersign"])
	}
	ags := rev["companyAgreements"].([]any)
	if len(ags) != 2 || ags[0].(map[string]any)["canSign"] != true || ags[1].(map[string]any)["canSign"] != false || ags[1].(map[string]any)["needed"] != "Director" {
		t.Fatalf("agreements %v", ags)
	}

	st, body, _ = h.do("POST", base+"/countersign", map[string]any{})
	if st != 200 {
		t.Fatalf("hr countersign %d %v", st, body)
	}
	p := mcStatus(t, h, tm.biz, pkg)
	if p.Status != "pending_review" || len(p.CompanyDocSigns) != 1 || p.CompanyDocSigns[0].Index != 0 || p.CompanyDocSigns[0].SignedBy != tm.hr {
		t.Fatalf("after HR: status %s signs %+v", p.Status, p.CompanyDocSigns)
	}
	// HR again: already signed theirs.
	st, body, _ = h.do("POST", base+"/countersign", map[string]any{})
	if st == 200 || !strings.Contains(fmt.Sprint(body["error"]), "already signed") || !strings.Contains(fmt.Sprint(body["error"]), "Director") {
		t.Fatalf("hr again %d %v", st, body)
	}
	st, rev, _ = h.do("GET", base+"/review", nil)
	if rev["countersign"].(map[string]any)["canSign"] != false {
		t.Fatalf("hr should not be able to sign again: %v", rev["countersign"])
	}
	ags = rev["companyAgreements"].([]any)
	if ags[0].(map[string]any)["signed"] != true || ags[0].(map[string]any)["signedByName"] != "Hana HR" || ags[1].(map[string]any)["signed"] != false {
		t.Fatalf("states after HR %v", ags)
	}

	// Director sees agreement 2 to sign.
	signInAs(t, h, tm.dirMail, tm.dirSec)
	st, rev, _ = h.do("GET", base+"/review", nil)
	if rev["countersign"].(map[string]any)["canSign"] != true {
		t.Fatalf("director review %v", rev["countersign"])
	}
	st, body, _ = h.do("POST", base+"/countersign", map[string]any{})
	if st != 200 {
		t.Fatalf("director %d %v", st, body)
	}
	p = mcStatus(t, h, tm.biz, pkg)
	if p.Status != "signed" || len(p.CompanyDocSigns) != 2 {
		t.Fatalf("after director: %s %+v", p.Status, p.CompanyDocSigns)
	}
	txt := mcPDFText(t, h, base+"/pdf")
	i1 := strings.Index(txt, "Staff Contract for")
	i2 := strings.Index(txt, "Director Undertaking for")
	if i1 < 0 || i2 < 0 || i2 < i1 {
		t.Fatalf("combined pdf text unexpected: %s", txt)
	}
	if r := strings.Index(txt, "Signing record"); r > i2 {
		txt = txt[:r]
	}
	part1, part2 := txt[i1:i2], txt[i2:]
	if !strings.Contains(part1, "Hana HR") || strings.Contains(part1, "Dineo Director") {
		t.Fatalf("agreement 1 should show Hana HR only:\n%s", part1)
	}
	if !strings.Contains(part2, "Dineo Director") || strings.Contains(part2, "Hana HR") {
		t.Fatalf("agreement 2 should show Dineo Director only:\n%s", part2)
	}
	full := mcPDFText(t, h, base+"/pdf")
	rec := full[strings.Index(full, "Signing record"):]
	if !strings.Contains(rec, "Hana HR (HR Manager, Countersigned") || !strings.Contains(rec, "Dineo Director (Director, Countersigned") {
		t.Fatalf("record should list both business signers:\n%s", rec)
	}
	// Separate agreement PDFs, when the package has them, show the same.
	p = mcStatus(t, h, tm.biz, pkg)
	if len(p.DocumentPDFs) == 2 {
		d1 := mcPDFText(t, h, base+"/documents/1/pdf")
		d2 := mcPDFText(t, h, base+"/documents/2/pdf")
		if !strings.Contains(d1, "Signed by: Hana HR") || strings.Contains(d1, "Signed by: Dineo Director") {
			t.Fatalf("separate agreement 1:\n%s", d1)
		}
		if !strings.Contains(d2, "Signed by: Dineo Director") {
			t.Fatalf("separate agreement 2:\n%s", d2)
		}
		if strings.Contains(d2, "Signed by: Hana HR") {
			t.Fatalf("separate agreement 2 shows HR:\n%s", d2)
		}
	}
}

func TestManualCountersignAPIKeyUsesOwnerTitle(t *testing.T) {
	h, tm := mcMakeTeam(t)
	a := mcTemplate(t, h, tm.biz, "Staff Contract", []string{"HR Manager"}, nil)
	b := mcTemplate(t, h, tm.biz, "Director Undertaking", []string{"Director"}, nil)
	pkg, _ := mcSendAndClientSigns(t, h, tm.biz, []string{a, b}, nil)
	base := "/api/v1/businesses/" + tm.biz + "/packages/" + pkg
	// Admin creates a key for the Director, stored with the HR Manager title.
	// The key must act with the Director's current title, so it may sign only
	// the Director agreement.
	k, err := h.store.GetMember(context.Background(), tm.biz, tm.dir)
	if err != nil {
		t.Fatal(err)
	}
	_ = k
	key := mcKeyFor(t, h, tm, tm.dir, "HR Manager")
	st, body := h.doKey("POST", base+"/countersign", key, map[string]any{})
	if st != 200 {
		t.Fatalf("director key %d %v", st, body)
	}
	p := mcStatus(t, h, tm.biz, pkg)
	if len(p.CompanyDocSigns) != 1 || p.CompanyDocSigns[0].Index != 1 || p.CompanyDocSigns[0].SignedBy != tm.dir || p.Status != "pending_review" {
		t.Fatalf("key should sign only the Director agreement: %s %+v", p.Status, p.CompanyDocSigns)
	}
}

func TestManualCountersignSimultaneous(t *testing.T) {
	h, tm := mcMakeTeam(t)
	a := mcTemplate(t, h, tm.biz, "Staff Contract", []string{"HR Manager"}, nil)
	b := mcTemplate(t, h, tm.biz, "Director Undertaking", []string{"Director"}, nil)
	for round := 0; round < 5; round++ {
		pkg, _ := mcSendAndClientSigns(t, h, tm.biz, []string{a, b}, nil)
		hr, _ := h.store.GetMember(context.Background(), tm.biz, tm.hr)
		dir, _ := h.store.GetMember(context.Background(), tm.biz, tm.dir)
		hu, _ := h.store.GetUser(context.Background(), tm.hr)
		du, _ := h.store.GetUser(context.Background(), tm.dir)
		var wg sync.WaitGroup
		errs := make([]error, 2)
		wg.Add(2)
		go func() { defer wg.Done(); _, errs[0] = h.app.Packages.Countersign(context.Background(), hr, hu, pkg) }()
		go func() { defer wg.Done(); _, errs[1] = h.app.Packages.Countersign(context.Background(), dir, du, pkg) }()
		wg.Wait()
		p := mcStatus(t, h, tm.biz, pkg)
		if p.Status != "signed" || len(p.CompanyDocSigns) != 2 {
			// One may have failed with a retryable conflict; retry it.
			for _, e := range errs {
				if e != nil {
					t.Logf("round %d error %v", round, e)
				}
			}
			if p.Status == "pending_review" {
				for _, ds := range p.CompanyDocSigns {
					_ = ds
				}
				if len(p.CompanyDocSigns) == 1 {
					m := dir
					u := du
					if p.CompanyDocSigns[0].SignedBy == tm.dir {
						m, u = hr, hu
					}
					if _, err := h.app.Packages.Countersign(context.Background(), m, u, pkg); err != nil {
						t.Fatalf("retry %v", err)
					}
					p = mcStatus(t, h, tm.biz, pkg)
				}
			}
		}
		if p.Status != "signed" || len(p.CompanyDocSigns) != 2 || p.CompanyDocSigns[0].SignedBy == p.CompanyDocSigns[1].SignedBy {
			t.Fatalf("round %d: status %s signs %+v errs %v", round, p.Status, p.CompanyDocSigns, errs)
		}
	}
}

func TestManualCountersignMultiClientMixed(t *testing.T) {
	h, tm := mcMakeTeam(t)
	a := mcTemplate(t, h, tm.biz, "Staff Contract", []string{"HR Manager"}, map[string]any{"clientCount": 2, "clientRoles": []string{"Employee", "Witness"}, "bodyHtml": "<p>Staff Contract for {{w_sig}}</p><p>{{sig_staff_contract}} {{w_sig}}</p><p>{{co_staff_contract}}</p>", "fields": []map[string]any{{"id": "sig_staff_contract", "type": "signature", "party": "client", "label": "Signature"}, {"id": "w_sig", "type": "signature", "party": "client:2", "label": "Witness signature"}, {"id": "co_staff_contract", "type": "signature", "party": "company", "label": "Business signature"}}})
	b := mcTemplate(t, h, tm.biz, "Director Undertaking", []string{"Director"}, nil)
	pkg, status := mcSendAndClientSigns(t, h, tm.biz, []string{a, b}, []map[string]any{{"name": "Lerato Dube"}, {"name": "Witness Person"}})
	if status != "pending_review" {
		t.Fatalf("status %s", status)
	}
	base := "/api/v1/businesses/" + tm.biz + "/packages/" + pkg
	signInAs(t, h, tm.dirMail, tm.dirSec)
	if st, body, _ := h.do("POST", base+"/countersign", map[string]any{}); st != 200 {
		t.Fatalf("director %d %v", st, body)
	}
	p := mcStatus(t, h, tm.biz, pkg)
	if p.Status != "pending_review" || len(p.CompanyDocSigns) != 1 || p.CompanyDocSigns[0].Index != 1 {
		t.Fatalf("director should sign agreement 2 only: %s %+v", p.Status, p.CompanyDocSigns)
	}
	signInAs(t, h, tm.hrMail, tm.hrSec)
	if st, body, _ := h.do("POST", base+"/countersign", map[string]any{}); st != 200 {
		t.Fatalf("hr %d %v", st, body)
	}
	p = mcStatus(t, h, tm.biz, pkg)
	if p.Status != "signed" {
		t.Fatalf("status %s", p.Status)
	}
	txt := mcPDFText(t, h, base+"/pdf")
	if !strings.Contains(txt, "Hana HR") || !strings.Contains(txt, "Dineo Director") {
		t.Fatalf("pdf %s", txt)
	}
}

func TestManualCountersignNobodyCanSignMessage(t *testing.T) {
	h, tm := mcMakeTeam(t)
	a := mcTemplate(t, h, tm.biz, "Staff Contract", []string{"HR Manager"}, nil)
	b := mcTemplate(t, h, tm.biz, "CFO Letter", []string{"Chief Financial Officer"}, nil)
	pkg, _ := mcSendAndClientSigns(t, h, tm.biz, []string{a, b}, nil)
	base := "/api/v1/businesses/" + tm.biz + "/packages/" + pkg
	st, rev, _ := h.do("GET", base+"/review", nil)
	stuck := fmt.Sprint(rev["companyStuck"])
	if st != 200 || !strings.Contains(stuck, "CFO Letter") || !strings.Contains(stuck, "Chief Financial Officer") {
		t.Fatalf("stuck message missing: %d %q", st, stuck)
	}
}

// mcKeyFor stores an API key owned by owner with the given stored title and
// returns its secret.
func mcKeyFor(t *testing.T, h *harness, tm mcTeam, owner, title string) string {
	t.Helper()
	raw := "mc" + strings.ToLower(owner) + strings.ReplaceAll(strings.ToLower(title), " ", "")
	m, _ := h.store.GetMember(context.Background(), tm.biz, owner)
	k := store.APIKey{ID: "k" + raw[:6], BusinessID: tm.biz, Name: "test key", Prefix: raw[:8], Hash: crypto.SHA256Hex(raw), Role: m.Role, Title: title, UserID: owner, CreatedAt: time.Now()}
	if err := h.store.PutAPIKey(context.Background(), k); err != nil {
		t.Fatal(err)
	}
	return "sk_" + raw
}
