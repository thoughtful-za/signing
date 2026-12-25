package pdf

import (
	"strings"
	"testing"
)

func layoutTexts(l *PreviewLayout) []LayoutItem {
	var out []LayoutItem
	for _, p := range l.Pages {
		for _, it := range p.Items {
			if it.Kind == "text" {
				out = append(out, it)
			}
		}
	}
	return out
}

func TestPreviewLayoutMarksParagraphsInsideCells(t *testing.T) {
	body := "<table><tbody>" +
		"<tr><td><p><b>Short</b></p></td><td><p>First short paragraph.</p><p>Second short paragraph.</p></td></tr>" +
		"<tr><td><p><b>Long</b></p></td><td><p>First paragraph in the cell that is long enough to wrap onto a second line inside the cell.</p><p>Second paragraph in the same cell.</p></td></tr>" +
		"<tr><td><p><b>Divs</b></p></td><td><div>First div line</div><div>Second div line</div></td></tr>" +
		"<tr><td><p><b>Breaks</b></p></td><td><p>MADE UP HOLDINGS (PTY) LTD<br />Registration number 2000/000000/07<br />Owner of the Made Up Brand</p></td></tr>" +
		"<tr><td><p><b>Wrapped</b></p></td><td><p>The parties agree that the services described in this agreement will be delivered with reasonable care and skill, and that each party will keep the other informed of anything that could delay the work.</p></td></tr>" +
		"</tbody></table>"
	in := RenderInput{Title: "Cell paragraphs (test)", BodyHTML: body}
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
	// The preview layout is read from the same PDF the template preview makes.
	again, err := RenderA4(in)
	if err != nil {
		t.Fatal(err)
	}
	if len(plainLayout.Pages) != len(l.Pages) {
		t.Fatalf("page count changed")
	}
	_ = again
	// Pieces may be split where two paragraphs meet, but every line starts at
	// the same place and reads the same.
	join := func(items []LayoutItem) []string {
		var out []string
		var ys []float64
		for _, it := range items {
			if it.Kind != "text" {
				continue
			}
			if len(out) > 0 && absf(ys[len(ys)-1]-it.Y) < 0.5 {
				out[len(out)-1] += it.Text
				continue
			}
			out = append(out, it.Text)
			ys = append(ys, it.Y)
		}
		return out
	}
	for pi := range l.Pages {
		a, b := join(plainLayout.Pages[pi].Items), join(l.Pages[pi].Items)
		if strings.Join(a, "\n") != strings.Join(b, "\n") {
			t.Fatalf("page %d text differs:\n%q\n%q", pi+1, a, b)
		}
	}
	find := func(text string) *LayoutItem {
		for _, it := range layoutTexts(l) {
			if it.Text == text {
				c := it
				return &c
			}
		}
		return nil
	}
	// Two short paragraphs in one cell are now drawn on separate lines of the PDF.
	if a, b := find("First short paragraph."), find("Second short paragraph."); a == nil || b == nil {
		t.Errorf("missing short paragraphs")
	} else if absf(a.Y-b.Y) < 0.5 {
		t.Errorf("short paragraphs in one cell are still on one line")
	} else if !a.Brk {
		t.Errorf("first short paragraph should end at a real break")
	}
	if it := find("Second short paragraph."); it != nil && (it.ParaAfter || len(it.ParaAt) > 0) {
		t.Errorf("second short paragraph should not carry a paragraph mark: %+v", it)
	}
	// A first paragraph that fills the line: the line ends at the paragraph end.
	if it := find("First paragraph in the cell that is long enough to wrap onto a second line inside the cell."); it == nil {
		t.Errorf("missing long first paragraph")
	} else if !it.Brk {
		t.Errorf("long first paragraph in a cell is not marked as ending at a real break")
	}
	if a, b := find("First div line"), find("Second div line"); a == nil || b == nil || absf(a.Y-b.Y) < 0.5 || !a.Brk {
		t.Errorf("divs in one cell not on separate lines: %+v %+v", a, b)
	}
	for _, it := range layoutTexts(l) {
		if it.ParaAfter || len(it.ParaAt) > 0 {
			t.Errorf("%q still carries a paragraph mark, which the phone preview would turn into an extra break", it.Text)
		}
	}
	// Hard breaks inside a cell still end their lines.
	for _, s := range []string{"MADE UP HOLDINGS (PTY) LTD", "Registration number 2000/000000/07", "Owner of the Made Up Brand"} {
		if it := find(s); it == nil || !it.Brk {
			t.Errorf("%q lost its hard break", s)
		}
	}
	// A paragraph that only wrapped is still joined.
	wrapped := 0
	for _, it := range layoutTexts(l) {
		if strings.HasPrefix(it.Text, "The parties agree") || strings.HasPrefix(it.Text, "reasonable care") {
			if !strings.HasSuffix(strings.TrimSpace(it.Text), "work.") {
				wrapped++
				if it.Brk || it.ParaAfter || len(it.ParaAt) > 0 {
					t.Errorf("wrapped line %q marked as a break", it.Text)
				}
			}
		}
	}
	if wrapped == 0 {
		t.Errorf("no wrapped line found")
	}
}

func TestPreviewLayoutRecordsTextWidths(t *testing.T) {
	body := "<p>After one blank line, <b>bold words</b> then <i>italic words</i> and normal words.</p>" +
		"<table><tbody><tr><td><p>Colours</p></td><td><p>■■ <b>Example Amber </b>#C37D45<i> warm glow</i></p></td></tr></tbody></table>"
	l, err := RenderTemplatePreviewLayout(RenderInput{Title: "Widths (test)", BodyHTML: body})
	if err != nil {
		t.Fatal(err)
	}
	checked := 0
	for _, p := range l.Pages {
		texts := []LayoutItem{}
		for _, it := range p.Items {
			if it.Kind == "text" {
				texts = append(texts, it)
				if it.Text != "" && it.W <= 0 {
					t.Errorf("text %q has no width", it.Text)
				}
			}
		}
		for k := 0; k+1 < len(texts); k++ {
			a, b := texts[k], texts[k+1]
			if absf(a.Y-b.Y) < 0.5 && b.X > a.X && b.X-a.X < a.W+3 {
				checked++
				if d := (b.X - a.X) - a.W; d > 0.05 || d < -0.05 {
					t.Errorf("%q width %.2f, next piece starts %.2f later", a.Text, a.W, b.X-a.X)
				}
			}
		}
	}
	if checked < 3 {
		t.Errorf("too few neighbouring pieces checked: %d", checked)
	}
}
