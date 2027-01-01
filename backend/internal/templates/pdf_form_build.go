package templates

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"html"
	"regexp"
	"sort"
	"strings"
	"unicode"

	"github.com/pdfcpu/pdfcpu/pkg/api"
	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu/model"
)

const (
	ffRequired   = 1 << 1
	ffMultiline  = 1 << 12
	ffRadio      = 1 << 15
	ffPushbutton = 1 << 16
	ffCombo      = 1 << 17
)

type placedField struct {
	spec       FormFieldSpec
	page       int
	rect       [4]float64
	has        bool
	order      int
	src        pdfFormField
	original   string
	fixedLabel bool
}

var dateWordRe = regexp.MustCompile(`(?i)\b(date|dated|dob|birth)\b|date`)
var initialsWordRe = regexp.MustCompile(`(?i)\binitials?\b|initial`)
var signatureWordRe = regexp.MustCompile(`(?i)signature|\bsign\b|\bsigned\b`)
var businessWordRe = regexp.MustCompile(`(?i)employer|company|business|landlord|lessor|seller|supplier|provider|contractor|creditor|organisation|organization|responsible party|information officer|practice|firm`)
var clientWordRe = regexp.MustCompile(`(?i)employee|tenant|lessee|client|customer|buyer|applicant|borrower|data subject|complainant|requester|member|patient|student|guardian|parent`)

func cleanLabel(s string) string {
	s = strings.ReplaceAll(s, "_", " ")
	s = strings.ReplaceAll(s, "—", "-")
	s = strings.Join(strings.Fields(s), " ")
	s = strings.TrimRight(s, " :.")
	s = strings.TrimSpace(s)
	if len([]rune(s)) > 120 {
		s = string([]rune(s)[:120])
	}
	return s
}

func slugID(label string, used map[string]bool) string {
	var sb strings.Builder
	for _, r := range strings.ToLower(label) {
		if r >= 'a' && r <= 'z' || r >= '0' && r <= '9' {
			sb.WriteRune(r)
		} else if sb.Len() > 0 && !strings.HasSuffix(sb.String(), "_") {
			sb.WriteByte('_')
		}
	}
	id := strings.Trim(sb.String(), "_")
	if id == "" || id[0] < 'a' || id[0] > 'z' {
		id = "field_" + id
		id = strings.Trim(id, "_")
	}
	if len(id) > 40 {
		id = strings.Trim(id[:40], "_")
	}
	base := id
	for n := 2; used[id]; n++ {
		id = base + "_" + formItoa(n)
	}
	used[id] = true
	return id
}

func formItoa(n int) string {
	if n == 0 {
		return "0"
	}
	var b []byte
	for n > 0 {
		b = append([]byte{byte('0' + n%10)}, b...)
		n /= 10
	}
	return string(b)
}

func guessParty(text string) string {
	b := businessWordRe.MatchString(text)
	c := clientWordRe.MatchString(text)
	if b && !c {
		return "company"
	}
	return "client"
}

