package pdf

import (
	"math"
	"regexp"
	"strconv"
	"strings"

	"github.com/thoughtful-za/signing/internal/store"
	"golang.org/x/net/html"
)

// Mark sizes in millimetres for the current renderer. Signature blocks are
// larger than initials blocks. Footer initials stay small enough for the
// footer band on every page.
const (
	SignatureMarkWMm      = 72.0
	SignatureMarkHMm      = 28.0
	InitialsMarkWMm       = 40.0
	InitialsMarkHMm       = 18.0
	FooterInitialsMarkWMm = 32.0
	FooterInitialsMarkHMm = 12.0
)

// MarkLayoutRendererVersion is the renderer version from which signature and
// initials blocks use the larger signing-area sizes, honour free placement,
// and draw initials blocks that sit in the footer on every page. Older
// packages keep the earlier inline boxes and corner page initials.
const MarkLayoutRendererVersion = 5

// MarkLayoutFor reports whether a package snapshot uses the larger mark boxes,
// free placement and footer initials blocks.
func MarkLayoutFor(rendererVersion int) bool {
	return rendererVersion >= MarkLayoutRendererVersion
}

// MarkPlace is a free placement of a signature or initials block, stored as
// millimetre offsets from the block's inline anchor.
type MarkPlace struct {
	Placed bool
	Dx     float64
	Dy     float64
}

func MarkSizeMm(fieldType string, footer bool) (w, h float64) {
	if fieldType == store.FieldInitials {
		if footer {
			return FooterInitialsMarkWMm, FooterInitialsMarkHMm
		}
		return InitialsMarkWMm, InitialsMarkHMm
	}
	return SignatureMarkWMm, SignatureMarkHMm
}

func clampPlace(n float64) float64 {
	if math.IsNaN(n) || math.IsInf(n, 0) {
		return 0
	}
	n = math.Round(n*100) / 100
	if n > 200 {
		return 200
	}
	if n < -200 {
		return -200
	}
	return n
}

func parsePlaceNumber(s string) float64 {
	n, err := strconv.ParseFloat(strings.TrimSpace(s), 64)
	if err != nil {
		return 0
	}
	return clampPlace(n)
}

func attrMap(n *html.Node) map[string]string {
	out := map[string]string{}
	if n == nil {
		return out
	}
	for _, a := range n.Attr {
		out[strings.ToLower(a.Key)] = a.Val
	}
	return out
}

func placeFromAttrs(attrs map[string]string) MarkPlace {
	placed := attrs["data-placed"] == "1" || strings.EqualFold(attrs["data-placed"], "true")
	if !placed {
		return MarkPlace{}
	}
	return MarkPlace{Placed: true, Dx: parsePlaceNumber(attrs["data-dx"]), Dy: parsePlaceNumber(attrs["data-dy"])}
}

var placeSpanRe = regexp.MustCompile(`(?is)<(span|div)\b([^>]*\bdata-field(?:-id)?=["']([A-Za-z0-9_.:-]+)["'][^>]*)>`)

// PlacementFromHTML reads free placement for one field from template HTML.
func PlacementFromHTML(raw, fieldID string) MarkPlace {
	if strings.TrimSpace(raw) == "" || fieldID == "" {
		return MarkPlace{}
	}
	for _, m := range placeSpanRe.FindAllStringSubmatch(raw, -1) {
		if len(m) < 4 || m[3] != fieldID {
			continue
		}
		attrs := m[2]
		if !regexp.MustCompile(`(?i)\bdata-placed\s*=\s*["']?(?:1|true)`).MatchString(attrs) {
			continue
		}
		dx, dy := 0.0, 0.0
		if d := regexp.MustCompile(`(?i)data-dx\s*=\s*["']?(-?[\d.]+)`).FindStringSubmatch(attrs); len(d) > 1 {
			dx = parsePlaceNumber(d[1])
		}
		if d := regexp.MustCompile(`(?i)data-dy\s*=\s*["']?(-?[\d.]+)`).FindStringSubmatch(attrs); len(d) > 1 {
			dy = parsePlaceNumber(d[1])
		}
		return MarkPlace{Placed: true, Dx: dx, Dy: dy}
	}
	return MarkPlace{}
}

func htmlHasFieldID(raw, id string) bool {
	if raw == "" || id == "" {
		return false
	}
	esc := regexp.QuoteMeta(id)
	if regexp.MustCompile(`\{\{\s*` + esc + `\s*\}\}|\[\[\s*` + esc + `\s*\]\]`).MatchString(raw) {
		return true
	}
	return regexp.MustCompile(`(?i)data-field(?:-id)?\s*=\s*["']` + esc + `["']`).MatchString(raw)
}

