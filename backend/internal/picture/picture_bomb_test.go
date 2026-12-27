package picture

import (
	"bytes"
	"encoding/binary"
	"hash/crc32"
	"image"
	"image/color"
	"testing"
)

func forgedPNGHeader(w, h uint32) []byte {
	var buf bytes.Buffer
	buf.Write([]byte{0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a})
	var ihdr [13]byte
	binary.BigEndian.PutUint32(ihdr[0:4], w)
	binary.BigEndian.PutUint32(ihdr[4:8], h)
	ihdr[8] = 8 // bit depth
	ihdr[9] = 6 // RGBA
	var chunk bytes.Buffer
	chunk.WriteString("IHDR")
	chunk.Write(ihdr[:])
	_ = binary.Write(&buf, binary.BigEndian, uint32(len(ihdr)))
	buf.Write(chunk.Bytes())
	_ = binary.Write(&buf, binary.BigEndian, crc32.ChecksumIEEE(chunk.Bytes()))
	return buf.Bytes()
}

func TestRejectsDecompressionBombBeforeDecode(t *testing.T) {
	bomb := forgedPNGHeader(20000, 20000)
	if _, err := ProcessTemplatePicture(bomb); err == nil {
		t.Fatal("expected 20000x20000 PNG bomb to be rejected")
	}
	hugePixels := forgedPNGHeader(7000, 7000) // 49 MP > 40 MP cap
	if _, err := ProcessTemplatePicture(hugePixels); err == nil {
		t.Fatal("expected 49 MP PNG to be rejected")
	}
}

func TestFlattenWhiteDoesNotDarkenPremultipliedAlpha(t *testing.T) {
	img := image.NewNRGBA(image.Rect(0, 0, 2, 2))
	// Semi-transparent pure red (50% alpha) over white should blend to ~(255, 127, 127).
	img.SetNRGBA(0, 0, color.NRGBA{R: 255, G: 0, B: 0, A: 128})
	flat := flattenWhite(img)
	r, g, b, a := flat.At(0, 0).RGBA()
	rr, gg, bb, aa := r>>8, g>>8, b>>8, a>>8
	if aa != 255 {
		t.Fatalf("expected opaque pixel, got a=%d", aa)
	}
	if rr < 250 {
		t.Fatalf("expected red channel near 255 (not double-multiplied), got R=%d G=%d B=%d", rr, gg, bb)
	}
	if gg < 120 || gg > 135 || bb < 120 || bb > 135 {
		t.Fatalf("expected green/blue channels near 127, got R=%d G=%d B=%d", rr, gg, bb)
	}
}
