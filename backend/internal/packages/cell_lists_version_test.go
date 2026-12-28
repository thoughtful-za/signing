package packages

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/thoughtful-za/signing/internal/pdf"
	"github.com/thoughtful-za/signing/internal/signing"
	"github.com/thoughtful-za/signing/internal/store"
)

const cellListsBody = `<table><tbody><tr><td><p><b>Duties</b></p></td><td><ul><li>Keep records</li><li>Report monthly</li></ul><ol><li>First step</li><li>Second step</li></ol></td></tr><tr><td>Party</td><td><p>Example Trading (Pty) Ltd</p><p>Registration number 2000/000000/07</p></td></tr></tbody></table><p>Client {{name}} signs below.</p><p>{{sig}}</p>`

func draftCellListPackage(t *testing.T, st *store.Memory, svc *Service, actor store.Member, biz store.Business, auto bool) store.Package {
	t.Helper()
	ctx := t.Context()
	tmpl := store.Template{
		ID: "tl", BusinessID: biz.ID, Name: "List Agreement", Kind: "html",
		BodyHTML:         cellListsBody,
		ViewableByTitles: []string{"HR Manager"},
		SigningTitles:    []string{"HR Manager"},
		AutoSign:         auto,
		Fields: []store.Field{
			{ID: "name", Type: "fullname", Label: "Full Name", Party: "client", Required: true, SafeForAutoSign: true},
			{ID: "sig", Type: "signature", Label: "Signature", Party: "client"},
		},
	}
	if !auto {
		tmpl.Fields = append(tmpl.Fields, store.Field{ID: "csig", Type: "signature", Label: "Business signature", Party: "company"})
		tmpl.BodyHTML += `<p>{{csig}}</p>`
	}
	_ = st.PutTemplate(ctx, tmpl)
	pkg, _, err := svc.Draft(ctx, actor, biz, DraftInput{Name: "List package", TemplateIDs: []string{"tl"}, ClientName: "Test Client"})
	if err != nil {
		t.Fatalf("draft: %v", err)
	}
	return pkg
}

// setSnapshotVersion rewrites the stored snapshot to the given renderer version
// (0 removes it, as for packages sent before versions existed).
func setSnapshotVersion(t *testing.T, st *store.Memory, p store.Package, v int) {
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
	if v == 0 {
		delete(raw, "rendererVersion")
	} else {
		raw["rendererVersion"] = v
	}
	b, _ := json.Marshal(raw)
	_ = st.PutBlob(ctx, store.Blob{Key: p.SnapshotKey, ContentType: "application/json", Bytes: b})
}

func normText(t *testing.T, data []byte) string {
	t.Helper()
	var lines []string
	for _, ln := range strings.Split(pdfText(t, data), "\n") {
		lines = append(lines, strings.Join(strings.Fields(ln), " "))
	}
	return strings.Join(lines, "\n")
}

func hasMarkers(s string) bool {
	lines := strings.Split(s, "\n")
	has := func(w string) bool {
		for _, ln := range lines {
			if strings.TrimSpace(ln) == w {
				return true
			}
		}
		return false
	}
	return has("•") && has("1.") && has("2.")
}

func itemsOnOwnLines(s string) bool {
	for _, ln := range strings.Split(s, "\n") {
		if strings.HasSuffix(ln, "Keep records") {
			return true
		}
	}
	return false
}

