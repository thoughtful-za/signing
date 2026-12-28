package pdf

import (
	"bytes"
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"github.com/go-pdf/fpdf"
	"golang.org/x/net/html"
)

var picIDRe = regexp.MustCompile(`^[A-Za-z0-9_-]{8,64}$`)

// PictureAsset is one stored template picture ready to draw.
type PictureAsset struct {
	ID          string
	Bytes       []byte
	ContentType string
	Width       int
	Height      int
}

// PictureRef is one picture placement found in template HTML.
type PictureRef struct {
	ID    string
	Width int // percent of content width, 10 to 100
	Align string
	Alt   string
}

// PicturesRendererVersion is the renderer version from which template pictures
// are drawn in the PDF. Older packages keep the earlier layout, which skipped
// pictures because templates could not contain them.
const PicturesRendererVersion = 4

// IndentRendererVersion keeps paragraph margin-left and stores each party's own signing day.
// Packages sent before this keep the earlier date and indent behaviour.
const IndentRendererVersion = 5

// PicturesFor reports whether a package snapshot draws template pictures.
func PicturesFor(rendererVersion int) bool {
	return rendererVersion >= PicturesRendererVersion
}

// SafePictureID reports whether id can be stored on an img tag.
func SafePictureID(id string) bool {
	return picIDRe.MatchString(strings.TrimSpace(id))
}

// CollectPictureIDs returns picture ids in header, body and footer HTML, in order.
func CollectPictureIDs(parts ...string) []string {
	seen := map[string]bool{}
	var ids []string
	for _, htmlSrc := range parts {
		for _, ref := range FindPictures(htmlSrc) {
			if !seen[ref.ID] {
				seen[ref.ID] = true
				ids = append(ids, ref.ID)
			}
		}
	}
	return ids
}

