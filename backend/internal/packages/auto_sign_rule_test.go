package packages

import (
	"strings"
	"encoding/json"
	"testing"

	"github.com/thoughtful-za/signing/internal/store"
)

type asDoc struct {
	name      string
	auto      bool
	titles    []string
	signerID  string
	fields    []store.Field
	noCompany bool
}

func asTmpl(id string, d asDoc) store.Template {
	titles := d.titles
	if titles == nil && !d.noCompany && d.signerID == "" {
		titles = []string{"HR Manager"}
	}
	fields := d.fields
	if fields == nil {
		fields = []store.Field{{ID: id + "_sig", Type: "signature", Label: "Signature", Party: "client", Required: true}}
	}
	return store.Template{
		ID: id, BusinessID: "b1", Name: d.name, Kind: "html",
		BodyHTML: "<p>" + d.name + " text.</p>", FooterHTML: "Page X of Y",
		SigningTitles: titles, CompanySignerID: d.signerID, AutoSign: d.auto, Fields: fields,
	}
}

// asSend drafts and sends a package of the given agreements.
func asSend(t *testing.T, st *store.Memory, svc *Service, actor store.Member, biz store.Business, docs []asDoc, values map[string]store.FieldValue) (store.Package, AutoSignResult) {
	t.Helper()
	ctx := t.Context()
	var ids []string
	for i, d := range docs {
		id := "t" + string(rune('a'+i))
		_ = st.PutTemplate(ctx, asTmpl(id, d))
		ids = append(ids, id)
	}
	pkg, auto, err := svc.Draft(ctx, actor, biz, DraftInput{Name: "Test package", TemplateIDs: ids, ClientName: "Test Client", Fields: values})
	if err != nil {
		t.Fatalf("draft: %v", err)
	}
	pkg, err = svc.Send(ctx, actor, biz, pkg.ID)
	if err != nil {
		t.Fatalf("send: %v", err)
	}
	return pkg, auto
}

func asClientSigns(t *testing.T, st *store.Memory, svc *Service, code string) store.Package {
	t.Helper()
	ctx := t.Context()
	if err := svc.Consent(ctx, code, "", "127.0.0.1", "test"); err != nil {
		t.Fatalf("consent: %v", err)
	}
	snapPkg, _ := st.GetPackageByCode(ctx, code)
	snap, err := svc.LoadSnapshot(ctx, snapPkg)
	if err != nil {
		t.Fatalf("snapshot: %v", err)
	}
	for _, d := range snap.Documents {
		for _, f := range d.Fields {
			if f.Party == "company" {
				continue
			}
			switch f.Type {
			case "signature", "initials":
				if err := svc.ApplyMark(ctx, code, "", f.ID, f.Type, "draw", testPNGURL(t, 60, 20, false), "127.0.0.1", "test", false); err != nil {
					t.Fatalf("mark %s: %v", f.ID, err)
				}
			default:
				if f.Required && snapPkg.Fields[f.ID].Value == "" {
					if err := svc.FillField(ctx, code, "", f.ID, "filled", "127.0.0.1", "test"); err != nil {
						t.Fatalf("fill %s: %v", f.ID, err)
					}
				}
			}
		}
	}
	done, err := svc.CompleteClient(ctx, code, "", "127.0.0.1", "test")
	if err != nil {
		t.Fatalf("complete: %v", err)
	}
	return done
}

func asAddMember(t *testing.T, st *store.Memory, id, title string) {
	t.Helper()
	ctx := t.Context()
	_ = st.PutMember(ctx, store.Member{BusinessID: "b1", UserID: id, Name: "Member " + id, Title: title, Role: store.RoleManager, Status: store.MemberActive, SpecimenEnabled: true})
	_ = st.PutSpecimen(ctx, store.Specimen{BusinessID: "b1", UserID: id, Enabled: true, ActiveVersion: 1, SignatureKey: "spec/sig.png", InitialsKey: "spec/ini.png"})
}

