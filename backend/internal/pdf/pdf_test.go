package pdf

import (
	"bytes"
	"encoding/base64"
	"image"
	"image/color"
	"image/png"
	"os/exec"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/thoughtful-za/signing/internal/store"
)

func makePNGBytes(t *testing.T, w, h int, transparent bool) []byte {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	if !transparent {
		ink := color.NRGBA{R: 17, G: 32, B: 52, A: 255}
		for x := 2; x < w-2; x++ {
			y := h / 2
			img.SetNRGBA(x, y, ink)
			if y+1 < h {
				img.SetNRGBA(x, y+1, ink)
			}
		}
		img.SetNRGBA(0, 0, ink)
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatalf("png encode: %v", err)
	}
	return buf.Bytes()
}

func makePNGDataURL(t *testing.T, w, h int, transparent bool) string {
	t.Helper()
	raw := makePNGBytes(t, w, h, transparent)
	return "data:image/png;base64," + base64.StdEncoding.EncodeToString(raw)
}

func extractPDFText(t *testing.T, pdfBytes []byte) string {
	t.Helper()
	cmd := exec.Command("pdftotext", "-", "-")
	cmd.Stdin = bytes.NewReader(pdfBytes)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("pdftotext failed: %v (%s)", err, string(out))
	}
	return string(out)
}

func TestDecodePNGDataURLValidation(t *testing.T) {
	valid := makePNGDataURL(t, 80, 30, false)
	raw, w, h, err := DecodePNGDataURL(valid)
	if err != nil || len(raw) == 0 || w != 80 || h != 30 {
		t.Fatalf("expected valid PNG, got w=%d h=%d err=%v", w, h, err)
	}

	blank := makePNGDataURL(t, 80, 30, true)
	if _, _, _, err := DecodePNGDataURL(blank); err == nil {
		t.Fatal("expected fully transparent PNG to be rejected")
	}

	if _, _, _, err := DecodePNGDataURL("not-a-data-url"); err == nil {
		t.Fatal("expected non-data-URL to be rejected")
	}

	if _, _, _, err := DecodePNGDataURL("data:image/png;base64,aGVsbG8="); err == nil {
		t.Fatal("expected non-PNG bytes to be rejected")
	}

	tooWide := makePNGDataURL(t, 2001, 20, false)
	if _, _, _, err := DecodePNGDataURL(tooWide); err == nil {
		t.Fatal("expected oversized width PNG to be rejected")
	}
}

func TestDecodeStoredImageHandlesLegacyDataURLAndRawPNG(t *testing.T) {
	raw := makePNGBytes(t, 40, 20, false)
	dataURL := []byte("data:image/png;base64," + base64.StdEncoding.EncodeToString(raw))

	b1, fmt1, w1, h1, err := DecodeStoredImage(raw)
	if err != nil || fmt1 != "PNG" || w1 != 40 || h1 != 20 || len(b1) == 0 {
		t.Fatalf("raw PNG decode failed: %v", err)
	}
	b2, fmt2, w2, h2, err := DecodeStoredImage(dataURL)
	if err != nil || fmt2 != "PNG" || w2 != 40 || h2 != 20 || len(b2) == 0 {
		t.Fatalf("legacy data URL decode failed: %v", err)
	}
	if _, _, _, _, err := DecodeStoredImage([]byte("garbage")); err == nil {
		t.Fatal("expected garbage bytes to fail")
	}
}

func TestSanitizeHTMLAllowlist(t *testing.T) {
	dirty := "<h2>Contract</h2><script>alert(1)</script><p onclick=\"evil()\">Hello <strong>World</strong></p><a href=\"javascript:alert(2)\">Bad</a><a href=\"https://signing.co.za\">Good</a><img src=\"https://evil.example/track.png\" /><iframe src=\"https://evil.example\"></iframe><div style=\"background:url(https://evil.example/x)\">Keep text</div>"
	clean := SanitizeHTML(dirty)
	for _, bad := range []string{"<script", "alert(", "onclick", "javascript:", "<img", "<iframe", "style=", "evil.example"} {
		if strings.Contains(clean, bad) {
			t.Fatalf("sanitised HTML still contains %q: %s", bad, clean)
		}
	}
	for _, good := range []string{"<h2>Contract</h2>", "<strong>World</strong>", "href=\"https://signing.co.za\"", "Keep text"} {
		if !strings.Contains(clean, good) {
			t.Fatalf("sanitised HTML dropped safe content %q: %s", good, clean)
		}
	}
}

