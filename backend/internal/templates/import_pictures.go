package templates

import (
	"archive/zip"
	"bytes"
	"encoding/base64"
	"encoding/xml"
	"fmt"
	"io"
	"path"
	"regexp"
	"strings"

	"github.com/thoughtful-za/signing/internal/crypto"
	"github.com/thoughtful-za/signing/internal/limits"
	"github.com/thoughtful-za/signing/internal/pdf"
	"github.com/thoughtful-za/signing/internal/picture"
	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

func importPictureAssets(pics []ImportPicture) []pdf.PictureAsset {
	out := make([]pdf.PictureAsset, 0, len(pics))
	for _, p := range pics {
		out = append(out, pdf.PictureAsset{ID: p.ID, Bytes: p.Bytes, ContentType: p.ContentType, Width: p.Width, Height: p.Height})
	}
	return out
}

func newImportPicture(raw []byte) (ImportPicture, error) {
	proc, err := picture.ProcessTemplatePicture(raw)
	if err != nil {
		return ImportPicture{}, err
	}
	id, err := crypto.RandomHex(8)
	if err != nil {
		return ImportPicture{}, err
	}
	return ImportPicture{ID: id, Width: proc.Width, Height: proc.Height, ContentType: proc.ContentType, Bytes: proc.Bytes}, nil
}

func pictureLimitWarning(kept, skipped int) string {
	if skipped <= 0 {
		return ""
	}
	return fmt.Sprintf("%d pictures were left out because a template can have at most %d pictures.", skipped, limits.DefaultMaxPictures)
}

func htmlImportWithPictures(raw string) (string, []ImportPicture, []string) {
	var warnings []string
	var pics []ImportPicture
	skipped := 0
	remote := 0
	root := &html.Node{Type: html.ElementNode, DataAtom: atom.Div, Data: "div"}
	nodes, err := html.ParseFragment(strings.NewReader(raw), root)
	if err != nil {
		return pdf.SanitizeHTML(raw), nil, nil
	}
	var rewrite func(*html.Node)
	rewrite = func(n *html.Node) {
		if n.Type == html.ElementNode && strings.EqualFold(n.Data, "img") {
			src := ""
			for _, a := range n.Attr {
				if strings.EqualFold(a.Key, "src") {
					src = strings.TrimSpace(a.Val)
				}
			}
			if strings.HasPrefix(strings.ToLower(src), "data:image/") {
				if len(pics) >= limits.DefaultMaxPictures {
					skipped++
					n.Parent.RemoveChild(n)
					return
				}
				rawImg, err := decodeDataURL(src)
				if err != nil {
					skipped++
					n.Parent.RemoveChild(n)
					return
				}
				pic, err := newImportPicture(rawImg)
				if err != nil {
					skipped++
					n.Parent.RemoveChild(n)
					return
				}
				pics = append(pics, pic)
				n.Attr = []html.Attribute{
					{Key: "data-pic", Val: pic.ID},
					{Key: "alt", Val: "Picture"},
					{Key: "width", Val: "50"},
					{Key: "data-align", Val: "left"},
					{Key: "style", Val: "width: 50%"},
				}
				return
			}
			if src != "" {
				remote++
			}
			if n.Parent != nil {
				n.Parent.RemoveChild(n)
			}
			return
		}
		for c := n.FirstChild; c != nil; {
			next := c.NextSibling
			rewrite(c)
			c = next
		}
	}
	for _, n := range nodes {
		rewrite(n)
	}
	var buf bytes.Buffer
	for _, n := range nodes {
		_ = html.Render(&buf, n)
	}
	if remote > 0 {
		warnings = append(warnings, "Pictures that use a web address were left out. Please add those pictures with Add picture.")
	}
	if w := pictureLimitWarning(len(pics), skipped); w != "" {
		warnings = append(warnings, w)
	}
	return buf.String(), pics, warnings
}

func decodeDataURL(src string) ([]byte, error) {
	comma := strings.IndexByte(src, ',')
	if comma < 0 || !strings.Contains(strings.ToLower(src[:comma]), ";base64") {
		return nil, fmt.Errorf("not a picture")
	}
	return base64.StdEncoding.DecodeString(strings.TrimSpace(src[comma+1:]))
}

func pdfPictureSkipWarning(data []byte) []string {
	if bytes.Contains(data, []byte("/Subtype /Image")) || bytes.Contains(data, []byte("/Subtype/Image")) {
		return []string{"Pictures in the PDF were left out. Please add them with Add picture if you need them."}
	}
	return nil
}

func docxXMLToHTMLWithPictures(zr *zip.Reader, docXML []byte) (string, []ImportPicture, []string, error) {
	rels := readDocxImageRels(zr)
	html, err := docxXMLToHTML(docXML)
	if err != nil {
		return "", nil, nil, err
	}
	var pics []ImportPicture
	var warnings []string
	skipped := 0
	used := 0
	media := listZipPrefix(zr, "word/media/")
	// Place pictures in document order when the XML names them, otherwise add
	// remaining media files at the end.
	order := docxPictureOrder(docXML, rels)
	if len(order) == 0 {
		order = media
	}
	seen := map[string]bool{}
	for _, name := range order {
		if seen[name] {
			continue
		}
		seen[name] = true
		raw, err := readZipFile(zr, name)
		if err != nil {
			skipped++
			continue
		}
		if !picture.LooksLikeRaster(raw) {
			skipped++
			continue
		}
		if len(pics) >= limits.DefaultMaxPictures {
			skipped++
			continue
		}
		pic, err := newImportPicture(raw)
		if err != nil {
			skipped++
			continue
		}
		pics = append(pics, pic)
		html += pdf.PictureHTML(pic.ID, 50, "left", "Picture")
		used++
	}
	for _, name := range media {
		if !seen[name] {
			skipped++
		}
	}
	if w := pictureLimitWarning(used, skipped); w != "" {
		warnings = append(warnings, w)
	} else if skipped > 0 {
		warnings = append(warnings, "Some pictures from the Word file could not be imported.")
	}
	return html, pics, warnings, nil
}

func odtXMLToHTMLWithPictures(zr *zip.Reader, docXML []byte) (string, []ImportPicture, []string, error) {
	html, err := odtXMLToHTML(docXML)
	if err != nil {
		return "", nil, nil, err
	}
	var pics []ImportPicture
	var warnings []string
	skipped := 0
	hrefs := odtPictureHrefs(docXML)
	if len(hrefs) == 0 {
		hrefs = listZipPrefix(zr, "Pictures/")
	}
	for _, href := range hrefs {
		name := strings.TrimPrefix(href, "./")
		raw, err := readZipFile(zr, name)
		if err != nil {
			skipped++
			continue
		}
		if !picture.LooksLikeRaster(raw) {
			skipped++
			continue
		}
		if len(pics) >= limits.DefaultMaxPictures {
			skipped++
			continue
		}
		pic, err := newImportPicture(raw)
		if err != nil {
			skipped++
			continue
		}
		pics = append(pics, pic)
		html += pdf.PictureHTML(pic.ID, 50, "left", "Picture")
	}
	if w := pictureLimitWarning(len(pics), skipped); w != "" {
		warnings = append(warnings, w)
	} else if skipped > 0 {
		warnings = append(warnings, "Some pictures from the ODT file could not be imported.")
	}
	return html, pics, warnings, nil
}

func listZipPrefix(zr *zip.Reader, prefix string) []string {
	var out []string
	for _, f := range zr.File {
		if strings.HasPrefix(f.Name, prefix) && !strings.HasSuffix(f.Name, "/") {
			out = append(out, f.Name)
		}
	}
	return out
}

func readDocxImageRels(zr *zip.Reader) map[string]string {
	out := map[string]string{}
	raw, err := readZipFile(zr, "word/_rels/document.xml.rels")
	if err != nil {
		return out
	}
	dec := xml.NewDecoder(bytes.NewReader(raw))
	for {
		tok, err := dec.Token()
		if err != nil {
			break
		}
		se, ok := tok.(xml.StartElement)
		if !ok || se.Name.Local != "Relationship" {
			continue
		}
		id, target, typ := "", "", ""
		for _, a := range se.Attr {
			switch a.Name.Local {
			case "Id":
				id = a.Value
			case "Target":
				target = a.Value
			case "Type":
				typ = a.Value
			}
		}
		if id == "" || target == "" || !strings.Contains(typ, "/image") {
			continue
		}
		target = strings.TrimPrefix(target, "/")
		if !strings.HasPrefix(target, "word/") {
			target = path.Clean("word/" + target)
		}
		out[id] = target
	}
	return out
}

var docxEmbedRe = regexp.MustCompile(`r:embed="([^"]+)"`)

func docxPictureOrder(docXML []byte, rels map[string]string) []string {
	var out []string
	for _, m := range docxEmbedRe.FindAllSubmatch(docXML, -1) {
		if target, ok := rels[string(m[1])]; ok {
			out = append(out, target)
		}
	}
	return out
}

var odtHrefRe = regexp.MustCompile(`(?i)xlink:href="([^"]+)"`)

func odtPictureHrefs(docXML []byte) []string {
	var out []string
	for _, m := range odtHrefRe.FindAllSubmatch(docXML, -1) {
		h := string(m[1])
		if strings.Contains(h, "Pictures/") || strings.HasPrefix(h, "media/") {
			out = append(out, h)
		}
	}
	return out
}

func readZipFileOptional(zr *zip.Reader, target string) ([]byte, error) {
	for _, f := range zr.File {
		if f.Name == target {
			rc, err := f.Open()
			if err != nil {
				return nil, err
			}
			defer rc.Close()
			return io.ReadAll(io.LimitReader(rc, maxUncompressed+1))
		}
	}
	return nil, fmt.Errorf("missing")
}
