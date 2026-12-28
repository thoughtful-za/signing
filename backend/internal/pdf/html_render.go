package pdf

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"github.com/go-pdf/fpdf"
	"github.com/thoughtful-za/signing/internal/store"
	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

var unsupportedRenderTags = map[string]bool{
	"svg": true, "canvas": true, "iframe": true,
	"object": true, "embed": true, "video": true, "audio": true,
	"form": true, "math": true, "applet": true, "picture": true,
}

// Matches both {{fieldId}} and [[fieldId]] token styles.
var placeholderRe = regexp.MustCompile("(?:" + "\\{\\{\\s*([A-Za-z0-9_.-]+)\\s*\\}\\}" + "|" + "\\[\\[\\s*([A-Za-z0-9_.-]+)\\s*\\]\\]" + ")")

type textStyle struct {
	bold       bool
	italic     bool
	underline  bool
	strike     bool
	mono       bool
	family     string
	size       float64
	r, g, b    int
	hasBg      bool
	bgR, bgG, bgB int
	lineHeight float64
}

type textRun struct {
	text  string
	style textStyle
	// paraSep marks, for the shared template preview only, where one block
	// (paragraph, div, list item) ends and the next begins inside a table
	// cell. It has no text and is never drawn.
	paraSep bool

	// listIndent is how far, in mm, the text of a list item inside a table
	// cell is moved right, so wrapped lines line up under the item text.
	listIndent float64
	// listMark, when set, marks the start of a list item inside a table cell.
	// It has no text of its own; listMarker is the bullet or number drawn to
	// the left of the item's first line.
	listMark   bool
	listMarker string

	// anchorField is a placed signature or initials anchor. It has no width.
	anchorField string
	anchorDx    float64
	anchorDy    float64
}

// inlineItem is either a normal styled text run or a recognised field marker.
type inlineItem struct {
	run     textRun
	fieldID string // non-empty when this item is a known field token
	placed  bool
	dx, dy  float64
}

type htmlRenderer struct {
	doc                   *fpdf.Fpdf
	docTitle              string
	fieldsByID            map[string]store.Field
	fieldLabels           map[string]string
	fieldValues           map[string]string
	renderedInline        map[string]bool
	drawInlineMark        func(fieldID string)
	drawPlacedMark        func(fieldID string, x, y float64)
	estimateMarkBoxHeight func(fieldID string) float64
	markLayout            bool
	floatMarks            bool
	drawCellMark          func(fieldID string, x, y, w, h float64)
	leftMargin            float64
	rightMargin           float64
	contentWidth          float64
	breakTrigger          float64
	wrapLines             *[][]textRun
	wrapCur               *[]textRun
	wrapW                 *float64

	// breaks, when set (shared template preview only), notes for each drawn
	// line whether the line ended at a real break from the template (a <br>,
	// the end of a paragraph, list item or cell) or only because the column
	// was full. It never changes what is drawn.
	breaks *breakRecorder

	// cellBlocksOnNewLines, when set, starts each separate block (paragraph,
	// div, list item, heading) inside a table cell on its own line. Without
	// it, those blocks are drawn run together, which is the layout of
	// packages sent before this option existed.
	cellBlocksOnNewLines bool

	// cellListMarkers, when set, draws the bullets and numbers of lists
	// inside table cells, with the same hanging indent as lists outside
	// tables. It is only set together with cellBlocksOnNewLines.
	cellListMarkers bool
	// keepIndent applies paragraph margin-left. Off for packages sent before indent existed.
	keepIndent bool

	// pictures holds stored template pictures keyed by id. Nil means pictures
	// are skipped, which is the layout of packages sent before pictures existed.
	pictures map[string]PictureAsset
	// drawnPics, when set, records where pictures were drawn for the preview.
	drawnPics *[]drawnPicture
	drawPictures bool
}

// breakRecorder collects the line breaks decided while the PDF is drawn.
type breakRecorder struct {
	hard  map[*textRun]bool // keyed by the first run of a wrapped line
	drawn []drawnLine
}

// drawnLine is one line of text as drawn, in drawing order.
type drawnLine struct {
	page  int
	texts []string
	hard  bool
	known bool
	// paraAt holds rune offsets, in the line's joined text, where a new
	// block starts inside a table cell. An offset equal to the line length
	// means the line ends where a block ends.
	paraAt []int
}

func (r *htmlRenderer) noteDrawn(line []textRun, known bool) {
	if r.breaks == nil {
		return
	}
	d := drawnLine{page: r.doc.PageNo(), known: known, hard: true}
	runes := 0
	pendingSep := false
	for _, run := range line {
		if run.paraSep {
			pendingSep = true
			continue
		}
		if run.listMark {
			d.texts = append(d.texts, run.listMarker)
			continue
		}
		if run.text != "" {
			if pendingSep && runes > 0 {
				d.paraAt = append(d.paraAt, runes)
			}
			pendingSep = false
			d.texts = append(d.texts, run.text)
			runes += len([]rune(run.text))
		}
	}
	if pendingSep && runes > 0 {
		// The block ended at the end of this line.
		d.paraAt = append(d.paraAt, runes)
	}
	if len(d.texts) == 0 {
		return
	}
	if known {
		first := 0
		for first < len(line) && line[first].paraSep {
			first++
		}
		if first < len(line) {
			if h, ok := r.breaks.hard[&line[first]]; ok {
				d.hard = h
			}
		}
	}
	r.breaks.drawn = append(r.breaks.drawn, d)
}

func validateHTMLNodes(nodes []*html.Node, docTitle string) error {
	var walk func(*html.Node) error
	walk = func(n *html.Node) error {
		if n.Type == html.ElementNode {
			tag := strings.ToLower(n.Data)
			if unsupportedRenderTags[tag] {
				return fmt.Errorf("template %q contains unsupported <%s> content that cannot be rendered into the PDF; remove it and try again", docTitle, tag)
			}
			if tag == "img" {
				if _, ok := pictureRefFromNode(n); !ok {
					return fmt.Errorf("template %q contains a picture that cannot be used. Add pictures with Add picture, and do not use a web address", docTitle)
				}
			}
			if tag == "script" || tag == "style" {
				return nil
			}
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			if err := walk(c); err != nil {
				return err
			}
		}
		return nil
	}
	for _, n := range nodes {
		if err := walk(n); err != nil {
			return err
		}
	}
	return nil
}

func parseHTMLFragment(raw string) ([]*html.Node, error) {
	root := &html.Node{Type: html.ElementNode, DataAtom: atom.Div, Data: "div"}
	return html.ParseFragment(strings.NewReader(raw), root)
}

func isHeaderFooterBreakTag(tag string) bool {
	switch tag {
	case "p", "div", "section", "article", "header", "footer", "main",
		"h1", "h2", "h3", "h4", "h5", "h6", "li", "tr", "br", "hr":
		return true
	}
	return false
}

// extractHeaderFooterLines splits block elements (h1..h6, p, div, br, etc.)
// into distinct non-empty trimmed lines so adjacent blocks never run together.
func resolveTokensInString(s string, knownFields map[string]bool, fieldValues map[string]string) string {
	if len(knownFields) == 0 {
		return s
	}
	return placeholderRe.ReplaceAllStringFunc(s, func(match string) string {
		sub := placeholderRe.FindStringSubmatch(match)
		fid := ""
		if len(sub) > 1 && sub[1] != "" {
			fid = sub[1]
		} else if len(sub) > 2 && sub[2] != "" {
			fid = sub[2]
		}
		if knownFields[fid] {
			return strings.TrimSpace(fieldValues[fid])
		}
		return match
	})
}