func TestRenderPackageMultiTemplateUnicodeLongTableAndRecord(t *testing.T) {
	var rows strings.Builder
	rows.WriteString("<table><thead><tr><th>Item</th><th>Description</th><th>Amount (ZAR)</th></tr></thead><tbody>")
	for i := 1; i <= 45; i++ {
		rows.WriteString("<tr><td>Row XX</td><td>Monthly allowance and benefit schedule line item for staff renewal agreement with detailed terms.</td><td>R 1,250.00</td></tr>")
	}
	rows.WriteString("</tbody></table>")

	now := time.Date(2026, 12, 25, 10, 30, 0, 0, time.UTC)
	sigBytes := makePNGBytes(t, 120, 40, false)
	iniBytes := makePNGBytes(t, 40, 24, false)
	compSig := makePNGBytes(t, 120, 40, false)

	body1 := "<h2>Parties</h2><p>This agreement is between <strong>AM.CO.ZA (Pty) Ltd</strong> and <em>{{employee_name}}</em> (ID {{id_num}}).</p><ul><li>Role: Senior Technician</li><li>Branch: Johannesburg</li></ul><blockquote>All terms remain governed by South African labour law.</blockquote><h3>Remuneration Schedule</h3>" + rows.String()

	pdfBytes, agreementPages, err := RenderPackage(PackageRenderInput{
		Title:        "Staff Contract Renewal",
		BusinessName: "AM.CO.ZA (Pty) Ltd",
		ClientName:   "Zoë Müller-Ngũgĩ",
		Documents: []DocumentInput{
			{
				TemplateID:                "t1",
				Title:                     "Schedule A: Employment Renewal",
				HeaderHTML:                "<p>AM.CO.ZA Human Resources - Confidential</p>",
				BodyHTML:                  body1,
				FooterHTML:                "Schedule A - Page X of Y",
				RequireInitialsEveryPage:  true,
				InitialsCorner:            "bottom-right",
				ExcludeFinalSignaturePage: true,
				Fields: []store.Field{
					{ID: "employee_name", Type: "fullname", Label: "Employee Full Name", Party: "client", Required: true},
					{ID: "id_num", Type: "idpassport", Label: "SA ID / Passport", Party: "client", Required: true},
					{ID: "city", Type: "location", Label: "Branch City", Party: "client"},
					{ID: "sig1", Type: "signature", Label: "Employee Signature", Party: "client"},
					{ID: "ini1", Type: "initials", Label: "Employee Initials", Party: "client"},
				},
			},
			{
				TemplateID:                "t2",
				Title:                     "Schedule B: Confidentiality Undertaking",
				HeaderHTML:                "<p>Schedule B - Confidentiality</p>",
				BodyHTML:                  "<p>The employee <strong>Zoë Müller-Ngũgĩ</strong> undertakes to protect company information.</p>",
				FooterHTML:                "Schedule B - Page X of Y",
				RequireInitialsEveryPage:  true,
				InitialsCorner:            "top-right",
				ExcludeFinalSignaturePage: false,
				Fields: []store.Field{
					{ID: "sig2", Type: "signature", Label: "Confidentiality Signature", Party: "client"},
				},
			},
		},
		Values: map[string]store.FieldValue{
			"employee_name": {Value: "Zoë Müller-Ngũgĩ", FilledBy: "client"},
			"id_num":        {Value: "9001015009087", FilledBy: "client"},
			"city":          {Value: "Johannesburg", FilledBy: "client"},
		},
		Marks: map[string]MarkAsset{
			"sig1": {FieldID: "sig1", Kind: "signature", Method: "draw", ImageBytes: sigBytes, AppliedAt: now, SignerName: "Zoë Müller-Ngũgĩ"},
			"ini1": {FieldID: "ini1", Kind: "initials", Method: "draw", ImageBytes: iniBytes, AppliedAt: now, SignerName: "Zoë Müller-Ngũgĩ"},
			"sig2": {FieldID: "sig2", Kind: "signature", Method: "draw", ImageBytes: sigBytes, AppliedAt: now, SignerName: "Zoë Müller-Ngũgĩ"},
		},
		PageInitials: &MarkAsset{FieldID: "ini1", Kind: "initials", Method: "draw", ImageBytes: iniBytes, AppliedAt: now, SignerName: "Zoë Müller-Ngũgĩ"},
		CompanySign: &CompanySignAsset{
			SignerName:      "Thandi Mokoena",
			SignerTitle:     "HR Manager",
			Action:          "countersigned",
			SpecimenVersion: 1,
			SignatureBytes:  compSig,
			InitialsBytes:   iniBytes,
			SignedAt:        now,
		},
		SigningDate: now,
		IncludeRecord: &LastPageInput{
			BusinessName: "AM.CO.ZA (Pty) Ltd",
			PackageName:  "Staff Contract Renewal",
			PackageID:    "pkg-test-1",
			PDFHash:      strings.Repeat("a", 64),
			Events: []store.AuditEvent{
				{Action: "sent", Name: "Thandi Mokoena", State: "sent", CreatedAt: now},
				{Action: "client_completed", Name: "Zoë Müller-Ngũgĩ", State: "pending_review", CreatedAt: now},
				{Action: "countersigned", Name: "Thandi Mokoena", Title: "HR Manager", State: "pending_review", Detail: "specimen v1", CreatedAt: now},
			},
			SignedAt: now,
		},
	})
	if err != nil {
		t.Fatalf("RenderPackage failed: %v", err)
	}
	if agreementPages < 3 {
		t.Fatalf("expected multi-page agreement (>=3 pages), got %d", agreementPages)
	}

	txt := strings.Join(strings.Fields(extractPDFText(t, pdfBytes)), " ")
	for _, want := range []string{
		"Schedule A: Employment Renewal",
		"Schedule B: Confidentiality Undertaking",
		"Zoë Müller-Ngũgĩ",
		"9001015009087",
		"Johannesburg",
		"Thandi Mokoena",
		"Signing.co.za",
		"Signing record",
		"SHA-256 fingerprint of document as sent (frozen.pdf)",
		SigningRecordNotice,
	} {
		if !strings.Contains(txt, want) {
			t.Fatalf("rendered PDF text missing %q", want)
		}
	}
	if strings.Contains(txt, "\u2014") {
		t.Fatal("rendered PDF must not contain em dashes")
	}
	if strings.Contains(txt, "bound to the SHA-256 fingerprint below") {
		t.Fatal("rendered PDF must not contain the old false cover note")
	}
}

