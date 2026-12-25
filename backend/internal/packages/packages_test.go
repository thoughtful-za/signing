package packages

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"image"
	"image/color"
	"image/png"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/thoughtful-za/signing/internal/audit"
	"github.com/thoughtful-za/signing/internal/business"
	"github.com/thoughtful-za/signing/internal/notify"
	"github.com/thoughtful-za/signing/internal/signing"
	"github.com/thoughtful-za/signing/internal/store"
)

type toggleSigner struct {
	fail  bool
	inner signing.HashSigner
}

func (s *toggleSigner) PublicKeyPEM() string { return s.inner.PublicKeyPEM() }

func (s *toggleSigner) SignHash(ctx context.Context, digest [32]byte) ([]byte, error) {
	if s.fail {
		return nil, errors.New("simulated HSM token unavailable")
	}
	return s.inner.SignHash(ctx, digest)
}

func testPNGURL(t *testing.T, w, h int, transparent bool) string {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	if !transparent {
		ink := color.NRGBA{R: 17, G: 32, B: 52, A: 255}
		for x := 1; x < w-1; x++ {
			img.SetNRGBA(x, h/2, ink)
		}
		img.SetNRGBA(0, 0, ink)
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatalf("png encode: %v", err)
	}
	return "data:image/png;base64," + base64.StdEncoding.EncodeToString(buf.Bytes())
}

func testPNGBytes(t *testing.T, w, h int) []byte {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	ink := color.NRGBA{R: 1, G: 125, B: 71, A: 255}
	for x := 1; x < w-1; x++ {
		img.SetNRGBA(x, h/2, ink)
	}
	img.SetNRGBA(0, 0, ink)
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatalf("png encode: %v", err)
	}
	return buf.Bytes()
}

func pdfText(t *testing.T, data []byte) string {
	t.Helper()
	cmd := exec.Command("pdftotext", "-", "-")
	cmd.Stdin = bytes.NewReader(data)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("pdftotext: %v (%s)", err, string(out))
	}
	return string(out)
}

func setupPkgEnv(t *testing.T) (*store.Memory, *Service, *toggleSigner, store.User, store.Member, store.Business) {
	t.Helper()
	st := store.NewMemory()
	aud := &audit.Logger{Store: st}
	bizSvc := &business.Service{Store: st, Notify: notify.NewMemory(), Origin: "https://signing.co.za"}
	ls, err := signing.NewLocalSigner()
	if err != nil {
		t.Fatalf("local signer: %v", err)
	}
	sig := &toggleSigner{inner: ls}
	svc := &Service{Store: st, Audit: aud, Business: bizSvc, Signer: sig, Origin: "https://signing.co.za"}

	ctx := t.Context()
	u := store.User{ID: "u1", FullName: "Thandi Mokoena", Email: "thandi@example.co.za", TOTPEnabled: true}
	_ = st.PutUser(ctx, u)
	biz := store.Business{ID: "b1", Name: "AM.CO.ZA (Pty) Ltd", DefaultExpiryDays: 30}
	_ = st.PutBusiness(ctx, biz)
	m := store.Member{BusinessID: "b1", UserID: "u1", Name: "Thandi Mokoena", Title: "HR Manager", Role: store.RoleAdmin, Status: store.MemberActive, SpecimenEnabled: true}
	_ = st.PutMember(ctx, m)
	_ = st.PutBlob(ctx, store.Blob{Key: "spec/sig.png", ContentType: "image/png", Bytes: testPNGBytes(t, 80, 24)})
	_ = st.PutBlob(ctx, store.Blob{Key: "spec/ini.png", ContentType: "image/png", Bytes: testPNGBytes(t, 30, 20)})
	_ = st.PutSpecimen(ctx, store.Specimen{BusinessID: "b1", UserID: "u1", Enabled: true, ActiveVersion: 1, SignatureKey: "spec/sig.png", InitialsKey: "spec/ini.png"})
	_ = st.PutSpecimenVersion(ctx, store.SpecimenVersion{BusinessID: "b1", UserID: "u1", Version: 1, SignatureKey: "spec/sig.png", InitialsKey: "spec/ini.png"})
	return st, svc, sig, u, m, biz
}

