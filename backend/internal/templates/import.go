package templates

import (
	"archive/zip"
	"bytes"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/thoughtful-za/signing/internal/pdf"
)

const (
	MaxUploadBytes     = 6 << 20
	maxUncompressed    = 20 << 20
	maxZipFiles        = 80
	maxImportPages     = 40
	maxImportHTMLChars = 36000
)

var (
	ErrImportType    = errors.New("please upload a Word .docx, PDF, .txt, .rtf, .odt or .html file")
	ErrImportDoc     = errors.New("legacy Word .doc files cannot be imported well. Save the file as .docx or PDF, then try again")
	ErrImportSize    = errors.New("that file is too large. Please use a file under 6 MB")
	ErrImportPages   = errors.New("that file has too many pages. Please use a document of 40 pages or fewer")
	ErrImportEmpty   = errors.New("I couldn't find readable text in that file")
	ErrImportUnsafe  = errors.New("that file could not be opened safely")
	ErrImportTooLong = errors.New("that document is too long to turn into a template in one go")
)

type ImportResult struct {
	HTML     string   `json:"html"`
	Name     string   `json:"name"`
	Warnings []string `json:"warnings"`
	Format   string   `json:"format"`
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
	var err error
	switch ext {
	case ".txt":
		html = textToHTML(string(data))
	case ".html", ".htm":
		html = pdf.SanitizeHTML(string(data))
	case ".rtf":
		html = rtfToHTML(string(data))
	case ".docx":
		html, warnings, err = docxToHTML(data)
	case ".odt":
		html, warnings, err = odtToHTML(data)
	case ".pdf":
		html, warnings, err = pdfToHTML(data)
	case ".doc":
		return ImportResult{}, ErrImportDoc
	default:
		return ImportResult{}, ErrImportType
	}
	if err != nil {
		return ImportResult{}, err
	}
	html = pdf.SanitizeHTML(html)
	if strings.TrimSpace(stripTags(html)) == "" {
		return ImportResult{}, ErrImportEmpty
	}
	if utf8.RuneCountInString(html) > maxImportHTMLChars {
		return ImportResult{}, ErrImportTooLong
	}
	if err := pdf.ValidateTemplateHTML("import", "", html, ""); err != nil {
		html = pdf.SanitizeHTML(html)
	}
	base := strings.TrimSuffix(name, filepath.Ext(name))
	if base == "" {
		base = "Imported template"
	}
	if warnings == nil {
		warnings = []string{}
	}
	return ImportResult{HTML: html, Name: base, Warnings: warnings, Format: strings.TrimPrefix(ext, ".")}, nil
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
		if strings.Contains(name, "..") || strings.HasPrefix(name, "/") {
			return nil, ErrImportUnsafe
		}
	}
	return zr, nil
}

func readZipFile(zr *zip.Reader, want string) ([]byte, error) {
	want = strings.ToLower(want)
	for _, f := range zr.File {
		if strings.ToLower(f.Name) == want {
			rc, err := f.Open()
			if err != nil {
				return nil, ErrImportUnsafe
			}
			defer rc.Close()
			b, err := io.ReadAll(io.LimitReader(rc, maxUncompressed+1))
			if err != nil || len(b) > maxUncompressed {
				return nil, ErrImportUnsafe
			}
			return b, nil
		}
	}
	return nil, ErrImportEmpty
}

func docxToHTML(data []byte) (string, []string, error) {
	zr, err := openZip(data)
	if err != nil {
		return "", nil, err
	}
	raw, err := readZipFile(zr, "word/document.xml")
	if err != nil {
		return "", nil, err
	}
	html, warns := officeXMLToHTML(raw, "w")
	return html, warns, nil
}

func odtToHTML(data []byte) (string, []string, error) {
	zr, err := openZip(data)
	if err != nil {
		return "", nil, err
	}
	raw, err := readZipFile(zr, "content.xml")
	if err != nil {
		return "", nil, err
	}
	html, warns := officeXMLToHTML(raw, "text")
	return html, warns, nil
}

