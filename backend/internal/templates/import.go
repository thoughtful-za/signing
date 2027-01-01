package templates

import (
	"archive/zip"
	"bytes"
	"compress/zlib"
	"encoding/hex"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf16"
	"unicode/utf8"

	"github.com/thoughtful-za/signing/internal/pdf"
)

const (
	// MaxUploadBytes is the largest file that can be imported, including
	// chunked uploads. 20 MB matches a typical Gmail attachment.
	MaxUploadBytes = 20 << 20
	// MaxDirectUploadBytes is the largest file accepted on the original
	// single-request import. 4 MB raw stays under the AWS Lambda 6 MB
	// synchronous payload limit even after base64 JSON encoding (~5.33 MB).
	MaxDirectUploadBytes = 4 << 20
	// ImportChunkBytes is the raw chunk size for a chunked upload. 2 MB stays
	// under the Lambda 6 MB payload limit even if API Gateway base64-encodes
	// the binary body.
	ImportChunkBytes = 2 << 20
	// maxUncompressed caps zip and PDF expansion so a 20 MB file cannot fill
	// the 512 MB Lambda. Zip-bomb ratio checks still apply.
	maxUncompressed    = 40 << 20
	maxZipFiles        = 80
	maxImportPages     = 50
	maxImportHTMLChars = 400000
	// importConvertTimeout bounds how long one file conversion may run, well
	// inside the 29 second Lambda timeout.
	importConvertTimeout = 15 * time.Second
)

var (
	ErrImportType    = errors.New("please upload a Word .docx, PDF, .txt, .rtf, .odt or .html file")
	ErrImportDoc     = errors.New("legacy Word .doc files cannot be imported well. Save the file as .docx or PDF, then try again")
	ErrImportSize    = errors.New("that file is too large. Please use a file of 20 MB or smaller")
	ErrImportDirect  = errors.New("that file is too large for a single request. Please upload it in parts. Files can be up to 20 MB")
	ErrImportPages   = errors.New("that file has too many pages. A template can be at most 50 A4 pages")
	ErrImportEmpty   = errors.New("I couldn't find readable text in that file")
	ErrImportScanned = errors.New("this PDF looks like a scanned image with no selectable text. Save it as a text PDF or Word .docx, then try again")
	ErrImportUnsafe  = errors.New("that file could not be opened safely")
	ErrImportTooLong = errors.New("that document is too long to turn into a template in one go. Please use a shorter document")
	ErrImportSlow    = errors.New("that file took too long to read. Please try again with a smaller file, or save it as Word .docx")
)

type ImportPicture struct {
	ID          string `json:"id"`
	Width       int    `json:"width"`
	Height      int    `json:"height"`
	ContentType string `json:"contentType"`
	Bytes       []byte `json:"-"`
}

type ImportResult struct {
	HTML     string          `json:"html"`
	Name     string          `json:"name"`
	Warnings []string        `json:"warnings"`
	Format   string          `json:"format"`
	Pictures []ImportPicture `json:"pictures,omitempty"`
}

func ConvertUpload(filename string, data []byte) (ImportResult, error) {
	if len(data) == 0 {
		return ImportResult{}, ErrImportEmpty
	}
	if len(data) > MaxUploadBytes {
		return ImportResult{}, ErrImportSize
	}
	name := filepath.Base(strings.TrimSpace(filename))
	ext := strings.ToLower(filepath.Ext(name))
	var html string
	var warnings []string
	var pics []ImportPicture
	var err error
	var form *formImport
	switch ext {
	case ".txt":
		html = textToHTML(string(data))
	case ".html", ".htm":
		html, pics, warnings = htmlImportWithPictures(string(data))
	case ".rtf":
		html = rtfToHTML(string(data))
	case ".docx":
		html, pics, warnings, err = docxToHTML(data)
	case ".odt":
		html, pics, warnings, err = odtToHTML(data)
	case ".pdf":
		if fh, fi, ok := buildFillablePDF(data); ok && strings.TrimSpace(fh) != "" {
			html = fh
			form = &fi
			warnings = []string{"This PDF has fillable form fields. Each form field becomes a block in the template."}
		} else {
			html, warnings, err = pdfToHTML(data, time.Now().Add(importConvertTimeout))
			if err == nil {
				warnings = append(warnings, pdfPictureSkipWarning(data)...)
			}
		}
	case ".doc":
		return ImportResult{}, ErrImportDoc
	default:
		return ImportResult{}, ErrImportType
	}
	if err != nil {
		return ImportResult{}, err
	}
	html = pdf.SanitizeHTML(html)
	if strings.TrimSpace(stripTags(html)) == "" && len(pics) == 0 {
		if ext == ".pdf" {
			return ImportResult{}, ErrImportScanned
		}
		return ImportResult{}, ErrImportEmpty
	}
	if utf8.RuneCountInString(html) > maxImportHTMLChars {
		return ImportResult{}, ErrImportTooLong
	}
	if err := pdf.ValidateTemplateHTML("import", "", html, ""); err != nil {
		html = pdf.SanitizeHTML(html)
	}
	pages, pageErr := pdf.CountTemplatePages(pdf.RenderInput{
		Title: name, BodyHTML: html, Pictures: importPictureAssets(pics),
		ExcludeFinalSignaturePage: true,
	})
	if pageErr != nil {
		return ImportResult{}, pageErr
	}
	if pages > maxImportPages {
		return ImportResult{}, fmt.Errorf("this file becomes %d pages as a template. A template can be at most %d A4 pages. Please shorten it and try again", pages, maxImportPages)
	}
	base := strings.TrimSuffix(name, filepath.Ext(name))
	if base == "" {
		base = "Imported template"
	}
	if warnings == nil {
		warnings = []string{}
	}
	if form != nil {
		html += encodeFormMarker(*form)
	}
	return ImportResult{HTML: html, Name: base, Warnings: warnings, Format: strings.TrimPrefix(ext, "."), Pictures: pics}, nil
}

