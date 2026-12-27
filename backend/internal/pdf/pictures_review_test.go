package pdf

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"strings"
	"testing"
	"time"
)

func tinyTestPNG(t *testing.T) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 64, 32))
	for y := 0; y < 32; y++ {
		for x := 0; x < 64; x++ {
			img.Set(x, y, color.RGBA{R: 20, G: 80, B: 180, A: 255})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestHeaderAndFooterPicturesRepeatOnEveryPage(t *testing.T) {
	pngBytes := tinyTestPNG(t)
	longBody := strings.Repeat("<p>This is a sample contract paragraph that fills space across multiple A4 pages cleanly.</p>", 65)
	var drawn []drawnPicture
	_, pages, err := RenderPackage(PackageRenderInput{
		Title:        "Header Logo Repeat Test",
		BusinessName: "Test Co",
		Documents: []DocumentInput{{
			Title:      "Header Logo Repeat Test",
			HeaderHTML: PictureHTML("hdrlogo1234", 30, "left", "Logo") + "<p>Acme Services Agreement</p>",
			BodyHTML:   longBody,
			FooterHTML: PictureHTML("ftrlogo5678", 25, "right", "Stamp") + "<p>Confidential</p>",
			Pictures: []PictureAsset{
				{ID: "hdrlogo1234", Bytes: pngBytes, ContentType: "image/png", Width: 64, Height: 32},
				{ID: "ftrlogo5678", Bytes: pngBytes, ContentType: "image/png", Width: 64, Height: 32},
			},
		}},
		CellBlocksOnNewLines: true,
		CellListMarkers:      true,
		DrawPictures:         true,
		drawnPics:            &drawn,
	})
	if err != nil {
		t.Fatalf("RenderPackage: %v", err)
	}
	if pages < 2 {
		t.Fatalf("expected at least 2 pages, got %d", pages)
	}
	hdrPages := map[int]bool{}
	ftrPages := map[int]bool{}
	for _, dp := range drawn {
		if dp.id == "hdrlogo1234" {
			hdrPages[dp.page] = true
		}
		if dp.id == "ftrlogo5678" {
			ftrPages[dp.page] = true
		}
	}
	for p := 1; p <= pages; p++ {
		if !hdrPages[p] {
			t.Errorf("header picture missing on page %d (pages=%d)", p, pages)
		}
		if !ftrPages[p] {
			t.Errorf("footer picture missing on page %d (pages=%d)", p, pages)
		}
	}
}

func TestHideAndRestorePicturesForHelperPreservesExactHTML(t *testing.T) {
	orig := "<p>Terms &amp; Conditions for Acme &nbsp; Ltd.</p><p><img data-pic=\"abcd1234ef\" alt=\"Logo\" width=\"40\" data-align=\"center\" style=\"width: 40%\" src=\"/api/v1/businesses/b1/pictures/abcd1234ef\"></p><p>Clause 2.</p>"
	hidden := HidePicturesForHelper(orig)
	if !strings.Contains(hidden, "Terms &amp; Conditions") {
		t.Fatalf("entity was corrupted: %s", hidden)
	}
	if !strings.Contains(hidden, "[[picture:abcd1234ef]]") {
		t.Fatalf("marker missing: %s", hidden)
	}
	if strings.Contains(hidden, "<img") {
		t.Fatalf("img tag leaked: %s", hidden)
	}
	restored := RestorePicturesFromHelper(hidden, orig)
	if restored != orig {
		t.Fatalf("round-trip mismatch: got=%s want=%s", restored, orig)
	}
}

func TestCountTemplatePagesPerformance50Pages(t *testing.T) {
	// Roughly 50 pages of plain contract paragraphs.
	body := strings.Repeat("<p>Clause text for performance benchmark across a long agreement document with several words on each line so it wraps naturally.</p>", 900)
	start := time.Now()
	pages, err := CountTemplatePages(RenderInput{Title: "Perf Test", BodyHTML: body})
	elapsed := time.Since(start)
	if err != nil {
		t.Fatalf("CountTemplatePages: %v", err)
	}
	t.Logf("CountTemplatePages returned %d pages in %v", pages, elapsed)
	if elapsed > 3*time.Second {
		t.Errorf("CountTemplatePages too slow: %v", elapsed)
	}
}
