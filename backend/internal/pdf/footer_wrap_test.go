package pdf

import (
	"fmt"
	"os"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/thoughtful-za/signing/internal/store"
)

type bboxWord struct {
	x0, y0, x1, y1 float64
	text           string
}

const ptPerMM = 72.0 / 25.4

func bboxPages(t *testing.T, pdfBytes []byte) [][]bboxWord {
	t.Helper()
	cmd := exec.Command("pdftotext", "-bbox", "-", "-")
	cmd.Stdin = strings.NewReader(string(pdfBytes))
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("pdftotext -bbox: %v", err)
	}
	re := regexp.MustCompile(`<word xMin="([\d.]+)" yMin="([\d.]+)" xMax="([\d.]+)" yMax="([\d.]+)">(.*?)</word>`)
	var pages [][]bboxWord
	for _, chunk := range strings.Split(string(out), "<page ")[1:] {
		var ws []bboxWord
		for _, m := range re.FindAllStringSubmatch(chunk, -1) {
			f := func(s string) float64 { v, _ := strconv.ParseFloat(s, 64); return v }
			ws = append(ws, bboxWord{f(m[1]), f(m[2]), f(m[3]), f(m[4]), m[5]})
		}
		pages = append(pages, ws)
	}
	return pages
}

func sampleBody(n int) string {
	var b strings.Builder
	for i := 1; i <= n; i++ {
		b.WriteString(fmt.Sprintf("<p>Clause %d. The parties agree to the sample terms set out in this made-up agreement, including delivery dates, payment terms and notice periods for demonstration only.</p>", i))
	}
	return b.String()
}

const longFooterSample = "<p>Sample Trading (Pty) Ltd, Registration 2000/000000/07, 12 Example Road, Sampletown, 0001, South Africa. Confidential. This agreement and its annexures form the whole agreement between the parties. Page X of Y</p>"

// footerBandTop is the y (pt, from top) below which footer words live.
const footerBandTop = 770.0

func checkFooterPages(t *testing.T, name string, pdfBytes []byte, agreementPages int, corner string, stamped bool) {
	t.Helper()
	pages := bboxPages(t, pdfBytes)
	total := len(pages)
	left := pageMarginLeft * ptPerMM
	right := (pageWidthA4 - pageMarginRight) * ptPerMM
	if stamped && corner == "bottom-left" {
		left = (pageMarginLeft + footerInitialsInset) * ptPerMM
	}
	if stamped && corner == "bottom-right" {
		right = (pageWidthA4 - pageMarginRight - footerInitialsInset) * ptPerMM
	}
	for i := 0; i < agreementPages; i++ {
		var foot, body []bboxWord
		for _, w := range pages[i] {
			if w.y0 > footerBandTop {
				if w.text == "Initials" || w.text == "Client" || w.text == "Company" || w.text == "initials" {
					continue
				}
				foot = append(foot, w)
			} else {
				body = append(body, w)
			}
		}
		if len(foot) == 0 {
			t.Fatalf("%s page %d: no footer text found", name, i+1)
		}
		var txt []string
		footTop := 1e9
		for _, w := range foot {
			txt = append(txt, w.text)
			if w.x0 < left-0.5 {
				t.Errorf("%s page %d: footer word %q starts at %.1fpt, left of %.1fpt", name, i+1, w.text, w.x0, left)
			}
			if w.x1 > right+0.5 {
				t.Errorf("%s page %d: footer word %q ends at %.1fpt, right of %.1fpt", name, i+1, w.text, w.x1, right)
			}
			if w.y1 > (pageHeightA4-2.5)*ptPerMM {
				t.Errorf("%s page %d: footer word %q bottom %.1fpt too close to page edge", name, i+1, w.text, w.y1)
			}
			if w.y0 < footTop {
				footTop = w.y0
			}
		}
		joined := strings.Join(txt, " ")
		want := fmt.Sprintf("Page %d of %d", i+1, total)
		if strings.Contains(name, "nb-token") {
			want = fmt.Sprintf("page %d of the set", total)
		}
		if !strings.Contains(joined, want) {
			t.Errorf("%s page %d: page number %q missing or split; footer: %s", name, i+1, want, joined)
		}
		for _, w := range body {
			if w.y1 > footTop-1.0 {
				t.Errorf("%s page %d: body word %q bottom %.1fpt overlaps footer top %.1fpt", name, i+1, w.text, w.y1, footTop)
			}
		}
	}
}

