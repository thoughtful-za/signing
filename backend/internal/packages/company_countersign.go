package packages

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/thoughtful-za/signing/internal/audit"
	"github.com/thoughtful-za/signing/internal/pdf"
	"github.com/thoughtful-za/signing/internal/store"
)

// Manual business signing, one agreement at a time.
//
// Each agreement that needs the business (it lists business signing titles or
// names a business signer) must be signed by an active member with an enabled,
// saved Specimen who is allowed on THAT agreement: its chosen business signer,
// or, when no signer is chosen, a holder of one of its signing titles.
//
// When one person may sign every agreement that still needs the business, one
// click signs them all and records the business signature exactly as before
// (CompanySignedBy and its Specimen fields). When different agreements need
// different people, each person signs only the agreements they may sign, and
// each of those signatures is kept in CompanyDocSigns. The package stays in
// pending_review until every agreement that needs the business is signed.

// docNeedsCompanySigner reports whether an agreement is routed to a company
// signer: it lists business signing titles or names a business signer. This is
// the same test that decides whether a finished client signature waits for
// the business.
func docNeedsCompanySigner(d store.DocumentSnapshot) bool {
	if len(d.SigningTitles) > 0 || strings.TrimSpace(d.CompanySignerID) != "" {
		return true
	}
	// A Business signature or initials block also needs the business, even when
	// no signing title or person is chosen, as on the new-template default.
	for _, f := range d.Fields {
		if isCompanyParty(f.Party) && (f.Type == store.FieldSignature || f.Type == store.FieldInitials) {
			return true
		}
	}
	return false
}

// memberAllowedOnDoc reports whether m is allowed to sign agreement d for the
// company. The caller checks that m is active with an enabled, saved Specimen.
func memberAllowedOnDoc(m store.Member, d store.DocumentSnapshot) bool {
	if !docNeedsCompanySigner(d) {
		return false
	}
	if id := strings.TrimSpace(d.CompanySignerID); id != "" {
		return m.UserID == id
	}
	if len(d.SigningTitles) == 0 {
		// Nobody in particular is named, so any member who may sign for the
		// business can countersign.
		return true
	}
	for _, title := range d.SigningTitles {
		if title == m.Title {
			return true
		}
	}
	return false
}

func docSignFor(p store.Package, idx int) (store.CompanyDocSign, bool) {
	for _, ds := range p.CompanyDocSigns {
		if ds.Index == idx {
			return ds, true
		}
	}
	return store.CompanyDocSign{}, false
}

// companyProgress works out, for each agreement, whether the business has
// signed it. legacy is the member recorded as the whole-package business signer
// while the package is still waiting (a sealing attempt that did not finish,
// recorded before per-agreement signing). Their signature counts on the
// agreements they were allowed to sign.
type companyProgress struct {
	needed []int
	signed map[int]bool
}

func (s *Service) companyProgress(ctx context.Context, p store.Package, snap store.PackageSnapshot) (companyProgress, error) {
	cp := companyProgress{signed: map[int]bool{}}
	var legacy *store.Member
	if len(p.CompanyDocSigns) == 0 && p.CompanySignedBy != "" && p.Status != store.PkgSigned {
		m, err := s.Store.GetMember(ctx, p.BusinessID, p.CompanySignedBy)
		if err == nil {
			legacy = &m
		} else if !errors.Is(err, store.ErrNotFound) {
			return cp, store.StorageFault(err)
		}
	}
	for i, d := range snap.Documents {
		if !docNeedsCompanySigner(d) {
			continue
		}
		cp.needed = append(cp.needed, i)
		if _, ok := docSignFor(p, i); ok {
			cp.signed[i] = true
			continue
		}
		if legacy != nil && memberAllowedOnDoc(*legacy, d) {
			cp.signed[i] = true
		}
	}
	return cp, nil
}

func (cp companyProgress) allSigned() bool {
	for _, i := range cp.needed {
		if !cp.signed[i] {
			return false
		}
	}
	return true
}

