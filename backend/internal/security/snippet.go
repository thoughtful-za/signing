package security

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/jpeg"
	"strings"

	"golang.org/x/image/font"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/math/fixed"

	"github.com/thoughtful-za/signing/internal/clients"
	"github.com/thoughtful-za/signing/internal/pdf"
	"github.com/thoughtful-za/signing/internal/store"
)

const (
	snippetWidth  = 1200
	snippetHeight = 628
	snippetMaxKB  = 180
)

var (
	colPaper  = color.RGBA{R: 255, G: 255, B: 255, A: 255}
	colInk    = color.RGBA{R: 17, G: 32, B: 52, A: 255}
	colMuted  = color.RGBA{R: 82, G: 96, B: 122, A: 255}
	colBanner = color.RGBA{R: 17, G: 32, B: 52, A: 255}
	colWhite  = color.RGBA{R: 255, G: 255, B: 255, A: 255}
	colHi     = color.RGBA{R: 254, G: 240, B: 138, A: 255}
	colUsual  = color.RGBA{R: 220, G: 252, B: 231, A: 255}
	colLine   = color.RGBA{R: 227, G: 232, B: 239, A: 255}
)

// RenderSnippet draws a 1200x628 JPEG of the flagged wording.
func RenderSnippet(alert store.SecurityAlert) ([]byte, error) {
	img := image.NewRGBA(image.Rect(0, 0, snippetWidth, snippetHeight))
	draw.Draw(img, img.Bounds(), &image.Uniform{C: colPaper}, image.Point{}, draw.Src)
	draw.Draw(img, image.Rect(0, 0, snippetWidth, 88), &image.Uniform{C: colBanner}, image.Point{}, draw.Src)

	regular, err := loadFace(pdf.SansRegular(), 28)
	if err != nil {
		return nil, err
	}
	bold, err := loadFace(pdf.SansBold(), 32)
	if err != nil {
		_ = regular.Close()
		return nil, err
	}
	small, err := loadFace(pdf.SansRegular(), 22)
	if err != nil {
		_ = regular.Close()
		_ = bold.Close()
		return nil, err
	}
	defer regular.Close()
	defer bold.Close()
	defer small.Close()

	label := "Security found something unusual"
	if len(alert.Findings) > 0 && strings.TrimSpace(alert.Findings[0].Why) != "" {
		label = clipRunes(oneLine(alert.Findings[0].Why), 70)
	}
	for size := 32.0; size > 18 && textWidth(bold, label) > snippetWidth-72; size -= 2 {
		_ = bold.Close()
		bold, err = loadFace(pdf.SansBold(), size)
		if err != nil {
			return nil, err
		}
	}
	if textWidth(bold, label) > snippetWidth-72 {
		label = clipRunes(label, 60) + "..."
	}
	drawText(img, bold, 36, 56, colWhite, label)

	y := 130
	if len(alert.Findings) == 0 {
		drawText(img, regular, 36, y, colInk, "A package was flagged. Open the alert for details.")
	}
	for i, f := range alert.Findings {
		if i >= 2 {
			break
		}
		block := f.Block
		if block == "" {
			block = "Wording"
		}
		drawText(img, small, 36, y, colMuted, "Block: "+clipRunes(block, 50))
		y += 36
		surround := scrubText(f.Surrounding)
		value := scrubText(f.Value)
		if sensitiveLabel(f.Block) {
			value = maskLabelled(value)
		}
		if looksLikeSecret(value) {
			value = "••••"
		}
		if surround == "" {
			surround = value
		}
		y = drawWrappedHighlight(img, regular, 36, y, surround, value)
		if strings.TrimSpace(f.Usual) != "" {
			y += 12
			usual := scrubText(f.Usual)
			draw.Draw(img, image.Rect(36, y-24, 1164, y+16), &image.Uniform{C: colUsual}, image.Point{}, draw.Src)
			drawText(img, small, 48, y, colInk, "Usual on this template: "+clipRunes(usual, 70))
			y += 40
		}
		y += 28
		if y > 560 {
			break
		}
	}
	draw.Draw(img, image.Rect(36, 590, 1164, 592), &image.Uniform{C: colLine}, image.Point{}, draw.Src)
	drawText(img, small, 36, 616, colMuted, "Signing.co.za Security")

	var buf bytes.Buffer
	quality := 72
	for quality >= 40 {
		buf.Reset()
		if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: quality}); err != nil {
			return nil, err
		}
		if buf.Len() <= snippetMaxKB*1024 {
			return buf.Bytes(), nil
		}
		quality -= 8
	}
	return buf.Bytes(), nil
}

func loadFace(ttf []byte, size float64) (font.Face, error) {
	parsed, err := opentype.Parse(ttf)
	if err != nil {
		return nil, err
	}
	return opentype.NewFace(parsed, &opentype.FaceOptions{Size: size, DPI: 72, Hinting: font.HintingFull})
}

func drawText(img *image.RGBA, face font.Face, x, y int, c color.Color, text string) {
	d := &font.Drawer{Dst: img, Src: image.NewUniform(c), Face: face, Dot: fixed.P(x, y)}
	d.DrawString(text)
}

func drawWrappedHighlight(img *image.RGBA, face font.Face, x, y int, surround, value string) int {
	surround = clipRunes(surround, 280)
	value = strings.TrimSpace(value)
	lines := wrapText(face, surround, 1100)
	if len(lines) > 6 {
		lines = lines[:6]
	}
	for _, line := range lines {
		if value != "" && strings.Contains(line, value) {
			before, after, _ := strings.Cut(line, value)
			bx := x + textWidth(face, before)
			vw := textWidth(face, value)
			draw.Draw(img, image.Rect(bx-4, y-26, bx+vw+4, y+8), &image.Uniform{C: colHi}, image.Point{}, draw.Src)
			_ = after
		}
		drawText(img, face, x, y, colInk, line)
		y += 36
	}
	return y
}

func wrapText(face font.Face, text string, maxW int) []string {
	words := strings.Fields(text)
	if len(words) == 0 {
		return nil
	}
	var lines []string
	cur := words[0]
	for _, w := range words[1:] {
		try := cur + " " + w
		if textWidth(face, try) <= maxW {
			cur = try
			continue
		}
		lines = append(lines, cur)
		cur = w
	}
	lines = append(lines, cur)
	return lines
}

func textWidth(face font.Face, s string) int {
	d := &font.Drawer{Face: face}
	return d.MeasureString(s).Ceil()
}

func snippetBlobKey(businessID, alertID string) string {
	return fmt.Sprintf("security-snippets/%s/%s.jpg", businessID, alertID)
}

func sensitiveLabel(label string) bool {
	return clients.IsSensitiveField("", label, "")
}

func maskLabelled(s string) string {
	if strings.TrimSpace(s) == "" {
		return s
	}
	return clients.MaskSensitiveValue(s)
}
