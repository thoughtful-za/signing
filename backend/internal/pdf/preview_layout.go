package pdf

// Page layout for the shared template preview.
//
// The preview shows the same pages as the template PDF. To guarantee the
// same page breaks and page count, the layout is read back from the PDF
// bytes that RenderA4 produces for the template: every text run, line and
// rectangle with its exact position. The PDF output itself is not changed.

import (
	"bytes"
	"compress/zlib"
	"errors"
	"fmt"
	"github.com/go-pdf/fpdf"
	"io"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"unicode/utf16"
)

// LayoutItem is one drawn thing on a preview page. Coordinates are PDF
// points, with Y measured from the top of the page.
type LayoutItem struct {
	Kind   string  `json:"kind"` // "text", "line", "rect" or "image"
	X      float64 `json:"x"`
	Y      float64 `json:"y"`
	W      float64 `json:"w,omitempty"`
	H      float64 `json:"h,omitempty"`
	X2     float64 `json:"x2,omitempty"`
	Y2     float64 `json:"y2,omitempty"`
	Text   string  `json:"text,omitempty"`
	Font   string  `json:"font,omitempty"` // sans, sans-bold, sans-italic, sans-bold-italic, serif, serif-bold, serif-italic, serif-bold-italic, mono
	Size   float64 `json:"size,omitempty"`
	Color  string  `json:"color,omitempty"`
	Fill   string  `json:"fill,omitempty"`
	Stroke string  `json:"stroke,omitempty"`
	LineW  float64 `json:"lineWidth,omitempty"`
	// Brk is set on the last text piece of a line that ends at a real break
	// from the template (a <br>, or the end of a paragraph, list item or
	// cell). It is false when the line only ended because the column was full.
	Brk bool `json:"brk,omitempty"`
	// ParaAt lists rune offsets inside Text where a new paragraph, div or
	// list item starts inside the same table cell. The PDF draws the blocks
	// run together, so only the phone layout uses this, to show them apart.
	ParaAt []int `json:"paraAt,omitempty"`
	// ParaAfter is true when a new block inside the same table cell starts
	// right after this piece, on the same PDF line.
	ParaAfter bool `json:"paraAfter,omitempty"`
	// PicID is set on an image item so the preview can load that stored picture.
	PicID string `json:"picId,omitempty"`
}

// LayoutPage is one A4 page of the preview.
type LayoutPage struct {
	Items []LayoutItem `json:"items"`
}

// PreviewLayout is the page layout of a template PDF.
type PreviewLayout struct {
	PageWidth  float64      `json:"pageWidth"`
	PageHeight float64      `json:"pageHeight"`
	Pages      []LayoutPage `json:"pages"`
}

// RenderTemplatePreviewLayout renders the template exactly as the template
// PDF preview does and returns the layout of every page of that PDF.
func RenderTemplatePreviewLayout(in RenderInput) (*PreviewLayout, error) {
	rec := &breakRecorder{hard: map[*textRun]bool{}}
	var pics []drawnPicture
	b, err := renderPackageRecorded(in, rec, &pics)
	if err != nil {
		return nil, err
	}
	l, err := ExtractLayout(b)
	if err != nil {
		return nil, err
	}
	markLineBreaks(l, rec)
	measureTextWidths(l)
	addDrawnPictures(l, pics)
	return l, nil
}

func renderPackageRecorded(in RenderInput, rec *breakRecorder, pics *[]drawnPicture) ([]byte, error) {
	b, _, err := RenderPackage(PackageRenderInput{
		Title:        in.Title,
		BusinessName: in.BrandName,
		Documents: []DocumentInput{{
			Title:                     in.Title,
			HeaderHTML:                in.HeaderHTML,
			BodyHTML:                  in.BodyHTML,
			FooterHTML:                in.FooterHTML,
			Fields:                    in.Fields,
			RequireInitialsEveryPage:  in.RequireInitialsEveryPage,
			InitialsCorner:            in.InitialsCorner,
			ExcludeFinalSignaturePage: in.ExcludeFinalSignaturePage,
			Pictures:                  in.Pictures,
		}},
		Values: in.Values,
		breaks: rec,
		drawnPics: pics,
		// Template PDFs always use the current layout.
		CellBlocksOnNewLines: true,
		CellListMarkers:      true,
		KeepIndent:           true,
		DrawPictures:         true,
		MarkLayout:           true,
		FloatMarks:           true,
	})
	return b, err
}

