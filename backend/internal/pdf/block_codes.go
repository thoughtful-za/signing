package pdf

import (
	"fmt"
	"strings"

	"github.com/thoughtful-za/signing/internal/store"
	"golang.org/x/net/html"
)

// BlockCodeUse is one block code found in a template: a {{id}} or [[id]] text
// code, or a data-field / data-field-id marker.
type BlockCodeUse struct {
	ID string
	// Text is the code as written, for example "{{emp_name}}".
	Text string
	// Marker is true for a data-field / data-field-id element.
	Marker bool
	Attr   string
}

// BlockCodesInHTML lists every block code in an HTML fragment that the PDF
// renderer recognises, in order, walking the HTML the same way the renderer
// does: script and style content is skipped, and the inside of a data-field
// element is still read, because the renderer reads it when the marker's
// block is unknown.
func BlockCodesInHTML(raw string) []BlockCodeUse {
	if strings.TrimSpace(raw) == "" {
		return nil
	}
	nodes, err := parseHTMLFragment(raw)
	if err != nil {
		return nil
	}
	var out []BlockCodeUse
	var walk func(*html.Node)
	walk = func(n *html.Node) {
		if n.Type == html.TextNode {
			for _, m := range placeholderRe.FindAllStringSubmatch(n.Data, -1) {
				id := m[1]
				if id == "" {
					id = m[2]
				}
				out = append(out, BlockCodeUse{ID: id, Text: m[0]})
			}
			return
		}
		if n.Type == html.ElementNode {
			tag := strings.ToLower(n.Data)
			if tag == "script" || tag == "style" {
				return
			}
			for _, a := range n.Attr {
				k := strings.ToLower(a.Key)
				if k == "data-field" || k == "data-field-id" {
					fid := strings.TrimSpace(a.Val)
					out = append(out, BlockCodeUse{ID: fid, Text: k + "=\"" + fid + "\"", Marker: true, Attr: k})
				}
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

// MissingBlockCode is a block code in one part of a template that has no
// matching block.
type MissingBlockCode struct {
	Part string // "header", "body" or "footer"
	BlockCodeUse
}

func fieldIDSet(fields []store.Field) map[string]bool {
	m := map[string]bool{}
	for _, f := range fields {
		m[f.ID] = true
	}
	return m
}

func missingIn(part, raw string, known map[string]bool) []MissingBlockCode {
	var out []MissingBlockCode
	seen := map[string]bool{}
	for _, u := range BlockCodesInHTML(raw) {
		if known[u.ID] || seen[u.Text] {
			continue
		}
		seen[u.Text] = true
		out = append(out, MissingBlockCode{Part: part, BlockCodeUse: u})
	}
	return out
}

// TemplateMissingBlockCodes lists the block codes in a template's header,
// body and footer that have no block with that name in the template itself.
// It is used for the warning shown when a template is saved.
func TemplateMissingBlockCodes(headerHTML, bodyHTML, footerHTML string, fields []store.Field) []MissingBlockCode {
	own := fieldIDSet(fields)
	var out []MissingBlockCode
	out = append(out, missingIn("header", headerHTML, own)...)
	out = append(out, missingIn("body", bodyHTML, own)...)
	out = append(out, missingIn("footer", footerHTML, own)...)
	return out
}

// TemplateBlockCodeWarnings turns missing codes into plain warning sentences.
func TemplateBlockCodeWarnings(name string, missing []MissingBlockCode) []string {
	if len(missing) == 0 {
		return nil
	}
	parts := map[string][]string{}
	var order []string
	for _, m := range missing {
		if _, ok := parts[m.Part]; !ok {
			order = append(order, m.Part)
		}
		dup := false
		for _, t := range parts[m.Part] {
			if t == m.Text {
				dup = true
			}
		}
		if !dup {
			parts[m.Part] = append(parts[m.Part], m.Text)
		}
	}
	var out []string
	for _, p := range order {
		codes := parts[p]
		where := map[string]string{"header": "header", "body": "text", "footer": "footer"}[p]
		noun, verb, fix := "block", "has", "Add the block or remove the code."
		if len(codes) > 1 {
			noun, verb, fix = "blocks", "have", "Add the blocks or remove the codes."
		}
		extra := ""
		if p != "body" {
			extra = " A code in the header or footer can also use a block from another agreement in the same package."
		}
		out = append(out, fmt.Sprintf("The %s of this template uses %s, but the template %s no %s with that name. %s%s",
			where, joinCodes(codes), verb, noun, fix, extra))
	}
	return out
}

func joinCodes(codes []string) string {
	switch len(codes) {
	case 0:
		return ""
	case 1:
		return codes[0]
	}
	return strings.Join(codes[:len(codes)-1], ", ") + " and " + codes[len(codes)-1]
}

// PackageCodeDocument is one agreement of a package, for the send check.
type PackageCodeDocument struct {
	Name       string
	HeaderHTML string
	BodyHTML   string
	FooterHTML string
	Fields     []store.Field
}

// CheckPackageBlockCodes refuses a package when an agreement has a block code
// that would print as a raw code. A body code must match a block in the same
// agreement. A header or footer code may also match a block in another
// agreement of the package, or a stored value with that name, because the
// header and footer lookup covers the whole package.
func CheckPackageBlockCodes(docs []PackageCodeDocument, values map[string]store.FieldValue, packageLookup bool) error {
	pkg := map[string]bool{}
	textAnywhere := map[string]bool{}
	for _, d := range docs {
		for _, f := range d.Fields {
			pkg[f.ID] = true
			if f.Type != store.FieldSignature && f.Type != store.FieldInitials {
				textAnywhere[f.ID] = true
			}
		}
	}
	for k := range values {
		pkg[k] = true
	}
	var msgs []string
	for _, d := range docs {
		own := fieldIDSet(d.Fields)
		name := strings.TrimSpace(d.Name)
		if name == "" {
			name = "This agreement"
		}
		bodyKnown := map[string]bool{}
		for k := range own {
			bodyKnown[k] = true
		}
		if packageLookup {
			for k := range textAnywhere {
				bodyKnown[k] = true
			}
		}
		var body []string
		for _, m := range missingIn("body", d.BodyHTML, bodyKnown) {
			body = append(body, m.Text)
		}
		hfKnown := pkg
		if !packageLookup {
			// Without package-wide lookup, a header or footer code only resolves
			// from this agreement's own blocks or a stored value with that name.
			hfKnown = map[string]bool{}
			for k := range own {
				hfKnown[k] = true
			}
			for k := range values {
				hfKnown[k] = true
			}
		}
		var hf []string
		seen := map[string]bool{}
		for _, part := range []struct{ name, raw string }{{"header", d.HeaderHTML}, {"footer", d.FooterHTML}} {
			for _, m := range missingIn(part.name, part.raw, hfKnown) {
				if !seen[m.Text] {
					seen[m.Text] = true
					hf = append(hf, m.Text)
				}
			}
		}
		if len(body) > 0 {
			msgs = append(msgs, missingSentence(name, body, false))
		}
		if len(hf) > 0 {
			msgs = append(msgs, missingSentence(name, hf, true))
		}
	}
	if len(msgs) == 0 {
		return nil
	}
	return fmt.Errorf("%s", strings.Join(msgs, " "))
}

func missingSentence(name string, codes []string, headerFooter bool) string {
	noun, fix := "block", "Add the block or remove the code."
	verb := "has"
	if len(codes) > 1 {
		noun, fix, verb = "blocks", "Add the blocks or remove the codes.", "have"
	}
	if headerFooter {
		return fmt.Sprintf("%s uses %s in its header or footer, but neither it nor any other agreement in this package %s %s%s with that name. %s",
			name, joinCodes(codes), verb, article(noun), noun, fix)
	}
	return fmt.Sprintf("%s uses %s, but it %s no %s with that name. %s", name, joinCodes(codes), verb, noun, fix)
}

func article(noun string) string {
	if noun == "block" {
		return "a "
	}
	return ""
}
