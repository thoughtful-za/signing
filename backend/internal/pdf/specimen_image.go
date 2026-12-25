package pdf

import (
	"bytes"
	"encoding/base64"
	"fmt"
	"image"
	"image/color"
	"strings"
)

// storedImageBytes unwraps legacy data-URL text and returns the raw image bytes.
func storedImageBytes(raw []byte) []byte {
	trimmed := bytes.TrimSpace(raw)
	if bytes.HasPrefix(trimmed, []byte("data:image/")) {
		s := string(trimmed)
		if comma := strings.IndexByte(s, ','); comma >= 0 {
			if decoded, err := base64.StdEncoding.DecodeString(strings.TrimSpace(s[comma+1:])); err == nil {
				return decoded
			}
		}
	}
	return trimmed
}

// SpecimenImageDataURL returns a stored Specimen image as a data URL for display.
func SpecimenImageDataURL(raw []byte) string {
	b := storedImageBytes(raw)
	if len(b) == 0 {
		return ""
	}
	mime := "image/png"
	if _, format, err := image.DecodeConfig(bytes.NewReader(b)); err == nil && (format == "jpeg" || format == "jpg") {
		mime = "image/jpeg"
	}
	return "data:" + mime + ";base64," + base64.StdEncoding.EncodeToString(b)
}

// SpecimenImagesSame reports whether two stored Specimen images show the same
// picture. Byte-identical files are the same. Otherwise both are decoded and
// compared pixel by pixel, so a re-encoded copy still counts as the same image.
func SpecimenImagesSame(a, b []byte) bool {
	if len(a) == 0 || len(b) == 0 {
		return false
	}
	ab, bb := storedImageBytes(a), storedImageBytes(b)
	if bytes.Equal(ab, bb) {
		return true
	}
	ia, _, err := image.Decode(bytes.NewReader(ab))
	if err != nil {
		return false
	}
	ib, _, err := image.Decode(bytes.NewReader(bb))
	if err != nil {
		return false
	}
	ra, rb := ia.Bounds(), ib.Bounds()
	if ra.Dx() != rb.Dx() || ra.Dy() != rb.Dy() {
		return false
	}
	for y := 0; y < ra.Dy(); y++ {
		for x := 0; x < ra.Dx(); x++ {
			if color.NRGBAModel.Convert(ia.At(ra.Min.X+x, ra.Min.Y+y)) != color.NRGBAModel.Convert(ib.At(rb.Min.X+x, rb.Min.Y+y)) {
				return false
			}
		}
	}
	return true
}

// IsBlankMark reports whether an image has no visible ink: every pixel is
// transparent, or every pixel is white (or nearly white). A white JPEG or PNG
// with no drawing on it is blank even though it is not transparent.
func IsBlankMark(raw []byte) bool {
	img, _, err := image.Decode(bytes.NewReader(storedImageBytes(raw)))
	if err != nil {
		return false
	}
	b := img.Bounds()
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			c := color.NRGBAModel.Convert(img.At(x, y)).(color.NRGBA)
			if c.A < 16 {
				continue
			}
			if c.R >= 240 && c.G >= 240 && c.B >= 240 {
				continue
			}
			return false
		}
	}
	return true
}

// ErrBlankSpecimenImage is the message shown when a blank image is sent.
func BlankSpecimenMessage(part string) string {
	return fmt.Sprintf("%s image is blank; please draw or upload a visible %s", part, part)
}