func addDrawnPictures(l *PreviewLayout, pics []drawnPicture) {
	if l == nil {
		return
	}
	// The renderer draws twice. Keep the last drawing of each picture on each page.
	type key struct {
		page int
		id   string
	}
	last := map[key]drawnPicture{}
	order := []key{}
	for _, p := range pics {
		k := key{p.page, p.id}
		if _, ok := last[k]; !ok {
			order = append(order, k)
		}
		last[k] = p
	}
	for _, k := range order {
		p := last[k]
		if p.page < 1 || p.page > len(l.Pages) {
			continue
		}
		const mm = 72.0 / 25.4
		l.Pages[p.page-1].Items = append(l.Pages[p.page-1].Items, LayoutItem{
			Kind:  "image",
			X:     p.x * mm,
			Y:     p.y * mm,
			W:     p.w * mm,
			H:     p.h * mm,
			PicID: p.id,
		})
	}
}

// markLineBreaks matches the recorded drawn lines to the text pieces read back
// from the PDF, and marks the last piece of each line that ends at a real break.
// Both lists follow drawing order, so they are walked together.
func markLineBreaks(l *PreviewLayout, rec *breakRecorder) {
	// The renderer draws the document twice (a measuring pass, then the final
	// pass). Keep only the final pass.
	drawn := rec.drawn
	for i := 1; i < len(drawn); i++ {
		if drawn[i].page < drawn[i-1].page {
			drawn = drawn[i:]
		}
	}
	type ref struct{ page, idx int }
	var items []ref
	for pi, p := range l.Pages {
		for ii, it := range p.Items {
			if it.Kind == "text" {
				items = append(items, ref{pi, ii})
			}
		}
	}
	text := func(k int) string { return l.Pages[items[k].page].Items[items[k].idx].Text }
	page := func(k int) int { return items[k].page + 1 }
	matchesAt := func(d drawnLine, k int) bool {
		if k+len(d.texts) > len(items) {
			return false
		}
		for j, t := range d.texts {
			if page(k+j) != d.page || text(k+j) != t {
				return false
			}
		}
		return true
	}
	matched := make([]bool, len(items))
	hardEnd := map[int]bool{}
	k := 0
	for _, d := range drawn {
		if len(d.texts) == 0 {
			continue
		}
		found := -1
		for kk := k; kk < len(items) && kk < k+30; kk++ {
			if page(kk) > d.page {
				break
			}
			if matchesAt(d, kk) {
				found = kk
				break
			}
		}
		if found < 0 {
			continue
		}
		for j := range d.texts {
			matched[found+j] = true
		}
		hardEnd[found+len(d.texts)-1] = d.hard
		markCellParagraphs(func(j int) *LayoutItem {
			return &l.Pages[items[found+j].page].Items[items[found+j].idx]
		}, d)
		k = found + len(d.texts)
	}
	// Pieces that were not drawn as wrapped lines (title, header, footer,
	// signature boxes) each end their own line.
	for k := range items {
		if !matched[k] {
			hardEnd[k] = true
		}
	}
	for k, hard := range hardEnd {
		if hard {
			l.Pages[items[k].page].Items[items[k].idx].Brk = true
		}
	}
}

// markCellParagraphs copies the block boundaries recorded for one drawn line
// onto the matching text pieces read back from the PDF.
func markCellParagraphs(item func(j int) *LayoutItem, d drawnLine) {
	if len(d.paraAt) == 0 {
		return
	}
	total := 0
	for _, t := range d.texts {
		total += len([]rune(t))
	}
	for _, off := range d.paraAt {
		if off >= total {
			item(len(d.texts) - 1).Brk = true
			continue
		}
		start := 0
		for j, t := range d.texts {
			n := len([]rune(t))
			if off == start+n {
				item(j).ParaAfter = true
				break
			}
			if off > start && off < start+n {
				it := item(j)
				it.ParaAt = append(it.ParaAt, off-start)
				break
			}
			start += n
		}
	}
}