func TestRenderPackageFailsClosedOnUnsupportedContentAndMissingImages(t *testing.T) {
	_, _, err := RenderPackage(PackageRenderInput{
		Title: "Bad HTML",
		Documents: []DocumentInput{{
			Title:    "With Image",
			BodyHTML: "<p>See diagram: <img src=\"https://example.com/x.png\" /></p>",
		}},
	})
	if err == nil || !strings.Contains(err.Error(), "picture") {
		t.Fatalf("expected a picture error, got %v", err)
	}

	_, _, err = RenderPackage(PackageRenderInput{
		Title: "Uploaded PDF",
		Documents: []DocumentInput{{
			Title:  "Uploaded",
			Kind:   "pdf",
			PDFKey: "templates/x.pdf",
		}},
	})
	if err == nil {
		t.Fatal("expected error for uploaded PDF template")
	}

	_, _, err = RenderPackage(PackageRenderInput{
		Title: "Missing Initials",
		Documents: []DocumentInput{{
			Title:                    "Doc",
			BodyHTML:                 "<p>Terms</p>",
			RequireInitialsEveryPage: true,
		}},
		IncludeRecord: &LastPageInput{BusinessName: "Biz", PackageName: "Pkg", PackageID: "p1", SignedAt: time.Now().UTC()},
	})
	if err == nil || !strings.Contains(err.Error(), "initials") {
		t.Fatalf("expected missing page initials error, got %v", err)
	}
}

func extractPDFPageTexts(t *testing.T, pdfBytes []byte) []string {
	t.Helper()
	cmd := exec.Command("pdftotext", "-", "-")
	cmd.Stdin = bytes.NewReader(pdfBytes)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("pdftotext failed: %v (%s)", err, string(out))
	}
	rawPages := strings.Split(string(out), "\f")
	var pages []string
	for _, p := range rawPages {
		if strings.TrimSpace(p) != "" {
			pages = append(pages, p)
		}
	}
	return pages
}

