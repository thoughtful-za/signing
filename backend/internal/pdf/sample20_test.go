package pdf

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"testing"

	"github.com/thoughtful-za/signing/internal/picture"
)

func TestSamplePDFWithTwentyPicturesStaysSmall(t *testing.T) {
	var pics []PictureAsset
	var html string
	html = "<h1>Sample agreement</h1><p>This sample shows twenty pictures in one template.</p>"
	for i := 0; i < 20; i++ {
		img := image.NewRGBA(image.Rect(0, 0, 1200, 800))
		for y := 0; y < 800; y += 4 {
			for x := 0; x < 1200; x += 4 {
				img.Set(x, y, color.RGBA{R: uint8(20 + i*8), G: uint8(80 + y%100), B: uint8(40 + x%80), A: 255})
			}
		}
		var buf bytes.Buffer
		if err := png.Encode(&buf, img); err != nil {
			t.Fatal(err)
		}
		proc, err := picture.ProcessTemplatePicture(buf.Bytes())
		if err != nil {
			t.Fatal(err)
		}
		id := fmt.Sprintf("samplepic%08d", i+1)
		pics = append(pics, PictureAsset{ID: id, Bytes: proc.Bytes, ContentType: proc.ContentType, Width: proc.Width, Height: proc.Height})
		html += PictureHTML(id, 40, "center", "Sample")
		html += "<p>Clause after picture.</p>"
	}
	b, err := RenderA4(RenderInput{Title: "Twenty pictures", BodyHTML: html, Pictures: pics})
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("sample PDF with 20 pictures: %d bytes", len(b))
	if len(b) > 4<<20 {
		t.Fatalf("sample PDF too large: %d", len(b))
	}
}