// measureTextWidths records the width, in PDF points, that the PDF gives each
// text piece, using the same fonts. The preview uses it to draw each piece at
// its PDF width, because browsers draw the same font slightly wider.
func measureTextWidths(l *PreviewLayout) {
	doc := fpdf.New("P", "pt", "A4", "")
	registerFonts(doc)
	doc.AddPage()
	for pi := range l.Pages {
		for ii := range l.Pages[pi].Items {
			it := &l.Pages[pi].Items[ii]
			if it.Kind != "text" || it.Text == "" {
				continue
			}
			fam, st := fontFamilySans, ""
			switch it.Font {
			case "mono":
				fam = fontFamilyMono
			case "sans-bold", "serif-bold":
				st = "B"
			case "sans-italic", "serif-italic":
				st = "I"
			case "sans-bold-italic", "serif-bold-italic":
				st = "BI"
			}
			if strings.HasPrefix(it.Font, "serif") {
				fam = fontFamilySerif
			}
			size := it.Size
			if size <= 0 {
				size = 10.5
			}
			doc.SetFont(fam, st, size)
			it.W = rnd(doc.GetStringWidth(it.Text))
		}
	}
}

func absf(v float64) float64 {
	if v < 0 {
		return -v
	}
	return v
}

type pdfObj struct {
	dict   string
	stream []byte
}

var (
	reObjHeader = regexp.MustCompile(`(?m)^(\d+) (\d+) obj`)
	reRef       = regexp.MustCompile(`(\d+) \d+ R`)
)

func readObjects(b []byte) (map[int]pdfObj, error) {
	objs := map[int]pdfObj{}
	for _, m := range reObjHeader.FindAllSubmatchIndex(b, -1) {
		num, _ := strconv.Atoi(string(b[m[2]:m[3]]))
		body := b[m[1]:]
		end := bytes.Index(body, []byte("endobj"))
		if end < 0 {
			return nil, errors.New("pdf: unterminated object")
		}
		body = body[:end]
		o := pdfObj{}
		if si := bytes.Index(body, []byte("stream")); si >= 0 {
			o.dict = string(body[:si])
			data := body[si+len("stream"):]
			data = bytes.TrimPrefix(data, []byte("\r\n"))
			data = bytes.TrimPrefix(data, []byte("\n"))
			if ei := bytes.LastIndex(data, []byte("endstream")); ei >= 0 {
				data = data[:ei]
			}
			if strings.Contains(o.dict, "/FlateDecode") {
				zr, err := zlib.NewReader(bytes.NewReader(data))
				if err != nil {
					return nil, err
				}
				dec, err := io.ReadAll(zr)
				if err != nil {
					return nil, err
				}
				data = dec
			} else if strings.Contains(o.dict, "/Filter") {
				return nil, errors.New("pdf: unsupported stream filter")
			}
			o.stream = data
		} else {
			o.dict = string(body)
		}
		objs[num] = o
	}
	return objs, nil
}

func dictRef(dict, key string) (int, bool) {
	i := strings.Index(dict, key)
	if i < 0 {
		return 0, false
	}
	m := reRef.FindStringSubmatch(dict[i+len(key):])
	if m == nil {
		return 0, false
	}
	n, _ := strconv.Atoi(m[1])
	return n, true
}

func dictRefs(dict, key string) []int {
	i := strings.Index(dict, key)
	if i < 0 {
		return nil
	}
	rest := dict[i+len(key):]
	a := strings.Index(rest, "[")
	z := strings.Index(rest, "]")
	if a < 0 || z < a {
		return nil
	}
	var out []int
	for _, m := range reRef.FindAllStringSubmatch(rest[a:z], -1) {
		n, _ := strconv.Atoi(m[1])
		out = append(out, n)
	}
	return out
}

