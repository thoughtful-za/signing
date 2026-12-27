package templates

import (
	"strings"
	"testing"
)

func TestHTMLImportTopLevelBadImageDoesNotPanicAndSeparatesWarnings(t *testing.T) {
	// Top-level <img> has nil Parent in html.ParseFragment.
	svgData := "<img src=\"data:image/svg+xml;base64,PHN2Zz48L3N2Zz4=\"><p>Hello</p>"
	htmlOut, pics, warnings := htmlImportWithPictures(svgData)
	if len(pics) != 0 {
		t.Fatalf("expected 0 pics, got %d", len(pics))
	}
	if strings.Contains(htmlOut, "<img") {
		t.Fatalf("expected svg img removed, got %s", htmlOut)
	}
	for _, w := range warnings {
		if strings.Contains(w, "at most 20 pictures") {
			t.Fatalf("unsupported SVG wrongly triggered 20-picture limit warning: %v", warnings)
		}
	}
}
