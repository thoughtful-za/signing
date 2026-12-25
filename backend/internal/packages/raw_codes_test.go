package packages

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/thoughtful-za/signing/internal/pdf"
	"github.com/thoughtful-za/signing/internal/store"
)

func rawCodeTemplate(id, name, header, body, footer string, fields []store.Field) store.Template {
	return store.Template{ID: id, BusinessID: "b1", Name: name, Kind: "html", HeaderHTML: header, BodyHTML: body, FooterHTML: footer, Fields: fields, ExpiryDays: 30}
}

func draftAndSend(t *testing.T, svc *Service, actor store.Member, biz store.Business, ids ...string) (store.Package, error) {
	t.Helper()
	ctx := t.Context()
	pkg, _, err := svc.Draft(ctx, actor, biz, DraftInput{Name: "Raw code pack", TemplateIDs: ids, ClientName: "Test Client", ClientEmail: "client@example.co.za"})
	if err != nil {
		t.Fatalf("draft: %v", err)
	}
	return svc.Send(ctx, actor, biz, pkg.ID)
}

func TestRawCodes_SendRefusedForMissingBlock(t *testing.T) {
	cases := []struct {
		name, header, body, footer, want string
	}{
		{"body braces", "", "<p>Hello {{emp_name}}</p>", "", "Employment Agreement uses {{emp_name}}, but it has no block with that name. Add the block or remove the code."},
		{"body brackets", "", "<p>Hello [[emp_name]]</p>", "", "Employment Agreement uses [[emp_name]], but it has no block"},
		{"body marker", "", "<p>Hello <span data-field=\"emp_name\">x</span></p>", "", "Employment Agreement uses data-field=\"emp_name\", but it has no block"},
		{"body marker id", "", "<table><tr><td><span data-field-id=\"emp_name\"></span></td></tr></table>", "", "data-field-id=\"emp_name\""},
		{"table cell", "", "<table><tr><td>Cell {{cell_missing}}</td></tr></table>", "", "{{cell_missing}}"},
		{"header", "<p>Ref {{emp_no}}</p>", "<p>Body</p>", "", "Employment Agreement uses {{emp_no}} in its header or footer, but neither it nor any other agreement in this package has a block with that name."},
		{"footer", "", "<p>Body</p>", "<p>[[foot_missing]]</p>", "[[foot_missing]] in its header or footer"},
		{"footer marker", "", "<p>Body</p>", "<p><span data-field=\"foot_m\">x</span></p>", "data-field=\"foot_m\" in its header or footer"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			st, svc, _, _, actor, biz := setupPkgEnv(t)
			_ = st.PutTemplate(t.Context(), rawCodeTemplate("t1", "Employment Agreement", c.header, c.body, c.footer, nil))
			pkg, err := draftAndSend(t, svc, actor, biz, "t1")
			if err == nil {
				t.Fatalf("send should be refused")
			}
			if !strings.Contains(err.Error(), c.want) {
				t.Fatalf("error %q does not contain %q", err.Error(), c.want)
			}
			if strings.Contains(err.Error(), "\u2014") {
				t.Fatalf("error contains an em dash")
			}
			list, _ := st.ListPackages(t.Context(), biz.ID)
			if len(list) != 1 {
				t.Fatalf("expected one package, got %d", len(list))
			}
			cur := list[0]
			_ = pkg
			if cur.Status != store.PkgDraft || cur.ShortCode != "" {
				t.Fatalf("refused package must stay a draft, got %s %q", cur.Status, cur.ShortCode)
			}
		})
	}
}