func mapFormField(f pdfFormField, used map[string]bool) (FormFieldSpec, bool) {
	label := cleanLabel(f.alt)
	if label == "" || genericFieldName(label) {
		if n := cleanLabel(lastNamePart(f.name)); n != "" && !genericFieldName(n) {
			label = n
		}
	}
	if label == "" {
		label = cleanLabel(lastNamePart(f.name))
	}
	if label == "" {
		label = "Field"
	}
	words := f.name + " " + f.alt
	spec := FormFieldSpec{Label: label, Required: f.ff&ffRequired != 0, Party: guessParty(words)}
	w, h := 0.0, 0.0
	if len(f.widgets) > 0 && f.widgets[0].hasRect {
		r := f.widgets[0].rect
		w, h = r[2]-r[0], r[3]-r[1]
	}
	switch f.ft {
	case "Btn":
		if f.ff&ffPushbutton != 0 {
			return spec, false
		}
		if f.ff&ffRadio != 0 {
			spec.Type = "radio"
			spec.Options = radioOptions(f)
			if len(spec.Options) < 2 {
				spec.Type = "checkbox"
				spec.Options = nil
			}
		} else {
			spec.Type = "checkbox"
		}
	case "Ch":
		spec.Type = "dropdown"
		spec.Options = cleanOptions(f.opts)
		if len(spec.Options) < 2 {
			spec.Type = "short"
			spec.Options = nil
		}
	case "Sig":
		spec.Type = "signature"
		if initialsWordRe.MatchString(words) || (w > 0 && w <= 60 && h <= 40) {
			spec.Type = "initials"
		}
	default: // Tx and unknown
		spec.Type, spec.AutoFillSigningDate = formTextFieldType(f, w, h)
		if f.maxLen > 0 && f.maxLen <= 5000 {
			spec.MaxLength = f.maxLen
		}
	}
	spec.ID = slugID(label, used)
	spec.originalLabel = label
	cleaned := formFieldMetadata(f)
	if cleaned != "" {
		spec.Label = cleaned
	} else {
		spec.Label = tidyFormLabel(label)
		if spec.Label == "" {
			spec.Label = "Field"
		}
		// Keep generic source names recognisable for contextual labelling.
		if poorLabel(label) {
			spec.Label = label
		}
	}
	if spec.Type == "signature" && strings.EqualFold(strings.TrimSpace(f.alt), "") && genericFieldName(label) {
		spec.Label = "Signature"
	} else if spec.Type == "signature" || spec.Type == "date" {
		if formJunkLabel(spec.Label) {
			c := tidyFormLabel(label)
			if strings.EqualFold(c, "signature") || strings.EqualFold(c, "date") {
				spec.Label = c
			}
		}
	}
	if strings.Contains(strings.ToLower(f.name+" "+f.alt), ":signer:signature") {
		spec.Label = "Signature"
	}
	return spec, true
}

func lastNamePart(n string) string {
	parts := strings.Split(n, ".")
	return parts[len(parts)-1]
}

var genericNameRe = regexp.MustCompile(`(?i)^(text|check ?box|radio ?button|combo ?box|list ?box|dropdown|button|signature|field|untitled)[ _]*\d*$`)

func genericFieldName(s string) bool { return genericNameRe.MatchString(strings.TrimSpace(s)) }

func radioOptions(f pdfFormField) []string {
	var opts []string
	if len(f.opts) > 0 {
		opts = cleanOptions(f.opts)
	}
	if len(opts) < 2 {
		opts = nil
		for _, w := range f.widgets {
			if w.exportName != "" && w.exportName != "Off" {
				opts = append(opts, cleanLabel(w.exportName))
			}
		}
	}
	bad := len(opts) < 2
	for _, o := range opts {
		if strings.EqualFold(o, "None") {
			bad = true
		}
	}
	if bad && len(f.widgets) >= 2 {
		opts = nil
	}
	if len(opts) < 2 && len(f.widgets) >= 2 {
		opts = nil
		for i := range f.widgets {
			opts = append(opts, "Option "+formItoa(i+1))
		}
	}
	return opts
}

func cleanOptions(in []string) []string {
	var out []string
	seen := map[string]bool{}
	for _, o := range in {
		o = cleanLabel(o)
		if o == "" || seen[strings.ToLower(o)] {
			continue
		}
		seen[strings.ToLower(o)] = true
		out = append(out, o)
		if len(out) >= 30 {
			break
		}
	}
	return out
}

