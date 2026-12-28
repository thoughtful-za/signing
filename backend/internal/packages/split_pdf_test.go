package packages

import (
	"archive/zip"
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/thoughtful-za/signing/internal/audit"
	"github.com/thoughtful-za/signing/internal/business"
	"github.com/thoughtful-za/signing/internal/notify"
	"github.com/thoughtful-za/signing/internal/signing"
	"github.com/thoughtful-za/signing/internal/store"
)

// faultBlobStore wraps *store.Memory to fail a specific PutBlob matching a
// key substring on the Nth occurrence, letting us test mid-way storage failure.
type faultBlobStore struct {
	*store.Memory
	mu          sync.Mutex
	failSubstr  string
	failOnMatch int
	matches     int
	enabled     bool
}

func (f *faultBlobStore) PutBlob(ctx context.Context, b store.Blob) error {
	f.mu.Lock()
	shouldFail := false
	if f.enabled && f.failSubstr != "" && strings.Contains(b.Key, f.failSubstr) {
		f.matches++
		if f.matches == f.failOnMatch {
			shouldFail = true
		}
	}
	f.mu.Unlock()
	if shouldFail {
		return errors.New("simulated S3 PutBlob failure mid-way")
	}
	return f.Memory.PutBlob(ctx, b)
}

func applyAllInitials(t *testing.T, ctx context.Context, svc *Service, code, firstFieldID string) {
	t.Helper()
	if err := svc.ApplyMark(ctx, code, "", firstFieldID, store.FieldInitials, "draw", testPNGURL(t, 80, 30, false), "127.0.0.1", "test", false); err != nil {
		t.Fatalf("apply first initials %s: %v", firstFieldID, err)
	}
	if err := svc.ApplyAll(ctx, code, "", store.FieldInitials, "draw", testPNGURL(t, 80, 30, false), "127.0.0.1", "test"); err != nil {
		t.Fatalf("apply all initials: %v", err)
	}
}

func makeDocTemplate(id, bizID, name, body string, companySign bool, autoSign bool, fields []store.Field) store.Template {
	var titles []string
	if companySign {
		titles = []string{"HR Manager"}
	}
	return store.Template{
		ID:                       id,
		BusinessID:               bizID,
		Name:                     name,
		Kind:                     "html",
		HeaderHTML:               "<p>" + name + "</p>",
		BodyHTML:                 body,
		FooterHTML:               "<p>Confidential</p>",
		Fields:                   append(append([]store.Field(nil), fields...), store.Field{ID: "ini_" + id, Type: store.FieldInitials, Label: "Initials", Party: "client", Required: true, SafeForAutoSign: true}),
		SigningTitles:            titles,
		AutoSign:                 autoSign,
		RequireInitialsEveryPage: true,
		InitialsCorner:           "bottom-right",
		ExpiryDays:               30,
	}
}

