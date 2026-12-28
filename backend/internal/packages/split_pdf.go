package packages

import (
	"archive/zip"
	"bytes"
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode"

	"github.com/thoughtful-za/signing/internal/audit"
	"github.com/thoughtful-za/signing/internal/pdf"
	"github.com/thoughtful-za/signing/internal/store"
)

// ErrCombinedPDFOnly is returned when a caller asks for an individual
// agreement PDF on a multi-agreement package that was sent before per-agreement
// PDFs were introduced. Such packages keep their original combined PDF intact.
var ErrCombinedPDFOnly = errors.New("this package was sent before per-agreement PDFs were introduced and is stored as one combined PDF")

// ErrDocumentNotFound is returned when the requested 1-based agreement number
// does not exist in the package.
var ErrDocumentNotFound = errors.New("agreement not found in this package")

// DocumentPDFSummary is the safe, public- and team-facing description of one
// agreement's PDF in a package. It intentionally omits internal storage keys.
type DocumentPDFSummary struct {
	Index              int    `json:"index"`
	TemplateID         string `json:"templateId,omitempty"`
	Name               string `json:"name"`
	Filename           string `json:"filename"`
	PDFHash            string `json:"pdfHash,omitempty"`
	SignedHash         string `json:"signedHash,omitempty"`
	SignedPDFAvailable bool   `json:"signedPdfAvailable"`
}

// packageHeaderFooterFields returns the blocks of every agreement in the
// snapshot, for the header, footer and body lookup of one agreement rendered
// on its own. It returns nil for packages sent before package-wide lookup, so
// those keep rendering exactly as before.
func packageHeaderFooterFields(snap store.PackageSnapshot) []store.Field {
	if !pdf.PackageHeaderFooterFor(snap.RendererVersion) {
		return nil
	}
	var out []store.Field
	for _, d := range snap.Documents {
		out = append(out, d.Fields...)
	}
	return out
}

func renderDocFromSnapshot(d store.DocumentSnapshot) pdf.DocumentInput {
	return pdf.DocumentInput{
		TemplateID:                d.TemplateID,
		Title:                     d.Name,
		Kind:                      d.Kind,
		PDFKey:                    d.PDFKey,
		HeaderHTML:                d.HeaderHTML,
		BodyHTML:                  d.BodyHTML,
		FooterHTML:                d.FooterHTML,
		Fields:                    d.Fields,
		RequireInitialsEveryPage:  d.RequireInitialsEveryPage,
		InitialsCorner:            d.InitialsCorner,
		ExcludeFinalSignaturePage: d.ExcludeFinalSignaturePage,
	}
}

// docHasCompanySign reports whether a specific agreement in a package requires
// or includes a business signature (via signing titles, explicit business signer,
// or any company-party field).
func docHasCompanySign(d store.DocumentSnapshot) bool {
	if len(d.SigningTitles) > 0 || strings.TrimSpace(d.CompanySignerID) != "" {
		return true
	}
	for _, f := range d.Fields {
		if strings.EqualFold(f.Party, "company") {
			return true
		}
	}
	return false
}

// buildSignerSummaries builds the list of signers for the Signing Record last
// page. Keeping this as a slice makes it straightforward for multi-client
// packages to add every client signer alongside the business signer.
func buildSignerSummaries(p store.Package, compAsset *pdf.CompanySignAsset) []pdf.SignerSummary {
	signers := []pdf.SignerSummary{
		{
			Name:  clientName(p),
			Role:  "Client",
			Email: p.ClientEmail,
		},
	}
	if compAsset != nil {
		act := "Countersigned"
		if compAsset.Action == "auto_signed" {
			act = "Auto-signed"
		}
		role := fmt.Sprintf("Company: %s, %s, Specimen v%d", compAsset.SignerTitle, act, compAsset.SpecimenVersion)
		if strings.TrimSpace(compAsset.SignerTitle) == "" {
			role = fmt.Sprintf("Company: %s, Specimen v%d", act, compAsset.SpecimenVersion)
		}
		signers = append(signers, pdf.SignerSummary{
			Name: compAsset.SignerName,
			Role: role,
		})
	}
	return signers
}

