package pdf

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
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
		// The PDF writer can store the embedded fonts in a different order from
		// one render to the next, which changes bytes but not the pages. Check
		// that every page looks the same instead.
		if !samePages(t, before, after) {
			t.Fatal("rendering the preview layout changed the PDF output")
		}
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

// TestPreviewLayoutMarksRealLineBreaks checks that the preview layout says
// which lines end at a real break from the template (a <br>, or the end of a
// paragraph, list item or cell) and which lines only wrapped because the
// column was full, and that recording this does not change the PDF.
func TestPreviewLayoutMarksRealLineBreaks(t *testing.T) {
	body := "<p>First line of a paragraph<br />Second line after a hard break</p>" +
		"<p>The parties agree that the services described in this agreement will be delivered with reasonable care and skill, and that each party will keep the other informed of anything that could delay the work.</p>" +
		"<table><tbody><tr><td><p><b>Party A</b></p></td><td><p>MADE UP HOLDINGS (PTY) LTD<br />Registration number 2000/000000/07<br />Owner of the Made Up Brand</p></td></tr>" +
		"<tr><td><p><b>Colours</b></p></td><td><p>■■ <b>Example Amber </b>#C37D45<i> warm glow</i></p></td></tr>" +
		"<tr><td><p><b>Long</b></p></td><td><p>The parties agree that the services described in this agreement will be delivered with reasonable care and skill, and that each party will keep the other informed of anything that could delay the work.</p></td></tr></tbody></table>" +
		"<ul><li>First duty is long enough to wrap onto a second line when it is drawn on the page, so check it joins.</li><li>Second duty<br />with a hard break</li></ul>" +
		"<p>Made Up Person<br />12 Example Street<br />Durban, 4001</p>"
	in := RenderInput{Title: "Breaks (test)", HeaderHTML: "<p>Made Up Co</p>", BodyHTML: body, FooterHTML: "Page X of Y"}
	plain, err := RenderA4(in)
	if err != nil {
		t.Fatal(err)
	}
	l, err := RenderTemplatePreviewLayout(in)
	if err != nil {
		t.Fatal(err)
	}
	plainLayout, err := ExtractLayout(plain)
	if err != nil {
		t.Fatal(err)
	}
	// Same pieces and positions as the plain PDF layout.
	if len(plainLayout.Pages) != len(l.Pages) {
		t.Fatalf("page count changed: %d vs %d", len(plainLayout.Pages), len(l.Pages))
	}
	for pi := range l.Pages {
		a, b := plainLayout.Pages[pi].Items, l.Pages[pi].Items
		if len(a) != len(b) {
			t.Fatalf("page %d item count changed", pi+1)
		}
		for k := range a {
			if a[k].Kind != b[k].Kind || a[k].Text != b[k].Text || a[k].X != b[k].X || a[k].Y != b[k].Y {
				t.Fatalf("page %d item %d differs", pi+1, k)
			}
		}
	}
	brk := map[string]bool{}
	seen := map[string]bool{}
	for _, p := range l.Pages {
		for _, it := range p.Items {
			if it.Kind == "text" {
				key := strings.TrimSpace(it.Text)
				if !seen[key] {
					brk[key] = it.Brk
					seen[key] = true
				}
			}
		}
	}
	want := map[string]bool{
		"First line of a paragraph":          true,
		"Second line after a hard break":     true,
		"MADE UP HOLDINGS (PTY) LTD":         true,
		"Registration number 2000/000000/07": true,
		"Owner of the Made Up Brand":         true,
		"Second duty":                        true,
		"with a hard break":                  true,
		"Made Up Person":                     true,
		"12 Example Street":                  true,
		"Durban, 4001":                       true,
	}
	for k, v := range want {
		if !seen[k] {
			t.Errorf("missing text %q", k)
		} else if brk[k] != v {
			t.Errorf("%q: real break = %v, want %v", k, brk[k], v)
		}
	}
	// Lines that only wrapped must not be marked as real breaks.
	wrapped := 0
	for _, p := range l.Pages {
		items := p.Items
		for k, it := range items {
			if it.Kind != "text" {
				continue
			}
			_ = k
		}
	}
	for _, p := range l.Pages {
		var texts []LayoutItem
		for _, it := range p.Items {
			if it.Kind == "text" {
				texts = append(texts, it)
			}
		}
		for k := 0; k+1 < len(texts); k++ {
			cur := strings.TrimSpace(texts[k].Text)
			if strings.HasPrefix(cur, "The parties agree") || strings.HasPrefix(cur, "First duty") {
				// find whether a later line continues it: if this piece does not end the paragraph
				if !strings.HasSuffix(cur, "work.") && !strings.HasSuffix(cur, "joins.") {
					wrapped++
					if texts[k].Brk {
						t.Errorf("wrapped line %q marked as a real break", cur)
					}
				}
			}
		}
	}
	if wrapped == 0 {
		t.Errorf("test template did not produce wrapped lines")
	}
	// Spaces between styled pieces stay in the text.
	found := false
	for _, p := range l.Pages {
		for _, it := range p.Items {
			if it.Kind == "text" && it.Text == " warm glow" {
				found = true
			}
		}
	}
	if !found {
		t.Errorf("space before italic text was lost")
	}
}

// samePages renders both PDFs to images and reports whether every page is identical.
func samePages(t *testing.T, a, b []byte) bool {
	if _, err := exec.LookPath("pdftoppm"); err != nil {
		t.Log("pdftoppm not available; comparing page layouts instead")
		la, err1 := ExtractLayout(a)
		lb, err2 := ExtractLayout(b)
		if err1 != nil || err2 != nil {
			return false
		}
		ja, _ := json.Marshal(la)
		jb, _ := json.Marshal(lb)
		return string(ja) == string(jb)
	}
	dir := t.TempDir()
	pa, pb := filepath.Join(dir, "a.pdf"), filepath.Join(dir, "b.pdf")
	if os.WriteFile(pa, a, 0644) != nil || os.WriteFile(pb, b, 0644) != nil {
		return false
	}
	if exec.Command("pdftoppm", "-r", "50", "-png", pa, filepath.Join(dir, "a")).Run() != nil ||
		exec.Command("pdftoppm", "-r", "50", "-png", pb, filepath.Join(dir, "b")).Run() != nil {
		return false
	}
	fa, _ := filepath.Glob(filepath.Join(dir, "a-*.png"))
	fb, _ := filepath.Glob(filepath.Join(dir, "b-*.png"))
	if len(fa) == 0 || len(fa) != len(fb) {
		return false
	}
	for i := range fa {
		x, _ := os.ReadFile(fa[i])
		y, _ := os.ReadFile(fb[i])
		if string(x) != string(y) {
			return false
		}
	}
	return true
}
