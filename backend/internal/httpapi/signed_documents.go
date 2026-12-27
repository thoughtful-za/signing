package httpapi

import (
	"net/http"
	"sort"
	"time"

	"github.com/thoughtful-za/signing/internal/audit"
	"github.com/thoughtful-za/signing/internal/packages"
	"github.com/thoughtful-za/signing/internal/store"
)

type signedAgreementView struct {
	Index    int    `json:"index"`
	Name     string `json:"name"`
	Filename string `json:"filename,omitempty"`
}

type signedDocumentView struct {
	BusinessID           string                `json:"businessId"`
	BusinessName         string                `json:"businessName"`
	PackageID            string                `json:"packageId"`
	PackageName          string                `json:"packageName"`
	Status               string                `json:"status"`
	SignedAt             time.Time             `json:"signedAt"`
	ClientIndexes        []int                 `json:"clientIndexes,omitempty"`
	SignedForCompany     bool                  `json:"signedForCompany,omitempty"`
	FinishedPDFAvailable bool                  `json:"finishedPdfAvailable"`
	CombinedPDFAvailable bool                  `json:"combinedPdfAvailable"`
	WaitingForCompany    bool                  `json:"waitingForCompany,omitempty"`
	SeparateDocumentPDFs bool                  `json:"separateDocumentPdfs,omitempty"`
	Agreements           []signedAgreementView `json:"agreements"`
}

func (s *Server) signedDocumentRoutes() {
	m := s.Mux
	m.HandleFunc("GET /v1/signed-documents", s.handleListSignedDocuments)
	m.HandleFunc("GET /v1/signed-documents/{biz}/{pid}", s.handleGetSignedDocument)
	m.HandleFunc("GET /v1/signed-documents/{biz}/{pid}/pdf", s.handleSignedDocumentPDF)
	m.HandleFunc("GET /v1/signed-documents/{biz}/{pid}/documents", s.handleListSignedDocumentPDFs)
	m.HandleFunc("GET /v1/signed-documents/{biz}/{pid}/documents/{n}/pdf", s.handleSignedDocumentPDFByIndex)
}

func (s *Server) ensureSignerBackfill(r *http.Request) error {
	st, err := s.Store.GetSignerBackfillState(r.Context())
	if err != nil {
		return err
	}
	if st.Done {
		return nil
	}
	return s.Store.BackfillSignerIndex(r.Context())
}

func (s *Server) handleListSignedDocuments(w http.ResponseWriter, r *http.Request) {
	u, _, _, ok := s.requireUser(w, r, true)
	if !ok {
		return
	}
	if err := s.ensureSignerBackfill(r); err != nil {
		writeStorageErr(w, err)
		return
	}
	list, err := s.signedDocumentsFor(r, u)
	if err != nil {
		writeStorageErr(w, err)
		return
	}
	writeJSON(w, 200, map[string]any{"documents": list})
}

func (s *Server) signedDocumentsFor(r *http.Request, u store.User) ([]signedDocumentView, error) {
	seen := map[string]bool{}
	var keys []store.SignerIndexEntry
	add := func(pk string) error {
		rows, err := s.Store.ListSignerIndex(r.Context(), pk)
		if err != nil {
			return err
		}
		keys = append(keys, rows...)
		return nil
	}
	if u.EmailVerified {
		if email := store.NormalizeSignerEmail(u.Email); email != "" {
			if err := add("SIGNEREMAIL#" + email); err != nil {
				return nil, err
			}
		}
	}
	if u.PhoneVerified {
		if phone := store.NormalizeSignerPhone(u.Phone); phone != "" {
			if err := add("SIGNERPHONE#" + phone); err != nil {
				return nil, err
			}
		}
	}
	if err := add("SIGNERUSER#" + u.ID); err != nil {
		return nil, err
	}
	out := []signedDocumentView{}
	for _, row := range keys {
		id := row.BusinessID + "/" + row.PackageID
		if seen[id] {
			continue
		}
		seen[id] = true
		p, err := s.Store.GetPackage(r.Context(), row.BusinessID, row.PackageID)
		if err != nil {
			if store.IsUnavailable(err) {
				return nil, err
			}
			continue
		}
		view, ok := s.signedDocumentView(r, u, p)
		if !ok {
			continue
		}
		out = append(out, view)
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].SignedAt.After(out[j].SignedAt)
	})
	return out, nil
}

func (s *Server) loadSignedDocument(w http.ResponseWriter, r *http.Request) (store.User, store.Package, signedDocumentView, bool) {
	u, _, _, ok := s.requireUser(w, r, true)
	if !ok {
		return store.User{}, store.Package{}, signedDocumentView{}, false
	}
	if err := s.ensureSignerBackfill(r); err != nil {
		writeStorageErr(w, err)
		return store.User{}, store.Package{}, signedDocumentView{}, false
	}
	p, err := s.Store.GetPackage(r.Context(), r.PathValue("biz"), r.PathValue("pid"))
	if err != nil {
		writeLookupErr(w, err, 404, "document not found")
		return store.User{}, store.Package{}, signedDocumentView{}, false
	}
	view, matched := s.signedDocumentView(r, u, p)
	if !matched {
		writeErr(w, 404, "document not found")
		return store.User{}, store.Package{}, signedDocumentView{}, false
	}
	return u, p, view, true
}