func TestImmutableSnapshotAndSealRetryWithoutLosingCompletion(t *testing.T) {
	ctx := t.Context()
	st, svc, sig, _, actor, biz := setupPkgEnv(t)

	tmpl := store.Template{
		ID: "t1", BusinessID: biz.ID, Name: "Original Agreement", Kind: "html",
		HeaderHTML: "<p>Original Header</p>",
		BodyHTML:   "<p>Original Clause Alpha for {{name}}.</p>",
		FooterHTML: "Page X of Y",
		ViewableByTitles: []string{"HR Manager"},
		SigningTitles:    []string{"HR Manager"},
		AutoSign:         true,
		ExpiryDays:       14,
		RequireInitialsEveryPage: true,
		InitialsCorner:           "bottom-right",
		Fields: []store.Field{
			{ID: "name", Type: "fullname", Label: "Full Name", Party: "client", Required: true, SafeForAutoSign: true},
			{ID: "sig", Type: "signature", Label: "Signature", Party: "client"},
			{ID: "ini", Type: "initials", Label: "Initials", Party: "client"},
		},
	}
	_ = st.PutTemplate(ctx, tmpl)

	pkg, _, err := svc.Draft(ctx, actor, biz, DraftInput{
		Name: "Renewal", TemplateIDs: []string{"t1"}, ClientName: "Zoë Müller-Ngũgĩ",
	})
	if err != nil {
		t.Fatalf("draft: %v", err)
	}
	pkg, err = svc.Send(ctx, actor, biz, pkg.ID)
	if err != nil {
		t.Fatalf("send: %v", err)
	}
	frozenOrig, err := st.GetBlob(ctx, pkg.PDFKey)
	if err != nil {
		t.Fatalf("frozen.pdf missing: %v", err)
	}

	// Mutate live template AFTER Send! Must NOT affect the sent package.
	tmpl.Name = "TAMPERED TEMPLATE"
	tmpl.BodyHTML = "<p>TAMPERED CLAUSE BETA</p>"
	_ = st.PutTemplate(ctx, tmpl)

	// Client signs.
	if err := svc.Consent(ctx, pkg.ShortCode, "", "127.0.0.1", "test"); err != nil {
		t.Fatalf("consent: %v", err)
	}
	if err := svc.FillField(ctx, pkg.ShortCode, "", "name", "Zoë Müller-Ngũgĩ", "127.0.0.1", "test"); err != nil {
		t.Fatalf("fill: %v", err)
	}
	if err := svc.ApplyMark(ctx, pkg.ShortCode, "", "sig", "signature", "draw", testPNGURL(t, 80, 24, false), "127.0.0.1", "test", false); err != nil {
		t.Fatalf("sig: %v", err)
	}
	if err := svc.ApplyMark(ctx, pkg.ShortCode, "", "ini", "initials", "draw", testPNGURL(t, 30, 20, false), "127.0.0.1", "test", false); err != nil {
		t.Fatalf("ini: %v", err)
	}

	// Simulate seal failure (HSM unavailable).
	sig.fail = true
	if _, err := svc.CompleteClient(ctx, pkg.ShortCode, "", "127.0.0.1", "test"); err == nil {
		t.Fatal("expected seal failure when signer fails")
	}
	mid, _ := st.GetPackage(ctx, biz.ID, pkg.ID)
	if mid.Status == store.PkgSigned || mid.SignedPDFKey != "" {
		t.Fatalf("failed seal must NOT mark package signed: status=%s key=%s", mid.Status, mid.SignedPDFKey)
	}
	if mid.ClientCompletedAt == nil {
		t.Fatal("client completion timestamp must be preserved on seal failure")
	}

	// No further edits accepted after client completion!
	if err := svc.FillField(ctx, pkg.ShortCode, "", "name", "Other Name", "127.0.0.1", "test"); err == nil {
		t.Fatal("field edits must be refused after client completion")
	}

	// Retry once signer recovers.
	sig.fail = false
	done, err := svc.CompleteClient(ctx, pkg.ShortCode, "", "127.0.0.1", "test")
	if err != nil {
		t.Fatalf("retry complete failed: %v", err)
	}
	if done.Status != store.PkgSigned || done.SignedPDFKey == "" {
		t.Fatalf("expected signed package after retry, got %s", done.Status)
	}

	// Verify frozen.pdf was never altered.
	frozenAfter, _ := st.GetBlob(ctx, done.PDFKey)
	if !bytes.Equal(frozenOrig.Bytes, frozenAfter.Bytes) {
		t.Fatal("frozen.pdf was altered during sealing")
	}

	// Verify signed.pdf contains original snapshot text and NOT tampered text.
	signedBlob, err := st.GetBlob(ctx, done.SignedPDFKey)
	if err != nil {
		t.Fatalf("signed.pdf missing: %v", err)
	}
	txt := pdfText(t, signedBlob.Bytes)
	if !strings.Contains(txt, "Original Clause Alpha") || !strings.Contains(txt, "Zoë Müller-Ngũgĩ") {
		t.Fatalf("signed PDF missing original snapshot text or Unicode name")
	}
	if strings.Contains(txt, "TAMPERED") {
		t.Fatal("signed PDF leaked post-send template mutation")
	}
}

