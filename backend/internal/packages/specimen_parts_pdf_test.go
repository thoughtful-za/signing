package packages

import (
	"bytes"
	"context"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/thoughtful-za/signing/internal/store"
)

// sizedMark makes a transparent PNG with a coloured diagonal stroke, with a
// unique pixel size so it can be recognised among the images in a PDF.
func sizedMark(t *testing.T, w, h int, c color.NRGBA) []byte {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for x := 0; x < w; x++ {
		y := x * h / w
		for dy := 0; dy < 3 && y+dy < h; dy++ {
			img.SetNRGBA(x, y+dy, c)
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatalf("png: %v", err)
	}
	return buf.Bytes()
}

func pngDataURL(b []byte) string {
	return "data:image/png;base64," + base64Encode(b)
}

func base64Encode(b []byte) string {
	const tbl = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789+/"
	var out bytes.Buffer
	for i := 0; i < len(b); i += 3 {
		var n uint32
		rem := len(b) - i
		n = uint32(b[i]) << 16
		if rem > 1 {
			n |= uint32(b[i+1]) << 8
		}
		if rem > 2 {
			n |= uint32(b[i+2])
		}
		out.WriteByte(tbl[(n>>18)&63])
		out.WriteByte(tbl[(n>>12)&63])
		if rem > 1 {
			out.WriteByte(tbl[(n>>6)&63])
		} else {
			out.WriteByte('=')
		}
		if rem > 2 {
			out.WriteByte(tbl[n&63])
		} else {
			out.WriteByte('=')
		}
	}
	return out.String()
}

// pdfImageSizes returns "WxH" for every image embedded in the PDF.
func pdfImageSizes(t *testing.T, data []byte) map[string]int {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, "signed.pdf")
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
	out, err := exec.Command("pdfimages", "-list", path).CombinedOutput()
	if err != nil {
		t.Fatalf("pdfimages: %v %s", err, out)
	}
	sizes := map[string]int{}
	for _, line := range bytes.Split(out, []byte("\n")) {
		f := bytes.Fields(line)
		if len(f) < 5 || string(f[2]) != "image" {
			continue
		}
		sizes[string(f[3])+"x"+string(f[4])]++
	}
	return sizes
}

func autoSignCompanyDoc(t *testing.T, st *store.Memory, svc *Service, actor store.Member, biz store.Business, name string) []byte {
	t.Helper()
	ctx := context.Background()
	tmpl := store.Template{
		ID: "t-" + name, BusinessID: biz.ID, Name: name, Kind: "html",
		BodyHTML:                 "<p>Business signature and initials example.</p>",
		ViewableByTitles:         []string{"HR Manager"},
		SigningTitles:            []string{"HR Manager"},
		AutoSign:                 true,
		ExpiryDays:               14,
		RequireInitialsEveryPage: true,
		InitialsCorner:           "bottom-right",
		Fields: []store.Field{
			{ID: "sig", Type: "signature", Label: "Signature", Party: "client"},
			{ID: "ini", Type: "initials", Label: "Initials", Party: "client"},
			{ID: "csig", Type: "signature", Label: "Business signature", Party: "company"},
			{ID: "cini", Type: "initials", Label: "Company initials", Party: "company"},
		},
	}
	if err := st.PutTemplate(ctx, tmpl); err != nil {
		t.Fatal(err)
	}
	pkg, _, err := svc.Draft(ctx, actor, biz, DraftInput{Name: name, TemplateIDs: []string{tmpl.ID}, ClientName: "Client Example"})
	if err != nil {
		t.Fatalf("draft: %v", err)
	}
	pkg, err = svc.Send(ctx, actor, biz, pkg.ID)
	if err != nil {
		t.Fatalf("send: %v", err)
	}
	if err := svc.Consent(ctx, pkg.ShortCode, "", "127.0.0.1", "test"); err != nil {
		t.Fatalf("consent: %v", err)
	}
	if err := svc.ApplyMark(ctx, pkg.ShortCode, "", "sig", "signature", "draw", testPNGURL(t, 80, 24, false), "127.0.0.1", "test", false); err != nil {
		t.Fatalf("sig: %v", err)
	}
	if err := svc.ApplyMark(ctx, pkg.ShortCode, "", "ini", "initials", "draw", testPNGURL(t, 30, 20, false), "127.0.0.1", "test", false); err != nil {
		t.Fatalf("ini: %v", err)
	}
	done, err := svc.CompleteClient(ctx, pkg.ShortCode, "", "127.0.0.1", "test")
	if err != nil {
		t.Fatalf("complete: %v", err)
	}
	if done.Status != store.PkgSigned {
		t.Fatalf("expected signed, got %s", done.Status)
	}
	blob, err := st.GetBlob(ctx, done.SignedPDFKey)
	if err != nil {
		t.Fatal(err)
	}
	return blob.Bytes
}