func TestLongFooterWrapsInsideMarginsOnEveryPage(t *testing.T) {
	ini := makePNGBytes(t, 40, 24, false)
	now := time.Date(2026, 12, 25, 10, 0, 0, 0, time.UTC)
	cases := []struct {
		name, footer, corner string
		initials             bool
	}{
		{"long", longFooterSample, "", false},
		{"long-bottom-left", longFooterSample, "bottom-left", true},
		{"long-bottom-right", longFooterSample, "bottom-right", true},
		{"short", "<p>Sample Trading (Pty) Ltd</p>", "", false},
		{"short-bottom-right", "<p>Sample Trading (Pty) Ltd</p>", "bottom-right", true},
	}
	for _, c := range cases {
		for _, finished := range []bool{false, true} {
			d := DocumentInput{Title: "Sample Services Agreement", HeaderHTML: "<p>Sample Trading (Pty) Ltd</p>", BodyHTML: sampleBody(360), FooterHTML: c.footer,
				Fields: []store.Field{{ID: "sig1", Type: "signature", Label: "Client Signature", Party: "client"}}}
			in := PackageRenderInput{Title: "Sample", BusinessName: "Sample Trading (Pty) Ltd", ClientName: "Sample Client", Documents: []DocumentInput{d}}
			if c.initials {
				in.Documents[0].RequireInitialsEveryPage = true
				in.Documents[0].InitialsCorner = c.corner
			}
			if finished {
				in.Marks = map[string]MarkAsset{"sig1": {FieldID: "sig1", Kind: "signature", Method: "draw", ImageBytes: makePNGBytes(t, 120, 40, false), AppliedAt: now, SignerName: "Sample Client"}}
				if c.initials {
					in.PageInitials = &MarkAsset{Kind: "initials", ImageBytes: ini, AppliedAt: now}
				}
				in.IncludeRecord = &LastPageInput{BusinessName: "Sample Trading (Pty) Ltd", PackageName: "Sample", PackageID: "pkg-sample", PDFHash: strings.Repeat("a", 64), SignedAt: now}
			}
			b, n, err := RenderPackage(in)
			if err != nil {
				t.Fatalf("%s finished=%v: %v", c.name, finished, err)
			}
			if n < 20 {
				t.Fatalf("%s: expected at least 20 agreement pages, got %d", c.name, n)
			}
			label := fmt.Sprintf("%s finished=%v", c.name, finished)
			checkFooterPages(t, label, b, n, c.corner, c.initials && finished)
			if dir := os.Getenv("FOOTER_DUMP"); dir != "" {
				kind := "frozen"
				if finished {
					kind = "finished"
				}
				os.WriteFile(fmt.Sprintf("%s/test-%s-%s.pdf", dir, c.name, kind), b, 0644)
			}
			t.Logf("%s agreement pages %d", label, n)
		}
	}
}

func TestFooterEdgeCasesWrapAndKeepPageNumber(t *testing.T) {
	ini := makePNGBytes(t, 40, 24, false)
	cases := []struct {
		name, footer string
	}{
		{"nb-token", "<p>Sample Trading (Pty) Ltd confidential agreement reference STR-2026 for the parties named in this document, page {nb} of the set</p>"},
		{"long-word", "<p>Sample " + strings.Repeat("ABCDEFGHIJ", 30) + " end</p>"},
		{"unicode", "<p>Voorbeeld Handel (Edms) Bpk, Registrasie 2000/000000/07, Voorbeeldstraat 12, Stellenbosch. Vertroulik. Hierdie ooreenkoms en sy bylaes vorm die hele ooreenkoms tussen die partye. Émile Žukauskas, Naledi Mokoena-Van der Merwe. Page X of Y</p>"},
		{"several-lines", "<p>Sample Trading (Pty) Ltd</p><p>Registration 2000/000000/07</p><p>12 Example Road, Sampletown, 0001</p><p>Confidential sample agreement</p>"},
		{"tall", "<p>" + strings.Repeat("Sample Trading (Pty) Ltd confidential agreement terms and conditions apply to every party named in this document. ", 6) + "</p>"},
	}
	for _, c := range cases {
		for _, corner := range []string{"", "bottom-left", "bottom-right"} {
			d := DocumentInput{Title: "Sample " + c.name, BodyHTML: sampleBody(200), FooterHTML: c.footer}
			in := PackageRenderInput{Title: "Sample", Documents: []DocumentInput{d}}
			if corner != "" {
				in.Documents[0].RequireInitialsEveryPage = true
				in.Documents[0].InitialsCorner = corner
				in.PageInitials = &MarkAsset{Kind: "initials", ImageBytes: ini}
			}
			b, n, err := RenderPackage(in)
			if err != nil {
				t.Fatalf("%s %s: %v", c.name, corner, err)
			}
			checkFooterPages(t, c.name+" "+corner, b, n, corner, corner != "")
			if dir := os.Getenv("FOOTER_DUMP"); dir != "" {
				os.WriteFile(fmt.Sprintf("%s/edge-%s-%s.pdf", dir, c.name, strings.ReplaceAll("corner"+corner, " ", "")), b, 0644)
			}
			t.Logf("%s %q pages %d", c.name, corner, n)
		}
	}
}

