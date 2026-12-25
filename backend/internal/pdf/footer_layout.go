package pdf

import (
	"fmt"
	"regexp"
	"strings"

	"github.com/go-pdf/fpdf"
)

// Footer layout constants (mm), matching the original single-line footer.
const (
	footerFontSize      = 8.5
	footerMinFontSize   = 7.0
	footerTextY         = pageHeightA4 - 15 // 282: top of the single-line footer cell
	footerBottomLimit   = 293.0             // lowest allowed bottom of footer glyphs
	footerRuleTextGap   = 1.2               // minimum gap between the separator line and the first footer line cell
	footerInitialsInset = 50.0              // width lost when corner initials sit bottom-left or bottom-right
	footerMaxExtra      = 45.0              // most extra room a tall footer may reserve from the body
	footerMeasureNB     = "8888"            // {nb} is replaced after layout; 4 digits covers up to 9999 pages
)

const footerRuleY = pageHeightA4 - 20 // 277: separator line above the footer

var pageLabelRe = regexp.MustCompile(`Page \d+ of \{nb\}`)

// docFooterLayout is the footer plan for one document, shared by every page of
// that document and by the frozen and finished renders.
type docFooterLayout struct {
	narrow     bool    // document stamps initials bottom-left or bottom-right on some page
	fontSize   float64 // font size used when the footer has to wrap
	lineH      float64
	worstLines int
	extra      float64 // extra room reserved above the normal footer band
	firstTop   float64 // top of the first wrapped line
	ruleY      float64
	breakAt    float64 // body break trigger for this document
}

func ptToMM(pt float64) float64 { return pt * 25.4 / 72.0 }

func footerLineHeight(size float64) float64 { return ptToMM(size) * 1.35 }

// glyphBottom estimates the lowest ink of a line drawn with CellFormat.
func glyphBottom(top, cellH, size float64) float64 {
	fmm := ptToMM(size)
	baseline := top + 0.5*cellH + 0.3*fmm
	return baseline + 0.3*fmm
}

func footerNarrowForDoc(d DocumentInput) bool {
	if !d.RequireInitialsEveryPage {
		return false
	}
	corner := strings.ToLower(strings.TrimSpace(d.InitialsCorner))
	if corner == "" {
		corner = "bottom-right"
	}
	return corner == "bottom-left" || corner == "bottom-right"
}

// measureFooterWidth returns the width the text will occupy once {nb} is
// replaced: the wider of the literal "{nb}" and a 4-digit page count.
func measureFooterWidth(doc *fpdf.Fpdf, s string) float64 {
	literal := doc.GetStringWidth(s)
	replaced := doc.GetStringWidth(strings.ReplaceAll(s, "{nb}", footerMeasureNB))
	if replaced > literal {
		return replaced
	}
	return literal
}

// drawnFooterWidth is the width fpdf uses to place the text before {nb} is replaced.
func drawnFooterWidth(doc *fpdf.Fpdf, s string) float64 {
	return doc.GetStringWidth(s)
}

// footerFitsOneLine reports whether the footer, placed exactly as the original
// single CellFormat did, stays inside its slot [fx, fx+fw].
func footerFitsOneLine(doc *fpdf.Fpdf, label, align string, fx, fw float64) bool {
	w := drawnFooterWidth(doc, label)
	if r := measureFooterWidth(doc, label); r > w {
		// 4-digit totals grow to the right from the same start for left and
		// centre alignment; right alignment starts further left instead.
		if align != "R" {
			w = r
		}
	}
	cm := doc.GetCellMargin()
	var left, right float64
	switch align {
	case "R":
		right = fx + fw - cm
		left = right - w
	case "L":
		left = fx + cm
		right = left + w
	default:
		left = fx + (fw-w)/2
		right = left + w
	}
	const eps = 0.01
	return left >= fx-eps && right <= fx+fw+eps
}

