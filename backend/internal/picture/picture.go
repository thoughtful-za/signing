// Package picture validates, downscales and compresses raster pictures for
// templates and business logos. Only JPEG, PNG and GIF are accepted. Metadata
// is stripped by decoding and re-encoding.
package picture

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/gif"
	"image/jpeg"
	"image/png"
	"strings"

	"github.com/thoughtful-za/signing/internal/limits"
)

// Processed is a safe stored picture.
type Processed struct {
	Bytes       []byte
	ContentType string
	Width       int
	Height      int
}

// ProcessTemplatePicture decodes a raster upload, rejects unsafe types, strips
// metadata, downscales and compresses it for a template.
func ProcessTemplatePicture(raw []byte) (Processed, error) {
	return process(raw, limits.PictureUploadMaxBytes, limits.PictureLongSide, limits.PictureMaxBytes, 72)
}

// ProcessLogo does the same for a business logo, with a smaller stored size.
func ProcessLogo(raw []byte) (Processed, error) {
	return process(raw, limits.LogoUploadMaxBytes, limits.LogoLongSide, limits.LogoMaxBytes, 74)
}

// Recompress shrinks an already processed picture further so a template can
// stay under the combined picture size cap.
func Recompress(p Processed, longSide, maxBytes, quality int) (Processed, error) {
	img, _, err := decodeRaster(p.Bytes)
	if err != nil {
		return Processed{}, err
	}
	return encodeFitted(img, longSide, maxBytes, quality)
}

func process(raw []byte, maxUpload, longSide, maxBytes, quality int) (Processed, error) {
	if len(raw) == 0 {
		return Processed{}, fmt.Errorf("that picture is empty")
	}
	if len(raw) > maxUpload {
		return Processed{}, fmt.Errorf("that picture is too large. Please use a file under %d MB", maxUpload>>20)
	}
	img, format, err := decodeRaster(raw)
	if err != nil {
		return Processed{}, err
	}
	_ = format
	return encodeFitted(img, longSide, maxBytes, quality)
}

const (
	maxRasterDimension = 8000
	maxRasterPixels    = 40_000_000
)

func checkDimensions(w, h int) error {
	if w < 1 || h < 1 {
		return fmt.Errorf("that picture has no size")
	}
	if w > maxRasterDimension || h > maxRasterDimension || int64(w)*int64(h) > maxRasterPixels {
		return fmt.Errorf("that picture is too wide or tall to use safely")
	}
	return nil
}

func decodeRaster(raw []byte) (image.Image, string, error) {
	if len(raw) >= 3 && raw[0] == 0xff && raw[1] == 0xd8 && raw[2] == 0xff {
		cfg, err := jpeg.DecodeConfig(bytes.NewReader(raw))
		if err != nil {
			return nil, "", fmt.Errorf("that JPEG picture could not be read")
		}
		if err := checkDimensions(cfg.Width, cfg.Height); err != nil {
			return nil, "", err
		}
		img, err := jpeg.Decode(bytes.NewReader(raw))
		if err != nil {
			return nil, "", fmt.Errorf("that JPEG picture could not be read")
		}
		return img, "jpeg", nil
	}
	if len(raw) >= 8 && bytes.Equal(raw[:8], []byte{0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a}) {
		cfg, err := png.DecodeConfig(bytes.NewReader(raw))
		if err != nil {
			return nil, "", fmt.Errorf("that PNG picture could not be read")
		}
		if err := checkDimensions(cfg.Width, cfg.Height); err != nil {
			return nil, "", err
		}
		img, err := png.Decode(bytes.NewReader(raw))
		if err != nil {
			return nil, "", fmt.Errorf("that PNG picture could not be read")
		}
		return img, "png", nil
	}
	if len(raw) >= 6 && (bytes.HasPrefix(raw, []byte("GIF87a")) || bytes.HasPrefix(raw, []byte("GIF89a"))) {
		cfg, err := gif.DecodeConfig(bytes.NewReader(raw))
		if err != nil {
			return nil, "", fmt.Errorf("that GIF picture could not be read")
		}
		if err := checkDimensions(cfg.Width, cfg.Height); err != nil {
			return nil, "", err
		}
		img, err := gif.Decode(bytes.NewReader(raw))
		if err != nil {
			return nil, "", fmt.Errorf("that GIF picture could not be read")
		}
		return img, "gif", nil
	}
	return nil, "", fmt.Errorf("please use a JPEG, PNG or GIF picture")
}

