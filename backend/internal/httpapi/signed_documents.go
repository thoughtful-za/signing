package httpapi

import (
	"net/http"
	"sort"
	"strconv"
	"sync"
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
	FinishedPDFAvailable bool                  `json:"finishedPdfAvailable"`
	CombinedPDFAvailable bool                  `json:"combinedPdfAvailable"`
	WaitingForCompany    bool                  `json:"waitingForCompany,omitempty"`
	SeparateDocumentPDFs bool                  `json:"separateDocumentPdfs,omitempty"`
	Agreements           []signedAgreementView `json:"agreements"`
}

const (
	signedListDefaultLimit = 50
	signedListMaxLimit     = 100
	businessNameCacheTTL   = 10 * time.Minute
)

type businessNameEntry struct {
	name string
	at   time.Time
}

var businessNameCache = struct {
	sync.Mutex
	m map[string]businessNameEntry
}{m: map[string]businessNameEntry{}}

func (s *Server) businessName(r *http.Request, id string) string {
	businessNameCache.Lock()
	if e, ok := businessNameCache.m[id]; ok && time.Since(e.at) < businessNameCacheTTL {
		businessNameCache.Unlock()
		return e.name
	}
	businessNameCache.Unlock()
	b, err := s.Store.GetBusiness(r.Context(), id)
	if err != nil {
		return ""
	}
	businessNameCache.Lock()
	if len(businessNameCache.m) > 5000 {
		businessNameCache.m = map[string]businessNameEntry{}
	}
	businessNameCache.m[id] = businessNameEntry{name: b.Name, at: time.Now()}
	businessNameCache.Unlock()
	return b.Name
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
	limit := signedListDefaultLimit
	if v := r.URL.Query().Get("limit"); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 {
			limit = n
		}
	}
	if limit > signedListMaxLimit {
		limit = signedListMaxLimit
	}
	offset := 0
	if v := r.URL.Query().Get("cursor"); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 {
			offset = n
		}
	}
	list, next, err := s.signedDocumentsFor(r, u, offset, limit)
	if err != nil {
		writeStorageErr(w, err)
		return
	}
	resp := map[string]any{"documents": list}
	if next > 0 {
		resp["nextCursor"] = strconv.Itoa(next)
	}
	writeJSON(w, 200, resp)
}

// signerVisiblePackage reports whether a package belongs in personal history.
// An older trash flag hides a package unless it was fully signed.
func signerVisiblePackage(p store.Package) bool {
	return !store.PackageInTrash(p)
}