func TestAutoSignRuleSingleAgreementStillSigns(t *testing.T) {
	st, svc, _, _, actor, biz := setupPkgEnv(t)
	pkg, auto := asSend(t, st, svc, actor, biz, []asDoc{{name: "Single", auto: true}}, nil)
	if !auto.Enabled || !pkg.AutoSign {
		t.Fatalf("single auto-sign agreement should keep auto-sign: %+v", auto)
	}
	done := asClientSigns(t, st, svc, pkg.ShortCode)
	if done.Status != store.PkgSigned || done.SignedPDFKey == "" || done.CompanySignedBy != "u1" {
		t.Fatalf("expected signed with business signer u1, got status=%s signer=%s", done.Status, done.CompanySignedBy)
	}
	blob, err := st.GetBlob(t.Context(), done.SignedPDFKey)
	if err != nil || len(blob.Bytes) < 100 {
		t.Fatalf("finished PDF missing: %v", err)
	}
}

func TestAutoSignStillWorksWithBusinessSignatureBlock(t *testing.T) {
	st, svc, _, _, actor, biz := setupPkgEnv(t)
	pkg, auto := asSend(t, st, svc, actor, biz, []asDoc{{
		name: "With business signature", auto: true,
		fields: []store.Field{
			{ID: "sig", Type: "signature", Label: "Signature", Party: "client", Required: true},
			{ID: "co_sig", Type: "signature", Label: "Business signature", Party: "company"},
		},
	}}, nil)
	if !auto.Enabled || !pkg.AutoSign {
		t.Fatalf("business signature block should not turn Auto-Sign off: %+v", auto)
	}
	done := asClientSigns(t, st, svc, pkg.ShortCode)
	if done.Status != store.PkgSigned || done.CompanySignedBy != "u1" {
		t.Fatalf("expected auto-sign with business signature block, got status=%s signer=%s", done.Status, done.CompanySignedBy)
	}
}

func TestAutoSignRuleMixedAutoAndNot(t *testing.T) {
	st, svc, _, _, actor, biz := setupPkgEnv(t)
	pkg, auto := asSend(t, st, svc, actor, biz, []asDoc{{name: "Auto One", auto: true}, {name: "Manual Two", auto: false}}, nil)
	if auto.Enabled || pkg.AutoSign {
		t.Errorf("mixed package should not be auto-sign at draft/send: %+v", auto)
	}
	done := asClientSigns(t, st, svc, pkg.ShortCode)
	if done.Status != store.PkgPendingReview {
		t.Errorf("mixed package should wait for review, got %s (business signer %s)", done.Status, done.CompanySignedBy)
	}
}

func TestAutoSignRuleBothAutoSameTitle(t *testing.T) {
	st, svc, _, _, actor, biz := setupPkgEnv(t)
	pkg, _ := asSend(t, st, svc, actor, biz, []asDoc{{name: "A", auto: true}, {name: "B", auto: true}}, nil)
	done := asClientSigns(t, st, svc, pkg.ShortCode)
	if done.Status != store.PkgSigned || done.CompanySignedBy != "u1" {
		t.Fatalf("both auto same title should auto-sign, got %s signer %s", done.Status, done.CompanySignedBy)
	}
}

func TestAutoSignRuleDifferentTitlesOnePerson(t *testing.T) {
	// One member holds one title only; nobody holds both. Expect review.
	st, svc, _, _, actor, biz := setupPkgEnv(t)
	asAddMember(t, st, "u2", "Director")
	pkg, _ := asSend(t, st, svc, actor, biz, []asDoc{{name: "A", auto: true, titles: []string{"HR Manager"}}, {name: "B", auto: true, titles: []string{"Director"}}}, nil)
	done := asClientSigns(t, st, svc, pkg.ShortCode)
	if done.Status != store.PkgPendingReview {
		t.Errorf("no single person qualifies for both agreements, expected review, got %s signer %s", done.Status, done.CompanySignedBy)
	}
}

func TestAutoSignRuleDifferentExplicitSigners(t *testing.T) {
	st, svc, _, _, actor, biz := setupPkgEnv(t)
	asAddMember(t, st, "u2", "Director")
	pkg, _ := asSend(t, st, svc, actor, biz, []asDoc{{name: "A", auto: true, signerID: "u1"}, {name: "B", auto: true, signerID: "u2"}}, nil)
	done := asClientSigns(t, st, svc, pkg.ShortCode)
	if done.Status != store.PkgPendingReview {
		t.Errorf("different chosen business signers, expected review, got %s signer %s", done.Status, done.CompanySignedBy)
	}
}

