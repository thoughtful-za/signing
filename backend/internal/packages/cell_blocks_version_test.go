package packages

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/thoughtful-za/signing/internal/pdf"
	"github.com/thoughtful-za/signing/internal/signing"
	"github.com/thoughtful-za/signing/internal/store"
)

const cellBlocksBody = `<table><tbody><tr><td><p><b>Party A</b></p></td><td><p>Example Trading (Pty) Ltd</p><p>Registration number 2000/000000/07</p></td></tr></tbody></table><p>Client {{name}} signs below.</p><p>{{sig}}</p>`

func draftCellPackage(t *testing.T, st *store.Memory, svc *Service, actor store.Member, biz store.Business, auto bool) store.Package {
	t.Helper()
	ctx := t.Context()
	tmpl := store.Template{
		ID: "tc", BusinessID: biz.ID, Name: "Cell Agreement", Kind: "html",
		BodyHTML:         cellBlocksBody,
		ViewableByTitles: []string{"HR Manager"},
		SigningTitles:    []string{"HR Manager"},
		AutoSign:         auto,
		Fields: []store.Field{
			{ID: "name", Type: "fullname", Label: "Full Name", Party: "client", Required: true, SafeForAutoSign: true},
			{ID: "sig", Type: "signature", Label: "Signature", Party: "client"},
		},
	}
	if !auto {
		tmpl.Fields = append(tmpl.Fields, store.Field{ID: "csig", Type: "signature", Label: "Company signature", Party: "company"})
		tmpl.BodyHTML += `<p>{{csig}}</p>`
	}
	_ = st.PutTemplate(ctx, tmpl)
	pkg, _, err := svc.Draft(ctx, actor, biz, DraftInput{Name: "Cell package", TemplateIDs: []string{"tc"}, ClientName: "Test Client"})
	if err != nil {
		t.Fatalf("draft: %v", err)
	}
	return pkg
}

// makeOldSnapshot rewrites the stored snapshot as one written before renderer
// versions existed (no rendererVersion), and re-renders the frozen PDF with the
// earlier layout, as a package sent before this release would have.
func makeOldSnapshot(t *testing.T, st *store.Memory, p store.Package) {
	t.Helper()
	ctx := t.Context()
	blob, err := st.GetBlob(ctx, p.SnapshotKey)
	if err != nil {
		t.Fatal(err)
	}
	var raw map[string]any
	if err := json.Unmarshal(blob.Bytes, &raw); err != nil {
		t.Fatal(err)
	}
	if _, ok := raw["rendererVersion"]; !ok {
		t.Fatal("newly sent snapshot should record the renderer version")
	}
	delete(raw, "rendererVersion")
	b, _ := json.Marshal(raw)
	_ = st.PutBlob(ctx, store.Blob{Key: p.SnapshotKey, ContentType: "application/json", Bytes: b})
}

func separated(t *testing.T, data []byte) bool {
	t.Helper()
	txt := pdfText(t, data)
	for _, ln := range strings.Split(txt, "\n") {
		if strings.Contains(ln, "Example Trading (Pty) Ltd") {
			return !strings.Contains(ln, "Registration number")
		}
	}
	t.Fatalf("party line not found:\n%s", txt)
	return false
}

func clientSigns(t *testing.T, svc *Service, code string) {
	t.Helper()
	if err := svc.Consent(context.Background(), code, "", "127.0.0.1", "test"); err != nil {
		t.Fatalf("consent: %v", err)
	}
	if err := svc.FillField(context.Background(), code, "", "name", "Test Client", "127.0.0.1", "test"); err != nil {
		t.Fatalf("fill: %v", err)
	}
	if err := svc.ApplyMark(context.Background(), code, "", "sig", "signature", "draw", testPNGURL(t, 80, 24, false), "127.0.0.1", "test", false); err != nil {
		t.Fatalf("sig: %v", err)
	}
}

func TestNewPackageUsesSeparateCellLinesEverywhere(t *testing.T) {
	ctx := t.Context()
	st, svc, _, _, actor, biz := setupPkgEnv(t)
	pkg := draftCellPackage(t, st, svc, actor, biz, true)
	pkg, err := svc.Send(ctx, actor, biz, pkg.ID)
	if err != nil {
		t.Fatalf("send: %v", err)
	}
	snap, err := svc.LoadSnapshot(ctx, pkg)
	if err != nil {
		t.Fatal(err)
	}
	if snap.RendererVersion != pdf.CellBlocksRendererVersion {
		t.Fatalf("snapshot renderer version = %d", snap.RendererVersion)
	}
	frozen, _ := st.GetBlob(ctx, pkg.PDFKey)
	if !separated(t, frozen.Bytes) {
		t.Error("sent PDF of a new package should put cell paragraphs on separate lines")
	}
	clientSigns(t, svc, pkg.ShortCode)
	done, err := svc.CompleteClient(ctx, pkg.ShortCode, "", "127.0.0.1", "test")
	if err != nil {
		t.Fatalf("complete: %v", err)
	}
	if done.Status != store.PkgSigned {
		t.Fatalf("status %s", done.Status)
	}
	signed, _ := st.GetBlob(ctx, done.SignedPDFKey)
	if !separated(t, signed.Bytes) {
		t.Error("finished PDF of a new package should put cell paragraphs on separate lines")
	}
	frozenAfter, _ := st.GetBlob(ctx, done.PDFKey)
	if !bytes.Equal(frozen.Bytes, frozenAfter.Bytes) {
		t.Error("frozen PDF changed")
	}
}

