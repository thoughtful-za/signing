package pdf

import (
	"bytes"
	"fmt"
	"strings"
	"time"

	"github.com/go-pdf/fpdf"
	"github.com/thoughtful-za/signing/internal/store"
)

const (
	pageMarginLeft   = 18.0
	pageMarginRight  = 18.0
	pageMarginTop    = 24.0
	pageMarginBottom = 26.0
	pageWidthA4      = 210.0
	pageHeightA4     = 297.0
	contentWidthA4   = pageWidthA4 - pageMarginLeft - pageMarginRight // 174mm
	breakTriggerA4   = pageHeightA4 - pageMarginBottom                // 271mm

	// Exact closing wording kept in sync with feature/disable-account for clean rebase.
	SigningRecordNotice = "This last page is the signing record kept by Signing.co.za. This PDF does not carry a certificate-based digital seal yet, so a PDF reader cannot show whether the file was changed later."
)

type RenderInput struct {
	Title                     string
	HeaderHTML                string
	BodyHTML                  string
	FooterHTML                string
	Fields                    []store.Field
	Values                    map[string]store.FieldValue
	BrandName                 string
	RequireInitialsEveryPage  bool
	InitialsCorner            string
	ExcludeFinalSignaturePage bool
	Pictures                  []PictureAsset
}

type DocumentInput struct {
	TemplateID                string
	Title                     string
	Kind                      string
	PDFKey                    string
	HeaderHTML                string
	BodyHTML                  string
	FooterHTML                string
	Fields                    []store.Field
	ClientCount               int
	ClientRoles               []string
	RequireInitialsEveryPage  bool
	InitialsCorner            string
	ExcludeFinalSignaturePage bool
	Pictures                  []PictureAsset
	// CompanySignSet means this agreement uses its own company signature
	// (CompanySign, which may be nil when this agreement gets none) instead of
	// the package's CompanySign. It is set only when different agreements were
	// signed for the company by different people.
	CompanySignSet bool
	CompanySign    *CompanySignAsset
}

type MarkAsset struct {
	FieldID    string
	Kind       string // "signature" or "initials"
	Method     string // "draw", "upload", "typed"
	ImageBytes []byte
	AppliedAt  time.Time
	SignerName string
}

type CompanySignAsset struct {
	SignerName      string
	SignerTitle     string
	Action          string // "auto_signed" or "countersigned"
	SpecimenVersion int
	SignatureBytes  []byte
	InitialsBytes   []byte
	SignedAt        time.Time
}

type ClientInitialsAsset struct {
	ClientIndex int
	Label       string
	Mark        MarkAsset
}

// SignerSummary describes one person or company signer on the Signing Record.
// Keeping this as a slice makes the Signing Record ready for packages with
// multiple client signers as well as company countersigners.
type SignerSummary struct {
	Name  string
	Role  string
	Email string
}

type LastPageInput struct {
	BusinessName   string
	AgreementName  string
	AgreementNum   int
	AgreementTotal int
	PackageName    string
	PackageID      string
	PDFHash        string
	PageCount      int
	Signers        []SignerSummary
	Clients        []string
	Events         []store.AuditEvent
	SignedAt       time.Time
	CompanySign    *CompanySignAsset
	FieldLabels    map[string]string
}

type PackageRenderInput struct {
	Title              string
	BusinessName       string
	ClientName         string
	ClientNames        map[int]string
	ClientRoles        []string
	Documents          []DocumentInput
	Values             map[string]store.FieldValue
	Marks              map[string]MarkAsset
	PageInitials       *MarkAsset
	ClientPageInitials []ClientInitialsAsset
	CompanySign        *CompanySignAsset
	SigningDate        time.Time
	IncludeRecord      *LastPageInput
	// WaitingNotice, when set, marks the PDF as a copy made while the package
	// waits for the company signature: a notice box is drawn at the top of
	// every document and a faint watermark on every page. Empty (the default)
	// leaves the sent and finished PDFs exactly as before.
	WaitingNotice []string

	// breaks, when set, records line breaks for the shared template preview.
	breaks *breakRecorder

	// CellBlocksOnNewLines starts each separate block inside a table cell on
	// its own line. It is set for templates and for packages sent with
	// renderer version CellBlocksRendererVersion or later. Packages sent
	// before keep the earlier layout, where those blocks ran together.
	CellBlocksOnNewLines bool

	// CellListMarkers draws the bullets and numbers of lists inside table
	// cells, with the same hanging indent as lists outside tables. It is set
	// for templates and for packages sent with renderer version
	// CellListsRendererVersion or later.
	CellListMarkers bool

	// KeepIndent applies paragraph margin-left. Templates and packages sent
	// with renderer version IndentRendererVersion or later set this.
	KeepIndent bool

	// DrawPictures draws stored template pictures. Templates and packages sent
	// with renderer version PicturesRendererVersion or later set this.
	DrawPictures bool

	// drawnPics, when set, records picture positions for the shared preview.
	drawnPics *[]drawnPicture

	// PackageHeaderFooterFields lists the blocks of the other agreements in
	// the same package. When one agreement is rendered on its own, its header
	// and footer codes look these up too, the same way the combined PDF looks
	// up blocks across the whole package, so a code whose block is in another
	// agreement shows that block's value (or nothing while it is empty)
	// instead of the raw code. Body codes for text blocks are looked up the same
	// way. It is set for
	// packages sent with renderer version PackageHeaderFooterRendererVersion
	// or later.
	PackageHeaderFooterFields []store.Field

	// MarkLayout uses the larger signature and initials boxes and honours free
	// placement. Templates and packages sent with renderer version
	// MarkLayoutRendererVersion or later set this. Older packages keep the
	// earlier boxes.
	MarkLayout bool

	// FloatMarks draws a placed signature or initials block over the text
	// without taking space in the line. Set for renderer version
	// FloatMarkRendererVersion or later.
	FloatMarks bool
}

// CellBlocksRendererVersion is the renderer version, saved in a package's
// snapshot when it is sent, from which separate blocks inside one table cell
// start on their own lines in the PDF. Snapshots without a version (0) were
// sent before and keep the earlier layout.
const CellBlocksRendererVersion = 1

// CellBlocksOnNewLinesFor reports whether a package snapshot asks for the
// layout where separate blocks inside one table cell start on their own lines.
func CellBlocksOnNewLinesFor(rendererVersion int) bool {
	return rendererVersion >= CellBlocksRendererVersion
}

// CellListsRendererVersion is the renderer version, saved in a package's
// snapshot when it is sent, from which lists inside table cells show their
// bullets and numbers. Snapshots with version 1 keep separate blocks in a cell
// on their own lines but without list markers, and snapshots without a version
// (0) keep the earliest layout.
const CellListsRendererVersion = 2

// PackageHeaderFooterRendererVersion is the renderer version, saved in a
// package's snapshot when it is sent, from which an agreement rendered on its
// own looks up header and footer codes across the whole package. Packages
// sent before keep the earlier lookup.
const PackageHeaderFooterRendererVersion = 3

// CurrentRendererVersion is the renderer version saved in the snapshot of a
// package sent now.
const CurrentRendererVersion = FloatMarkRendererVersion

// PackageHeaderFooterFor reports whether a package snapshot asks for the
// package-wide header and footer lookup when an agreement is rendered alone.
func PackageHeaderFooterFor(rendererVersion int) bool {
	return rendererVersion >= PackageHeaderFooterRendererVersion
}

// CellListMarkersFor reports whether a package snapshot asks for bullets and
// numbers on lists inside table cells.
func CellListMarkersFor(rendererVersion int) bool {
	return rendererVersion >= CellListsRendererVersion
}

type decodedImage struct {
	name   string
	bytes  []byte
	format string
	w, h   int
}

type docPageRange struct {
	start int
	end   int
}

type decodedClientInit struct {
	clientIndex int
	label       string
	img         decodedImage
}

type bandPicture struct {
	name     string
	format   string
	id       string
	align    string
	widthPct int
	imgW     int
	imgH     int
}

type docHeaderFooter struct {
	headerLines []string
	footerText  string
	headerPic   *bandPicture
	footerPic   *bandPicture
}

// RenderA4 renders a single template/document preview to A4 PDF bytes.
func RenderA4(in RenderInput) ([]byte, error) {
	b, _, err := RenderPackage(PackageRenderInput{
		Title:        in.Title,
		BusinessName: in.BrandName,
		Documents: []DocumentInput{{
			Title:                     in.Title,
			HeaderHTML:                in.HeaderHTML,
			BodyHTML:                  in.BodyHTML,
			FooterHTML:                in.FooterHTML,
			Fields:                    in.Fields,
			RequireInitialsEveryPage:  in.RequireInitialsEveryPage,
			InitialsCorner:            in.InitialsCorner,
			ExcludeFinalSignaturePage: in.ExcludeFinalSignaturePage,
			Pictures:                  in.Pictures,
		}},
		Values: in.Values,
		// Template PDFs always use the current layout.
		CellBlocksOnNewLines: true,
		CellListMarkers:      true,
		KeepIndent:           true,
		DrawPictures:         true,
		MarkLayout:           true,
		FloatMarks: true,
	})
	return b, err
}