func TestAutoSignRuleNoCompanyAlongsideAuto(t *testing.T) {
	st, svc, _, _, actor, biz := setupPkgEnv(t)
	pkg, auto := asSend(t, st, svc, actor, biz, []asDoc{{name: "Client only", auto: false, noCompany: true}, {name: "Auto", auto: true}}, nil)
	if !auto.Enabled {
		t.Errorf("agreement with no company blocks should not stop auto-sign: %+v", auto)
	}
	done := asClientSigns(t, st, svc, pkg.ShortCode)
	if done.Status != store.PkgSigned {
		t.Errorf("expected signed, got %s", done.Status)
	}
}

func TestAutoSignRuleOpenClientBox(t *testing.T) {
	st, svc, _, _, actor, biz := setupPkgEnv(t)
	safe := []store.Field{{ID: "note", Type: "short", Label: "Note", Party: "client", SafeForAutoSign: true}, {ID: "s1", Type: "signature", Party: "client"}}
	unsafe := []store.Field{{ID: "note", Type: "short", Label: "Note", Party: "client", SafeForAutoSign: false}, {ID: "s1", Type: "signature", Party: "client"}}
	_, auto := asSend(t, st, svc, actor, biz, []asDoc{{name: "Safe", auto: true, fields: safe}}, nil)
	if !auto.Enabled {
		t.Errorf("safe open client box should keep auto-sign")
	}
	st2, svc2, _, _, actor2, biz2 := setupPkgEnv(t)
	_, auto2 := asSend(t, st2, svc2, actor2, biz2, []asDoc{{name: "Unsafe", auto: true, fields: unsafe}}, nil)
	if auto2.Enabled {
		t.Errorf("unsafe open client box should stop auto-sign")
	}
}

func TestAutoSignRuleEmptyCompanyBox(t *testing.T) {
	st, svc, _, _, actor, biz := setupPkgEnv(t)
	fields := []store.Field{
		{ID: "s1", Type: "signature", Party: "client"},
		{ID: "co_note", Type: "short", Label: "Company note", Party: "company", Required: true},
	}
	pkg, auto := asSend(t, st, svc, actor, biz, []asDoc{{name: "Company box", auto: true, fields: fields}}, nil)
	if auto.Enabled {
		t.Errorf("empty required company box should stop auto-sign: %+v", auto)
	}
	done := asClientSigns(t, st, svc, pkg.ShortCode)
	if done.Status != store.PkgPendingReview {
		t.Errorf("expected review, got %s", done.Status)
	}
	_ = pkg
}

func TestAutoSignRuleAlreadySentMixed(t *testing.T) {
	// Simulate a mixed package sent before this fix: stored AutoSign true.
	st, svc, _, _, actor, biz := setupPkgEnv(t)
	pkg, _ := asSend(t, st, svc, actor, biz, []asDoc{{name: "Auto One", auto: true}, {name: "Manual Two", auto: false}}, nil)
	ctx := t.Context()
	pkg.AutoSign = true
	if err := st.PutPackage(ctx, pkg); err != nil {
		t.Fatal(err)
	}
	done := asClientSigns(t, st, svc, pkg.ShortCode)
	if done.Status != store.PkgPendingReview {
		t.Errorf("already-sent mixed package should wait for review, got %s", done.Status)
	}
}

func TestAutoSignRuleOldSnapshotWithoutPerDocAutoSign(t *testing.T) {
	st, svc, _, _, actor, biz := setupPkgEnv(t)
	pkg, _ := asSend(t, st, svc, actor, biz, []asDoc{{name: "A", auto: true}, {name: "B", auto: true}}, nil)
	ctx := t.Context()
	snap, _ := svc.LoadSnapshot(ctx, pkg)
	for i := range snap.Documents {
		snap.Documents[i].AutoSign = false
	}
	b, _ := json.Marshal(snap)
	_ = st.PutBlob(ctx, store.Blob{Key: pkg.SnapshotKey, ContentType: "application/json", Bytes: b})
	done := asClientSigns(t, st, svc, pkg.ShortCode)
	if done.Status != store.PkgSigned {
		t.Errorf("snapshot lacking per-document AutoSign keeps present behaviour, got %s", done.Status)
	}
}