func encodeFitted(img image.Image, longSide, maxBytes, quality int) (Processed, error) {
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	if w < 1 || h < 1 {
		return Processed{}, fmt.Errorf("that picture has no size")
	}
	if w > 8000 || h > 8000 {
		return Processed{}, fmt.Errorf("that picture is too wide or tall to use safely")
	}
	fitted := img
	if w > longSide || h > longSide {
		fitted = scaleDown(img, longSide)
		b = fitted.Bounds()
		w, h = b.Dx(), b.Dy()
	}
	opaque := isOpaque(fitted)
	var out []byte
	var ctype string
	var err error
	if opaque {
		out, err = encodeJPEG(fitted, quality)
		ctype = "image/jpeg"
	} else {
		out, err = encodePNG(fitted)
		ctype = "image/png"
		if err == nil && len(out) > maxBytes {
			// Flatten transparency onto white and store as JPEG to stay small.
			out, err = encodeJPEG(flattenWhite(fitted), quality)
			ctype = "image/jpeg"
		}
	}
	if err != nil {
		return Processed{}, err
	}
	q := quality
	side := longSide
	for len(out) > maxBytes && (q > 42 || side > 480) {
		if q > 42 {
			q -= 8
		} else {
			side = side * 4 / 5
			if side < 480 {
				side = 480
			}
			fitted = scaleDown(img, side)
			b = fitted.Bounds()
			w, h = b.Dx(), b.Dy()
		}
		if ctype == "image/jpeg" || !opaque {
			src := fitted
			if !opaque {
				src = flattenWhite(fitted)
			}
			out, err = encodeJPEG(src, q)
			ctype = "image/jpeg"
		} else {
			out, err = encodeJPEG(fitted, q)
			ctype = "image/jpeg"
		}
		if err != nil {
			return Processed{}, err
		}
	}
	if len(out) > maxBytes {
		return Processed{}, fmt.Errorf("that picture could not be made small enough to store")
	}
	return Processed{Bytes: out, ContentType: ctype, Width: w, Height: h}, nil
}

func encodeJPEG(img image.Image, quality int) ([]byte, error) {
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: quality}); err != nil {
		return nil, fmt.Errorf("could not compress that picture")
	}
	return buf.Bytes(), nil
}

func encodePNG(img image.Image) ([]byte, error) {
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		return nil, fmt.Errorf("could not compress that picture")
	}
	return buf.Bytes(), nil
}

func isOpaque(img image.Image) bool {
	b := img.Bounds()
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			_, _, _, a := img.At(x, y).RGBA()
			if a < 0xffff {
				return false
			}
		}
	}
	return true
}

func flattenWhite(img image.Image) image.Image {
	b := img.Bounds()
	out := image.NewRGBA(b)
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			r, g, bl, a := img.At(x, y).RGBA()
			if a == 0 {
				out.Set(x, y, color.White)
				continue
			}
			// RGBA() values are already alpha-premultiplied, so compositing
			// over opaque white is src_premul + (1 - alpha).
			aa := float64(a) / 65535
			blend := func(c uint32) uint8 {
				v := float64(c)/65535 + (1 - aa)
				if v > 1 {
					v = 1
				}
				if v < 0 {
					v = 0
				}
				return uint8(v*255 + 0.5)
			}
			nr, ng, nb := blend(r), blend(g), blend(bl)
			out.Set(x, y, color.RGBA{R: nr, G: ng, B: nb, A: 255})
		}
	}
	return out
}

func scaleDown(src image.Image, longSide int) image.Image {
	b := src.Bounds()
	w, h := b.Dx(), b.Dy()
	if w <= longSide && h <= longSide {
		return src
	}
	nw, nh := w, h
	if w >= h {
		nw = longSide
		nh = h * longSide / w
	} else {
		nh = longSide
		nw = w * longSide / h
	}
	if nw < 1 {
		nw = 1
	}
	if nh < 1 {
		nh = 1
	}
	dst := image.NewRGBA(image.Rect(0, 0, nw, nh))
	for y := 0; y < nh; y++ {
		sy := b.Min.Y + y*h/nh
		for x := 0; x < nw; x++ {
			sx := b.Min.X + x*w/nw
			dst.Set(x, y, src.At(sx, sy))
		}
	}
	return dst
}

// LooksLikeRaster reports whether the bytes start like JPEG, PNG or GIF.
func LooksLikeRaster(raw []byte) bool {
	if len(raw) >= 3 && raw[0] == 0xff && raw[1] == 0xd8 && raw[2] == 0xff {
		return true
	}
	if len(raw) >= 8 && bytes.Equal(raw[:8], []byte{0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a}) {
		return true
	}
	if len(raw) >= 6 && (bytes.HasPrefix(raw, []byte("GIF87a")) || bytes.HasPrefix(raw, []byte("GIF89a"))) {
		return true
	}
	return false
}

// SafeContentType returns a stored content type or empty.
func SafeContentType(ct string) string {
	switch strings.ToLower(strings.TrimSpace(ct)) {
	case "image/jpeg", "image/jpg":
		return "image/jpeg"
	case "image/png":
		return "image/png"
	case "image/gif":
		return "image/gif"
	}
	return ""
}
