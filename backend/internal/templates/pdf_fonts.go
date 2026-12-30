package templates

// Font-aware PDF text decoding.
//
// Many PDFs, including ones written by LibreOffice, store text as glyph ids of
// subset fonts in hex strings, for example [<01>2<02>]TJ. Each subset font has
// its own ToUnicode CMap, and the same glyph id means different letters in
// different fonts. Decoding every string with one merged CMap turns such PDFs
// into unreadable characters. This file maps each page content stream to the
// fonts in its page resources, so every string is decoded with the CMap of the
// font selected by the most recent Tf operator.

import (
	"bytes"
	"regexp"
	"strconv"
	"strings"
)

type pdfFontInfo struct {
	cmap     map[uint16]rune
	twoByte  bool
	symbolic bool
}

type pdfStreamFonts struct {
	fonts map[string]*pdfFontInfo
}

var (
	pdfObjHeadRe   = regexp.MustCompile(`(?:^|[\s>\]])(\d{1,8})\s+(\d{1,5})\s+obj\b`)
	pdfToUnicodeRe = regexp.MustCompile(`/ToUnicode\s+(\d+)\s+\d+\s+R`)
	pdfFontRefRe   = regexp.MustCompile(`/Font\s*(?:(\d+)\s+\d+\s+R|<<)`)
	pdfContentsRe  = regexp.MustCompile(`/Contents\s*(?:(\d+)\s+\d+\s+R|\[([^\]]*)\])`)
	pdfResourcesRe = regexp.MustCompile(`/Resources\s*(?:(\d+)\s+\d+\s+R|<<)`)
	pdfRefRe       = regexp.MustCompile(`(\d+)\s+\d+\s+R`)
	pdfNameRefRe   = regexp.MustCompile(`/([^\s/<>\[\]()]+)\s+(\d+)\s+\d+\s+R`)
	pdfPageTypeRe  = regexp.MustCompile(`/Type\s*/Page\b`)
	pdfPagesTypeRe = regexp.MustCompile(`/Type\s*/Pages\b`)
	pdfParentRe    = regexp.MustCompile(`/Parent\s+(\d+)\s+\d+\s+R`)
	pdfCodespaceRe = regexp.MustCompile(`begincodespacerange\s*<([0-9A-Fa-f]+)>`)
	pdfFontObjRe   = regexp.MustCompile(`/Type\s*/Font\b|/Subtype\s*/(TrueType|Type1|Type0|Type3|MMType1)`)
)

type pdfRawObj struct {
	dict   []byte
	stream []byte
	has    bool
}

// pdfIndexObjects splits a PDF into objects keyed by object number. Streams are
// decoded when possible. Compressed object streams are not expanded.
func pdfIndexObjects(data []byte) map[int]*pdfRawObj {
	objs := map[int]*pdfRawObj{}
	heads := pdfObjHeadRe.FindAllSubmatchIndex(data, -1)
	for i, h := range heads {
		num, err := strconv.Atoi(string(data[h[2]:h[3]]))
		if err != nil {
			continue
		}
		start := h[1]
		end := len(data)
		if i+1 < len(heads) {
			end = heads[i+1][0]
		}
		body := data[start:end]
		o := &pdfRawObj{}
		if si := pdfFindStreamKeyword(body); si >= 0 {
			o.dict = body[:si]
			rest := body[si+len("stream"):]
			if len(rest) > 0 && rest[0] == '\r' {
				rest = rest[1:]
			}
			if len(rest) > 0 && rest[0] == '\n' {
				rest = rest[1:]
			}
			if ei := bytes.Index(rest, []byte("endstream")); ei >= 0 {
				raw := bytes.TrimRight(rest[:ei], "\r\n")
				if out, ok, _ := decodePDFStream(o.dict, raw, maxUncompressed); ok {
					o.stream = out
					o.has = true
				}
			}
		} else {
			if ei := bytes.Index(body, []byte("endobj")); ei >= 0 {
				body = body[:ei]
			}
			o.dict = body
		}
		objs[num] = o
	}
	return objs
}

func pdfFindStreamKeyword(body []byte) int {
	from := 0
	for {
		i := bytes.Index(body[from:], []byte("stream"))
		if i < 0 {
			return -1
		}
		i += from
		// Skip "endstream" and names such as /stream.
		if i >= 3 && string(body[i-3:i]) == "end" {
			from = i + 6
			continue
		}
		if i > 0 && body[i-1] == '/' {
			from = i + 6
			continue
		}
		return i
	}
}

