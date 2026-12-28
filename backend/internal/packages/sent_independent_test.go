package packages

import (
	"strings"
	"testing"

	"github.com/thoughtful-za/signing/internal/store"
)

func TestSentPackageIgnoresLaterTemplateUnpublishEditAndRepublish(t *testing.T) {
	ctx := t.Context()
	st, svc, _, _, actor, biz := setupPkgEnv(t)

	tmpl := store.Template{
		ID: "t-sent", BusinessID: biz.ID, Name: "Original Agreement", Kind: "html",
		HeaderHTML: "<p>Original Header</p>",
		BodyHTML:   "<p>Original Clause Alpha for {{name}}.</p>",
		FooterHTML: "Page X of Y",
		AutoSign:   true,
		Fields: []store.Field{
			{ID: "name", Type: "fullname", Label: "Full Name", Party: "client", Required: true, SafeForAutoSign: true},
			{ID: "sig", Type: "signature", Label: "Signature", Party: "client"},
			{ID: "ini", Type: "initials", Label: "Initials", Party: "client"},
		},
	}
	if err := st.PutTemplate(ctx, tmpl); err != nil {
		t.Fatal(err)
	}

	pkg, _, err := svc.Draft(ctx, actor, biz, DraftInput{
		Name: "Sent package", TemplateIDs: []string{"t-sent"}, ClientName: "Thabo Mokoena",
	})
	if err != nil {
		t.Fatalf("draft: %v", err)
	}
	pkg, err = svc.Send(ctx, actor, biz, pkg.ID)
	if err != nil {
		t.Fatalf("send: %v", err)
	}
	snapBefore, err := svc.LoadSnapshot(ctx, pkg)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(snapBefore.Documents[0].BodyHTML, "Original Clause Alpha") {
		t.Fatal("sent snapshot missing original wording")
	}

	tmpl.PublishState = "draft"
	tmpl.Name = "Changed Agreement"
	tmpl.BodyHTML = "<p>Changed Clause Beta.</p>"
	tmpl.AutoSign = false
	if err := st.PutTemplate(ctx, tmpl); err != nil {
		t.Fatal(err)
	}
	tmpl.PublishState = "published"
	if err := st.PutTemplate(ctx, tmpl); err != nil {
		t.Fatal(err)
	}

	if err := svc.Consent(ctx, pkg.ShortCode, "", "127.0.0.1", "test"); err != nil {
		t.Fatalf("consent after template change: %v", err)
	}
	if err := svc.FillField(ctx, pkg.ShortCode, "", "name", "Thabo Mokoena", "127.0.0.1", "test"); err != nil {
		t.Fatalf("fill after template change: %v", err)
	}
	if err := svc.ApplyMark(ctx, pkg.ShortCode, "", "sig", "signature", "draw", testPNGURL(t, 80, 24, false), "127.0.0.1", "test", false); err != nil {
		t.Fatalf("sign after template change: %v", err)
	}
	if err := svc.ApplyMark(ctx, pkg.ShortCode, "", "ini", "initials", "draw", testPNGURL(t, 30, 20, false), "127.0.0.1", "test", false); err != nil {
		t.Fatalf("initial after template change: %v", err)
	}
	done, err := svc.CompleteClient(ctx, pkg.ShortCode, "", "127.0.0.1", "test")
	if err != nil {
		t.Fatalf("complete after template change: %v", err)
	}
	if done.Status != store.PkgSigned {
		t.Fatalf("expected auto-sign to finish the sent package, got %s", done.Status)
	}

	snapAfter, err := svc.LoadSnapshot(ctx, done)
	if err != nil {
		t.Fatal(err)
	}
	if snapAfter.Documents[0].BodyHTML != snapBefore.Documents[0].BodyHTML || snapAfter.Documents[0].Name != snapBefore.Documents[0].Name {
		t.Fatal("sent snapshot changed after the template was unpublished, edited and published again")
	}
	if !snapAfter.Documents[0].AutoSign {
		t.Fatal("sent snapshot lost the original Auto-Sign setting")
	}

	signedBlob, err := st.GetBlob(ctx, done.SignedPDFKey)
	if err != nil {
		t.Fatalf("signed.pdf missing: %v", err)
	}
	txt := pdfText(t, signedBlob.Bytes)
	if !strings.Contains(txt, "Original Clause Alpha") {
		t.Fatal("signed PDF missing original snapshot text")
	}
	if strings.Contains(txt, "Changed Clause Beta") {
		t.Fatal("signed PDF used later template wording")
	}
}