func TestSplitPDF_SingleAgreementUnchanged(t *testing.T) {
	ctx := t.Context()
	st, svc, _, _, actor, biz := setupPkgEnv(t)

	t1 := makeDocTemplate("t1", biz.ID, "Single Contract",
		"<p>Client {{c_name}} agrees to terms.</p><p>{{c_sig}}</p>",
		true, true,
		[]store.Field{
			{ID: "c_name", Type: "text", Label: "Client Name", Party: "client", Required: true, SafeForAutoSign: true},
			{ID: "c_sig", Type: store.FieldSignature, Label: "Client Signature", Party: "client", Required: true, SafeForAutoSign: true},
		},
	)
	_ = st.PutTemplate(ctx, t1)

	pkg, _, err := svc.Draft(ctx, actor, biz, DraftInput{
		Name:        "Single Pkg",
		TemplateIDs: []string{"t1"},
		ClientName:  "Sipho Dlamini",
		ClientEmail: "sipho@example.co.za",
	})
	if err != nil {
		t.Fatalf("draft: %v", err)
	}
	pkg, err = svc.Send(ctx, actor, biz, pkg.ID)
	if err != nil {
		t.Fatalf("send: %v", err)
	}
	snap, err := svc.LoadSnapshot(ctx, pkg)
	if err != nil {
		t.Fatalf("load snapshot: %v", err)
	}
	if snap.SeparateDocumentPDFs {
		t.Fatal("single-agreement package must NOT set SeparateDocumentPDFs")
	}
	if len(pkg.DocumentPDFs) != 0 {
		t.Fatalf("single-agreement package must have empty DocumentPDFs, got %d", len(pkg.DocumentPDFs))
	}

	_ = svc.Consent(ctx, pkg.ShortCode, "", "127.0.0.1", "test")
	_ = svc.FillField(ctx, pkg.ShortCode, "", "c_name", "Sipho Dlamini", "127.0.0.1", "test")
	_ = svc.ApplyMark(ctx, pkg.ShortCode, "", "c_sig", store.FieldSignature, "draw", testPNGURL(t, 80, 24, false), "127.0.0.1", "test", false)
	applyAllInitials(t, ctx, svc, pkg.ShortCode, "ini_t1")
	signed, err := svc.CompleteClient(ctx, pkg.ShortCode, "", "127.0.0.1", "test")
	if err != nil {
		t.Fatalf("complete: %v", err)
	}
	if signed.Status != store.PkgSigned || signed.SignedPDFKey == "" || len(signed.DocumentPDFs) != 0 {
		t.Fatalf("unexpected single-agreement signed state: status=%s key=%s docs=%d", signed.Status, signed.SignedPDFKey, len(signed.DocumentPDFs))
	}
	blob, err := st.GetBlob(ctx, signed.SignedPDFKey)
	if err != nil {
		t.Fatalf("get signed blob: %v", err)
	}
	txt := pdfText(t, blob.Bytes)
	if !strings.Contains(txt, "SHA-256 fingerprint of document as sent (frozen.pdf)") {
		t.Fatalf("single-agreement signing record should keep exact original label:\n%s", txt)
	}
}