func officeXMLToHTML(raw []byte, kind string) (string, []string) {
	dec := xml.NewDecoder(bytes.NewReader(raw))
	var b strings.Builder
	var para strings.Builder
	inPara := false
	bold, italic, under := false, false, false
	heading := 0
	list := ""
	inTable := false
	inCell := false
	warnings := []string{}
	flushPara := func() {
		txt := strings.TrimSpace(para.String())
		para.Reset()
		if txt == "" && !inCell {
			inPara = false
			heading = 0
			return
		}
		if heading > 0 {
			if heading > 3 {
				heading = 3
			}
			b.WriteString(fmt.Sprintf("<h%d>%s</h%d>", heading, txt, heading))
		} else if list != "" {
			b.WriteString("<li>" + txt + "</li>")
		} else if inCell {
			b.WriteString(txt)
		} else {
			b.WriteString("<p>" + txt + "</p>")
		}
		inPara = false
		heading = 0
	}
	openList := func(kind string) {
		if list == kind {
			return
		}
		if list != "" {
			b.WriteString("</" + list + ">")
		}
		list = kind
		b.WriteString("<" + kind + ">")
	}
	closeList := func() {
		if list != "" {
			b.WriteString("</" + list + ">")
			list = ""
		}
	}
	for {
		tok, err := dec.Token()
		if err != nil {
			break
		}
		switch t := tok.(type) {
		case xml.StartElement:
			name := t.Name.Local
			switch name {
			case "p", "h":
				if inPara {
					flushPara()
				}
				inPara = true
				if name == "h" {
					heading = 2
					for _, a := range t.Attr {
						if a.Name.Local == "outline-level" {
							fmt.Sscanf(a.Value, "%d", &heading)
						}
					}
				}
			case "tbl", "table":
				closeList()
				if inPara {
					flushPara()
				}
				inTable = true
				b.WriteString("<table><tbody>")
			case "tr", "table-row":
				b.WriteString("<tr>")
			case "tc", "table-cell":
				inCell = true
				b.WriteString("<td>")
			case "b", "bCs":
				bold = true
			case "i", "iCs":
				italic = true
			case "u":
				under = true
			case "ilvl", "numPr":
				openList("ul")
			case "spacing", "sz", "rFonts", "color", "jc":
				// formatting is applied from run properties below when present
			}
			if name == "pStyle" || name == "rStyle" {
				for _, a := range t.Attr {
					v := strings.ToLower(a.Value)
					if strings.Contains(v, "heading1") || v == "heading 1" || strings.HasSuffix(v, "1") && strings.Contains(v, "heading") {
						heading = 1
					} else if strings.Contains(v, "heading2") {
						heading = 2
					} else if strings.Contains(v, "heading") {
						heading = 3
					}
				}
			}
			if name == "jc" {
				// alignment kept when we wrap later if needed
			}
			_ = kind
		case xml.EndElement:
			name := t.Name.Local
			switch name {
			case "p", "h":
				flushPara()
			case "b", "bCs":
				bold = false
			case "i", "iCs":
				italic = false
			case "u":
				under = false
			case "tc", "table-cell":
				if inPara {
					flushPara()
				}
				b.WriteString("</td>")
				inCell = false
			case "tr", "table-row":
				b.WriteString("</tr>")
			case "tbl", "table":
				b.WriteString("</tbody></table>")
				inTable = false
			case "numPr":
				closeList()
			}
		case xml.CharData:
			if !inPara && !inCell {
				continue
			}
			txt := escapeHTML(string(t))
			if strings.TrimSpace(string(t)) == "" && txt == "" {
				continue
			}
			if bold {
				txt = "<strong>" + txt + "</strong>"
			}
			if italic {
				txt = "<em>" + txt + "</em>"
			}
			if under {
				txt = "<u>" + txt + "</u>"
			}
			para.WriteString(txt)
		}
	}
	if inPara {
		flushPara()
	}
	closeList()
	if inTable {
		b.WriteString("</tbody></table>")
	}
	if strings.Contains(string(raw), "w:drawing") || strings.Contains(string(raw), "draw:image") {
		warnings = append(warnings, "Pictures in the file were left out. You can describe them in the template if you need to.")
	}
	return b.String(), warnings
}

