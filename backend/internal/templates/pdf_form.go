package templates

import (
	"bytes"
	"strings"

	"github.com/pdfcpu/pdfcpu/pkg/api"
	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu/model"
	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu/types"
)

// Fillable PDF import. A PDF with AcroForm fields (or an XFA form) is read with
// pdfcpu, a pure Go library, so no poppler is needed on the Lambda. Each form
// field becomes a template block placed at the field's position in the text.

const formMarkerPrefix = "[[sgform:"
const formMarkerSuffix = "]]"

// FormFieldSpec is one template block created from a PDF form field.
type FormFieldSpec struct {
	ID                  string   `json:"id"`
	Type                string   `json:"type"`
	Label               string   `json:"label"`
	Party               string   `json:"party"`
	Options             []string `json:"options,omitempty"`
	Required            bool     `json:"required"`
	MaxLength           int      `json:"maxLength,omitempty"`
	AutoFillSigningDate bool     `json:"autoFillSigningDate,omitempty"`
	MergedDateParts     []string `json:"mergedDateParts,omitempty"`
	Placed              bool     `json:"placed"`
	originalLabel       string
}

type formImport struct {
	Found   int             `json:"found"`
	Fields  []FormFieldSpec `json:"fields"`
	XFA     bool            `json:"xfa,omitempty"`
	Problem string          `json:"problem,omitempty"`
}

type pdfWidget struct {
	page       int
	rect       [4]float64
	hasRect    bool
	exportName string
}

type pdfFormField struct {
	name    string
	alt     string
	ft      string
	ff      int
	maxLen  int
	opts    []string
	dateFmt bool
	widgets []pdfWidget
}

func relaxedPDFConfig() *model.Configuration {
	c := model.NewDefaultConfiguration()
	c.ValidationMode = model.ValidationRelaxed
	return c
}

func derefDict(x *model.XRefTable, o types.Object) types.Dict {
	if o == nil {
		return nil
	}
	d, err := x.DereferenceDict(o)
	if err != nil {
		return nil
	}
	return d
}

func dictName(d types.Dict, key string) string {
	if d == nil {
		return ""
	}
	if n, ok := d[key].(types.Name); ok {
		return string(n)
	}
	return ""
}

func dictString(x *model.XRefTable, d types.Dict, key string) string {
	if d == nil {
		return ""
	}
	o, ok := d.Find(key)
	if !ok {
		return ""
	}
	o, err := x.Dereference(o)
	if err != nil {
		return ""
	}
	switch s := o.(type) {
	case types.StringLiteral:
		v, err := types.StringLiteralToString(s)
		if err == nil {
			return v
		}
	case types.HexLiteral:
		v, err := types.HexLiteralToString(s)
		if err == nil {
			return v
		}
	}
	return ""
}

func dictInt(x *model.XRefTable, d types.Dict, key string) (int, bool) {
	if d == nil {
		return 0, false
	}
	o, ok := d.Find(key)
	if !ok {
		return 0, false
	}
	n, err := x.DereferenceInteger(o)
	if err != nil || n == nil {
		return 0, false
	}
	return n.Value(), true
}

func dictArray(x *model.XRefTable, d types.Dict, key string) types.Array {
	if d == nil {
		return nil
	}
	o, ok := d.Find(key)
	if !ok {
		return nil
	}
	a, err := x.DereferenceArray(o)
	if err != nil {
		return nil
	}
	return a
}

func rectOf(x *model.XRefTable, d types.Dict) ([4]float64, bool) {
	var r [4]float64
	a := dictArray(x, d, "Rect")
	if len(a) != 4 {
		return r, false
	}
	for i := 0; i < 4; i++ {
		f, err := x.DereferenceNumber(a[i])
		if err != nil {
			return r, false
		}
		r[i] = f
	}
	if r[0] > r[2] {
		r[0], r[2] = r[2], r[0]
	}
	if r[1] > r[3] {
		r[1], r[3] = r[3], r[1]
	}
	return r, true
}