func TestInlineMarkMarkersAllThreeStylesClientAndCompany(t *testing.T) {
	now := time.Date(2026, 12, 25, 11, 0, 0, 0, time.UTC)
	sigBytes := makePNGBytes(t, 120, 40, false)
	iniBytes := makePNGBytes(t, 40, 24, false)
	compSig := makePNGBytes(t, 120, 40, false)
	compIni := makePNGBytes(t, 40, 24, false)

	docIn := DocumentInput{
		TemplateID: "t-inline",
		Title:      "Inline Marks Test",
		HeaderHTML: "<h2>AM.CO.ZA (Pty) Ltd</h2><p>Sunnyrock Park, Germiston</p>",
		BodyHTML: "<p>This contract is for {{empName}} only.</p>" +
			"<p>{{empName}}{{idNumber}}{{empEmail}}</p>" +
			"<p>Client initials via braces: {{iniClient}}</p>" +
			"<p>Client signature via brackets: [[sigClient]]</p>" +
			"<p>Company initials via data-field: <span data-field=\"iniComp\"></span></p>" +
			"<p>Company signature via data-field-id: <span data-field-id=\"sigComp\"></span></p>",
		FooterHTML: "<p>AM.CO.ZA HR</p><p>Confidential</p>",
		Fields: []store.Field{
			{ID: "empName", Type: "fullname", Label: "Employee Name", Party: "client"},
			{ID: "idNumber", Type: "idpassport", Label: "ID Number", Party: "client"},
			{ID: "empEmail", Type: "email", Label: "Email", Party: "client"},
			{ID: "iniClient", Type: "initials", Label: "Client Initials", Party: "client"},
			{ID: "sigClient", Type: "signature", Label: "Client Signature", Party: "client"},
			{ID: "iniComp", Type: "initials", Label: "Company Initials", Party: "company"},
			{ID: "sigComp", Type: "signature", Label: "Company Signature", Party: "company"},
			{ID: "sigFallback", Type: "signature", Label: "Witness Signature", Party: "client"},
		},
	}

	// 1. As-sent PDF (before signing): no raw tokens, empty labelled boxes inline, fallback only for sigFallback.
	sentPDF, _, err := RenderPackage(PackageRenderInput{
		Title:        "Inline Marks Test",
		BusinessName: "AM.CO.ZA (Pty) Ltd",
		Documents:    []DocumentInput{docIn},
		Values: map[string]store.FieldValue{
			"empName":  {Value: "Thabo Mokoena"},
			"idNumber": {Value: "9001015009086"},
			"empEmail": {Value: "thabo@am.co.za"},
		},
	})
	if err != nil {
		t.Fatalf("sent RenderPackage failed: %v", err)
	}
	sentTxt := extractPDFText(t, sentPDF)
	for _, rawTok := range []string{"{{iniClient}}", "[[sigClient]]", "{{empName}}", "{{idNumber}}", "{{empEmail}}"} {
		if strings.Contains(sentTxt, rawTok) {
			t.Fatalf("as-sent PDF leaked raw token %q", rawTok)
		}
	}
	// Header blocks must NOT run together.
	if strings.Contains(sentTxt, "LtdSunnyrock") {
		t.Fatalf("header blocks ran together: %s", sentTxt)
	}
	// Footer blocks must NOT run together.
	if strings.Contains(sentTxt, "HRConfidential") {
		t.Fatalf("footer blocks ran together: %s", sentTxt)
	}
	// Adjacent tokens must be printed as "Label: value", NOT jammed together.
	if strings.Contains(sentTxt, "Mokoena9001015009086") || strings.Contains(sentTxt, "9001015009086thabo") {
		t.Fatalf("adjacent field tokens ran together: %s", sentTxt)
	}
	for _, want := range []string{
		"This contract is for Thabo Mokoena only.",
		"Employee Name: Thabo Mokoena",
		"ID Number: 9001015009086",
		"Email: thabo@am.co.za",
		"Awaiting initials:",
		"Awaiting signature:",
		"Witness Signature",
	} {
		if !strings.Contains(sentTxt, want) {
			t.Fatalf("as-sent PDF missing %q", want)
		}
	}

	// 2. Signed PDF: all 4 inline marks drawn at their places, fallback section only for sigFallback.
	signedPDF, _, err := RenderPackage(PackageRenderInput{
		Title:        "Inline Marks Test",
		BusinessName: "AM.CO.ZA (Pty) Ltd",
		ClientName:   "Thabo Mokoena",
		Documents:    []DocumentInput{docIn},
		Values: map[string]store.FieldValue{
			"empName":  {Value: "Thabo Mokoena"},
			"idNumber": {Value: "9001015009086"},
			"empEmail": {Value: "thabo@am.co.za"},
		},
		Marks: map[string]MarkAsset{
			"iniClient":   {FieldID: "iniClient", Kind: "initials", Method: "draw", ImageBytes: iniBytes, AppliedAt: now, SignerName: "Thabo Mokoena"},
			"sigClient":   {FieldID: "sigClient", Kind: "signature", Method: "draw", ImageBytes: sigBytes, AppliedAt: now, SignerName: "Thabo Mokoena"},
			"sigFallback": {FieldID: "sigFallback", Kind: "signature", Method: "draw", ImageBytes: sigBytes, AppliedAt: now, SignerName: "Thabo Mokoena"},
		},
		CompanySign: &CompanySignAsset{
			SignerName:      "Eric Yin",
			SignerTitle:     "Director",
			Action:          "countersigned",
			SpecimenVersion: 1,
			SignatureBytes:  compSig,
			InitialsBytes:   compIni,
			SignedAt:        now,
		},
		IncludeRecord: &LastPageInput{
			BusinessName: "AM.CO.ZA (Pty) Ltd",
			PackageName:  "Inline Marks Test",
			PackageID:    "pkg-inline",
			PDFHash:      strings.Repeat("b", 64),
			SignedAt:     now,
		},
	})
	if err != nil {
		t.Fatalf("signed RenderPackage failed: %v", err)
	}
	signedTxt := extractPDFText(t, signedPDF)
	for _, rawTok := range []string{"{{iniClient}}", "[[sigClient]]", "{{empName}}"} {
		if strings.Contains(signedTxt, rawTok) {
			t.Fatalf("signed PDF leaked raw token %q", rawTok)
		}
	}
	// Company countersignature block must NOT be duplicated because sigComp was placed inline.
	if strings.Contains(signedTxt, "Company countersignature") {
		t.Fatal("company countersignature fallback should not duplicate an inline company signature")
	}
	// Client Signature should appear once (inline), NOT duplicated in fallback.
	if strings.Count(signedTxt, "Client Signature") != 1 {
		t.Fatalf("expected Client Signature once (inline), got %d", strings.Count(signedTxt, "Client Signature"))
	}
	// Witness Signature (no inline marker) appears in fallback section.
	if !strings.Contains(signedTxt, "Witness Signature") {
		t.Fatal("expected Witness Signature in fallback section")
	}
}