// RenderPackage renders all documents in a package into an A4 PDF with full
// HTML formatting, headers, footers, field values, client marks, page initials,
// company countersignature, and (when IncludeRecord is non-nil) the Signing
// Record as the final page(s). Returns the PDF bytes and the exact agreement
// page count (excluding the signing record).
func RenderPackage(in PackageRenderInput) ([]byte, int, error) {
	if len(in.Documents) == 0 {
		return nil, 0, fmt.Errorf("cannot render PDF: package has no documents")
	}

	// Fail closed on unsupported document kinds before rendering.
	for _, d := range in.Documents {
		if strings.EqualFold(d.Kind, "pdf") || strings.TrimSpace(d.PDFKey) != "" {
			return nil, 0, fmt.Errorf("uploaded PDF template %q cannot be sent yet; create an HTML template instead", d.Title)
		}
	}

	// Pre-decode and validate every supplied mark and specimen image.
	markImgs := map[string]decodedImage{}
	for fid, m := range in.Marks {
		imgBytes, format, w, h, err := DecodeStoredImage(m.ImageBytes)
		if err != nil {
			return nil, 0, fmt.Errorf("mark image for field %q is invalid: %w", fid, err)
		}
		markImgs[fid] = decodedImage{
			name:   "mark_" + fid,
			bytes:  imgBytes,
			format: format,
			w:      w,
			h:      h,
		}
	}

	var pageInitImg *decodedImage
	if in.PageInitials != nil {
		imgBytes, format, w, h, err := DecodeStoredImage(in.PageInitials.ImageBytes)
		if err != nil {
			return nil, 0, fmt.Errorf("page initials image is invalid: %w", err)
		}
		di := decodedImage{name: "page_initials", bytes: imgBytes, format: format, w: w, h: h}
		pageInitImg = &di
	}

	var compSigImg *decodedImage
	var compInitImg *decodedImage
	if in.CompanySign != nil {
		imgBytes, format, w, h, err := DecodeStoredImage(in.CompanySign.SignatureBytes)
		if err != nil {
			return nil, 0, fmt.Errorf("company specimen signature image is invalid: %w", err)
		}
		di := decodedImage{name: "company_sig", bytes: imgBytes, format: format, w: w, h: h}
		compSigImg = &di
		if len(in.CompanySign.InitialsBytes) > 0 {
			if ib, ifmt, iw, ih, err := DecodeStoredImage(in.CompanySign.InitialsBytes); err == nil {
				ci := decodedImage{name: "company_ini", bytes: ib, format: ifmt, w: iw, h: ih}
				compInitImg = &ci
			}
		}
	}

	var clientInitImgs []decodedClientInit
	for i, ci := range in.ClientPageInitials {
		if len(ci.Mark.ImageBytes) == 0 {
			continue
		}
		if imgBytes, format, w, h, err := DecodeStoredImage(ci.Mark.ImageBytes); err == nil {
			lbl := strings.TrimSpace(ci.Label)
			if lbl == "" {
				lbl = fmt.Sprintf("C%d", ci.ClientIndex)
			}
			clientInitImgs = append(clientInitImgs, decodedClientInit{
				clientIndex: ci.ClientIndex,
				label:       lbl,
				img:         decodedImage{name: fmt.Sprintf("client_page_init_%d_%d", ci.ClientIndex, i), bytes: imgBytes, format: format, w: w, h: h},
			})
		}
	}

	// Check if any document requires page initials when sealing (IncludeRecord != nil).
	if in.IncludeRecord != nil {
		for _, d := range in.Documents {
			if d.RequireInitialsEveryPage && pageInitImg == nil && len(clientInitImgs) == 0 {
				return nil, 0, fmt.Errorf("document %q requires initials on every page, but no initials image is available", d.Title)
			}
		}
	}

	// Pass 1: measure exact page ranges for each document and total agreement pages.

	_, ranges, agreementPages, err := renderPackagePass(in, markImgs, pageInitImg, clientInitImgs, compSigImg, compInitImg, nil, 0)
	if err != nil {
		return nil, 0, err
	}

	// Pass 2: final render with exact page ranges and agreement page count.
	pdfBytes, _, agreementPages, err := renderPackagePass(in, markImgs, pageInitImg, clientInitImgs, compSigImg, compInitImg, ranges, agreementPages)
	if err != nil {
		return nil, 0, err
	}
	return pdfBytes, agreementPages, nil
}