func (cp companyProgress) unsigned() []int {
	var out []int
	for _, i := range cp.needed {
		if !cp.signed[i] {
			out = append(out, i)
		}
	}
	return out
}

func joinOr(items []string) string {
	switch len(items) {
	case 0:
		return ""
	case 1:
		return items[0]
	}
	return strings.Join(items[:len(items)-1], ", ") + " or " + items[len(items)-1]
}

func agreementLabel(d store.DocumentSnapshot, idx int) string {
	name := strings.TrimSpace(d.Name)
	if name == "" {
		name = fmt.Sprintf("Agreement %d", idx+1)
	}
	return fmt.Sprintf("Agreement %d, \"%s\",", idx+1, name)
}

// neededWho describes who may sign an agreement for the business.
func neededWho(d store.DocumentSnapshot, members []store.Member) string {
	if id := strings.TrimSpace(d.CompanySignerID); id != "" {
		for _, m := range members {
			if m.UserID == id {
				if m.Title != "" {
					return m.Name + " (" + m.Title + ")"
				}
				return m.Name
			}
		}
		return "the chosen business signer"
	}
	if len(d.SigningTitles) == 0 {
		return "a business signer"
	}
	return joinOr(d.SigningTitles)
}

func specimenUsable(ctx context.Context, s *Service, bizID string, m store.Member) (bool, error) {
	if m.Status != store.MemberActive || !m.SpecimenEnabled {
		return false, nil
	}
	spec, err := s.Store.GetSpecimen(ctx, bizID, m.UserID)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return false, nil
		}
		return false, store.StorageFault(err)
	}
	return spec.ActiveVersion > 0 && spec.SignatureKey != "", nil
}

// stillNeededSentence names each unsigned agreement and who is needed.
func stillNeededSentence(ctx context.Context, s *Service, p store.Package, snap store.PackageSnapshot, unsigned []int, members []store.Member) (string, error) {
	var parts []string
	for _, i := range unsigned {
		d := snap.Documents[i]
		part := agreementLabel(d, i) + " still needs " + neededWho(d, members)
		anyone := false
		for _, m := range members {
			if !memberAllowedOnDoc(m, d) {
				continue
			}
			ok, err := specimenUsable(ctx, s, p.BusinessID, m)
			if err != nil {
				return "", err
			}
			if ok {
				anyone = true
				break
			}
		}
		if !anyone {
			part += ", but nobody on the team can sign it yet (they must be an active member with an enabled, saved Specimen)"
		}
		parts = append(parts, part)
	}
	if len(parts) == 0 {
		return "", nil
	}
	return strings.Join(parts, ". ") + ".", nil
}