func (s *Server) signedDocumentView(r *http.Request, u store.User, p store.Package) (signedDocumentView, bool) {
	matches := store.MatchSignedPackage(u, p)
	if len(matches) == 0 {
		return signedDocumentView{}, false
	}
	if p.DeletedAt != nil && store.PackageHasBeenSigned(p) {
		p.DeletedAt = nil
	}
	clientIdx := store.ClientIndexesForUser(u, p)
	company := false
	var signedAt time.Time
	for _, m := range matches {
		if m.Kind == store.SignerKindCompany {
			// A staff member only keeps personal-history access to documents they
			// signed on behalf of a business while they are still an active member
			// of that business. Client signatures (e.g. their own contract) always stay.
			if mem, merr := s.Store.GetMember(r.Context(), p.BusinessID, u.ID); merr == nil && mem.Status == store.MemberActive {
				company = true
			}
		}
	}
	if len(clientIdx) == 0 && !company {
		return signedDocumentView{}, false
	}
	for _, c := range p.EffectiveClients() {
		if c.CompletedAt == nil {
			continue
		}
		for _, idx := range clientIdx {
			if c.Index == idx || (c.Index <= 0 && idx == 1) {
				if signedAt.IsZero() || c.CompletedAt.Before(signedAt) {
					signedAt = c.CompletedAt.UTC()
				}
			}
		}
	}
	if company && signedAt.IsZero() {
		signedAt = p.UpdatedAt.UTC()
	}
	bizName := ""
	if b, err := s.Store.GetBusiness(r.Context(), p.BusinessID); err == nil {
		bizName = b.Name
	}
	agreements, allAgreements := s.signedAgreementsFor(r, p, clientIdx, company)
	finishedAvail := p.Status == store.PkgSigned && (p.SignedPDFKey != "" || signedDocsReady(p))
	combinedAvail := finishedAvail && (company || allAgreements || len(agreements) == 1)
	return signedDocumentView{
		BusinessID:           p.BusinessID,
		BusinessName:         bizName,
		PackageID:            p.ID,
		PackageName:          p.Name,
		Status:               p.Status,
		SignedAt:             signedAt,
		ClientIndexes:        clientIdx,
		SignedForCompany:     company,
		FinishedPDFAvailable: finishedAvail,
		CombinedPDFAvailable: combinedAvail,
		WaitingForCompany:    packages.WaitingForCompany(p),
		SeparateDocumentPDFs: len(p.DocumentPDFs) > 0,
		Agreements:           agreements,
	}, true
}