// sanitizeFilenameStem turns an agreement or package name into a clean,
// ASCII-safe, length-capped filename stem without extension.
func sanitizeFilenameStem(name, fallback string) string {
	const maxLen = 72
	var b strings.Builder
	prevDash := false
	for _, r := range strings.TrimSpace(name) {
		switch {
		case (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9'):
			b.WriteRune(r)
			prevDash = false
		case r == '_' || r == '-':
			if b.Len() > 0 && !prevDash {
				b.WriteRune(r)
				prevDash = true
			}
		case unicode.IsSpace(r) || r == '.' || r == '/' || r == '\\' || r == ':' || r == ',' || r == '(' || r == ')':
			if b.Len() > 0 && !prevDash {
				b.WriteByte('-')
				prevDash = true
			}
		}
		if b.Len() >= maxLen {
			break
		}
	}
	stem := strings.Trim(b.String(), "-_")
	if stem == "" {
		return fallback
	}
	return stem
}

// countBaseNames counts how many agreements share the same sanitized stem so
// duplicate template names (e.g. the same template added twice) get unique
// filenames like "NDA-1.pdf" and "NDA-2.pdf".
func countBaseNames(names []string) map[string]int {
	counts := make(map[string]int, len(names))
	for i, nm := range names {
		stem := strings.ToLower(sanitizeFilenameStem(nm, fmt.Sprintf("agreement-%d", i+1)))
		counts[stem]++
	}
	return counts
}

// SafePDFFilename returns a sensible, safe PDF filename for agreement oneBasedIndex.
func SafePDFFilename(name string, oneBasedIndex int, kind string, dupCount int) string {
	stem := sanitizeFilenameStem(name, fmt.Sprintf("agreement-%d", oneBasedIndex))
	if dupCount > 1 {
		stem = fmt.Sprintf("%s-%d", stem, oneBasedIndex)
	}
	switch kind {
	case PDFKindSigned:
		return stem + "-signed.pdf"
	case PDFKindWaiting:
		return stem + "-not-final-waiting-for-company.pdf"
	default:
		return stem + ".pdf"
	}
}

// SafeZipFilename returns a sensible, safe ZIP filename for downloading all
// agreements in a package.
func SafeZipFilename(pkgName, kind string) string {
	stem := sanitizeFilenameStem(pkgName, "agreements")
	switch kind {
	case PDFKindSigned:
		return stem + "-signed-agreements.zip"
	case PDFKindWaiting:
		return stem + "-waiting-agreements.zip"
	default:
		return stem + "-agreements.zip"
	}
}

func currentPackagePDFKind(p store.Package) string {
	if WaitingForCompany(p) && p.SnapshotKey != "" {
		return PDFKindWaiting
	}
	if p.Status == store.PkgSigned && (p.SignedPDFKey != "" || hasAllSignedDocPDFs(p)) {
		return PDFKindSigned
	}
	return PDFKindSent
}

func hasAllSignedDocPDFs(p store.Package) bool {
	if len(p.DocumentPDFs) == 0 {
		return false
	}
	for _, d := range p.DocumentPDFs {
		if d.SignedPDFKey == "" {
			return false
		}
	}
	return true
}

// ListPackageDocuments returns the per-agreement PDF summary list for a
// package, whether the package stores separate per-agreement PDFs, and the
// current PDF kind ("sent", "waiting", or "signed").
func (s *Service) ListPackageDocuments(ctx context.Context, p store.Package) ([]DocumentPDFSummary, bool, string, error) {
	kind := currentPackagePDFKind(p)
	if len(p.DocumentPDFs) > 0 {
		names := make([]string, len(p.DocumentPDFs))
		for i, d := range p.DocumentPDFs {
			names[i] = d.Name
		}
		counts := countBaseNames(names)
		out := make([]DocumentPDFSummary, len(p.DocumentPDFs))
		for i, d := range p.DocumentPDFs {
			stem := strings.ToLower(sanitizeFilenameStem(d.Name, fmt.Sprintf("agreement-%d", i+1)))
			out[i] = DocumentPDFSummary{
				Index:              i + 1,
				TemplateID:         d.TemplateID,
				Name:               d.Name,
				Filename:           SafePDFFilename(d.Name, i+1, kind, counts[stem]),
				PDFHash:            d.PDFHash,
				SignedHash:         d.SignedHash,
				SignedPDFAvailable: p.Status == store.PkgSigned && d.SignedPDFKey != "",
			}
		}
		return out, true, kind, nil
	}

	// Single-agreement or legacy package: read names from snapshot if available.
	if p.SnapshotKey != "" {
		snap, err := s.LoadSnapshot(ctx, p)
		if err != nil {
			if !errors.Is(err, store.ErrNotFound) && !errors.Is(err, ErrLegacyPackage) {
				return nil, false, kind, err
			}
		} else {
			names := make([]string, len(snap.Documents))
			for i, d := range snap.Documents {
				names[i] = d.Name
			}
			counts := countBaseNames(names)
			out := make([]DocumentPDFSummary, len(snap.Documents))
			for i, d := range snap.Documents {
				stem := strings.ToLower(sanitizeFilenameStem(d.Name, fmt.Sprintf("agreement-%d", i+1)))
				pdfHash := ""
				if len(snap.Documents) == 1 {
					pdfHash = p.PDFHash
				}
				out[i] = DocumentPDFSummary{
					Index:              i + 1,
					TemplateID:         d.TemplateID,
					Name:               d.Name,
					Filename:           SafePDFFilename(d.Name, i+1, kind, counts[stem]),
					PDFHash:            pdfHash,
					SignedPDFAvailable: p.Status == store.PkgSigned && p.SignedPDFKey != "",
				}
			}
			return out, false, kind, nil
		}
	}

	// Draft or legacy fallback without snapshot.
	return []DocumentPDFSummary{{
		Index:              1,
		Name:               p.Name,
		Filename:           SafePDFFilename(p.Name, 1, kind, 1),
		PDFHash:            p.PDFHash,
		SignedPDFAvailable: p.Status == store.PkgSigned && p.SignedPDFKey != "",
	}}, false, kind, nil
}

// WaitingCopyDocumentPDF renders a single agreement's "waiting for company
// signature" copy on request (never stored, no audit line).
func (s *Service) WaitingCopyDocumentPDF(ctx context.Context, p store.Package, docIdx int) ([]byte, string, error) {
	snap, err := s.LoadSnapshot(ctx, p)
	if err != nil {
		return nil, "", err
	}
	if docIdx < 0 || docIdx >= len(snap.Documents) {
		return nil, "", ErrDocumentNotFound
	}
	if len(snap.Documents) >= 2 && !snap.SeparateDocumentPDFs && len(p.DocumentPDFs) == 0 {
		return nil, "", ErrCombinedPDFOnly
	}
	markAssets := map[string]pdf.MarkAsset{}
	var pageInitials *pdf.MarkAsset
	for _, m := range p.Marks {
		if m.ImageKey == "" {
			return nil, "", fmt.Errorf("could not make the copy of this document: mark image is missing for field %q", m.FieldID)
		}
		blob, err := s.Store.GetBlob(ctx, m.ImageKey)
		if err != nil {
			if !errors.Is(err, store.ErrNotFound) {
				return nil, "", store.StorageFault(err)
			}
			return nil, "", fmt.Errorf("could not make the copy of this document: mark image for field %q is missing", m.FieldID)
		}
		asset := pdf.MarkAsset{
			FieldID:    m.FieldID,
			Kind:       m.Kind,
			Method:     m.Method,
			ImageBytes: blob.Bytes,
			AppliedAt:  m.AppliedAt,
			SignerName: clientName(p),
		}
		markAssets[m.FieldID] = asset
		if m.Kind == store.FieldInitials && pageInitials == nil {
			cp := asset
			pageInitials = &cp
		}
	}
	bizName := ""
	if biz, err := s.Store.GetBusiness(ctx, p.BusinessID); err == nil {
		bizName = biz.Name
	} else if !errors.Is(err, store.ErrNotFound) {
		return nil, "", store.StorageFault(err)
	}
	when := time.Now().UTC()
	if p.ClientCompletedAt != nil {
		when = p.ClientCompletedAt.UTC()
	}
	d := snap.Documents[docIdx]
	out, _, err := pdf.RenderPackage(pdf.PackageRenderInput{
		Title:                d.Name,
		BusinessName:         bizName,
		ClientName:           clientName(p),
		Documents:            s.fillDocPictures(ctx, snap, []pdf.DocumentInput{renderDocFromSnapshot(d)}),
		DrawPictures:         pdf.PicturesFor(snap.RendererVersion),
		MarkLayout:           pdf.MarkLayoutFor(snap.RendererVersion),
		FloatMarks: pdf.FloatMarksFor(snap.RendererVersion),
		PackageHeaderFooterFields: packageHeaderFooterFields(snap),
		Values:               p.Fields,
		Marks:                markAssets,
		PageInitials:         pageInitials,
		CompanySign:          nil,
		SigningDate:          when,
		WaitingNotice:        pdf.WaitingNoticeLines,
		CellBlocksOnNewLines: pdf.CellBlocksOnNewLinesFor(snap.RendererVersion),
		CellListMarkers:      pdf.CellListMarkersFor(snap.RendererVersion),
		KeepIndent: pdf.IndentFor(snap.RendererVersion),
	})
	if err != nil {
		return nil, "", fmt.Errorf("could not make the copy of this document: %w", err)
	}
	names := make([]string, len(snap.Documents))
	for i, sd := range snap.Documents {
		names[i] = sd.Name
	}
	counts := countBaseNames(names)
	stem := strings.ToLower(sanitizeFilenameStem(d.Name, fmt.Sprintf("agreement-%d", docIdx+1)))
	filename := SafePDFFilename(d.Name, docIdx+1, PDFKindWaiting, counts[stem])
	return out, filename, nil
}

// DocumentPDFForPackage returns the PDF bytes, kind ("sent", "waiting", or
// "signed") and sensible download filename for 0-based agreement docIdx.
func (s *Service) DocumentPDFForPackage(ctx context.Context, p store.Package, docIdx int, originalAsSent bool) ([]byte, string, string, error) {
	if !originalAsSent && WaitingForCompany(p) && p.SnapshotKey != "" {
		data, filename, err := s.WaitingCopyDocumentPDF(ctx, p, docIdx)
		if err != nil {
			return nil, "", "", err
		}
		return data, PDFKindWaiting, filename, nil
	}

	if len(p.DocumentPDFs) > 0 {
		if docIdx < 0 || docIdx >= len(p.DocumentPDFs) {
			return nil, "", "", ErrDocumentNotFound
		}
		names := make([]string, len(p.DocumentPDFs))
		for i, d := range p.DocumentPDFs {
			names[i] = d.Name
		}
		counts := countBaseNames(names)
		dp := p.DocumentPDFs[docIdx]
		stem := strings.ToLower(sanitizeFilenameStem(dp.Name, fmt.Sprintf("agreement-%d", docIdx+1)))

		key := dp.SignedPDFKey
		kind := PDFKindSigned
		if originalAsSent || p.Status != store.PkgSigned || key == "" {
			key = dp.PDFKey
			kind = PDFKindSent
		}
		if key == "" {
			return nil, "", "", fmt.Errorf("document PDF is not ready")
		}
		blob, err := s.Store.GetBlob(ctx, key)
		if err != nil {
			if !errors.Is(err, store.ErrNotFound) {
				return nil, "", "", store.StorageFault(err)
			}
			return nil, "", "", fmt.Errorf("document PDF not found")
		}
		return blob.Bytes, kind, SafePDFFilename(dp.Name, docIdx+1, kind, counts[stem]), nil
	}

	// Single-agreement or legacy package (no per-agreement DocumentPDFs stored).
	docName := p.Name
	if p.SnapshotKey != "" {
		snap, err := s.LoadSnapshot(ctx, p)
		if err != nil {
			if !errors.Is(err, store.ErrNotFound) && !errors.Is(err, ErrLegacyPackage) {
				return nil, "", "", err
			}
		} else {
			if docIdx < 0 || docIdx >= len(snap.Documents) {
				return nil, "", "", ErrDocumentNotFound
			}
			if len(snap.Documents) >= 2 {
				return nil, "", "", ErrCombinedPDFOnly
			}
			docName = snap.Documents[0].Name
		}
	} else if docIdx != 0 {
		return nil, "", "", ErrDocumentNotFound
	}

	key := p.SignedPDFKey
	kind := PDFKindSigned
	if originalAsSent || p.Status != store.PkgSigned || key == "" {
		key = p.PDFKey
		kind = PDFKindSent
	}
	if key == "" {
		return nil, "", "", fmt.Errorf("document PDF is not ready")
	}
	blob, err := s.Store.GetBlob(ctx, key)
	if err != nil {
		if !errors.Is(err, store.ErrNotFound) {
			return nil, "", "", store.StorageFault(err)
		}
		return nil, "", "", fmt.Errorf("document PDF not found")
	}
	return blob.Bytes, kind, SafePDFFilename(docName, 1, kind, 1), nil
}

// PublicDocumentPDFByIndex returns one agreement's PDF for a client signing
// link, enforcing the same PIN, trash and expiry checks as PublicDocumentPDFChoice.
func (s *Service) PublicDocumentPDFByIndex(ctx context.Context, code, pin, ip, ua string, docIdx int, originalAsSent bool) ([]byte, string, string, error) {
	p, client, idx, err := s.openPublicPackageForClient(ctx, code, pin, false)
	if err != nil {
		return nil, "", "", err
	}
	if p.SnapshotKey != "" {
		if snap, serr := s.LoadSnapshot(ctx, p); serr == nil && docIdx >= 0 && docIdx < len(snap.Documents) {
			if !snap.Documents[docIdx].IncludesClient(idx) {
				return nil, "", "", ErrDocumentNotFound
			}
		}
	}
	data, kind, filename, err := s.DocumentPDFForPackage(ctx, p, docIdx, originalAsSent)
	if err != nil {
		return nil, "", "", err
	}
	actorName := clientAuditName(client, idx, len(p.EffectiveClients()))
	switch kind {
	case PDFKindSigned:
		_, _ = s.Audit.Append(ctx, audit.Entry{
			PackageID: p.ID, BusinessID: p.BusinessID, Action: "downloaded_signed_pdf", State: p.Status,
			ActorType: "client", Name: actorName, IP: ip, UserAgent: ua,
			Detail: fmt.Sprintf("agreement %d (%s)", docIdx+1, filename),
		})
	case PDFKindSent:
		_, _ = s.Audit.Append(ctx, audit.Entry{
			PackageID: p.ID, BusinessID: p.BusinessID, Action: "downloaded_sent_pdf", State: p.Status,
			ActorType: "client", Name: actorName, IP: ip, UserAgent: ua,
			Detail: fmt.Sprintf("agreement %d (%s)", docIdx+1, filename),
		})
	}
	return data, kind, filename, nil
}

// BuildDocumentsZip packages all agreement PDFs for a package into a single
// ZIP archive using Store compression (PDFs are already compressed).
func (s *Service) BuildDocumentsZip(ctx context.Context, p store.Package, originalAsSent bool) ([]byte, string, string, error) {
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	kind := PDFKindSent

	addEntry := func(filename string, data []byte) error {
		hdr := &zip.FileHeader{
			Name:     filename,
			Method:   zip.Store,
			Modified: time.Now().UTC(),
		}
		w, err := zw.CreateHeader(hdr)
		if err != nil {
			return err
		}
		_, err = w.Write(data)
		return err
	}

	if len(p.DocumentPDFs) > 0 {
		for i := range p.DocumentPDFs {
			data, k, fname, err := s.DocumentPDFForPackage(ctx, p, i, originalAsSent)
			if err != nil {
				_ = zw.Close()
				return nil, "", "", err
			}
			kind = k
			if err := addEntry(fname, data); err != nil {
				_ = zw.Close()
				return nil, "", "", err
			}
		}
	} else {
		// Single-agreement or legacy combined package: include the package PDF.
		var data []byte
		var err error
		if !originalAsSent && WaitingForCompany(p) && p.SnapshotKey != "" {
			data, err = s.WaitingCopyPDF(ctx, p)
			kind = PDFKindWaiting
		} else {
			key := p.SignedPDFKey
			kind = PDFKindSigned
			if originalAsSent || p.Status != store.PkgSigned || key == "" {
				key = p.PDFKey
				kind = PDFKindSent
			}
			if key == "" {
				_ = zw.Close()
				return nil, "", "", fmt.Errorf("document PDF is not ready")
			}
			var blob store.Blob
			blob, err = s.Store.GetBlob(ctx, key)
			if err == nil {
				data = blob.Bytes
			} else if !errors.Is(err, store.ErrNotFound) {
				err = store.StorageFault(err)
			} else {
				err = fmt.Errorf("document PDF not found")
			}
		}
		if err != nil {
			_ = zw.Close()
			return nil, "", "", err
		}
		if err := addEntry(SafePDFFilename(p.Name, 1, kind, 1), data); err != nil {
			_ = zw.Close()
			return nil, "", "", err
		}
	}

	if err := zw.Close(); err != nil {
		return nil, "", "", err
	}
	return buf.Bytes(), kind, SafeZipFilename(p.Name, kind), nil
}

// PublicDocumentsZip returns a ZIP of all agreements for a signing link,
// enforcing the same PIN, trash and expiry checks as PublicDocumentPDFChoice.
func (s *Service) PublicDocumentsZip(ctx context.Context, code, pin, ip, ua string, originalAsSent bool) ([]byte, string, string, error) {
	p, client, idx, err := s.openPublicPackageForClient(ctx, code, pin, false)
	if err != nil {
		return nil, "", "", err
	}
	data, kind, filename, err := s.BuildDocumentsZip(ctx, p, originalAsSent)
	if err != nil {
		return nil, "", "", err
	}
	actorName := clientAuditName(client, idx, len(p.EffectiveClients()))
	switch kind {
	case PDFKindSigned:
		_, _ = s.Audit.Append(ctx, audit.Entry{
			PackageID: p.ID, BusinessID: p.BusinessID, Action: "downloaded_signed_pdf", State: p.Status,
			ActorType: "client", Name: actorName, IP: ip, UserAgent: ua,
			Detail: "all agreements (zip)",
		})
	case PDFKindSent:
		_, _ = s.Audit.Append(ctx, audit.Entry{
			PackageID: p.ID, BusinessID: p.BusinessID, Action: "downloaded_sent_pdf", State: p.Status,
			ActorType: "client", Name: actorName, IP: ip, UserAgent: ua,
			Detail: "all agreements (zip)",
		})
	}
	return data, kind, filename, nil
}