func TestSplitPDF_TwoAgreementsAutoSign_CompanyOnlyWherePresent(t *testing.T) {
	ctx := t.Context()
	st, svc, _, _, actor, biz := setupPkgEnv(t)

	// Agreement 1: has company auto-sign.
	t1 := makeDocTemplate("t1", biz.ID, "Employment Agreement",
		"<p>Employment terms for {{emp_name}}.</p><p>Client: {{sig_1}}</p><p>Company: {{comp_sig_1}}</p>",
		true, true,
		[]store.Field{
			{ID: "emp_name", Type: "text", Label: "Employee Name", Party: "client", Required: true, SafeForAutoSign: true},
			{ID: "sig_1", Type: store.FieldSignature, Label: "Employee Signature", Party: "client", Required: true, SafeForAutoSign: true},
			{ID: "comp_sig_1", Type: store.FieldSignature, Label: "Company Signature", Party: "company", SafeForAutoSign: true},
		},
	)
	// Agreement 2: client-only acknowledgement (no business signing titles or fields).
	t2 := makeDocTemplate("t2", biz.ID, "Device Policy Acknowledgement",
		"<p>Device policy acknowledged by {{emp_name}}.</p><p>{{sig_2}}</p>",
		false, true,
		[]store.Field{
			{ID: "sig_2", Type: store.FieldSignature, Label: "Acknowledgement Signature", Party: "client", Required: true, SafeForAutoSign: true},
		},
	)
	_ = st.PutTemplate(ctx, t1)
	_ = st.PutTemplate(ctx, t2)

	pkg, _, err := svc.Draft(ctx, actor, biz, DraftInput{
		Name:        "Onboarding Pack",
		TemplateIDs: []string{"t1", "t2"},
		ClientName:  "Naledi Khumalo",
		ClientEmail: "naledi@example.co.za",
	})
	if err != nil {
		t.Fatalf("draft: %v", err)
	}
	pkg, err = svc.Send(ctx, actor, biz, pkg.ID)
	if err != nil {
		t.Fatalf("send: %v", err)
	}
	if len(pkg.DocumentPDFs) != 2 {
		t.Fatalf("expected 2 DocumentPDFs on send, got %d", len(pkg.DocumentPDFs))
	}
	if pkg.DocumentPDFs[0].PDFHash == "" || pkg.DocumentPDFs[1].PDFHash == "" || pkg.DocumentPDFs[0].PDFHash == pkg.DocumentPDFs[1].PDFHash {
		t.Fatalf("expected distinct sent PDF hashes: %+v", pkg.DocumentPDFs)
	}

	_ = svc.Consent(ctx, pkg.ShortCode, "", "127.0.0.1", "test")
	_ = svc.FillField(ctx, pkg.ShortCode, "", "emp_name", "Naledi Khumalo", "127.0.0.1", "test")
	_ = svc.ApplyMark(ctx, pkg.ShortCode, "", "sig_1", store.FieldSignature, "draw", testPNGURL(t, 80, 24, false), "127.0.0.1", "test", false)
	_ = svc.ApplyMark(ctx, pkg.ShortCode, "", "sig_2", store.FieldSignature, "draw", testPNGURL(t, 80, 24, false), "127.0.0.1", "test", false)
	applyAllInitials(t, ctx, svc, pkg.ShortCode, "ini_t1")

	signed, err := svc.CompleteClient(ctx, pkg.ShortCode, "", "127.0.0.1", "test")
	if err != nil {
		t.Fatalf("complete: %v", err)
	}
	if signed.Status != store.PkgSigned {
		t.Fatalf("expected signed, got %s", signed.Status)
	}
	if len(signed.DocumentPDFs) != 2 {
		t.Fatalf("expected 2 signed DocumentPDFs, got %d", len(signed.DocumentPDFs))
	}

	// Verify each agreement PDF independently.
	doc1Bytes, kind1, fname1, err := svc.DocumentPDFForPackage(ctx, signed, 0, false)
	if err != nil || kind1 != PDFKindSigned || fname1 != "Employment-Agreement-signed.pdf" {
		t.Fatalf("doc1 fetch: err=%v kind=%s fname=%s", err, kind1, fname1)
	}
	doc2Bytes, kind2, fname2, err := svc.DocumentPDFForPackage(ctx, signed, 1, false)
	if err != nil || kind2 != PDFKindSigned || fname2 != "Device-Policy-Acknowledgement-signed.pdf" {
		t.Fatalf("doc2 fetch: err=%v kind=%s fname=%s", err, kind2, fname2)
	}

	// Verify stored SignedHash matches exact PDF bytes.
	if got := fmt.Sprintf("%x", signing.Digest(doc1Bytes)); got != signed.DocumentPDFs[0].SignedHash {
		t.Fatalf("doc1 signed hash mismatch: %s vs %s", got, signed.DocumentPDFs[0].SignedHash)
	}
	if got := fmt.Sprintf("%x", signing.Digest(doc2Bytes)); got != signed.DocumentPDFs[1].SignedHash {
		t.Fatalf("doc2 signed hash mismatch: %s vs %s", got, signed.DocumentPDFs[1].SignedHash)
	}

	txt1 := pdfText(t, doc1Bytes)
	txt2 := pdfText(t, doc2Bytes)

	// Doc 1 has its own content, Page 1 of 2, business signature, and Signing Record naming agreement, package, signers.
	for _, want := range []string{"Employment Agreement", "Page 1 of 2", "Agreement 1 of 2", "Onboarding Pack", "Naledi Khumalo", "Thandi Mokoena", signed.DocumentPDFs[0].PDFHash} {
		if !strings.Contains(txt1, want) {
			t.Fatalf("doc1 PDF missing %q:\n%s", want, txt1)
		}
	}
	if strings.Contains(txt1, "Device policy acknowledged") {
		t.Fatalf("doc1 PDF must not contain doc2 body:\n%s", txt1)
	}

	// Doc 2 has its own content, Page 1 of 2, NO business signature block, and its own Signing Record.
	for _, want := range []string{"Device Policy Acknowledgement", "Page 1 of 2", "Agreement 2 of 2", "Onboarding Pack", "Naledi Khumalo", signed.DocumentPDFs[1].PDFHash} {
		if !strings.Contains(txt2, want) {
			t.Fatalf("doc2 PDF missing %q:\n%s", want, txt2)
		}
	}
	if strings.Contains(txt2, "Employment terms for") {
		t.Fatalf("doc2 PDF must not contain doc1 body:\n%s", txt2)
	}
	if strings.Contains(txt2, "Company countersignature") {
		t.Fatalf("doc2 PDF should not have business countersignature block:\n%s", txt2)
	}

	if os.Getenv("DUMP_SPLIT_SAMPLES") == "1" {
		dir := "/workspace/signing-split-pdf-notes/samples"
		_ = os.MkdirAll(dir, 0o755)
		_ = os.WriteFile(filepath.Join(dir, "2doc-1-employment-signed.pdf"), doc1Bytes, 0o644)
		_ = os.WriteFile(filepath.Join(dir, "2doc-2-device-policy-signed.pdf"), doc2Bytes, 0o644)
	}
}