func TestMissingMarkImageFailsSealCleanly(t *testing.T) {
	ctx := t.Context()
	st, svc, _, u, actor, biz := setupPkgEnv(t)

	tmpl := store.Template{
		ID: "t1", BusinessID: biz.ID, Name: "NDA", Kind: "html", BodyHTML: "<p>Secret terms.</p>",
		ViewableByTitles: []string{"HR Manager"}, SigningTitles: []string{"HR Manager"}, AutoSign: false, ExpiryDays: 10,
		Fields: []store.Field{
			{ID: "sig", Type: "signature", Label: "Signature", Party: "client"},
		},
	}
	_ = st.PutTemplate(ctx, tmpl)
	pkg, _, _ := svc.Draft(ctx, actor, biz, DraftInput{Name: "NDA", TemplateIDs: []string{"t1"}, ClientName: "Client"})
	pkg, _ = svc.Send(ctx, actor, biz, pkg.ID)
	_ = svc.Consent(ctx, pkg.ShortCode, "", "127.0.0.1", "test")
	_ = svc.ApplyMark(ctx, pkg.ShortCode, "", "sig", "signature", "draw", testPNGURL(t, 60, 20, false), "127.0.0.1", "test", false)
	pkg, err := svc.CompleteClient(ctx, pkg.ShortCode, "", "127.0.0.1", "test")
	if err != nil || pkg.Status != store.PkgPendingReview {
		t.Fatalf("expected pending_review, got %s err=%v", pkg.Status, err)
	}

	// Delete the mark image blob to simulate a missing mark image at seal time.
	_ = st.DeleteBlob(ctx, pkg.Marks[0].ImageKey)
	if _, err := svc.Countersign(ctx, actor, u, pkg.ID); err == nil {
		t.Fatal("expected countersign seal to fail when mark image blob is missing")
	}
	after, _ := st.GetPackage(ctx, biz.ID, pkg.ID)
	if after.Status == store.PkgSigned {
		t.Fatal("package must not be marked signed when mark image is missing")
	}

	// Restore mark blob and retry Countersign -> must succeed!
	_ = st.PutBlob(ctx, store.Blob{Key: pkg.Marks[0].ImageKey, ContentType: "image/png", Bytes: testPNGBytes(t, 60, 20)})
	done, err := svc.Countersign(ctx, actor, u, pkg.ID)
	if err != nil || done.Status != store.PkgSigned {
		t.Fatalf("retry countersign failed: %v status=%s", err, done.Status)
	}
}