func renderPackagePass(
	in PackageRenderInput,
	markImgs map[string]decodedImage,
	pageInitImg *decodedImage,
	clientInitImgs []decodedClientInit,
	compSigImg *decodedImage,
	compInitImg *decodedImage,
	knownRanges []docPageRange,
	knownAgreementPages int,
) ([]byte, []docPageRange, int, error) {
	// Collect package-wide known fields and values so headerHtml/footerHtml tokens
	// (e.g. {{companyName}}, {{empName}}) resolve on every page and never print raw.
	pkgKnownFields := map[string]bool{}
	pkgFieldVals := map[string]string{}
	for _, d := range in.Documents {
		for _, f := range d.Fields {
			pkgKnownFields[f.ID] = true
			if f.Type != store.FieldSignature && f.Type != store.FieldInitials {
				pkgFieldVals[f.ID] = resolveFieldDisplayValue(f, in.Values, in.SigningDate)
			}
		}
	}
	for _, f := range in.PackageHeaderFooterFields {
		if pkgKnownFields[f.ID] {
			continue
		}
		pkgKnownFields[f.ID] = true
		if f.Type != store.FieldSignature && f.Type != store.FieldInitials {
			pkgFieldVals[f.ID] = resolveFieldDisplayValue(f, in.Values, in.SigningDate)
		}
	}
	for k, v := range in.Values {
		pkgKnownFields[k] = true
		if _, exists := pkgFieldVals[k]; !exists {
			pkgFieldVals[k] = strings.TrimSpace(v.Value)
		}
	}

	// Precompute header/footer text per document so page transitions never mix footers.
	docMeta := make([]docHeaderFooter, len(in.Documents))
	for i, d := range in.Documents {
		hLines, err := extractHeaderFooterLines(d.HeaderHTML, pkgKnownFields, pkgFieldVals)
		if err != nil {
			return nil, nil, 0, fmt.Errorf("invalid header HTML in %q: %w", d.Title, err)
		}
		footerHTML := d.FooterHTML
		if in.MarkLayout {
			footerHTML = stripFooterMarkTokens(footerHTML, d.Fields)
		}
		fLines, err := extractHeaderFooterLines(footerHTML, pkgKnownFields, pkgFieldVals)
		if err != nil {
			return nil, nil, 0, fmt.Errorf("invalid footer HTML in %q: %w", d.Title, err)
		}
		docMeta[i] = docHeaderFooter{
			headerLines: hLines,
			footerText:  strings.Join(fLines, "  |  "),
		}
	}

	// Plan each document footer: wrap long footers, shrink modestly, and reserve
	// extra room above the footer band when a tall footer needs it.
	measure := fpdf.New("P", "mm", "A4", "")
	registerFonts(measure)
	measure.AddPage()
	footerPlans := make([]docFooterLayout, len(in.Documents))
	for i, d := range in.Documents {
		lay, err := planDocFooter(measure, d.Title, docMeta[i].footerText, footerNarrowForDoc(d))
		if err != nil {
			return nil, nil, 0, err
		}
		footerPlans[i] = lay
	}
	planFor := func(dIdx int) docFooterLayout {
		if dIdx >= 0 && dIdx < len(footerPlans) {
			return footerPlans[dIdx]
		}
		return docFooterLayout{fontSize: footerFontSize, lineH: footerLineHeight(footerFontSize), worstLines: 1, ruleY: footerRuleY, firstTop: footerTextY, breakAt: breakTriggerA4}
	}

	doc := fpdf.New("P", "mm", "A4", "")
	registerFonts(doc)
	title := in.Title
	if title == "" {
		title = in.Documents[0].Title
	}
	doc.SetTitle(title, true)
	doc.SetAuthor("Signing.co.za", true)
	doc.SetCreator("Signing.co.za", true)
	doc.AliasNbPages("{nb}")
	doc.SetMargins(pageMarginLeft, pageMarginTop, pageMarginRight)
	doc.SetAutoPageBreak(true, pageMarginBottom)

	// Register all images once so fpdf reuses them cleanly across pages.
	registerImg := func(di decodedImage) {
		opts := fpdf.ImageOptions{ImageType: di.format, ReadDpi: false}
		doc.RegisterImageOptionsReader(di.name, opts, bytes.NewReader(di.bytes))
	}
	for _, di := range markImgs {
		registerImg(di)
	}
	if pageInitImg != nil {
		registerImg(*pageInitImg)
	}
	for _, ci := range clientInitImgs {
		registerImg(ci.img)
	}
	if compSigImg != nil {
		registerImg(*compSigImg)
	}
	if compInitImg != nil {
		registerImg(*compInitImg)
	}
	if in.DrawPictures {
		registeredBand := map[string]bool{}
		pickBand := func(rawHTML string, pics map[string]PictureAsset) *bandPicture {
			for _, ref := range FindPictures(rawHTML) {
				asset, ok := pics[ref.ID]
				if !ok || len(asset.Bytes) == 0 || asset.Width < 1 || asset.Height < 1 {
					continue
				}
				format := "JPG"
				if strings.Contains(asset.ContentType, "png") {
					format = "PNG"
				}
				name := "bandpic_" + ref.ID
				if !registeredBand[name] {
					opts := fpdf.ImageOptions{ImageType: format, ReadDpi: false}
					doc.RegisterImageOptionsReader(name, opts, bytes.NewReader(asset.Bytes))
					registeredBand[name] = true
				}
				return &bandPicture{
					name:     name,
					format:   format,
					id:       ref.ID,
					align:    ref.Align,
					widthPct: ref.Width,
					imgW:     asset.Width,
					imgH:     asset.Height,
				}
			}
			return nil
		}
		for i, d := range in.Documents {
			pm := pictureMap(d.Pictures)
			if len(pm) == 0 {
				continue
			}
			docMeta[i].headerPic = pickBand(d.HeaderHTML, pm)
			docMeta[i].footerPic = pickBand(d.FooterHTML, pm)
		}
	}
	perDocCompany := false
	for _, d := range in.Documents {
		if d.CompanySignSet {
			perDocCompany = true
		}
	}
	packageCompanySign, packageCompSigImg, packageCompInitImg := in.CompanySign, compSigImg, compInitImg
	if perDocCompany {
		for i, d := range in.Documents {
			if d.CompanySignSet {
				_, sg, ini := decodeCompanyImages(d.CompanySign, i)
				if sg != nil {
					registerImg(*sg)
				}
				if ini != nil {
					registerImg(*ini)
				}
			}
		}
	}

	// Track which document owns each page number cleanly.
	// In fpdf, AddPage() calls FooterFunc() for the PREVIOUS page BEFORE incrementing PageNo()
	// and calling HeaderFunc() for the NEW page. Using pageDocIdx[pageNo] and
	// signingRecordStartPage ensures every agreement page gets its own document footer and
	// page initials, and ONLY the actual signing record page(s) get the signing record footer.
	nextDocIdx := -1
	pageDocIdx := map[int]int{}
	signingRecordStartPage := 0

	isRecordPage := func(pageNo int) bool {
		return signingRecordStartPage > 0 && pageNo >= signingRecordStartPage
	}

	shouldStampInitials := func(docIdx, pageNo int) (bool, string) {
		if isRecordPage(pageNo) || docIdx < 0 || docIdx >= len(in.Documents) {
			return false, ""
		}
		d := in.Documents[docIdx]
		if !d.RequireInitialsEveryPage || (pageInitImg == nil && len(clientInitImgs) == 0) {
			return false, ""
		}
		if d.ExcludeFinalSignaturePage && knownRanges != nil && docIdx < len(knownRanges) {
			r := knownRanges[docIdx]
			if pageNo == r.end && r.end > r.start {
				return false, ""
			}
		}
		corner := strings.ToLower(strings.TrimSpace(d.InitialsCorner))
		if corner == "" {
			corner = "bottom-right"
		}
		return true, corner
	}

	// compInitForDoc is the company initials image for one agreement's pages.
	compInitForDoc := func(docIdx int) *decodedImage {
		if perDocCompany && docIdx >= 0 && docIdx < len(in.Documents) && in.Documents[docIdx].CompanySignSet {
			_, _, ini := decodeCompanyImages(in.Documents[docIdx].CompanySign, docIdx)
			return ini
		}
		return compInitImg
	}

	drawCornerInitialsFor := func(corner string, compInitImg *decodedImage) {
		if len(clientInitImgs) > 1 {
			hasComp := compInitImg != nil
			slots := len(clientInitImgs)
			if hasComp {
				slots++
			}
			slotW := 20.0
			maxTotal := contentWidthA4 * 0.65
			if float64(slots)*slotW > maxTotal {
				slotW = maxTotal / float64(slots)
				if slotW < 11.0 {
					slotW = 11.0
				}
			}
			boxW := float64(slots) * slotW
			boxH := 11.0
			var bx, by float64
			switch corner {
			case "top-left":
				bx, by = pageMarginLeft, 7.0
			case "top-right":
				bx, by = pageWidthA4-pageMarginRight-boxW, 7.0
			case "bottom-left":
				bx, by = pageMarginLeft, pageHeightA4-18.0
			default:
				bx, by = pageWidthA4-pageMarginRight-boxW, pageHeightA4-18.0
			}
			doc.SetDrawColor(203, 213, 225)
			doc.SetFillColor(248, 250, 252)
			doc.SetLineWidth(0.2)
			doc.Rect(bx, by, boxW, boxH, "DF")
			doc.SetFont(fontFamilySans, "", 6.0)
			doc.SetTextColor(100, 116, 139)
			for i, ci := range clientInitImgs {
				sx := bx + float64(i)*slotW
				if i > 0 {
					doc.Line(sx, by, sx, by+boxH)
				}
				doc.SetXY(sx+0.8, by+0.5)
				doc.CellFormat(slotW-1.6, 2.8, ci.label, "", 0, "L", false, 0, "")
				placeImageFit(doc, ci.img, sx+0.8, by+3.2, slotW-1.6, boxH-3.8)
			}
			if hasComp {
				sx := bx + float64(len(clientInitImgs))*slotW
				doc.Line(sx, by, sx, by+boxH)
				doc.SetXY(sx+0.8, by+0.5)
				doc.CellFormat(slotW-1.6, 2.8, "Company", "", 0, "L", false, 0, "")
				placeImageFit(doc, *compInitImg, sx+0.8, by+3.2, slotW-1.6, boxH-3.8)
			}
			return
		}
		activeInit := pageInitImg
		if activeInit == nil && len(clientInitImgs) == 1 {
			activeInit = &clientInitImgs[0].img
		}
		if activeInit == nil {
			return
		}
		hasComp := compInitImg != nil
		boxW := 24.0
		if hasComp {
			boxW = 46.0
		}
		boxH := 11.0
		var bx, by float64
		switch corner {
		case "top-left":
			bx, by = pageMarginLeft, 7.0
		case "top-right":
			bx, by = pageWidthA4-pageMarginRight-boxW, 7.0
		case "bottom-left":
			bx, by = pageMarginLeft, pageHeightA4-18.0
		default: // bottom-right
			bx, by = pageWidthA4-pageMarginRight-boxW, pageHeightA4-18.0
		}
		doc.SetDrawColor(203, 213, 225)
		doc.SetFillColor(248, 250, 252)
		doc.SetLineWidth(0.2)
		doc.Rect(bx, by, boxW, boxH, "DF")

		doc.SetFont(fontFamilySans, "", 6.5)
		doc.SetTextColor(100, 116, 139)
		if hasComp {
			half := boxW / 2
			doc.Line(bx+half, by, bx+half, by+boxH)
			doc.SetXY(bx+1, by+0.5)
			doc.CellFormat(half-2, 2.8, "Client initials", "", 0, "L", false, 0, "")
			placeImageFit(doc, *activeInit, bx+1, by+3.2, half-2, boxH-3.8)

			doc.SetXY(bx+half+1, by+0.5)
			doc.CellFormat(half-2, 2.8, "Company initials", "", 0, "L", false, 0, "")
			placeImageFit(doc, *compInitImg, bx+half+1, by+3.2, half-2, boxH-3.8)
		} else {
			doc.SetXY(bx+1, by+0.5)
			doc.CellFormat(boxW-2, 2.8, "Initials", "", 0, "L", false, 0, "")
			placeImageFit(doc, *activeInit, bx+1, by+3.2, boxW-2, boxH-3.8)
		}
	}

	doc.SetHeaderFuncMode(func() {
		pno := doc.PageNo()
		if isRecordPage(pno) {
			return
		}
		dIdx := nextDocIdx
		pageDocIdx[pno] = dIdx
		stamp, corner := shouldStampInitials(dIdx, pno)
		if stamp && (corner == "top-left" || corner == "top-right") {
			drawCornerInitialsFor(corner, compInitForDoc(dIdx))
		}
		if dIdx >= 0 && dIdx < len(docMeta) && (len(docMeta[dIdx].headerLines) > 0 || docMeta[dIdx].headerPic != nil) {
			hx := pageMarginLeft
			hw := contentWidthA4
			if stamp && corner == "top-left" {
				hx = pageMarginLeft + 50
				hw = contentWidthA4 - 50
			} else if stamp && corner == "top-right" {
				hw = contentWidthA4 - 50
			}
			lines := docMeta[dIdx].headerLines
			if bp := docMeta[dIdx].headerPic; bp != nil && hw > 16 {
				maxH := 11.5
				maxW := hw * float64(bp.widthPct) / 100
				if maxW > 48 {
					maxW = 48
				}
				if len(lines) > 0 && maxW > hw*0.42 {
					maxW = hw * 0.42
				}
				if maxW < 10 {
					maxW = 10
				}
				pw := maxW
				ph := pw * float64(bp.imgH) / float64(bp.imgW)
				if ph > maxH {
					ph = maxH
					pw = ph * float64(bp.imgW) / float64(bp.imgH)
				}
				py := 6.5 + (maxH-ph)/2
				px := hx
				switch bp.align {
				case "right":
					px = hx + hw - pw
					hw -= pw + 3
				case "center":
					if len(lines) == 0 {
						px = hx + (hw-pw)/2
					} else {
						hx += pw + 3
						hw -= pw + 3
					}
				default:
					hx += pw + 3
					hw -= pw + 3
				}
				opts := fpdf.ImageOptions{ImageType: bp.format, ReadDpi: false}
				doc.ImageOptions(bp.name, px, py, pw, ph, false, opts, 0, "")
				if in.drawnPics != nil {
					*in.drawnPics = append(*in.drawnPics, drawnPicture{
						page: pno, x: px, y: py, w: pw, h: ph, id: bp.id,
					})
				}
			}
			if len(lines) == 0 {
				// Header picture only.
			} else if len(lines) == 1 {
				doc.SetFont(fontFamilySans, "", 8.5)
				doc.SetTextColor(100, 116, 139)
				doc.SetXY(hx, 9.5)
				doc.CellFormat(hw, 5, lines[0], "", 0, "L", false, 0, "")
			} else {
				doc.SetFont(fontFamilySans, "B", 8.5)
				doc.SetTextColor(17, 32, 52)
				doc.SetXY(hx, 7.2)
				doc.CellFormat(hw, 4.5, lines[0], "", 0, "L", false, 0, "")

				sub := strings.Join(lines[1:], "  |  ")
				doc.SetFont(fontFamilySans, "", 7.8)
				doc.SetTextColor(100, 116, 139)
				doc.SetXY(hx, 12.2)
				doc.CellFormat(hw, 4.5, sub, "", 0, "L", false, 0, "")
			}
		}
		doc.SetDrawColor(226, 232, 240)
		doc.SetLineWidth(0.2)
		doc.Line(pageMarginLeft, 19.5, pageWidthA4-pageMarginRight, 19.5)
		doc.SetY(pageMarginTop)
		if len(in.WaitingNotice) > 0 && !isRecordPage(pno) {
			drawWaitingWatermark(doc)
		}
	}, true)

	doc.SetFooterFunc(func() {
		pno := doc.PageNo()
		if isRecordPage(pno) {
			doc.SetDrawColor(226, 232, 240)
			doc.SetLineWidth(0.2)
			doc.Line(pageMarginLeft, pageHeightA4-19, pageWidthA4-pageMarginRight, pageHeightA4-19)
			doc.SetFont(fontFamilySans, "", 8.5)
			doc.SetTextColor(100, 116, 139)
			doc.SetXY(pageMarginLeft, pageHeightA4-16)
			doc.CellFormat(contentWidthA4, 5, fmt.Sprintf("Signing.co.za  |  Signing record  |  Page %d of {nb}", pno), "", 0, "C", false, 0, "")
			return
		}
		dIdx, ok := pageDocIdx[pno]
		if !ok {
			dIdx = nextDocIdx
		}
		doc.SetDrawColor(226, 232, 240)
		doc.SetLineWidth(0.2)
		plan := planFor(dIdx)
		doc.Line(pageMarginLeft, plan.ruleY, pageWidthA4-pageMarginRight, plan.ruleY)

		stamp, corner := shouldStampInitials(dIdx, pno)
		if stamp && (corner == "bottom-left" || corner == "bottom-right") {
			drawCornerInitialsFor(corner, compInitForDoc(dIdx))
		}
		if in.MarkLayout && dIdx >= 0 && dIdx < len(in.Documents) {
			drawFooterMarks(doc, in, in.Documents[dIdx], markImgs, clientInitImgs, pageInitImg, compSigImg, compInitForDoc(dIdx), plan)
		}

		rawFooter := ""
		if dIdx >= 0 && dIdx < len(docMeta) {
			rawFooter = docMeta[dIdx].footerText
		}
		footerLabel := formatFooterText(rawFooter, pno)
		fx := pageMarginLeft
		fw := contentWidthA4
		align := "C"
		if stamp && corner == "bottom-left" {
			fx = pageMarginLeft + 50
			fw = contentWidthA4 - 50
			align = "R"
		} else if stamp && corner == "bottom-right" {
			fw = contentWidthA4 - 50
			align = "L"
		}
		if dIdx >= 0 && dIdx < len(docMeta) && docMeta[dIdx].footerPic != nil && fw > 16 {
			bp := docMeta[dIdx].footerPic
			maxH := 9.0
			maxW := fw * float64(bp.widthPct) / 100
			if maxW > 36 {
				maxW = 36
			}
			if maxW > fw*0.32 {
				maxW = fw * 0.32
			}
			if maxW < 8 {
				maxW = 8
			}
			pw := maxW
			ph := pw * float64(bp.imgH) / float64(bp.imgW)
			if ph > maxH {
				ph = maxH
				pw = ph * float64(bp.imgW) / float64(bp.imgH)
			}
			py := plan.ruleY + 1.5
			px := fx
			switch bp.align {
			case "right":
				px = fx + fw - pw
				fw -= pw + 3
				if align == "C" {
					align = "L"
				}
			default:
				fx += pw + 3
				fw -= pw + 3
				if align == "C" {
					align = "R"
				}
			}
			opts := fpdf.ImageOptions{ImageType: bp.format, ReadDpi: false}
			doc.ImageOptions(bp.name, px, py, pw, ph, false, opts, 0, "")
			if in.drawnPics != nil {
				*in.drawnPics = append(*in.drawnPics, drawnPicture{
					page: pno, x: px, y: py, w: pw, h: ph, id: bp.id,
				})
			}
		}
		doc.SetFont(fontFamilySans, "", footerFontSize)
		doc.SetTextColor(100, 116, 139)
		if footerFitsOneLine(doc, footerLabel, align, fx, fw) {
			// Same placement as before for footers that fit on one line.
			doc.SetXY(fx, footerTextY)
			doc.CellFormat(fw, 5, footerLabel, "", 0, align, false, 0, "")
			return
		}
		doc.SetFont(fontFamilySans, "", plan.fontSize)
		lines := wrapFooterText(doc, footerLabel, fw-2*doc.GetCellMargin())
		for i, ln := range lines {
			doc.SetXY(fx, plan.firstTop+float64(i)*plan.lineH)
			doc.CellFormat(fw, plan.lineH, ln, "", 0, align, false, 0, "")
		}
	})

	ranges := make([]docPageRange, len(in.Documents))
	companySigRendered := false
	type deferredPlacedMark struct {
		page int
		fid  string
		x, y float64
		draw func(fid string, x, y float64)
	}
	var deferredPlaced []deferredPlacedMark

	for idx, d := range in.Documents {
		deferredPlaced = nil
		nextDocIdx = idx
		if perDocCompany {
			companySigRendered = false
			in.CompanySign, compSigImg, compInitImg = packageCompanySign, packageCompSigImg, packageCompInitImg
			if d.CompanySignSet {
				in.CompanySign, compSigImg, compInitImg = d.CompanySign, nil, nil
				_, compSigImg, compInitImg = decodeCompanyImages(d.CompanySign, idx)
				if compSigImg != nil {
					registerImg(*compSigImg)
				}
				if compInitImg != nil {
					registerImg(*compInitImg)
				}
			}
		}
		bodyBreak := planFor(idx).breakAt
		doc.SetAutoPageBreak(true, pageHeightA4-bodyBreak)
		doc.AddPage()
		startPage := doc.PageNo()

		// Waiting copy notice, at the top of every document.
		if len(in.WaitingNotice) > 0 {
			drawWaitingNotice(doc, in.WaitingNotice)
		}

		// Document title banner.
		docTitle := strings.TrimSpace(d.Title)
		if docTitle == "" {
			docTitle = title
		}
		doc.SetFont(fontFamilySans, "B", 15)
		doc.SetTextColor(17, 32, 52)
		doc.SetX(pageMarginLeft)
		doc.MultiCell(contentWidthA4, 7.2, docTitle, "", "L", false)
		doc.Ln(2.5)

		// Prepare field lookup maps for ALL fields (including signature & initials) so
		// {{id}}, [[id]], and data-field/data-field-id markers all render inline cleanly.
		fieldsByID := map[string]store.Field{}
		fieldLabels := map[string]string{}
		fieldVals := map[string]string{}
		for _, f := range d.Fields {
			fieldsByID[f.ID] = f
			lbl := f.Label
			if lbl == "" {
				lbl = f.Type
			}
			fieldLabels[f.ID] = lbl
			if f.Type != store.FieldSignature && f.Type != store.FieldInitials {
				fieldVals[f.ID] = resolveFieldDisplayValue(f, in.Values, in.SigningDate)
			}
		}
		// Body codes whose text block is in another agreement of the same
		// package show that block's value, the same way the header and footer
		// do, instead of the raw code. Signature and initials blocks from
		// another agreement are not shared into the body.
		for _, f := range in.PackageHeaderFooterFields {
			if _, ok := fieldsByID[f.ID]; ok {
				continue
			}
			if f.Type == store.FieldSignature || f.Type == store.FieldInitials {
				continue
			}
			fieldsByID[f.ID] = f
			lbl := f.Label
			if lbl == "" {
				lbl = f.Type
			}
			fieldLabels[f.ID] = lbl
			fieldVals[f.ID] = resolveFieldDisplayValue(f, in.Values, in.SigningDate)
		}

		docClientCount := store.EffectiveClientCount(d.ClientCount)
		for _, ff := range d.Fields {
			if ci := store.PartyClientIndex(ff.Party); ci > docClientCount {
				docClientCount = ci
			}
		}
		clientLabelForField := func(f store.Field) string {
			cIdx := store.PartyClientIndex(f.Party)
			if docClientCount <= 1 && cIdx <= 1 {
				return "Client"
			}
			roles := d.ClientRoles
			if len(roles) == 0 {
				roles = in.ClientRoles
			}
			return store.ClientRoleLabel(cIdx, roles)
		}
		clientNameForField := func(f store.Field, m MarkAsset) string {
			if strings.TrimSpace(m.SignerName) != "" {
				return m.SignerName
			}
			cIdx := store.PartyClientIndex(f.Party)
			if in.ClientNames != nil && strings.TrimSpace(in.ClientNames[cIdx]) != "" {
				return in.ClientNames[cIdx]
			}
			if cIdx <= 1 && strings.TrimSpace(in.ClientName) != "" {
				return in.ClientName
			}
			return clientLabelForField(f)
		}

		drawMarkForField := func(f store.Field) {
			if strings.EqualFold(f.Party, "company") {
				if in.CompanySign != nil && compSigImg != nil {
					drawCompanyMarkBox(doc, f, in.BusinessName, *in.CompanySign, *compSigImg, compInitImg, bodyBreak, in.MarkLayout)
					if f.Type == store.FieldSignature {
						companySigRendered = true
					}
				} else {
					drawEmptyMarkBox(doc, f, "Company "+f.Type, bodyBreak, in.MarkLayout)
				}
				return
			}
			if m, ok := in.Marks[f.ID]; ok {
				if di, okImg := markImgs[f.ID]; okImg {
					drawClientMarkBox(doc, f, m, di, clientNameForField(f, m), bodyBreak, in.MarkLayout, in.FloatMarks)
					return
				}
			}
			drawEmptyMarkBox(doc, f, clientLabelForField(f)+" "+f.Type, bodyBreak, in.MarkLayout)
		}

		hr := &htmlRenderer{
			breaks:               in.breaks,
			cellBlocksOnNewLines: in.CellBlocksOnNewLines || in.CellListMarkers,
			keepIndent:           in.KeepIndent,
			cellListMarkers:      in.CellListMarkers,
			drawPictures:         in.DrawPictures,
			pictures:             pictureMap(d.Pictures),
			drawnPics:            in.drawnPics,
			doc:                  doc,
			docTitle:             docTitle,
			fieldsByID:           fieldsByID,
			fieldLabels:          fieldLabels,
			fieldValues:          fieldVals,
			renderedInline:       map[string]bool{},
			markLayout: in.MarkLayout,
			floatMarks: in.FloatMarks,
			drawInlineMark: func(fid string) {
				if f, ok := fieldsByID[fid]; ok {
					drawMarkForField(f)
				}
			},
			drawPlacedMark: func(fid string, x, y float64) {
				f, ok := fieldsByID[fid]
				if !ok {
					return
				}
				w, h := MarkSizeMm(f.Type, false)
				x, y = clampBox(x, y, w, h, pageMarginLeft, pageMarginTop, pageWidthA4-pageMarginRight, bodyBreak)
				deferredPlaced = append(deferredPlaced, deferredPlacedMark{page: doc.PageNo(), fid: fid, x: x, y: y})
				if strings.EqualFold(f.Party, "company") && f.Type == store.FieldSignature && in.CompanySign != nil && compSigImg != nil {
					companySigRendered = true
				}
			},
			estimateMarkBoxHeight: func(fid string) float64 {
				f, ok := fieldsByID[fid]
				if !ok {
					return 25.5
				}
				if in.MarkLayout {
					_, h := MarkSizeMm(f.Type, false)
					return h + 2.5
				}
				if strings.EqualFold(f.Party, "company") {
					if in.CompanySign != nil && compSigImg != nil {
						return 28.5
					}
					if f.Type == store.FieldInitials {
						return 15.5
					}
					return 18.5
				}
				if _, ok := in.Marks[f.ID]; ok {
					if f.Type == store.FieldInitials {
						return 20.0
					}
					return 25.5
				}
				if f.Type == store.FieldInitials {
					return 15.5
				}
				return 18.5
			},
			drawCellMark: func(fid string, cx, cy, cw, ch float64) {
				f, ok := fieldsByID[fid]
				if !ok {
					return
				}
				if strings.EqualFold(f.Party, "company") {
					if in.CompanySign != nil && compSigImg != nil {
						img := *compSigImg
						if f.Type == store.FieldInitials && compInitImg != nil {
							img = *compInitImg
						}
						drawMarkInCell(doc, f, img, in.CompanySign.SignerName, cx, cy, cw, ch)
						if f.Type == store.FieldSignature {
							companySigRendered = true
						}
						return
					}
					drawEmptyMarkInCell(doc, f, cx, cy, cw, ch)
					return
				}
				if m, ok := in.Marks[f.ID]; ok {
					if di, okImg := markImgs[f.ID]; okImg {
						signer := clientNameForField(f, m)
						drawMarkInCell(doc, f, di, signer, cx, cy, cw, ch)
						return
					}
				}
				drawEmptyMarkInCell(doc, f, cx, cy, cw, ch)
			},
			leftMargin:   pageMarginLeft,
			rightMargin:  pageMarginRight,
			contentWidth: contentWidthA4,
			breakTrigger: bodyBreak,
		}

		bodyHTML := d.BodyHTML
		if strings.TrimSpace(bodyHTML) == "" {
			bodyHTML = "<p>This document is ready for review and signature.</p>"
		}
		if err := hr.renderBody(bodyHTML); err != nil {
			return nil, nil, 0, err
		}

		// Render only fields and marks that had NO marker in bodyHtml.
		var remainingFields []store.Field
		var remainingMarks []store.Field
		for _, f := range d.Fields {
			if hr.renderedInline[f.ID] {
				continue
			}
			if f.Type == store.FieldSignature || f.Type == store.FieldInitials {
				remainingMarks = append(remainingMarks, f)
				continue
			}
			remainingFields = append(remainingFields, f)
		}

		if len(remainingFields) > 0 {
			drawFieldsTable(hr, remainingFields, in.Values, in.SigningDate)
		}

		if len(remainingMarks) > 0 {
			firstBoxH := 23.0
			if remainingMarks[0].Type == store.FieldInitials {
				firstBoxH = 17.0
			}
			if doc.GetY()+11+firstBoxH > bodyBreak {
				doc.AddPage()
			}
			doc.Ln(2.5)
			doc.SetFont(fontFamilySans, "B", 11.5)
			doc.SetTextColor(17, 32, 52)
			doc.SetX(pageMarginLeft)
			doc.CellFormat(contentWidthA4, 6.5, "Signatures and initials", "", 1, "L", false, 0, "")
			doc.Ln(1.5)

			for _, f := range remainingMarks {
				drawMarkForField(f)
			}
		}

		if in.MarkLayout {
			for _, fid := range FooterMarkIDs(d.FooterHTML, d.Fields) {
				hr.renderedInline[fid] = true
			}
		}

		// On the final document, if company auto-signed or countersigned and no
		// explicit company signature field already placed the specimen, draw the
		// company countersignature block here.
		if (perDocCompany || idx == len(in.Documents)-1) && in.CompanySign != nil && compSigImg != nil && !companySigRendered {
			drawCompanyCountersignBlock(doc, in.BusinessName, *in.CompanySign, *compSigImg, bodyBreak)
			companySigRendered = true
		}

		if len(deferredPlaced) > 0 {
			curPage := doc.PageNo()
			savedX, savedY := doc.GetX(), doc.GetY()
			for _, item := range deferredPlaced {
				f, ok := fieldsByID[item.fid]
				if !ok {
					continue
				}
				doc.SetPage(item.page)
				w, h := MarkSizeMm(f.Type, false)
				drawPlacedMarkBox(doc, f, in, markImgs, compSigImg, compInitImg, clientNameForField, item.x, item.y, w, h)
			}
			doc.SetPage(curPage)
			doc.SetXY(savedX, savedY)
		}

		ranges[idx] = docPageRange{start: startPage, end: doc.PageNo()}
	}

	agreementPages := doc.PageNo()

	// Append the Signing Record as the LAST page(s) when requested.
	if in.IncludeRecord != nil {
		doc.SetAutoPageBreak(true, pageMarginBottom)
		rec := *in.IncludeRecord
		if knownAgreementPages > 0 {
			rec.PageCount = knownAgreementPages
		} else {
			rec.PageCount = agreementPages
		}
		if rec.CompanySign == nil {
			rec.CompanySign = in.CompanySign
		}
		mergedLabels := map[string]string{}
		for _, docIn := range in.Documents {
			for _, f := range docIn.Fields {
				if lbl := strings.TrimSpace(f.Label); lbl != "" {
					mergedLabels[f.ID] = lbl
				}
			}
		}
		for k, v := range rec.FieldLabels {
			if strings.TrimSpace(v) != "" {
				mergedLabels[k] = v
			}
		}
		rec.FieldLabels = mergedLabels
		// Set signingRecordStartPage BEFORE AddPage() so the previous page's FooterFunc()
		// still sees pageNo < signingRecordStartPage and renders the document footer + initials!
		signingRecordStartPage = agreementPages + 1
		drawSigningRecordPages(doc, rec)
	}

	if err := doc.Error(); err != nil {
		return nil, nil, 0, fmt.Errorf("PDF generation failed: %w", err)
	}
	var buf bytes.Buffer
	if err := doc.Output(&buf); err != nil {
		return nil, nil, 0, fmt.Errorf("PDF output failed: %w", err)
	}
	return buf.Bytes(), ranges, agreementPages, nil
}