func TestUnplacedCompanySignatureDoesNotDuplicateCountersignature(t *testing.T) {
	now := time.Date(2026, 12, 25, 11, 0, 0, 0, time.UTC)
	compSig := makePNGBytes(t, 120, 40, false)
	docIn := DocumentInput{
		TemplateID: "t-default-co",
		Title:      "Default Business Signature",
		BodyHTML:   "<p>Agreement between the parties.</p>",
		Fields: []store.Field{
			{ID: "sig", Type: "signature", Label: "Signature", Party: "client"},
			{ID: "co_sig", Type: "signature", Label: "Business signature", Party: "company"},
		},
	}
	signedPDF, _, err := RenderPackage(PackageRenderInput{
		Title:        "Default Business Signature",
		BusinessName: "AM.CO.ZA (Pty) Ltd",
		ClientName:   "Thabo Mokoena",
		Documents:    []DocumentInput{docIn},
		Marks: map[string]MarkAsset{
			"sig": {FieldID: "sig", Kind: "signature", Method: "draw", ImageBytes: makePNGBytes(t, 120, 40, false), AppliedAt: now, SignerName: "Thabo Mokoena"},
		},
		CompanySign: &CompanySignAsset{
			SignerName: "Eric Yin", SignerTitle: "Director", Action: "auto_signed",
			SpecimenVersion: 1, SignatureBytes: compSig, SignedAt: now,
		},
	})
	if err != nil {
		t.Fatalf("signed RenderPackage failed: %v", err)
	}
	signedTxt := extractPDFText(t, signedPDF)
	if !strings.Contains(signedTxt, "Business signature") {
		t.Fatalf("unplaced business signature missing from PDF: %s", signedTxt)
	}
	if strings.Contains(signedTxt, "Company countersignature") {
		t.Fatal("automatic countersignature should not appear beside the business signature block")
	}
}