func textToHTML(s string) string {
	s = strings.ReplaceAll(s, "\r\n", "\n")
	s = strings.ReplaceAll(s, "\r", "\n")
	var b strings.Builder
	for _, para := range strings.Split(s, "\n\n") {
		para = strings.TrimSpace(para)
		if para == "" {
			continue
		}
		b.WriteString("<p>")
		lines := strings.Split(para, "\n")
		for i, ln := range lines {
			if i > 0 {
				b.WriteString("<br>")
			}
			b.WriteString(escapeHTML(ln))
		}
		b.WriteString("</p>")
	}
	return b.String()
}

func escapeHTML(s string) string {
	s = strings.ReplaceAll(s, "&", "&amp;")
	s = strings.ReplaceAll(s, "<", "&lt;")
	s = strings.ReplaceAll(s, ">", "&gt;")
	return s
}

func openZip(data []byte) (*zip.Reader, error) {
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return nil, ErrImportUnsafe
	}
	if len(zr.File) == 0 || len(zr.File) > maxZipFiles {
		return nil, ErrImportUnsafe
	}
	var total uint64
	for _, f := range zr.File {
		if f.UncompressedSize64 > maxUncompressed {
			return nil, ErrImportUnsafe
		}
		total += f.UncompressedSize64
		if total > maxUncompressed {
			return nil, ErrImportUnsafe
		}
		if f.CompressedSize64 > 0 && f.UncompressedSize64/f.CompressedSize64 > 100 && f.UncompressedSize64 > 1<<20 {
			return nil, ErrImportUnsafe
		}
		name := strings.ReplaceAll(f.Name, "\\", "/")
		if strings.HasPrefix(name, "/") || strings.Contains(name, "..") {
			return nil, ErrImportUnsafe
		}
	}
	return zr, nil
}

func readZipFile(zr *zip.Reader, target string) ([]byte, error) {
	for _, f := range zr.File {
		if f.Name == target {
			rc, err := f.Open()
			if err != nil {
				return nil, ErrImportUnsafe
			}
			defer rc.Close()
			b, err := io.ReadAll(io.LimitReader(rc, maxUncompressed+1))
			if err != nil || int64(len(b)) > maxUncompressed {
				return nil, ErrImportUnsafe
			}
			return b, nil
		}
	}
	return nil, ErrImportUnsafe
}

func docxToHTML(data []byte) (string, []ImportPicture, []string, error) {
	zr, err := openZip(data)
	if err != nil {
		return "", nil, nil, err
	}
	docXML, err := readZipFile(zr, "word/document.xml")
	if err != nil {
		return "", nil, nil, err
	}
	html, pics, warnings, err := docxXMLToHTMLWithPictures(zr, docXML)
	return html, pics, warnings, err
}

func odtToHTML(data []byte) (string, []ImportPicture, []string, error) {
	zr, err := openZip(data)
	if err != nil {
		return "", nil, nil, err
	}
	docXML, err := readZipFile(zr, "content.xml")
	if err != nil {
		return "", nil, nil, err
	}
	html, pics, warnings, err := odtXMLToHTMLWithPictures(zr, docXML)
	return html, pics, warnings, err
}

type docxRunProps struct {
	bold      bool
	italic    bool
	underline bool
	strike    bool
	font      string
	size      string
	color     string
	highlight string
}

func docxAttrVal(attrs []xml.Attr, local string) (string, bool) {
	for _, a := range attrs {
		if a.Name.Local == local {
			return a.Value, true
		}
	}
	return "", false
}

func docxBoolProp(attrs []xml.Attr) bool {
	if v, ok := docxAttrVal(attrs, "val"); ok {
		lv := strings.ToLower(strings.TrimSpace(v))
		if lv == "0" || lv == "false" || lv == "none" || lv == "off" {
			return false
		}
	}
	return true
}

func docxHighlightColor(val string) string {
	switch strings.ToLower(strings.TrimSpace(val)) {
	case "yellow":
		return "#fef08a"
	case "green", "brightgreen":
		return "#bbf7d0"
	case "cyan", "blue":
		return "#bfdbfe"
	case "magenta", "pink":
		return "#fbcfe8"
	case "red", "darkyellow":
		return "#fed7aa"
	case "lightgray", "gray":
		return "#e2e8f0"
	}
	return ""
}