func fontKind(base string) string {
	low := strings.ToLower(base)
	family := "sans"
	if strings.Contains(low, "mono") {
		return "mono"
	}
	if strings.Contains(low, "serif") {
		family = "serif"
	}
	switch {
	case strings.HasSuffix(base, "BI"):
		return family + "-bold-italic"
	case strings.HasSuffix(base, "B"):
		return family + "-bold"
	case strings.HasSuffix(base, "I"):
		return family + "-italic"
	}
	return family
}

// ExtractLayout reads the drawn text, lines and rectangles of every page of
// a PDF written by this package's renderer.
func ExtractLayout(b []byte) (*PreviewLayout, error) {
	objs, err := readObjects(b)
	if err != nil {
		return nil, err
	}
	var pagesRoot int
	found := false
	for _, o := range objs {
		if strings.Contains(o.dict, "/Type /Catalog") {
			if n, ok := dictRef(o.dict, "/Pages"); ok {
				pagesRoot, found = n, true
			}
		}
	}
	if !found {
		return nil, errors.New("pdf: no page tree")
	}
	var pageNums []int
	var walk func(n, depth int) error
	walk = func(n, depth int) error {
		if depth > 32 {
			return errors.New("pdf: page tree too deep")
		}
		o, ok := objs[n]
		if !ok {
			return fmt.Errorf("pdf: missing object %d", n)
		}
		if strings.Contains(o.dict, "/Type /Pages") {
			for _, k := range dictRefs(o.dict, "/Kids") {
				if err := walk(k, depth+1); err != nil {
					return err
				}
			}
			return nil
		}
		pageNums = append(pageNums, n)
		return nil
	}
	if err := walk(pagesRoot, 0); err != nil {
		return nil, err
	}
	out := &PreviewLayout{PageWidth: 595.28, PageHeight: 841.89}
	if root, ok := objs[pagesRoot]; ok {
		if i := strings.Index(root.dict, "/MediaBox"); i >= 0 {
			rest := root.dict[i:]
			a := strings.Index(rest, "[")
			z := strings.Index(rest, "]")
			if a >= 0 && z > a {
				f := strings.Fields(rest[a+1 : z])
				if len(f) == 4 {
					w, e1 := strconv.ParseFloat(f[2], 64)
					h, e2 := strconv.ParseFloat(f[3], 64)
					if e1 == nil && e2 == nil {
						out.PageWidth, out.PageHeight = w, h
					}
				}
			}
		}
	}
	for _, pn := range pageNums {
		p := objs[pn]
		fonts := map[string]string{}
		if rn, ok := dictRef(p.dict, "/Resources"); ok {
			res := objs[rn].dict
			if fi := strings.Index(res, "/Font"); fi >= 0 {
				rest := res[fi:]
				a := strings.Index(rest, "<<")
				z := strings.Index(rest, ">>")
				if a >= 0 && z > a {
					fields := strings.Fields(strings.NewReplacer("<<", " ", ">>", " ").Replace(rest[a : z+2]))
					for i := 0; i+3 < len(fields); i++ {
						if strings.HasPrefix(fields[i], "/F") && fields[i+3] == "R" {
							on, _ := strconv.Atoi(fields[i+1])
							fd := objs[on].dict
							base := ""
							if bi := strings.Index(fd, "/BaseFont /"); bi >= 0 {
								base = strings.Fields(fd[bi+len("/BaseFont /"):])[0]
								base = strings.TrimRight(base, "/>")
							}
							fonts[fields[i][1:]] = fontKind(base)
						}
					}
				}
			}
		}
		var content []byte
		for _, cn := range dictRefs(p.dict, "/Contents") {
			content = append(content, objs[cn].stream...)
			content = append(content, '\n')
		}
		if cn, ok := dictRef(p.dict, "/Contents"); ok {
			content = append(objs[cn].stream, '\n')
		}
		items, err := parseContent(content, fonts, out.PageHeight)
		if err != nil {
			return nil, err
		}
		out.Pages = append(out.Pages, LayoutPage{Items: items})
	}
	return out, nil
}