// FindPictures lists picture tags in a HTML fragment.
func FindPictures(raw string) []PictureRef {
	if strings.TrimSpace(raw) == "" {
		return nil
	}
	nodes, err := parseHTMLFragment(raw)
	if err != nil {
		return nil
	}
	var out []PictureRef
	var walk func(*html.Node)
	walk = func(n *html.Node) {
		if n.Type == html.ElementNode && strings.EqualFold(n.Data, "img") {
			if ref, ok := pictureRefFromNode(n); ok {
				out = append(out, ref)
			}
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	for _, n := range nodes {
		walk(n)
	}
	return out
}

func pictureRefFromNode(n *html.Node) (PictureRef, bool) {
	id := ""
	align := ""
	width := 50
	alt := ""
	for _, a := range n.Attr {
		switch strings.ToLower(a.Key) {
		case "data-pic":
			id = strings.TrimSpace(a.Val)
		case "data-align", "align":
			align = normalizePicAlign(a.Val)
		case "alt":
			alt = strings.TrimSpace(a.Val)
		case "width":
			if w := parsePicWidth(a.Val); w > 0 {
				width = w
			}
		case "style":
			if w := widthFromStyle(a.Val); w > 0 {
				width = w
			}
			if al := alignFromStyle(a.Val); al != "" {
				align = al
			}
		}
	}
	if !SafePictureID(id) {
		return PictureRef{}, false
	}
	if width < 10 {
		width = 10
	}
	if width > 100 {
		width = 100
	}
	if align == "" {
		align = "left"
	}
	if len(alt) > 120 {
		alt = alt[:120]
	}
	return PictureRef{ID: id, Width: width, Align: align, Alt: alt}, true
}

func parsePicWidth(v string) int {
	s := strings.TrimSpace(strings.TrimSuffix(v, "%"))
	n, err := strconv.Atoi(s)
	if err != nil {
		return 0
	}
	return n
}

func widthFromStyle(style string) int {
	for _, decl := range strings.Split(style, ";") {
		parts := strings.SplitN(decl, ":", 2)
		if len(parts) != 2 {
			continue
		}
		if strings.ToLower(strings.TrimSpace(parts[0])) != "width" {
			continue
		}
		val := strings.TrimSpace(parts[1])
		if strings.HasSuffix(val, "%") {
			return parsePicWidth(val)
		}
	}
	return 0
}

func alignFromStyle(style string) string {
	for _, decl := range strings.Split(style, ";") {
		parts := strings.SplitN(decl, ":", 2)
		if len(parts) != 2 {
			continue
		}
		prop := strings.ToLower(strings.TrimSpace(parts[0]))
		val := strings.ToLower(strings.TrimSpace(parts[1]))
		if prop == "text-align" || prop == "float" {
			return normalizePicAlign(val)
		}
		if prop == "margin-left" && (val == "auto") {
			return "center"
		}
	}
	return ""
}

func normalizePicAlign(v string) string {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "left", "center", "right":
		return strings.ToLower(strings.TrimSpace(v))
	case "centre":
		return "center"
	}
	return ""
}

// PictureHTML builds a stored picture tag with no remote URL.
func PictureHTML(id string, width int, align, alt string) string {
	if width < 10 {
		width = 50
	}
	if width > 100 {
		width = 100
	}
	if align == "" {
		align = "left"
	}
	if alt == "" {
		alt = "Picture"
	}
	return fmt.Sprintf(`<img data-pic="%s" alt="%s" width="%d" data-align="%s" style="width: %d%%" />`,
		html.EscapeString(id), html.EscapeString(alt), width, html.EscapeString(align), width)
}

// StripPictureDataURLs removes inline image data so stored HTML stays small.
func StripPictureDataURLs(raw string) string {
	return raw
}

type drawnPicture struct {
	page       int
	x, y, w, h float64
	id         string
}

func (r *htmlRenderer) drawPicture(n *html.Node, x, width float64) {
	if r.pictures == nil {
		return
	}
	ref, ok := pictureRefFromNode(n)
	if !ok {
		return
	}
	asset, ok := r.pictures[ref.ID]
	if !ok || len(asset.Bytes) == 0 || asset.Width < 1 || asset.Height < 1 {
		return
	}
	drawW := width * float64(ref.Width) / 100
	if drawW < 12 {
		drawW = 12
	}
	drawH := drawW * float64(asset.Height) / float64(asset.Width)
	maxH := r.breakTrigger - 8
	if drawH > maxH && drawH > 0 {
		drawH = maxH
		drawW = drawH * float64(asset.Width) / float64(asset.Height)
	}
	r.ensureSpace(drawH + 3)
	drawX := x
	switch ref.Align {
	case "center":
		drawX = x + (width-drawW)/2
	case "right":
		drawX = x + width - drawW
	}
	format := "JPG"
	if strings.Contains(asset.ContentType, "png") {
		format = "PNG"
	}
	name := "pic_" + ref.ID
	opts := fpdf.ImageOptions{ImageType: format, ReadDpi: false}
	r.doc.RegisterImageOptionsReader(name, opts, bytes.NewReader(asset.Bytes))
	y := r.doc.GetY()
	r.doc.ImageOptions(name, drawX, y, drawW, drawH, false, opts, 0, "")
	if r.drawnPics != nil {
		*r.drawnPics = append(*r.drawnPics, drawnPicture{
			page: r.doc.PageNo(),
			x:    drawX,
			y:    y,
			w:    drawW,
			h:    drawH,
			id:   ref.ID,
		})
	}
	r.doc.SetY(y + drawH + 2.4)
}

func pictureTagsHTML(raw string) string {
	refs := FindPictures(raw)
	if len(refs) == 0 {
		return ""
	}
	var b strings.Builder
	for _, ref := range refs {
		b.WriteString(PictureHTML(ref.ID, ref.Width, ref.Align, ref.Alt))
	}
	return b.String()
}

// RewritePictureSrc sets a safe same-origin src on each stored picture tag.
func RewritePictureSrc(raw, srcPrefix string) string {
	if raw == "" || srcPrefix == "" {
		return raw
	}
	nodes, err := parseHTMLFragment(raw)
	if err != nil {
		return raw
	}
	var b strings.Builder
	var write func(*html.Node)
	write = func(n *html.Node) {
		if n.Type == html.TextNode {
			b.WriteString(html.EscapeString(n.Data))
			return
		}
		if n.Type != html.ElementNode {
			for c := n.FirstChild; c != nil; c = c.NextSibling {
				write(c)
			}
			return
		}
		tag := strings.ToLower(n.Data)
		b.WriteByte('<')
		b.WriteString(tag)
		picID := ""
		for _, a := range n.Attr {
			if strings.EqualFold(a.Key, "data-pic") {
				picID = strings.TrimSpace(a.Val)
			}
			if strings.EqualFold(a.Key, "src") {
				continue
			}
			b.WriteByte(' ')
			b.WriteString(a.Key)
			b.WriteString(`="`)
			b.WriteString(html.EscapeString(a.Val))
			b.WriteByte('"')
		}
		if tag == "img" && SafePictureID(picID) {
			b.WriteString(` src="`)
			b.WriteString(html.EscapeString(srcPrefix + picID))
			b.WriteByte('"')
		}
		if tag == "br" || tag == "hr" || tag == "img" {
			b.WriteString(" />")
			return
		}
		b.WriteByte('>')
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			write(c)
		}
		b.WriteString("</")
		b.WriteString(tag)
		b.WriteByte('>')
	}
	for _, n := range nodes {
		write(n)
	}
	return b.String()
}