func docxXMLToHTML(docXML []byte) (string, error) {
	dec := xml.NewDecoder(bytes.NewReader(docXML))
	var out strings.Builder
	var para strings.Builder

	inP := false
	inPPr := false
	inRun := false
	inRPr := false
	inCell := false
	cellParaCount := 0
	listOpen := false
	pTag := "p"
	pAlign := ""
	pIsList := false
	var rPr docxRunProps

	closeList := func() {
		if listOpen {
			out.WriteString("</ul>")
			listOpen = false
		}
	}

	writeRunText := func(text string) {
		if text == "" {
			return
		}
		var styles []string
		if rPr.font != "" {
			styles = append(styles, "font-family: "+rPr.font)
		}
		if rPr.size != "" {
			styles = append(styles, "font-size: "+rPr.size)
		}
		if rPr.color != "" {
			styles = append(styles, "color: "+rPr.color)
		}
		if rPr.highlight != "" {
			styles = append(styles, "background-color: "+rPr.highlight)
		}
		if len(styles) > 0 {
			para.WriteString(`<span style="`)
			para.WriteString(strings.Join(styles, "; "))
			para.WriteString(`">`)
		}
		if rPr.bold {
			para.WriteString("<strong>")
		}
		if rPr.italic {
			para.WriteString("<em>")
		}
		if rPr.underline {
			para.WriteString("<u>")
		}
		if rPr.strike {
			para.WriteString("<s>")
		}
		para.WriteString(escapeHTML(text))
		if rPr.strike {
			para.WriteString("</s>")
		}
		if rPr.underline {
			para.WriteString("</u>")
		}
		if rPr.italic {
			para.WriteString("</em>")
		}
		if rPr.bold {
			para.WriteString("</strong>")
		}
		if len(styles) > 0 {
			para.WriteString("</span>")
		}
	}

	flushPara := func() {
		txt := strings.TrimSpace(para.String())
		para.Reset()
		if txt == "" {
			return
		}
		if inCell {
			if cellParaCount > 0 {
				out.WriteString("<br>")
			}
			out.WriteString(txt)
			cellParaCount++
			return
		}
		if pIsList {
			if !listOpen {
				out.WriteString("<ul>")
				listOpen = true
			}
			out.WriteString("<li>")
			out.WriteString(txt)
			out.WriteString("</li>")
			return
		}
		closeList()
		out.WriteByte('<')
		out.WriteString(pTag)
		if pAlign != "" {
			out.WriteString(` style="text-align: `)
			out.WriteString(pAlign)
			out.WriteString(`"`)
		}
		out.WriteByte('>')
		out.WriteString(txt)
		out.WriteString("</")
		out.WriteString(pTag)
		out.WriteByte('>')
	}

	for {
		tok, err := dec.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return "", ErrImportUnsafe
		}
		switch t := tok.(type) {
		case xml.StartElement:
			switch t.Name.Local {
			case "p":
				inP = true
				pTag = "p"
				pAlign = ""
				pIsList = false
				para.Reset()
			case "pPr":
				if inP {
					inPPr = true
				}
			case "pStyle":
				if inPPr {
					if v, ok := docxAttrVal(t.Attr, "val"); ok {
						lv := strings.ToLower(v)
						switch {
						case strings.Contains(lv, "heading1") || lv == "title":
							pTag = "h1"
						case strings.Contains(lv, "heading2") || lv == "subtitle":
							pTag = "h2"
						case strings.Contains(lv, "heading3") || strings.Contains(lv, "heading4"):
							pTag = "h3"
						case strings.Contains(lv, "list"):
							pIsList = true
						}
					}
				}
			case "jc":
				if inPPr {
					if v, ok := docxAttrVal(t.Attr, "val"); ok {
						switch strings.ToLower(v) {
						case "center":
							pAlign = "center"
						case "right":
							pAlign = "right"
						case "both", "justify":
							pAlign = "justify"
						case "left":
							pAlign = "left"
						}
					}
				}
			case "numPr":
				if inPPr {
					pIsList = true
				}
			case "numId":
				// Word writes numId 0 to say "this paragraph is not numbered",
				// which headings often carry. Only a real numbering id is a list.
				if inPPr && pIsList {
					if v, ok := docxAttrVal(t.Attr, "val"); ok && strings.TrimSpace(v) == "0" {
						pIsList = false
					}
				}
			case "r":
				if inP {
					inRun = true
					rPr = docxRunProps{}
				}
			case "rPr":
				if inRun {
					inRPr = true
				}
			case "b":
				if inRPr {
					rPr.bold = docxBoolProp(t.Attr)
				}
			case "i":
				if inRPr {
					rPr.italic = docxBoolProp(t.Attr)
				}
			case "u":
				if inRPr {
					rPr.underline = docxBoolProp(t.Attr)
				}
			case "strike", "dstrike":
				if inRPr {
					rPr.strike = docxBoolProp(t.Attr)
				}
			case "color":
				if inRPr {
					if v, ok := docxAttrVal(t.Attr, "val"); ok && strings.ToLower(v) != "auto" {
						if len(v) == 6 {
							v = "#" + v
						}
						if c := pdf.SafeColor(v); c != "" && c != "#000000" {
							rPr.color = c
						}
					}
				}
			case "highlight":
				if inRPr {
					if v, ok := docxAttrVal(t.Attr, "val"); ok {
						rPr.highlight = docxHighlightColor(v)
					}
				}
			case "sz":
				if inRPr {
					if v, ok := docxAttrVal(t.Attr, "val"); ok {
						if halfPt, err := strconv.ParseFloat(v, 64); err == nil && halfPt > 0 {
							pt := halfPt / 2.0
							if pt < 9.5 || pt > 12.5 {
								if s := pdf.SafeFontSize(fmt.Sprintf("%.1fpt", pt)); s != "" {
									rPr.size = s
								}
							}
						}
					}
				}
			case "rFonts":
				if inRPr {
					if v, ok := docxAttrVal(t.Attr, "ascii"); ok {
						if f := pdf.SafeFontFamily(v); f != "" && f != "Liberation Sans" {
							rPr.font = f
						}
					}
				}
			case "br":
				if inP {
					if v, ok := docxAttrVal(t.Attr, "type"); ok && strings.ToLower(v) == "page" {
						flushPara()
						closeList()
						out.WriteString(`<hr style="page-break-before: always" />`)
					} else {
						para.WriteString("<br>")
					}
				}
			case "tab":
				if inP {
					para.WriteString(" ")
				}
			case "tbl":
				closeList()
				out.WriteString("<table><tbody>")
			case "tr":
				out.WriteString("<tr>")
			case "tc":
				inCell = true
				cellParaCount = 0
				out.WriteString("<td>")
			}
		case xml.EndElement:
			switch t.Name.Local {
			case "pPr":
				inPPr = false
			case "rPr":
				inRPr = false
			case "r":
				inRun = false
				rPr = docxRunProps{}
			case "p":
				flushPara()
				inP = false
			case "tc":
				inCell = false
				out.WriteString("</td>")
			case "tr":
				out.WriteString("</tr>")
			case "tbl":
				out.WriteString("</tbody></table>")
			}
		case xml.CharData:
			if inRun && !inRPr {
				writeRunText(string(t))
			}
		}
	}
	closeList()
	return out.String(), nil
}

