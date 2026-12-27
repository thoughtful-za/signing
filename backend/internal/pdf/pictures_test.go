package pdf

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"strings"
	"testing"
)

func TestSanitizeKeepsStoredPicturesAndDropsRemoteOnes(t *testing.T) {
	got := SanitizeHTML(`<p>Hi</p><img src="https://evil.test/x.png" /><img data-pic="abcd1234efgh5678" alt="Logo" width="40" data-align="center" />`)
	if strings.Contains(got, "evil.test") || strings.Contains(got, "src=") {
		t.Fatalf("remote picture kept: %s", got)
	}
	if !strings.Contains(got, `data-pic="abcd1234efgh5678"`) {
		t.Fatalf("stored picture dropped: %s", got)
	}
}

func TestRenderPDFWithPicture(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 40, 20))
	for y := 0; y < 20; y++ {
		for x := 0; x < 40; x++ {
			img.Set(x, y, color.RGBA{R: 1, G: 125, B: 71, A: 255})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	id := "abcd1234efgh5678"
	b, err := RenderA4(RenderInput{
		Title:    "Pic",
		BodyHTML: `<p>Hello</p>` + PictureHTML(id, 40, "center", "Logo"),
		Pictures: []PictureAsset{{ID: id, Bytes: buf.Bytes(), ContentType: "image/png", Width: 40, Height: 20}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(b, []byte("/XObject")) && !bytes.Contains(b, []byte("/Image")) {
		t.Fatal("PDF should contain the picture")
	}
	n, err := CountTemplatePages(RenderInput{Title: "Pic", BodyHTML: "<p>Hello</p>"})
	if err != nil || n != 1 {
		t.Fatalf("page count %d %v", n, err)
	}
}