// readPDFForm returns the logical form fields of a PDF. ok is false when the
// PDF has no form fields at all.
func readPDFForm(data []byte) (fields []pdfFormField, xfa bool, ok bool) {
	defer func() {
		if recover() != nil {
			fields, ok = nil, false
		}
	}()
	ctx, err := api.ReadAndValidate(bytes.NewReader(data), relaxedPDFConfig())
	if err != nil || ctx == nil {
		return nil, false, false
	}
	x := ctx.XRefTable
	if x.Form == nil {
		return nil, false, false
	}
	_, xfa = x.Form.Find("XFA")
	pages := map[int]int{}
	for p := 1; p <= ctx.PageCount; p++ {
		if ref, err := x.PageDictIndRef(p); err == nil && ref != nil {
			pages[ref.ObjectNumber.Value()] = p
		}
	}
	roots := dictArray(x, x.Form, "Fields")
	seen := map[int]bool{}
	for _, o := range roots {
		walkFormField(x, o, inherited{}, pages, seen, 0, &fields)
	}
	if len(fields) == 0 && xfa {
		fields = readXFAFields(x)
	}
	if len(fields) == 0 {
		return nil, xfa, false
	}
	return fields, xfa, true
}

type inherited struct {
	ft     string
	ff     int
	name   []string
	alt    string
	maxLen int
	opts   []string
	date   bool
}

func walkFormField(x *model.XRefTable, o types.Object, inh inherited, pages map[int]int, seen map[int]bool, depth int, out *[]pdfFormField) {
	if depth > 32 {
		return
	}
	if ref, ok := o.(types.IndirectRef); ok {
		n := ref.ObjectNumber.Value()
		if seen[n] {
			return
		}
		seen[n] = true
	}
	d := derefDict(x, o)
	if d == nil {
		return
	}
	cur := inh
	if ft := dictName(d, "FT"); ft != "" {
		cur.ft = ft
	}
	if ff, ok := dictInt(x, d, "Ff"); ok {
		cur.ff = ff
	}
	if ml, ok := dictInt(x, d, "MaxLen"); ok {
		cur.maxLen = ml
	}
	if t := dictString(x, d, "T"); t != "" {
		cur.name = append(append([]string{}, inh.name...), t)
	}
	if tu := dictString(x, d, "TU"); tu != "" {
		cur.alt = tu
	}
	if opts := readOptions(x, d); len(opts) > 0 {
		cur.opts = opts
	}
	if hasDateFormat(x, d) {
		cur.date = true
	}
	kids := dictArray(x, d, "Kids")
	var childFields []types.Object
	var widgets []types.Dict
	for _, k := range kids {
		kd := derefDict(x, k)
		if kd == nil {
			continue
		}
		if isChildField(x, kd) {
			childFields = append(childFields, k)
			continue
		}
		widgets = append(widgets, kd)
	}
	for _, c := range childFields {
		walkFormField(x, c, cur, pages, seen, depth+1, out)
	}
	if len(childFields) > 0 && len(widgets) == 0 {
		return
	}
	if dictName(d, "Subtype") == "Widget" || len(kids) == 0 {
		if len(widgets) == 0 {
			widgets = append(widgets, d)
		}
	}
	if cur.ft == "" && len(widgets) == 0 {
		return
	}
	f := pdfFormField{
		name:    strings.Join(cur.name, "."),
		alt:     cur.alt,
		ft:      cur.ft,
		ff:      cur.ff,
		maxLen:  cur.maxLen,
		opts:    cur.opts,
		dateFmt: cur.date,
	}
	if f.ft == "" {
		for _, w := range widgets {
			if ft := dictName(w, "FT"); ft != "" {
				f.ft = ft
				break
			}
		}
	}
	if f.ft == "Btn" && f.ff&radioFlag == 0 && len(widgets) > 1 {
		// Word groups separate tick boxes under one parent. Each tick box is
		// its own checkbox unless the group is a radio group.
		for wi, w := range widgets {
			one := f
			one.widgets = nil
			one.name = f.name + "." + itoaNum(wi)
			pw := widgetOf(x, w, pages)
			if hasDateFormat(x, w) {
				one.dateFmt = true
			}
			one.widgets = append(one.widgets, pw)
			*out = append(*out, one)
		}
		return
	}
	for _, w := range widgets {
		pw := pdfWidget{}
		pw.rect, pw.hasRect = rectOf(x, w)
		if p, ok := w.Find("P"); ok {
			if ref, ok := p.(types.IndirectRef); ok {
				pw.page = pages[ref.ObjectNumber.Value()]
			}
		}
		pw.exportName = widgetExport(x, w)
		if !f.dateFmt && hasDateFormat(x, w) {
			f.dateFmt = true
		}
		f.widgets = append(f.widgets, pw)
	}
	// A field whose only kids are other fields was already handled.
	if len(f.widgets) == 0 && len(childFields) > 0 {
		return
	}
	*out = append(*out, f)
}