func extractHeaderFooterLines(raw string, knownFields map[string]bool, fieldValues map[string]string) ([]string, error) {
	if strings.TrimSpace(raw) == "" {
		return nil, nil
	}
	nodes, err := parseHTMLFragment(raw)
	if err != nil {
		return nil, err
	}
	var lines []string
	var cur strings.Builder
	flush := func() {
		s := strings.Join(strings.Fields(cur.String()), " ")
		if s != "" {
			lines = append(lines, s)
		}
		cur.Reset()
	}
	var walk func(*html.Node)
	walk = func(n *html.Node) {
		if n.Type == html.TextNode {
			cur.WriteString(resolveTokensInString(n.Data, knownFields, fieldValues))
			return
		}
		if n.Type == html.ElementNode {
			tag := strings.ToLower(n.Data)
			if tag == "script" || tag == "style" {
				return
			}
			if tag == "br" || tag == "hr" {
				flush()
				return
			}
			for _, a := range n.Attr {
				k := strings.ToLower(a.Key)
				if k == "data-field" || k == "data-field-id" {
					fid := strings.TrimSpace(a.Val)
					if knownFields[fid] {
						cur.WriteString(strings.TrimSpace(fieldValues[fid]))
						return
					}
				}
			}
			brk := isHeaderFooterBreakTag(tag)
			if brk {
				flush()
			}
			for c := n.FirstChild; c != nil; c = c.NextSibling {
				walk(c)
			}
			if brk {
				flush()
			}
		}
	}
	for _, n := range nodes {
		walk(n)
	}
	flush()
	return lines, nil
}

func nodeAlignment(n *html.Node, inherited string) string {
	al := inherited
	if n != nil && n.Type == html.ElementNode {
		for _, a := range n.Attr {
			k := strings.ToLower(strings.TrimSpace(a.Key))
			if k == "align" {
				if v := normalizeSafeAlign(a.Val); v != "" {
					al = v
				}
			} else if k == "style" {
				if v := extractSafeTextAlign(a.Val); v != "" {
					al = v
				}
			}
		}
	}
	return al
}

func (r *htmlRenderer) renderBody(raw string) error {
	if strings.TrimSpace(raw) == "" {
		return nil
	}
	nodes, err := parseHTMLFragment(raw)
	if err != nil {
		return fmt.Errorf("failed to parse HTML for %q: %w", r.docTitle, err)
	}
	if err := validateHTMLNodes(nodes, r.docTitle); err != nil {
		return err
	}
	base := textStyle{size: 10.5, r: 31, g: 42, b: 58}
	return r.renderBlockList(nodes, base, 0, r.leftMargin, r.contentWidth, "")
}

func isBlockTag(tag string) bool {
	switch tag {
	case "p", "div", "section", "article", "header", "footer", "main",
		"h1", "h2", "h3", "h4", "h5", "h6",
		"ul", "ol", "li", "blockquote", "pre", "hr", "table", "img":
		return true
	}
	return false
}

func (r *htmlRenderer) renderBlockList(nodes []*html.Node, base textStyle, listDepth int, x, width float64, align string) error {
	var inlineBuf []*html.Node
	flushInline := func() error {
		if len(inlineBuf) == 0 {
			return nil
		}
		err := r.renderInlineParagraph(inlineBuf, base, x, width, true, align)
		inlineBuf = nil
		return err
	}

	for idx, n := range nodes {
		if n.Type == html.ElementNode && isBlockTag(strings.ToLower(n.Data)) {
			if err := flushInline(); err != nil {
				return err
			}
			if nextMarkID := r.leadingMarkInNextBlock(nodes, idx); nextMarkID != "" && r.isShortTextOnlyBlock(n) {
				markH := 26.0
				if r.estimateMarkBoxHeight != nil {
					markH = r.estimateMarkBoxHeight(nextMarkID)
				}
				if r.doc.GetY()+12.0+markH > r.breakTrigger {
					r.doc.AddPage()
				}
			}
			if err := r.renderBlockElement(n, base, listDepth, x, width, align); err != nil {
				return err
			}
		} else {
			inlineBuf = append(inlineBuf, n)
		}
	}
	return flushInline()
}

func hasPageBreakBefore(n *html.Node) bool {
	if n == nil {
		return false
	}
	for _, a := range n.Attr {
		if strings.ToLower(strings.TrimSpace(a.Key)) == "style" {
			if parseSafeStyle(a.Val, false).PageBreak == "always" {
				return true
			}
		}
	}
	return false
}

func (r *htmlRenderer) renderBlockElement(n *html.Node, base textStyle, listDepth int, x, width float64, inheritedAlign string) error {
	align := nodeAlignment(n, inheritedAlign)
	if ind := nodeIndentMM(n); r.keepIndent && ind > 0 && ind < width-10 {
		x += ind
		width -= ind
	}
	tag := strings.ToLower(n.Data)
	if hasPageBreakBefore(n) {
		r.doc.AddPage()
		if tag == "hr" {
			return nil
		}
	}
	switch tag {
	case "script", "style":
		return nil
	case "img":
		if r.drawPictures {
			r.drawPicture(n, x, width)
		}
		return nil
	case "h1", "h2", "h3", "h4", "h5", "h6":
		size := map[string]float64{"h1": 16, "h2": 13.5, "h3": 12, "h4": 11, "h5": 10.5, "h6": 10}[tag]
		hStyle := applyNodeTextStyle(n, textStyle{bold: true, size: size, r: 17, g: 32, b: 52})
		r.ensureSpace(14)
		r.doc.Ln(2.5)
		items := r.collectItems(n, hStyle, false)
		r.renderInlineItems(items, x, width, lineHeightForStyle(hStyle, size*0.46), 2.0, align)
		return nil
	case "p":
		pStyle := applyNodeTextStyle(n, base)
		items := r.collectItems(n, pStyle, false)
		if len(items) > 0 {
			r.renderInlineItems(items, x, width, lineHeightForStyle(pStyle, 5.2), 2.6, align)
		}
		return nil
	case "div", "section", "article", "header", "footer", "main":
		var children []*html.Node
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			children = append(children, c)
		}
		return r.renderBlockList(children, applyNodeTextStyle(n, base), listDepth, x, width, align)
	case "blockquote":
		r.doc.Ln(1.5)
		startY := r.doc.GetY()
		startPage := r.doc.PageNo()
		qStyle := base
		qStyle.italic = true
		qStyle.r, qStyle.g, qStyle.b = 71, 85, 105
		var children []*html.Node
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			children = append(children, c)
		}
		if err := r.renderBlockList(children, qStyle, listDepth, x+5, width-5, align); err != nil {
			return err
		}
		endY := r.doc.GetY()
		if r.doc.PageNo() == startPage && endY > startY {
			r.doc.SetDrawColor(1, 125, 71)
			r.doc.SetLineWidth(0.8)
			r.doc.Line(x+1.5, startY, x+1.5, endY-1.5)
			r.doc.SetLineWidth(0.2)
		}
		r.doc.Ln(1.5)
		return nil
	case "pre":
		preStyle := textStyle{mono: true, size: 9, r: 31, g: 42, b: 58}
		runs := r.itemsToPlainRuns(r.collectItems(n, preStyle, true))
		r.drawWrappedRuns(runs, x+2, width-4, 4.6)
		r.doc.Ln(2.5)
		return nil
	case "hr":
		r.ensureSpace(6)
		r.doc.Ln(2)
		y := r.doc.GetY()
		r.doc.SetDrawColor(203, 213, 225)
		r.doc.SetLineWidth(0.3)
		r.doc.Line(x, y, x+width, y)
		r.doc.Ln(3.5)
		return nil
	case "ul", "ol":
		return r.renderList(n, tag == "ol", base, listDepth, x, width)
	case "table":
		return r.renderTable(n, base, x, width)
	default:
		items := r.collectItems(n, applyNodeTextStyle(n, base), false)
		if len(items) > 0 {
			r.renderInlineItems(items, x, width, 5.2, 2.2, align)
		}
		return nil
	}
}