func TestSplitPDF_FourAgreementsManualCountersign_SameTemplateTwice_LongName_WaitingAndZip(t *testing.T) {
	ctx := t.Context()
	st, svc, _, u, actor, biz := setupPkgEnv(t)

	nda := makeDocTemplate("t_nda", biz.ID, "Mutual Non-Disclosure Agreement",
		"<p>NDA confidentiality terms for {{client_co}}.</p><p>{{sig_nda}}</p>",
		true, false,
		[]store.Field{
			{ID: "client_co", Type: "text", Label: "Client Company", Party: "client", Required: true},
			{ID: "sig_nda", Type: store.FieldSignature, Label: "NDA Signature", Party: "client", Required: true},
		},
	)
	longName := "Master Commercial Supply Maintenance Support and Service Level Framework Agreement for Southern African Enterprise Customers 2026 Edition"
	longTmpl := makeDocTemplate("t_long", biz.ID, longName,
		"<p>Long agreement clauses for {{client_co}}.</p><p>{{sig_long}}</p>",
		true, false,
		[]store.Field{
			{ID: "client_co", Type: "text", Label: "Client Company", Party: "client", Required: true},
			{ID: "sig_long", Type: store.FieldSignature, Label: "Master Signature", Party: "client", Required: true},
		},
	)
	schedule := makeDocTemplate("t_sched", biz.ID, "Schedule A: Pricing & SLA",
		"<p>Pricing schedule for {{client_co}}.</p><p>{{sig_sched}}</p>",
		true, false,
		[]store.Field{
			{ID: "sig_sched", Type: store.FieldSignature, Label: "Schedule Signature", Party: "client", Required: true},
		},
	)
	_ = st.PutTemplate(ctx, nda)
	_ = st.PutTemplate(ctx, longTmpl)
	_ = st.PutTemplate(ctx, schedule)

	// 4 agreements, with t_nda included TWICE and longName included once.
	pkg, _, err := svc.Draft(ctx, actor, biz, DraftInput{
		Name:        "Enterprise 4-Agreement Pack",
		TemplateIDs: []string{"t_nda", "t_nda", "t_long", "t_sched"},
		ClientName:  "Pieter van der Merwe",
		ClientEmail: "pieter@example.co.za",
	})
	if err != nil {
		t.Fatalf("draft: %v", err)
	}
	pkg, err = svc.Send(ctx, actor, biz, pkg.ID)
	if err != nil {
		t.Fatalf("send: %v", err)
	}
	if len(pkg.DocumentPDFs) != 4 {
		t.Fatalf("expected 4 DocumentPDFs, got %d", len(pkg.DocumentPDFs))
	}

	_ = svc.Consent(ctx, pkg.ShortCode, "", "127.0.0.1", "test")
	_ = svc.FillField(ctx, pkg.ShortCode, "", "client_co", "Karoo Robotics (Pty) Ltd", "127.0.0.1", "test")
	for _, fid := range []string{"sig_nda", "sig_long", "sig_sched"} {
		_ = svc.ApplyMark(ctx, pkg.ShortCode, "", fid, store.FieldSignature, "draw", testPNGURL(t, 80, 24, false), "127.0.0.1", "test", false)
	}
	applyAllInitials(t, ctx, svc, pkg.ShortCode, "ini_t_nda")

	waitingPkg, err := svc.CompleteClient(ctx, pkg.ShortCode, "", "127.0.0.1", "test")
	if err != nil {
		t.Fatalf("complete: %v", err)
	}
	if waitingPkg.Status != store.PkgPendingReview {
		t.Fatalf("expected pending_review, got %s", waitingPkg.Status)
	}

	// Waiting copy per agreement: check agreement 3 (long name).
	wBytes, wKind, wFname, err := svc.DocumentPDFForPackage(ctx, waitingPkg, 2, false)
	if err != nil || wKind != PDFKindWaiting {
		t.Fatalf("waiting doc3: err=%v kind=%s", err, wKind)
	}
	if len(wFname) > 120 {
		t.Fatalf("long filename was not capped: len=%d (%s)", len(wFname), wFname)
	}
	wTxt := pdfText(t, wBytes)
	if !strings.Contains(wTxt, "NOT THE FINAL DOCUMENT") || !strings.Contains(wTxt, "Karoo Robotics") {
		t.Fatalf("waiting copy missing expected text:\n%s", wTxt)
	}
	if os.Getenv("DUMP_SPLIT_SAMPLES") == "1" {
		dir := "/workspace/signing-split-pdf-notes/samples"
		_ = os.MkdirAll(dir, 0o755)
		_ = os.WriteFile(filepath.Join(dir, "4doc-3-long-waiting.pdf"), wBytes, 0o644)
	}

	// Manual countersign -> seals all 4 PDFs atomically.
	signed, err := svc.Countersign(ctx, actor, u, waitingPkg.ID)
	if err != nil {
		t.Fatalf("countersign: %v", err)
	}
	if signed.Status != store.PkgSigned {
		t.Fatalf("expected signed, got %s", signed.Status)
	}
	for i, dp := range signed.DocumentPDFs {
		if dp.SignedPDFKey == "" || dp.SignedHash == "" {
			t.Fatalf("doc %d missing signed key/hash: %+v", i, dp)
		}
	}

	// ZIP download must contain 4 distinct, uniquely named PDFs (NDA-1 and NDA-2 disambiguated!).
	zipBytes, zKind, _, err := svc.BuildDocumentsZip(ctx, signed, false)
	if err != nil || zKind != PDFKindSigned {
		t.Fatalf("zip: err=%v kind=%s", err, zKind)
	}
	zr, err := zip.NewReader(bytes.NewReader(zipBytes), int64(len(zipBytes)))
	if err != nil {
		t.Fatalf("open zip: %v", err)
	}
	if len(zr.File) != 4 {
		t.Fatalf("expected 4 files in zip, got %d", len(zr.File))
	}
	seenNames := map[string]bool{}
	for _, f := range zr.File {
		if seenNames[f.Name] {
			t.Fatalf("duplicate filename in zip: %s", f.Name)
		}
		seenNames[f.Name] = true
		if !strings.HasSuffix(f.Name, "-signed.pdf") {
			t.Fatalf("unexpected zip entry name: %s", f.Name)
		}
	}
	if !seenNames["Mutual-Non-Disclosure-Agreement-1-signed.pdf"] || !seenNames["Mutual-Non-Disclosure-Agreement-2-signed.pdf"] {
		t.Fatalf("expected disambiguated NDA names in zip, got %v", seenNames)
	}
	if os.Getenv("DUMP_SPLIT_SAMPLES") == "1" {
		dir := "/workspace/signing-split-pdf-notes/samples"
		_ = os.MkdirAll(dir, 0o755)
		d3, _, _, _ := svc.DocumentPDFForPackage(ctx, signed, 2, false)
		_ = os.WriteFile(filepath.Join(dir, "4doc-3-long-signed.pdf"), d3, 0o644)
	}
}