func widgetExport(x *model.XRefTable, w types.Dict) string {
	ap := derefDict(x, w["AP"])
	if ap == nil {
		return ""
	}
	n, ok := ap.Find("N")
	if !ok {
		return ""
	}
	nd, err := x.DereferenceDict(n)
	if err != nil || nd == nil {
		return ""
	}
	for k := range nd {
		if k != "Off" {
			return string(k)
		}
	}
	return ""
}

func readOptions(x *model.XRefTable, d types.Dict) []string {
	a := dictArray(x, d, "Opt")
	var out []string
	for _, o := range a {
		o, err := x.Dereference(o)
		if err != nil {
			continue
		}
		switch s := o.(type) {
		case types.StringLiteral:
			if v, err := types.StringLiteralToString(s); err == nil {
				out = append(out, v)
			}
		case types.HexLiteral:
			if v, err := types.HexLiteralToString(s); err == nil {
				out = append(out, v)
			}
		case types.Array:
			// [export display]
			pick := len(s) - 1
			if pick >= 0 {
				dd := types.Dict{"v": s[pick]}
				if v := dictString(x, dd, "v"); v != "" {
					out = append(out, v)
				}
			}
		}
	}
	return out
}

func hasDateFormat(x *model.XRefTable, d types.Dict) bool {
	aa := derefDict(x, d["AA"])
	if aa == nil {
		return false
	}
	for _, key := range []string{"F", "K"} {
		js := dictString(x, aa, key)
		if ad := derefDict(x, aa[key]); ad != nil && js == "" {
			js = dictString(x, ad, "JS")
			if js == "" {
				if o, ok := ad.Find("JS"); ok {
					if sd, _, err := x.DereferenceStreamDict(o); err == nil && sd != nil && sd.Decode() == nil {
						js = string(sd.Content)
					}
				}
			}
		}
		if strings.Contains(js, "AFDate") || strings.Contains(js, "AFTime") {
			return true
		}
	}
	return false
}

// isChildField reports whether a kid is a separate field rather than another
// widget of the same field. Word names the widgets of one field "0", "1", ...
func isChildField(x *model.XRefTable, kd types.Dict) bool {
	if len(dictArray(x, kd, "Kids")) > 0 {
		return true
	}
	t := strings.TrimSpace(dictString(x, kd, "T"))
	if t == "" {
		return false
	}
	for _, r := range t {
		if r < '0' || r > '9' {
			return true
		}
	}
	return false
}

const radioFlag = 1 << 15

func itoaNum(n int) string {
	return string(rune('a'+n%26)) + string(rune('0'+n/26%10))
}

func widgetOf(x *model.XRefTable, w types.Dict, pages map[int]int) pdfWidget {
	pw := pdfWidget{}
	pw.rect, pw.hasRect = rectOf(x, w)
	if p, ok := w.Find("P"); ok {
		if ref, ok := p.(types.IndirectRef); ok {
			pw.page = pages[ref.ObjectNumber.Value()]
		}
	}
	pw.exportName = widgetExport(x, w)
	return pw
}