func signedDocsReady(p store.Package) bool {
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

func (s *Server) signedAgreementsFor(r *http.Request, p store.Package, clientIdx []int, company bool) ([]signedAgreementView, bool) {
	out := []signedAgreementView{}
	summaries, _, _, _ := s.Packages.ListPackageDocuments(r.Context(), p)
	snap, err := s.Packages.LoadSnapshot(r.Context(), p)
	if err != nil {
		for _, d := range summaries {
			out = append(out, signedAgreementView{Index: d.Index, Name: d.Name, Filename: d.Filename})
		}
		return out, len(summaries) <= 1 || company
	}
	allow := map[int]bool{}
	if company && len(clientIdx) == 0 {
		for i := range snap.Documents {
			allow[i+1] = true
		}
	} else {
		for i, d := range snap.Documents {
			if company {
				allow[i+1] = true
				continue
			}
			for _, idx := range clientIdx {
				if d.IncludesClient(idx) {
					allow[i+1] = true
					break
				}
			}
		}
	}
	allIncluded := len(snap.Documents) == 0 || len(allow) >= len(snap.Documents)
	if len(summaries) > 0 {
		for _, d := range summaries {
			if allow[d.Index] {
				out = append(out, signedAgreementView{Index: d.Index, Name: d.Name, Filename: d.Filename})
			}
		}
		return out, allIncluded
	}
	for i, d := range snap.Documents {
		if allow[i+1] {
			out = append(out, signedAgreementView{Index: i + 1, Name: d.Name})
		}
	}
	return out, allIncluded
}

func (s *Server) handleGetSignedDocument(w http.ResponseWriter, r *http.Request) {
	_, _, view, ok := s.loadSignedDocument(w, r)
	if !ok {
		return
	}
	writeJSON(w, 200, map[string]any{"document": view})
}

func (s *Server) signerMaySeeAgreement(r *http.Request, u store.User, p store.Package, docIndex1 int) bool {
	view, ok := s.signedDocumentView(r, u, p)
	if !ok {
		return false
	}
	for _, a := range view.Agreements {
		if a.Index == docIndex1 {
			return true
		}
	}
	return false
}

func (s *Server) handleSignedDocumentPDF(w http.ResponseWriter, r *http.Request) {
	u, p, view, ok := s.loadSignedDocument(w, r)
	if !ok {
		return
	}
	if p.Status != store.PkgSigned || (p.SignedPDFKey == "" && !signedDocsReady(p)) {
		if packages.WaitingForCompany(p) && p.SnapshotKey != "" {
			data, err := s.Packages.WaitingCopyPDF(r.Context(), p)
			if err != nil {
				writeOpErr(w, 404, err)
				return
			}
			w.Header().Set("Content-Type", "application/pdf")
			w.Header().Set("Content-Disposition", `inline; filename="`+WaitingPDFFilename+`"`)
			w.Header().Set("X-Signing-Pdf-Kind", packages.PDFKindWaiting)
			w.Header().Set("Cache-Control", "no-store")
			_, _ = w.Write(data)
			return
		}
		writeErr(w, 404, "the finished signed PDF is not ready yet")
		return
	}
	// On multi-client packages where this signer is only on a subset of
	// agreements, never serve the combined package PDF containing another
	// client's private agreement.
	if !view.SignedForCompany {
		_, allIncluded := s.signedAgreementsFor(r, p, view.ClientIndexes, false)
		if !allIncluded {
			if len(view.Agreements) == 1 {
				data, kind, filename, derr := s.Packages.DocumentPDFForPackage(r.Context(), p, view.Agreements[0].Index-1, false)
				if derr != nil {
					writeDocPDFErr(w, derr)
					return
				}
				if kind == packages.PDFKindSigned {
					_, _ = s.Audit.Append(r.Context(), audit.Entry{
						PackageID: p.ID, BusinessID: p.BusinessID, Action: "downloaded_signed_pdf", State: p.Status,
						ActorType: "signer", UserID: u.ID, Name: u.FullName, IP: clientIP(r), UserAgent: r.UserAgent(),
					})
				}
				w.Header().Set("Content-Type", "application/pdf")
				w.Header().Set("Content-Disposition", contentDispositionHeader(r, filename))
				w.Header().Set("X-Signing-Pdf-Kind", kind)
				w.Header().Set("Cache-Control", "no-store")
				_, _ = w.Write(data)
				return
			}
			writeErr(w, 403, "download each of your agreements separately from this page")
			return
		}
	}
	key := p.SignedPDFKey
	if key == "" && len(p.DocumentPDFs) > 0 {
		// Combined download still uses the package signed PDF when present.
		writeErr(w, 404, "the finished signed PDF is not ready yet")
		return
	}
	blob, err := s.Store.GetBlob(r.Context(), key)
	if err != nil {
		writeLookupErr(w, err, 404, "signed PDF not found")
		return
	}
	_, _ = s.Audit.Append(r.Context(), audit.Entry{
		PackageID: p.ID, BusinessID: p.BusinessID, Action: "downloaded_signed_pdf", State: p.Status,
		ActorType: "signer", UserID: u.ID, Name: u.FullName, IP: clientIP(r), UserAgent: r.UserAgent(),
	})
	name := "signed-document.pdf"
	if view.PackageName != "" {
		name = "signed-" + p.ID + ".pdf"
	}
	w.Header().Set("Content-Type", "application/pdf")
	w.Header().Set("Content-Disposition", `attachment; filename="`+name+`"`)
	w.Header().Set("X-Signing-Pdf-Kind", packages.PDFKindSigned)
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write(blob.Bytes)
}

func (s *Server) handleListSignedDocumentPDFs(w http.ResponseWriter, r *http.Request) {
	_, _, view, ok := s.loadSignedDocument(w, r)
	if !ok {
		return
	}
	writeJSON(w, 200, map[string]any{
		"separateDocumentPdfs": view.SeparateDocumentPDFs,
		"documents":            view.Agreements,
	})
}

func (s *Server) handleSignedDocumentPDFByIndex(w http.ResponseWriter, r *http.Request) {
	u, p, _, ok := s.loadSignedDocument(w, r)
	if !ok {
		return
	}
	docIdx, valid := parseDocIndex(r.PathValue("n"))
	if !valid {
		writeErr(w, 404, packages.ErrDocumentNotFound.Error())
		return
	}
	if !s.signerMaySeeAgreement(r, u, p, docIdx+1) {
		writeErr(w, 404, "document not found")
		return
	}
	data, kind, filename, err := s.Packages.DocumentPDFForPackage(r.Context(), p, docIdx, false)
	if err != nil {
		writeDocPDFErr(w, err)
		return
	}
	if kind == packages.PDFKindSigned {
		_, _ = s.Audit.Append(r.Context(), audit.Entry{
			PackageID: p.ID, BusinessID: p.BusinessID, Action: "downloaded_signed_pdf", State: p.Status,
			ActorType: "signer", UserID: u.ID, Name: u.FullName, IP: clientIP(r), UserAgent: r.UserAgent(),
		})
	}
	w.Header().Set("Content-Type", "application/pdf")
	w.Header().Set("Content-Disposition", contentDispositionHeader(r, filename))
	w.Header().Set("X-Signing-Pdf-Kind", kind)
	w.Header().Set("X-Signing-Pdf-Scope", "document")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write(data)
}