// Countersign signs, for the business, every agreement the actor is allowed to
// sign that is not signed yet. See the note at the top of this file.
func (s *Service) Countersign(ctx context.Context, actor store.Member, u store.User, pkgID string) (store.Package, error) {
	p, err := s.Store.GetPackage(ctx, actor.BusinessID, pkgID)
	if err != nil {
		return store.Package{}, err
	}
	if !actor.SpecimenEnabled || !u.TOTPEnabled {
		return store.Package{}, fmt.Errorf("an enabled Specimen and 2FA are required to countersign")
	}
	if actor.Status != "" && actor.Status != store.MemberActive {
		return store.Package{}, fmt.Errorf("only an active member can sign for the business")
	}
	if store.PackageInTrash(p) {
		return store.Package{}, fmt.Errorf("this package is in the Trash, so it cannot be signed for the business")
	}
	if p.Status != store.PkgPendingReview && p.Status != store.PkgHalfSigned {
		return store.Package{}, fmt.Errorf("this package is not waiting for a business signature")
	}
	// half-signed is also set as soon as the client places a first mark, so it
	// does not mean the client has finished. Only a recorded client completion
	// allows the business signature.
	if p.ClientCompletedAt == nil {
		return store.Package{}, fmt.Errorf("the client has not finished signing yet")
	}
	snap, err := s.LoadSnapshot(ctx, p)
	if err != nil {
		return store.Package{}, err
	}
	spec, err := s.Store.GetSpecimen(ctx, actor.BusinessID, actor.UserID)
	if err != nil && !errors.Is(err, store.ErrNotFound) {
		return store.Package{}, store.StorageFault(err)
	}
	if err != nil || spec.ActiveVersion == 0 {
		return store.Package{}, fmt.Errorf("register your Specimen signature first")
	}
	members, err := s.Store.ListMembers(ctx, actor.BusinessID)
	if err != nil {
		return store.Package{}, store.StorageFault(err)
	}

	var needed []int
	for i, d := range snap.Documents {
		if docNeedsCompanySigner(d) {
			needed = append(needed, i)
		}
	}
	if len(needed) == 0 {
		// Older behaviour for a package routed to nobody in particular.
		return store.Package{}, fmt.Errorf("this package is not routed to your Title")
	}

	// Record this person's signature on the agreements they may sign, without
	// overwriting a signature another business signer saved at the same moment.
	var signedNow []int
	var remaining []int
	retrySealOnly := false
	p, err = s.updatePackage(ctx, p.BusinessID, p.ID, func(cur *store.Package) (bool, error) {
		signedNow, remaining, retrySealOnly = nil, nil, false
		if store.PackageInTrash(*cur) {
			return false, fmt.Errorf("this package is in the Trash, so it cannot be signed for the business")
		}
		if cur.Status != store.PkgPendingReview && cur.Status != store.PkgHalfSigned {
			return false, fmt.Errorf("this package is not waiting for a business signature")
		}
		cp, err := s.companyProgress(ctx, *cur, snap)
		if err != nil {
			return false, err
		}
		unsigned := cp.unsigned()
		if len(unsigned) == 0 {
			// Every agreement is signed but sealing did not finish. Retry it.
			retrySealOnly = true
			return false, nil
		}
		var mine []int
		alreadyMine := false
		for _, i := range unsigned {
			if memberAllowedOnDoc(actor, snap.Documents[i]) {
				mine = append(mine, i)
			}
		}
		for _, ds := range cur.CompanyDocSigns {
			if ds.SignedBy == actor.UserID {
				alreadyMine = true
			}
		}
		if len(mine) == 0 {
			still, err := stillNeededSentence(ctx, s, *cur, snap, unsigned, members)
			if err != nil {
				return false, err
			}
			if alreadyMine {
				return false, fmt.Errorf("you have already signed the agreements you can sign for the business. %s", still)
			}
			routedAnywhere := false
			for _, i := range needed {
				if memberAllowedOnDoc(actor, snap.Documents[i]) {
					routedAnywhere = true
				}
			}
			if !routedAnywhere && len(cur.CompanyDocSigns) == 0 && cur.CompanySignedBy == "" {
				// Same wording as before for someone not routed to the package.
				return false, fmt.Errorf("this package is not routed to your Title. %s", still)
			}
			return false, fmt.Errorf("you cannot sign the agreements still waiting for the business. %s", still)
		}

		// Agreements already signed by the old whole-package signer are kept
		// as that person's per-agreement signatures.
		signs := append([]store.CompanyDocSign(nil), cur.CompanyDocSigns...)
		if len(signs) == 0 && cur.CompanySignedBy != "" {
			for _, i := range cp.needed {
				if cp.signed[i] {
					signs = append(signs, store.CompanyDocSign{
						Index: i, SignedBy: cur.CompanySignedBy, SpecimenVer: cur.CompanySpecimenVer,
						SigKey: cur.CompanySpecimenSigKey, IniKey: cur.CompanySpecimenIniKey, SignedAt: cur.UpdatedAt,
					})
				}
			}
		}
		now := time.Now().UTC()
		for _, i := range mine {
			signs = append(signs, store.CompanyDocSign{
				Index: i, SignedBy: actor.UserID, SignerName: actor.Name, SignerTitle: actor.Title,
				SpecimenVer: spec.ActiveVersion, SigKey: spec.SignatureKey, IniKey: spec.InitialsKey, SignedAt: now,
			})
		}
		signedNow = mine

		after := map[int]bool{}
		for _, ds := range signs {
			after[ds.Index] = true
		}
		allDone := true
		for _, i := range needed {
			if !after[i] {
				allDone = false
				remaining = append(remaining, i)
			}
		}
		signers := map[string]bool{}
		for _, ds := range signs {
			signers[ds.SignedBy] = true
		}
		if allDone && len(signers) == 1 {
			// One person signed every agreement: record it as before.
			cur.CompanyDocSigns = nil
			recordSpecimenImages(cur, actor.UserID, spec)
			if cur.CompanySignedBy != actor.UserID {
				cur.CompanySpecimenSigKey = spec.SignatureKey
				cur.CompanySpecimenIniKey = spec.InitialsKey
			}
			cur.CompanySignedBy = actor.UserID
			cur.CompanySpecimenVer = spec.ActiveVersion
			if snap.SignerIdentity {
				if cur.Fields == nil {
					cur.Fields = map[string]store.FieldValue{}
				}
				fillSignerIdentityValues(snap, cur.Fields, actor, mine...)
			}
		} else {
			cur.CompanyDocSigns = signs
			if allDone {
				// Several people signed. The package-level fields name the
				// person who signed last; each agreement's PDF uses its own.
				cur.CompanySignedBy = actor.UserID
				cur.CompanySpecimenVer = spec.ActiveVersion
				cur.CompanySpecimenSigKey = spec.SignatureKey
				cur.CompanySpecimenIniKey = spec.InitialsKey
			}
			if snap.SignerIdentity {
				if cur.Fields == nil {
					cur.Fields = map[string]store.FieldValue{}
				}
				fillSignerIdentityValues(snap, cur.Fields, actor, mine...)
			}
		}
		cur.UpdatedAt = now
		return true, nil
	})
	if err != nil {
		return store.Package{}, err
	}
	if retrySealOnly {
		return s.seal(ctx, p, snap)
	}
	names := make([]string, 0, len(signedNow))
	for _, i := range signedNow {
		names = append(names, fmt.Sprintf("%d", i+1))
	}
	detail := fmt.Sprintf("specimen v%d", spec.ActiveVersion)
	if len(snap.Documents) > 1 {
		detail += "; agreement " + strings.Join(names, ", ")
	}
	_, _ = s.Audit.Append(ctx, audit.Entry{
		PackageID: p.ID, BusinessID: p.BusinessID, Action: "countersigned", State: p.Status,
		ActorType: "member", UserID: actor.UserID, Name: actor.Name, Title: actor.Title, Role: actor.Role,
		Detail: detail,
	})
	if len(remaining) > 0 {
		return p, nil
	}
	return s.seal(ctx, p, snap)
}