// ---- content stream tokenizer ----

type tok struct {
	kind string // num, name, str, op, arr
	num  float64
	s    string
	b    []byte
}

func tokenize(c []byte) ([]tok, error) {
	var out []tok
	i := 0
	for i < len(c) {
		ch := c[i]
		switch {
		case ch == ' ' || ch == '\n' || ch == '\r' || ch == '\t' || ch == '\f' || ch == 0:
			i++
		case ch == '%':
			for i < len(c) && c[i] != '\n' {
				i++
			}
		case ch == '/':
			j := i + 1
			for j < len(c) && !isDelim(c[j]) {
				j++
			}
			out = append(out, tok{kind: "name", s: string(c[i+1 : j])})
			i = j
		case ch == '(':
			var buf []byte
			depth := 1
			j := i + 1
			for j < len(c) && depth > 0 {
				d := c[j]
				if d == '\\' && j+1 < len(c) {
					n := c[j+1]
					switch n {
					case 'n':
						buf = append(buf, '\n')
					case 'r':
						buf = append(buf, '\r')
					case 't':
						buf = append(buf, '\t')
					case 'b':
						buf = append(buf, '\b')
					case 'f':
						buf = append(buf, '\f')
					case '\n':
					case '\r':
						if j+2 < len(c) && c[j+2] == '\n' {
							j++
						}
					default:
						if n >= '0' && n <= '7' {
							v := 0
							k := 0
							for k < 3 && j+1+k < len(c) && c[j+1+k] >= '0' && c[j+1+k] <= '7' {
								v = v*8 + int(c[j+1+k]-'0')
								k++
							}
							buf = append(buf, byte(v))
							j += k - 1
						} else {
							buf = append(buf, n)
						}
					}
					j += 2
					continue
				}
				if d == '(' {
					depth++
				}
				if d == ')' {
					depth--
					if depth == 0 {
						j++
						break
					}
				}
				buf = append(buf, d)
				j++
			}
			out = append(out, tok{kind: "str", b: buf})
			i = j
		case ch == '<' && i+1 < len(c) && c[i+1] == '<':
			out = append(out, tok{kind: "op", s: "<<"})
			i += 2
		case ch == '>' && i+1 < len(c) && c[i+1] == '>':
			out = append(out, tok{kind: "op", s: ">>"})
			i += 2
		case ch == '<':
			j := bytes.IndexByte(c[i:], '>')
			if j < 0 {
				return nil, errors.New("pdf: unterminated hex string")
			}
			i += j + 1
		case ch == '[' || ch == ']':
			out = append(out, tok{kind: "op", s: string(ch)})
			i++
		default:
			j := i
			for j < len(c) && !isDelim(c[j]) {
				j++
			}
			if j == i {
				j++
			}
			w := string(c[i:j])
			if v, err := strconv.ParseFloat(w, 64); err == nil {
				out = append(out, tok{kind: "num", num: v})
			} else {
				out = append(out, tok{kind: "op", s: w})
			}
			i = j
		}
	}
	return out, nil
}

func isDelim(c byte) bool {
	return c == ' ' || c == '\n' || c == '\r' || c == '\t' || c == '\f' || c == 0 ||
		c == '(' || c == ')' || c == '<' || c == '>' || c == '[' || c == ']' || c == '/' || c == '%'
}

func decodeUTF16BE(b []byte) string {
	if len(b)%2 == 1 {
		b = b[:len(b)-1]
	}
	u := make([]uint16, 0, len(b)/2)
	for i := 0; i+1 < len(b); i += 2 {
		u = append(u, uint16(b[i])<<8|uint16(b[i+1]))
	}
	return string(utf16.Decode(u))
}

func hexColor(r, g, b float64) string {
	c := func(v float64) int {
		n := int(v*255 + 0.5)
		if n < 0 {
			n = 0
		}
		if n > 255 {
			n = 255
		}
		return n
	}
	return fmt.Sprintf("#%02x%02x%02x", c(r), c(g), c(b))
}