func TestSplitPDF_StorageFailureMidWayAndRetry(t *testing.T) {
	ctx := t.Context()
	mem := store.NewMemory()
	fst := &faultBlobStore{Memory: mem, failSubstr: "signed-doc-", failOnMatch: 2, enabled: true}
	aud := &audit.Logger{Store: fst}
	bizSvc := &business.Service{Store: fst, Notify: notify.NewMemory(), Origin: "https://signing.co.za"}
	ls, _ := signing.NewLocalSigner()
	svc := &Service{Store: fst, Audit: aud, Business: bizSvc, Signer: ls, Origin: "https://signing.co.za"}

	u := store.User{ID: "u1", FullName: "Thandi Mokoena", Email: "thandi@example.co.za", TOTPEnabled: true}
	_ = fst.PutUser(ctx, u)
	biz := store.Business{ID: "b1", Name: "AM.CO.ZA (Pty) Ltd", DefaultExpiryDays: 30}
	_ = fst.PutBusiness(ctx, biz)
	actor := store.Member{BusinessID: "b1", UserID: "u1", Name: "Thandi Mokoena", Title: "HR Manager", Role: store.RoleAdmin, Status: store.MemberActive, SpecimenEnabled: true}
	_ = fst.PutMember(ctx, actor)
	_ = fst.PutBlob(ctx, store.Blob{Key: "spec/sig.png", ContentType: "image/png", Bytes: testPNGBytes(t, 80, 24)})
	_ = fst.PutBlob(ctx, store.Blob{Key: "spec/ini.png", ContentType: "image/png", Bytes: testPNGBytes(t, 30, 20)})
	_ = fst.PutSpecimen(ctx, store.Specimen{BusinessID: "b1", UserID: "u1", Enabled: true, ActiveVersion: 1, SignatureKey: "spec/sig.png", InitialsKey: "spec/ini.png"})
	_ = fst.PutSpecimenVersion(ctx, store.SpecimenVersion{BusinessID: "b1", UserID: "u1", Version: 1, SignatureKey: "spec/sig.png", InitialsKey: "spec/ini.png"})

	for i := 1; i <= 4; i++ {
		tid := fmt.Sprintf("t%d", i)
		_ = fst.PutTemplate(ctx, makeDocTemplate(tid, biz.ID, fmt.Sprintf("Agreement %d", i),
			fmt.Sprintf("<p>Body %d</p><p>{{sig_%d}}</p>", i, i), true, true,
			[]store.Field{{ID: fmt.Sprintf("sig_%d", i), Type: store.FieldSignature, Label: "Sig", Party: "client", Required: true, SafeForAutoSign: true}},
		))
	}

	pkg, _, _ := svc.Draft(ctx, actor, biz, DraftInput{
		Name: "Retry Pack", TemplateIDs: []string{"t1", "t2", "t3", "t4"},
		ClientName: "Zanele Zulu", ClientEmail: "zanele@example.co.za",
	})
	pkg, err := svc.Send(ctx, actor, biz, pkg.ID)
	if err != nil {
		t.Fatalf("send: %v", err)
	}
	_ = svc.Consent(ctx, pkg.ShortCode, "", "127.0.0.1", "test")
	for i := 1; i <= 4; i++ {
		_ = svc.ApplyMark(ctx, pkg.ShortCode, "", fmt.Sprintf("sig_%d", i), store.FieldSignature, "draw", testPNGURL(t, 80, 24, false), "127.0.0.1", "test", false)
	}
	applyAllInitials(t, ctx, svc, pkg.ShortCode, "ini_t1")

	// First completion fails mid-way on 2nd signed-doc PutBlob.
	if _, err := svc.CompleteClient(ctx, pkg.ShortCode, "", "127.0.0.1", "test"); err == nil {
		t.Fatal("expected storage failure on first completion")
	}
	cur, _ := fst.GetPackage(ctx, biz.ID, pkg.ID)
	if cur.Status == store.PkgSigned {
		t.Fatal("package must NOT be marked signed when storage failed mid-way")
	}
	for i, dp := range cur.DocumentPDFs {
		if dp.SignedPDFKey != "" {
			t.Fatalf("doc %d must not have SignedPDFKey after failed seal: %+v", i, dp)
		}
	}

	// Clear fault and retry -> must succeed atomically with all 4 PDFs!
	fst.mu.Lock()
	fst.enabled = false
	fst.mu.Unlock()

	signed, err := svc.CompleteClient(ctx, pkg.ShortCode, "", "127.0.0.1", "test")
	if err != nil {
		t.Fatalf("retry completion failed: %v", err)
	}
	if signed.Status != store.PkgSigned || len(signed.DocumentPDFs) != 4 {
		t.Fatalf("unexpected state after retry: status=%s docs=%d", signed.Status, len(signed.DocumentPDFs))
	}
	for i, dp := range signed.DocumentPDFs {
		b, err := fst.GetBlob(ctx, dp.SignedPDFKey)
		if err != nil {
			t.Fatalf("doc %d signed blob missing: %v", i, err)
		}
		if got := fmt.Sprintf("%x", signing.Digest(b.Bytes)); got != dp.SignedHash {
			t.Fatalf("doc %d hash mismatch after retry", i)
		}
	}
}