func rtfToHTML(s string) string {
	var b strings.Builder
	var para strings.Builder
	bold, italic, under := false, false, false
	flush := func() {
		txt := strings.TrimSpace(para.String())
		para.Reset()
		if txt != "" {
			b.WriteString("<p>" + txt + "</p>")
		}
	}
	var run strings.Builder
	flushRun := func() {
		if run.Len() == 0 {
			return
		}
		piece := escapeHTML(run.String())
		run.Reset()
		if bold {
			piece = "<strong>" + piece + "</strong>"
		}
		if italic {
			piece = "<em>" + piece + "</em>"
		}
		if under {
			piece = "<u>" + piece + "</u>"
		}
		para.WriteString(piece)
	}
	i := 0
	for i < len(s) {
		if s[i] == '{' || s[i] == '}' {
			i++
			continue
		}
		if s[i] == '\\' {
			flushRun()
			i++
			if i >= len(s) {
				break
			}
			if s[i] == '\\' || s[i] == '{' || s[i] == '}' {
				run.WriteByte(s[i])
				i++
				continue
			}
			start := i
			for i < len(s) && ((s[i] >= 'a' && s[i] <= 'z') || (s[i] >= 'A' && s[i] <= 'Z')) {
				i++
			}
			word := s[start:i]
			if i < len(s) && (s[i] == '-' || (s[i] >= '0' && s[i] <= '9')) {
				for i < len(s) && (s[i] == '-' || (s[i] >= '0' && s[i] <= '9')) {
					i++
				}
			}
			if i < len(s) && s[i] == ' ' {
				i++
			}
			switch word {
			case "par", "line":
				flushRun()
				flush()
			case "b":
				bold = true
			case "i":
				italic = true
			case "ul":
				under = true
			case "b0":
				bold = false
			case "i0":
				italic = false
			case "ulnone", "ul0":
				under = false
			case "tab":
				run.WriteByte(' ')
			}
			continue
		}
		ch := s[i]
		i++
		if ch == '\n' || ch == '\r' {
			continue
		}
		run.WriteByte(ch)
	}
	flushRun()
	flush()
	// Merge adjacent identical wrappers roughly by sanitising later.
	return b.String()
}

var pdfTextRe = regexp.MustCompile(`\((?:\\.|[^\\)])*\)`)

func pdfToHTML(data []byte) (string, []string, error) {
	if !bytes.HasPrefix(bytes.TrimSpace(data), []byte("%PDF")) {
		return "", nil, ErrImportUnsafe
	}
	pages := bytes.Count(data, []byte("/Type /Page"))
	if pages > maxImportPages {
		return "", nil, ErrImportPages
	}
	text := extractPDFText(data)
	if strings.TrimSpace(text) == "" {
		return "", []string{"This PDF looks scanned or has no extractable text."}, ErrImportEmpty
	}
	return textToHTML(text), nil, nil
}

func extractPDFText(data []byte) string {
	var out strings.Builder
	// Uncompressed literal strings.
	for _, m := range pdfTextRe.FindAll(data, 8000) {
		s := unescapePDF(string(m[1 : len(m)-1]))
		if strings.TrimSpace(s) != "" {
			out.WriteString(s)
			out.WriteByte(' ')
		}
	}
	// Inflate Flate streams and try again.
	rest := data
	for {
		i := bytes.Index(rest, []byte("stream"))
		if i < 0 {
			break
		}
		rest = rest[i+6:]
		if len(rest) > 0 && rest[0] == '\r' {
			rest = rest[1:]
		}
		if len(rest) > 0 && rest[0] == '\n' {
			rest = rest[1:]
		}
		j := bytes.Index(rest, []byte("endstream"))
		if j < 0 {
			break
		}
		chunk := rest[:j]
		rest = rest[j+9:]
		if inflated, err := inflate(chunk); err == nil {
			for _, m := range pdfTextRe.FindAll(inflated, 4000) {
				s := unescapePDF(string(m[1 : len(m)-1]))
				if strings.TrimSpace(s) != "" {
					out.WriteString(s)
					out.WriteByte(' ')
				}
			}
		}
	}
	return strings.Join(strings.Fields(out.String()), " ")
}

func unescapePDF(s string) string {
	s = strings.ReplaceAll(s, `\(`, "(")
	s = strings.ReplaceAll(s, `\)`, ")")
	s = strings.ReplaceAll(s, `\\`, `\`)
	s = strings.ReplaceAll(s, `\n`, "\n")
	return s
}