func formatFooterText(raw string, pageNo int) string {
	pageLabel := fmt.Sprintf("Page %d of {nb}", pageNo)
	s := strings.TrimSpace(raw)
	if s == "" {
		return "Signing.co.za  |  " + pageLabel
	}
	if strings.Contains(s, "Page X of Y") {
		return strings.ReplaceAll(s, "Page X of Y", pageLabel)
	}
	if strings.Contains(s, "{nb}") {
		return s
	}
	return s + "  |  " + pageLabel
}

var sastZone = time.FixedZone("SAST", 2*60*60)

func formatSAST(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.In(sastZone).Format("2 January 2006, 15:04 SAST")
}

func formatSASTShort(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.In(sastZone).Format("2006-01-02 15:04 SAST")
}

func formatHumanDate(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	for _, layout := range []string{"2006-01-02", "2006/01/02", time.RFC3339} {
		if parsed, err := time.Parse(layout, s); err == nil {
			return parsed.Format("2 January 2006")
		}
	}
	return s
}

func resolveFieldDisplayValue(f store.Field, values map[string]store.FieldValue, signingDate time.Time) string {
	val := ""
	if values != nil {
		val = strings.TrimSpace(values[f.ID].Value)
	}
	if f.Type == "date" {
		if val == "" && f.AutoFillSigningDate && !signingDate.IsZero() {
			return signingDate.In(sastZone).Format("2 January 2006")
		}
		return formatHumanDate(val)
	}
	if f.Type == "checkbox" {
		switch strings.ToLower(val) {
		case "true", "yes", "1", "checked", "on":
			return "[X] Yes"
		case "":
			return "[ ] No"
		default:
			return "[ ] " + val
		}
	}
	return val
}