func TestFooterTooLongFailsWithClearMessage(t *testing.T) {
	footer := "<p>" + strings.Repeat("Sample Trading (Pty) Ltd confidential agreement terms and conditions apply to every party named here. ", 80) + "</p>"
	_, err := RenderA4(RenderInput{Title: "Huge Footer Sample", BodyHTML: "<p>Body</p>", FooterHTML: footer})
	if err == nil {
		t.Fatal("expected an error for a footer too long to fit")
	}
	if !strings.Contains(err.Error(), "too long to fit on the page") || !strings.Contains(err.Error(), "Huge Footer Sample") {
		t.Fatalf("unclear error: %v", err)
	}
}

func TestShortFooterKeepsOriginalPlacement(t *testing.T) {
	b, _, err := RenderPackage(PackageRenderInput{Title: "Sample", Documents: []DocumentInput{{Title: "Sample", BodyHTML: sampleBody(20), FooterHTML: "<p>Sample Trading (Pty) Ltd</p>"}}})
	if err != nil {
		t.Fatal(err)
	}
	pages := bboxPages(t, b)
	for _, w := range pages[0] {
		if w.text == "Sample" && w.y0 > footerBandTop {
			// Original single-line footer glyphs sit around y 801.3pt from the top.
			if w.y0 < 800.5 || w.y0 > 802.2 {
				t.Fatalf("short footer moved: yMin %.2f", w.y0)
			}
			return
		}
	}
	t.Fatal("short footer text not found")
}

func TestFrozenAndFinishedAgreeOnPagesWithTallFooter(t *testing.T) {
	ini := makePNGBytes(t, 40, 24, false)
	sig := makePNGBytes(t, 120, 40, false)
	now := time.Date(2026, 12, 25, 10, 0, 0, 0, time.UTC)
	tall := "<p>" + strings.Repeat("Sample Trading (Pty) Ltd confidential agreement terms and conditions apply to every party named in this document. ", 6) + "</p>"
	for _, footer := range []string{longFooterSample, tall, "<p>Sample Trading (Pty) Ltd</p>"} {
		for _, corner := range []string{"bottom-left", "bottom-right", "top-right"} {
			d := DocumentInput{Title: "Sample", BodyHTML: sampleBody(300), FooterHTML: footer, RequireInitialsEveryPage: true, InitialsCorner: corner,
				Fields: []store.Field{{ID: "sig1", Type: "signature", Label: "Client Signature", Party: "client"}, {ID: "amt", Type: "short", Label: "Amount", Party: "client"}}}
			frozen, nf, err := RenderPackage(PackageRenderInput{Title: "Sample", Documents: []DocumentInput{d}})
			if err != nil {
				t.Fatal(err)
			}
			finished, ns, err := RenderPackage(PackageRenderInput{Title: "Sample", Documents: []DocumentInput{d},
				Marks:         map[string]MarkAsset{"sig1": {FieldID: "sig1", Kind: "signature", Method: "draw", ImageBytes: sig, AppliedAt: now}},
				PageInitials:  &MarkAsset{Kind: "initials", ImageBytes: ini, AppliedAt: now},
				IncludeRecord: &LastPageInput{BusinessName: "Sample Trading (Pty) Ltd", PackageName: "Sample", PackageID: "pkg", PDFHash: strings.Repeat("b", 64), SignedAt: now}})
			if err != nil {
				t.Fatal(err)
			}
			if nf != ns {
				t.Errorf("corner %s: frozen agreement pages %d, finished %d", corner, nf, ns)
			}
			pf, ps := bboxPages(t, frozen), bboxPages(t, finished)
			for i := 0; i < nf && i < ns; i++ {
				bodyOf := func(ws []bboxWord) string {
					var s []string
					for _, w := range ws {
						if w.y0 > 60 && strings.HasPrefix(w.text, "Clause") {
							s = append(s, w.text)
						}
					}
					return strings.Join(s, " ")
				}
				if bodyOf(pf[i]) != bodyOf(ps[i]) {
					t.Errorf("corner %s page %d: body differs between frozen and finished\n frozen: %s\n finished: %s", corner, i+1, bodyOf(pf[i]), bodyOf(ps[i]))
					break
				}
			}
			checkFooterPages(t, "finished "+corner, finished, ns, corner, corner != "top-right")
			checkFooterPages(t, "frozen "+corner, frozen, nf, "", false)
		}
	}
}