func TestEveryAgreementPageHasDocumentFooterNotSigningRecordFooter(t *testing.T) {
	now := time.Date(2026, 12, 25, 11, 15, 0, 0, time.UTC)
	sigBytes := makePNGBytes(t, 120, 40, false)
	iniBytes := makePNGBytes(t, 40, 24, false)

	// Force body content near the bottom of page 1 so the signature box lands on page 2.
	var body strings.Builder
	for i := 1; i <= 34; i++ {
		body.WriteString("<p>Standard employment clause paragraph detailing duties, working hours, leave entitlements, and workplace rules.</p>")
	}

	pdfBytes, agreementPages, err := RenderPackage(PackageRenderInput{
		Title:        "Multi-page Footer Check",
		BusinessName: "AM.CO.ZA (Pty) Ltd",
		ClientName:   "Thabo Mokoena",
		Documents: []DocumentInput{{
			TemplateID:                "t-fp",
			Title:                     "Employment Contract",
			HeaderHTML:                "<h2>AM.CO.ZA (Pty) Ltd</h2><p>Sunnyrock Park, Germiston</p>",
			BodyHTML:                  body.String(),
			FooterHTML:                "AM.CO.ZA HR Footer",
			RequireInitialsEveryPage:  true,
			InitialsCorner:            "bottom-right",
			ExcludeFinalSignaturePage: false,
			Fields: []store.Field{
				{ID: "sig1", Type: "signature", Label: "Employee Signature", Party: "client"},
				{ID: "ini1", Type: "initials", Label: "Employee Initials", Party: "client"},
			},
		}},
		Marks: map[string]MarkAsset{
			"sig1": {FieldID: "sig1", Kind: "signature", Method: "draw", ImageBytes: sigBytes, AppliedAt: now, SignerName: "Thabo Mokoena"},
			"ini1": {FieldID: "ini1", Kind: "initials", Method: "draw", ImageBytes: iniBytes, AppliedAt: now, SignerName: "Thabo Mokoena"},
		},
		PageInitials: &MarkAsset{FieldID: "ini1", Kind: "initials", Method: "draw", ImageBytes: iniBytes, AppliedAt: now, SignerName: "Thabo Mokoena"},
		IncludeRecord: &LastPageInput{
			BusinessName: "AM.CO.ZA (Pty) Ltd",
			PackageName:  "Multi-page Footer Check",
			PackageID:    "pkg-fp",
			PDFHash:      strings.Repeat("c", 64),
			SignedAt:     now,
		},
	})
	if err != nil {
		t.Fatalf("RenderPackage: %v", err)
	}
	if agreementPages < 2 {
		t.Fatalf("expected >=2 agreement pages, got %d", agreementPages)
	}
	pages := extractPDFPageTexts(t, pdfBytes)
	if len(pages) != agreementPages+1 {
		t.Fatalf("expected %d total pages, got %d", agreementPages+1, len(pages))
	}
	// Every agreement page (pages[0..agreementPages-1]) must have the document footer and NOT the signing record footer.
	for i := 0; i < agreementPages; i++ {
		if !strings.Contains(pages[i], "AM.CO.ZA HR Footer") {
			t.Fatalf("agreement page %d missing document footer: %s", i+1, pages[i])
		}
		if strings.Contains(pages[i], "Signing record") {
			t.Fatalf("agreement page %d wrongly got signing record footer: %s", i+1, pages[i])
		}
		if !strings.Contains(pages[i], "Initials") {
			t.Fatalf("agreement page %d missing page initials box", i+1)
		}
	}
	// Final page must be the signing record with the signing record footer.
	lastPage := pages[len(pages)-1]
	if !strings.Contains(lastPage, "Signing record") || strings.Contains(lastPage, "AM.CO.ZA HR Footer") {
		t.Fatalf("last page should have signing record footer only: %s", lastPage)
	}
}

func TestHeaderFooterTokensTableCellMarksAndSafeAlignment(t *testing.T) {
	// 1. Sanitiser keeps safe text-align, named colours and bounded fonts,
	//    and strips other CSS properties.
	inHTML := "<h2 style=\"text-align: center; color: red; background: url(https://evil.example/x)\">Centred Heading</h2>" +
		"<p align=\"right\" style=\"font-size: 99px\">Right para</p>" +
		"<table><tr><td style=\"text-align: center; position: fixed\">Cell</td></tr></table>" +
		"<span style=\"text-align: center\">Not alignable</span>"
	clean := SanitizeHTML(inHTML)
	if !strings.Contains(clean, "text-align: center") {
		t.Fatalf("sanitiser dropped safe text-align: %s", clean)
	}
	if !strings.Contains(clean, "align=\"right\"") {
		t.Fatalf("sanitiser dropped safe align attribute: %s", clean)
	}
	if !strings.Contains(clean, "color: #b91c1c") {
		t.Fatalf("sanitiser dropped safe colour: %s", clean)
	}
	for _, bad := range []string{"background:", "evil.example", "font-size", "position:"} {
		if strings.Contains(clean, bad) {
			t.Fatalf("sanitiser kept unsafe style %q: %s", bad, clean)
		}
	}

	// 2. Header/footer known field tokens resolve on every page (never raw, blank if unfilled),
	//    and signature/initials tokens inside table cells draw images rather than "[Label]".
	now := time.Date(2026, 12, 25, 11, 45, 0, 0, time.UTC)
	sigBytes := makePNGBytes(t, 120, 40, false)
	iniBytes := makePNGBytes(t, 40, 24, false)

	pdfBytes, _, err := RenderPackage(PackageRenderInput{
		Title:        "Table Mark & Header Token Test",
		BusinessName: "AM.CO.ZA (Pty) Ltd",
		ClientName:   "Thabo Mokoena",
		Documents: []DocumentInput{{
			TemplateID: "t-tbl",
			Title:      "Contract",
			HeaderHTML: "<p>{{companyName}} - {{empName}} ({{unfilledNote}})</p>",
			BodyHTML: "<h2 style=\"text-align: center\">Centred Employment Contract</h2>" +
				"<table><thead><tr><th>Party</th><th>Initials</th><th>Signature</th></tr></thead>" +
				"<tbody><tr><td>Employee</td><td>{{iniCell}}</td><td>[[sigCell]]</td></tr></tbody></table>",
			FooterHTML: "<p>{{companyName}} | {{empName}} | Page X of Y</p>",
			Fields: []store.Field{
				{ID: "companyName", Type: "short", Label: "Company Name", Party: "company"},
				{ID: "empName", Type: "fullname", Label: "Employee Name", Party: "client"},
				{ID: "unfilledNote", Type: "short", Label: "Optional Note", Party: "client"},
				{ID: "iniCell", Type: "initials", Label: "Page 1 Initials", Party: "client"},
				{ID: "sigCell", Type: "signature", Label: "Employee Signature", Party: "client"},
			},
		}},
		Values: map[string]store.FieldValue{
			"companyName": {Value: "AM.CO.ZA (Pty) Ltd", Locked: true},
			"empName":     {Value: "Thabo Mokoena", FilledBy: "client"},
		},
		Marks: map[string]MarkAsset{
			"iniCell": {FieldID: "iniCell", Kind: "initials", Method: "draw", ImageBytes: iniBytes, AppliedAt: now, SignerName: "Thabo Mokoena"},
			"sigCell": {FieldID: "sigCell", Kind: "signature", Method: "draw", ImageBytes: sigBytes, AppliedAt: now, SignerName: "Thabo Mokoena"},
		},
		IncludeRecord: &LastPageInput{
			BusinessName: "AM.CO.ZA (Pty) Ltd",
			PackageName:  "Table Mark & Header Token Test",
			PackageID:    "pkg-tbl",
			PDFHash:      strings.Repeat("d", 64),
			SignedAt:     now,
		},
	})
	if err != nil {
		t.Fatalf("RenderPackage: %v", err)
	}
	txt := extractPDFText(t, pdfBytes)
	for _, rawTok := range []string{"{{companyName}}", "{{empName}}", "{{unfilledNote}}", "{{iniCell}}", "[[sigCell]]", "[Page 1 Initials]", "[Employee Signature]"} {
		if strings.Contains(txt, rawTok) {
			t.Fatalf("PDF leaked raw token or bracket placeholder %q", rawTok)
		}
	}
	if !strings.Contains(txt, "AM.CO.ZA (Pty) Ltd - Thabo Mokoena ()") {
		t.Fatalf("header tokens did not resolve cleanly: %s", txt)
	}
	// Fallback "Signatures and initials" must NOT appear because both marks were rendered in the table.
	if strings.Contains(txt, "Signatures and initials") {
		t.Fatal("fallback Signatures and initials section should not appear when all marks are in table cells")
	}
}

