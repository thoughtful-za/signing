package httpapi

import (
	"encoding/base64"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/thoughtful-za/signing/internal/business"
	"github.com/thoughtful-za/signing/internal/packages"
	"github.com/thoughtful-za/signing/internal/pdf"
	"github.com/thoughtful-za/signing/internal/store"
)

// Package review for the business signer.
//
// GET /v1/businesses/{id}/packages/{pid}/review returns everything the
// "Review and sign" page needs in one call: the package, the frozen document
// text as sent, the client's completed values and marks (with images), who
// still has to sign, and whether the signed-in member can sign for the
// company. When they cannot, it says exactly why.

type reviewBlocker struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

type reviewDocument struct {
	TemplateID               string        `json:"templateId"`
	Name                     string        `json:"name"`
	Kind                     string        `json:"kind,omitempty"`
	HeaderHTML               string        `json:"headerHtml"`
	BodyHTML                 string        `json:"bodyHtml"`
	FooterHTML               string        `json:"footerHtml"`
	Fields                   []store.Field `json:"fields"`
	RequireInitialsEveryPage bool          `json:"requireInitialsEveryPage"`
	InitialsCorner           string        `json:"initialsCorner"`
	SigningTitles            []string      `json:"signingTitles"`
	CompanySignerID          string        `json:"companySignerId,omitempty"`
}

type reviewMark struct {
	FieldID   string    `json:"fieldId"`
	Kind      string    `json:"kind"`
	Method    string    `json:"method"`
	AppliedAt time.Time `json:"appliedAt"`
	Bulk      bool      `json:"bulk"`
	ImagePNG  string    `json:"imagePng,omitempty"`
}

func imageDataURL(raw []byte) string {
	img, format, _, _, err := pdf.DecodeStoredImage(raw)
	if err != nil {
		return ""
	}
	mime := "image/png"
	if strings.EqualFold(format, "JPG") || strings.EqualFold(format, "JPEG") {
		mime = "image/jpeg"
	}
	return "data:" + mime + ";base64," + base64.StdEncoding.EncodeToString(img)
}

// blobDataURL returns the image as a data URL. A missing image gives "";
// a storage failure is kept in blobErr so the review answers 503 instead of
// showing a document with its signatures missing.
func (s *Server) blobDataURL(r *http.Request, key string, blobErr *error) string {
	if key == "" {
		return ""
	}
	blob, err := s.Store.GetBlob(r.Context(), key)
	if err != nil {
		if !errors.Is(err, store.ErrNotFound) && *blobErr == nil {
			*blobErr = err
		}
		return ""
	}
	return imageDataURL(blob.Bytes)
}

// routedToMember reports whether the frozen documents name this member's Title
// or this member as the business signer.
func routedToMember(snap store.PackageSnapshot, m store.Member) bool {
	for _, d := range snap.Documents {
		for _, title := range d.SigningTitles {
			if title == m.Title {
				return true
			}
		}
		if d.CompanySignerID != "" && d.CompanySignerID == m.UserID {
			return true
		}
	}
	return false
}

func needsCompanySignature(snap store.PackageSnapshot) bool {
	for _, d := range snap.Documents {
		if len(d.SigningTitles) > 0 || d.CompanySignerID != "" {
			return true
		}
		for _, f := range d.Fields {
			if store.IsCompanyParty(f.Party) && (f.Type == store.FieldSignature || f.Type == store.FieldInitials) {
				return true
			}
		}
	}
	return false
}

// canSeePackage is the view rule plus the routed business signer, who must be
// able to open a package sent to their Title even when their Specimen is off.
func (s *Server) canSeePackage(r *http.Request, m store.Member, p store.Package) (bool, error) {
	if store.PackageInTrash(p) && m.Role != store.RoleAdmin && m.Role != store.RoleFiler {
		return false, nil
	}
	var tmpls []store.Template
	if business.PackageViewNeedsTemplates(m, p) {
		var err error
		tmpls, err = s.Store.ListTemplates(r.Context(), m.BusinessID)
		if err != nil {
			return false, store.StorageFault(err)
		}
	}
	check := p
	check.DeletedAt = nil
	if business.CanViewPackage(m, check, tmpls) {
		return true, nil
	}
	if p.SnapshotKey == "" {
		return false, nil
	}
	snap, err := s.Packages.LoadSnapshot(r.Context(), p)
	if err != nil {
		if errors.Is(err, packages.ErrLegacyPackage) {
			return false, nil
		}
		// A snapshot that cannot be read is not "you cannot view this document".
		var blobErr error
		if _, blobErr = s.Store.GetBlob(r.Context(), p.SnapshotKey); blobErr != nil && !errors.Is(blobErr, store.ErrNotFound) {
			return false, store.StorageFault(blobErr)
		}
		return false, nil
	}
	return routedToMember(snap, m), nil
}