func odtXMLToHTML(docXML []byte) (string, error) {
	dec := xml.NewDecoder(bytes.NewReader(docXML))
	var out strings.Builder
	var para strings.Builder
	inCell := false
	cellParaCount := 0
	pTag := "p"
	inBlock := false

	flushPara := func() {
		txt := strings.TrimSpace(para.String())
		para.Reset()
		if txt == "" {
			return
		}
		if inCell {
			if cellParaCount > 0 {
				out.WriteString("<br>")
			}
			out.WriteString(txt)
			cellParaCount++
			return
		}
		out.WriteByte('<')
		out.WriteString(pTag)
		out.WriteByte('>')
		out.WriteString(txt)
		out.WriteString("</")
		out.WriteString(pTag)
		out.WriteByte('>')
	}

	for {
		tok, err := dec.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return "", ErrImportUnsafe
		}
		switch t := tok.(type) {
		case xml.StartElement:
			switch t.Name.Local {
			case "p":
				inBlock = true
				pTag = "p"
				para.Reset()
			case "h":
				inBlock = true
				pTag = "h2"
				if v, ok := docxAttrVal(t.Attr, "outline-level"); ok {
					if v == "1" {
						pTag = "h1"
					} else if v == "3" {
						pTag = "h3"
					}
				}
				para.Reset()
			case "list":
				out.WriteString("<ul>")
			case "list-item":
				out.WriteString("<li>")
			case "table":
				out.WriteString("<table><tbody>")
			case "table-row":
				out.WriteString("<tr>")
			case "table-cell":
				inCell = true
				cellParaCount = 0
				out.WriteString("<td>")
			case "line-break":
				if inBlock {
					para.WriteString("<br>")
				}
			}
		case xml.EndElement:
			switch t.Name.Local {
			case "p", "h":
				flushPara()
				inBlock = false
			case "list-item":
				out.WriteString("</li>")
			case "list":
				out.WriteString("</ul>")
			case "table-cell":
				inCell = false
				out.WriteString("</td>")
			case "table-row":
				out.WriteString("</tr>")
			case "table":
				out.WriteString("</tbody></table>")
			}
		case xml.CharData:
			if inBlock {
				para.WriteString(escapeHTML(string(t)))
			}
		}
	}
	return out.String(), nil
}

var (
	rtfCtrlRe = regexp.MustCompile(`\\[a-zA-Z]+-?\d* ?|\\'([0-9a-fA-F]{2})|\\[\\{}~_-]`)
	rtfDestRe = regexp.MustCompile(`\{\\\*?\\(?:fonttbl|colortbl|stylesheet|info|pict|header|footer|object)[^{}]*(?:\{[^{}]*\}[^{}]*)*\}`)
)

func rtfToHTML(raw string) string {
	s := rtfDestRe.ReplaceAllString(raw, "")
	s = strings.ReplaceAll(s, "\\par", "\n\n")
	s = strings.ReplaceAll(s, "\\line", "\n")
	s = strings.ReplaceAll(s, "\\tab", " ")
	s = rtfCtrlRe.ReplaceAllStringFunc(s, func(m string) string {
		if strings.HasPrefix(m, "\\'") && len(m) == 4 {
			if b, err := hex.DecodeString(m[2:]); err == nil && len(b) == 1 {
				return string(b)
			}
		}
		if m == "\\\\" || m == "\\{" || m == "\\}" {
			return m[1:]
		}
		return ""
	})
	s = strings.ReplaceAll(s, "{", "")
	s = strings.ReplaceAll(s, "}", "")
	return textToHTML(s)
}

var (
	pdfPageRe    = regexp.MustCompile(`/Type\s*/Page\b`)
	pdfStreamRe  = regexp.MustCompile(`(?s)stream\r?\n(.*?)\r?\n?endstream`)
	pdfBTRe      = regexp.MustCompile(`(?s)\bBT\b(.*?)\bET\b`)
	pdfHeadingRe = regexp.MustCompile(`^(?:\d+\.?\s+)?[A-Z][A-Z0-9 &/,-]{2,60}$`)
	pdfClauseRe  = regexp.MustCompile(`^(\d+(?:\.\d+)*\.?)\s+(.+)$`)
	pdfBulletRe  = regexp.MustCompile(`^[•\-*]\s+(.+)$`)
)