func drawFieldsTable(hr *htmlRenderer, fields []store.Field, values map[string]store.FieldValue, signingDate time.Time) {
	doc := hr.doc
	if doc.GetY()+18 > hr.breakTrigger {
		doc.AddPage()
	}
	doc.Ln(2.5)
	doc.SetFont(fontFamilySans, "B", 11.5)
	doc.SetTextColor(17, 32, 52)
	doc.SetX(pageMarginLeft)
	doc.CellFormat(contentWidthA4, 6.5, "Completed details", "", 1, "L", false, 0, "")
	doc.Ln(1.5)

	labelW := 56.0
	valueW := contentWidthA4 - labelW
	const padX = 2.5
	const padY = 2.0
	const lineH = 4.8

	lblStyle := textStyle{bold: true, size: 9.5, r: 17, g: 32, b: 52}
	valStyle := textStyle{size: 9.5, r: 31, g: 42, b: 58}
	emptyStyle := textStyle{italic: true, size: 9.2, r: 100, g: 116, b: 139}

	for _, f := range fields {
		lbl := f.Label
		if lbl == "" {
			lbl = f.Type
		}
		val := resolveFieldDisplayValue(f, values, signingDate)
		lblLines := hr.wrapRuns([]textRun{{text: lbl, style: lblStyle}}, labelW-2*padX)
		var valLines [][]textRun
		if val == "" {
			valLines = hr.wrapRuns([]textRun{{text: "____________________", style: emptyStyle}}, valueW-2*padX)
		} else {
			valLines = hr.wrapRuns([]textRun{{text: val, style: valStyle}}, valueW-2*padX)
		}
		maxLines := len(lblLines)
		if len(valLines) > maxLines {
			maxLines = len(valLines)
		}
		if maxLines < 1 {
			maxLines = 1
		}
		rowH := float64(maxLines)*lineH + 2*padY
		if doc.GetY()+rowH > hr.breakTrigger {
			doc.AddPage()
		}
		y := doc.GetY()
		doc.SetDrawColor(203, 213, 225)
		doc.SetFillColor(248, 250, 252)
		doc.SetLineWidth(0.2)
		doc.Rect(pageMarginLeft, y, labelW, rowH, "DF")
		doc.Rect(pageMarginLeft+labelW, y, valueW, rowH, "D")

		cy := y + padY
		for _, ln := range lblLines {
			hr.drawLineRuns(ln, pageMarginLeft+padX, cy, lineH)
			cy += lineH
		}
		cy = y + padY
		for _, ln := range valLines {
			hr.drawLineRuns(ln, pageMarginLeft+labelW+padX, cy, lineH)
			cy += lineH
		}
		doc.SetXY(pageMarginLeft, y+rowH)
	}
	doc.Ln(2)
}