func TestCompanySpecimenSignatureAndInitialsReachTheirOwnPlaces(t *testing.T) {
	ctx := context.Background()
	st, svc, _, _, actor, biz := setupPkgEnv(t)
	navy := color.NRGBA{R: 17, G: 32, B: 52, A: 255}
	green := color.NRGBA{R: 1, G: 125, B: 71, A: 255}

	sigA := sizedMark(t, 301, 101, navy)
	iniA := sizedMark(t, 151, 97, green)
	sigB := sizedMark(t, 303, 103, navy)
	_ = st.PutBlob(ctx, store.Blob{Key: "spec/sigA.png", Bytes: sigA, ContentType: "image/png"})
	_ = st.PutBlob(ctx, store.Blob{Key: "spec/iniA.png", Bytes: iniA, ContentType: "image/png"})
	_ = st.PutBlob(ctx, store.Blob{Key: "spec/sigB.png", Bytes: sigB, ContentType: "image/png"})
	_ = st.PutSpecimen(ctx, store.Specimen{BusinessID: "b1", UserID: "u1", Enabled: true, ActiveVersion: 2, SignatureKey: "spec/sigA.png", InitialsKey: "spec/iniA.png"})
	_ = st.PutSpecimenVersion(ctx, store.SpecimenVersion{BusinessID: "b1", UserID: "u1", Version: 2, SignatureKey: "spec/sigA.png", InitialsKey: "spec/iniA.png", Action: "capture_initials"})

	pdfBytes := autoSignCompanyDoc(t, st, svc, actor, biz, "SeparateMarks")
	sizes := pdfImageSizes(t, pdfBytes)
	if sizes["301x101"] == 0 {
		t.Fatalf("business signature image missing from finished PDF: %v", sizes)
	}
	if sizes["151x97"] < 2 {
		t.Fatalf("company initials image should appear in the initials field and on every page: %v", sizes)
	}

	// Replace only the signature (as a partial save does): initials stay.
	_ = st.PutSpecimen(ctx, store.Specimen{BusinessID: "b1", UserID: "u1", Enabled: true, ActiveVersion: 3, SignatureKey: "spec/sigB.png", InitialsKey: "spec/iniA.png"})
	_ = st.PutSpecimenVersion(ctx, store.SpecimenVersion{BusinessID: "b1", UserID: "u1", Version: 3, SignatureKey: "spec/sigB.png", InitialsKey: "spec/iniA.png", Action: "capture_signature"})
	pdfBytes = autoSignCompanyDoc(t, st, svc, actor, biz, "ReplacedSignature")
	sizes = pdfImageSizes(t, pdfBytes)
	if sizes["303x103"] == 0 || sizes["301x101"] != 0 {
		t.Fatalf("new signature not used, or old signature still present: %v", sizes)
	}
	if sizes["151x97"] < 2 {
		t.Fatalf("replacing the signature lost the initials: %v", sizes)
	}

	// Older Specimen where the initials are a copy of the signature: documents
	// still seal, and the stored copy is used as before.
	_ = st.PutSpecimen(ctx, store.Specimen{BusinessID: "b1", UserID: "u1", Enabled: true, ActiveVersion: 4, SignatureKey: "spec/sigB.png", InitialsKey: "spec/sigB.png"})
	_ = st.PutSpecimenVersion(ctx, store.SpecimenVersion{BusinessID: "b1", UserID: "u1", Version: 4, SignatureKey: "spec/sigB.png", InitialsKey: "spec/sigB.png", Action: "capture"})
	pdfBytes = autoSignCompanyDoc(t, st, svc, actor, biz, "CopiedInitials")
	sizes = pdfImageSizes(t, pdfBytes)
	if sizes["303x103"] < 3 {
		t.Fatalf("copied initials should still seal with the stored image: %v", sizes)
	}
	fmt.Println("sizes", sizes)
}