func TestSplitPDF_ConcurrentSubmissions(t *testing.T) {
	ctx := t.Context()
	st, svc, _, _, actor, biz := setupPkgEnv(t)

	for i := 1; i <= 2; i++ {
		tid := fmt.Sprintf("tc%d", i)
		_ = st.PutTemplate(ctx, makeDocTemplate(tid, biz.ID, fmt.Sprintf("Concurrent Doc %d", i),
			fmt.Sprintf("<p>Body %d</p><p>{{csig_%d}}</p>", i, i), true, true,
			[]store.Field{{ID: fmt.Sprintf("csig_%d", i), Type: store.FieldSignature, Label: "Sig", Party: "client", Required: true, SafeForAutoSign: true}},
		))
	}
	pkg, _, _ := svc.Draft(ctx, actor, biz, DraftInput{
		Name: "Race Pack", TemplateIDs: []string{"tc1", "tc2"},
		ClientName: "Kabelo Molefe", ClientEmail: "kabelo@example.co.za",
	})
	pkg, _ = svc.Send(ctx, actor, biz, pkg.ID)
	_ = svc.Consent(ctx, pkg.ShortCode, "", "127.0.0.1", "test")
	_ = svc.ApplyMark(ctx, pkg.ShortCode, "", "csig_1", store.FieldSignature, "draw", testPNGURL(t, 80, 24, false), "127.0.0.1", "test", false)
	_ = svc.ApplyMark(ctx, pkg.ShortCode, "", "csig_2", store.FieldSignature, "draw", testPNGURL(t, 80, 24, false), "127.0.0.1", "test", false)
	applyAllInitials(t, ctx, svc, pkg.ShortCode, "ini_tc1")

	var wg sync.WaitGroup
	var succeeded atomic.Int32
	results := make([]store.Package, 2)
	errs := make([]error, 2)
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			res, err := svc.CompleteClient(ctx, pkg.ShortCode, "", "127.0.0.1", "test")
			results[idx] = res
			errs[idx] = err
			if err == nil {
				succeeded.Add(1)
			}
		}(i)
	}
	wg.Wait()
	if succeeded.Load() < 1 {
		t.Fatalf("at least one concurrent submission must succeed: errs=%v", errs)
	}
	finalPkg, _ := st.GetPackage(ctx, biz.ID, pkg.ID)
	if finalPkg.Status != store.PkgSigned || len(finalPkg.DocumentPDFs) != 2 {
		t.Fatalf("unexpected final state: status=%s docs=%d", finalPkg.Status, len(finalPkg.DocumentPDFs))
	}
	// Both stored keys must belong to the same winning attempt and exist with matching hashes.
	for i, dp := range finalPkg.DocumentPDFs {
		b, err := st.GetBlob(ctx, dp.SignedPDFKey)
		if err != nil {
			t.Fatalf("doc %d missing: %v", i, err)
		}
		if got := fmt.Sprintf("%x", signing.Digest(b.Bytes)); got != dp.SignedHash {
			t.Fatalf("doc %d hash mismatch", i)
		}
	}
}