func TestPackageSentBeforeKeepsEarlierCellLayout(t *testing.T) {
	ctx := t.Context()
	st, svc, _, u, actor, biz := setupPkgEnv(t)
	pkg := draftCellPackage(t, st, svc, actor, biz, false)
	pkg, err := svc.Send(ctx, actor, biz, pkg.ID)
	if err != nil {
		t.Fatalf("send: %v", err)
	}
	makeOldSnapshot(t, st, pkg)
	// The frozen PDF as it was sent before the release: earlier layout.
	snap, _ := svc.LoadSnapshot(ctx, pkg)
	if snap.RendererVersion != 0 {
		t.Fatalf("old snapshot version = %d", snap.RendererVersion)
	}
	oldFrozen, _, err := pdf.RenderPackage(pdf.PackageRenderInput{
		Title: pkg.Name, BusinessName: biz.Name, ClientName: pkg.ClientName,
		Documents: renderDocsFromSnapshot(snap), Values: snap.PrefilledFields,
	})
	if err != nil {
		t.Fatal(err)
	}
	_ = st.PutBlob(ctx, store.Blob{Key: pkg.PDFKey, ContentType: "application/pdf", Bytes: oldFrozen})
	pkg.PDFHash = fmt.Sprintf("%x", signing.Digest(oldFrozen))
	if err := st.PutPackage(ctx, pkg); err != nil {
		t.Fatal(err)
	}
	if separated(t, oldFrozen) {
		t.Fatal("earlier layout should draw the paragraphs run together")
	}

	clientSigns(t, svc, pkg.ShortCode)
	mid, err := svc.CompleteClient(ctx, pkg.ShortCode, "", "127.0.0.1", "test")
	if err != nil {
		t.Fatalf("complete: %v", err)
	}
	if !WaitingForCompany(mid) {
		t.Fatalf("expected waiting for company, status %s completed %v", mid.Status, mid.ClientCompletedAt != nil)
	}
	waiting, err := svc.WaitingCopyPDF(ctx, mid)
	if err != nil {
		t.Fatalf("waiting copy: %v", err)
	}
	if separated(t, waiting) {
		t.Error("waiting copy of a package sent before must keep the earlier layout")
	}
	orig, _, err := svc.PublicDocumentPDFChoice(ctx, pkg.ShortCode, "", "127.0.0.1", "test", true)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(orig, oldFrozen) {
		t.Error("original=1 must return the stored sent PDF unchanged")
	}

	// Company signs.
	done, err := svc.Countersign(ctx, actor, u, mid.ID)
	if err != nil {
		t.Fatalf("countersign: %v", err)
	}
	if done.Status != store.PkgSigned {
		t.Fatalf("status %s", done.Status)
	}
	signed, _ := st.GetBlob(ctx, done.SignedPDFKey)
	if separated(t, signed.Bytes) {
		t.Error("finished PDF of a package sent before must keep the earlier layout")
	}
	frozenAfter, _ := st.GetBlob(ctx, done.PDFKey)
	if !bytes.Equal(frozenAfter.Bytes, oldFrozen) {
		t.Error("stored sent PDF changed")
	}
}

func TestNewPackageWaitingCopyUsesSeparateCellLines(t *testing.T) {
	ctx := t.Context()
	st, svc, _, u, actor, biz := setupPkgEnv(t)
	pkg := draftCellPackage(t, st, svc, actor, biz, false)
	pkg, err := svc.Send(ctx, actor, biz, pkg.ID)
	if err != nil {
		t.Fatalf("send: %v", err)
	}
	clientSigns(t, svc, pkg.ShortCode)
	mid, err := svc.CompleteClient(ctx, pkg.ShortCode, "", "127.0.0.1", "test")
	if err != nil {
		t.Fatalf("complete: %v", err)
	}
	if !WaitingForCompany(mid) {
		t.Fatalf("expected waiting, status %s", mid.Status)
	}
	waiting, err := svc.WaitingCopyPDF(ctx, mid)
	if err != nil {
		t.Fatal(err)
	}
	if !separated(t, waiting) {
		t.Error("waiting copy of a new package should put cell paragraphs on separate lines")
	}
	done, err := svc.Countersign(ctx, actor, u, mid.ID)
	if err != nil {
		t.Fatalf("countersign: %v", err)
	}
	signed, _ := st.GetBlob(ctx, done.SignedPDFKey)
	if !separated(t, signed.Bytes) {
		t.Error("finished PDF of a new package should put cell paragraphs on separate lines")
	}
}
