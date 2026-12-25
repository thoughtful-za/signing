package pdf

import (
	"strings"
	"testing"

	"github.com/thoughtful-za/signing/internal/store"
)

// renderCellListDoc renders a package PDF with the layout of the given renderer version.
func renderCellListDoc(t *testing.T, body string, version int) []byte {
	t.Helper()
	b, _, err := RenderPackage(PackageRenderInput{
		Title: "Cell lists", BusinessName: "Example Co",
		Documents:            []DocumentInput{{Title: "Cell lists", BodyHTML: body, Fields: corpusFields()}},
		CellBlocksOnNewLines: CellBlocksOnNewLinesFor(version),
		CellListMarkers:      CellListMarkersFor(version),
	})
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func layoutLines(t *testing.T, data []byte) []string {
	t.Helper()
	var out []string
	for _, ln := range strings.Split(pdfTextLayout(t, data), "\n") {
		out = append(out, strings.Join(strings.Fields(ln), " "))
	}
	return out
}

func hasLine(lines []string, want string) bool {
	for _, ln := range lines {
		if ln == want || strings.HasSuffix(ln, " "+want) {
			return true
		}
	}
	return false
}

func TestCellListsRendererVersions(t *testing.T) {
	if CellListMarkersFor(0) || CellListMarkersFor(CellBlocksRendererVersion) {
		t.Error("only version 2 and later draw list markers in table cells")
	}
	if !CellListMarkersFor(CellListsRendererVersion) || CurrentRendererVersion != CellListsRendererVersion {
		t.Error("current version must draw list markers in table cells")
	}
	if CellBlocksOnNewLinesFor(0) || !CellBlocksOnNewLinesFor(1) || !CellBlocksOnNewLinesFor(2) {
		t.Error("cell blocks start on their own lines from version 1")
	}
}

const cellListBody = `<table><tr><td>Lists</td><td><ul><li>Alpha item</li><li>Beta item</li></ul><ol start="4" type="a"><li>Gamma step</li><li value="8">Delta step</li></ol></td></tr></table>`

func TestCellListsMarkersByRendererVersion(t *testing.T) {
	v0 := layoutLines(t, renderCellListDoc(t, cellListBody, 0))
	v1 := layoutLines(t, renderCellListDoc(t, cellListBody, 1))
	v2 := layoutLines(t, renderCellListDoc(t, cellListBody, 2))
	joined0 := strings.Join(v0, "\n")
	if !strings.Contains(joined0, "Alpha itemBeta item") {
		t.Errorf("version 0 should keep list items run together:\n%s", joined0)
	}
	if strings.Contains(joined0, "•") {
		t.Errorf("version 0 should not draw bullets in cells:\n%s", joined0)
	}
	if !hasLine(v1, "Alpha item") || !hasLine(v1, "Beta item") {
		t.Errorf("version 1 should put list items on their own lines:\n%s", strings.Join(v1, "\n"))
	}
	if strings.Contains(strings.Join(v1, "\n"), "•") {
		t.Errorf("version 1 should not draw bullets in cells:\n%s", strings.Join(v1, "\n"))
	}
	for _, want := range []string{"• Alpha item", "• Beta item", "1. Gamma step", "2. Delta step"} {
		if !hasLine(v2, want) {
			t.Errorf("version 2 should draw %q:\n%s", want, strings.Join(v2, "\n"))
		}
	}
}

func TestCellListsNestedAndOnlyNested(t *testing.T) {
	body := `<table><tr><td><ul><li>Parent item<ul><li>Nested bullet</li><li>Nested ordered<ol><li>Deep one</li></ol></li></ul></li><li><ul><li>Only nested</li></ul></li></ul></td></tr></table>`
	b := renderCellListDoc(t, body, 2)
	lines := layoutLines(t, b)
	for _, want := range []string{"• Parent item", "• Nested bullet", "1. Deep one", "• • Only nested"} {
		if !hasLine(lines, want) {
			t.Errorf("missing %q:\n%s", want, strings.Join(lines, "\n"))
		}
	}
	l, err := ExtractLayout(b)
	if err != nil {
		t.Fatal(err)
	}
	// The parent and nested bullets of "Only nested" must not be drawn on top of each other.
	items := layoutTexts(l)
	for i := range items {
		for j := i + 1; j < len(items); j++ {
			if items[i].Text == "•" && items[j].Text == "•" && items[i].X == items[j].X && items[i].Y == items[j].Y {
				t.Errorf("two bullets drawn at the same place (%.1f, %.1f)", items[i].X, items[i].Y)
			}
		}
	}
}

func TestCellListsHangingIndentMatchesOutsideLists(t *testing.T) {
	body := `<ul><li>Outside item that is long enough to wrap onto a second line and maybe a third line so the hanging indent is visible in the output text here.</li></ul>` +
		`<table><tr><td><ul><li>Inside item that is long enough to wrap onto a second line and maybe a third line so the hanging indent is visible in the output text here, and more words follow.</li></ul></td></tr></table>`
	l, err := RenderTemplatePreviewLayout(RenderInput{Title: "Indent", BodyHTML: body})
	if err != nil {
		t.Fatal(err)
	}
	type pos struct{ marker, text, cont float64 }
	get := func(word string) pos {
		var p pos
		var y float64
		for _, it := range layoutTexts(l) {
			if strings.HasPrefix(it.Text, word) {
				p.text = it.X
				y = it.Y
			}
		}
		for _, it := range layoutTexts(l) {
			if it.Text == "•" && it.Y == y {
				p.marker = it.X
			}
		}
		for _, it := range layoutTexts(l) {
			if it.Y > y && it.Y < y+16 && strings.TrimSpace(it.Text) != "" && p.cont == 0 && it.Text != "•" {
				p.cont = it.X
			}
		}
		return p
	}
	out := get("Outside item")
	in := get("Inside item")
	if out.cont == 0 || in.cont == 0 {
		t.Fatalf("expected wrapped items: outside %+v inside %+v", out, in)
	}
	if d := (out.text - out.marker) - (in.text - in.marker); d > 0.6 || d < -0.6 {
		t.Errorf("gap between bullet and text differs: outside %.2f inside %.2f", out.text-out.marker, in.text-in.marker)
	}
	if d := out.cont - out.text; d > 0.3 || d < -0.3 {
		t.Errorf("outside continuation not aligned: %.2f", d)
	}
	if d := in.cont - in.text; d > 0.3 || d < -0.3 {
		t.Errorf("inside continuation not aligned under item text (hanging indent): %.2f", d)
	}
}

func TestCellListsFieldsMixedAndParagraphsInItems(t *testing.T) {
	body := `<table><tr><td><p>Intro paragraph</p><ol><li>Step with {{client_name}} inside</li></ol><p>Outro paragraph</p><ul><li><p>Para in item</p><p>Second para in item</p></li><li>Sign {{client_sig}}</li></ul></td></tr></table>`
	b, _, err := RenderPackage(PackageRenderInput{
		Title: "Cell lists", BusinessName: "Example Co",
		Documents:            []DocumentInput{{Title: "Cell lists", BodyHTML: body, Fields: corpusFields()}},
		Values:               map[string]store.FieldValue{"client_name": {Value: "Test Client"}},
		CellBlocksOnNewLines: true, CellListMarkers: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	lines := layoutLines(t, b)
	for _, want := range []string{"Intro paragraph", "1. Step with Test Client inside", "Outro paragraph", "• Para in item", "Second para in item", "• Sign"} {
		if !hasLine(lines, want) {
			t.Errorf("missing %q:\n%s", want, strings.Join(lines, "\n"))
		}
	}
	if !strings.Contains(strings.Join(lines, "\n"), "Client signature") {
		t.Errorf("signature box missing:\n%s", strings.Join(lines, "\n"))
	}
}

func TestCellListsNarrowCellKeepsWordsWhole(t *testing.T) {
	body := `<table><tr><td><ul><li>A narrow column list item that wraps several times</li></ul></td><td><ol><li>One</li><li>Two</li></ol></td><td><ul><li>Third column item text</li></ul></td><td>Plain</td><td>Plain two</td><td>Plain three</td></tr></table>`
	lines := layoutLines(t, renderCellListDoc(t, body, 2))
	j := strings.Join(lines, "\n")
	if !strings.Contains(j, "1. One") || !strings.Contains(j, "2. Two") {
		t.Errorf("narrow cell should keep short words whole:\n%s", j)
	}
}

func TestCellListsRowsAcrossPages(t *testing.T) {
	body := `<table><thead><tr><th>Section</th><th>Terms</th></tr></thead><tbody>` + strings.Repeat(`<tr><td>Clause</td><td><ul><li>Repeated item</li></ul><ol><li>Repeated step</li></ol></td></tr>`, 40) + `</tbody></table>`
	b := renderCellListDoc(t, body, 2)
	txt := pdfTextLayout(t, b)
	pages := strings.Split(txt, "\f")
	n := 0
	for _, p := range pages {
		if strings.TrimSpace(p) != "" {
			n++
		}
	}
	if n < 2 {
		t.Fatalf("expected several pages, got %d", n)
	}
	if got := strings.Count(txt, "• Repeated item"); got != 40 {
		t.Errorf("bullets drawn %d times, want 40", got)
	}
	if got := strings.Count(txt, "1. Repeated step"); got != 40 {
		t.Errorf("numbers drawn %d times, want 40", got)
	}
}

func TestCellListsPreviewMatchesPDF(t *testing.T) {
	body := `<ul><li>Outside item</li></ul><table><tr><td><ul><li>Alpha item</li><li><ul><li>Only nested</li></ul></li></ul><ol><li>Gamma step</li></ol></td></tr></table>`
	in := RenderInput{Title: "Preview lists", BodyHTML: body}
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
	bullets := 0
	for _, it := range layoutTexts(l) {
		if it.Text == "•" {
			bullets++
		}
		if len(it.ParaAt) > 0 || it.ParaAfter {
			t.Errorf("paragraph marker left on %q", it.Text)
		}
	}
	if bullets != 4 {
		t.Errorf("preview has %d bullets, want 4 (one outside the table, three inside)", bullets)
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
	for _, it := range layoutTexts(l) {
		if (it.Text == "Alpha item" || it.Text == "Gamma step") && !it.Brk {
			t.Errorf("%q should end at a real break", it.Text)
		}
	}
}

func TestCellListsDocumentsWithoutCellListsUnchanged(t *testing.T) {
	// Lists outside tables and cells without lists do not depend on the marker option.
	for _, body := range []string{
		`<ul><li>One</li><li>Two<ul><li>Nested</li></ul></li></ul><ol><li>First</li></ol>`,
		`<table><tr><td><p>Alpha paragraph</p><p>Beta paragraph</p></td><td>Plain</td></tr></table>`,
	} {
		a := renderCellListDoc(t, body, 1)
		b, _, err := RenderPackage(PackageRenderInput{
			Title: "Cell lists", BusinessName: "Example Co",
			Documents:            []DocumentInput{{Title: "Cell lists", BodyHTML: body, Fields: corpusFields()}},
			CellBlocksOnNewLines: true,
		})
		if err != nil {
			t.Fatal(err)
		}
		if pdfTextLayout(t, a) != pdfTextLayout(t, b) {
			t.Errorf("document without lists in cells changed")
		}
		la, _ := ExtractLayout(a)
		lb, _ := ExtractLayout(b)
		for pi := range la.Pages {
			for k := range la.Pages[pi].Items {
				x, y := la.Pages[pi].Items[k], lb.Pages[pi].Items[k]
				if x.Text != y.Text || x.X != y.X || x.Y != y.Y {
					t.Errorf("document without lists in cells moved text")
				}
			}
		}
	}
}
