package pdf

import (
	"fmt"
	"regexp"

	"github.com/thoughtful-za/signing/internal/limits"
)

var pdfDrawnPageRe = regexp.MustCompile(`/Type\s*/Page\b`)

// CountTemplatePages returns how many A4 pages the PDF renderer uses for this
// template, excluding the signing record page.
func CountTemplatePages(in RenderInput) (int, error) {
	in.ExcludeFinalSignaturePage = true
	b, err := RenderA4(in)
	if err != nil {
		return 0, err
	}
	n := len(pdfDrawnPageRe.FindAll(b, -1))
	if n < 1 {
		n = 1
	}
	return n, nil
}

// PageLimitError is the message shown when a template is over the page cap.
func PageLimitError(pages, max int) error {
	if max <= 0 {
		max = limits.DefaultMaxPages
	}
	return fmt.Errorf("this template is %d pages. A template can be at most %d A4 pages. Please shorten it and try again", pages, max)
}

func pictureMap(pics []PictureAsset) map[string]PictureAsset {
	if len(pics) == 0 {
		return nil
	}
	out := make(map[string]PictureAsset, len(pics))
	for _, p := range pics {
		out[p.ID] = p
	}
	return out
}