func pdfToHTML(data []byte, deadline time.Time) (string, []string, error) {
	if !bytes.HasPrefix(data, []byte("%PDF")) {
		return "", nil, ErrImportUnsafe
	}
	// Page count is checked after conversion, using the same A4 layout as a saved template.
	var streams [][]byte
	var streamObjs []int
	fontMaps := pdfContentFontMaps(data)
	var expanded int
	for _, m := range pdfStreamRe.FindAllSubmatchIndex(data, -1) {
		if time.Now().After(deadline) {
			return "", nil, ErrImportSlow
		}
		raw := data[m[2]:m[3]]
		dict := pdfStreamDict(data[:m[0]])
		if pdfDictIsNotText(dict) {
			// Images, fonts, metadata and compressed object tables are never
			// document text. Skipping them keeps large PDFs fast.
			continue
		}
		remain := maxUncompressed - expanded
		if remain <= 0 {
			return "", nil, ErrImportUnsafe
		}
		out, ok, bad := decodePDFStream(dict, raw, remain)
		if bad {
			return "", nil, ErrImportUnsafe
		}
		if !ok {
			continue
		}
		out = stripPDFInlineImages(out)
		if !pdfLooksLikeContent(out) {
			continue
		}
		expanded += len(out)
		streams = append(streams, out)
		streamObjs = append(streamObjs, pdfObjectNumberBefore(data[:m[0]]))
	}
	cmap := parsePDFToUnicodeCMaps(streams)
	if len(cmap) == 0 {
		// ToUnicode CMaps are not content streams, so collect them separately
		// for the fallback decoder.
		cmap = pdfAllToUnicode(data)
	}

	var lines []string
	for si, st := range streams {
		if time.Now().After(deadline) {
			return "", nil, ErrImportSlow
		}
		if sf := fontMaps[streamObjs[si]]; sf != nil {
			st = rewritePDFStreamFonts(st, sf)
		}
		lines = append(lines, extractPDFStreamLines(st, cmap, deadline)...)
	}
	if len(lines) == 0 && len(streams) == 0 {
		lines = extractPDFStreamLines(data, cmap, deadline)
	}
	if time.Now().After(deadline) {
		return "", nil, ErrImportSlow
	}
	if len(lines) == 0 {
		return "", nil, ErrImportScanned
	}
	html := pdfLinesToHTML(lines)
	if strings.TrimSpace(stripTags(html)) == "" {
		return "", nil, ErrImportScanned
	}
	warnings := []string{"PDF layout was converted to editable text. Please review headings, lists and tables."}
	return html, warnings, nil
}

// pdfStreamDict returns the object dictionary just before a stream.
func pdfStreamDict(before []byte) []byte {
	start := bytes.LastIndex(before, []byte(" obj"))
	if start < 0 || len(before)-start > 8192 {
		start = len(before) - 8192
		if start < 0 {
			start = 0
		}
	}
	return before[start:]
}

// pdfLooksLikeContent reports whether a decoded stream looks like PDF content
// operators rather than binary data. Content streams are almost all printable
// text; picture or padding bytes are not.
func pdfLooksLikeContent(st []byte) bool {
	if len(st) == 0 {
		return false
	}
	sample := st
	if len(sample) > 64<<10 {
		sample = sample[:64<<10]
	}
	bad := 0
	for _, c := range sample {
		if c == '\t' || c == '\n' || c == '\r' || c == '\f' {
			continue
		}
		if c < 0x20 || c > 0x7e {
			bad++
		}
	}
	if bad*20 > len(sample) {
		return false
	}
	return bytes.Contains(st, []byte("BT"))
}

func pdfDictIsNotText(dict []byte) bool {
	for _, marker := range []string{"/Image", "/FontFile", "/Metadata", "/XRef", "/DCTDecode", "/JPXDecode", "/CCITTFaxDecode", "/JBIG2Decode"} {
		if bytes.Contains(dict, []byte(marker)) {
			return true
		}
	}
	return false
}

// decodePDFStream decodes FlateDecode, ASCII85Decode and ASCIIHexDecode, alone
// or combined. ok is false when the stream uses a filter it cannot read. bad
// is true when the decoded data would pass the expansion limit.
func decodePDFStream(dict, raw []byte, remain int) (out []byte, ok bool, bad bool) {
	filters := pdfDictFilters(dict)
	data := raw
	for _, f := range filters {
		switch f {
		case "ASCII85Decode":
			d, err := decodeASCII85(data)
			if err != nil {
				return nil, false, false
			}
			data = d
		case "ASCIIHexDecode":
			d, err := decodeASCIIHex(data)
			if err != nil {
				return nil, false, false
			}
			data = d
		case "FlateDecode":
			d, over, good := inflatePDF(data, remain)
			if over {
				return nil, false, true
			}
			if !good {
				return nil, false, false
			}
			data = d
		default:
			return nil, false, false
		}
	}
	if len(filters) == 0 {
		if d, over, good := inflatePDF(raw, remain); over {
			return nil, false, true
		} else if good {
			data = d
		}
	}
	if len(data) > remain {
		return nil, false, true
	}
	return data, true, false
}

func inflatePDF(data []byte, remain int) (out []byte, over bool, ok bool) {
	zr, err := zlib.NewReader(bytes.NewReader(data))
	if err != nil {
		return nil, false, false
	}
	d, err := io.ReadAll(io.LimitReader(zr, int64(remain)+1))
	zr.Close()
	if len(d) > remain {
		return nil, true, false
	}
	if err != nil {
		return nil, false, false
	}
	return d, false, true
}

func pdfDictFilters(dict []byte) []string {
	i := bytes.Index(dict, []byte("/Filter"))
	if i < 0 {
		return nil
	}
	rest := bytes.TrimSpace(dict[i+len("/Filter"):])
	var names []string
	if len(rest) > 0 && rest[0] == '[' {
		end := bytes.IndexByte(rest, ']')
		if end < 0 {
			return nil
		}
		for _, part := range bytes.Fields(rest[1:end]) {
			names = append(names, strings.TrimPrefix(string(part), "/"))
		}
		return names
	}
	if len(rest) > 0 && rest[0] == '/' {
		j := 1
		for j < len(rest) && rest[j] != ' ' && rest[j] != '/' && rest[j] != '\n' && rest[j] != '\r' && rest[j] != '\t' && rest[j] != '>' {
			j++
		}
		return []string{string(rest[1:j])}
	}
	return nil
}