func TestRawCodes_OrdinaryTextAndBuiltInsAllowed(t *testing.T) {
	st, svc, _, _, actor, biz := setupPkgEnv(t)
	body := "<p>Use {{a:b}} or {{a b}} or {nb} or {{ spaced words }} and [[x y]] and {{}}.</p><pre><code>{{ if .X }}</code></pre><p>Page X of Y</p>"
	_ = st.PutTemplate(t.Context(), rawCodeTemplate("t1", "Code Samples", "<p>{nb}</p>", body, "<p>Page X of Y</p>", nil))
	if _, err := draftAndSend(t, svc, actor, biz, "t1"); err != nil {
		t.Fatalf("ordinary text must not block sending: %v", err)
	}
}

func sharedPack(t *testing.T, st *store.Memory, filled bool) {
	t.Helper()
	a := rawCodeTemplate("ta", "Employment Agreement",
		"<p>H {{emp_name}} [[emp_no]] <span data-field=\"dept\">d</span></p>",
		"<p>Body shared {{emp_name}} and own {{role}}</p>",
		"<p>F {{emp_no}}</p>",
		[]store.Field{{ID: "role", Type: "text", Label: "Role"}})
	b := rawCodeTemplate("tb", "Second Agreement", "", "<p>Second {{emp_name}} {{emp_no}} {{dept}}</p>", "",
		[]store.Field{{ID: "emp_name", Type: "text", Label: "Employee Name"}, {ID: "emp_no", Type: "text", Label: "Employee No"}, {ID: "dept", Type: "text", Label: "Department"}})
	_ = st.PutTemplate(t.Context(), a)
	_ = st.PutTemplate(t.Context(), b)
	_ = filled
}

func TestRawCodes_SharedFromOtherAgreementSeparateAndCombined(t *testing.T) {
	for _, filled := range []bool{false, true} {
		st, svc, _, _, actor, biz := setupPkgEnv(t)
		sharedPack(t, st, filled)
		ctx := t.Context()
		pkg, _, err := svc.Draft(ctx, actor, biz, DraftInput{Name: "Shared", TemplateIDs: []string{"ta", "tb"}, ClientName: "Test Client", ClientEmail: "c@example.co.za"})
		if err != nil {
			t.Fatal(err)
		}
		if filled {
			pkg.Fields = map[string]store.FieldValue{"emp_name": {Value: "Naledi"}, "emp_no": {Value: "E77"}, "dept": {Value: "Sales"}, "role": {Value: "Clerk"}}
			_ = st.PutPackage(ctx, pkg)
		}
		sent, err := svc.Send(ctx, actor, biz, pkg.ID)
		if err != nil {
			t.Fatalf("filled=%v send: %v", filled, err)
		}
		if len(sent.DocumentPDFs) != 2 {
			t.Fatalf("expected separate PDFs")
		}
		combined, _ := st.GetBlob(ctx, sent.PDFKey)
		doc1, _ := st.GetBlob(ctx, sent.DocumentPDFs[0].PDFKey)
		for label, b := range map[string][]byte{"combined": combined.Bytes, "separate": doc1.Bytes} {
			txt := pdfText(t, b)
			for _, raw := range []string{"{{", "[[", "emp_name}}", "emp_no]]"} {
				if strings.Contains(txt, raw) {
					t.Errorf("filled=%v %s PDF prints raw code %q:\n%s", filled, label, raw, txt)
				}
			}
			if filled && (!strings.Contains(txt, "Naledi") || !strings.Contains(txt, "E77") || !strings.Contains(txt, "Sales")) {
				t.Errorf("filled=%v %s PDF misses shared values:\n%s", filled, label, txt)
			}
			if !filled && !strings.Contains(txt, "[Employee Name]") {
				t.Errorf("unfilled shared body code should show the block label like the combined PDF:\n%s", txt)
			}
		}
		snap, _ := svc.LoadSnapshot(ctx, sent)
		if snap.RendererVersion != pdf.CurrentRendererVersion {
			t.Fatalf("renderer version %d", snap.RendererVersion)
		}
	}
}