func TestAutoSignRuleDifferentTitlesHeldByOnePerson(t *testing.T) {
	// Agreement A lists HR Manager or Director, agreement B lists Director.
	// u1 is HR Manager, u2 is Director, so only u2 may sign both.
	st, svc, _, _, actor, biz := setupPkgEnv(t)
	asAddMember(t, st, "u2", "Director")
	pkg, auto := asSend(t, st, svc, actor, biz, []asDoc{{name: "A", auto: true, titles: []string{"HR Manager", "Director"}}, {name: "B", auto: true, titles: []string{"Director"}}}, nil)
	if !auto.Enabled {
		t.Fatalf("both auto should stay auto-sign: %+v", auto)
	}
	done := asClientSigns(t, st, svc, pkg.ShortCode)
	if done.Status != store.PkgSigned || done.CompanySignedBy != "u2" {
		t.Fatalf("expected u2 to auto-sign both, got %s signer %s", done.Status, done.CompanySignedBy)
	}
}

func TestAutoSignRuleCompanyBoxOptionalOrFilled(t *testing.T) {
	sig := store.Field{ID: "s1", Type: "signature", Party: "client"}
	// Optional empty company box does not block.
	st, svc, _, _, actor, biz := setupPkgEnv(t)
	pkg, auto := asSend(t, st, svc, actor, biz, []asDoc{{name: "Optional", auto: true, fields: []store.Field{sig, {ID: "co", Type: "short", Label: "Company note", Party: "company"}}}}, nil)
	if !auto.Enabled {
		t.Errorf("optional empty company box should not stop auto-sign: %+v", auto)
	}
	if done := asClientSigns(t, st, svc, pkg.ShortCode); done.Status != store.PkgSigned {
		t.Errorf("optional: expected signed, got %s", done.Status)
	}
	// Required company box filled before sending keeps auto-sign.
	st, svc, _, _, actor, biz = setupPkgEnv(t)
	pkg, auto = asSend(t, st, svc, actor, biz, []asDoc{{name: "Filled", auto: true, fields: []store.Field{sig, {ID: "co", Type: "short", Label: "Company note", Party: "company", Required: true}}}}, map[string]store.FieldValue{"co": {Value: "Head office", FilledBy: "member"}})
	if !auto.Enabled {
		t.Errorf("filled required company box should keep auto-sign: %+v", auto)
	}
	if done := asClientSigns(t, st, svc, pkg.ShortCode); done.Status != store.PkgSigned {
		t.Errorf("filled: expected signed, got %s", done.Status)
	}
	// Required company date that fills in the signing date keeps auto-sign.
	st, svc, _, _, actor, biz = setupPkgEnv(t)
	_, auto = asSend(t, st, svc, actor, biz, []asDoc{{name: "Date", auto: true, fields: []store.Field{sig, {ID: "cod", Type: "date", Label: "Company date", Party: "company", Required: true, AutoFillSigningDate: true}}}}, nil)
	if !auto.Enabled {
		t.Errorf("auto-filled company date should keep auto-sign: %+v", auto)
	}
}

func TestAutoSignRuleWarningNamesAgreement(t *testing.T) {
	st, svc, _, _, actor, biz := setupPkgEnv(t)
	_, auto := asSend(t, st, svc, actor, biz, []asDoc{{name: "Auto One", auto: true}, {name: "Manual Two", auto: false}}, nil)
	if !strings.Contains(auto.Warning, `"Manual Two"`) || !strings.Contains(auto.Warning, "not set to Business Auto-Sign") {
		t.Errorf("warning should name the agreement: %q", auto.Warning)
	}
	if strings.Contains(auto.Warning, "\u2014") {
		t.Errorf("warning has an em dash: %q", auto.Warning)
	}
}

func TestAutoSignRuleAlreadySentEmptyCompanyBox(t *testing.T) {
	st, svc, _, _, actor, biz := setupPkgEnv(t)
	fields := []store.Field{{ID: "s1", Type: "signature", Party: "client"}, {ID: "co_note", Type: "short", Label: "Company note", Party: "company", Required: true}}
	pkg, _ := asSend(t, st, svc, actor, biz, []asDoc{{name: "Company box", auto: true, fields: fields}}, nil)
	pkg.AutoSign = true // as stored by the old rule
	_ = st.PutPackage(t.Context(), pkg)
	if done := asClientSigns(t, st, svc, pkg.ShortCode); done.Status != store.PkgPendingReview {
		t.Errorf("already-sent package with empty required company box should wait for review, got %s", done.Status)
	}
}

