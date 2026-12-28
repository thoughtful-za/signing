package pdf

import (
	"bytes"
	"net/url"
	"regexp"
	"strconv"
	"strings"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

var allowedSanitizeTags = map[string]bool{
	"p": true, "div": true, "span": true, "br": true, "hr": true,
	"h1": true, "h2": true, "h3": true, "h4": true, "h5": true, "h6": true,
	"strong": true, "b": true, "em": true, "i": true, "u": true, "s": true,
	"small": true, "sub": true, "sup": true, "mark": true,
	"code": true, "pre": true, "blockquote": true,
	"ul": true, "ol": true, "li": true,
	"table": true, "thead": true, "tbody": true, "tfoot": true,
	"tr": true, "th": true, "td": true, "caption": true,
	"section": true, "article": true, "header": true, "footer": true, "main": true,
	"a": true, "img": true,
}

var dropSubtreeTags = map[string]bool{
	"script": true, "style": true, "iframe": true, "object": true, "embed": true,
	"applet": true, "noscript": true, "svg": true, "math": true, "form": true,
	"input": true, "button": true, "textarea": true, "select": true, "option": true,
	"link": true, "meta": true, "base": true, "picture": true,
	"video": true, "audio": true, "source": true, "track": true, "canvas": true,
	"template": true, "head": true, "title": true,
}

var safeFieldIDRe = regexp.MustCompile("^[A-Za-z0-9_.-]{1,64}$")

// SanitizeHTML cleans template HTML with a strict allowlist so the browser
// signing view cannot execute scripts, fire event handlers, navigate to
// javascript: URLs, or trigger external resource loads.
func SanitizeHTML(raw string) string {
	if strings.TrimSpace(raw) == "" {
		return ""
	}
	root := &html.Node{Type: html.ElementNode, DataAtom: atom.Div, Data: "div"}
	nodes, err := html.ParseFragment(strings.NewReader(raw), root)
	if err != nil {
		return html.EscapeString(raw)
	}
	var out bytes.Buffer
	for _, n := range nodes {
		writeSanitizedNode(&out, n)
	}
	return out.String()
}

func writeSanitizedNode(out *bytes.Buffer, n *html.Node) {
	switch n.Type {
	case html.TextNode:
		out.WriteString(html.EscapeString(n.Data))
	case html.ElementNode:
		tag := strings.ToLower(n.Data)
		if dropSubtreeTags[tag] {
			return
		}
		if tag == "font" || tag == "center" || tag == "del" || tag == "strike" {
			// Convert legacy Word tags into canonical tags that carry safe styles.
			switch tag {
			case "center":
				n = cloneAs(n, "div")
				tag = "div"
			case "del", "strike":
				n = cloneAs(n, "s")
				tag = "s"
			default:
				n = cloneAs(n, "span")
				tag = "span"
			}
		}
		if !allowedSanitizeTags[tag] {
			// Unwrap unknown elements but preserve their safe child content.
			for c := n.FirstChild; c != nil; c = c.NextSibling {
				writeSanitizedNode(out, c)
			}
			return
		}
		if tag == "img" {
			ok := false
			for _, a := range n.Attr {
				if strings.EqualFold(a.Key, "data-pic") && SafePictureID(a.Val) {
					ok = true
					break
				}
			}
			if !ok {
				return
			}
		}
		attrs := filterSanitizedAttrs(tag, n.Attr)
		out.WriteByte('<')
		out.WriteString(tag)
		for _, a := range attrs {
			out.WriteByte(' ')
			out.WriteString(a.Key)
			out.WriteString(`="`)
			out.WriteString(html.EscapeString(a.Val))
			out.WriteByte('"')
		}
		if tag == "br" || tag == "hr" || tag == "img" {
			out.WriteString(" />")
			return
		}
		out.WriteByte('>')
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			writeSanitizedNode(out, c)
		}
		out.WriteString("</")
		out.WriteString(tag)
		out.WriteByte('>')
	case html.DocumentNode:
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			writeSanitizedNode(out, c)
		}
	}
}

func isAlignableTag(tag string) bool {
	switch tag {
	case "h1", "h2", "h3", "h4", "h5", "h6", "p", "div", "td", "th", "li", "blockquote":
		return true
	}
	return false
}

func isPageBreakTag(tag string) bool {
	switch tag {
	case "hr", "div", "p", "h1", "h2", "h3", "h4", "h5", "h6":
		return true
	}
	return false
}

func extractSafeTextAlign(styleVal string) string {
	for _, decl := range strings.Split(styleVal, ";") {
		parts := strings.SplitN(decl, ":", 2)
		if len(parts) != 2 {
			continue
		}
		prop := strings.ToLower(strings.TrimSpace(parts[0]))
		val := strings.ToLower(strings.TrimSpace(parts[1]))
		if prop == "text-align" {
			switch val {
			case "left", "center", "right", "justify":
				return val
			}
		}
	}
	return ""
}

func normalizeSafeAlign(val string) string {
	switch strings.ToLower(strings.TrimSpace(val)) {
	case "left", "center", "right", "justify":
		return strings.ToLower(strings.TrimSpace(val))
	}
	return ""
}

