package pdf

import (
	_ "embed"

	"github.com/go-pdf/fpdf"
)

// Embedded Liberation Sans, Liberation Serif and Liberation Mono TrueType fonts
// (SIL OFL 1.1). See fonts/LICENSE.txt for full licence terms.
//
//go:embed fonts/LiberationSans-Regular.ttf
var fontSansRegular []byte

//go:embed fonts/LiberationSans-Bold.ttf
var fontSansBold []byte

//go:embed fonts/LiberationSans-Italic.ttf
var fontSansItalic []byte

//go:embed fonts/LiberationSans-BoldItalic.ttf
var fontSansBoldItalic []byte

//go:embed fonts/LiberationSerif-Regular.ttf
var fontSerifRegular []byte

//go:embed fonts/LiberationSerif-Bold.ttf
var fontSerifBold []byte

//go:embed fonts/LiberationSerif-Italic.ttf
var fontSerifItalic []byte

//go:embed fonts/LiberationSerif-BoldItalic.ttf
var fontSerifBoldItalic []byte

//go:embed fonts/LiberationMono-Regular.ttf
var fontMonoRegular []byte

const (
	fontFamilySans  = "LiberationSans"
	fontFamilySerif = "LiberationSerif"
	fontFamilyMono  = "LiberationMono"
)

// SansRegular returns the bundled Liberation Sans Regular TrueType bytes.
func SansRegular() []byte { return fontSansRegular }

// SansBold returns the bundled Liberation Sans Bold TrueType bytes.
func SansBold() []byte { return fontSansBold }

func registerFonts(doc *fpdf.Fpdf) {
	doc.AddUTF8FontFromBytes(fontFamilySans, "", fontSansRegular)
	doc.AddUTF8FontFromBytes(fontFamilySans, "B", fontSansBold)
	doc.AddUTF8FontFromBytes(fontFamilySans, "I", fontSansItalic)
	doc.AddUTF8FontFromBytes(fontFamilySans, "BI", fontSansBoldItalic)
	doc.AddUTF8FontFromBytes(fontFamilySerif, "", fontSerifRegular)
	doc.AddUTF8FontFromBytes(fontFamilySerif, "B", fontSerifBold)
	doc.AddUTF8FontFromBytes(fontFamilySerif, "I", fontSerifItalic)
	doc.AddUTF8FontFromBytes(fontFamilySerif, "BI", fontSerifBoldItalic)
	doc.AddUTF8FontFromBytes(fontFamilyMono, "", fontMonoRegular)
}