func lineHeightFor(size, fallback float64) float64 {
	if size <= 0 {
		return fallback
	}
	h := size * 0.46
	if h < fallback {
		return fallback
	}
	return h
}

func lineHeightForStyle(s textStyle, fallback float64) float64 {
	if s.lineHeight > 0 {
		sz := s.size
		if sz <= 0 {
			sz = 10.5
		}
		h := sz * 0.353 * s.lineHeight
		if h < 4.0 {
			h = 4.0
		}
		return h
	}
	return lineHeightFor(s.size, fallback)
}

func (r *htmlRenderer) renderInlineParagraph(nodes []*html.Node, base textStyle, x, width float64, preservePlainNewlines bool, align string) error {
	allText := true
	var rawText strings.Builder
	for _, n := range nodes {
		if n.Type == html.TextNode {
			rawText.WriteString(n.Data)
		} else {
			allText = false
			break
		}
	}
	if allText && preservePlainNewlines {
		txt := strings.ReplaceAll(rawText.String(), "\r\n", "\n")
		if strings.TrimSpace(txt) == "" {
			return nil
		}
		paragraphs := strings.Split(txt, "\n\n")
		for _, p := range paragraphs {
			p = strings.TrimSpace(p)
			if p == "" {
				continue
			}
			lines := strings.Split(p, "\n")
			var items []inlineItem
			for i, ln := range lines {
				if i > 0 {
					items = append(items, inlineItem{run: textRun{text: "\n", style: base}})
				}
				items = append(items, r.expandPlaceholdersToItems(ln, base)...)
			}
			r.renderInlineItems(items, x, width, 5.2, 2.6, align)
		}
		return nil
	}

	var items []inlineItem
	for _, n := range nodes {
		items = append(items, r.collectNodeItems(n, base, false)...)
	}
	if len(items) == 0 {
		return nil
	}
	r.renderInlineItems(items, x, width, 5.2, 2.4, align)
	return nil
}

// renderInlineItems renders a sequence of text runs and field tokens:
//   - Mark fields (signature/initials) are drawn inline as mark boxes at that exact spot.
//   - Adjacent non-mark field tokens (with no prose between them, or in a token-only block)
//     are printed one per line as "Label: value" so values never run together.
//   - Single non-mark field tokens inside a normal prose sentence stay inline with no label.
func (r *htmlRenderer) renderInlineItems(items []inlineItem, x, width, lineH, trailingLn float64, align string) {
	// Determine whether each non-mark field token is "adjacent/standalone" vs "in-sentence".
	// Build a list of meaningful (non-whitespace) item indices.
	type sigIdx struct {
		idx     int
		isField bool
	}
	var meaningful []sigIdx
	hasProse := false
	for i, it := range items {
		if it.fieldID != "" {
			meaningful = append(meaningful, sigIdx{idx: i, isField: true})
		} else if strings.TrimSpace(it.run.text) != "" {
			meaningful = append(meaningful, sigIdx{idx: i, isField: false})
			hasProse = true
		}
	}
	if len(meaningful) == 0 {
		return
	}

	standaloneField := map[int]bool{}
	for mi, entry := range meaningful {
		if !entry.isField {
			continue
		}
		prevIsField := mi > 0 && meaningful[mi-1].isField
		nextIsField := mi+1 < len(meaningful) && meaningful[mi+1].isField
		if !hasProse || prevIsField || nextIsField {
			standaloneField[entry.idx] = true
		}
	}

	var proseBuf []textRun
	drewAnything := false
	flushProse := func(addSpacing bool) {
		runs := trimRuns(proseBuf)
		proseBuf = nil
		if len(runs) == 0 {
			return
		}
		r.drawWrappedRunsAligned(runs, x, width, lineH, align)
		if addSpacing {
			r.doc.Ln(trailingLn)
		}
		drewAnything = true
	}

	for i, it := range items {
		if it.fieldID == "" {
			proseBuf = append(proseBuf, it.run)
			continue
		}
		f, known := r.fieldsByID[it.fieldID]
		if !known {
			proseBuf = append(proseBuf, it.run)
			continue
		}
		r.renderedInline[f.ID] = true

		if f.Type == store.FieldSignature || f.Type == store.FieldInitials {
			runs := trimRuns(proseBuf)
			if len(runs) > 0 {
				lines := r.wrapRuns(runs, width)
				markH := 26.0
				if r.estimateMarkBoxHeight != nil {
					markH = r.estimateMarkBoxHeight(f.ID)
				}
				proseH := float64(len(lines))*lineH + trailingLn
				if len(lines) <= 4 && r.doc.GetY()+proseH+markH > r.breakTrigger {
					r.doc.AddPage()
				}
			}
			if r.floatMarks && r.markLayout && (it.placed || f.Placed) {
				dx, dy := it.dx, it.dy
				if !it.placed && f.Placed {
					dx, dy = f.PlaceDx, f.PlaceDy
				}
				proseBuf = append(proseBuf, textRun{style: it.run.style, anchorField: f.ID, anchorDx: dx, anchorDy: dy})
				drewAnything = true
				continue
			}
			if r.markLayout && (it.placed || f.Placed) {
				dx, dy := it.dx, it.dy
				if !it.placed && f.Placed {
					dx, dy = f.PlaceDx, f.PlaceDy
				}
				runsBefore := trimRuns(proseBuf)
				ax, ay := x, r.doc.GetY()
				if len(runsBefore) > 0 {
					lines := r.wrapRuns(runsBefore, width)
					flushProse(false)
					ay = r.doc.GetY() - lineH
					if len(lines) > 0 {
						end := x
						for _, run := range lines[len(lines)-1] {
							end += r.runWidth(run.text, run.style)
						}
						ax = end
					}
				} else {
					flushProse(false)
					ax, ay = r.doc.GetX(), r.doc.GetY()
				}
				if r.drawPlacedMark != nil {
					r.drawPlacedMark(f.ID, ax+dx, ay+dy)
				}
				markH := 28.0
				if f.Type == store.FieldInitials {
					markH = 18.0
				}
				if markH < lineH {
					markH = lineH
				}
				r.doc.SetXY(x, ay+markH)
			} else {
				flushProse(true)
				if r.drawInlineMark != nil {
					r.drawInlineMark(f.ID)
				}
			}
			drewAnything = true
			continue
		}

		val := strings.TrimSpace(r.fieldValues[f.ID])
		lbl := r.fieldLabels[f.ID]
		if standaloneField[i] {
			flushProse(true)
			lblStyle := textStyle{bold: true, size: it.run.style.size, r: 17, g: 32, b: 52}
			valStyle := textStyle{size: it.run.style.size, r: 31, g: 42, b: 58}
			if val == "" {
				val = "____________________"
				valStyle.r, valStyle.g, valStyle.b = 100, 116, 139
			}
			lineRuns := []textRun{
				{text: lbl + ": ", style: lblStyle},
				{text: val, style: valStyle},
			}
			r.drawWrappedRuns(lineRuns, x, width, lineH)
			r.doc.Ln(1.2)
			drewAnything = true
		} else {
			// Inside a normal prose sentence: inline with no label.
			displayVal := val
			if displayVal == "" {
				if lbl != "" {
					displayVal = "[" + lbl + "]"
				} else {
					displayVal = "____________________"
				}
			}
			fs := it.run.style
			fs.bold = true
			fs.r, fs.g, fs.b = 17, 32, 52
			proseBuf = append(proseBuf, textRun{text: displayVal, style: fs})
		}
	}

	flushProse(true)
	if !drewAnything && trailingLn > 0 {
		r.doc.Ln(trailingLn)
	}
}