func filterSanitizedAttrs(tag string, attrs []html.Attribute) []html.Attribute {
	var kept []html.Attribute
	hasHref := false
	merged := safeStyle{}
	imgWidth := 0
	for _, a := range attrs {
		key := strings.ToLower(strings.TrimSpace(a.Key))
		if strings.HasPrefix(key, "on") || key == "src" || key == "srcset" || key == "background" {
			continue
		}
		if tag == "img" {
			switch key {
			case "data-pic":
				if SafePictureID(a.Val) {
					kept = append(kept, html.Attribute{Key: "data-pic", Val: strings.TrimSpace(a.Val)})
				}
			case "alt":
				alt := strings.TrimSpace(a.Val)
				if len(alt) > 120 {
					alt = alt[:120]
				}
				kept = append(kept, html.Attribute{Key: "alt", Val: alt})
			case "width":
				if w := parsePicWidth(a.Val); w >= 10 && w <= 100 {
					imgWidth = w
					kept = append(kept, html.Attribute{Key: "width", Val: strconv.Itoa(w)})
				}
			case "data-align", "align":
				if al := normalizePicAlign(a.Val); al != "" {
					kept = append(kept, html.Attribute{Key: "data-align", Val: al})
				}
			case "style":
				if w := widthFromStyle(a.Val); w >= 10 && w <= 100 {
					imgWidth = w
				}
				if al := alignFromStyle(a.Val); al != "" {
					kept = append(kept, html.Attribute{Key: "data-align", Val: al})
				}
			}
			continue
		}
		if key == "style" {
			st := parseSafeStyle(a.Val, isAlignableTag(tag))
			if st.Align != "" {
				merged.Align = st.Align
			}
			if st.Font != "" {
				merged.Font = st.Font
			}
			if st.Size != "" {
				merged.Size = st.Size
			}
			if st.Color != "" {
				merged.Color = st.Color
			}
			if st.BgColor != "" {
				merged.BgColor = st.BgColor
			}
			if st.LineHeight != "" {
				merged.LineHeight = st.LineHeight
			}
			if st.PageBreak != "" && isPageBreakTag(tag) {
				merged.PageBreak = st.PageBreak
			}
			if st.IndentPx > 0 {
				merged.IndentPx = st.IndentPx
			}
			continue
		}
		if key == "color" && (tag == "font" || tag == "span") {
			if c := SafeColor(a.Val); c != "" {
				merged.Color = c
			}
			continue
		}
		if (key == "face" || key == "font-family") && (tag == "font" || tag == "span") {
			if f := SafeFontFamily(a.Val); f != "" {
				merged.Font = f
			}
			continue
		}
		if key == "align" {
			if isAlignableTag(tag) {
				if al := normalizeSafeAlign(a.Val); al != "" {
					kept = append(kept, html.Attribute{Key: "align", Val: al})
				}
			}
			continue
		}
		switch tag {
		case "a":
			if key == "href" {
				if safeHref := sanitizeHref(a.Val); safeHref != "" {
					kept = append(kept, html.Attribute{Key: "href", Val: safeHref})
					hasHref = true
				}
			}
		case "td", "th":
			if key == "colspan" || key == "rowspan" {
				if v, err := strconv.Atoi(strings.TrimSpace(a.Val)); err == nil && v >= 1 && v <= 20 {
					kept = append(kept, html.Attribute{Key: key, Val: strconv.Itoa(v)})
				}
			}
		case "span":
			if (key == "data-field" || key == "data-field-id") && safeFieldIDRe.MatchString(strings.TrimSpace(a.Val)) {
				kept = append(kept, html.Attribute{Key: key, Val: strings.TrimSpace(a.Val)})
			}
			if key == "data-placed" && (strings.TrimSpace(a.Val) == "1" || strings.EqualFold(strings.TrimSpace(a.Val), "true")) {
				kept = append(kept, html.Attribute{Key: "data-placed", Val: "1"})
			}
			if key == "data-dx" || key == "data-dy" {
				kept = append(kept, html.Attribute{Key: key, Val: strconv.FormatFloat(parsePlaceNumber(a.Val), 'f', 2, 64)})
			}
		}
	}
	if tag == "img" && imgWidth >= 10 && imgWidth <= 100 {
		kept = append(kept, html.Attribute{Key: "style", Val: "width: " + strconv.Itoa(imgWidth) + "%"})
	}
	if css := merged.css(); css != "" {
		kept = append(kept, html.Attribute{Key: "style", Val: css})
	}
	if tag == "a" && hasHref {
		kept = append(kept,
			html.Attribute{Key: "rel", Val: "noopener noreferrer"},
			html.Attribute{Key: "target", Val: "_blank"},
		)
	}
	return kept
}

func cloneAs(n *html.Node, tag string) *html.Node {
	out := &html.Node{Type: html.ElementNode, Data: tag, Attr: append([]html.Attribute{}, n.Attr...)}
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		out.AppendChild(cloneNode(c))
	}
	return out
}

func cloneNode(n *html.Node) *html.Node {
	cp := &html.Node{Type: n.Type, DataAtom: n.DataAtom, Data: n.Data, Attr: append([]html.Attribute{}, n.Attr...)}
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		cp.AppendChild(cloneNode(c))
	}
	return cp
}

func sanitizeHref(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	u, err := url.Parse(s)
	if err != nil {
		return ""
	}
	scheme := strings.ToLower(u.Scheme)
	if scheme == "http" || scheme == "https" || scheme == "mailto" {
		return u.String()
	}
	return ""
}
