package pdf

import (
	_ "embed"

	"github.com/go-pdf/fpdf"
)

// Embedded Liberation Sans and Liberation Mono TrueType fonts (SIL OFL 1.1).
// See fonts/LICENSE.txt for full licence terms.
//
//go:embed fonts/LiberationSans-Regular.ttf
var fontSansRegular []byte

//go:embed fonts/LiberationSans-Bold.ttf
var fontSansBold []byte

//go:embed fonts/LiberationSans-Italic.ttf
var fontSansItalic []byte

//go:embed fonts/LiberationSans-BoldItalic.ttf
var fontSansBoldItalic []byte

//go:embed fonts/LiberationMono-Regular.ttf
var fontMonoRegular []byte

const (
	fontFamilySans = "LiberationSans"
	fontFamilyMono = "LiberationMono"
)

func registerFonts(doc *fpdf.Fpdf) {
	doc.AddUTF8FontFromBytes(fontFamilySans, "", fontSansRegular)
	doc.AddUTF8FontFromBytes(fontFamilySans, "B", fontSansBold)
	doc.AddUTF8FontFromBytes(fontFamilySans, "I", fontSansItalic)
	doc.AddUTF8FontFromBytes(fontFamilySans, "BI", fontSansBoldItalic)
	doc.AddUTF8FontFromBytes(fontFamilyMono, "", fontMonoRegular)
}