func drawClientMarkBox(doc *fpdf.Fpdf, f store.Field, m MarkAsset, img decodedImage, fallbackName string, breakY float64, layout bool, cleanMeta bool) {
	boxH := 23.0
	boxW := contentWidthA4
	if f.Type == store.FieldInitials {
		boxH = 17.5
	}
	if layout {
		boxW, boxH = MarkSizeMm(f.Type, false)
	}
	if doc.GetY()+boxH+2.5 > breakY {
		doc.AddPage()
	}
	y := doc.GetY()
	doc.SetDrawColor(203, 213, 225)
	doc.SetFillColor(248, 250, 252)
	doc.SetLineWidth(0.25)
	doc.Rect(pageMarginLeft, y, boxW, boxH, "DF")

	label := f.Label
	if label == "" {
		label = strings.ToUpper(f.Type[:1]) + f.Type[1:]
	}
	doc.SetFont(fontFamilySans, "B", 9)
	doc.SetTextColor(17, 32, 52)
	doc.SetXY(pageMarginLeft+3, y+1.8)
	doc.CellFormat(boxW-6, 4.2, label, "", 0, "L", false, 0, "")

	imgW := 68.0
	if f.Type == store.FieldInitials {
		imgW = 32.0
	}
	if layout {
		imgW = boxW - 6
	}
	if cleanMeta && layout {
		placeImageFit(doc, img, pageMarginLeft+2, y+5.2, boxW-4, boxH-10)
	} else {
		placeImageFit(doc, img, pageMarginLeft+3, y+6.2, imgW, boxH-8.0)
	}

	metaX := pageMarginLeft + 80
	metaW := contentWidthA4 - 83
	if layout {
		metaX = pageMarginLeft + 3
		metaW = boxW - 6
	}
	signer := m.SignerName
	if signer == "" {
		signer = fallbackName
	}
	if signer == "" {
		signer = "Client"
	}
	doc.SetFont(fontFamilySans, "", 8.0)
	doc.SetTextColor(71, 85, 105)
	if cleanMeta && layout {
		line := "Signed by: " + signer
		if f.Type == store.FieldInitials {
			line = "Initialled by: " + signer
		}
		doc.SetFont(fontFamilySans, "", 7)
		doc.SetXY(pageMarginLeft+2, y+boxH-4.2)
		doc.CellFormat(boxW-4, 3.2, line, "", 0, "L", false, 0, "")
		doc.SetXY(pageMarginLeft, y+boxH+2.5)
		return
	}
	if f.Type == store.FieldInitials {
		doc.SetXY(metaX, y+5.8)
		doc.CellFormat(metaW, 4.0, "Initialled by: "+signer+" ("+formatMethod(m.Method)+")", "", 1, "L", false, 0, "")
		if !m.AppliedAt.IsZero() {
			doc.SetX(metaX)
			doc.CellFormat(metaW, 4.0, "Applied: "+formatSAST(m.AppliedAt), "", 1, "L", false, 0, "")
		}
	} else {
		doc.SetXY(metaX, y+6.2)
		doc.CellFormat(metaW, 4.2, "Signed by: "+signer, "", 1, "L", false, 0, "")
		doc.SetX(metaX)
		doc.CellFormat(metaW, 4.2, "Method: "+formatMethod(m.Method), "", 1, "L", false, 0, "")
		if !m.AppliedAt.IsZero() {
			doc.SetX(metaX)
			doc.CellFormat(metaW, 4.2, "Applied: "+formatSAST(m.AppliedAt), "", 1, "L", false, 0, "")
		}
	}

	doc.SetXY(pageMarginLeft, y+boxH+2.5)
}

func drawCompanyMarkBox(doc *fpdf.Fpdf, f store.Field, bizName string, comp CompanySignAsset, sigImg decodedImage, iniImg *decodedImage, breakY float64, layout bool) {
	img := sigImg
	if f.Type == store.FieldInitials && iniImg != nil {
		img = *iniImg
	}
	label := f.Label
	if label == "" {
		label = "Company " + f.Type
	}
	if layout {
		w, h := MarkSizeMm(f.Type, false)
		if doc.GetY()+h+2.5 > breakY {
			doc.AddPage()
		}
		y := doc.GetY()
		doc.SetDrawColor(1, 125, 71)
		doc.SetFillColor(248, 250, 252)
		doc.SetLineWidth(0.3)
		doc.Rect(pageMarginLeft, y, w, h, "DF")
		doc.SetFont(fontFamilySans, "B", 8.0)
		doc.SetTextColor(17, 32, 52)
		doc.SetXY(pageMarginLeft+2, y+1.4)
		doc.CellFormat(w-4, 3.6, label, "", 0, "L", false, 0, "")
		placeImageFit(doc, img, pageMarginLeft+2, y+5.2, w-4, h-10)
		if comp.SignerName != "" {
			doc.SetFont(fontFamilySans, "", 7)
			doc.SetTextColor(71, 85, 105)
			doc.SetXY(pageMarginLeft+2, y+h-4.2)
			doc.CellFormat(w-4, 3.2, "Signed by: "+comp.SignerName, "", 0, "L", false, 0, "")
		}
		doc.SetXY(pageMarginLeft, y+h+2.5)
		return
	}
	drawCompanyBoxInternal(doc, label, bizName, comp, img, breakY)
}

func drawCompanyCountersignBlock(doc *fpdf.Fpdf, bizName string, comp CompanySignAsset, sigImg decodedImage, breakY float64) {
	if doc.GetY()+36 > breakY {
		doc.AddPage()
	}
	doc.Ln(2.5)
	doc.SetFont(fontFamilySans, "B", 11.5)
	doc.SetTextColor(17, 32, 52)
	doc.SetX(pageMarginLeft)
	doc.CellFormat(contentWidthA4, 6.5, "Company countersignature", "", 1, "L", false, 0, "")
	doc.Ln(1.5)
	drawCompanyBoxInternal(doc, "Authorised company signature", bizName, comp, sigImg, breakY)
}

func drawCompanyBoxInternal(doc *fpdf.Fpdf, heading, bizName string, comp CompanySignAsset, img decodedImage, breakY float64) {
	const boxH = 26.0
	if doc.GetY()+boxH+2.5 > breakY {
		doc.AddPage()
	}
	y := doc.GetY()
	doc.SetDrawColor(1, 125, 71)
	doc.SetFillColor(248, 250, 252)
	doc.SetLineWidth(0.3)
	doc.Rect(pageMarginLeft, y, contentWidthA4, boxH, "DF")

	doc.SetFont(fontFamilySans, "B", 9.0)
	doc.SetTextColor(17, 32, 52)
	doc.SetXY(pageMarginLeft+3, y+1.8)
	doc.CellFormat(contentWidthA4-6, 4.2, heading, "", 0, "L", false, 0, "")

	placeImageFit(doc, img, pageMarginLeft+3, y+6.4, 68, boxH-8.4)

	metaX := pageMarginLeft + 80
	metaW := contentWidthA4 - 83
	doc.SetFont(fontFamilySans, "", 8.0)
	doc.SetTextColor(71, 85, 105)
	doc.SetXY(metaX, y+6.0)
	if bizName != "" {
		doc.CellFormat(metaW, 4.0, "Company: "+bizName, "", 1, "L", false, 0, "")
		doc.SetX(metaX)
	}
	signerLine := comp.SignerName
	if comp.SignerTitle != "" {
		signerLine += " (" + comp.SignerTitle + ")"
	}
	doc.CellFormat(metaW, 4.0, "Signed by: "+signerLine, "", 1, "L", false, 0, "")
	doc.SetX(metaX)
	actionLabel := "Countersigned"
	if comp.Action == "auto_signed" {
		actionLabel = "Auto-signed"
	}
	doc.CellFormat(metaW, 4.0, fmt.Sprintf("Method: %s (Specimen v%d)", actionLabel, comp.SpecimenVersion), "", 1, "L", false, 0, "")
	if !comp.SignedAt.IsZero() {
		doc.SetX(metaX)
		doc.CellFormat(metaW, 4.0, "Applied: "+formatSAST(comp.SignedAt), "", 1, "L", false, 0, "")
	}

	doc.SetXY(pageMarginLeft, y+boxH+2.5)
}

func drawEmptyMarkBox(doc *fpdf.Fpdf, f store.Field, fallbackLabel string, breakY float64, layout bool) {
	boxH := 16.0
	boxW := contentWidthA4
	if f.Type == store.FieldInitials {
		boxH = 13.0
	}
	if layout {
		boxW, boxH = MarkSizeMm(f.Type, false)
	}
	if doc.GetY()+boxH+2.5 > breakY {
		doc.AddPage()
	}
	y := doc.GetY()
	doc.SetDrawColor(203, 213, 225)
	doc.SetLineWidth(0.2)
	doc.Rect(pageMarginLeft, y, boxW, boxH, "D")

	label := f.Label
	if label == "" {
		label = fallbackLabel
	}
	doc.SetFont(fontFamilySans, "B", 8.8)
	doc.SetTextColor(17, 32, 52)
	doc.SetXY(pageMarginLeft+3, y+1.8)
	doc.CellFormat(boxW-6, 4.0, label, "", 0, "L", false, 0, "")

	doc.SetFont(fontFamilySans, "I", 8.2)
	doc.SetTextColor(148, 163, 184)
	doc.SetXY(pageMarginLeft+3, y+boxH-6.5)
	await := "Awaiting " + f.Type
	if !layout {
		await += ":  ________________________________________"
	}
	doc.CellFormat(boxW-6, 4.5, await, "", 0, "L", false, 0, "")

	doc.SetXY(pageMarginLeft, y+boxH+2.5)
}

func drawMarkInCell(doc *fpdf.Fpdf, f store.Field, img decodedImage, signer string, x, y, w, h float64) {
	label := f.Label
	if label == "" {
		label = strings.ToUpper(f.Type[:1]) + f.Type[1:]
	}
	doc.SetFont(fontFamilySans, "B", 7.2)
	doc.SetTextColor(100, 116, 139)
	doc.SetXY(x, y)
	doc.CellFormat(w, 3.4, label, "", 0, "L", false, 0, "")

	imgH := h - 6.8
	if imgH < 6 {
		imgH = 6
	}
	placeImageFit(doc, img, x, y+3.5, w, imgH)

	if signer != "" {
		doc.SetFont(fontFamilySans, "", 6.8)
		doc.SetTextColor(100, 116, 139)
		doc.SetXY(x, y+h-3.2)
		doc.CellFormat(w, 3.0, signer, "", 0, "L", false, 0, "")
	}
}

func drawEmptyMarkInCell(doc *fpdf.Fpdf, f store.Field, x, y, w, h float64) {
	label := f.Label
	if label == "" {
		label = strings.ToUpper(f.Type[:1]) + f.Type[1:]
	}
	doc.SetFont(fontFamilySans, "B", 7.2)
	doc.SetTextColor(100, 116, 139)
	doc.SetXY(x, y)
	doc.CellFormat(w, 3.4, label, "", 0, "L", false, 0, "")

	doc.SetDrawColor(203, 213, 225)
	doc.SetLineWidth(0.2)
	lineY := y + h - 4.0
	doc.Line(x, lineY, x+w, lineY)

	doc.SetFont(fontFamilySans, "I", 6.8)
	doc.SetTextColor(148, 163, 184)
	doc.SetXY(x, lineY+0.6)
	doc.CellFormat(w, 3.0, "Awaiting "+f.Type, "", 0, "L", false, 0, "")
}