func pdfDictRef(re *regexp.Regexp, dict []byte) (int, bool) {
	m := re.FindSubmatch(dict)
	if m == nil {
		return 0, false
	}
	n, err := strconv.Atoi(string(m[1]))
	return n, err == nil
}

// pdfInlineDict returns the balanced << ... >> dictionary that starts at the
// first "<<" at or after from.
func pdfInlineDict(b []byte, from int) []byte {
	i := bytes.Index(b[from:], []byte("<<"))
	if i < 0 {
		return nil
	}
	start := from + i
	depth := 0
	for j := start; j+1 < len(b); j++ {
		if b[j] == '<' && b[j+1] == '<' {
			depth++
			j++
			continue
		}
		if b[j] == '>' && b[j+1] == '>' {
			depth--
			j++
			if depth == 0 {
				return b[start : j+1]
			}
		}
	}
	return b[start:]
}

func pdfFontDictResources(objs map[int]*pdfRawObj, dict []byte) []byte {
	m := pdfFontRefRe.FindSubmatchIndex(dict)
	if m == nil {
		return nil
	}
	if m[2] >= 0 {
		n, err := strconv.Atoi(string(dict[m[2]:m[3]]))
		if err != nil {
			return nil
		}
		if o := objs[n]; o != nil {
			return o.dict
		}
		return nil
	}
	return pdfInlineDict(dict, m[1]-2)
}

func pdfResourcesDict(objs map[int]*pdfRawObj, dict []byte, depth int) []byte {
	m := pdfResourcesRe.FindSubmatchIndex(dict)
	if m != nil {
		if m[2] >= 0 {
			n, err := strconv.Atoi(string(dict[m[2]:m[3]]))
			if err == nil {
				if o := objs[n]; o != nil {
					return o.dict
				}
			}
			return nil
		}
		return pdfInlineDict(dict, m[1]-2)
	}
	if depth > 8 {
		return nil
	}
	if p, ok := pdfDictRef(pdfParentRe, dict); ok {
		if o := objs[p]; o != nil {
			return pdfResourcesDict(objs, o.dict, depth+1)
		}
	}
	return nil
}

func pdfParseOneCMap(st []byte) (map[uint16]rune, bool) {
	cmap := map[uint16]rune{}
	parsePDFCMapInto(st, cmap)
	two := false
	if m := pdfCodespaceRe.FindSubmatch(st); m != nil && len(m[1]) >= 4 {
		two = true
	}
	return cmap, two
}