// CompanyAgreementStates describes each agreement's business signature for the
// package page, from the point of view of viewer.
// CompanyAgreementState describes one agreement's business signature for the
// package page.
type CompanyAgreementState struct {
	Index          int        `json:"index"` // from 1
	Name           string     `json:"name"`
	NeedsCompany   bool       `json:"needsCompany"`
	Signed         bool       `json:"signed"`
	SignedBy       string     `json:"signedBy,omitempty"`
	SignedByName   string     `json:"signedByName,omitempty"`
	SignedByTitle  string     `json:"signedByTitle,omitempty"`
	SignedAt       *time.Time `json:"signedAt,omitempty"`
	Needed         string     `json:"needed,omitempty"`
	NeededTitles   []string   `json:"neededTitles,omitempty"`
	NeededSignerID string     `json:"neededSignerId,omitempty"`
	CanSign        bool       `json:"canSign"`
	ViewerSigned   bool       `json:"viewerSigned"`
	SomeoneCanSign bool       `json:"someoneCanSign"`
	Eligible       []string   `json:"eligible,omitempty"`
}

func (s *Service) CompanyAgreementStates(ctx context.Context, p store.Package, snap store.PackageSnapshot, viewer store.Member, viewerReady bool) ([]CompanyAgreementState, error) {
	members, err := s.Store.ListMembers(ctx, p.BusinessID)
	if err != nil {
		return nil, store.StorageFault(err)
	}
	cp, err := s.companyProgress(ctx, p, snap)
	if err != nil {
		return nil, err
	}
	names := map[string]store.Member{}
	for _, m := range members {
		names[m.UserID] = m
	}
	out := []CompanyAgreementState{}
	for i, d := range snap.Documents {
		st := CompanyAgreementState{Index: i + 1, Name: d.Name, SomeoneCanSign: true}
		if !docNeedsCompanySigner(d) {
			out = append(out, st)
			continue
		}
		st.NeedsCompany = true
		if p.Status == store.PkgSigned && len(p.CompanyDocSigns) == 0 {
			st.Signed = p.CompanySignedBy != ""
			st.SignedBy = p.CompanySignedBy
		} else if ds, ok := docSignFor(p, i); ok {
			st.Signed = true
			st.SignedBy = ds.SignedBy
			st.SignedByName = ds.SignerName
			st.SignedByTitle = ds.SignerTitle
			t := ds.SignedAt
			st.SignedAt = &t
		} else if cp.signed[i] {
			st.Signed = true
			st.SignedBy = p.CompanySignedBy
		}
		if st.Signed {
			if m, ok := names[st.SignedBy]; ok {
				if st.SignedByName == "" {
					st.SignedByName = m.Name
				}
				if st.SignedByTitle == "" {
					st.SignedByTitle = m.Title
				}
			}
			st.ViewerSigned = st.SignedBy == viewer.UserID
			out = append(out, st)
			continue
		}
		st.Needed = neededWho(d, members)
		st.NeededTitles = d.SigningTitles
		st.NeededSignerID = strings.TrimSpace(d.CompanySignerID)
		st.SomeoneCanSign = false
		for _, m := range members {
			if !memberAllowedOnDoc(m, d) {
				continue
			}
			ok, err := specimenUsable(ctx, s, p.BusinessID, m)
			if err != nil {
				return nil, err
			}
			if ok {
				st.SomeoneCanSign = true
				st.Eligible = append(st.Eligible, m.Name+" ("+m.Title+")")
			}
		}
		waiting := !store.PackageInTrash(p) && p.ClientCompletedAt != nil && (p.Status == store.PkgPendingReview || p.Status == store.PkgHalfSigned)
		st.CanSign = waiting && viewerReady && memberAllowedOnDoc(viewer, d)
		out = append(out, st)
	}
	return out, nil
}