func (r *htmlRenderer) itemsToPlainRuns(items []inlineItem) []textRun {
	var out []textRun
	for _, it := range items {
		if it.fieldID == "" {
			out = append(out, it.run)
			continue
		}
		f, known := r.fieldsByID[it.fieldID]
		if !known {
			out = append(out, it.run)
			continue
		}
		r.renderedInline[f.ID] = true
		val := strings.TrimSpace(r.fieldValues[f.ID])
		if val == "" {
			lbl := r.fieldLabels[f.ID]
			if lbl != "" {
				val = "[" + lbl + "]"
			} else {
				val = "____________________"
			}
		}
		fs := it.run.style
		fs.bold = true
		fs.r, fs.g, fs.b = 17, 32, 52
		out = append(out, textRun{text: val, style: fs, listIndent: it.run.listIndent})
	}
	return out
}

func (r *htmlRenderer) renderList(n *html.Node, ordered bool, base textStyle, depth int, x, width float64) error {
	idx := 0
	indent := 6.0
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		if c.Type != html.ElementNode || strings.ToLower(c.Data) != "li" {
			continue
		}
		idx++
		marker := "\u2022"
		if ordered {
			marker = fmt.Sprintf("%d.", idx)
		}
		r.ensureSpace(6)
		startY := r.doc.GetY()
		r.applyStyle(base)
		r.doc.SetXY(x, startY)
		r.doc.CellFormat(indent-1, 5.2, marker, "", 0, "R", false, 0, "")
		r.doc.SetXY(x+indent, startY)

		var inlineBuf []*html.Node
		flush := func() {
			if len(inlineBuf) == 0 {
				return
			}
			var items []inlineItem
			for _, cn := range inlineBuf {
				items = append(items, r.collectNodeItems(cn, base, false)...)
			}
			if len(items) > 0 {
				r.renderInlineItems(items, x+indent, width-indent, 5.2, 1.4, "")
			}
			inlineBuf = nil
		}
		for lc := c.FirstChild; lc != nil; lc = lc.NextSibling {
			if lc.Type == html.ElementNode && isBlockTag(strings.ToLower(lc.Data)) {
				flush()
				if err := r.renderBlockElement(lc, base, depth+1, x+indent, width-indent, ""); err != nil {
					return err
				}
			} else {
				inlineBuf = append(inlineBuf, lc)
			}
		}
		flush()
	}
	if depth == 0 {
		r.doc.Ln(1.6)
	}
	return nil
}

type tableCell struct {
	runs         []textRun
	markFieldIDs []string
	align        string
	isHead       bool
	colspan      int
}

type tableRow struct {
	cells  []tableCell
	isHead bool
}

func (r *htmlRenderer) renderTable(n *html.Node, base textStyle, x, width float64) error {
	var headRows []tableRow
	var bodyRows []tableRow

	var collectRows func(*html.Node, bool)
	collectRows = func(cur *html.Node, inHead bool) {
		for c := cur.FirstChild; c != nil; c = c.NextSibling {
			if c.Type != html.ElementNode {
				continue
			}
			tag := strings.ToLower(c.Data)
			switch tag {
			case "thead":
				collectRows(c, true)
			case "tbody", "tfoot":
				collectRows(c, false)
			case "tr":
				row := tableRow{isHead: inHead}
				allTh := true
				for cell := c.FirstChild; cell != nil; cell = cell.NextSibling {
					if cell.Type != html.ElementNode {
						continue
					}
					ctag := strings.ToLower(cell.Data)
					if ctag != "th" && ctag != "td" {
						continue
					}
					isTh := ctag == "th"
					if !isTh {
						allTh = false
					}
					colspan := 1
					for _, a := range cell.Attr {
						if strings.ToLower(a.Key) == "colspan" {
							if v, err := strconv.Atoi(strings.TrimSpace(a.Val)); err == nil && v >= 1 && v <= 20 {
								colspan = v
							}
						}
					}
					cStyle := base
					cStyle.size = 9.2
					if isTh || inHead {
						cStyle.bold = true
						cStyle.r, cStyle.g, cStyle.b = 17, 32, 52
					}
					cellItems := r.collectItems(cell, cStyle, false)
					if r.breaks != nil || r.cellBlocksOnNewLines {
						cellItems = r.collectCellItems(cell, cStyle)
					}
					var cellRuns []textRun
					var cellMarks []string
					for _, it := range cellItems {
						if it.fieldID != "" {
							if f, ok := r.fieldsByID[it.fieldID]; ok && (f.Type == store.FieldSignature || f.Type == store.FieldInitials) {
								r.renderedInline[f.ID] = true
								cellMarks = append(cellMarks, f.ID)
								continue
							}
						}
						cellRuns = append(cellRuns, r.itemsToPlainRuns([]inlineItem{it})...)
					}
					row.cells = append(row.cells, tableCell{
						runs:         trimRuns(cellRuns),
						markFieldIDs: cellMarks,
						align:        nodeAlignment(cell, ""),
						isHead:       isTh || inHead,
						colspan:      colspan,
					})
				}
				if len(row.cells) > 0 {
					if inHead || (len(headRows) == 0 && len(bodyRows) == 0 && allTh) {
						row.isHead = true
						headRows = append(headRows, row)
					} else {
						bodyRows = append(bodyRows, row)
					}
				}
			}
		}
	}
	collectRows(n, false)

	allRows := append(append([]tableRow{}, headRows...), bodyRows...)
	if len(allRows) == 0 {
		return nil
	}

	numCols := 0
	for _, row := range allRows {
		cols := 0
		for _, cell := range row.cells {
			cols += cell.colspan
		}
		if cols > numCols {
			numCols = cols
		}
	}
	if numCols == 0 {
		return nil
	}

	weights := make([]float64, numCols)
	for i := range weights {
		weights[i] = 10
	}
	for _, row := range allRows {
		colIdx := 0
		for _, cell := range row.cells {
			if cell.colspan == 1 && colIdx < numCols {
				textLen := 0
				for _, run := range cell.runs {
					textLen += len([]rune(run.text))
				}
				w := float64(textLen)
				if w > 60 {
					w = 60
				}
				if w > weights[colIdx] {
					weights[colIdx] = w
				}
			}
			colIdx += cell.colspan
		}
	}
	totalW := 0.0
	for _, w := range weights {
		totalW += w
	}
	colWidths := make([]float64, numCols)
	minColW := width / float64(numCols) * 0.45
	if minColW < 16 {
		minColW = 16
	}
	if minColW*float64(numCols) > width {
		minColW = width / float64(numCols)
	}
	sumW := 0.0
	for i, w := range weights {
		cw := width * (w / totalW)
		if cw < minColW {
			cw = minColW
		}
		colWidths[i] = cw
		sumW += cw
	}
	scale := width / sumW
	for i := range colWidths {
		colWidths[i] *= scale
	}

	const cellPadX = 2.2
	const cellPadY = 1.8
	const lineH = 4.6

	markHeightFor := func(fid string) float64 {
		if f, ok := r.fieldsByID[fid]; ok && f.Type == store.FieldInitials {
			return 15.0
		}
		return 20.0
	}

	measureRow := func(row tableRow) ([][][]textRun, float64) {
		wrapped := make([][][]textRun, len(row.cells))
		maxH := lineH + 2*cellPadY
		colIdx := 0
		for i, cell := range row.cells {
			cw := 0.0
			for k := 0; k < cell.colspan && colIdx+k < numCols; k++ {
				cw += colWidths[colIdx+k]
			}
			colIdx += cell.colspan
			innerW := cw - 2*cellPadX
			if innerW < 6 {
				innerW = 6
			}
			lines := r.wrapRuns(cell.runs, innerW)
			if len(lines) == 0 && len(cell.markFieldIDs) == 0 {
				lines = [][]textRun{{}}
			}
			wrapped[i] = lines
			cellH := float64(len(lines))*lineH + 2*cellPadY
			for _, fid := range cell.markFieldIDs {
				cellH += markHeightFor(fid) + 1.5
			}
			if cellH > maxH {
				maxH = cellH
			}
		}
		return wrapped, maxH
	}

	drawRow := func(row tableRow, wrapped [][][]textRun, rowH float64) {
		startY := r.doc.GetY()
		curX := x
		colIdx := 0
		for i, cell := range row.cells {
			cw := 0.0
			for k := 0; k < cell.colspan && colIdx+k < numCols; k++ {
				cw += colWidths[colIdx+k]
			}
			colIdx += cell.colspan

			r.doc.SetDrawColor(203, 213, 225)
			r.doc.SetLineWidth(0.2)
			if cell.isHead || row.isHead {
				r.doc.SetFillColor(241, 245, 249)
				r.doc.Rect(curX, startY, cw, rowH, "DF")
			} else {
				r.doc.Rect(curX, startY, cw, rowH, "D")
			}
			cy := startY + cellPadY
			innerW := cw - 2*cellPadX
			for _, ln := range wrapped[i] {
				r.drawLineRunsAligned(ln, curX+cellPadX, cy, innerW, lineH, cell.align)
				cy += lineH
			}
			if r.drawCellMark != nil {
				for _, fid := range cell.markFieldIDs {
					mh := markHeightFor(fid)
					r.drawCellMark(fid, curX+cellPadX, cy, innerW, mh)
					cy += mh + 1.5
				}
			}
			curX += cw
		}
		r.doc.SetXY(x, startY+rowH)
	}

	drawHeader := func() {
		for _, hr := range headRows {
			wrapped, rowH := measureRow(hr)
			if r.doc.GetY()+rowH > r.breakTrigger {
				r.doc.AddPage()
			}
			drawRow(hr, wrapped, rowH)
		}
	}

	r.doc.Ln(1.5)
	drawHeader()
	for _, br := range bodyRows {
		wrapped, rowH := measureRow(br)
		if r.doc.GetY()+rowH > r.breakTrigger {
			if rowH <= (r.breakTrigger - 30) {
				r.doc.AddPage()
				drawHeader()
				drawRow(br, wrapped, rowH)
			} else {
				maxLines := 0
				for _, cellLines := range wrapped {
					if len(cellLines) > maxLines {
						maxLines = len(cellLines)
					}
				}
				offset := 0
				for offset < maxLines {
					availH := r.breakTrigger - r.doc.GetY()
					linesPerSlice := int((availH - 2*cellPadY) / lineH)
					if linesPerSlice < 1 {
						r.doc.AddPage()
						drawHeader()
						availH = r.breakTrigger - r.doc.GetY()
						linesPerSlice = int((availH - 2*cellPadY) / lineH)
						if linesPerSlice < 1 {
							linesPerSlice = 1
						}
					}
					end := offset + linesPerSlice
					if end > maxLines {
						end = maxLines
					}
					sliceWrapped := make([][][]textRun, len(wrapped))
					for i, cellLines := range wrapped {
						if offset < len(cellLines) {
							ce := end
							if ce > len(cellLines) {
								ce = len(cellLines)
							}
							sliceWrapped[i] = cellLines[offset:ce]
						} else {
							sliceWrapped[i] = [][]textRun{{}}
						}
					}
					sliceH := float64(end-offset)*lineH + 2*cellPadY
					drawRow(br, sliceWrapped, sliceH)
					offset = end
				}
			}
		} else {
			drawRow(br, wrapped, rowH)
		}
	}
	r.doc.Ln(2.5)
	return nil
}

