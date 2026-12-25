package packages

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/thoughtful-za/signing/internal/pdf"
	"github.com/thoughtful-za/signing/internal/store"
)

// PDF kinds returned to a signer or the team.
const (
	PDFKindSent    = "sent"    // the document exactly as it was sent (frozen.pdf)
	PDFKindSigned  = "signed"  // the finished, sealed PDF
	PDFKindWaiting = "waiting" // a copy made on request while the company has not signed yet
)

// WaitingForCompany reports whether the client has finished and the package is
// waiting for the company signature (pending_review, or an older half-signed
// or sent package whose client completion was recorded).
func WaitingForCompany(p store.Package) bool {
	if p.ClientCompletedAt == nil || p.SignedPDFKey != "" {
		return false
	}
	switch p.Status {
	case store.PkgPendingReview:
		return true
	case store.PkgHalfSigned:
		// half-signed is also set by the client's first mark; with a recorded
		// completion it is an older package waiting for the company.
		return true
	}
	return false
}

// WaitingCopyPDF builds, on request and without storing anything, a copy of
// the agreement with the client's saved values and marks filled in, while the
// company's fields still show that they are waiting. The copy carries a clear
// notice that it is not the final document. It never writes to the package,
// its files or the audit trail, so the finished PDF and the signing record
// are exactly what they would have been.
func (s *Service) WaitingCopyPDF(ctx context.Context, p store.Package) ([]byte, error) {
	snap, err := s.LoadSnapshot(ctx, p)
	if err != nil {
		return nil, err
	}
	markAssets := map[string]pdf.MarkAsset{}
	var pageInitials *pdf.MarkAsset
	for _, m := range p.Marks {
		if m.ImageKey == "" {
			return nil, fmt.Errorf("could not make the copy of this document: mark image is missing for field %q", m.FieldID)
		}
		blob, err := s.Store.GetBlob(ctx, m.ImageKey)
		if err != nil {
			if !errors.Is(err, store.ErrNotFound) {
				return nil, store.StorageFault(err)
			}
			return nil, fmt.Errorf("could not make the copy of this document: mark image for field %q is missing", m.FieldID)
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
		return nil, store.StorageFault(err)
	}
	// Use the time the client finished, so the copy does not change between
	// downloads and never shows a later date than the client saw.
	when := time.Now().UTC()
	if p.ClientCompletedAt != nil {
		when = p.ClientCompletedAt.UTC()
	}
	out, _, err := pdf.RenderPackage(pdf.PackageRenderInput{
		Title:         p.Name,
		BusinessName:  bizName,
		ClientName:    clientName(p),
		Documents:     renderDocsFromSnapshot(snap),
		PackageHeaderFooterFields: packageHeaderFooterFields(snap),
		Values:        p.Fields,
		Marks:         markAssets,
		PageInitials:  pageInitials,
		CompanySign:   nil,
		SigningDate:   when,
		WaitingNotice: pdf.WaitingNoticeLines,

		CellBlocksOnNewLines: pdf.CellBlocksOnNewLinesFor(snap.RendererVersion),
		CellListMarkers:      pdf.CellListMarkersFor(snap.RendererVersion),
	})
	if err != nil {
		return nil, fmt.Errorf("could not make the copy of this document: %w", err)
	}
	return out, nil
}
