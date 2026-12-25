package pdf

import (
	"regexp"
	"strings"
	"testing"

	"github.com/thoughtful-za/signing/internal/store"
)

func TestPreviewLayoutMatchesPDFPages(t *testing.T) {
	var body strings.Builder
	for i := 1; i <= 40; i++ {
		body.WriteString("<h2>Clause</h2><p>The parties agree that the services will be delivered with reasonable care and skill, and that each party will keep the other informed of anything that could delay the work (see note).</p>")
	}
	body.WriteString("<p>Signed by {{name}}</p><p>{{sig}}</p>")
	in := RenderInput{
		Title:      "Layout (test)",
		HeaderHTML: "<p>Made Up Co</p>",
		BodyHTML:   body.String(),
		FooterHTML: "Page X of Y",
		Fields: []store.Field{
			{ID: "name", Type: "fullname", Label: "Full name", Party: "client"},
			{ID: "sig", Type: "signature", Label: "Signature", Party: "client"},
		},
	}
	before, err := RenderA4(in)
	if err != nil {
		t.Fatal(err)
	}
	l, err := RenderTemplatePreviewLayout(in)
	if err != nil {
		t.Fatal(err)
	}
	after, err := RenderA4(in)
	if err != nil {
		t.Fatal(err)
	}
	strip := func(b []byte) string {
		return regexp.MustCompile(`/CreationDate \(D:[^)]*\)`).ReplaceAllString(string(b), "")
	}
	if strip(before) != strip(after) {
		t.Fatal("rendering the preview layout changed the PDF output")
	}
	if len(l.Pages) < 5 {
		t.Fatalf("expected at least 5 pages, got %d", len(l.Pages))
	}
	for i, p := range l.Pages {
		var texts []string
		bold := false
		for _, it := range p.Items {
			if it.Kind == "text" {
				texts = append(texts, it.Text)
				if it.Font == "sans-bold" {
					bold = true
				}
			}
		}
		all := strings.Join(texts, " | ")
		if !strings.Contains(all, "Made Up Co") {
			t.Errorf("page %d has no header: %s", i+1, all)
		}
		if !bold {
			t.Errorf("page %d: bold font not detected", i+1)
		}
		if !strings.Contains(all, "Page ") {
			t.Errorf("page %d has no page number footer: %s", i+1, all)
		}
	}
	if !strings.Contains(l.Pages[0].Items[2].Text+strings.Join(func() []string {
		var o []string
		for _, it := range l.Pages[0].Items {
			o = append(o, it.Text)
		}
		return o
	}(), " "), "Layout (test)") {
		t.Errorf("title missing or parentheses decoded wrongly")
	}
}