func placeImageFit(doc *fpdf.Fpdf, img decodedImage, x, y, maxW, maxH float64) {
	if img.w <= 0 || img.h <= 0 || maxW <= 0 || maxH <= 0 {
		return
	}
	ratio := float64(img.w) / float64(img.h)
	w := maxW
	h := w / ratio
	if h > maxH {
		h = maxH
		w = h * ratio
	}
	dy := y + (maxH-h)/2
	opts := fpdf.ImageOptions{ImageType: img.format, ReadDpi: false}
	doc.ImageOptions(img.name, x, dy, w, h, false, opts, 0, "")
}

func formatMethod(method string) string {
	switch strings.ToLower(strings.TrimSpace(method)) {
	case "draw", "drawn":
		return "Drawn on screen"
	case "upload", "uploaded":
		return "Uploaded image"
	case "typed":
		return "Typed"
	default:
		return method
	}
}

func formatAuditAction(e store.AuditEvent) string {
	switch strings.ToLower(strings.TrimSpace(e.Action)) {
	case "drafted":
		return "Draft created"
	case "sent":
		return "Sent for signing"
	case "resent":
		return "Resent signing link"
	case "viewed":
		if strings.EqualFold(e.ActorType, "member") {
			return "Opened in the dashboard"
		}
		return "Opened signing link"
	case "viewed_dashboard":
		return "Opened in the dashboard"
	case "downloaded_sent_pdf":
		return "Opened the PDF"
	case "downloaded":
		return "Downloaded PDF"
	case "consented":
		return "Agreed to sign electronically"
	case "field_filled":
		return "Filled in"
	case "signed_box":
		return "Signed"
	case "signed_box_bulk":
		return "Signed remaining boxes"
	case "initialled_box":
		return "Initialled"
	case "initialled_box_bulk":
		return "Initialled remaining boxes"
	case "client_completed":
		return "Client finished signing"
	case "auto_signed":
		return "Company auto-signed"
	case "countersigned":
		return "Company countersigned"
	case "sealed":
		return "Finished PDF created"
	case "declined":
		return "Declined"
	case "deleted":
		return "Moved to trash"
	case "restored":
		return "Restored from trash"
	default:
		s := strings.ReplaceAll(strings.TrimSpace(e.Action), "_", " ")
		if s == "" {
			return ""
		}
		return strings.ToUpper(s[:1]) + s[1:]
	}
}

func formatAuditState(state string) string {
	switch strings.ToLower(strings.TrimSpace(state)) {
	case "draft":
		return "Draft"
	case "sent":
		return "Sent"
	case "half_signed", "half-signed":
		return "In progress"
	case "pending_review":
		return "Awaiting company"
	case "signed":
		return "Signed"
	case "declined":
		return "Declined"
	default:
		return state
	}
}

func drawSigningRecordPages(doc *fpdf.Fpdf, in LastPageInput) {
	doc.AddPage()

	// Top Ink Navy banner + Seal Green accent bar.
	doc.SetFillColor(17, 32, 52)
	doc.Rect(0, 0, pageWidthA4, 26, "F")
	doc.SetFillColor(1, 125, 71)
	doc.Rect(0, 26, pageWidthA4, 2, "F")

	doc.SetTextColor(255, 255, 255)
	doc.SetFont(fontFamilySans, "B", 16)
	doc.SetXY(pageMarginLeft, 7)
	doc.CellFormat(100, 7, "Signing.co.za", "", 0, "L", false, 0, "")
	doc.SetFont(fontFamilySans, "", 10)
	doc.SetXY(pageMarginLeft, 15)
	doc.CellFormat(140, 5, "Signing record", "", 0, "L", false, 0, "")

	doc.SetY(34)

	var metaRows [][2]string
	if strings.TrimSpace(in.AgreementName) != "" {
		agLabel := strings.TrimSpace(in.AgreementName)
		if in.AgreementNum > 0 && in.AgreementTotal > 1 {
			agLabel = fmt.Sprintf("%s (Agreement %d of %d)", agLabel, in.AgreementNum, in.AgreementTotal)
		}
		metaRows = [][2]string{
			{"Business", in.BusinessName},
			{"Agreement", agLabel},
			{"Package", in.PackageName},
			{"Package ID", in.PackageID},
			{"Signed at", formatSAST(in.SignedAt)},
			{"Agreement pages", fmt.Sprintf("%d", in.PageCount)},
			{"Audit events", fmt.Sprintf("%d", len(in.Events))},
		}
		if len(in.Signers) > 0 {
			var parts []string
			for _, sg := range in.Signers {
				entry := strings.TrimSpace(sg.Name)
				if entry == "" {
					entry = "Signer"
				}
				if strings.TrimSpace(sg.Role) != "" {
					entry += " (" + strings.TrimSpace(sg.Role) + ")"
				}
				parts = append(parts, entry)
			}
			metaRows = append(metaRows, [2]string{"Signers", strings.Join(parts, "; ")})
		} else if len(in.Clients) == 1 {
			metaRows = append(metaRows, [2]string{"Client", in.Clients[0]})
		} else if len(in.Clients) > 1 {
			metaRows = append(metaRows, [2]string{"Clients", strings.Join(in.Clients, "; ")})
		}
		if len(in.Signers) == 0 && in.CompanySign != nil {
			act := "Countersigned"
			if in.CompanySign.Action == "auto_signed" {
				act = "Auto-signed"
			}
			cs := fmt.Sprintf("%s (%s, %s, Specimen v%d)", in.CompanySign.SignerName, in.CompanySign.SignerTitle, act, in.CompanySign.SpecimenVersion)
			metaRows = append(metaRows, [2]string{"Company signer", cs})
		}
	} else {
		metaRows = [][2]string{
			{"Business", in.BusinessName},
			{"Document", in.PackageName},
			{"Package ID", in.PackageID},
			{"Signed at", formatSAST(in.SignedAt)},
			{"Agreement pages", fmt.Sprintf("%d", in.PageCount)},
			{"Audit events", fmt.Sprintf("%d", len(in.Events))},
		}
		if len(in.Clients) == 1 {
			metaRows = append(metaRows, [2]string{"Client", in.Clients[0]})
		} else if len(in.Clients) > 1 {
			metaRows = append(metaRows, [2]string{"Clients", strings.Join(in.Clients, "; ")})
		}
		if len(in.Signers) > 0 {
			// Several company signers signed different agreements.
			for _, sg := range in.Signers {
				if strings.HasPrefix(sg.Role, "Company:") {
					metaRows = append(metaRows, [2]string{"Company signer", strings.TrimSpace(sg.Name) + " (" + strings.TrimPrefix(sg.Role, "Company: ") + ")"})
				}
			}
		} else if in.CompanySign != nil {
			act := "Countersigned"
			if in.CompanySign.Action == "auto_signed" {
				act = "Auto-signed"
			}
			cs := fmt.Sprintf("%s (%s, %s, Specimen v%d)", in.CompanySign.SignerName, in.CompanySign.SignerTitle, act, in.CompanySign.SpecimenVersion)
			metaRows = append(metaRows, [2]string{"Company signer", cs})
		}
	}

	hr := &htmlRenderer{
		doc:          doc,
		leftMargin:   pageMarginLeft,
		rightMargin:  pageMarginRight,
		contentWidth: contentWidthA4,
		breakTrigger: breakTriggerA4,
	}

	lblW := 44.0
	valW := contentWidthA4 - lblW
	lblStyle := textStyle{bold: true, size: 9.2, r: 17, g: 32, b: 52}
	valStyle := textStyle{size: 9.2, r: 31, g: 42, b: 58}

	for _, mr := range metaRows {
		vLines := hr.wrapRuns([]textRun{{text: mr[1], style: valStyle}}, valW-5)
		if len(vLines) < 1 {
			vLines = [][]textRun{{}}
		}
		rowH := float64(len(vLines))*4.6 + 3.2
		y := doc.GetY()
		doc.SetDrawColor(203, 213, 225)
		doc.SetFillColor(248, 250, 252)
		doc.SetLineWidth(0.2)
		doc.Rect(pageMarginLeft, y, lblW, rowH, "DF")
		doc.Rect(pageMarginLeft+lblW, y, valW, rowH, "D")
		hr.drawLineRuns([]textRun{{text: mr[0], style: lblStyle}}, pageMarginLeft+2.5, y+1.6, 4.6)
		cy := y + 1.6
		for _, ln := range vLines {
			hr.drawLineRuns(ln, pageMarginLeft+lblW+2.5, cy, 4.6)
			cy += 4.6
		}
		doc.SetXY(pageMarginLeft, y+rowH)
	}

	// Clearly labelled SHA-256 of the document as sent (frozen.pdf).
	doc.Ln(4)
	y := doc.GetY()
	doc.SetDrawColor(203, 213, 225)
	doc.SetFillColor(248, 250, 252)
	doc.Rect(pageMarginLeft, y, contentWidthA4, 15, "DF")
	doc.SetFont(fontFamilySans, "B", 8.8)
	doc.SetTextColor(17, 32, 52)
	doc.SetXY(pageMarginLeft+3, y+2)
	hashHeading := "SHA-256 fingerprint of document as sent (frozen.pdf)"
	if strings.TrimSpace(in.AgreementName) != "" {
		hashHeading = "SHA-256 fingerprint of agreement as sent"
	}
	doc.CellFormat(contentWidthA4-6, 4.5, hashHeading, "", 1, "L", false, 0, "")
	doc.SetFont(fontFamilyMono, "", 8.2)
	doc.SetTextColor(31, 42, 58)
	doc.SetXY(pageMarginLeft+3, y+7.5)
	hashText := in.PDFHash
	if hashText == "" {
		hashText = "(not recorded)"
	}
	doc.CellFormat(contentWidthA4-6, 4.5, hashText, "", 1, "L", false, 0, "")
	doc.SetXY(pageMarginLeft, y+18.5)

	// Audit summary table.
	doc.SetFont(fontFamilySans, "B", 11)
	doc.SetTextColor(17, 32, 52)
	doc.SetX(pageMarginLeft)
	doc.CellFormat(contentWidthA4, 6, "Audit trail summary", "", 1, "L", false, 0, "")
	doc.Ln(1)

	cols := []float64{36, 36, 40, 24, 38}
	headers := []string{"Timestamp (SAST)", "Action", "Actor", "State", "Detail"}
	headStyle := textStyle{bold: true, size: 8.2, r: 17, g: 32, b: 52}
	cellStyle := textStyle{size: 8.0, r: 31, g: 42, b: 58}

	drawAuditHeader := func() {
		hy := doc.GetY()
		cx := pageMarginLeft
		for i, h := range headers {
			doc.SetDrawColor(203, 213, 225)
			doc.SetFillColor(241, 245, 249)
			doc.Rect(cx, hy, cols[i], 6.5, "DF")
			hr.drawLineRuns([]textRun{{text: h, style: headStyle}}, cx+1.5, hy+1.2, 4.2)
			cx += cols[i]
		}
		doc.SetXY(pageMarginLeft, hy+6.5)
	}

	drawAuditHeader()
	for _, e := range in.Events {
		actor := e.Name
		if e.Title != "" {
			actor += " (" + e.Title + ")"
		}
		if e.ViaAPI {
			actor += " via API"
		}
		vals := []string{
			formatSASTShort(e.CreatedAt),
			formatAuditAction(e),
			actor,
			formatAuditState(e.State),
			formatAuditDetail(e.Detail, in.FieldLabels),
		}
		wrapped := make([][][]textRun, len(cols))
		maxLines := 1
		for i, v := range vals {
			lns := hr.wrapRuns([]textRun{{text: v, style: cellStyle}}, cols[i]-3)
			if len(lns) < 1 {
				lns = [][]textRun{{}}
			}
			wrapped[i] = lns
			if len(lns) > maxLines {
				maxLines = len(lns)
			}
		}
		rowH := float64(maxLines)*4.0 + 2.4
		if doc.GetY()+rowH > breakTriggerA4 {
			doc.AddPage()
			doc.SetY(pageMarginTop)
			drawAuditHeader()
		}
		ry := doc.GetY()
		cx := pageMarginLeft
		for i := range cols {
			doc.SetDrawColor(203, 213, 225)
			doc.Rect(cx, ry, cols[i], rowH, "D")
			cy := ry + 1.2
			for _, ln := range wrapped[i] {
				hr.drawLineRuns(ln, cx+1.5, cy, 4.0)
				cy += 4.0
			}
			cx += cols[i]
		}
		doc.SetXY(pageMarginLeft, ry+rowH)
	}

	// Closing notice (exact wording preserved for clean rebase with feature/disable-account).
	doc.Ln(5)
	if doc.GetY()+14 > breakTriggerA4 {
		doc.AddPage()
		doc.SetY(pageMarginTop)
	}
	noticeStyle := textStyle{italic: true, size: 8.8, r: 71, g: 85, b: 105}
	hr.drawWrappedRuns([]textRun{{text: SigningRecordNotice, style: noticeStyle}}, pageMarginLeft, contentWidthA4, 4.6)
}

