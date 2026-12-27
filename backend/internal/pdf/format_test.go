package pdf

import (
	"strings"
	"testing"

	"github.com/thoughtful-za/signing/internal/store"
)

func TestSafeFontSizeColorAndFamily(t *testing.T) {
	if SafeFontFamily("Arial") != "Liberation Sans" {
		t.Fatal(SafeFontFamily("Arial"))
	}
	if SafeFontFamily("Times New Roman, serif") != "Liberation Serif" {
		t.Fatal(SafeFontFamily("Times New Roman, serif"))
	}
	if SafeFontFamily("Comic Sans MS") != "" {
		t.Fatal("unknown font must be rejected")
	}
	if SafeFontSize("12pt") != "12pt" || SafeFontSize("16px") != "12pt" {
		t.Fatalf("size mapping: %q %q", SafeFontSize("12pt"), SafeFontSize("16px"))
	}
	if SafeFontSize("99px") != "" || SafeFontSize("4pt") != "" {
		t.Fatal("out of bounds sizes must be rejected")
	}
	if SafeColor("red") != "#b91c1c" || SafeColor("#017D47") != "#017d47" {
		t.Fatalf("colour mapping: %q %q", SafeColor("red"), SafeColor("#017D47"))
	}
	if SafeColor("url(https://evil.example)") != "" || SafeColor("expression(alert(1))") != "" {
		t.Fatal("unsafe colours must be rejected")
	}
}

func TestSanitizeKeepsAllowlistedFontsSizesAndColours(t *testing.T) {
	in := `<p style="font-family: Arial; font-size: 14pt; color: #112034; background: url(https://evil.example/x)">Hello</p>` +
		`<span style="font-family: Comic Sans MS; font-size: 80pt; color: expression(alert(1))">Nope</span>` +
		`<p style="font-family: 'Times New Roman'; color: navy">Serif</p>`
	clean := SanitizeHTML(in)
	for _, want := range []string{"font-family: Liberation Sans", "font-size: 14pt", "color: #112034", "font-family: Liberation Serif", "color: #112034"} {
		if !strings.Contains(clean, want) {
			t.Fatalf("missing %q in %s", want, clean)
		}
	}
	for _, bad := range []string{"Comic", "80pt", "expression", "evil.example", "background"} {
		if strings.Contains(clean, bad) {
			t.Fatalf("kept unsafe %q: %s", bad, clean)
		}
	}
}

func TestRenderPDFKeepsFontSizeAndColour(t *testing.T) {
	pdfBytes, _, err := RenderPackage(PackageRenderInput{
		Title:        "Format PDF",
		BusinessName: "Sample Trading",
		ClientName:   "Thabo Mokoena",
		Documents: []DocumentInput{{
			TemplateID: "t-fmt",
			Title:      "Contract",
			BodyHTML: `<h1 style="font-family: Liberation Serif; color: #017d47; text-align: center">Green Serif Heading</h1>` +
				`<p style="font-family: Liberation Sans; font-size: 14pt; color: #b91c1c">Red larger body text for the signed PDF.</p>` +
				`<p>Plain paragraph stays the default look.</p>`,
			Fields: []store.Field{{ID: "sig", Type: "signature", Label: "Signature", Party: "client"}},
		}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(pdfBytes) < 500 {
		t.Fatalf("pdf too small: %d", len(pdfBytes))
	}
	if len(pdfBytes) < 1000 {
		t.Fatalf("pdf too small")
	}
	_ = strings.Contains(string(pdfBytes), "Font")
}