func TestSASTTimesPlainAuditWordsMethodsAndHumanDates(t *testing.T) {
	sigBytes := makePNGBytes(t, 120, 40, false)
	// 2026-12-25 11:30 UTC == 2026-12-25 13:30 SAST
	tUTC := time.Date(2026, 12, 25, 11, 30, 0, 0, time.UTC)

	out, _, err := RenderPackage(PackageRenderInput{
		Title:        "SAST & Audit Formatting",
		BusinessName: "AM.CO.ZA (Pty) Ltd",
		ClientName:   "Lerato Dlamini",
		SigningDate:  tUTC,
		Documents: []DocumentInput{
			{
				TemplateID: "t1",
				Title:      "Agreement",
				HeaderHTML: "<p>Date: {{signDate}}</p>",
				BodyHTML:   "<p>Signed on {{signDate}} for start date {{startDate}}.</p><p>{{sigDraw}}</p><p>{{sigUpload}}</p><p>{{sigTyped}}</p>",
				Fields: []store.Field{
					{ID: "signDate", Type: "date", Label: "Signing Date", Party: "client", AutoFillSigningDate: true},
					{ID: "startDate", Type: "date", Label: "Start Date", Party: "client"},
					{ID: "sigDraw", Type: store.FieldSignature, Label: "Drawn Sig", Party: "client"},
					{ID: "sigUpload", Type: store.FieldSignature, Label: "Uploaded Sig", Party: "client"},
					{ID: "sigTyped", Type: store.FieldSignature, Label: "Typed Sig", Party: "client"},
				},
			},
		},
		Values: map[string]store.FieldValue{
			"startDate": {Value: "2027-01-01"},
		},
		Marks: map[string]MarkAsset{
			"sigDraw":   {FieldID: "sigDraw", Kind: "signature", Method: "drawn", ImageBytes: sigBytes, AppliedAt: tUTC, SignerName: "Lerato"},
			"sigUpload": {FieldID: "sigUpload", Kind: "signature", Method: "upload", ImageBytes: sigBytes, AppliedAt: tUTC, SignerName: "Lerato"},
			"sigTyped":  {FieldID: "sigTyped", Kind: "signature", Method: "typed", ImageBytes: sigBytes, AppliedAt: tUTC, SignerName: "Lerato"},
		},
		IncludeRecord: &LastPageInput{
			BusinessName: "AM.CO.ZA (Pty) Ltd",
			PackageName:  "SAST & Audit Formatting",
			PackageID:    "pkg-sast",
			PDFHash:      "abcdef0123456789",
			SignedAt:     tUTC,
			Events: []store.AuditEvent{
				{Action: "sent", State: "sent", Name: "Eric Yin", CreatedAt: tUTC},
				{Action: "downloaded_sent_pdf", State: "sent", Name: "Lerato", CreatedAt: tUTC},
				{Action: "field_filled", State: "half_signed", Name: "Lerato", Detail: "startDate", CreatedAt: tUTC},
			},
		},
	})
	if err != nil {
		t.Fatalf("RenderPackage: %v", err)
	}
	text := extractPDFText(t, out)
	for _, want := range []string{
		"25 December 2026",
		"1 January 2027",
		"13:30 SAST",
		"Timestamp (SAST)",
		"Drawn on screen",
		"Uploaded image",
		"Method: Typed",
		"Sent for signing",
		"Opened the PDF",
		"Filled in",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("expected %q in PDF text; got:\n%s", want, text)
		}
	}
	for _, forbid := range []string{"field_filled", "downloaded_sent_pdf", "(UTC)", "Typed style"} {
		if strings.Contains(text, forbid) {
			t.Errorf("did not expect raw string %q in PDF text", forbid)
		}
	}
}