func rnd(v float64) float64 {
	return float64(int(v*100+0.5*sign(v))) / 100
}

func sign(v float64) float64 {
	if v < 0 {
		return -1
	}
	return 1
}

type gstate struct {
	fill, stroke string
	lw           float64
}

func parseContent(c []byte, fonts map[string]string, pageH float64) ([]LayoutItem, error) {
	toks, err := tokenize(c)
	if err != nil {
		return nil, err
	}
	items := []LayoutItem{}
	gs := gstate{fill: "#000000", stroke: "#000000", lw: 1}
	var stack []gstate
	font := "sans"
	size := 10.5
	var tx, ty float64
	var nums []float64
	var lastName string
	var lastStr []byte
	hasStr := false
	for _, t := range toks {
		switch t.kind {
		case "num":
			nums = append(nums, t.num)
			continue
		case "name":
			lastName = t.s
			continue
		case "str":
			lastStr = t.b
			hasStr = true
			continue
		}
		n := func(i int) float64 {
			if i < len(nums) {
				return nums[i]
			}
			return 0
		}
		switch t.s {
		case "q":
			stack = append(stack, gs)
		case "Q":
			if len(stack) > 0 {
				gs = stack[len(stack)-1]
				stack = stack[:len(stack)-1]
			}
		case "rg":
			if len(nums) >= 3 {
				gs.fill = hexColor(n(0), n(1), n(2))
			}
		case "RG":
			if len(nums) >= 3 {
				gs.stroke = hexColor(n(0), n(1), n(2))
			}
		case "g":
			gs.fill = hexColor(n(0), n(0), n(0))
		case "G":
			gs.stroke = hexColor(n(0), n(0), n(0))
		case "w":
			gs.lw = n(0)
		case "Tf":
			if k, ok := fonts[lastName]; ok {
				font = k
			}
			if len(nums) >= 1 {
				size = nums[len(nums)-1]
			}
		case "Td", "TD":
			tx, ty = n(0), n(1)
		case "Tm":
			if len(nums) >= 6 {
				tx, ty = n(4), n(5)
			}
		case "Tj":
			if hasStr {
				items = append(items, LayoutItem{Kind: "text", X: rnd(tx), Y: rnd(pageH - ty), Text: decodeUTF16BE(lastStr), Font: font, Size: size, Color: gs.fill})
			}
		case "m":
			tx, ty = n(0), n(1) // reuse as path start
			items = append(items, LayoutItem{Kind: "line", X: rnd(n(0)), Y: rnd(pageH - n(1)), LineW: gs.lw, Stroke: gs.stroke})
		case "l":
			if len(items) > 0 && items[len(items)-1].Kind == "line" && items[len(items)-1].X2 == 0 && items[len(items)-1].Y2 == 0 {
				items[len(items)-1].X2 = rnd(n(0))
				items[len(items)-1].Y2 = rnd(pageH - n(1))
			}
		case "re":
			x, y, w, h := n(0), n(1), n(2), n(3)
			top := pageH - (y + h)
			if h < 0 {
				top = pageH - y
				h = -h
			}
			if w < 0 {
				x += w
				w = -w
			}
			items = append(items, LayoutItem{Kind: "rect", X: rnd(x), Y: rnd(top), W: rnd(w), H: rnd(h), LineW: gs.lw})
		case "S", "s":
			if len(items) > 0 {
				it := &items[len(items)-1]
				if it.Kind == "rect" {
					it.Stroke = gs.stroke
				}
			}
		case "f", "F", "f*":
			if len(items) > 0 && items[len(items)-1].Kind == "rect" {
				items[len(items)-1].Fill = gs.fill
			}
		case "B", "B*", "b", "b*":
			if len(items) > 0 && items[len(items)-1].Kind == "rect" {
				items[len(items)-1].Fill = gs.fill
				items[len(items)-1].Stroke = gs.stroke
			}
		case "n":
			// clip or no-op path end
		}
		nums = nums[:0]
		hasStr = false
	}
	_ = sort.Ints
	return items, nil
}
