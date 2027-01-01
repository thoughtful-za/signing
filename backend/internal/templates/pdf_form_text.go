package templates

import (
	"sort"
	"strconv"
	"strings"

	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu/model"
	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu/types"
)

type tok struct {
	kind string
	s    string
	b    []byte
}

func isPDFWS(c byte) bool { return c == ' ' || c == 10 || c == 13 || c == 9 || c == 0 || c == 12 }

func isPDFDelimByte(c byte) bool {
	return isPDFWS(c) || c == '/' || c == '[' || c == ']' || c == '<' || c == '>' || c == '(' || c == ')' || c == '{' || c == '}' || c == '%'
}

func lexContent(b []byte) []tok {
	var out []tok
	i := 0
	for i < len(b) {
		c := b[i]
		switch {
		case isPDFWS(c):
			i++
		case c == '%':
			for i < len(b) && b[i] != 10 && b[i] != 13 {
				i++
			}
		case c == '(':
			depth := 1
			i++
			var sb []byte
			for i < len(b) && depth > 0 {
				ch := b[i]
				if ch == 92 && i+1 < len(b) {
					n := b[i+1]
					switch n {
					case 'n':
						sb = append(sb, 10)
					case 'r':
						sb = append(sb, 13)
					case 't':
						sb = append(sb, 9)
					case 'b', 'f':
					default:
						if n >= '0' && n <= '7' {
							v := 0
							k := 0
							for k < 3 && i+1 < len(b) && b[i+1] >= '0' && b[i+1] <= '7' {
								v = v*8 + int(b[i+1]-'0')
								i++
								k++
							}
							sb = append(sb, byte(v))
							i++
							continue
						}
						if n == 10 || n == 13 {
							i += 2
							if n == 13 && i < len(b) && b[i] == 10 {
								i++
							}
							continue
						}
						sb = append(sb, n)
					}
					i += 2
					continue
				}
				if ch == '(' {
					depth++
				}
				if ch == ')' {
					depth--
					if depth == 0 {
						i++
						break
					}
				}
				sb = append(sb, ch)
				i++
			}
			out = append(out, tok{kind: "str", b: sb})
		case c == '<' && i+1 < len(b) && b[i+1] == '<':
			out = append(out, tok{kind: "op", s: "<<"})
			i += 2
		case c == '>' && i+1 < len(b) && b[i+1] == '>':
			out = append(out, tok{kind: "op", s: ">>"})
			i += 2
		case c == '<':
			j := i + 1
			var h strings.Builder
			for j < len(b) && b[j] != '>' {
				if !isPDFWS(b[j]) {
					h.WriteByte(b[j])
				}
				j++
			}
			hs := h.String()
			if len(hs)%2 == 1 {
				hs += "0"
			}
			var sb []byte
			for k := 0; k+1 <= len(hs); k += 2 {
				v, _ := strconv.ParseUint(hs[k:k+2], 16, 8)
				sb = append(sb, byte(v))
			}
			out = append(out, tok{kind: "str", b: sb})
			i = j + 1
		case c == '[':
			out = append(out, tok{kind: "op", s: "["})
			i++
		case c == ']':
			out = append(out, tok{kind: "op", s: "]"})
			i++
		case c == '/':
			j := i + 1
			for j < len(b) && !isPDFDelimByte(b[j]) {
				j++
			}
			out = append(out, tok{kind: "name", s: string(b[i+1 : j])})
			i = j
		case c == '{' || c == '}':
			i++
		default:
			j := i
			for j < len(b) && !isPDFDelimByte(b[j]) {
				j++
			}
			s := string(b[i:j])
			if _, err := strconv.ParseFloat(s, 64); err == nil {
				out = append(out, tok{kind: "num", s: s})
			} else {
				out = append(out, tok{kind: "op", s: s})
			}
			if j == i {
				j++
			}
			i = j
		}
	}
	return out
}

type pdfMat [6]float64

func mulMat(a, b pdfMat) pdfMat {
	return pdfMat{a[0]*b[0] + a[1]*b[2], a[0]*b[1] + a[1]*b[3], a[2]*b[0] + a[3]*b[2], a[2]*b[1] + a[3]*b[3], a[4]*b[0] + a[5]*b[2] + b[4], a[4]*b[1] + a[5]*b[3] + b[5]}
}

type textRun struct {
	x, y, size float64
	text       string
}

type pdfFont struct {
	cmap    map[uint16]rune
	twoByte bool
}

func cmapCode(b []byte) uint16 {
	v := uint16(0)
	for _, x := range b {
		v = v<<8 | uint16(x)
	}
	return v
}

func utf16Runes(b []byte) []rune {
	if len(b) >= 2 && b[0] == 0xFE && b[1] == 0xFF {
		b = b[2:]
	}
	var r []rune
	for i := 0; i+1 < len(b); i += 2 {
		r = append(r, rune(b[i])<<8|rune(b[i+1]))
	}
	if len(b) == 1 {
		r = append(r, rune(b[0]))
	}
	return r
}

