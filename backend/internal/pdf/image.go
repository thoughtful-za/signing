package pdf

import (
	"bytes"
	"encoding/base64"
	"fmt"
	"image"
	_ "image/jpeg"
	"image/png"
	"strings"
)

const (
	MaxMarkImageBytes  = 2 << 20 // 2 MiB decoded PNG limit
	MaxMarkImageWidth  = 2000
	MaxMarkImageHeight = 1000
)

// DecodePNGDataURL strictly validates a client-supplied PNG data URL
// (data:image/png;base64,...), enforces size and dimension limits, and rejects
// empty or fully transparent images. Returns raw PNG bytes, width, and height.
func DecodePNGDataURL(input string) ([]byte, int, int, error) {
	s := strings.TrimSpace(input)
	const prefix = "data:image/png;base64,"
	if !strings.HasPrefix(s, prefix) {
		return nil, 0, 0, fmt.Errorf("imagePng must be a base64 PNG data URL (data:image/png;base64,...)")
	}
	b64 := strings.TrimSpace(s[len(prefix):])
	if b64 == "" {
		return nil, 0, 0, fmt.Errorf("imagePng is empty")
	}
	// Quick upper bound on base64 length before decoding.
	if len(b64) > (MaxMarkImageBytes*4/3)+64 {
		return nil, 0, 0, fmt.Errorf("imagePng exceeds the maximum allowed size of 2 MB")
	}
	raw, err := base64.StdEncoding.DecodeString(b64)
	if err != nil {
		return nil, 0, 0, fmt.Errorf("imagePng is not valid base64: %w", err)
	}
	if len(raw) == 0 || len(raw) > MaxMarkImageBytes {
		return nil, 0, 0, fmt.Errorf("imagePng exceeds the maximum allowed size of 2 MB")
	}
	cfg, err := png.DecodeConfig(bytes.NewReader(raw))
	if err != nil {
		return nil, 0, 0, fmt.Errorf("imagePng is not a valid PNG image")
	}
	if cfg.Width < 1 || cfg.Height < 1 || cfg.Width > MaxMarkImageWidth || cfg.Height > MaxMarkImageHeight {
		return nil, 0, 0, fmt.Errorf("imagePng dimensions (%dx%d) are out of bounds (max %dx%d)", cfg.Width, cfg.Height, MaxMarkImageWidth, MaxMarkImageHeight)
	}
	img, err := png.Decode(bytes.NewReader(raw))
	if err != nil {
		return nil, 0, 0, fmt.Errorf("imagePng could not be decoded as PNG")
	}
	if isFullyTransparent(img) {
		return nil, 0, 0, fmt.Errorf("imagePng is blank (fully transparent); please draw, type, or upload a visible mark")
	}
	return raw, cfg.Width, cfg.Height, nil
}

func isFullyTransparent(img image.Image) bool {
	b := img.Bounds()
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			_, _, _, a := img.At(x, y).RGBA()
			if a > 0 {
				return false
			}
		}
	}
	return true
}

// DecodeStoredImage decodes a stored signature/initials image blob.
// It supports both raw PNG/JPEG bytes and legacy data-URL text stored as bytes
// (such as "data:image/png;base64,..."). Returns raw image bytes, fpdf image
// type ("PNG" or "JPG"), width, and height.
func DecodeStoredImage(raw []byte) ([]byte, string, int, int, error) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 {
		return nil, "", 0, 0, fmt.Errorf("image data is empty")
	}
	if bytes.HasPrefix(trimmed, []byte("data:image/")) {
		s := string(trimmed)
		comma := strings.IndexByte(s, ',')
		if comma < 0 || !strings.Contains(s[:comma], ";base64") {
			return nil, "", 0, 0, fmt.Errorf("stored image data URL is malformed")
		}
		decoded, err := base64.StdEncoding.DecodeString(strings.TrimSpace(s[comma+1:]))
		if err != nil {
			return nil, "", 0, 0, fmt.Errorf("stored image base64 is invalid: %w", err)
		}
		trimmed = decoded
	}
	if len(trimmed) > MaxMarkImageBytes*2 {
		return nil, "", 0, 0, fmt.Errorf("stored image exceeds size limit")
	}
	img, format, err := image.Decode(bytes.NewReader(trimmed))
	if err != nil {
		return nil, "", 0, 0, fmt.Errorf("stored image is not a valid PNG or JPEG: %w", err)
	}
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	if w < 1 || h < 1 {
		return nil, "", 0, 0, fmt.Errorf("stored image has zero dimensions")
	}
	switch strings.ToLower(format) {
	case "png":
		if isFullyTransparent(img) {
			return nil, "", 0, 0, fmt.Errorf("stored PNG image is fully transparent")
		}
		// Re-encode PNG cleanly to guarantee fpdf compatibility (8-bit RGBA/NRGBA, non-interlaced).
		var buf bytes.Buffer
		if err := png.Encode(&buf, img); err != nil {
			return nil, "", 0, 0, fmt.Errorf("failed to normalise PNG: %w", err)
		}
		return buf.Bytes(), "PNG", w, h, nil
	case "jpeg", "jpg":
		return trimmed, "JPG", w, h, nil
	default:
		return nil, "", 0, 0, fmt.Errorf("unsupported image format %q (expected PNG or JPEG)", format)
	}
}