func TestSplitPDF_LegacySnapshotKeepsCombinedPDF(t *testing.T) {
	ctx := t.Context()
	st, svc, _, _, actor, biz := setupPkgEnv(t)

	for i := 1; i <= 2; i++ {
		tid := fmt.Sprintf("tl%d", i)
		_ = st.PutTemplate(ctx, makeDocTemplate(tid, biz.ID, fmt.Sprintf("Legacy Doc %d", i),
			fmt.Sprintf("<p>Legacy %d</p><p>{{lsig_%d}}</p>", i, i), true, true,
			[]store.Field{{ID: fmt.Sprintf("lsig_%d", i), Type: store.FieldSignature, Label: "Sig", Party: "client", Required: true, SafeForAutoSign: true}},
		))
	}
	pkg, _, _ := svc.Draft(ctx, actor, biz, DraftInput{
		Name: "Legacy Pack", TemplateIDs: []string{"tl1", "tl2"},
		ClientName: "Old Client", ClientEmail: "old@example.co.za",
	})
	pkg, _ = svc.Send(ctx, actor, biz, pkg.ID)

	// Simulate a package sent BEFORE this release: SeparateDocumentPDFs=false and DocumentPDFs=nil.
	snapBlob, _ := st.GetBlob(ctx, pkg.SnapshotKey)
	legacySnapBytes := bytes.ReplaceAll(snapBlob.Bytes, []byte(`"separateDocumentPdfs":true`), []byte(`"separateDocumentPdfs":false`))
	_ = st.PutBlob(ctx, store.Blob{Key: pkg.SnapshotKey, ContentType: "application/json", Bytes: legacySnapBytes})
	pkg.DocumentPDFs = nil
	_ = st.PutPackage(ctx, pkg)

	_ = svc.Consent(ctx, pkg.ShortCode, "", "127.0.0.1", "test")
	_ = svc.ApplyMark(ctx, pkg.ShortCode, "", "lsig_1", store.FieldSignature, "draw", testPNGURL(t, 80, 24, false), "127.0.0.1", "test", false)
	_ = svc.ApplyMark(ctx, pkg.ShortCode, "", "lsig_2", store.FieldSignature, "draw", testPNGURL(t, 80, 24, false), "127.0.0.1", "test", false)
	applyAllInitials(t, ctx, svc, pkg.ShortCode, "ini_tl1")

	signed, err := svc.CompleteClient(ctx, pkg.ShortCode, "", "127.0.0.1", "test")
	if err != nil {
		t.Fatalf("legacy complete: %v", err)
	}
	if len(signed.DocumentPDFs) != 0 || signed.SignedPDFKey == "" {
		t.Fatalf("legacy multi-agreement package must stay combined: docs=%d key=%s", len(signed.DocumentPDFs), signed.SignedPDFKey)
	}
	if _, _, _, err := svc.DocumentPDFForPackage(ctx, signed, 0, false); !errors.Is(err, ErrCombinedPDFOnly) {
		t.Fatalf("expected ErrCombinedPDFOnly for legacy multi-doc package, got %v", err)
	}
}
