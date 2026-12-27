package templates

import (
	"bytes"
	"crypto/rand"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/go-pdf/fpdf"
)

func reviewPDF(t *testing.T, pages, lines int, pad int) []byte {
	t.Helper()
	doc := fpdf.New("P", "mm", "A4", "")
	for p := 0; p < pages; p++ {
		doc.AddPage()
		doc.SetFont("Helvetica", "", 10)
		for i := 0; i < lines; i++ {
			doc.CellFormat(0, 5, fmt.Sprintf("Clause %d.%d The tenant shall pay the monthly rent on or before the first day of each month.", p+1, i+1), "", 1, "L", false, 0, "")
		}
	}
	var buf bytes.Buffer
	if err := doc.Output(&buf); err != nil {
		t.Fatal(err)
	}
	out := buf.Bytes()
	if pad > 0 {
		b := make([]byte, pad)
		rand.Read(b)
		out = append(out, []byte(fmt.Sprintf("\n99 0 obj\n<< /Length %d >>\nstream\n", pad))...)
		out = append(out, b...)
		out = append(out, []byte("\nendstream\nendobj\n")...)
	}
	return out
}

func TestPDFWithBinaryPaddingDoesNotHang(t *testing.T) {
	data := reviewPDF(t, 3, 10, 8<<20)
	done := make(chan error, 1)
	var html string
	go func() {
		res, err := ConvertUpload("lease.pdf", data)
		html = res.HTML
		done <- err
	}()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("convert: %v", err)
		}
		if !strings.Contains(html, "Clause 1.1") {
			t.Fatalf("html: %s", html)
		}
	case <-time.After(20 * time.Second):
		t.Fatal("PDF conversion did not finish")
	}
}

func TestPDFStrayBracketDoesNotHang(t *testing.T) {
	data := []byte("%PDF-1.4\n1 0 obj\n<< /Type /Page >>\nendobj\n2 0 obj\n<< /Length 40 >>\nstream\nBT ] 1 0 Td (Lease agreement) Tj ET\nendstream\nendobj\n")
	done := make(chan struct{})
	go func() {
		res, err := ConvertUpload("lease.pdf", data)
		if err != nil || !strings.Contains(res.HTML, "Lease agreement") {
			t.Errorf("convert: %v %s", err, res.HTML)
		}
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("stray bracket hung the PDF reader")
	}
}

func TestTenPageContractIsNotTooLong(t *testing.T) {
	res, err := ConvertUpload("lease.pdf", reviewPDF(t, 10, 40, 0))
	if err != nil {
		t.Fatalf("10 page contract: %v", err)
	}
	if !strings.Contains(res.HTML, "Clause 10.40") {
		t.Fatal("last clause missing")
	}
}

func TestPDFPastDeadlineReturnsSlowError(t *testing.T) {
	_, _, err := pdfToHTML(reviewPDF(t, 3, 10, 0), time.Now().Add(-time.Second))
	if err != ErrImportSlow {
		t.Fatalf("want slow error, got %v", err)
	}
}
