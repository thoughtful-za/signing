package picture

import (
	"bytes"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"testing"
)

func samplePNG(t *testing.T, w, h int) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.Set(x, y, color.RGBA{R: uint8(x), G: uint8(y), B: 80, A: 255})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestProcessTemplatePictureDownscalesAndCompresses(t *testing.T) {
	raw := samplePNG(t, 2400, 800)
	got, err := ProcessTemplatePicture(raw)
	if err != nil {
		t.Fatal(err)
	}
	if got.Width > 1200 || got.Height > 1200 {
		t.Fatalf("not downscaled: %dx%d", got.Width, got.Height)
	}
	if got.Width != 1200 {
		t.Fatalf("long side %d", got.Width)
	}
	if len(got.Bytes) > 180<<10 {
		t.Fatalf("stored size %d", len(got.Bytes))
	}
	if _, err := jpeg.Decode(bytes.NewReader(got.Bytes)); err != nil {
		if _, err2 := png.Decode(bytes.NewReader(got.Bytes)); err2 != nil {
			t.Fatalf("stored picture is not jpeg or png: %v %v", err, err2)
		}
	}
}

func TestRejectsUnsafeTypes(t *testing.T) {
	if _, err := ProcessTemplatePicture([]byte("<svg></svg>")); err == nil {
		t.Fatal("svg should be rejected")
	}
	if _, err := ProcessTemplatePicture([]byte("not an image")); err == nil {
		t.Fatal("plain text should be rejected")
	}
}