// cellListIndent is the indent of one list level, the same 6 mm that lists
// outside tables use.
const cellListIndent = 6.0

// isCellBlockTag reports tags that start a new block inside a table cell.
func isCellBlockTag(tag string) bool {
	switch tag {
	case "p", "div", "li", "ul", "ol", "blockquote", "pre", "h1", "h2", "h3", "h4", "h5", "h6", "table":
		return true
	}
	return false
}

// collectCellItems collects the content of a table cell like collectItems, and
// also notes where one block ends and the next begins, so the shared template
// preview on phones can keep separate paragraphs apart. The notes carry no
// text, so the PDF is drawn exactly as before.
func (r *htmlRenderer) collectCellItems(n *html.Node, style textStyle) []inlineItem {
	var out []inlineItem
	followedByContent := func(later *html.Node) bool {
		for ; later != nil; later = later.NextSibling {
			if later.Type == html.ElementNode || (later.Type == html.TextNode && strings.TrimSpace(later.Data) != "") {
				return true
			}
		}
		return false
	}
	// precededByContent reports whether anything with content comes before
	// this node among its siblings, so bare text or an inline element written
	// before a block is kept apart from that block.
	precededByContent := func(earlier *html.Node) bool {
		for ; earlier != nil; earlier = earlier.PrevSibling {
			if earlier.Type == html.ElementNode || (earlier.Type == html.TextNode && strings.TrimSpace(earlier.Data) != "") {
				return true
			}
		}
		return false
	}
	var walk func(n *html.Node, style textStyle, indent float64)
	var walkList func(n *html.Node, style textStyle, indent float64)
	walk = func(n *html.Node, style textStyle, indent float64) {
		switch n.Type {
		case html.TextNode:
			t := collapseSpaces(n.Data)
			if t == "" {
				return
			}
			items := r.expandPlaceholdersToItems(t, style)
			if indent > 0 {
				for k := range items {
					items[k].run.listIndent = indent
				}
			}
			out = append(out, items...)
		case html.ElementNode:
			tag := strings.ToLower(n.Data)
			if tag == "script" || tag == "style" {
				return
			}
			if tag == "br" {
				out = append(out, inlineItem{run: textRun{text: "\n", style: style, listIndent: indent}})
				return
			}
			for _, a := range n.Attr {
				k := strings.ToLower(a.Key)
				if k == "data-field" || k == "data-field-id" {
					fid := strings.TrimSpace(a.Val)
					if f, ok := r.fieldsByID[fid]; ok {
						item := inlineItem{fieldID: fid, run: textRun{style: style, listIndent: indent}}
						pl := placeFromAttrs(attrMap(n))
						if pl.Placed {
							item.placed, item.dx, item.dy = true, pl.Dx, pl.Dy
						} else if f.Placed {
							item.placed, item.dx, item.dy = true, f.PlaceDx, f.PlaceDy
						}
						out = append(out, item)
						return
					}
				}
			}
			childStyle := applyNodeTextStyle(n, style)
			switch tag {
			case "b", "strong":
				childStyle.bold = true
			case "i", "em":
				childStyle.italic = true
			case "u":
				childStyle.underline = true
			case "s", "del", "strike":
				childStyle.strike = true
			case "mark":
				if !childStyle.hasBg {
					childStyle.hasBg = true
					childStyle.bgR, childStyle.bgG, childStyle.bgB = 254, 240, 138
				}
			case "code":
				childStyle.mono = true
				childStyle.family = fontFamilyMono
				childStyle.size = style.size * 0.92
			case "small":
				childStyle.size = style.size * 0.85
			case "a":
				childStyle.underline = true
				if childStyle.r == style.r && childStyle.g == style.g && childStyle.b == style.b {
					childStyle.r, childStyle.g, childStyle.b = 1, 125, 71
				}
			}
			if r.cellListMarkers && (tag == "ul" || tag == "ol") {
				walkList(n, childStyle, indent)
				return
			}
			for c := n.FirstChild; c != nil; c = c.NextSibling {
				if c.Type == html.ElementNode && isCellBlockTag(strings.ToLower(c.Data)) && precededByContent(c.PrevSibling) {
					out = append(out, inlineItem{run: textRun{style: childStyle, paraSep: true}})
				}
				walk(c, childStyle, indent)
				if c.Type == html.ElementNode && isCellBlockTag(strings.ToLower(c.Data)) && followedByContent(c.NextSibling) {
					out = append(out, inlineItem{run: textRun{style: childStyle, paraSep: true}})
				}
			}
		}
	}
	// walkList collects a list inside a table cell and marks the start of
	// each item with the same bullet or number that lists outside tables use.
	walkList = func(n *html.Node, style textStyle, indent float64) {
		ordered := strings.ToLower(n.Data) == "ol"
		idx := 0
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			if c.Type != html.ElementNode || strings.ToLower(c.Data) != "li" {
				walk(c, style, indent)
				continue
			}
			idx++
			marker := "•"
			if ordered {
				marker = fmt.Sprintf("%d.", idx)
			}
			if precededByContent(c.PrevSibling) {
				out = append(out, inlineItem{run: textRun{style: style, paraSep: true}})
			}
			itemIndent := indent + cellListIndent
			out = append(out, inlineItem{run: textRun{style: style, listMark: true, listMarker: marker, listIndent: itemIndent}})
			for lc := c.FirstChild; lc != nil; lc = lc.NextSibling {
				if lc.Type == html.ElementNode && isCellBlockTag(strings.ToLower(lc.Data)) && precededByContent(lc.PrevSibling) {
					out = append(out, inlineItem{run: textRun{style: style, paraSep: true}})
				}
				walk(lc, style, itemIndent)
				if lc.Type == html.ElementNode && isCellBlockTag(strings.ToLower(lc.Data)) && followedByContent(lc.NextSibling) {
					out = append(out, inlineItem{run: textRun{style: style, paraSep: true}})
				}
			}
			if followedByContent(c.NextSibling) {
				out = append(out, inlineItem{run: textRun{style: style, paraSep: true}})
			}
		}
	}

	for c := n.FirstChild; c != nil; c = c.NextSibling {
		if c.Type == html.ElementNode && isCellBlockTag(strings.ToLower(c.Data)) && precededByContent(c.PrevSibling) {
			out = append(out, inlineItem{run: textRun{style: style, paraSep: true}})
		}
		walk(c, style, 0)
		if c.Type == html.ElementNode && isCellBlockTag(strings.ToLower(c.Data)) && followedByContent(c.NextSibling) {
			out = append(out, inlineItem{run: textRun{style: style, paraSep: true}})
		}
	}
	return out
}