// wrapFooterText wraps text into lines no wider than maxW. The page label
// "Page N of {nb}" is kept whole. Words wider than a line are split by rune.
func wrapFooterText(doc *fpdf.Fpdf, text string, maxW float64) []string {
	protected := pageLabelRe.ReplaceAllStringFunc(text, func(m string) string {
		return strings.ReplaceAll(m, " ", "\x00")
	})
	width := func(s string) float64 {
		return measureFooterWidth(doc, strings.ReplaceAll(s, "\x00", " "))
	}
	restore := func(s string) string { return strings.ReplaceAll(s, "\x00", " ") }

	words := strings.Fields(protected)
	var lines []string
	cur := ""
	flush := func() {
		if cur != "" {
			lines = append(lines, restore(strings.TrimSpace(cur)))
			cur = ""
		}
	}
	splitLong := func(word string) {
		var piece []rune
		for _, r := range word {
			next := string(append(append([]rune{}, piece...), r))
			if len(piece) > 0 && width(next) > maxW {
				lines = append(lines, restore(string(piece)))
				piece = []rune{r}
				continue
			}
			piece = append(piece, r)
		}
		cur = string(piece)
	}
	for _, w := range words {
		cand := w
		if cur != "" {
			cand = cur + " " + w
		}
		if width(cand) <= maxW {
			cur = cand
			continue
		}
		flush()
		if width(w) <= maxW {
			cur = w
			continue
		}
		splitLong(w)
	}
	flush()
	if len(lines) == 0 {
		lines = []string{""}
	}
	return lines
}

func footerSlotWidth(narrow bool) float64 {
	if narrow {
		return contentWidthA4 - footerInitialsInset
	}
	return contentWidthA4
}

// fitsFooterBand reports whether n wrapped lines at size fit in the normal
// footer band, and where the first line should start.
func fitsFooterBand(size float64, lines int) (float64, bool) {
	lineH := footerLineHeight(size)
	top := footerTextY
	lastTop := top + float64(lines-1)*lineH
	if glyphBottom(lastTop, lineH, size) <= footerBottomLimit {
		return top, true
	}
	shift := glyphBottom(lastTop, lineH, size) - footerBottomLimit
	top -= shift
	if top >= footerRuleY+footerRuleTextGap {
		return top, true
	}
	return 0, false
}

// planDocFooter decides font size, line placement and reserved room for one document.
func planDocFooter(doc *fpdf.Fpdf, title, raw string, narrow bool) (docFooterLayout, error) {
	lay := docFooterLayout{
		narrow:     narrow,
		fontSize:   footerFontSize,
		lineH:      footerLineHeight(footerFontSize),
		worstLines: 1,
		ruleY:      footerRuleY,
		firstTop:   footerTextY,
		breakAt:    breakTriggerA4,
	}
	slot := footerSlotWidth(narrow)
	maxW := slot - 2*doc.GetCellMargin()
	worst := formatFooterText(raw, 8888)

	doc.SetFont(fontFamilySans, "", footerFontSize)
	if measureFooterWidth(doc, worst) <= slot-doc.GetCellMargin() {
		return lay, nil
	}

	for _, size := range []float64{8.5, 8.0, 7.5, 7.0} {
		doc.SetFont(fontFamilySans, "", size)
		n := len(wrapFooterText(doc, worst, maxW))
		if top, ok := fitsFooterBand(size, n); ok {
			lay.fontSize = size
			lay.lineH = footerLineHeight(size)
			lay.worstLines = n
			lay.firstTop = top
			return lay, nil
		}
	}

	// Still too tall at the smallest readable size: reserve extra room.
	size := footerMinFontSize
	doc.SetFont(fontFamilySans, "", size)
	n := len(wrapFooterText(doc, worst, maxW))
	lineH := footerLineHeight(size)
	firstTop := footerRuleY + footerRuleTextGap
	lastGlyph := glyphBottom(firstTop+float64(n-1)*lineH, lineH, size)
	extra := lastGlyph - footerBottomLimit + 0.2
	if extra > footerMaxExtra {
		return lay, fmt.Errorf("footer in %q is too long to fit on the page; shorten the footer text", title)
	}
	if extra < 0 {
		extra = 0
	}
	lay.fontSize = size
	lay.lineH = lineH
	lay.worstLines = n
	lay.extra = extra
	lay.ruleY = footerRuleY - extra
	lay.firstTop = lay.ruleY + footerRuleTextGap
	lay.breakAt = breakTriggerA4 - extra
	return lay, nil
}