func TestOrphanLabelStaysWithMarkBoxAndAuditDetailUsesHumanLabels(t *testing.T) {
	sigBytes := makePNGBytes(t, 120, 40, false)
	tUTC := time.Date(2026, 12, 25, 11, 30, 0, 0, time.UTC)

	var body strings.Builder
	for i := 1; i <= 25; i++ {
		fmt.Fprintf(&body, "<p>Filler clause %d confirming terms and conditions for the parties.</p>", i)
	}
	body.WriteString("<p>Company countersignature: {{sigCompany}}</p>")

	docs := []DocumentInput{
		{
			TemplateID: "t1",
			Title:      "Keep Together Test",
			BodyHTML:   body.String(),
			Fields: []store.Field{
				{ID: "empName", Type: "fullname", Label: "Employee Full Name", Party: "client"},
				{ID: "unlabelledId", Type: "short", Label: "", Party: "client"},
				{ID: "sigCompany", Type: store.FieldSignature, Label: "Company Countersignature", Party: "company"},
			},
		},
	}

	signedPDF, _, err := RenderPackage(PackageRenderInput{
		Title:        "Keep Together Test",
		BusinessName: "AM.CO.ZA (Pty) Ltd",
		ClientName:   "Zoë",
		Documents:    docs,
		CompanySign:  &CompanySignAsset{SignerName: "Thandi", SignerTitle: "Admin", Action: "countersigned", SpecimenVersion: 1, SignatureBytes: sigBytes, SignedAt: tUTC},
		IncludeRecord: &LastPageInput{
			BusinessName: "AM.CO.ZA (Pty) Ltd",
			PackageName:  "Keep Together Test",
			PackageID:    "pkg-kt",
			SignedAt:     tUTC,
			Events: []store.AuditEvent{
				{Action: "field_filled", State: "sent", Name: "Zoë", Detail: "empName", CreatedAt: tUTC},
				{Action: "field_filled", State: "sent", Name: "Zoë", Detail: "unlabelledId", CreatedAt: tUTC},
			},
		},
	})
	if err != nil {
		t.Fatalf("signed RenderPackage: %v", err)
	}
	signedText := extractPDFText(t, signedPDF)
	pages := strings.Split(signedText, "")
	if strings.Contains(pages[0], "Company countersignature:") && !strings.Contains(pages[0], "Company Countersignature") {
		t.Fatalf("signed PDF orphaned 'Company countersignature:' on page 1 without its box")
	}
	if !strings.Contains(signedText, "Employee Full Name") || strings.Contains(signedText, "empName") {
		t.Fatalf("expected human label 'Employee Full Name' instead of raw 'empName' in Signing Record")
	}
	if !strings.Contains(signedText, "unlabelledId") {
		t.Fatalf("expected fallback to 'unlabelledId' when field has no label")
	}

	frozenPDF, _, err := RenderPackage(PackageRenderInput{
		Title:        "Keep Together Test",
		BusinessName: "AM.CO.ZA (Pty) Ltd",
		Documents:    docs,
	})
	if err != nil {
		t.Fatalf("frozen RenderPackage: %v", err)
	}
	frozenPages := strings.Split(extractPDFText(t, frozenPDF), "")
	if strings.Contains(frozenPages[0], "Company countersignature:") && !strings.Contains(frozenPages[0], "Awaiting signature") {
		t.Fatalf("frozen PDF orphaned 'Company countersignature:' on page 1 without its awaiting box")
	}
}