// buildFillablePDF converts a PDF with form fields into HTML with [[id]]
// blocks. ok is false when the PDF has no form fields.
func buildFillablePDF(data []byte) (string, formImport, bool) {
	fields, xfa, ok := readPDFForm(data)
	if !ok {
		return "", formImport{}, false
	}
	fi := formImport{XFA: xfa}
	used := map[string]bool{}
	var placed []placedField
	for _, f := range fields {
		spec, keep := mapFormField(f, used)
		if !keep {
			continue
		}
		fi.Found++
		pf := placedField{spec: spec, order: len(placed), src: f, original: spec.originalLabel}
		// Use the first widget that has a position. Radio groups use their first option.
		for _, w := range f.widgets {
			if w.hasRect && w.page > 0 {
				pf.page, pf.rect, pf.has = w.page, w.rect, true
				break
			}
		}
		if !pf.has {
			for _, w := range f.widgets {
				if w.page > 0 {
					pf.page = w.page
					break
				}
			}
		}
		placed = append(placed, pf)
	}
	if fi.Found == 0 {
		return "", formImport{}, false
	}
	lines, pageCount := pdfFlowLines(data)
	htmlOut := placeFieldsInFlow(lines, pageCount, placed)
	refineFormFields(placed, htmlOut)
	for i := range placed {
		fi.Fields = append(fi.Fields, placed[i].spec)
	}
	htmlOut = relabelFromContext(htmlOut, &fi, placed)
	htmlOut = mergeFormDateParts(htmlOut, &fi, placed)
	for i := range fi.Fields {
		fi.Fields[i].Placed = strings.Contains(htmlOut, "[["+fi.Fields[i].ID+"]]")
	}
	missing := 0
	for _, f := range fi.Fields {
		if !f.Placed {
			missing++
		}
	}
	if missing > 0 {
		fi.Problem = formItoa(missing) + " of " + formItoa(fi.Found) + " form fields could not be placed"
	}
	return htmlOut, fi, true
}

func pdfFlowLines(data []byte) ([]*flowLine, int) {
	defer func() { recover() }()
	ctx, err := api.ReadAndValidate(bytes.NewReader(data), relaxedPDFConfig())
	if err != nil || ctx == nil {
		return nil, 0
	}
	x := ctx.XRefTable
	var all []*flowLine
	for p := 1; p <= ctx.PageCount; p++ {
		d, _, inh, err := x.PageDict(p, false)
		if err != nil {
			continue
		}
		bb, _ := x.PageContent(d, p)
		var res = inh.Resources
		runs := extractTextRuns(x, bb, res, pdfMat{1, 0, 0, 1, 0, 0}, 0)
		all = append(all, groupFlowLines(p, runs)...)
	}
	_ = model.ValidationRelaxed
	return all, ctx.PageCount
}