func parseToUnicode(b []byte) map[uint16]rune {
	m := map[uint16]rune{}
	toks := lexContent(b)
	mode := ""
	for i := 0; i < len(toks); i++ {
		t := toks[i]
		if t.kind == "op" && (t.s == "beginbfchar" || t.s == "beginbfrange") {
			mode = t.s
			continue
		}
		if t.kind == "op" && strings.HasPrefix(t.s, "endbf") {
			mode = ""
			continue
		}
		if mode == "beginbfchar" && t.kind == "str" && i+1 < len(toks) && toks[i+1].kind == "str" {
			if dst := utf16Runes(toks[i+1].b); len(dst) > 0 {
				m[cmapCode(t.b)] = dst[0]
			}
			i++
			continue
		}
		if mode == "beginbfrange" && t.kind == "str" && i+2 < len(toks) && toks[i+1].kind == "str" {
			lo := int(cmapCode(t.b))
			hi := int(cmapCode(toks[i+1].b))
			if toks[i+2].kind == "str" {
				if dst := utf16Runes(toks[i+2].b); len(dst) > 0 {
					for c := lo; c <= hi && c-lo < 65536; c++ {
						m[uint16(c)] = dst[0] + rune(c-lo)
					}
				}
				i += 2
			} else if toks[i+2].kind == "op" && toks[i+2].s == "[" {
				j := i + 3
				c := lo
				for j < len(toks) && !(toks[j].kind == "op" && toks[j].s == "]") {
					if toks[j].kind == "str" {
						if d := utf16Runes(toks[j].b); len(d) > 0 {
							m[uint16(c)] = d[0]
						}
						c++
					}
					j++
				}
				i = j
			}
		}
	}
	return m
}

func loadPDFFont(x *model.XRefTable, res types.Dict, name string) *pdfFont {
	fi := &pdfFont{}
	if res == nil {
		return fi
	}
	fo, ok := res.Find("Font")
	if !ok {
		return fi
	}
	fd := derefDict(x, fo)
	if fd == nil {
		return fi
	}
	o, ok := fd.Find(name)
	if !ok {
		return fi
	}
	d := derefDict(x, o)
	if d == nil {
		return fi
	}
	if dictName(d, "Subtype") == "Type0" {
		fi.twoByte = true
	}
	if strings.HasPrefix(dictName(d, "Encoding"), "Identity") {
		fi.twoByte = true
	}
	if tu, ok := d.Find("ToUnicode"); ok {
		if sd, _, err := x.DereferenceStreamDict(tu); err == nil && sd != nil {
			if sd.Decode() == nil {
				fi.cmap = parseToUnicode(sd.Content)
			}
		}
	}
	return fi
}

func decodeFontBytes(b []byte, fi *pdfFont) string {
	var sb strings.Builder
	if fi != nil && fi.twoByte {
		for i := 0; i+1 < len(b); i += 2 {
			c := uint16(b[i])<<8 | uint16(b[i+1])
			if fi.cmap != nil {
				if r, ok := fi.cmap[c]; ok {
					sb.WriteRune(r)
					continue
				}
			}
			if c >= 32 {
				sb.WriteRune(rune(c))
			}
		}
		return sb.String()
	}
	for _, c := range b {
		if fi != nil && fi.cmap != nil {
			if r, ok := fi.cmap[uint16(c)]; ok {
				sb.WriteRune(r)
				continue
			}
		}
		if c == 0x85 {
			sb.WriteRune(0x2026)
			continue
		}
		if c < 32 && c != 9 {
			continue
		}
		sb.WriteRune(rune(c))
	}
	return sb.String()
}

func tokNum(t tok) float64 { v, _ := strconv.ParseFloat(t.s, 64); return v }