func TestPerFieldCompletionAndRemarkReplacement(t *testing.T) {
	ctx := t.Context()
	st, svc, _, _, actor, biz := setupPkgEnv(t)

	tmpl := store.Template{
		ID: "t1", BusinessID: biz.ID, Name: "Two Sigs", Kind: "html", BodyHTML: "<p>Sign both.</p>",
		ViewableByTitles: []string{"HR Manager"}, ExpiryDays: 10,
		Fields: []store.Field{
			{ID: "idnum", Type: "idpassport", Label: "ID Number", Party: "client", Required: true},
			{ID: "sig1", Type: "signature", Label: "First Signature", Party: "client"},
			{ID: "sig2", Type: "signature", Label: "Second Signature", Party: "client"},
		},
	}
	_ = st.PutTemplate(ctx, tmpl)
	pkg, _, _ := svc.Draft(ctx, actor, biz, DraftInput{Name: "Two Sigs", TemplateIDs: []string{"t1"}, ClientName: "Sipho"})
	pkg, _ = svc.Send(ctx, actor, biz, pkg.ID)
	_ = svc.Consent(ctx, pkg.ShortCode, "", "127.0.0.1", "test")

	// Apply sig1 TWICE -> must replace, NOT count as 2 signatures!
	_ = svc.ApplyMark(ctx, pkg.ShortCode, "", "sig1", "signature", "draw", testPNGURL(t, 60, 20, false), "127.0.0.1", "test", false)
	_ = svc.ApplyMark(ctx, pkg.ShortCode, "", "sig1", "signature", "draw", testPNGURL(t, 60, 20, false), "127.0.0.1", "test", false)

	cur, _ := st.GetPackage(ctx, biz.ID, pkg.ID)
	if len(cur.Marks) != 1 {
		t.Fatalf("re-marking sig1 must replace old mark, got %d marks", len(cur.Marks))
	}

	// Completion must fail because sig2 is missing (per-field check, not count).
	if _, err := svc.CompleteClient(ctx, pkg.ShortCode, "", "127.0.0.1", "test"); err == nil {
		t.Fatal("expected completion to fail while sig2 is missing")
	}

	// Apply sig2, still missing required field idnum -> must fail!
	_ = svc.ApplyMark(ctx, pkg.ShortCode, "", "sig2", "signature", "draw", testPNGURL(t, 60, 20, false), "127.0.0.1", "test", false)
	if _, err := svc.CompleteClient(ctx, pkg.ShortCode, "", "127.0.0.1", "test"); err == nil {
		t.Fatal("expected completion to fail while required idnum field is empty")
	}

	// Fill idnum -> completion succeeds!
	_ = svc.FillField(ctx, pkg.ShortCode, "", "idnum", "8502035001089", "127.0.0.1", "test")
	done, err := svc.CompleteClient(ctx, pkg.ShortCode, "", "127.0.0.1", "test")
	if err != nil || done.Status != store.PkgSigned {
		t.Fatalf("expected signed, got %s err=%v", done.Status, err)
	}
}

func TestLegacySentPackageWithoutSnapshotDoesNotGuess(t *testing.T) {
	ctx := t.Context()
	st, svc, _, _, _, biz := setupPkgEnv(t)

	_ = st.PutBlob(ctx, store.Blob{Key: "packages/b1/old1/frozen.pdf", ContentType: "application/pdf", Bytes: []byte("%PDF-1.4 legacy")})
	_ = st.PutPackage(ctx, store.Package{
		ID: "old1", BusinessID: biz.ID, Name: "Old Pkg", TemplateIDs: []string{"t1"},
		Status: store.PkgSent, ShortCode: "LEGACYCODE12", PDFKey: "packages/b1/old1/frozen.pdf",
		ExpiresAt: time.Now().UTC().Add(24 * time.Hour),
	})

	if _, _, err := svc.PublicOpen(ctx, "LEGACYCODE12", "", "127.0.0.1", "test"); err == nil {
		t.Fatal("expected clear error when opening legacy package with no snapshot")
	}
	pdfBytes, err := svc.PublicDocumentPDF(ctx, "LEGACYCODE12", "", "127.0.0.1", "test")
	if err != nil || !bytes.HasPrefix(pdfBytes, []byte("%PDF-1.4")) {
		t.Fatalf("expected document.pdf to return stored frozen.pdf for legacy package: err=%v", err)
	}
}