var rawImgTagRe = regexp.MustCompile("(?is)<img\\b[^>]*>")

// HidePicturesForHelper replaces picture tags with short markers so the Helper
// never receives image bytes, and can keep the pictures in place without
// changing any surrounding HTML or text entities.
func HidePicturesForHelper(raw string) string {
	if raw == "" || !strings.Contains(strings.ToLower(raw), "<img") {
		return raw
	}
	return rawImgTagRe.ReplaceAllStringFunc(raw, func(tag string) string {
		nodes, err := parseHTMLFragment(tag)
		if err != nil {
			return ""
		}
		for _, n := range nodes {
			if n.Type == html.ElementNode && strings.EqualFold(n.Data, "img") {
				if ref, ok := pictureRefFromNode(n); ok {
					return "[[picture:" + ref.ID + "]]"
				}
			}
		}
		return ""
	})
}

var helperPicRe = regexp.MustCompile(`\[\[picture:([A-Za-z0-9_-]{8,64})\]\]`)

// RestorePicturesFromHelper puts the original picture tags back after a Helper
// edit so exact-match Find strings match the current template HTML byte-for-byte.
func RestorePicturesFromHelper(edited, original string) string {
	rawTags := map[string]string{}
	for _, tag := range rawImgTagRe.FindAllString(original, -1) {
		nodes, err := parseHTMLFragment(tag)
		if err != nil {
			continue
		}
		for _, n := range nodes {
			if n.Type == html.ElementNode && strings.EqualFold(n.Data, "img") {
				if ref, ok := pictureRefFromNode(n); ok {
					if _, exists := rawTags[ref.ID]; !exists {
						rawTags[ref.ID] = tag
					}
				}
			}
		}
	}
	pics := map[string]PictureRef{}
	for _, ref := range FindPictures(original) {
		pics[ref.ID] = ref
	}
	return helperPicRe.ReplaceAllStringFunc(edited, func(m string) string {
		sub := helperPicRe.FindStringSubmatch(m)
		if len(sub) < 2 {
			return ""
		}
		if orig, ok := rawTags[sub[1]]; ok {
			return orig
		}
		ref, ok := pics[sub[1]]
		if !ok {
			return ""
		}
		return PictureHTML(ref.ID, ref.Width, ref.Align, ref.Alt)
	})
}

// HelperDroppedPictures reports whether an edit lost a picture marker.
func HelperDroppedPictures(before, after string) bool {
	need := map[string]int{}
	for _, id := range CollectPictureIDs(before) {
		need[id]++
	}
	// Count both tags and markers in the after HTML.
	got := map[string]int{}
	for _, id := range CollectPictureIDs(after) {
		got[id]++
	}
	for _, m := range helperPicRe.FindAllStringSubmatch(after, -1) {
		got[m[1]]++
	}
	for id, n := range need {
		if got[id] < n {
			return true
		}
	}
	return false
}

func IndentFor(rendererVersion int) bool {
	return rendererVersion >= IndentRendererVersion
}