func extractTextRuns(x *model.XRefTable, content []byte, res types.Dict, base pdfMat, depth int) []textRun {
	var runs []textRun
	toks := lexContent(content)
	ctm := base
	var stack []pdfMat
	tm := pdfMat{1, 0, 0, 1, 0, 0}
	tlm := tm
	leading := 0.0
	size := 10.0
	var fi *pdfFont
	fonts := map[string]*pdfFont{}
	var operands []tok
	show := func(s string) {
		if s == "" {
			return
		}
		tr := mulMat(tm, ctm)
		sz := size
		if tr[3] != 0 && tr[3] < 0 {
			sz = -sz
		}
		runs = append(runs, textRun{x: tr[4], y: tr[5], size: absF(size * tr[0]), text: s})
		_ = sz
	}
	for _, t := range toks {
		if t.kind != "op" {
			operands = append(operands, t)
			continue
		}
		n := len(operands)
		switch t.s {
		case "q":
			stack = append(stack, ctm)
		case "Q":
			if len(stack) > 0 {
				ctm = stack[len(stack)-1]
				stack = stack[:len(stack)-1]
			}
		case "cm":
			if n >= 6 {
				var m pdfMat
				for k := 0; k < 6; k++ {
					m[k] = tokNum(operands[n-6+k])
				}
				ctm = mulMat(m, ctm)
			}
		case "BT":
			tm = pdfMat{1, 0, 0, 1, 0, 0}
			tlm = tm
		case "Tm":
			if n >= 6 {
				for k := 0; k < 6; k++ {
					tm[k] = tokNum(operands[n-6+k])
				}
				tlm = tm
			}
		case "Td", "TD":
			if n >= 2 {
				tx, ty := tokNum(operands[n-2]), tokNum(operands[n-1])
				if t.s == "TD" {
					leading = -ty
				}
				tlm = mulMat(pdfMat{1, 0, 0, 1, tx, ty}, tlm)
				tm = tlm
			}
		case "TL":
			if n >= 1 {
				leading = tokNum(operands[n-1])
			}
		case "T*":
			tlm = mulMat(pdfMat{1, 0, 0, 1, 0, -leading}, tlm)
			tm = tlm
		case "Tf":
			if n >= 2 {
				size = tokNum(operands[n-1])
				if operands[n-2].kind == "name" {
					nm := operands[n-2].s
					if f, ok := fonts[nm]; ok {
						fi = f
					} else {
						fi = loadPDFFont(x, res, nm)
						fonts[nm] = fi
					}
				}
			}
		case "Tj":
			if n >= 1 && operands[n-1].kind == "str" {
				show(decodeFontBytes(operands[n-1].b, fi))
			}
		case "'", "\"":
			tlm = mulMat(pdfMat{1, 0, 0, 1, 0, -leading}, tlm)
			tm = tlm
			if n >= 1 && operands[n-1].kind == "str" {
				show(decodeFontBytes(operands[n-1].b, fi))
			}
		case "TJ":
			var sb strings.Builder
			start := 0
			for k := n - 1; k >= 0; k-- {
				if operands[k].kind == "op" && operands[k].s == "[" {
					start = k + 1
					break
				}
			}
			for k := start; k < n; k++ {
				if operands[k].kind == "str" {
					sb.WriteString(decodeFontBytes(operands[k].b, fi))
				} else if operands[k].kind == "num" && tokNum(operands[k]) < -180 {
					sb.WriteString(" ")
				}
			}
			show(sb.String())
		case "Do":
			if depth < 4 && n >= 1 && operands[n-1].kind == "name" && res != nil {
				if xo, ok := res.Find("XObject"); ok {
					xd := derefDict(x, xo)
					if xd != nil {
						if o, ok := xd.Find(operands[n-1].s); ok {
							if sd, _, err := x.DereferenceStreamDict(o); err == nil && sd != nil && dictName(sd.Dict, "Subtype") == "Form" {
								_ = sd.Decode()
								m := ctm
								if mx, ok := sd.Dict["Matrix"].(types.Array); ok && len(mx) == 6 {
									var mm pdfMat
									for k := 0; k < 6; k++ {
										if f, err := x.DereferenceNumber(mx[k]); err == nil {
											mm[k] = f
										}
									}
									m = mulMat(mm, ctm)
								}
								r2 := res
								if rr, ok := sd.Dict.Find("Resources"); ok {
									if d2 := derefDict(x, rr); d2 != nil {
										r2 = d2
									}
								}
								runs = append(runs, extractTextRuns(x, sd.Content, r2, m, depth+1)...)
							}
						}
					}
				}
			}
		}
		if t.s != "[" && t.s != "]" {
			operands = operands[:0]
		} else {
			operands = append(operands, t)
		}
	}
	return runs
}

func absF(f float64) float64 {
	if f < 0 {
		return -f
	}
	return f
}

type flowLine struct {
	page  int
	y     float64
	runs  []textRun
	items []flowItem // text pieces and inserted fields, ordered by x
}

type flowItem struct {
	x     float64
	text  string
	field int // index into placed fields, -1 for text
}

func groupFlowLines(page int, runs []textRun) []*flowLine {
	sort.SliceStable(runs, func(i, j int) bool {
		if absF(runs[i].y-runs[j].y) > 2.5 {
			return runs[i].y > runs[j].y
		}
		return runs[i].x < runs[j].x
	})
	var lines []*flowLine
	for _, r := range runs {
		if len(lines) > 0 && absF(lines[len(lines)-1].y-r.y) <= 2.5 {
			lines[len(lines)-1].runs = append(lines[len(lines)-1].runs, r)
			continue
		}
		lines = append(lines, &flowLine{page: page, y: r.y, runs: []textRun{r}})
	}
	return lines
}