func (s *Server) signerIndexRows(r *http.Request, u store.User) ([]store.SignerIndexEntry, error) {
	seen := map[string]bool{}
	var keys []store.SignerIndexEntry
	add := func(pk string) error {
		rows, err := s.Store.ListSignerIndex(r.Context(), pk)
		if err != nil {
			return err
		}
		for _, row := range rows {
			if row.Kind != "" && row.Kind != store.SignerKindClient {
				continue
			}
			id := row.BusinessID + "/" + row.PackageID
			if seen[id] {
				continue
			}
			seen[id] = true
			keys = append(keys, row)
		}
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
	sort.SliceStable(keys, func(i, j int) bool {
		return keys[i].SignedAt.After(keys[j].SignedAt)
	})
	return keys, nil
}

// signedDocumentsFor returns one page of the list. It reads the package for
// each row on the page only, and never loads a snapshot. next is 0 at the end.
func (s *Server) signedDocumentsFor(r *http.Request, u store.User, offset, limit int) ([]signedDocumentView, int, error) {
	keys, err := s.signerIndexRows(r, u)
	if err != nil {
		return nil, 0, err
	}
	out := []signedDocumentView{}
	i := offset
	for ; i < len(keys) && len(out) < limit; i++ {
		row := keys[i]
		p, err := s.Store.GetPackage(r.Context(), row.BusinessID, row.PackageID)
		if err != nil {
			if store.IsUnavailable(err) {
				return nil, 0, err
			}
			continue
		}
		view, ok := s.signedDocumentSummary(r, u, p)
		if !ok {
			continue
		}
		out = append(out, view)
	}
	next := 0
	if i < len(keys) {
		next = i
	}
	return out, next, nil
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

func clientSignedAt(p store.Package, clientIdx []int) time.Time {
	var signedAt time.Time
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
	return signedAt
}

// signedDocumentSummary builds a list row without loading the snapshot.
func (s *Server) signedDocumentSummary(r *http.Request, u store.User, p store.Package) (signedDocumentView, bool) {
	clientIdx := store.ClientIndexesForUser(u, p)
	if len(clientIdx) == 0 || !signerVisiblePackage(p) {
		return signedDocumentView{}, false
	}
	finishedAvail := p.Status == store.PkgSigned && (p.SignedPDFKey != "" || signedDocsReady(p))
	return signedDocumentView{
		BusinessID:           p.BusinessID,
		BusinessName:         s.businessName(r, p.BusinessID),
		PackageID:            p.ID,
		PackageName:          p.Name,
		Status:               p.Status,
		SignedAt:             clientSignedAt(p, clientIdx),
		ClientIndexes:        clientIdx,
		FinishedPDFAvailable: finishedAvail,
		WaitingForCompany:    packages.WaitingForCompany(p),
		SeparateDocumentPDFs: len(p.DocumentPDFs) > 0,
		Agreements:           []signedAgreementView{},
	}, true
}

func (s *Server) signedDocumentView(r *http.Request, u store.User, p store.Package) (signedDocumentView, bool) {
	view, ok := s.signedDocumentSummary(r, u, p)
	if !ok {
		return signedDocumentView{}, false
	}
	agreements, allAgreements := s.signedAgreementsFor(r, p, view.ClientIndexes)
	view.Agreements = agreements
	view.CombinedPDFAvailable = (view.FinishedPDFAvailable || view.WaitingForCompany) && (allAgreements || len(agreements) == 1)
	return view, true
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

// signedAgreementsFor lists the agreements this signer may see, and whether
// that is every agreement in the package. If the snapshot cannot be read it
// fails closed: only client 1, who is part of every agreement, gets the list.
func (s *Server) signedAgreementsFor(r *http.Request, p store.Package, clientIdx []int) ([]signedAgreementView, bool) {
	out := []signedAgreementView{}
	summaries, _, _, _ := s.Packages.ListPackageDocuments(r.Context(), p)
	snap, err := s.Packages.LoadSnapshot(r.Context(), p)
	if err != nil {
		onlyFirst := len(clientIdx) > 0
		for _, idx := range clientIdx {
			if idx > 1 {
				onlyFirst = false
			}
		}
		if !onlyFirst {
			return out, false
		}
		for _, d := range summaries {
			out = append(out, signedAgreementView{Index: d.Index, Name: d.Name, Filename: d.Filename})
		}
		return out, true
	}
	allow := map[int]bool{}
	for i, d := range snap.Documents {
		for _, idx := range clientIdx {
			if d.IncludesClient(idx) {
				allow[i+1] = true
				break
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

func (s *Server) writeSignerPDF(w http.ResponseWriter, r *http.Request, u store.User, p store.Package, data []byte, kind, filename string) {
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
}

func (s *Server) handleSignedDocumentPDF(w http.ResponseWriter, r *http.Request) {
	u, p, view, ok := s.loadSignedDocument(w, r)
	if !ok {
		return
	}
	finished := p.Status == store.PkgSigned && (p.SignedPDFKey != "" || signedDocsReady(p))
	waiting := !finished && packages.WaitingForCompany(p) && p.SnapshotKey != ""
	if !finished && !waiting {
		writeErr(w, 404, "the finished signed PDF is not ready yet")
		return
	}
	// On multi-client packages where this signer is only on a subset of
	// agreements, never serve the whole-package PDF (finished or waiting copy),
	// which contains another client's private agreement.
	_, allIncluded := s.signedAgreementsFor(r, p, view.ClientIndexes)
	if !allIncluded {
		if len(view.Agreements) == 1 {
			data, kind, filename, derr := s.Packages.DocumentPDFForPackage(r.Context(), p, view.Agreements[0].Index-1, false)
			if derr != nil {
				writeDocPDFErr(w, derr)
				return
			}
			s.writeSignerPDF(w, r, u, p, data, kind, filename)
			return
		}
		writeErr(w, 403, "download each of your agreements separately from this page")
		return
	}
	if waiting {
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
	key := p.SignedPDFKey
	if key == "" && len(p.DocumentPDFs) > 0 {
		writeErr(w, 404, "the finished signed PDF is not ready yet")
		return
	}
	blob, err := s.Store.GetBlob(r.Context(), key)
	if err != nil {
		writeLookupErr(w, err, 404, "signed PDF not found")
		return
	}
	s.writeSignerPDF(w, r, u, p, blob.Bytes, packages.PDFKindSigned, "signed-"+p.ID+".pdf")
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
	w.Header().Set("X-Signing-Pdf-Scope", "document")
	s.writeSignerPDF(w, r, u, p, data, kind, filename)
}
