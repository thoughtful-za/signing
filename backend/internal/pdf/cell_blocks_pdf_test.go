package pdf

import (
	"bytes"
	"os/exec"
	"strings"
	"testing"

	"github.com/thoughtful-za/signing/internal/store"
)

func corpusFields() []store.Field {
	return []store.Field{
		{ID: "client_name", Type: "text", Label: "Client name"},
		{ID: "client_sig", Type: store.FieldSignature, Label: "Client signature"},
	}
}

func pdfTextLayout(t *testing.T, data []byte) string {
	t.Helper()
	cmd := exec.Command("pdftotext", "-layout", "-", "-")
	cmd.Stdin = bytes.NewReader(data)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("pdftotext: %v (%s)", err, string(out))
	}
	return string(out)
}

// lineOf returns the text line that contains s, trimmed.
func lineOf(t *testing.T, text, s string) string {
	t.Helper()
	for _, ln := range strings.Split(text, "\n") {
		if strings.Contains(ln, s) {
			return strings.TrimSpace(ln)
		}
	}
	return ""
}

func renderCellDoc(t *testing.T, body string, newLayout bool) []byte {
	t.Helper()
	b, _, err := RenderPackage(PackageRenderInput{
		Title: "Cell blocks", BusinessName: "Example Co",
		Documents:            []DocumentInput{{Title: "Cell blocks", BodyHTML: body, Fields: corpusFields()}},
		CellBlocksOnNewLines: newLayout,
	})
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestCellBlocksStartOnOwnLinesInPDF(t *testing.T) {
	cases := []struct {
		name  string
		body  string
		parts []string // each must be on its own line in the new layout
	}{
		{"paragraphs", `<table><tr><td><p>Alpha paragraph</p><p>Beta paragraph</p></td></tr></table>`, []string{"Alpha paragraph", "Beta paragraph"}},
		{"divs", `<table><tr><td><div>Alpha div</div><div>Beta div</div></td></tr></table>`, []string{"Alpha div", "Beta div"}},
		{"list items", `<table><tr><td><ul><li>Alpha item</li><li>Beta item</li></ul></td></tr></table>`, []string{"Alpha item", "Beta item"}},
		{"ordered list items", `<table><tr><td><ol><li>Alpha step</li><li>Beta step</li></ol></td></tr></table>`, []string{"Alpha step", "Beta step"}},
		{"heading then paragraph", `<table><tr><td><h3>Alpha heading</h3><p>Beta under heading</p></td></tr></table>`, []string{"Alpha heading", "Beta under heading"}},
		{"bare text before and after", `<table><tr><td>Alpha intro<p>Beta middle</p>Gamma outro</td></tr></table>`, []string{"Alpha intro", "Beta middle", "Gamma outro"}},
		{"inline element before block", `<table><tr><td><b>Alpha bold</b><p>Beta paragraph</p></td></tr></table>`, []string{"Alpha bold", "Beta paragraph"}},
		{"nested divs", `<table><tr><td><div><p>Alpha nested</p></div><div><p>Beta nested</p></div></td></tr></table>`, []string{"Alpha nested", "Beta nested"}},
		{"header cell", `<table><tr><th><p>Alpha head</p><p>Beta head</p></th></tr></table>`, []string{"Alpha head", "Beta head"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			newText := pdfTextLayout(t, renderCellDoc(t, c.body, true))
			for _, p := range c.parts {
				ln := lineOf(t, newText, p)
				if ln == "" {
					// Header cells are drawn in capitals? fall back to case-insensitive search.
					for _, l := range strings.Split(newText, "\n") {
						if strings.Contains(strings.ToLower(l), strings.ToLower(p)) {
							ln = strings.TrimSpace(l)
						}
					}
				}
				if ln == "" {
					t.Fatalf("%q not found in:\n%s", p, newText)
				}
				for _, q := range c.parts {
					if q != p && strings.Contains(strings.ToLower(ln), strings.ToLower(q)) {
						t.Errorf("%q and %q share a line: %q", p, q, ln)
					}
				}
			}
			// The earlier layout keeps them run together, as packages sent before did.
			oldText := pdfTextLayout(t, renderCellDoc(t, c.body, false))
			joined := false
			for _, l := range strings.Split(oldText, "\n") {
				ll := strings.ToLower(l)
				if strings.Contains(ll, strings.ToLower(c.parts[0])) && strings.Contains(ll, strings.ToLower(c.parts[1])) {
					joined = true
				}
			}
			if !joined {
				t.Errorf("earlier layout should still draw the blocks run together:\n%s", oldText)
			}
		})
	}
}

func TestCellBlocksKeepBreaksAndSingleBlocks(t *testing.T) {
	// Hard <br> breaks still break, and a <br> at the end of a block does not add a blank line.
	body := `<table><tr><td>Bare one<br />Bare two</td><td><p>Para one<br></p><p>Para two</p></td></tr>` +
		`<tr><td><p>Only one paragraph</p></td><td>Plain <b>bold</b> text</td></tr></table>`
	oldT := pdfTextLayout(t, renderCellDoc(t, body, false))
	newT := pdfTextLayout(t, renderCellDoc(t, body, true))
	if strings.Join(strings.Fields(oldT), " ") != strings.Join(strings.Fields(newT), " ") {
		t.Errorf("text changed:\n%s\n%s", oldT, newT)
	}
	lines := []string{}
	for _, l := range strings.Split(newT, "\n") {
		if strings.TrimSpace(l) != "" {
			lines = append(lines, strings.TrimSpace(l))
		}
	}
	for i, l := range lines {
		if strings.Contains(l, "Para one") {
			if i+1 >= len(lines) || !strings.Contains(lines[i+1], "Para two") {
				t.Errorf("expected Para two directly after Para one, got %q", lines[i+1:])
			}
		}
		if strings.Contains(l, "Bare one") && strings.Contains(l, "Bare two") {
			t.Errorf("hard break lost: %q", l)
		}
	}
}

func TestCellBlocksEmptyParagraphsDoNotAddBlankLines(t *testing.T) {
	body := `<table><tr><td><p>Alpha</p><p></p><p>Beta</p><p>&nbsp;</p><p>Gamma</p></td></tr></table>`
	newT := pdfTextLayout(t, renderCellDoc(t, body, true))
	var lines []string
	for _, l := range strings.Split(newT, "\n") {
		lines = append(lines, strings.TrimSpace(l))
	}
	for i, l := range lines {
		if l == "Alpha" {
			if lines[i+1] != "Beta" || lines[i+2] != "Gamma" {
				t.Errorf("unexpected lines after Alpha: %q", lines[i+1:i+4])
			}
		}
	}
}

func TestCellBlocksPreviewMatchesPDFLines(t *testing.T) {
	body := `<table><tr><td><p>Alpha paragraph</p><p>Beta paragraph</p></td></tr><tr><td><div>Alpha div</div><div>Beta div</div></td></tr></table>`
	in := RenderInput{Title: "Preview cells", BodyHTML: body}
	p, err := RenderA4(in)
	if err != nil {
		t.Fatal(err)
	}
	l, err := RenderTemplatePreviewLayout(in)
	if err != nil {
		t.Fatal(err)
	}
	pl, err := ExtractLayout(p)
	if err != nil {
		t.Fatal(err)
	}
	if len(pl.Pages) != len(l.Pages) {
		t.Fatalf("page count differs")
	}
	ys := map[string]float64{}
	for _, it := range layoutTexts(l) {
		ys[it.Text] = it.Y
		if len(it.ParaAt) > 0 || it.ParaAfter {
			t.Errorf("paragraph marker left on %q although the PDF now breaks the line", it.Text)
		}
	}
	if ys["Alpha paragraph"] == ys["Beta paragraph"] || ys["Alpha paragraph"] == 0 {
		t.Errorf("paragraphs not on separate lines in preview: %v", ys)
	}
	for _, it := range layoutTexts(l) {
		if (it.Text == "Alpha paragraph" || it.Text == "Alpha div") && !it.Brk {
			t.Errorf("%q should end at a real break", it.Text)
		}
	}
	for pi := range l.Pages {
		a, b := pl.Pages[pi].Items, l.Pages[pi].Items
		if len(a) != len(b) {
			t.Fatalf("page %d item count differs", pi+1)
		}
		for k := range a {
			if a[k].Text != b[k].Text || a[k].X != b[k].X || a[k].Y != b[k].Y {
				t.Errorf("page %d item %d differs between PDF and preview layout", pi+1, k)
			}
		}
	}
}

func TestCellBlocksRendererVersionChoice(t *testing.T) {
	if CellBlocksOnNewLinesFor(0) {
		t.Error("snapshots without a version must keep the earlier layout")
	}
	if !CellBlocksOnNewLinesFor(CellBlocksRendererVersion) {
		t.Error("current version must use the new layout")
	}
}