// docCompanyAssets returns, for each agreement, the business signature to draw
// when different agreements were signed by different people. It returns nil
// when the package has one business signer, so those PDFs are made as before.
func (s *Service) docCompanyAssets(ctx context.Context, p store.Package, snap store.PackageSnapshot) ([]*pdf.CompanySignAsset, error) {
	if len(p.CompanyDocSigns) == 0 {
		return nil, nil
	}
	out := make([]*pdf.CompanySignAsset, len(snap.Documents))
	cache := map[string]*pdf.CompanySignAsset{}
	for i, d := range snap.Documents {
		ds, ok := docSignFor(p, i)
		if !ok {
			if docNeedsCompanySigner(d) || !docHasCompanySign(d) {
				continue
			}
			// An agreement with company boxes but no signing titles or chosen
			// signer shows the last business signature, as the package does.
			ds = p.CompanyDocSigns[len(p.CompanyDocSigns)-1]
		}
		key := fmt.Sprintf("%s|%d|%s|%s", ds.SignedBy, ds.SpecimenVer, ds.SigKey, ds.IniKey)
		if a, ok := cache[key]; ok {
			out[i] = a
			continue
		}
		name, title := ds.SignerName, ds.SignerTitle
		if name == "" {
			if m, err := s.Store.GetMember(ctx, p.BusinessID, ds.SignedBy); err == nil {
				name, title = m.Name, m.Title
			} else if !errors.Is(err, store.ErrNotFound) {
				return nil, fmt.Errorf("could not load business signer: %w", store.StorageFault(err))
			}
		}
		sigKey, iniKey := ds.SigKey, ds.IniKey
		if sigKey == "" {
			spec, err := s.Store.GetSpecimen(ctx, p.BusinessID, ds.SignedBy)
			if err != nil {
				return nil, fmt.Errorf("could not load company specimen: %w", store.StorageFault(err))
			}
			sigKey, iniKey = spec.SignatureKey, spec.InitialsKey
		}
		if sigKey == "" {
			return nil, fmt.Errorf("company specimen signature image key is missing")
		}
		sigBlob, err := s.Store.GetBlob(ctx, sigKey)
		if err != nil {
			return nil, fmt.Errorf("company specimen signature image could not be loaded: %w", err)
		}
		var iniBytes []byte
		if iniKey != "" {
			if ib, err := s.Store.GetBlob(ctx, iniKey); err == nil {
				iniBytes = ib.Bytes
			} else if !errors.Is(err, store.ErrNotFound) {
				return nil, fmt.Errorf("company specimen initials image could not be loaded: %w", store.StorageFault(err))
			}
		}
		a := &pdf.CompanySignAsset{
			SignerName: name, SignerTitle: title, Action: "countersigned", SpecimenVersion: ds.SpecimenVer,
			SignatureBytes: sigBlob.Bytes, InitialsBytes: iniBytes, SignedAt: ds.SignedAt,
		}
		cache[key] = a
		out[i] = a
	}
	return out, nil
}