func (r *htmlRenderer) collectItems(n *html.Node, style textStyle, preserveWS bool) []inlineItem {
	var out []inlineItem
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		out = append(out, r.collectNodeItems(c, style, preserveWS)...)
	}
	return out
}

func (r *htmlRenderer) collectNodeItems(n *html.Node, style textStyle, preserveWS bool) []inlineItem {
	switch n.Type {
	case html.TextNode:
		t := n.Data
		if !preserveWS {
			t = collapseSpaces(t)
		}
		if t == "" {
			return nil
		}
		return r.expandPlaceholdersToItems(t, style)
	case html.ElementNode:
		tag := strings.ToLower(n.Data)
		if tag == "script" || tag == "style" {
			return nil
		}
		if tag == "br" {
			return []inlineItem{{run: textRun{text: "\n", style: style}}}
		}
		for _, a := range n.Attr {
			k := strings.ToLower(a.Key)
			if k == "data-field" || k == "data-field-id" {
				fid := strings.TrimSpace(a.Val)
				if f, ok := r.fieldsByID[fid]; ok {
					item := inlineItem{fieldID: fid, run: textRun{style: style}}
					pl := placeFromAttrs(attrMap(n))
					if pl.Placed {
						item.placed, item.dx, item.dy = true, pl.Dx, pl.Dy
					} else if f.Placed {
						item.placed, item.dx, item.dy = true, f.PlaceDx, f.PlaceDy
					}
					return []inlineItem{item}
				}
			}
		}
		childStyle := applyNodeTextStyle(n, style)
		switch tag {
		case "b", "strong":
			childStyle.bold = true
		case "i", "em":
			childStyle.italic = true
		case "u":
			childStyle.underline = true
		case "s", "del", "strike":
			childStyle.strike = true
		case "mark":
			if !childStyle.hasBg {
				childStyle.hasBg = true
				childStyle.bgR, childStyle.bgG, childStyle.bgB = 254, 240, 138
			}
		case "code":
			childStyle.mono = true
			childStyle.family = fontFamilyMono
			childStyle.size = style.size * 0.92
		case "small":
			childStyle.size = style.size * 0.85
		case "a":
			childStyle.underline = true
			if childStyle.r == style.r && childStyle.g == style.g && childStyle.b == style.b {
				childStyle.r, childStyle.g, childStyle.b = 1, 125, 71
			}
		}
		return r.collectItems(n, childStyle, preserveWS)
	}
	return nil
}

func (r *htmlRenderer) expandPlaceholdersToItems(s string, style textStyle) []inlineItem {
	matches := placeholderRe.FindAllStringSubmatchIndex(s, -1)
	if len(matches) == 0 {
		return []inlineItem{{run: textRun{text: s, style: style}}}
	}
	var out []inlineItem
	last := 0
	for _, m := range matches {
		if m[0] > last {
			out = append(out, inlineItem{run: textRun{text: s[last:m[0]], style: style}})
		}
		fid := ""
		if m[2] >= 0 && m[3] >= 0 {
			fid = s[m[2]:m[3]]
		} else if m[4] >= 0 && m[5] >= 0 {
			fid = s[m[4]:m[5]]
		}
		if f, known := r.fieldsByID[fid]; known {
			item := inlineItem{fieldID: fid, run: textRun{style: style}}
			if f.Placed {
				item.placed, item.dx, item.dy = true, f.PlaceDx, f.PlaceDy
			}
			out = append(out, item)
		} else {
			out = append(out, inlineItem{run: textRun{text: s[m[0]:m[1]], style: style}})
		}
		last = m[1]
	}
	if last < len(s) {
		out = append(out, inlineItem{run: textRun{text: s[last:], style: style}})
	}
	return out
}

func collapseSpaces(s string) string {
	var b strings.Builder
	prevSpace := false
	for _, ch := range s {
		if ch == ' ' || ch == '\t' || ch == '\n' || ch == '\r' || ch == '\f' {
			if !prevSpace {
				b.WriteByte(' ')
				prevSpace = true
			}
		} else {
			b.WriteRune(ch)
			prevSpace = false
		}
	}
	return b.String()
}

func trimRuns(runs []textRun) []textRun {
	for len(runs) > 0 {
		if runs[0].listMark {
			// A list marker at the very start stays; trim the text after it.
			if len(runs) > 1 && !runs[1].listMark && strings.TrimLeft(runs[1].text, " 	") == "" {
				runs = append(runs[:1], runs[2:]...)
				continue
			}
			if len(runs) > 1 && !runs[1].listMark {
				runs[1].text = strings.TrimLeft(runs[1].text, " 	")
			}
			break
		}
		runs[0].text = strings.TrimLeft(runs[0].text, " 	")
		if runs[0].text == "" && runs[0].anchorField == "" {
			runs = runs[1:]
		} else {
			break
		}
	}
	for len(runs) > 0 {
		last := len(runs) - 1
		if runs[last].listMark {
			break
		}
		runs[last].text = strings.TrimRight(runs[last].text, " 	")
		if runs[last].text == "" && runs[last].anchorField == "" {
			runs = runs[:last]
		} else {
			break
		}
	}
	return runs
}

func applyNodeTextStyle(n *html.Node, style textStyle) textStyle {
	out := style
	if n == nil {
		return out
	}
	for _, a := range n.Attr {
		k := strings.ToLower(strings.TrimSpace(a.Key))
		if k != "style" {
			continue
		}
		st := parseSafeStyle(a.Val, true)
		if st.Font != "" {
			out.family = fontFamilyForPDF(st.Font)
			out.mono = st.Font == "Liberation Mono"
		}
		if pt := FontSizePt(st.Size); pt > 0 {
			out.size = pt
		}
		if r, g, b, ok := ColorRGB(st.Color); ok {
			out.r, out.g, out.b = r, g, b
		}
		if r, g, b, ok := ColorRGB(st.BgColor); ok {
			out.hasBg = true
			out.bgR, out.bgG, out.bgB = r, g, b
		}
		if lh := LineHeightVal(st.LineHeight); lh > 0 {
			out.lineHeight = lh
		}
	}
	return out
}

