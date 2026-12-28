package security

import (
	"bytes"
	"image/jpeg"
	"testing"

	"github.com/thoughtful-za/signing/internal/store"
)

func TestRenderSnippetHighlightsFlaggedWording(t *testing.T) {
	jpg, err := RenderSnippet(store.SecurityAlert{
		Findings: []store.SecurityFinding{{
			Block:       "Duration",
			Value:       "60 months",
			Usual:       "12 months",
			Why:         "Duration is much longer than usual",
			Surrounding: "This agreement lasts for 60 months from the start date.",
		}},
	})
	if err != nil {
		t.Fatal(err)
	}
	img, err := jpeg.Decode(bytes.NewReader(jpg))
	if err != nil {
		t.Fatal(err)
	}
	if img.Bounds().Dx() != 1200 || img.Bounds().Dy() != 628 {
		t.Fatalf("size %v", img.Bounds())
	}
	if len(jpg) > 180*1024 {
		t.Fatalf("snippet too large: %d", len(jpg))
	}
}

func TestMaskHidesSensitiveNumbers(t *testing.T) {
	got := maskValue("id_number", "ID number", "8001015009087")
	if got == "8001015009087" {
		t.Fatal("ID number was not masked")
	}
	if scrubText("Account 123456789012") == "Account 123456789012" {
		t.Fatal("bank-like number was not scrubbed")
	}
}
