package pdf

import (
	"regexp"
	"strconv"
	"strings"
)

// Allowlisted template fonts. Names that people know from Word map onto the
// Liberation families the PDF renderer embeds. Existing templates that never
// set a font keep the current Liberation Sans appearance.
var fontAlias = map[string]string{
	"liberation sans":  "Liberation Sans",
	"arial":            "Liberation Sans",
	"helvetica":        "Liberation Sans",
	"calibri":          "Liberation Sans",
	"sans-serif":       "Liberation Sans",
	"liberation serif": "Liberation Serif",
	"times new roman":  "Liberation Serif",
	"times":            "Liberation Serif",
	"georgia":          "Liberation Serif",
	"cambria":          "Liberation Serif",
	"serif":            "Liberation Serif",
	"liberation mono":  "Liberation Mono",
	"courier new":      "Liberation Mono",
	"courier":          "Liberation Mono",
	"consolas":         "Liberation Mono",
	"monospace":        "Liberation Mono",
}

var namedColors = map[string]string{
	"black":      "#000000",
	"navy":       "#112034",
	"ink":        "#112034",
	"green":      "#017d47",
	"red":        "#b91c1c",
	"blue":       "#1d4ed8",
	"gray":       "#475569",
	"grey":       "#475569",
	"white":      "#ffffff",
	"maroon":     "#7f1d1d",
	"teal":       "#0f766e",
	"yellow":     "#fef08a",
	"lightgreen": "#bbf7d0",
	"lightblue":  "#bfdbfe",
	"pink":       "#fbcfe8",
	"orange":     "#fed7aa",
}

var (
	hexColorRe = regexp.MustCompile(`(?i)^#([0-9a-f]{3}|[0-9a-f]{6})$`)
	rgbColorRe = regexp.MustCompile(`(?i)^rgba?\(\s*(\d{1,3})\s*,\s*(\d{1,3})\s*,\s*(\d{1,3})(?:\s*,\s*[\d.]+)?\s*\)$`)
	sizeRe     = regexp.MustCompile(`(?i)^(\d+(?:\.\d+)?)(px|pt|em|rem)?$`)
	lineHRe    = regexp.MustCompile(`^(\d+(?:\.\d+)?)$`)
)

const (
	minFontPt     = 8.0
	maxFontPt     = 36.0
	minLineHeight = 1.0
	maxLineHeight = 2.5
)

// SafeFontFamily returns the canonical allowlisted family, or "".
func SafeFontFamily(raw string) string {
	s := strings.TrimSpace(raw)
	s = strings.Trim(s, `"'`)
	if i := strings.Index(s, ","); i >= 0 {
		s = strings.TrimSpace(s[:i])
		s = strings.Trim(s, `"'`)
	}
	return fontAlias[strings.ToLower(s)]
}

// SafeFontSize returns a bounded size in pt as a CSS value like "12pt", or "".
func SafeFontSize(raw string) string {
	s := strings.TrimSpace(strings.ToLower(raw))
	m := sizeRe.FindStringSubmatch(s)
	if m == nil {
		return ""
	}
	n, err := strconv.ParseFloat(m[1], 64)
	if err != nil {
		return ""
	}
	unit := m[2]
	pt := n
	switch unit {
	case "", "pt":
		pt = n
	case "px":
		pt = n * 72 / 96
	case "em", "rem":
		pt = n * 12
	}
	if pt < minFontPt-0.05 || pt > maxFontPt+0.05 {
		return ""
	}
	if pt == float64(int(pt)) {
		return strconv.Itoa(int(pt)) + "pt"
	}
	return strconv.FormatFloat(pt, 'f', 1, 64) + "pt"
}

func FontSizePt(safe string) float64 {
	s := strings.TrimSuffix(strings.TrimSpace(safe), "pt")
	n, err := strconv.ParseFloat(s, 64)
	if err != nil || n <= 0 {
		return 0
	}
	return n
}

// SafeColor returns a #rrggbb colour, or "".
func SafeColor(raw string) string {
	s := strings.TrimSpace(strings.ToLower(raw))
	if s == "" || s == "transparent" || s == "none" || strings.Contains(s, "url(") || strings.Contains(s, "expression") {
		return ""
	}
	if named, ok := namedColors[s]; ok {
		return named
	}
	if hexColorRe.MatchString(s) {
		h := strings.TrimPrefix(s, "#")
		if len(h) == 3 {
			return "#" + string([]byte{h[0], h[0], h[1], h[1], h[2], h[2]})
		}
		return "#" + h
	}
	if m := rgbColorRe.FindStringSubmatch(s); m != nil {
		r, _ := strconv.Atoi(m[1])
		g, _ := strconv.Atoi(m[2])
		b, _ := strconv.Atoi(m[3])
		if r > 255 || g > 255 || b > 255 {
			return ""
		}
		return "#" + hex2(r) + hex2(g) + hex2(b)
	}
	return ""
}