// docsForSeal is the snapshot's agreements for the combined PDF. When
// different agreements have different business signers, each agreement carries
// its own.
func docsForSeal(snap store.PackageSnapshot, docAssets []*pdf.CompanySignAsset) []pdf.DocumentInput {
	docs := renderDocsFromSnapshot(snap)
	if docAssets == nil {
		return docs
	}
	for i := range docs {
		if i < len(docAssets) {
			docs[i].CompanySignSet = true
			docs[i].CompanySign = docAssets[i]
		}
	}
	return docs
}

// companyRecordSigners lists every client and every business signer on the
// Signing Record of a combined PDF signed by several business signers. It
// returns nil otherwise, so the record is written as before.
func companyRecordSigners(p store.Package, docAssets []*pdf.CompanySignAsset) []pdf.SignerSummary {
	if docAssets == nil {
		return nil
	}
	var out []pdf.SignerSummary
	clients := p.EffectiveClients()
	if len(clients) > 1 {
		for i, c := range clients {
			name := strings.TrimSpace(c.Name)
			if name == "" {
				name = fmt.Sprintf("Client %d", i+1)
			}
			out = append(out, pdf.SignerSummary{Name: name, Role: "Client", Email: c.Email})
		}
	} else {
		out = append(out, pdf.SignerSummary{Name: clientName(p), Role: "Client", Email: p.ClientEmail})
	}
	seen := map[string]bool{}
	for _, a := range docAssets {
		if a == nil {
			continue
		}
		key := a.SignerName + "|" + a.SignerTitle + "|" + fmt.Sprint(a.SpecimenVersion)
		if seen[key] {
			continue
		}
		seen[key] = true
		role := fmt.Sprintf("Company: %s, Countersigned, Specimen v%d", a.SignerTitle, a.SpecimenVersion)
		if strings.TrimSpace(a.SignerTitle) == "" {
			role = fmt.Sprintf("Company: Countersigned, Specimen v%d", a.SpecimenVersion)
		}
		out = append(out, pdf.SignerSummary{Name: a.SignerName, Role: role})
	}
	return out
}