func decodeASCII85(data []byte) ([]byte, error) {
	data = bytes.TrimSpace(data)
	if bytes.HasPrefix(data, []byte("<~")) {
		data = data[2:]
	}
	if i := bytes.Index(data, []byte("~>")); i >= 0 {
		data = data[:i]
	}
	out := make([]byte, 0, len(data)*4/5+4)
	var group [5]byte
	n := 0
	flush := func(count int) {
		for k := count; k < 5; k++ {
			group[k] = 'u'
		}
		v := uint32(0)
		for k := 0; k < 5; k++ {
			v = v*85 + uint32(group[k]-'!')
		}
		b := [4]byte{byte(v >> 24), byte(v >> 16), byte(v >> 8), byte(v)}
		out = append(out, b[:count-1]...)
	}
	for _, c := range data {
		switch {
		case c == ' ' || c == '\n' || c == '\r' || c == '\t' || c == '\f' || c == 0:
			continue
		case c == 'z' && n == 0:
			out = append(out, 0, 0, 0, 0)
			continue
		case c < '!' || c > 'u':
			return nil, errors.New("bad ascii85")
		}
		group[n] = c
		n++
		if n == 5 {
			flush(5)
			n = 0
		}
	}
	if n > 0 {
		if n == 1 {
			return nil, errors.New("bad ascii85")
		}
		flush(n)
	}
	return out, nil
}

func decodeASCIIHex(data []byte) ([]byte, error) {
	var clean []byte
	for _, c := range data {
		if c == '>' {
			break
		}
		if c == ' ' || c == '\n' || c == '\r' || c == '\t' {
			continue
		}
		clean = append(clean, c)
	}
	if len(clean)%2 == 1 {
		clean = append(clean, '0')
	}
	out := make([]byte, hex.DecodedLen(len(clean)))
	if _, err := hex.Decode(out, clean); err != nil {
		return nil, err
	}
	return out, nil
}

func isPDFSpace(c byte) bool {
	return c == ' ' || c == '\n' || c == '\r' || c == '\t' || c == '\f' || c == 0
}

func isPDFDelim(c byte) bool {
	return isPDFSpace(c) || c == '/' || c == '(' || c == ')' || c == '<' || c == '>' || c == '[' || c == ']' || c == '{' || c == '}' || c == '%'
}

// indexPDFToken finds token as a whole word at or after from.
func indexPDFToken(st []byte, from int, token string) int {
	for i := from; i+len(token) <= len(st); i++ {
		if string(st[i:i+len(token)]) != token {
			continue
		}
		if i > 0 && !isPDFDelim(st[i-1]) {
			continue
		}
		if i+len(token) < len(st) && !isPDFDelim(st[i+len(token)]) {
			continue
		}
		return i
	}
	return -1
}

// stripPDFInlineImages removes BI ... ID <bytes> EI sections from a content
// stream so picture bytes are not read as text.
func stripPDFInlineImages(st []byte) []byte {
	if !bytes.Contains(st, []byte("ID")) || !bytes.Contains(st, []byte("BI")) {
		return st
	}
	var out bytes.Buffer
	i := 0
	for i < len(st) {
		j := indexPDFToken(st, i, "BI")
		if j < 0 {
			out.Write(st[i:])
			break
		}
		id := indexPDFToken(st, j+2, "ID")
		if id < 0 || id-(j+2) > 600 {
			out.Write(st[i : j+2])
			i = j + 2
			continue
		}
		k := id + 2
		if k < len(st) && isPDFSpace(st[k]) {
			k++
		}
		end := indexPDFToken(st, k, "EI")
		if end < 0 {
			out.Write(st[i:j])
			break
		}
		out.Write(st[i:j])
		out.WriteByte(' ')
		i = end + 2
	}
	return out.Bytes()
}

// pdfStreamIsImage reports whether the object dictionary just before a stream
// describes an image.
func pdfStreamIsImage(before []byte) bool {
	start := bytes.LastIndex(before, []byte("<<"))
	if obj := bytes.LastIndex(before, []byte(" obj")); obj > start {
		start = obj
	}
	if start < 0 {
		start = 0
	}
	if len(before)-start > 4096 {
		start = len(before) - 4096
	}
	dict := before[start:]
	return bytes.Contains(dict, []byte("/Image"))
}

func parsePDFToUnicodeCMaps(streams [][]byte) map[uint16]rune {
	cmap := map[uint16]rune{}
	for _, st := range streams {
		parsePDFCMapInto(st, cmap)
	}
	return cmap
}

func parsePDFCMapInto(st []byte, cmap map[uint16]rune) {
	bfCharRe := regexp.MustCompile(`(?s)beginbfchar\s+(.*?)\s+endbfchar`)
	bfRangeRe := regexp.MustCompile(`(?s)beginbfrange\s+(.*?)\s+endbfrange`)
	hexPairRe := regexp.MustCompile(`<([0-9a-fA-F]+)>\s*<([0-9a-fA-F]+)>`)
	hexTripleRe := regexp.MustCompile(`<([0-9a-fA-F]+)>\s*<([0-9a-fA-F]+)>\s*<([0-9a-fA-F]+)>`)
	if !bytes.Contains(st, []byte("beginbfchar")) && !bytes.Contains(st, []byte("beginbfrange")) {
		return
	}
	s := string(st)
	for _, m := range bfCharRe.FindAllStringSubmatch(s, -1) {
		for _, p := range hexPairRe.FindAllStringSubmatch(m[1], -1) {
			src, err1 := strconv.ParseUint(p[1], 16, 16)
			dst := decodeUTF16Hex(p[2])
			if err1 == nil && len(dst) > 0 {
				cmap[uint16(src)] = dst[0]
			}
		}
	}
	for _, m := range bfRangeRe.FindAllStringSubmatch(s, -1) {
		for _, p := range hexTripleRe.FindAllStringSubmatch(m[1], -1) {
			lo, err1 := strconv.ParseUint(p[1], 16, 16)
			hi, err2 := strconv.ParseUint(p[2], 16, 16)
			dst := decodeUTF16Hex(p[3])
			if err1 == nil && err2 == nil && len(dst) > 0 && hi >= lo && hi-lo < 512 {
				base := dst[0]
				for code := lo; code <= hi; code++ {
					cmap[uint16(code)] = base + rune(code-lo)
				}
			}
		}
	}
}