// placeFieldsInFlow inserts each field token into the text line at the
// field's position. Fields without a position go at the end of their page.
func placeFieldsInFlow(lines []*flowLine, pageCount int, placed []placedField) string {
	for _, l := range lines {
		prevEnd := -1.0
		for _, r := range l.runs {
			txt := r.text
			if strings.TrimSpace(txt) == "" {
				if prevEnd >= 0 {
					prevEnd = r.x
				}
				continue
			}
			if len(l.items) > 0 && prevEnd >= 0 && r.x-prevEnd > 1.2 && !strings.HasSuffix(l.items[len(l.items)-1].text, " ") && !strings.HasPrefix(txt, " ") {
				txt = " " + txt
			}
			l.items = append(l.items, flowItem{x: r.x, text: txt, field: -1})
			prevEnd = r.x + float64(len([]rune(r.text)))*r.size*0.5
		}
	}
	type insertion struct {
		line *flowLine
		item flowItem
	}
	var tail []insertion // fields appended after a page
	for i := range placed {
		pf := &placed[i]
		token := "[[" + pf.spec.ID + "]]"
		if !pf.has {
			tail = append(tail, insertion{line: &flowLine{page: maxInt(pf.page, 1)}, item: flowItem{text: token, field: i}})
			continue
		}
		cy := (pf.rect[1] + pf.rect[3]) / 2
		var best *flowLine
		bestDist := 1e9
		for _, l := range lines {
			if l.page != pf.page || len(l.items) == 0 {
				continue
			}
			// A line belongs to the field when its baseline is inside the
			// widget or just below it.
			d := 1e9
			if l.y >= pf.rect[1]-3 && l.y <= pf.rect[3]+1 {
				d = absF(l.y-cy) / 4
			} else if l.y < pf.rect[1]-3 && pf.rect[1]-l.y < 6 {
				d = pf.rect[1] - l.y
			} else if l.y > pf.rect[3]+1 && l.y-pf.rect[3] < 4 {
				d = l.y - pf.rect[3] + 2
			}
			if d < bestDist {
				bestDist, best = d, l
			}
		}
		if best == nil {
			// No text on the same line: make a new line at the widget.
			nl := &flowLine{page: pf.page, y: cy}
			lines = append(lines, nl)
			best = nl
		}
		best.items = append(best.items, flowItem{x: pf.rect[0], text: token, field: i})
	}
	sort.SliceStable(lines, func(a, b int) bool {
		if lines[a].page != lines[b].page {
			return lines[a].page < lines[b].page
		}
		return lines[a].y > lines[b].y
	})
	var out strings.Builder
	curPage := 0
	emitTail := func(page int) {
		for _, t := range tail {
			if t.line.page == page {
				label := placed[t.item.field].spec.Label
				out.WriteString("<p>" + html.EscapeString(label) + ": " + t.item.text + "</p>")
			}
		}
	}
	for _, l := range lines {
		if l.page != curPage {
			if curPage > 0 {
				emitTail(curPage)
			}
			curPage = l.page
		}
		if len(l.items) == 0 {
			continue
		}
		sort.SliceStable(l.items, func(a, b int) bool { return l.items[a].x < l.items[b].x })
		var sb strings.Builder
		for k, it := range l.items {
			if it.field >= 0 && sb.Len() > 0 && !strings.HasSuffix(sb.String(), " ") {
				sb.WriteString(" ")
			}
			if it.field >= 0 {
				sb.WriteString(it.text)
				if k+1 < len(l.items) && !strings.HasPrefix(l.items[k+1].text, " ") {
					sb.WriteString(" ")
				}
				continue
			}
			sb.WriteString(html.EscapeString(it.text))
		}
		text := strings.TrimSpace(sb.String())
		if text == "" {
			continue
		}
		tag := "p"
		if isHeadingLine(l, text) {
			tag = "h2"
		}
		out.WriteString("<" + tag + ">" + text + "</" + tag + ">")
	}
	if curPage > 0 {
		emitTail(curPage)
	}
	for p := curPage + 1; p <= pageCount+1; p++ {
		emitTail(p)
	}
	// Fields whose page is unknown.
	for _, t := range tail {
		if t.line.page > pageCount+1 || t.line.page < 1 {
			out.WriteString("<p>" + html.EscapeString(placed[t.item.field].spec.Label) + ": " + t.item.text + "</p>")
		}
	}
	return out.String()
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}

func isHeadingLine(l *flowLine, text string) bool {
	if len(l.runs) == 0 || len([]rune(text)) > 90 {
		return false
	}
	letters, upper := 0, 0
	for _, r := range text {
		if unicode.IsLetter(r) {
			letters++
			if unicode.IsUpper(r) {
				upper++
			}
		}
	}
	return letters >= 3 && upper*10 >= letters*8
}

func encodeFormMarker(fi formImport) string {
	b, _ := json.Marshal(fi)
	return "<p>" + formMarkerPrefix + base64.RawURLEncoding.EncodeToString(b) + formMarkerSuffix + "</p>"
}

var formMarkerRe = regexp.MustCompile(`(?s)<p>\s*\[\[sgform:([A-Za-z0-9_-]+)\]\]\s*</p>|\[\[sgform:([A-Za-z0-9_-]+)\]\]`)

// splitFormMarker removes the hidden form field marker from imported HTML.
func splitFormMarker(s string) (string, *formImport) {
	m := formMarkerRe.FindStringSubmatch(s)
	if m == nil {
		return s, nil
	}
	enc := m[1]
	if enc == "" {
		enc = m[2]
	}
	raw, err := base64.RawURLEncoding.DecodeString(enc)
	if err != nil {
		return formMarkerRe.ReplaceAllString(s, ""), nil
	}
	var fi formImport
	if json.Unmarshal(raw, &fi) != nil {
		return formMarkerRe.ReplaceAllString(s, ""), nil
	}
	return formMarkerRe.ReplaceAllString(s, ""), &fi
}