// SafeLineHeight returns a bounded unitless line-height between 1.0 and 2.5, or "".
func SafeLineHeight(raw string) string {
	s := strings.TrimSpace(raw)
	if !lineHRe.MatchString(s) {
		return ""
	}
	n, err := strconv.ParseFloat(s, 64)
	if err != nil || n < minLineHeight || n > maxLineHeight {
		return ""
	}
	if n == float64(int(n)) {
		return strconv.Itoa(int(n))
	}
	return strings.TrimRight(strings.TrimRight(strconv.FormatFloat(n, 'f', 2, 64), "0"), ".")
}

func LineHeightVal(safe string) float64 {
	n, err := strconv.ParseFloat(strings.TrimSpace(safe), 64)
	if err != nil || n < minLineHeight || n > maxLineHeight {
		return 0
	}
	return n
}

func SafePageBreak(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "always", "page":
		return "always"
	}
	return ""
}

func hex2(n int) string {
	const digits = "0123456789abcdef"
	return string([]byte{digits[n/16], digits[n%16]})
}

func ColorRGB(safe string) (int, int, int, bool) {
	if len(safe) != 7 || safe[0] != '#' {
		return 0, 0, 0, false
	}
	r, err1 := strconv.ParseInt(safe[1:3], 16, 0)
	g, err2 := strconv.ParseInt(safe[3:5], 16, 0)
	b, err3 := strconv.ParseInt(safe[5:7], 16, 0)
	if err1 != nil || err2 != nil || err3 != nil {
		return 0, 0, 0, false
	}
	return int(r), int(g), int(b), true
}

type safeStyle struct {
	Align      string
	Font       string
	Size       string
	Color      string
	BgColor    string
	LineHeight string
	PageBreak  string
	IndentPx   float64
}

func parseSafeStyle(styleVal string, alignable bool) safeStyle {
	var out safeStyle
	for _, decl := range strings.Split(styleVal, ";") {
		parts := strings.SplitN(decl, ":", 2)
		if len(parts) != 2 {
			continue
		}
		prop := strings.ToLower(strings.TrimSpace(parts[0]))
		val := strings.TrimSpace(parts[1])
		switch prop {
		case "text-align":
			if alignable {
				out.Align = normalizeSafeAlign(val)
			}
		case "font-family":
			out.Font = SafeFontFamily(val)
		case "font-size":
			out.Size = SafeFontSize(val)
		case "color":
			out.Color = SafeColor(val)
		case "background-color":
			out.BgColor = SafeColor(val)
		case "line-height":
			if alignable {
				out.LineHeight = SafeLineHeight(val)
			}
		case "page-break-before", "break-before":
			out.PageBreak = SafePageBreak(val)
		case "margin-left":
			if alignable {
				out.IndentPx = safeIndentPx(val)
			}
		}
	}
	return out
}

func (s safeStyle) css() string {
	var parts []string
	if s.Align != "" {
		parts = append(parts, "text-align: "+s.Align)
	}
	if s.Font != "" {
		parts = append(parts, "font-family: "+s.Font)
	}
	if s.Size != "" {
		parts = append(parts, "font-size: "+s.Size)
	}
	if s.Color != "" {
		parts = append(parts, "color: "+s.Color)
	}
	if s.BgColor != "" {
		parts = append(parts, "background-color: "+s.BgColor)
	}
	if s.LineHeight != "" {
		parts = append(parts, "line-height: "+s.LineHeight)
	}
	if s.PageBreak != "" {
		parts = append(parts, "page-break-before: "+s.PageBreak)
	}
	if s.IndentPx > 0 {
		parts = append(parts, "margin-left: "+strconv.Itoa(int(s.IndentPx))+"px")
	}
	return strings.Join(parts, "; ")
}

func fontFamilyForPDF(canonical string) string {
	switch canonical {
	case "Liberation Serif":
		return fontFamilySerif
	case "Liberation Mono":
		return fontFamilyMono
	default:
		return fontFamilySans
	}
}

func safeIndentPx(val string) float64 {
	v := strings.ToLower(strings.TrimSpace(val))
	if !strings.HasSuffix(v, "px") {
		return 0
	}
	n, err := strconv.ParseFloat(strings.TrimSpace(strings.TrimSuffix(v, "px")), 64)
	if err != nil || n <= 0 {
		return 0
	}
	if n > 120 {
		n = 120
	}
	return float64(int(n + 0.5))
}