func (r *htmlRenderer) applyStyle(s textStyle) {
	fam := fontFamilySans
	st := ""
	if s.family != "" {
		fam = s.family
	}
	if s.mono || fam == fontFamilyMono {
		fam = fontFamilyMono
	} else {
		if s.bold {
			st += "B"
		}
		if s.italic {
			st += "I"
		}
	}
	if s.underline {
		st += "U"
	}
	size := s.size
	if size <= 0 {
		size = 10.5
	}
	r.doc.SetFont(fam, st, size)
	r.doc.SetTextColor(s.r, s.g, s.b)
}

func (r *htmlRenderer) runWidth(text string, s textStyle) float64 {
	r.applyStyle(s)
	return r.doc.GetStringWidth(text)
}

// flushLineAs ends the current wrapped line. hard is true when the line ends
// at a real break from the template, false when it ends because the column is full.
func (r *htmlRenderer) flushLineAs(hard bool) {
	curLine := *r.wrapCur
	for len(curLine) > 0 && !curLine[len(curLine)-1].paraSep && !curLine[len(curLine)-1].listMark && curLine[len(curLine)-1].anchorField == "" && strings.TrimSpace(curLine[len(curLine)-1].text) == "" {
		curLine = curLine[:len(curLine)-1]
	}
	if r.breaks != nil && len(curLine) > 0 {
		first := 0
		for first < len(curLine) && curLine[first].paraSep {
			first++
		}
		if first < len(curLine) {
			r.breaks.hard[&curLine[first]] = hard
		}
	}
	*r.wrapLines = append(*r.wrapLines, curLine)
	*r.wrapCur = nil
	*r.wrapW = 0
}

// minCellListTextWidth is the narrowest space, in mm, kept for the text of a
// list item inside a table cell. In a narrow cell the list indent is reduced
// so that short words are not broken into letters.
const minCellListTextWidth = 9.0

// fitListIndent reduces a list indent when the cell is too narrow for it.
func fitListIndent(indent, maxWidth float64) float64 {
	if indent <= 0 {
		return 0
	}
	if maxWidth-indent >= minCellListTextWidth {
		return indent
	}
	fit := maxWidth - minCellListTextWidth
	if fit < 3.0 {
		fit = 3.0
	}
	if fit > indent {
		fit = indent
	}
	return fit
}

func (r *htmlRenderer) wrapRuns(runs []textRun, maxWidth float64) [][]textRun {
	if maxWidth < 5 {
		maxWidth = 5
	}
	type token struct {
		text       string
		style      textStyle
		newline    bool
		space      bool
		paraSep    bool
		listMark   bool
		listMarker string
		listIndent float64
		anchorField string
		anchorDx float64
		anchorDy float64
	}
	var tokens []token
	for _, run := range runs {
		if run.paraSep {
			tokens = append(tokens, token{paraSep: true, style: run.style})
			continue
		}
		if run.listMark {
			tokens = append(tokens, token{listMark: true, listMarker: run.listMarker, listIndent: run.listIndent, style: run.style})
			continue
		}
		if run.anchorField != "" {
			tokens = append(tokens, token{anchorField: run.anchorField, anchorDx: run.anchorDx, anchorDy: run.anchorDy, style: run.style, listIndent: run.listIndent})
			continue
		}
		parts := strings.Split(run.text, "\n")
		for pi, part := range parts {
			if pi > 0 {
				tokens = append(tokens, token{newline: true, style: run.style, listIndent: run.listIndent})
			}
			if part == "" {
				continue
			}
			i := 0
			rs := []rune(part)
			for i < len(rs) {
				isSp := rs[i] == ' ' || rs[i] == '\t'
				j := i + 1
				for j < len(rs) && (rs[j] == ' ' || rs[j] == '\t') == isSp {
					j++
				}
				tok := string(rs[i:j])
				if isSp {
					tokens = append(tokens, token{text: " ", style: run.style, space: true, listIndent: run.listIndent})
				} else {
					tokens = append(tokens, token{text: tok, style: run.style, listIndent: run.listIndent})
				}
				i = j
			}
		}
	}

	var lines [][]textRun
	var curLine []textRun
	curW := 0.0

	flushLine := func() { r.flushLineAs(false) }
	flushHard := func() { r.flushLineAs(true) }
	r.wrapLines, r.wrapCur, r.wrapW = &lines, &curLine, &curW
	_ = flushLine
	_ = flushHard

	// List items inside table cells: markers wait for the text of their item,
	// and the item's text is wrapped in the width left after its indent.
	var pendingMarks []textRun
	lineIndent := 0.0
	lineStarted := false
	limit := func() float64 {
		w := maxWidth - lineIndent
		if w < 5 {
			w = 5
		}
		return w
	}
	lineHasText := func() bool {
		for _, cr := range curLine {
			if !cr.paraSep && !cr.listMark && strings.TrimSpace(cr.text) != "" {
				return true
			}
		}
		return false
	}
	// endLine finishes the current line. Markers still waiting go on this
	// line when it has text. When marksAlone is set and the line has no text,
	// the waiting markers are drawn on a line of their own.
	endLine := func(hard bool, marksAlone bool) {
		if len(pendingMarks) > 0 && (lineHasText() || marksAlone) {
			curLine = append(append([]textRun{}, pendingMarks...), curLine...)
			pendingMarks = nil
		}
		r.flushLineAs(hard)
		lineIndent = 0
		lineStarted = false
	}

	appendToLine := func(txt string, st textStyle, w float64) {
		if len(curLine) > 0 && !curLine[len(curLine)-1].paraSep && !curLine[len(curLine)-1].listMark && curLine[len(curLine)-1].anchorField == "" && curLine[len(curLine)-1].style == st {
			curLine[len(curLine)-1].text += txt
		} else {
			curLine = append(curLine, textRun{text: txt, style: st, listIndent: lineIndent})
		}
		curW += w
	}

	for _, tok := range tokens {
		if tok.listMark {
			pendingMarks = append(pendingMarks, textRun{style: tok.style, listMark: true, listMarker: tok.listMarker, listIndent: tok.listIndent})
			continue
		}
		if tok.anchorField != "" {
			curLine = append(curLine, textRun{style: tok.style, anchorField: tok.anchorField, anchorDx: tok.anchorDx, anchorDy: tok.anchorDy, listIndent: lineIndent})
			continue
		}
		if tok.paraSep {
			if r.cellBlocksOnNewLines {
				// Start the next block on its own line, unless this line is
				// already empty (for example after a <br> at the end of the
				// block before).
				hasText := false
				for _, cr := range curLine {
					if !cr.paraSep && strings.TrimSpace(cr.text) != "" {
						hasText = true
					}
				}
				if hasText {
					endLine(true, false)
				} else if len(pendingMarks) > 0 && len(curLine) == 0 {
					// A list item with no text of its own, followed by another block.
					endLine(true, true)
				}
				continue
			}
			// Preview only: remember the block boundary without moving any text.
			if r.breaks != nil {
				hasText := false
				for _, cr := range curLine {
					if !cr.paraSep && strings.TrimSpace(cr.text) != "" {
						hasText = true
					}
				}
				if hasText {
					curLine = append(curLine, textRun{style: tok.style, paraSep: true})
				} else if len(lines) > 0 {
					// The line before already ended; it ends at a block boundary.
					prev := lines[len(lines)-1]
					if len(prev) > 0 && !prev[len(prev)-1].paraSep {
						lines[len(lines)-1] = append(prev, textRun{style: tok.style, paraSep: true})
					}
				}
			}
			continue
		}
		if tok.newline {
			endLine(true, len(pendingMarks) > 0 && !lineHasText())
			continue
		}
		if tok.space && len(curLine) == 0 {
			continue
		}
		if !lineStarted && !tok.space {
			lineIndent = fitListIndent(tok.listIndent, maxWidth)
			lineStarted = true
		}
		w := r.runWidth(tok.text, tok.style)
		if curW+w <= limit() {
			appendToLine(tok.text, tok.style, w)
			continue
		}
		if tok.space {
			endLine(false, false)
			continue
		}
		if len(curLine) > 0 {
			endLine(false, false)
		}
		if !lineStarted {
			lineIndent = fitListIndent(tok.listIndent, maxWidth)
			lineStarted = true
		}
		if w <= limit() {
			appendToLine(tok.text, tok.style, w)
			continue
		}
		rs := []rune(tok.text)
		start := 0
		for start < len(rs) {
			end := start + 1
			for end < len(rs) && r.runWidth(string(rs[start:end+1]), tok.style) <= limit() {
				end++
			}
			chunk := string(rs[start:end])
			cw := r.runWidth(chunk, tok.style)
			appendToLine(chunk, tok.style, cw)
			start = end
			if start < len(rs) {
				endLine(false, false)
				lineIndent = fitListIndent(tok.listIndent, maxWidth)
				lineStarted = true
			}
		}
	}
	if len(curLine) > 0 || len(pendingMarks) > 0 {
		endLine(true, true)
	}
	return lines
}