func AttachSignatureMarker(pdf []byte, signature []byte) []byte {
	marker := fmt.Sprintf("\n%%SIGNING-CO-ZA-SEAL %x\n", signature)
	return append(append([]byte{}, pdf...), []byte(marker)...)
}

func formatAuditDetail(detail string, fieldLabels map[string]string) string {
	d := strings.TrimSpace(detail)
	if d == "" || len(fieldLabels) == 0 {
		return detail
	}
	if lbl, ok := fieldLabels[d]; ok && strings.TrimSpace(lbl) != "" {
		return lbl
	}
	return detail
}

// WaitingNoticeLines is the plain wording printed on a copy made while the
// client has signed and the company has not signed yet.
var WaitingNoticeLines = []string{
	"NOT THE FINAL DOCUMENT",
	"The client has signed. The company has not signed yet.",
	"This copy shows what the client filled in and signed. It is not the final document.",
}

func drawWaitingNotice(doc *fpdf.Fpdf, lines []string) {
	if len(lines) == 0 {
		return
	}
	lineH := 5.0
	boxH := 4.0 + float64(len(lines))*lineH
	y := doc.GetY()
	doc.SetDrawColor(180, 83, 9)
	doc.SetFillColor(255, 247, 237)
	doc.SetLineWidth(0.4)
	doc.Rect(pageMarginLeft, y, contentWidthA4, boxH, "DF")
	for i, ln := range lines {
		if i == 0 {
			doc.SetFont(fontFamilySans, "B", 11)
			doc.SetTextColor(146, 64, 14)
		} else {
			doc.SetFont(fontFamilySans, "", 9.5)
			doc.SetTextColor(17, 32, 52)
		}
		doc.SetXY(pageMarginLeft+3, y+2.0+float64(i)*lineH)
		doc.CellFormat(contentWidthA4-6, lineH, ln, "", 0, "L", false, 0, "")
	}
	doc.SetXY(pageMarginLeft, y+boxH+3.0)
	doc.SetTextColor(17, 32, 52)
}

func drawWaitingWatermark(doc *fpdf.Fpdf) {
	doc.SetAlpha(0.10, "Normal")
	doc.SetFont(fontFamilySans, "B", 44)
	doc.SetTextColor(180, 83, 9)
	doc.TransformBegin()
	doc.TransformRotate(35, pageWidthA4/2, pageHeightA4/2)
	text := "NOT THE FINAL DOCUMENT"
	w := doc.GetStringWidth(text)
	doc.Text(pageWidthA4/2-w/2, pageHeightA4/2, text)
	doc.TransformEnd()
	doc.SetAlpha(1, "Normal")
	doc.SetTextColor(17, 32, 52)
}

// decodeCompanyImages decodes one agreement's company Specimen images. A bad
// image gives nil, and the agreement then shows an empty company box, the same
// way a missing company signature is shown.
func decodeCompanyImages(c *CompanySignAsset, idx int) (*CompanySignAsset, *decodedImage, *decodedImage) {
	if c == nil {
		return nil, nil, nil
	}
	var sig, ini *decodedImage
	imgBytes, format, w, h, err := DecodeStoredImage(c.SignatureBytes)
	if err != nil {
		return c, nil, nil
	}
	sig = &decodedImage{name: fmt.Sprintf("company_sig_doc_%d", idx), bytes: imgBytes, format: format, w: w, h: h}
	if len(c.InitialsBytes) > 0 {
		if ib, ifmt, iw, ih, err := DecodeStoredImage(c.InitialsBytes); err == nil {
			ini = &decodedImage{name: fmt.Sprintf("company_ini_doc_%d", idx), bytes: ib, format: ifmt, w: iw, h: ih}
		}
	}
	return c, sig, ini
}

func drawPlacedMarkBox(
	doc *fpdf.Fpdf,
	f store.Field,
	in PackageRenderInput,
	markImgs map[string]decodedImage,
	compSigImg *decodedImage,
	compInitImg *decodedImage,
	clientNameForField func(store.Field, MarkAsset) string,
	x, y, w, h float64,
) {
	doc.SetDrawColor(203, 213, 225)
	doc.SetFillColor(248, 250, 252)
	doc.SetLineWidth(0.25)
	doc.Rect(x, y, w, h, "DF")
	label := f.Label
	if label == "" {
		label = f.Type
	}
	doc.SetFont(fontFamilySans, "B", 8)
	doc.SetTextColor(17, 32, 52)
	doc.SetXY(x+2, y+1.2)
	doc.CellFormat(w-4, 3.4, label, "", 0, "L", false, 0, "")

	var img *decodedImage
	if strings.EqualFold(f.Party, "company") {
		if f.Type == store.FieldInitials && compInitImg != nil {
			img = compInitImg
		} else if compSigImg != nil {
			img = compSigImg
		}
	} else if di, ok := markImgs[f.ID]; ok {
		img = &di
	}
	if img != nil {
		placeImageFit(doc, *img, x+2, y+5, w-4, h-7)
		return
	}
	doc.SetFont(fontFamilySans, "I", 7.5)
	doc.SetTextColor(148, 163, 184)
	doc.SetXY(x+2, y+h-5)
	doc.CellFormat(w-4, 3.4, "Awaiting "+f.Type, "", 0, "L", false, 0, "")
	_ = in
	_ = clientNameForField
}

func drawFooterMarks(
	doc *fpdf.Fpdf,
	in PackageRenderInput,
	d DocumentInput,
	markImgs map[string]decodedImage,
	clientInitImgs []decodedClientInit,
	pageInitImg *decodedImage,
	compSigImg *decodedImage,
	compInitImg *decodedImage,
	plan docFooterLayout,
) {
	ids := FooterMarkIDs(d.FooterHTML, d.Fields)
	if len(ids) == 0 {
		return
	}
	fields := map[string]store.Field{}
	for _, f := range d.Fields {
		fields[f.ID] = f
	}
	x := pageMarginLeft
	y := plan.ruleY + 1.4
	for _, id := range ids {
		f, ok := fields[id]
		if !ok {
			continue
		}
		w, h := MarkSizeMm(f.Type, false)
		if y+h > pageHeightA4-1.5 {
			h = pageHeightA4 - 1.5 - y
		}
		if h < 8 {
			h = 8
		}
		px, py := x, y
		if pl := PlacementFromHTML(d.FooterHTML, f.ID); pl.Placed {
			px, py = x+pl.Dx, y+pl.Dy
		} else if f.Placed {
			px, py = x+f.PlaceDx, y+f.PlaceDy
		}
		px, py = clampBox(px, py, w, h, pageMarginLeft, plan.ruleY+0.6, pageWidthA4-pageMarginRight, pageHeightA4-1.2)
		drawPlacedMarkBox(doc, f, in, markImgs, compSigImg, compInitImg, func(store.Field, MarkAsset) string { return "" }, px, py, w, h)
		x, y = px, py
		if f.Type == store.FieldInitials {
			if di, ok := markImgs[f.ID]; ok {
				placeImageFit(doc, di, x+1, y+1, w-2, h-2)
			} else if pageInitImg != nil && !strings.EqualFold(f.Party, "company") {
				placeImageFit(doc, *pageInitImg, x+1, y+1, w-2, h-2)
			} else if len(clientInitImgs) == 1 && !strings.EqualFold(f.Party, "company") {
				placeImageFit(doc, clientInitImgs[0].img, x+1, y+1, w-2, h-2)
			} else if strings.EqualFold(f.Party, "company") && compInitImg != nil {
				placeImageFit(doc, *compInitImg, x+1, y+1, w-2, h-2)
			}
		}
		x += w + 3
	}
}