// FooterMarkIDs returns signature and initials field ids that appear in footer HTML.
func FooterMarkIDs(footerHTML string, fields []store.Field) []string {
	var ids []string
	seen := map[string]bool{}
	for _, f := range fields {
		if f.Type != store.FieldSignature && f.Type != store.FieldInitials {
			continue
		}
		if htmlHasFieldID(footerHTML, f.ID) && !seen[f.ID] {
			ids = append(ids, f.ID)
			seen[f.ID] = true
		}
	}
	return ids
}

// FooterHasClientInitials reports whether the footer already places a client
// initials block, so the corner "initials on every page" stamp would duplicate it.
func FooterHasClientInitials(footerHTML string, fields []store.Field) bool {
	for _, f := range fields {
		if f.Type != store.FieldInitials {
			continue
		}
		if strings.EqualFold(strings.TrimSpace(f.Party), "company") {
			continue
		}
		if htmlHasFieldID(footerHTML, f.ID) {
			return true
		}
	}
	return false
}

// ApplyFieldPlacement copies HTML placement onto the field list, and wraps
// plain tokens when the field itself carries placement.
func ApplyFieldPlacement(header, body, footer string, fields []store.Field) (string, string, string, []store.Field) {
	out := make([]store.Field, len(fields))
	copy(out, fields)
	parts := []string{header, body, footer}
	for i := range out {
		f := &out[i]
		if f.Type != store.FieldSignature && f.Type != store.FieldInitials {
			f.Placed = false
			f.PlaceDx = 0
			f.PlaceDy = 0
			continue
		}
		found := MarkPlace{}
		for _, p := range parts {
			if pl := PlacementFromHTML(p, f.ID); pl.Placed {
				found = pl
				break
			}
		}
		if found.Placed {
			f.Placed = true
			f.PlaceDx = found.Dx
			f.PlaceDy = found.Dy
			continue
		}
		if f.Placed {
			wrap := placedTokenHTML(f.ID, MarkPlace{Placed: true, Dx: clampPlace(f.PlaceDx), Dy: clampPlace(f.PlaceDy)})
			header = wrapPlainToken(header, f.ID, wrap)
			body = wrapPlainToken(body, f.ID, wrap)
			footer = wrapPlainToken(footer, f.ID, wrap)
			f.PlaceDx = clampPlace(f.PlaceDx)
			f.PlaceDy = clampPlace(f.PlaceDy)
			continue
		}
		f.Placed = false
		f.PlaceDx = 0
		f.PlaceDy = 0
	}
	return header, body, footer, out
}

func placedTokenHTML(id string, p MarkPlace) string {
	return `<span data-field="` + html.EscapeString(id) + `" data-placed="1" data-dx="` + strconv.FormatFloat(p.Dx, 'f', 2, 64) + `" data-dy="` + strconv.FormatFloat(p.Dy, 'f', 2, 64) + `">{{` + html.EscapeString(id) + `}}</span>`
}

func wrapPlainToken(htmlPart, id, wrap string) string {
	if PlacementFromHTML(htmlPart, id).Placed {
		return htmlPart
	}
	htmlPart = strings.ReplaceAll(htmlPart, "{{"+id+"}}", wrap)
	htmlPart = strings.ReplaceAll(htmlPart, "[["+id+"]]", wrap)
	return htmlPart
}

func stripFooterMarkTokens(raw string, fields []store.Field) string {
	out := raw
	for _, id := range FooterMarkIDs(raw, fields) {
		out = strings.ReplaceAll(out, "{{"+id+"}}", "")
		out = strings.ReplaceAll(out, "[["+id+"]]", "")
		out = placeSpanRe.ReplaceAllStringFunc(out, func(m string) string {
			if strings.Contains(m, `"`+id+`"`) || strings.Contains(m, `'`+id+`'`) {
				return ""
			}
			return m
		})
	}
	return out
}

func clampBox(x, y, w, h, left, top, right, bottom float64) (float64, float64) {
	maxX := right - w
	if maxX < left {
		maxX = left
	}
	maxY := bottom - h
	if maxY < top {
		maxY = top
	}
	if x < left {
		x = left
	}
	if x > maxX {
		x = maxX
	}
	if y < top {
		y = top
	}
	if y > maxY {
		y = maxY
	}
	return x, y
}
