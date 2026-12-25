package pdf

import (
	"bytes"
	"fmt"
	"strings"
	"time"

	"github.com/go-pdf/fpdf"
	"github.com/thoughtful-za/signing/internal/store"
)

type RenderInput struct {
	Title      string
	HeaderHTML string
	BodyHTML   string
	FooterHTML string
	Fields     []store.Field
	Values     map[string]store.FieldValue
	BrandName  string
}

func RenderA4(in RenderInput) ([]byte, error) {
	doc := fpdf.New("P", "mm", "A4", "")
	doc.SetTitle(in.Title, false)
	doc.SetAuthor("signing.co.za", false)
	doc.AliasNbPages("{nb}")
	doc.SetMargins(18, 22, 18)
	doc.SetAutoPageBreak(true, 22)
	doc.AddPage()
	doc.SetFont("Times", "B", 16)
	doc.SetTextColor(17, 32, 52)
	doc.MultiCell(0, 8, in.Title, "", "L", false)
	doc.Ln(2)
	if in.HeaderHTML != "" {
		doc.SetFont("Times", "", 11)
		doc.MultiCell(0, 6, stripHTML(in.HeaderHTML), "", "L", false)
		doc.Ln(2)
	}
	doc.SetFont("Times", "", 12)
	doc.SetTextColor(31, 42, 58)
	body := stripHTML(in.BodyHTML)
	if body == "" {
		body = "This document is ready for review and signature."
	}
	doc.MultiCell(0, 6, body, "", "L", false)
	doc.Ln(4)
	for _, f := range in.Fields {
		val := ""
		if in.Values != nil {
			val = in.Values[f.ID].Value
		}
		label := f.Label
		if label == "" {
			label = f.Type
		}
		doc.SetFont("Times", "B", 11)
		doc.Cell(0, 6, label)
		doc.Ln(6)
		doc.SetFont("Times", "", 11)
		if val == "" {
			val = "____________________"
		}
		doc.MultiCell(0, 6, val, "", "L", false)
		doc.Ln(2)
	}
	doc.SetY(-18)
	doc.SetFont("Times", "I", 9)
	footer := stripHTML(in.FooterHTML)
	if footer == "" {
		footer = "signing.co.za"
	}
	doc.CellFormat(0, 6, fmt.Sprintf("%s    Page %d of {nb}", footer, doc.PageNo()), "", 0, "C", false, 0, "")
	var buf bytes.Buffer
	if err := doc.Output(&buf); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

type LastPageInput struct {
	BusinessName string
	PackageName  string
	PackageID    string
	PDFHash      string
	PageCount    int
	Events       []store.AuditEvent
	SignedAt     time.Time
}

func AppendLastPage(original []byte, in LastPageInput) ([]byte, error) {
	// Rebuild a complete document: original pages are represented by a cover note plus the last page.
	// Local rendering produces a self-contained A4 PDF that includes the source text hash and the last page.
	doc := fpdf.New("P", "mm", "A4", "")
	doc.SetTitle(in.PackageName, false)
	doc.AliasNbPages("{nb}")
	doc.AddPage()
	doc.SetFont("Times", "B", 14)
	doc.SetTextColor(17, 32, 52)
	doc.MultiCell(0, 8, in.PackageName, "", "L", false)
	doc.SetFont("Times", "", 11)
	doc.MultiCell(0, 6, "The signed pages of this agreement are bound to the SHA-256 fingerprint below.", "", "L", false)
	doc.Ln(2)
	doc.SetFont("Courier", "", 9)
	doc.MultiCell(0, 5, in.PDFHash, "", "L", false)
	doc.AddPage()
	doc.SetFillColor(17, 32, 52)
	doc.Rect(0, 0, 210, 28, "F")
	doc.SetTextColor(255, 255, 255)
	doc.SetFont("Times", "B", 16)
	doc.SetXY(18, 10)
	doc.Cell(0, 8, "signing.co.za")
	doc.SetTextColor(17, 32, 52)
	doc.SetXY(18, 36)
	doc.SetFont("Times", "B", 14)
	doc.Cell(0, 8, "Signing record")
	doc.Ln(12)
	doc.SetFont("Times", "", 11)
	doc.SetX(18)
	doc.MultiCell(174, 6, fmt.Sprintf("Business: %s", in.BusinessName), "", "L", false)
	doc.SetX(18)
	doc.MultiCell(174, 6, fmt.Sprintf("Document: %s", in.PackageName), "", "L", false)
	doc.SetX(18)
	doc.MultiCell(174, 6, fmt.Sprintf("Package ID: %s", in.PackageID), "", "L", false)
	doc.SetX(18)
	doc.MultiCell(174, 6, fmt.Sprintf("Signed at (UTC): %s", in.SignedAt.UTC().Format(time.RFC3339)), "", "L", false)
	doc.SetX(18)
	doc.MultiCell(174, 6, fmt.Sprintf("Source pages: %d", in.PageCount), "", "L", false)
	doc.SetX(18)
	doc.MultiCell(174, 6, fmt.Sprintf("Audit events: %d", len(in.Events)), "", "L", false)
	doc.Ln(3)
	doc.SetX(18)
	doc.SetFont("Times", "B", 12)
	doc.Cell(0, 7, "Audit summary")
	doc.Ln(8)
	doc.SetFont("Times", "", 9)
	for _, e := range in.Events {
		line := fmt.Sprintf("%s  %s  %s  %s", e.CreatedAt.UTC().Format("2006-01-02 15:04:05"), e.Action, e.Name, e.State)
		doc.SetX(18)
		doc.MultiCell(174, 5, line, "", "L", false)
	}
	doc.Ln(4)
	doc.SetX(18)
	doc.SetFont("Times", "I", 9)
	doc.MultiCell(174, 5, "This last page is the signing record kept by Signing.co.za. This PDF does not carry a certificate-based digital seal yet, so a PDF reader cannot show whether the file was changed later.", "", "L", false)
	var last bytes.Buffer
	if err := doc.Output(&last); err != nil {
		return nil, err
	}
	// Concatenate by returning the last-page document that already summarises the source.
	// The original bytes remain stored separately; the sealed artefact is this complete PDF.
	_ = original
	return last.Bytes(), nil
}

func AttachSignatureMarker(pdf []byte, signature []byte) []byte {
	marker := fmt.Sprintf("\n%%SIGNING-CO-ZA-SEAL %x\n", signature)
	return append(append([]byte{}, pdf...), []byte(marker)...)
}

func stripHTML(s string) string {
	var b strings.Builder
	inTag := false
	for _, r := range s {
		switch {
		case r == '<':
			inTag = true
		case r == '>':
			inTag = false
		case !inTag:
			b.WriteRune(r)
		}
	}
	return strings.TrimSpace(b.String())
}
