package pdf

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"strings"
	"testing"
)

func TestPreviewLayoutNewerFormattingRepeatsHeaderFooter(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 40, 20))
	for y := 0; y < 20; y++ {
		for x := 0; x < 40; x++ {
			img.Set(x, y, color.RGBA{R: 1, G: 125, B: 71, A: 255})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	id := "abcd1234efgh5678"
	var body strings.Builder
	body.WriteString(`<p style="font-family: Liberation Serif; font-size: 12pt; color: #1d4ed8; line-height: 1.5">Serif clause with <mark>highlight</mark> and <span style="background-color: #bbf7d0">green</span>.</p>`)
	body.WriteString(`<p style="font-family: Liberation Sans">Sans clause.</p>`)
	body.WriteString(`<p style="font-family: Liberation Mono">Mono clause.</p>`)
	for i := 0; i < 22; i++ {
		body.WriteString(`<p>The parties agree that the services will be delivered with reasonable care and skill, and that each party will keep the other informed of anything that could delay the work.</p>`)
	}
	body.WriteString(`<hr style="page-break-before: always"><p>After the manual page break.</p>`)
	body.WriteString(PictureHTML(id, 40, "left", "Logo"))
	in := RenderInput{
		Title:      "Newer formatting (test)",
		HeaderHTML: "<p>Made Up Co</p>",
		BodyHTML:   body.String(),
		FooterHTML: "Confidential. Page X of Y",
		Pictures:   []PictureAsset{{ID: id, Bytes: buf.Bytes(), ContentType: "image/png", Width: 40, Height: 20}},
	}
	l, err := RenderTemplatePreviewLayout(in)
	if err != nil {
		t.Fatalf("preview layout failed: %v", err)
	}
	if len(l.Pages) < 3 {
		t.Fatalf("expected several pages, got %d", len(l.Pages))
	}
	foundSerif := false
	foundPic := false
	foundBreak := false
	foundHighlight := false
	for i, p := range l.Pages {
		var texts []string
		for _, it := range p.Items {
			if it.Kind == "text" {
				texts = append(texts, it.Text)
				if strings.Contains(it.Text, "Serif clause") {
					foundSerif = true
					if !strings.Contains(it.Font, "serif") {
						t.Errorf("serif text tagged as %q", it.Font)
					}
				}
			}
			if it.Kind == "image" && it.PicID == id {
				foundPic = true
			}
			if it.Kind == "rect" && it.Fill != "" && it.Fill != "#ffffff" {
				foundHighlight = true
			}
		}
		all := strings.Join(texts, " | ")
		if !strings.Contains(all, "Made Up Co") {
			t.Errorf("page %d has no header: %s", i+1, all)
		}
		if !strings.Contains(all, "Page ") {
			t.Errorf("page %d has no page number: %s", i+1, all)
		}
		if strings.Contains(all, "After the manual page break") {
			foundBreak = true
			if i == 0 {
				t.Errorf("manual page break stayed on page 1")
			}
		}
	}
	if !foundSerif {
		t.Error("serif clause missing from preview layout")
	}
	if !foundPic {
		t.Error("picture missing from preview layout")
	}
	if !foundBreak {
		t.Error("text after the manual page break is missing")
	}
	if !foundHighlight {
		t.Error("highlight or colour fill missing from preview layout")
	}
}