func TestNewPackageDrawsCellListMarkersEverywhere(t *testing.T) {
	ctx := t.Context()
	st, svc, _, u, actor, biz := setupPkgEnv(t)
	pkg := draftCellListPackage(t, st, svc, actor, biz, false)
	pkg, err := svc.Send(ctx, actor, biz, pkg.ID)
	if err != nil {
		t.Fatalf("send: %v", err)
	}
	snap, err := svc.LoadSnapshot(ctx, pkg)
	if err != nil {
		t.Fatal(err)
	}
	if snap.RendererVersion != pdf.CurrentRendererVersion || pdf.CurrentRendererVersion != 7 {
		t.Fatalf("snapshot renderer version = %d", snap.RendererVersion)
	}
	frozen, _ := st.GetBlob(ctx, pkg.PDFKey)
	if !hasMarkers(normText(t, frozen.Bytes)) {
		t.Errorf("sent PDF should show list markers in cells:\n%s", normText(t, frozen.Bytes))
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
	if !hasMarkers(normText(t, waiting)) {
		t.Error("waiting copy of a new package should show list markers in cells")
	}
	orig, _, err := svc.PublicDocumentPDFChoice(ctx, pkg.ShortCode, "", "127.0.0.1", "test", true)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(orig, frozen.Bytes) {
		t.Error("original=1 must return the stored sent PDF unchanged")
	}
	done, err := svc.Countersign(ctx, actor, u, mid.ID)
	if err != nil {
		t.Fatalf("countersign: %v", err)
	}
	signed, _ := st.GetBlob(ctx, done.SignedPDFKey)
	if !hasMarkers(normText(t, signed.Bytes)) {
		t.Error("finished PDF of a new package should show list markers in cells")
	}
}

func TestPackagesSentEarlierKeepTheirCellListLayout(t *testing.T) {
	for _, v := range []int{0, 1} {
		t.Run(map[int]string{0: "no version", 1: "version 1"}[v], func(t *testing.T) {
			ctx := t.Context()
			st, svc, _, u, actor, biz := setupPkgEnv(t)
			pkg := draftCellListPackage(t, st, svc, actor, biz, false)
			pkg, err := svc.Send(ctx, actor, biz, pkg.ID)
			if err != nil {
				t.Fatalf("send: %v", err)
			}
			setSnapshotVersion(t, st, pkg, v)
			snap, _ := svc.LoadSnapshot(ctx, pkg)
			if snap.RendererVersion != v {
				t.Fatalf("snapshot version = %d", snap.RendererVersion)
			}
			// The PDF as it was sent with that version.
			sent, _, err := pdf.RenderPackage(pdf.PackageRenderInput{
				Title: pkg.Name, BusinessName: biz.Name, ClientName: pkg.ClientName,
				Documents: renderDocsFromSnapshot(snap), Values: snap.PrefilledFields,
				CellBlocksOnNewLines: pdf.CellBlocksOnNewLinesFor(v),
			})
			if err != nil {
				t.Fatal(err)
			}
			_ = st.PutBlob(ctx, store.Blob{Key: pkg.PDFKey, ContentType: "application/pdf", Bytes: sent})
			pkg.PDFHash = fmt.Sprintf("%x", signing.Digest(sent))
			if err := st.PutPackage(ctx, pkg); err != nil {
				t.Fatal(err)
			}
			stxt := normText(t, sent)
			if hasMarkers(stxt) {
				t.Fatalf("version %d should not draw markers", v)
			}
			if itemsOnOwnLines(stxt) != (v == 1) {
				t.Fatalf("version %d sent layout unexpected:\n%s", v, stxt)
			}

			clientSigns(t, svc, pkg.ShortCode)
			mid, err := svc.CompleteClient(ctx, pkg.ShortCode, "", "127.0.0.1", "test")
			if err != nil {
				t.Fatalf("complete: %v", err)
			}
			waiting, err := svc.WaitingCopyPDF(ctx, mid)
			if err != nil {
				t.Fatal(err)
			}
			wtxt := normText(t, waiting)
			if hasMarkers(wtxt) || itemsOnOwnLines(wtxt) != (v == 1) {
				t.Errorf("waiting copy of a version %d package changed layout:\n%s", v, wtxt)
			}
			orig, _, err := svc.PublicDocumentPDFChoice(ctx, pkg.ShortCode, "", "127.0.0.1", "test", true)
			if err != nil {
				t.Fatal(err)
			}
			if !bytes.Equal(orig, sent) {
				t.Error("original=1 must return the stored sent PDF unchanged")
			}
			done, err := svc.Countersign(ctx, actor, u, mid.ID)
			if err != nil {
				t.Fatalf("countersign: %v", err)
			}
			signed, _ := st.GetBlob(ctx, done.SignedPDFKey)
			dtxt := normText(t, signed.Bytes)
			if hasMarkers(dtxt) || itemsOnOwnLines(dtxt) != (v == 1) {
				t.Errorf("finished PDF of a version %d package changed layout:\n%s", v, dtxt)
			}
			frozenAfter, _ := st.GetBlob(ctx, done.PDFKey)
			if !bytes.Equal(frozenAfter.Bytes, sent) {
				t.Error("stored sent PDF changed")
			}
		})
	}
}