// pdfContentFontMaps returns, for each page content stream object, the fonts
// named in that page's resources. Nil when the PDF has no usable font maps.
func pdfContentFontMaps(data []byte) map[int]*pdfStreamFonts {
	objs := pdfIndexObjects(data)
	if len(objs) == 0 {
		return nil
	}
	fontCache := map[int]*pdfFontInfo{}
	loadFont := func(n int) *pdfFontInfo {
		if f, ok := fontCache[n]; ok {
			return f
		}
		var info *pdfFontInfo
		if o := objs[n]; o != nil && (pdfFontObjRe.Match(o.dict) || pdfToUnicodeRe.Match(o.dict)) {
			info = &pdfFontInfo{symbolic: bytes.Contains(o.dict, []byte("/FontFile"))}
			if tu, ok := pdfDictRef(pdfToUnicodeRe, o.dict); ok {
				if c := objs[tu]; c != nil && c.has {
					info.cmap, info.twoByte = pdfParseOneCMap(c.stream)
				}
			}
		}
		fontCache[n] = info
		return info
	}
	out := map[int]*pdfStreamFonts{}
	for _, o := range objs {
		if !pdfPageTypeRe.Match(o.dict) || pdfPagesTypeRe.Match(o.dict) {
			continue
		}
		res := pdfResourcesDict(objs, o.dict, 0)
		if res == nil {
			continue
		}
		fd := pdfFontDictResources(objs, res)
		if fd == nil {
			continue
		}
		sf := &pdfStreamFonts{fonts: map[string]*pdfFontInfo{}}
		for _, m := range pdfNameRefRe.FindAllSubmatch(fd, -1) {
			n, err := strconv.Atoi(string(m[2]))
			if err != nil {
				continue
			}
			if f := loadFont(n); f != nil {
				sf.fonts[string(m[1])] = f
			}
		}
		if len(sf.fonts) == 0 {
			continue
		}
		cm := pdfContentsRe.FindSubmatchIndex(o.dict)
		if cm == nil {
			continue
		}
		if cm[2] >= 0 {
			if n, err := strconv.Atoi(string(o.dict[cm[2]:cm[3]])); err == nil {
				out[n] = sf
			}
		} else if cm[4] >= 0 {
			for _, r := range pdfRefRe.FindAllSubmatch(o.dict[cm[4]:cm[5]], -1) {
				if n, err := strconv.Atoi(string(r[1])); err == nil {
					out[n] = sf
				}
			}
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

// rewritePDFStreamFonts replaces glyph-id strings in one content stream with
// UTF-16BE strings (marked with a FEFF byte order mark) using the ToUnicode
// CMap of the font selected by the most recent Tf operator. The existing text
// extractor then reads those strings as plain Unicode. Strings drawn with a
// font that has no ToUnicode map are left unchanged.
func rewritePDFStreamFonts(st []byte, sf *pdfStreamFonts) []byte {
	if sf == nil || len(sf.fonts) == 0 {
		return st
	}
	var out bytes.Buffer
	out.Grow(len(st) + len(st)/2)
	var cur *pdfFontInfo
	i := 0
	for i < len(st) {
		c := st[i]
		switch {
		case c == '(':
			depth := 1
			j := i + 1
			for j < len(st) && depth > 0 {
				if st[j] == '\\' && j+1 < len(st) {
					j += 2
					continue
				}
				if st[j] == '(' {
					depth++
				} else if st[j] == ')' {
					depth--
				}
				j++
			}
			lit := st[i:j]
			if conv, ok := pdfLiteralToUnicodeHex(st[i+1:j-1], cur); ok {
				out.Write(conv)
			} else {
				out.Write(lit)
			}
			i = j
		case c == '<' && i+1 < len(st) && st[i+1] == '<':
			// Dictionary, copy through to its end.
			end := bytes.Index(st[i:], []byte(">>"))
			if end < 0 {
				out.Write(st[i:])
				return out.Bytes()
			}
			out.Write(st[i : i+end+2])
			i += end + 2
		case c == '<':
			j := i + 1
			for j < len(st) && st[j] != '>' {
				j++
			}
			if conv, ok := pdfHexToUnicodeHex(st[i+1:j], cur); ok {
				out.Write(conv)
			} else {
				out.Write(st[i:min(j+1, len(st))])
			}
			i = j + 1
		case c == '/':
			j := i + 1
			for j < len(st) && !isPDFDelim(st[j]) && st[j] != ' ' && st[j] != '\n' && st[j] != '\r' && st[j] != '\t' {
				j++
			}
			name := string(st[i+1 : j])
			// Look ahead for "<size> Tf".
			k := j
			for k < len(st) && (st[k] == ' ' || st[k] == '\n' || st[k] == '\r' || st[k] == '\t') {
				k++
			}
			n := k
			for n < len(st) && (st[n] == '-' || st[n] == '+' || st[n] == '.' || (st[n] >= '0' && st[n] <= '9')) {
				n++
			}
			m := n
			for m < len(st) && (st[m] == ' ' || st[m] == '\n' || st[m] == '\r' || st[m] == '\t') {
				m++
			}
			if n > k && m+2 <= len(st) && string(st[m:m+2]) == "Tf" && (m+2 == len(st) || isPDFDelim(st[m+2]) || st[m+2] <= ' ') {
				cur = sf.fonts[name]
			}
			out.Write(st[i:j])
			i = j
		default:
			out.WriteByte(c)
			i++
		}
	}
	return out.Bytes()
}

func pdfFontDecode(codes []byte, f *pdfFontInfo) (string, bool) {
	if f == nil || len(codes) == 0 {
		return "", false
	}
	var sb strings.Builder
	if len(f.cmap) > 0 {
		if f.twoByte {
			if len(codes)%2 == 1 {
				return "", false
			}
			for k := 0; k+1 < len(codes); k += 2 {
				code := uint16(codes[k])<<8 | uint16(codes[k+1])
				r, ok := f.cmap[code]
				if !ok {
					return "", false
				}
				sb.WriteRune(r)
			}
			return sb.String(), true
		}
		missing := 0
		for _, b := range codes {
			if r, ok := f.cmap[uint16(b)]; ok {
				sb.WriteRune(r)
			} else if b == ' ' {
				sb.WriteByte(' ')
			} else {
				missing++
			}
		}
		if missing*3 > len(codes) {
			return "", false
		}
		return sb.String(), true
	}
	return "", false
}

func pdfUnicodeHex(s string) []byte {
	var out bytes.Buffer
	out.WriteString("<FEFF")
	for _, r := range s {
		if r > 0xFFFF {
			r = '?'
		}
		const hexd = "0123456789ABCDEF"
		v := uint16(r)
		out.WriteByte(hexd[v>>12])
		out.WriteByte(hexd[(v>>8)&15])
		out.WriteByte(hexd[(v>>4)&15])
		out.WriteByte(hexd[v&15])
	}
	out.WriteByte('>')
	return out.Bytes()
}

func pdfHexToUnicodeHex(h []byte, f *pdfFontInfo) ([]byte, bool) {
	clean := make([]byte, 0, len(h))
	for _, c := range h {
		if (c >= '0' && c <= '9') || (c >= 'a' && c <= 'f') || (c >= 'A' && c <= 'F') {
			clean = append(clean, c)
		}
	}
	if len(clean) == 0 {
		return nil, false
	}
	if len(clean)%2 == 1 {
		clean = append(clean, '0')
	}
	raw := make([]byte, len(clean)/2)
	for k := range raw {
		v, err := strconv.ParseUint(string(clean[2*k:2*k+2]), 16, 8)
		if err != nil {
			return nil, false
		}
		raw[k] = byte(v)
	}
	s, ok := pdfFontDecode(raw, f)
	if !ok {
		return nil, false
	}
	return pdfUnicodeHex(s), true
}

func pdfLiteralToUnicodeHex(lit []byte, f *pdfFontInfo) ([]byte, bool) {
	if f == nil || len(f.cmap) == 0 {
		return nil, false
	}
	var raw []byte
	for k := 0; k < len(lit); k++ {
		c := lit[k]
		if c != '\\' {
			raw = append(raw, c)
			continue
		}
		if k+1 >= len(lit) {
			break
		}
		k++
		switch lit[k] {
		case 'n':
			raw = append(raw, '\n')
		case 'r':
			raw = append(raw, '\r')
		case 't':
			raw = append(raw, '\t')
		case 'b':
			raw = append(raw, '\b')
		case 'f':
			raw = append(raw, '\f')
		case '\n':
		case '\r':
			if k+1 < len(lit) && lit[k+1] == '\n' {
				k++
			}
		default:
			if lit[k] >= '0' && lit[k] <= '7' {
				v := int(lit[k] - '0')
				for n := 0; n < 2 && k+1 < len(lit) && lit[k+1] >= '0' && lit[k+1] <= '7'; n++ {
					k++
					v = v*8 + int(lit[k]-'0')
				}
				raw = append(raw, byte(v))
			} else {
				raw = append(raw, lit[k])
			}
		}
	}
	s, ok := pdfFontDecode(raw, f)
	if !ok {
		return nil, false
	}
	return pdfUnicodeHex(s), true
}

// pdfObjectNumberBefore returns the object number of the object whose body
// ends at the given prefix, or -1.
func pdfObjectNumberBefore(before []byte) int {
	heads := pdfObjHeadRe.FindAllSubmatch(before, -1)
	if len(heads) == 0 {
		return -1
	}
	n, err := strconv.Atoi(string(heads[len(heads)-1][1]))
	if err != nil {
		return -1
	}
	return n
}

// pdfAllToUnicode merges every ToUnicode CMap in the file. Used only when no
// per-font mapping is available and the content streams carried no CMap.
func pdfAllToUnicode(data []byte) map[uint16]rune {
	cmap := map[uint16]rune{}
	for _, o := range pdfIndexObjects(data) {
		if o.has && bytes.Contains(o.stream, []byte("begincmap")) {
			parsePDFCMapInto(o.stream, cmap)
		}
	}
	return cmap
}