func (r *htmlRenderer) drawWrappedRuns(runs []textRun, x, width, lineH float64) {
	r.drawWrappedRunsAligned(runs, x, width, lineH, "")
}

func (r *htmlRenderer) drawWrappedRunsAligned(runs []textRun, x, width, lineH float64, align string) {
	lines := r.wrapRuns(runs, width)
	for _, ln := range lines {
		r.ensureSpace(lineH)
		y := r.doc.GetY()
		r.drawLineRunsAligned(ln, x, y, width, lineH, align)
		r.doc.SetXY(x, y+lineH)
	}
}

func (r *htmlRenderer) drawLineRuns(line []textRun, x, y, lineH float64) {
	r.drawLineRunsAligned(line, x, y, 0, lineH, "")
}

func (r *htmlRenderer) drawLineRunsAligned(line []textRun, x, y, width, lineH float64, align string) {
	curX := x
	var marks []textRun
	for _, run := range line {
		if run.listMark {
			marks = append(marks, run)
		}
	}
	lineIndent := 0.0
	for _, run := range line {
		if !run.listMark && run.listIndent > 0 {
			lineIndent = run.listIndent
			break
		}
	}
	if lineIndent == 0 {
		for _, run := range marks {
			if run.listIndent > 0 {
				lineIndent = run.listIndent
				break
			}
		}
	}
	if lineIndent > 0 {
		// List item inside a table cell: the text is moved right by its
		// indent and stays left aligned, as in lists outside tables.
		x += lineIndent
		curX = x
		align = ""
	}
	if (align == "center" || align == "right") && width > 0 {
		totalW := 0.0
		for _, run := range line {
			if run.text == "" {
				continue
			}
			totalW += r.runWidth(run.text, run.style)
		}
		if totalW < width {
			if align == "center" {
				curX = x + (width-totalW)/2
			} else if align == "right" {
				curX = x + (width - totalW)
			}
		}
	}
	// Bullets and numbers of list items inside a table cell, each right
	// aligned just left of its item's text, as lists outside tables draw them.
	markScale := 1.0
	if len(marks) > 0 && lineIndent > 0 {
		deepest := 0.0
		for _, m := range marks {
			if m.listIndent > deepest {
				deepest = m.listIndent
			}
		}
		hasText := false
		for _, run := range line {
			if !run.listMark && run.listIndent > 0 {
				hasText = true
			}
		}
		if hasText && deepest > 0 {
			markScale = lineIndent / deepest
		}
	}
	for _, m := range marks {
		r.applyStyle(m.style)
		// Each marker sits just left of the text of its own list level.
		r.doc.SetXY(x-lineIndent+m.listIndent*markScale-cellListIndent, y)
		r.doc.CellFormat(cellListIndent-1, lineH, m.listMarker, "", 0, "R", false, 0, "")
	}
	r.noteDrawn(line, true)
	for _, run := range line {
		if run.anchorField != "" {
			if r.drawPlacedMark != nil {
				r.drawPlacedMark(run.anchorField, curX+run.anchorDx, y+run.anchorDy)
			}
			continue
		}
		if run.text == "" {
			continue
		}
		r.applyStyle(run.style)
		w := r.doc.GetStringWidth(run.text)
		if run.style.hasBg {
			r.doc.SetFillColor(run.style.bgR, run.style.bgG, run.style.bgB)
			r.doc.Rect(curX, y, w, lineH, "F")
		}
		r.doc.SetXY(curX, y)
		r.doc.CellFormat(w, lineH, run.text, "", 0, "L", false, 0, "")
		if run.style.strike {
			r.doc.SetDrawColor(run.style.r, run.style.g, run.style.b)
			r.doc.SetLineWidth(0.22)
			midY := y + lineH*0.54
			r.doc.Line(curX, midY, curX+w, midY)
		}
		curX += w
	}
}

func (r *htmlRenderer) ensureSpace(needed float64) {
	if r.doc.GetY()+needed > r.breakTrigger {
		r.doc.AddPage()
	}
}

// ValidateTemplateHTML checks header, body, and footer HTML for unsupported tags
// (such as <img>, <svg>, <iframe>, <form>, <video>) before a template is saved or sent.
func ValidateTemplateHTML(title, headerHTML, bodyHTML, footerHTML string) error {
	for _, fragment := range []string{headerHTML, bodyHTML, footerHTML} {
		if strings.TrimSpace(fragment) == "" {
			continue
		}
		root, err := parseHTMLFragment(fragment)
		if err != nil {
			return err
		}
		if err := validateHTMLNodes(root, title); err != nil {
			return err
		}
	}
	return nil
}

func (r *htmlRenderer) isShortTextOnlyBlock(n *html.Node) bool {
	tag := strings.ToLower(n.Data)
	switch tag {
	case "p", "h1", "h2", "h3", "h4", "h5", "h6", "div":
	default:
		return false
	}
	var b strings.Builder
	var walk func(*html.Node)
	walk = func(cur *html.Node) {
		if cur.Type == html.TextNode {
			b.WriteString(cur.Data)
		}
		for c := cur.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	walk(n)
	txt := strings.TrimSpace(b.String())
	return len(txt) > 0 && len(txt) <= 140 && !strings.Contains(txt, "{{") && !strings.Contains(txt, "[[")
}

func (r *htmlRenderer) leadingMarkInNextBlock(nodes []*html.Node, curIdx int) string {
	for j := curIdx + 1; j < len(nodes); j++ {
		n := nodes[j]
		if n.Type == html.TextNode && strings.TrimSpace(n.Data) == "" {
			continue
		}
		if n.Type != html.ElementNode {
			return ""
		}
		items := r.collectItems(n, textStyle{size: 10}, false)
		for _, it := range items {
			if it.fieldID != "" {
				if f, ok := r.fieldsByID[it.fieldID]; ok && (f.Type == store.FieldSignature || f.Type == store.FieldInitials) {
					return f.ID
				}
				return ""
			}
			if strings.TrimSpace(it.run.text) != "" {
				return ""
			}
		}
		return ""
	}
	return ""
}

func nodeIndentMM(n *html.Node) float64 {
	if n == nil {
		return 0
	}
	for _, a := range n.Attr {
		if strings.EqualFold(strings.TrimSpace(a.Key), "style") {
			return parseSafeStyle(a.Val, true).IndentPx * 0.2646
		}
	}
	return 0
}