// canActOnPackage checks that the caller may see the package named in the
// route before changing it. A missing package is left to the service.
func (s *Server) canActOnPackage(r *http.Request, m store.Member) bool {
	p, err := s.Store.GetPackage(r.Context(), m.BusinessID, r.PathValue("pid"))
	if err != nil {
		return true
	}
	seen, _ := s.canSeePackage(r, m, p)
	return seen
}

func (s *Server) handlePackageReview(w http.ResponseWriter, r *http.Request) {
	u, m, b, ok := s.memberOf(w, r, r.PathValue("id"))
	if !ok {
		return
	}
	viaAPIKey := strings.HasPrefix(r.Header.Get("Authorization"), "Bearer ")
	p, err := s.Store.GetPackage(r.Context(), m.BusinessID, r.PathValue("pid"))
	if err != nil {
		writeLookupErr(w, err, 404, "document not found")
		return
	}
	seen, serr := s.canSeePackage(r, m, p)
	if serr != nil {
		writeStorageErr(w, serr)
		return
	}
	if !seen {
		writeErr(w, 403, "you cannot view this document")
		return
	}
	if !viaAPIKey {
		s.Packages.RecordView(r.Context(), m, p, "viewed_dashboard", clientIP(r), r.UserAgent())
	}

	resp := map[string]any{
		"package":      p,
		"businessName": b.Name,
		"documents":    []reviewDocument{},
		"legacy":       false,
	}

	var snap store.PackageSnapshot
	haveSnap := false
	if p.SnapshotKey != "" {
		if sn, err := s.Packages.LoadSnapshot(r.Context(), p); err == nil {
			snap, haveSnap = sn, true
		} else if _, berr := s.Store.GetBlob(r.Context(), p.SnapshotKey); berr != nil && !errors.Is(berr, store.ErrNotFound) {
			writeStorageErr(w, berr)
			return
		}
	}
	if p.Status != store.PkgDraft && !haveSnap {
		resp["legacy"] = true
	}

	docs := []reviewDocument{}
	if !haveSnap && p.Status == store.PkgDraft {
		for _, tid := range p.TemplateIDs {
			t, err := s.Store.GetTemplate(r.Context(), p.BusinessID, tid)
			if err != nil {
				continue
			}
			fields := t.Fields
			if fields == nil {
				fields = []store.Field{}
			}
			titles := t.SigningTitles
			if titles == nil {
				titles = []string{}
			}
			docs = append(docs, reviewDocument{
				TemplateID: t.ID, Name: t.Name, Kind: t.Kind,
				HeaderHTML: pdf.RewritePictureSrc(pdf.SanitizeHTML(t.HeaderHTML), "/api/v1/businesses/"+p.BusinessID+"/pictures/"),
				BodyHTML:   pdf.RewritePictureSrc(pdf.SanitizeHTML(t.BodyHTML), "/api/v1/businesses/"+p.BusinessID+"/pictures/"),
				FooterHTML: pdf.RewritePictureSrc(pdf.SanitizeHTML(t.FooterHTML), "/api/v1/businesses/"+p.BusinessID+"/pictures/"),
				Fields: fields, RequireInitialsEveryPage: t.RequireInitialsEveryPage, InitialsCorner: t.InitialsCorner,
				SigningTitles: titles, CompanySignerID: t.CompanySignerID,
			})
		}
	}
	if haveSnap {
		for _, d := range snap.Documents {
			fields := d.Fields
			if fields == nil {
				fields = []store.Field{}
			}
			titles := d.SigningTitles
			if titles == nil {
				titles = []string{}
			}
			docs = append(docs, reviewDocument{
				TemplateID: d.TemplateID, Name: d.Name, Kind: d.Kind,
				HeaderHTML: pdf.RewritePictureSrc(pdf.SanitizeHTML(d.HeaderHTML), "/api/v1/businesses/"+p.BusinessID+"/pictures/"),
				BodyHTML:   pdf.RewritePictureSrc(pdf.SanitizeHTML(d.BodyHTML), "/api/v1/businesses/"+p.BusinessID+"/pictures/"),
				FooterHTML: pdf.RewritePictureSrc(pdf.SanitizeHTML(d.FooterHTML), "/api/v1/businesses/"+p.BusinessID+"/pictures/"),
				Fields: fields, RequireInitialsEveryPage: d.RequireInitialsEveryPage, InitialsCorner: d.InitialsCorner,
				SigningTitles: titles, CompanySignerID: d.CompanySignerID,
			})
		}
	}
	resp["documents"] = docs
	resp["packageBlockLookup"] = haveSnap && pdf.PackageHeaderFooterFor(snap.RendererVersion)

	var blobErr error
	marks := []reviewMark{}
	for _, mk := range p.Marks {
		marks = append(marks, reviewMark{
			FieldID: mk.FieldID, Kind: mk.Kind, Method: mk.Method, AppliedAt: mk.AppliedAt, Bulk: mk.Bulk,
			ImagePNG: s.blobDataURL(r, mk.ImageKey, &blobErr),
		})
	}
	resp["marks"] = marks

	clientDone := p.ClientCompletedAt != nil
	needsCompany := haveSnap && needsCompanySignature(snap)
	routed := haveSnap && routedToMember(snap, m)
	waiting := !store.PackageInTrash(p) && needsCompany && clientDone &&
		(p.Status == store.PkgPendingReview || p.Status == store.PkgHalfSigned)

	type signer struct {
		UserID          string `json:"userId"`
		Name            string `json:"name"`
		Title           string `json:"title"`
		SpecimenEnabled bool   `json:"specimenEnabled"`
		SpecimenSaved   bool   `json:"specimenSaved"`
	}
	titles := []string{}
	seenTitle := map[string]bool{}
	signerIDs := []string{}
	for _, d := range snap.Documents {
		for _, t := range d.SigningTitles {
			if !seenTitle[t] {
				seenTitle[t] = true
				titles = append(titles, t)
			}
		}
		if d.CompanySignerID != "" {
			signerIDs = append(signerIDs, d.CompanySignerID)
		}
	}
	members, err := s.Store.ListMembers(r.Context(), m.BusinessID)
	if err != nil {
		writeStorageErr(w, err)
		return
	}
	eligible := []signer{}
	for _, mm := range members {
		if mm.Status != store.MemberActive {
			continue
		}
		match := false
		for _, t := range titles {
			if mm.Title == t {
				match = true
			}
		}
		for _, id := range signerIDs {
			if mm.UserID == id {
				match = true
			}
		}
		if !match {
			continue
		}
		saved := false
		if sp, err := s.Store.GetSpecimen(r.Context(), m.BusinessID, mm.UserID); err == nil && sp.ActiveVersion > 0 {
			saved = true
		} else if err != nil && !errors.Is(err, store.ErrNotFound) {
			writeStorageErr(w, err)
			return
		}
		eligible = append(eligible, signer{UserID: mm.UserID, Name: mm.Name, Title: mm.Title, SpecimenEnabled: mm.SpecimenEnabled, SpecimenSaved: saved})
	}
	signedSigKey, signedIniKey := "", ""
	if p.Status == store.PkgSigned {
		var ierr error
		signedSigKey, signedIniKey, ierr = s.Packages.RecordedCompanySpecimenImages(r.Context(), p)
		if ierr != nil {
			writeStorageErr(w, ierr)
			return
		}
	}
	companySignedByName := ""
	if p.CompanySignedBy != "" {
		if cm, err := s.Store.GetMember(r.Context(), m.BusinessID, p.CompanySignedBy); err == nil {
			companySignedByName = cm.Name
		} else if !errors.Is(err, store.ErrNotFound) {
			writeStorageErr(w, err)
			return
		}
	}
	resp["company"] = map[string]any{
		"needsCompany":  needsCompany,
		"signingTitles": titles,
		"eligible":      eligible,
		"signedBy":      p.CompanySignedBy,
		"signedByName":  companySignedByName,
		"specimenVer":   p.CompanySpecimenVer,
		// After the business signed, the images recorded at that moment, so the
		// screen shows the same signature as the finished PDF even if the
		// signer saved a new Specimen later.
		"signedSignaturePng": s.blobDataURL(r, signedSigKey, &blobErr),
		"signedInitialsPng":  s.blobDataURL(r, signedIniKey, &blobErr),
		"autoSign":           p.AutoSign,
		"waitingCompany":     waiting,
	}

	spec, specErr := s.Store.GetSpecimen(r.Context(), m.BusinessID, m.UserID)
	specSaved := specErr == nil && spec.ActiveVersion > 0
	sigImg, iniImg := "", ""
	if specSaved {
		// Use the active Specimen's own image keys. Older history can hold two
		// rows with the same version number, so the first matching row can be
		// an older image.
		sigKey, iniKey := spec.SignatureKey, spec.InitialsKey
		sigImg = s.blobDataURL(r, sigKey, &blobErr)
		iniImg = s.blobDataURL(r, iniKey, &blobErr)
	}
	if blobErr != nil {
		writeStorageErr(w, blobErr)
		return
	}
	if specErr != nil && !errors.Is(specErr, store.ErrNotFound) {
		writeStorageErr(w, specErr)
		return
	}
	resp["viewer"] = map[string]any{
		"userId":          m.UserID,
		"name":            m.Name,
		"title":           m.Title,
		"role":            m.Role,
		"totpEnabled":     u.TOTPEnabled,
		"specimenEnabled": m.SpecimenEnabled,
		"specimenSaved":   specSaved,
		"specimenVersion": spec.ActiveVersion,
		"signaturePng":    sigImg,
		"initialsPng":     iniImg,
		"routed":          routed,
		"viaApiKey":       viaAPIKey,
		"canManageTeam":   m.Role == store.RoleAdmin,
	}

	blockers := []reviewBlocker{}
	add := func(code, msg string) { blockers = append(blockers, reviewBlocker{Code: code, Message: msg}) }
	if store.PackageInTrash(p) {
		add("deleted", "This package is in the Trash, so it cannot be signed.")
	}
	switch p.Status {
	case store.PkgSigned:
		add("already_signed", "This package is already signed by everyone.")
	case store.PkgDeclined:
		add("declined", "This package was declined.")
	case store.PkgCancelled:
		add("cancelled", "This package was cancelled.")
	case store.PkgDraft:
		add("draft", "This package has not been sent to the client yet.")
	}
	if p.Status != store.PkgDraft && !haveSnap && !store.PackageInTrash(p) {
		add("legacy", "This package was sent with an older version of Signing.co.za and cannot be signed here.")
	}
	if haveSnap && !needsCompany && p.Status != store.PkgSigned {
		add("no_company_signature", "This package does not need a business signature.")
	}
	if p.Status != store.PkgDraft && haveSnap && !clientDone && p.Status != store.PkgSigned && p.Status != store.PkgDeclined {
		add("client_not_finished", "The client has not finished signing yet.")
	}
	companyOpen := haveSnap && needsCompany && !store.PackageInTrash(p) && p.Status != store.PkgSigned && p.Status != store.PkgDeclined && p.Status != store.PkgCancelled && p.Status != store.PkgDraft
	if companyOpen {
		if !routed {
			who := strings.Join(titles, ", ")
			if who == "" {
				who = "the chosen business signer"
			}
			add("wrong_title", "This package is routed to "+who+", and your Title is "+m.Title+".")
		}
		if !u.TOTPEnabled {
			add("no_2fa", "Two-factor authentication (2FA) is not turned on for your account.")
		}
		// A Specimen that is not enabled is never used, even if it is saved.
		switch {
		case !m.SpecimenEnabled && !specSaved:
			add("specimen_not_enabled_not_saved", "Your Specimen is not enabled for this business, and you have not saved your signature and initials yet.")
		case !m.SpecimenEnabled:
			add("specimen_not_enabled", "Your Specimen is saved, but it is not enabled for this business, so it cannot be used to sign yet.")
		case !specSaved:
			add("specimen_not_saved", "Your Specimen is enabled, but you have not saved your signature and initials yet.")
		}
	}
	canSign := waiting && routed && u.TOTPEnabled && m.SpecimenEnabled && specSaved
	if canSign {
		blockers = []reviewBlocker{}
	}
	// Per-agreement business signing: each agreement that needs the business
	// shows whether it is signed, and if not, who is still needed.
	if haveSnap {
		viewerReady := u.TOTPEnabled && m.SpecimenEnabled && specSaved && (m.Status == "" || m.Status == store.MemberActive)
		if viaAPIKey {
			if owner, err := s.Store.GetMember(r.Context(), m.BusinessID, m.UserID); err == nil {
				m.Title = owner.Title
				viewerReady = u.TOTPEnabled && owner.SpecimenEnabled && specSaved && owner.Status == store.MemberActive
			}
		}
		states, aerr := s.Packages.CompanyAgreementStates(r.Context(), p, snap, m, viewerReady)
		if aerr != nil {
			writeStorageErr(w, aerr)
			return
		}
		resp["companyAgreements"] = states
		perDoc := len(p.CompanyDocSigns) > 0
		for _, st := range states {
			if st.NeedsCompany && st.Signed && p.Status != store.PkgSigned {
				perDoc = true
			}
		}
		resp["companyPerAgreement"] = perDoc || len(states) > 1
		if waiting {
			mine := false
			var still []string
			var stuck []string
			viewerSignedSome := false
			for _, st := range states {
				if !st.NeedsCompany || st.Signed {
					if st.ViewerSigned {
						viewerSignedSome = true
					}
					continue
				}
				if st.CanSign {
					mine = true
				}
				label := fmt.Sprintf("Agreement %d, \"%s\", still needs %s", st.Index, st.Name, st.Needed)
				if !st.SomeoneCanSign {
					label += ", but nobody on the team can sign it yet (they must be an active member with an enabled, saved Specimen)"
					stuck = append(stuck, label)
				}
				still = append(still, label)
			}
			if len(still) > 0 {
				resp["companyStillNeeded"] = strings.Join(still, ". ") + "."
			}
			if len(stuck) > 0 {
				resp["companyStuck"] = strings.Join(stuck, ". ") + "."
			}
			if viewerReady {
				canSign = mine
				if mine {
					blockers = []reviewBlocker{}
				} else if viewerSignedSome {
					kept := []reviewBlocker{}
					for _, b := range blockers {
						if b.Code != "wrong_title" {
							kept = append(kept, b)
						}
					}
					blockers = append([]reviewBlocker{{Code: "already_signed_yours", Message: "You have signed the agreements you can sign for the business. " + strings.Join(still, ". ") + "."}}, kept...)
				} else if !routed || len(p.CompanyDocSigns) > 0 {
					for i := range blockers {
						if blockers[i].Code == "wrong_title" {
							blockers[i].Message = "You cannot sign the agreements still waiting for the business. " + strings.Join(still, ". ") + ". Your job title is " + m.Title + "."
						}
					}
					if routed {
						blockers = append(blockers, reviewBlocker{Code: "not_allowed_remaining", Message: "You cannot sign the agreements still waiting for the business. " + strings.Join(still, ". ") + "."})
					}
				}
			} else {
				canSign = false
			}
		}
	}
	resp["countersign"] = map[string]any{
		"canSign":  canSign,
		"waiting":  waiting,
		"blockers": blockers,
	}

	// Same people who may send: the creator, an Admin or a Manager.
	mayDecline := p.CreatedBy == m.UserID || m.Role == store.RoleAdmin || m.Role == store.RoleManager
	canDecline := mayDecline && !store.PackageInTrash(p) && (p.Status == store.PkgSent || p.Status == store.PkgHalfSigned || p.Status == store.PkgPendingReview)
	resp["canDecline"] = canDecline
	mayTrash := m.Role == store.RoleAdmin || m.Role == store.RoleFiler
	resp["canMoveToTrash"] = mayTrash && !store.PackageHasBeenSigned(p) && !store.PackageInTrash(p)
	if store.PackageHasBeenSigned(p) {
		resp["trashBlockedReason"] = "This package has been signed, so it is kept forever and cannot be moved to Trash."
	}

	writeJSON(w, 200, resp)
}