func TestRawCodes_BodySignatureFromOtherAgreementRefused(t *testing.T) {
	st, svc, _, _, actor, biz := setupPkgEnv(t)
	_ = st.PutTemplate(t.Context(), rawCodeTemplate("ta", "Agreement A", "", "<p>Sign {{sig_b}}</p>", "", nil))
	_ = st.PutTemplate(t.Context(), rawCodeTemplate("tb", "Agreement B", "", "<p>{{sig_b}}</p>", "", []store.Field{{ID: "sig_b", Type: store.FieldSignature, Label: "Sig", Party: "client"}}))
	if _, err := draftAndSend(t, svc, actor, biz, "ta", "tb"); err == nil || !strings.Contains(err.Error(), "Agreement A uses {{sig_b}}") {
		t.Fatalf("body code for a signature block of another agreement should be refused, got %v", err)
	}
}

// setRawSnapshot rewrites a sent package's snapshot to look like one sent
// before this fix, with renderer version 2.
func setRawSnapshotVersion(t *testing.T, st *store.Memory, p store.Package, v int) {
	t.Helper()
	ctx := context.Background()
	blob, err := st.GetBlob(ctx, p.SnapshotKey)
	if err != nil {
		t.Fatal(err)
	}
	var raw map[string]any
	if err := json.Unmarshal(blob.Bytes, &raw); err != nil {
		t.Fatal(err)
	}
	raw["rendererVersion"] = v
	b, _ := json.Marshal(raw)
	_ = st.PutBlob(ctx, store.Blob{Key: p.SnapshotKey, ContentType: "application/json", Bytes: b})
}

func TestRawCodes_AlreadySentPackageKeepsWorking(t *testing.T) {
	st, svc, _, u, actor, biz := setupPkgEnv(t)
	ctx := t.Context()
	sharedPack(t, st, false)
	pkg, _, _ := svc.Draft(ctx, actor, biz, DraftInput{Name: "Old", TemplateIDs: []string{"ta", "tb"}, ClientName: "Old Client", ClientEmail: "c@example.co.za"})
	sent, err := svc.Send(ctx, actor, biz, pkg.ID)
	if err != nil {
		t.Fatal(err)
	}
	// Make it look like a package sent before this fix whose first agreement
	// has a body code with no block anywhere.
	setRawSnapshotVersion(t, st, sent, 2)
	blob, _ := st.GetBlob(ctx, sent.SnapshotKey)
	var snap store.PackageSnapshot
	_ = json.Unmarshal(blob.Bytes, &snap)

	again, err := svc.Send(ctx, actor, biz, sent.ID)
	if err != nil || again.ShortCode != sent.ShortCode {
		t.Fatalf("sending an already sent package again must keep the same link: %v", err)
	}
	if _, _, err := svc.PublicOpen(ctx, sent.ShortCode, "", "127.0.0.1", "test"); err != nil {
		t.Fatalf("open: %v", err)
	}
	snap, err = svc.LoadSnapshot(ctx, sent)
	if err != nil {
		t.Fatal(err)
	}
	if snap.RendererVersion != 2 {
		t.Fatalf("version rewrite failed: %d", snap.RendererVersion)
	}
	d := snap.Documents[0]
	d.BodyHTML += "<p>Old raw {{gone_block}}</p>"
	old, _, err := pdf.RenderPackage(pdf.PackageRenderInput{Title: d.Name, Documents: []pdf.DocumentInput{renderDocFromSnapshot(d)}, Values: sent.Fields, PackageHeaderFooterFields: packageHeaderFooterFields(snap)})
	if err != nil {
		t.Fatal(err)
	}
	if txt := pdfText(t, old); !strings.Contains(txt, "{{gone_block}}") || !strings.Contains(txt, "{{emp_name}}") || !strings.Contains(txt, "H {{emp_name}}") {
		t.Fatalf("package sent earlier should render its separate PDF as before:\n%s", txt)
	}
	if err := svc.Consent(ctx, sent.ShortCode, "", "127.0.0.1", "test"); err != nil {
		t.Fatal(err)
	}
	_ = u
}