func decodeUTF16Hex(h string) []rune {
	if len(h)%2 == 1 {
		h += "0"
	}
	b, err := hex.DecodeString(h)
	if err != nil || len(b) == 0 {
		return nil
	}
	if len(b) == 1 {
		return []rune{rune(b[0])}
	}
	u16 := make([]uint16, 0, len(b)/2)
	for i := 0; i+1 < len(b); i += 2 {
		u16 = append(u16, uint16(b[i])<<8|uint16(b[i+1]))
	}
	return utf16.Decode(u16)
}

func decodePDFHexString(h string, cmap map[uint16]rune) string {
	clean := strings.Map(func(r rune) rune {
		if (r >= '0' && r <= '9') || (r >= 'a' && r <= 'f') || (r >= 'A' && r <= 'F') {
			return r
		}
		return -1
	}, h)
	if len(clean) == 0 {
		return ""
	}
	if len(clean)%2 == 1 {
		clean += "0"
	}
	b, err := hex.DecodeString(clean)
	if err != nil {
		return ""
	}
	if len(b) >= 2 && b[0] == 0xFE && b[1] == 0xFF {
		return string(decodeUTF16Hex(clean[4:]))
	}
	if len(cmap) > 0 && len(b)%2 == 0 {
		var sb strings.Builder
		hits := 0
		for i := 0; i < len(b); i += 2 {
			code := uint16(b[i])<<8 | uint16(b[i+1])
			if r, ok := cmap[code]; ok {
				sb.WriteRune(r)
				hits++
			}
		}
		if hits > 0 && hits*2 >= len(b)/2 {
			return sb.String()
		}
	}
	if len(cmap) > 0 {
		var sb strings.Builder
		hits := 0
		for _, c := range b {
			if r, ok := cmap[uint16(c)]; ok {
				sb.WriteRune(r)
				hits++
			}
		}
		if hits > 0 && hits*2 >= len(b) {
			return sb.String()
		}
	}
	var sb strings.Builder
	for _, c := range b {
		if c >= 32 && c < 127 {
			sb.WriteByte(c)
		} else if c >= 160 {
			sb.WriteRune(rune(c))
		}
	}
	return sb.String()
}

func decodePDFLiteral(raw string) string {
	var sb strings.Builder
	for i := 0; i < len(raw); i++ {
		c := raw[i]
		if c == '\\' && i+1 < len(raw) {
			i++
			switch raw[i] {
			case 'n':
				sb.WriteByte('\n')
			case 'r':
				sb.WriteByte('\r')
			case 't':
				sb.WriteByte(' ')
			case '(', ')', '\\':
				sb.WriteByte(raw[i])
			case '\r', '\n':
			default:
				if raw[i] >= '0' && raw[i] <= '7' {
					oct := string(raw[i])
					for k := 0; k < 2 && i+1 < len(raw) && raw[i+1] >= '0' && raw[i+1] <= '7'; k++ {
						i++
						oct += string(raw[i])
					}
					if v, err := strconv.ParseInt(oct, 8, 32); err == nil && v >= 32 {
						sb.WriteRune(rune(v))
					}
				}
			}
			continue
		}
		if c >= 32 && c < 127 {
			sb.WriteByte(c)
		} else if c >= 160 {
			sb.WriteRune(rune(c))
		}
	}
	return sb.String()
}

func extractPDFStreamLines(st []byte, cmap map[uint16]rune, deadline time.Time) []string {
	var lines []string
	blocks := pdfBTRe.FindAllSubmatch(st, -1)
	for _, blk := range blocks {
		body := string(blk[1])
		var cur strings.Builder
		flushLine := func(paraBreak bool) {
			s := strings.TrimSpace(cur.String())
			cur.Reset()
			if s != "" {
				lines = append(lines, s)
			}
			if paraBreak && len(lines) > 0 && lines[len(lines)-1] != "" {
				lines = append(lines, "")
			}
		}

		i := 0
		var numStack []float64
		lastY := 0.0
		hasY := false
		steps := 0
		for i < len(body) {
			steps++
			if steps%4096 == 0 && time.Now().After(deadline) {
				return lines
			}
			c := body[i]
			if c == ' ' || c == '\t' || c == '\r' || c == '\n' {
				i++
				continue
			}
			if c == '(' {
				depth := 1
				start := i + 1
				i++
				for i < len(body) && depth > 0 {
					if body[i] == '\\' && i+1 < len(body) {
						i += 2
						continue
					}
					if body[i] == '(' {
						depth++
					} else if body[i] == ')' {
						depth--
					}
					i++
				}
				end := i - 1
				if end > start {
					cur.WriteString(decodePDFLiteral(body[start:end]))
				}
				continue
			}
			if c == '<' && (i+1 >= len(body) || body[i+1] != '<') {
				start := i + 1
				i++
				for i < len(body) && body[i] != '>' {
					i++
				}
				if i > start {
					cur.WriteString(decodePDFHexString(body[start:i], cmap))
				}
				if i < len(body) {
					i++
				}
				continue
			}
			if c == '[' {
				i++
				for i < len(body) && body[i] != ']' {
					ch := body[i]
					if ch == '(' {
						depth := 1
						start := i + 1
						i++
						for i < len(body) && depth > 0 {
							if body[i] == '\\' && i+1 < len(body) {
								i += 2
								continue
							}
							if body[i] == '(' {
								depth++
							} else if body[i] == ')' {
								depth--
							}
							i++
						}
						if i-1 > start {
							cur.WriteString(decodePDFLiteral(body[start : i-1]))
						}
					} else if ch == '<' {
						start := i + 1
						i++
						for i < len(body) && body[i] != '>' {
							i++
						}
						if i > start {
							cur.WriteString(decodePDFHexString(body[start:i], cmap))
						}
						if i < len(body) {
							i++
						}
					} else if ch == '-' || (ch >= '0' && ch <= '9') || ch == '.' {
						start := i
						i++
						for i < len(body) && ((body[i] >= '0' && body[i] <= '9') || body[i] == '.' || body[i] == '-') {
							i++
						}
						if n, err := strconv.ParseFloat(body[start:i], 64); err == nil && n <= -120 {
							if cur.Len() > 0 && !strings.HasSuffix(cur.String(), " ") {
								cur.WriteByte(' ')
							}
						}
					} else {
						i++
					}
				}
				if i < len(body) {
					i++
				}
				continue
			}
			start := i
			for i < len(body) && body[i] != ' ' && body[i] != '\t' && body[i] != '\r' && body[i] != '\n' && body[i] != '(' && body[i] != '<' && body[i] != '[' && body[i] != ']' {
				i++
			}
			if i == start {
				// A stray delimiter such as ']' outside an array. Skip it so
				// the scan always moves forward.
				i++
				continue
			}
			tok := body[start:i]
			if n, err := strconv.ParseFloat(tok, 64); err == nil {
				numStack = append(numStack, n)
				if len(numStack) > 8 {
					numStack = numStack[len(numStack)-8:]
				}
				continue
			}
			switch tok {
			case "Td", "TD":
				if len(numStack) >= 2 {
					dy := numStack[len(numStack)-1]
					if dy < -1 || dy > 1 {
						flushLine(dy < -18 || dy > 18)
					} else if cur.Len() > 0 && !strings.HasSuffix(cur.String(), " ") {
						cur.WriteByte(' ')
					}
				}
				numStack = nil
			case "Tm":
				if len(numStack) >= 6 {
					y := numStack[len(numStack)-1]
					if hasY {
						diff := lastY - y
						if diff > 1 || diff < -1 {
							flushLine(diff > 18 || diff < -18)
						} else if cur.Len() > 0 && !strings.HasSuffix(cur.String(), " ") {
							cur.WriteByte(' ')
						}
					}
					lastY = y
					hasY = true
				}
				numStack = nil
			case "T*", "'", `"`:
				flushLine(false)
				numStack = nil
			default:
				numStack = nil
			}
		}
		flushLine(true)
	}
	return lines
}

func isPrintableEnough(s string) bool {
	letters := 0
	for _, r := range s {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			letters++
		}
	}
	return letters > 0
}

// pdfBlankLineRe matches a form blank drawn as dots, ellipses or underscores.
var pdfBlankLineRe = regexp.MustCompile(`^[.…_\-\s]{3,}$`)

func pdfLinesToHTML(lines []string) string {
	var out strings.Builder
	var para []string
	listOpen := false
	firstHeading := true

	closeList := func() {
		if listOpen {
			out.WriteString("</ul>")
			listOpen = false
		}
	}
	flushPara := func() {
		if len(para) == 0 {
			return
		}
		joined := strings.TrimSpace(strings.Join(para, " "))
		para = nil
		if !isPrintableEnough(joined) {
			return
		}
		closeList()
		out.WriteString("<p>")
		out.WriteString(escapeHTML(joined))
		out.WriteString("</p>")
	}

	for _, raw := range lines {
		ln := strings.TrimSpace(raw)
		if ln == "" {
			flushPara()
			closeList()
			continue
		}
		if !isPrintableEnough(ln) {
			if !pdfBlankLineRe.MatchString(ln) {
				continue
			}
			// A line of dots or underscores is a fill-in blank on a form.
			// Keep it so the blank is not lost on import.
			flushPara()
			closeList()
			out.WriteString("<p>")
			out.WriteString(escapeHTML(ln))
			out.WriteString("</p>")
			continue
		}
		if m := pdfBulletRe.FindStringSubmatch(ln); m != nil {
			flushPara()
			if !listOpen {
				out.WriteString("<ul>")
				listOpen = true
			}
			out.WriteString("<li>")
			out.WriteString(escapeHTML(strings.TrimSpace(m[1])))
			out.WriteString("</li>")
			continue
		}
		if len(ln) <= 70 && pdfHeadingRe.MatchString(ln) {
			flushPara()
			closeList()
			tag := "h2"
			if firstHeading {
				tag = "h1"
				firstHeading = false
			}
			out.WriteByte('<')
			out.WriteString(tag)
			out.WriteByte('>')
			out.WriteString(escapeHTML(ln))
			out.WriteString("</")
			out.WriteString(tag)
			out.WriteByte('>')
			continue
		}
		if pdfClauseRe.MatchString(ln) && len(para) > 0 {
			flushPara()
		}
		para = append(para, ln)
	}
	flushPara()
	closeList()
	return out.String()
}
