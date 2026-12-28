package packages

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/thoughtful-za/signing/internal/audit"
	"github.com/thoughtful-za/signing/internal/business"
	"github.com/thoughtful-za/signing/internal/crypto"
	"github.com/thoughtful-za/signing/internal/limits"
	"github.com/thoughtful-za/signing/internal/pdf"
	"github.com/thoughtful-za/signing/internal/signing"
	"github.com/thoughtful-za/signing/internal/store"
	"github.com/thoughtful-za/signing/internal/templates"
)

var ErrLegacyPackage = errors.New("this signing link was made with an older version of Signing.co.za; ask the sender for a new link")

func normalizeMarkMethod(method string) (string, error) {
	switch strings.ToLower(strings.TrimSpace(method)) {
	case "draw", "drawn":
		return "draw", nil
	case "upload", "uploaded":
		return "upload", nil
	case "typed":
		return "typed", nil
	default:
		return "", fmt.Errorf("draw, upload or choose a typed style")
	}
}

func validateTemplateForSending(t store.Template) error {
	if strings.EqualFold(t.Kind, "pdf") || strings.TrimSpace(t.PDFKey) != "" {
		return fmt.Errorf("uploaded PDF template %q cannot be sent yet; create an HTML template instead", t.Name)
	}
	if err := pdf.ValidateTemplateHTML(t.Name, t.HeaderHTML, t.BodyHTML, t.FooterHTML); err != nil {
		return err
	}
	return nil
}

const AutoSignWarning = "Client input on this field disables Business Auto-Sign, so a [Title] Specimen will need to review and countersign after the client signs. Fill and lock it now to keep Auto-Sign."

type Service struct {
	Store    store.Store
	Audit    *audit.Logger
	Business *business.Service
	Signer   signing.HashSigner
	Origin   string
}

type ClientInput struct {
	Name  string `json:"name"`
	Email string `json:"email"`
	Phone string `json:"phone"`
	PIN   string `json:"pin,omitempty"`
	Role  string `json:"role,omitempty"`
}

type DraftInput struct {
	Name        string
	TemplateIDs []string
	ClientID    string   `json:"clientId,omitempty"`
	ClientIDs   []string `json:"clientIds,omitempty"`
	ClientName  string
	ClientEmail string
	ClientPhone string
	Clients     []ClientInput
	Fields      map[string]store.FieldValue
	ExpiryDays  int
	PIN         string
	RedirectURL string
	Message     string
	// PresetID, when set by the server, is used as the new package id (Idempotency-Key).
	PresetID string `json:"-"`
}

type AutoSignResult struct {
	Enabled bool     `json:"enabled"`
	Warning string   `json:"warning,omitempty"`
	Open    []string `json:"open,omitempty"`
}

// agreementNeedsCompany reports whether an agreement needs the business to sign
// or initial it: it lists business signing titles, names a business signer, or
// has a business signature or initials box.
func agreementNeedsCompany(titles []string, signerID string, fields []store.Field) bool {
	if len(titles) > 0 || strings.TrimSpace(signerID) != "" {
		return true
	}
	for _, f := range fields {
		if isCompanyParty(f.Party) && (f.Type == store.FieldSignature || f.Type == store.FieldInitials) {
			return true
		}
	}
	return false
}

func isSignerIdentityField(f store.Field) bool {
	if !isCompanyParty(f.Party) {
		return false
	}
	return f.Type == "fullname" || f.Type == store.FieldSignerName || f.Type == store.FieldSignerTitle
}

func fillSignerIdentityValues(snap store.PackageSnapshot, fields map[string]store.FieldValue, signer store.Member, onlyDocs ...int) {
	if fields == nil {
		return
	}
	allow := map[int]bool{}
	for _, i := range onlyDocs {
		allow[i] = true
	}
	for i, d := range snap.Documents {
		if len(allow) > 0 && !allow[i] {
			continue
		}
		for _, f := range d.Fields {
			if !isSignerIdentityField(f) {
				continue
			}
			val := strings.TrimSpace(signer.Name)
			if f.Type == store.FieldSignerTitle {
				val = strings.TrimSpace(signer.Title)
			}
			if val == "" {
				continue
			}
			fields[f.ID] = store.FieldValue{Value: val, Locked: true, FilledBy: "team"}
		}
	}
}

func isCompanyParty(party string) bool {
	return strings.EqualFold(strings.TrimSpace(party), "company")
}

// autoSignDoc is one agreement as far as Business Auto-Sign is concerned.
type autoSignDoc struct {
	Name            string
	AutoSign        bool
	SigningTitles   []string
	CompanySignerID string
	Fields          []store.Field
}

func autoSignDocsFromTemplates(tmpls []store.Template) []autoSignDoc {
	docs := make([]autoSignDoc, 0, len(tmpls))
	for _, t := range tmpls {
		docs = append(docs, autoSignDoc{Name: t.Name, AutoSign: t.AutoSign, SigningTitles: t.SigningTitles, CompanySignerID: t.CompanySignerID, Fields: t.Fields})
	}
	return docs
}

func autoSignDocsFromSnapshot(snap store.PackageSnapshot) []autoSignDoc {
	docs := make([]autoSignDoc, 0, len(snap.Documents))
	for _, d := range snap.Documents {
		docs = append(docs, autoSignDoc{Name: d.Name, AutoSign: d.AutoSign, SigningTitles: d.SigningTitles, CompanySignerID: d.CompanySignerID, Fields: d.Fields})
	}
	return docs
}

func quoteNames(names []string) string {
	q := make([]string, 0, len(names))
	for _, n := range names {
		q = append(q, "\""+n+"\"")
	}
	switch len(q) {
	case 0:
		return ""
	case 1:
		return q[0]
	}
	return strings.Join(q[:len(q)-1], ", ") + " and " + q[len(q)-1]
}

func EvaluateAutoSign(tmpls []store.Template, values map[string]store.FieldValue) AutoSignResult {
	return evaluateAutoSignDocs(autoSignDocsFromTemplates(tmpls), values)
}

func evaluateAutoSignDocs(docs []autoSignDoc, values map[string]store.FieldValue) AutoSignResult {
	anyAuto := false
	title := "assigned"
	for _, d := range docs {
		if d.AutoSign {
			anyAuto = true
		}
		if len(d.SigningTitles) > 0 {
			title = d.SigningTitles[0]
		}
	}
	if !anyAuto {
		return AutoSignResult{Enabled: false}
	}
	// Every agreement that needs the business must have Business Auto-Sign on.
	// An agreement that needs nothing from the business does not block it.
	var notAuto []string
	for _, d := range docs {
		if agreementNeedsCompany(d.SigningTitles, d.CompanySignerID, d.Fields) && !d.AutoSign {
			notAuto = append(notAuto, d.Name)
		}
	}
	if len(notAuto) > 0 {
		verb := "is"
		if len(notAuto) > 1 {
			verb = "are"
		}
		return AutoSignResult{Enabled: false, Warning: "Business Auto-Sign is off for this package because " + quoteNames(notAuto) + " " + verb + " not set to Business Auto-Sign. A person will review and sign for the business after the client signs."}
	}
	// Different chosen business signers cannot all sign automatically.
	chosen := map[string]bool{}
	for _, d := range docs {
		if agreementNeedsCompany(d.SigningTitles, d.CompanySignerID, d.Fields) && strings.TrimSpace(d.CompanySignerID) != "" {
			chosen[d.CompanySignerID] = true
		}
	}
	if len(chosen) > 1 {
		return AutoSignResult{Enabled: false, Warning: "Business Auto-Sign is off for this package because its agreements choose different business signers. A person will review and sign for the business after the client signs."}
	}
	var open []string
	for _, d := range docs {
		for _, f := range d.Fields {
			if f.Type == store.FieldInitials || f.Type == store.FieldSignature {
				continue
			}
			if !store.IsClientParty(f.Party) {
				continue
			}
			v := values[f.ID]
			if f.SafeForAutoSign {
				continue
			}
			if v.Locked {
				continue
			}
			open = append(open, f.ID)
		}
	}
	if len(open) > 0 {
		msg := strings.ReplaceAll(AutoSignWarning, "[Title]", title)
		return AutoSignResult{Enabled: false, Warning: msg, Open: open}
	}
	// A company box that needs content must already have a value. The client
	// cannot fill company boxes. Optional company boxes may stay empty, and a
	// company date that fills in the signing date gets its value when signed.
	var emptyCompany []string
	for _, d := range docs {
		for _, f := range d.Fields {
			if !isCompanyParty(f.Party) || f.Type == store.FieldInitials || f.Type == store.FieldSignature || isSignerIdentityField(f) {
				continue
			}
			if !f.Required {
				continue
			}
			if f.Type == "date" && f.AutoFillSigningDate {
				continue
			}
			v := strings.TrimSpace(values[f.ID].Value)
			if f.Type == "checkbox" {
				if isCheckboxChecked(v) {
					continue
				}
			} else if v != "" {
				continue
			}
			label := strings.TrimSpace(f.Label)
			if label == "" {
				label = f.ID
			}
			emptyCompany = append(emptyCompany, "\""+label+"\" in \""+d.Name+"\"")
			open = append(open, f.ID)
		}
	}
	if len(emptyCompany) > 0 {
		verb := "is"
		if len(emptyCompany) > 1 {
			verb = "are"
		}
		return AutoSignResult{Enabled: false, Warning: "Business Auto-Sign is off for this package because the business box " + strings.Join(emptyCompany, ", ") + " " + verb + " empty. Fill it before sending, or a person will review and sign for the business after the client signs.", Open: open}
	}
	return AutoSignResult{Enabled: true}
}

// snapshotLacksPerDocAutoSign is true for a snapshot that does not record
// Business Auto-Sign per agreement while the package itself is auto-sign. Every
// snapshot written since snapshots were introduced records it, so this only
// guards against an unexpected older snapshot, which keeps its old behaviour.
func (s *Service) fillCompanySignerNames(ctx context.Context, bizID string, tmpls []store.Template, fields map[string]store.FieldValue) {
	if fields == nil {
		return
	}
	members, err := s.Store.ListMembers(ctx, bizID)
	if err != nil {
		return
	}
	byID := map[string]store.Member{}
	for _, m := range members {
		byID[m.UserID] = m
	}
	for _, t := range tmpls {
		if !t.AutoSign {
			continue
		}
		signerID := strings.TrimSpace(t.CompanySignerID)
		if signerID == "" {
			var match []store.Member
			for _, m := range members {
				if m.Status != store.MemberActive || !m.SpecimenEnabled {
					continue
				}
				if memberQualifiesForEveryCompanyAgreement(m, []autoSignDoc{{Name: t.Name, AutoSign: t.AutoSign, SigningTitles: t.SigningTitles, CompanySignerID: t.CompanySignerID, Fields: t.Fields}}) {
					match = append(match, m)
				}
			}
			if len(match) == 1 {
				signerID = match[0].UserID
			}
		}
		m, ok := byID[signerID]
		if !ok || strings.TrimSpace(m.Name) == "" {
			continue
		}
		for _, f := range t.Fields {
			if !isSignerIdentityField(f) {
				continue
			}
			val := m.Name
			if f.Type == store.FieldSignerTitle {
				val = m.Title
			}
			if strings.TrimSpace(val) == "" {
				continue
			}
			fields[f.ID] = store.FieldValue{Value: val, Locked: true, FilledBy: "team"}
		}
	}
}

func snapshotLacksPerDocAutoSign(snap store.PackageSnapshot) bool {
	for _, d := range snap.Documents {
		if d.AutoSign {
			return false
		}
	}
	return true
}
func (s *Service) Draft(ctx context.Context, actor store.Member, biz store.Business, in DraftInput) (store.Package, AutoSignResult, error) {
	if actor.Role != store.RoleAdmin && actor.Role != store.RoleManager && actor.Role != store.RoleFiler && actor.Role != store.RoleClerk {
		return store.Package{}, AutoSignResult{}, fmt.Errorf("you cannot create packages")
	}
	if err := guardSecurityEdit(ctx, s.Store, actor, in.TemplateIDs); err != nil {
		return store.Package{}, AutoSignResult{}, err
	}
	if len(in.TemplateIDs) == 0 {
		return store.Package{}, AutoSignResult{}, fmt.Errorf("pick at least one template")
	}
	if err := limits.CheckPackageTemplates(biz, len(in.TemplateIDs)); err != nil {
		return store.Package{}, AutoSignResult{}, err
	}
	var tmpls []store.Template
	var tmplDays []int
	for _, id := range in.TemplateIDs {
		t, err := s.Store.GetTemplate(ctx, actor.BusinessID, id)
		if err != nil {
			return store.Package{}, AutoSignResult{}, err
		}
		t, err = templates.TemplateForPackage(t)
		if err != nil {
			return store.Package{}, AutoSignResult{}, err
		}
		if !business.CanUseTemplate(actor, t) {
			return store.Package{}, AutoSignResult{}, fmt.Errorf("this template is not visible to your Title")
		}
		tmpls = append(tmpls, t)
		tmplDays = append(tmplDays, t.ExpiryDays)
	}
	if in.Fields == nil {
		in.Fields = map[string]store.FieldValue{}
	}
	auto := EvaluateAutoSign(tmpls, in.Fields)
	if in.ExpiryDays < 0 || in.ExpiryDays > 90 {
		return store.Package{}, AutoSignResult{}, fmt.Errorf("signing links expire after must be between 1 and 90 days")
	}
	expiry, err := templates.EffectiveExpiry(biz.DefaultExpiryDays, templates.TemplateExpiryDays(tmplDays), in.ExpiryDays)
	if err != nil {
		return store.Package{}, auto, err
	}
	id, err := crypto.RandomHex(10)
	if err != nil {
		return store.Package{}, auto, err
	}
	if in.PresetID != "" {
		id = in.PresetID
	}
	// Resolve a saved client ID to an active client in this business and fill blank contact details.
	resolveSavedClient := func(cid string, name, email, phone *string) (string, error) {
		cid = strings.TrimSpace(cid)
		if cid == "" {
			return "", nil
		}
		c, cerr := s.Store.GetClient(ctx, actor.BusinessID, cid)
		if cerr != nil {
			return "", fmt.Errorf("selected client was not found in this business")
		}
		if c.Status == store.ClientStatusMerged && c.MergedIntoID != "" {
			if target, terr := s.Store.GetClient(ctx, actor.BusinessID, c.MergedIntoID); terr == nil && target.Status == store.ClientStatusActive {
				c = target
			}
		}
		if c.Status != store.ClientStatusActive {
			return "", fmt.Errorf("selected client is no longer active")
		}
		if strings.TrimSpace(*name) == "" {
			*name = c.DisplayName
		}
		if strings.TrimSpace(*email) == "" {
			*email = c.Email
		}
		if strings.TrimSpace(*phone) == "" {
			*phone = c.Phone
		}
		return c.ID, nil
	}
	if cid := strings.TrimSpace(in.ClientID); cid != "" {
		resolved, rerr := resolveSavedClient(cid, &in.ClientName, &in.ClientEmail, &in.ClientPhone)
		if rerr != nil {
			return store.Package{}, auto, rerr
		}
		in.ClientID = resolved
	}
	reqClients := 1
	for _, t := range tmpls {
		if n := t.EffectiveClientCount(); n > reqClients {
			reqClients = n
		}
	}
	tmplRoles := make([]string, reqClients)
	for _, t := range tmpls {
		for i := 0; i < reqClients; i++ {
			if tmplRoles[i] == "" {
				tmplRoles[i] = store.ClientRoleName(i+1, t.ClientRoles)
			}
		}
	}
	hasLegacy := strings.TrimSpace(in.ClientName) != "" || strings.TrimSpace(in.ClientEmail) != "" || strings.TrimSpace(in.ClientPhone) != "" || strings.TrimSpace(in.PIN) != ""
	hasClients := len(in.Clients) > 0
	if hasLegacy && hasClients {
		return store.Package{}, auto, fmt.Errorf("send either clients or clientName/clientEmail/clientPhone, not both")
	}
	if reqClients > 1 && !hasClients {
		return store.Package{}, auto, fmt.Errorf("these templates require %d clients; send a clients list with %d entries", reqClients, reqClients)
	}
	var pkgClients []store.PackageClient
	if hasClients {
		if len(in.Clients) != reqClients {
			return store.Package{}, auto, fmt.Errorf("these templates require %d clients, but got %d", reqClients, len(in.Clients))
		}
		pkgClients = make([]store.PackageClient, reqClients)
		for i, c := range in.Clients {
			role := strings.TrimSpace(c.Role)
			if role == "" {
				role = tmplRoles[i]
			}
			pc := store.PackageClient{
				Index: i + 1,
				Role:  role,
				Name:  strings.TrimSpace(c.Name),
				Email: strings.TrimSpace(c.Email),
				Phone: strings.TrimSpace(c.Phone),
			}
			if c.PIN != "" {
				pc.PINProtected = true
				pc.PINHash = crypto.SHA256Hex(c.PIN)
			}
			pkgClients[i] = pc
		}
	} else {
		pc := store.PackageClient{
			Index: 1,
			Role:  tmplRoles[0],
			Name:  strings.TrimSpace(in.ClientName),
			Email: strings.TrimSpace(in.ClientEmail),
			Phone: strings.TrimSpace(in.ClientPhone),
		}
		if in.PIN != "" {
			pc.PINProtected = true
			pc.PINHash = crypto.SHA256Hex(in.PIN)
		}
		pkgClients = []store.PackageClient{pc}
	}

	if len(in.ClientIDs) > 0 {
		for i := range pkgClients {
			if i < len(in.ClientIDs) && strings.TrimSpace(in.ClientIDs[i]) != "" {
				resolved, rerr := resolveSavedClient(in.ClientIDs[i], &pkgClients[i].Name, &pkgClients[i].Email, &pkgClients[i].Phone)
				if rerr != nil {
					return store.Package{}, auto, rerr
				}
				in.ClientIDs[i] = resolved
			}
		}
	}

	now := time.Now().UTC()
	p := store.Package{
		ID:              id,
		BusinessID:      actor.BusinessID,
		Name:            in.Name,
		TemplateIDs:     in.TemplateIDs,
		CreatedBy:       actor.UserID,
		CreatedByName:   actor.Name,
		CreatedByTitle:  actor.Title,
		Status:          store.PkgDraft,
		ExpiryDays:      expiry,
		ExpiryOverride:  in.ExpiryDays,
		AutoSign:        auto.Enabled,
		AutoSignWarning: auto.Warning,
		Fields:          in.Fields,
		ClientID:        in.ClientID,
		ClientIDs:       in.ClientIDs,
		Clients:         pkgClients,
		RedirectURL:     in.RedirectURL,
		Message:         in.Message,
		CreatedAt:       now,
		UpdatedAt:       now,
	}
	applyPhoneFormats(tmpls, p.Fields)
	s.fillCompanySignerNames(ctx, actor.BusinessID, tmpls, p.Fields)
	p.SyncLegacyClientFields()
	if p.Name == "" {
		p.Name = tmpls[0].Name
	}
	if err := s.Store.PutPackage(ctx, p); err != nil {
		return store.Package{}, auto, err
	}
	_, _ = s.Audit.Append(ctx, audit.Entry{
		PackageID: p.ID, BusinessID: p.BusinessID, Action: "drafted", State: p.Status,
		ActorType: "member", UserID: actor.UserID, Name: actor.Name, Title: actor.Title, Role: actor.Role,
	})
	return p, auto, nil
}

// UpdateDraftClients updates the client list on a draft package (for example
// filling in missing names or adding clients if a template's client count grew
// after the draft was created). Only allowed while the package is still a draft.
func (s *Service) UpdateDraftClients(ctx context.Context, actor store.Member, pkgID string, clients []ClientInput, legacyName, legacyEmail, legacyPhone, legacyPIN string) (store.Package, error) {
	p, err := s.Store.GetPackage(ctx, actor.BusinessID, pkgID)
	if err != nil {
		return store.Package{}, err
	}
	if !canManagePackage(actor, p) {
		return store.Package{}, fmt.Errorf("you cannot edit this package")
	}
	if p.DeletedAt != nil {
		return store.Package{}, fmt.Errorf("this package is in the Trash; restore it before editing")
	}
	if p.Status != store.PkgDraft {
		return store.Package{}, fmt.Errorf("client details can only be changed while a package is a draft")
	}
	if err := guardSecurityEdit(ctx, s.Store, actor, p.TemplateIDs); err != nil {
		return store.Package{}, err
	}
	var tmpls []store.Template
	reqClients := 1
	for _, tid := range p.TemplateIDs {
		t, err := s.Store.GetTemplate(ctx, actor.BusinessID, tid)
		if err != nil {
			return store.Package{}, err
		}
		t, err = templates.TemplateForPackage(t)
		if err != nil {
			return store.Package{}, err
		}
		tmpls = append(tmpls, t)
		if n := t.EffectiveClientCount(); n > reqClients {
			reqClients = n
		}
	}
	tmplRoles := make([]string, reqClients)
	for _, t := range tmpls {
		for i := 0; i < reqClients; i++ {
			if tmplRoles[i] == "" {
				tmplRoles[i] = store.ClientRoleName(i+1, t.ClientRoles)
			}
		}
	}
	hasLegacy := strings.TrimSpace(legacyName) != "" || strings.TrimSpace(legacyEmail) != "" || strings.TrimSpace(legacyPhone) != "" || strings.TrimSpace(legacyPIN) != ""
	hasClients := len(clients) > 0
	if hasLegacy && hasClients {
		return store.Package{}, fmt.Errorf("send either clients or clientName/clientEmail/clientPhone, not both")
	}
	if reqClients > 1 && !hasClients {
		return store.Package{}, fmt.Errorf("these templates require %d clients; send a clients list with %d entries", reqClients, reqClients)
	}
	existing := p.EffectiveClients()
	var nextClients []store.PackageClient
	if hasClients {
		if len(clients) != reqClients {
			return store.Package{}, fmt.Errorf("these templates require %d clients, but got %d", reqClients, len(clients))
		}
		nextClients = make([]store.PackageClient, reqClients)
		for i, c := range clients {
			role := strings.TrimSpace(c.Role)
			if role == "" {
				role = tmplRoles[i]
			}
			pc := store.PackageClient{
				Index: i + 1,
				Role:  role,
				Name:  strings.TrimSpace(c.Name),
				Email: strings.TrimSpace(c.Email),
				Phone: strings.TrimSpace(c.Phone),
			}
			if c.PIN != "" {
				pc.PINProtected = true
				pc.PINHash = crypto.SHA256Hex(c.PIN)
			} else if i < len(existing) {
				pc.PINProtected = existing[i].PINProtected
				pc.PINHash = existing[i].PINHash
			}
			nextClients[i] = pc
		}
	} else {
		pc := store.PackageClient{
			Index: 1,
			Role:  tmplRoles[0],
			Name:  strings.TrimSpace(legacyName),
			Email: strings.TrimSpace(legacyEmail),
			Phone: strings.TrimSpace(legacyPhone),
		}
		if legacyPIN != "" {
			pc.PINProtected = true
			pc.PINHash = crypto.SHA256Hex(legacyPIN)
		} else if len(existing) > 0 {
			pc.PINProtected = existing[0].PINProtected
			pc.PINHash = existing[0].PINHash
		}
		nextClients = []store.PackageClient{pc}
	}
	now := time.Now().UTC()
	updated, err := s.updatePackage(ctx, actor.BusinessID, pkgID, func(cur *store.Package) (bool, error) {
		if cur.Status != store.PkgDraft {
			return false, fmt.Errorf("client details can only be changed while a package is a draft")
		}
		cur.Clients = nextClients
		cur.SyncLegacyClientFields()
		cur.UpdatedAt = now
		return true, nil
	})
	if err != nil {
		return store.Package{}, err
	}
	return updated, nil
}

func snapshotFromTemplates(tmpls []store.Template, prefilled map[string]store.FieldValue, now time.Time) store.PackageSnapshot {
	docs := make([]store.DocumentSnapshot, 0, len(tmpls))
	for _, t := range tmpls {
		fields := make([]store.Field, len(t.Fields))
		for i, f := range t.Fields {
			cp := f
			if len(f.Options) > 0 {
				cp.Options = append([]string(nil), f.Options...)
			}
			fields[i] = cp
		}
		docs = append(docs, store.DocumentSnapshot{
			TemplateID:                t.ID,
			Name:                      t.Name,
			Kind:                      t.Kind,
			PDFKey:                    t.PDFKey,
			HeaderHTML:                t.HeaderHTML,
			BodyHTML:                  t.BodyHTML,
			FooterHTML:                t.FooterHTML,
			Fields:                    fields,
			ClientCount:               t.EffectiveClientCount(),
			ClientRoles:               append([]string(nil), t.ClientRoles...),
			RequireInitialsEveryPage:  t.RequireInitialsEveryPage,
			InitialsCorner:            t.InitialsCorner,
			ExcludeFinalSignaturePage: t.ExcludeFinalSignaturePage,
			SigningTitles:             append([]string(nil), t.SigningTitles...),
			CompanySignerID:           t.CompanySignerID,
			AutoSign:                  t.AutoSign,
			Pictures:                  snapshotPictures(t.Pictures),
		})
	}
	maxClients := 1
	for _, d := range docs {
		if n := d.EffectiveClientCount(); n > maxClients {
			maxClients = n
		}
	}
	mergedRoles := make([]string, maxClients)
	hasRole := false
	for _, d := range docs {
		for i := 0; i < maxClients; i++ {
			if mergedRoles[i] == "" {
				if r := store.ClientRoleName(i+1, d.ClientRoles); r != "" {
					mergedRoles[i] = r
					hasRole = true
				}
			}
		}
	}
	if !hasRole {
		mergedRoles = nil
	}
	pf := make(map[string]store.FieldValue, len(prefilled))
	for k, v := range prefilled {
		pf[k] = v
	}
	return store.PackageSnapshot{
		Documents:            docs,
		ClientCount:          maxClients,
		ClientRoles:          mergedRoles,
		PrefilledFields:      pf,
		SentAt:               now,
		RendererVersion:      pdf.CurrentRendererVersion,
		SeparateDocumentPDFs: len(tmpls) >= 2,
		SignerIdentity:       true,
	}
}

func renderDocsFromSnapshot(snap store.PackageSnapshot) []pdf.DocumentInput {
	docs := make([]pdf.DocumentInput, 0, len(snap.Documents))
	for _, d := range snap.Documents {
		docs = append(docs, pdf.DocumentInput{
			TemplateID:                d.TemplateID,
			Title:                     d.Name,
			Kind:                      d.Kind,
			PDFKey:                    d.PDFKey,
			HeaderHTML:                d.HeaderHTML,
			BodyHTML:                  d.BodyHTML,
			FooterHTML:                d.FooterHTML,
			Fields:                    d.Fields,
			ClientCount:               d.ClientCount,
			ClientRoles:               d.ClientRoles,
			RequireInitialsEveryPage:  d.RequireInitialsEveryPage,
			InitialsCorner:            d.InitialsCorner,
			ExcludeFinalSignaturePage: d.ExcludeFinalSignaturePage,
		})
	}
	return docs
}

func snapshotPictures(pics []store.TemplatePicture) []store.SnapshotPicture {
	if len(pics) == 0 {
		return nil
	}
	out := make([]store.SnapshotPicture, 0, len(pics))
	for _, p := range pics {
		out = append(out, store.SnapshotPicture{ID: p.ID, Key: p.Key, ContentType: p.ContentType, Width: p.Width, Height: p.Height})
	}
	return out
}

func (s *Service) freezeSnapshotPictures(ctx context.Context, businessID, packageID string, snap *store.PackageSnapshot) error {
	for i := range snap.Documents {
		for j := range snap.Documents[i].Pictures {
			p := &snap.Documents[i].Pictures[j]
			blob, err := s.Store.GetBlob(ctx, p.Key)
			if err != nil {
				return fmt.Errorf("could not keep a picture with the sent package")
			}
			key := fmt.Sprintf("pic-pkg/%s/%s/%d-%s", businessID, packageID, i, p.ID)
			if err := s.Store.PutBlob(ctx, store.Blob{Key: key, ContentType: blob.ContentType, Bytes: blob.Bytes}); err != nil {
				return err
			}
			p.Key = key
		}
	}
	return nil
}

func (s *Service) fillDocPictures(ctx context.Context, snap store.PackageSnapshot, docs []pdf.DocumentInput) []pdf.DocumentInput {
	for i := range docs {
		if i >= len(snap.Documents) {
			break
		}
		for _, p := range snap.Documents[i].Pictures {
			blob, err := s.Store.GetBlob(ctx, p.Key)
			if err != nil {
				continue
			}
			docs[i].Pictures = append(docs[i].Pictures, pdf.PictureAsset{
				ID: p.ID, Bytes: blob.Bytes, ContentType: p.ContentType, Width: p.Width, Height: p.Height,
			})
		}
	}
	return docs
}

func (s *Service) LoadSnapshot(ctx context.Context, p store.Package) (store.PackageSnapshot, error) {
	if p.SnapshotKey == "" {
		return store.PackageSnapshot{}, ErrLegacyPackage
	}
	blob, err := s.Store.GetBlob(ctx, p.SnapshotKey)
	if err != nil {
		return store.PackageSnapshot{}, fmt.Errorf("could not load document snapshot: %w", err)
	}
	var snap store.PackageSnapshot
	if err := json.Unmarshal(blob.Bytes, &snap); err != nil {
		return store.PackageSnapshot{}, fmt.Errorf("document snapshot is corrupt: %w", err)
	}
	if len(snap.Documents) == 0 {
		return store.PackageSnapshot{}, fmt.Errorf("document snapshot has no documents")
	}
	return snap, nil
}

func (s *Service) Send(ctx context.Context, actor store.Member, biz store.Business, pkgID string) (store.Package, error) {
	return s.SendClient(ctx, actor, biz, pkgID, 0)
}

func (s *Service) SendClient(ctx context.Context, actor store.Member, biz store.Business, pkgID string, clientIndex int) (store.Package, error) {
	p, err := s.Store.GetPackage(ctx, actor.BusinessID, pkgID)
	if err != nil {
		return store.Package{}, err
	}
	if !canManagePackage(actor, p) {
		return store.Package{}, fmt.Errorf("you cannot send this package")
	}
	if p.DeletedAt != nil {
		return store.Package{}, fmt.Errorf("this package is in the Trash; restore it before sending")
	}
	if p.Status != store.PkgDraft {
		return s.resendExisting(ctx, actor, p, clientIndex)
	}
	if p.DuplicateNeedsCheck {
		return store.Package{}, fmt.Errorf("check the copied details of this duplicate before creating its signing link")
	}
	if p.DuplicatePINNeeded {
		return store.Package{}, fmt.Errorf("the original package used a PIN; choose a new PIN for this duplicate before sending")
	}
	if p.DuplicatedFrom != "" {
		if miss := missingClientNames(p); len(miss) > 0 {
			return store.Package{}, fmt.Errorf("missing %s; enter it before creating the signing link", strings.Join(miss, ", "))
		}
	}
	original := p.Clone()
	var tmpls []store.Template
	heldOriginal := p.DuplicateWordingKey != ""
	if !heldOriginal {
		for _, id := range p.TemplateIDs {
			t, err := s.Store.GetTemplate(ctx, actor.BusinessID, id)
			if err != nil {
				return store.Package{}, err
			}
			t, err = templates.TemplateForPackage(t)
			if err != nil {
				return store.Package{}, err
			}
			if err := validateTemplateForSending(t); err != nil {
				return store.Package{}, err
			}
			if err := templates.CheckTemplateSendable(ctx, s.Store, t, biz); err != nil {
				return store.Package{}, err
			}
			tmpls = append(tmpls, t)
		}
	}
	applyPhoneFormats(tmpls, p.Fields)
	s.fillCompanySignerNames(ctx, actor.BusinessID, tmpls, p.Fields)
	auto := EvaluateAutoSign(tmpls, p.Fields)

	now := time.Now().UTC()
	var snap store.PackageSnapshot
	if heldOriginal {
		// The duplicate keeps the wording saved when the original was sent,
		// but it is a new package, so it uses the current PDF layout.
		blob, err := s.Store.GetBlob(ctx, p.DuplicateWordingKey)
		if err != nil {
			return store.Package{}, fmt.Errorf("could not load the saved wording of this duplicate")
		}
		if err := json.Unmarshal(blob.Bytes, &snap); err != nil {
			return store.Package{}, fmt.Errorf("the saved wording of this duplicate is corrupt")
		}
		snap.PrefilledFields = map[string]store.FieldValue{}
		for k, v := range p.Fields {
			snap.PrefilledFields[k] = v
		}
		snap.SentAt = now
		snap.RendererVersion = pdf.CellBlocksRendererVersion
		for _, d := range snap.Documents {
			if strings.EqualFold(d.Kind, "pdf") || strings.TrimSpace(d.PDFKey) != "" {
				return store.Package{}, fmt.Errorf("uploaded PDF template %q cannot be sent yet; create an HTML template instead", d.Name)
			}
			if err := pdf.ValidateTemplateHTML(d.Name, d.HeaderHTML, d.BodyHTML, d.FooterHTML); err != nil {
				return store.Package{}, err
			}
		}
		var heldTmpls []store.Template
		for _, d := range snap.Documents {
			heldTmpls = append(heldTmpls, store.Template{Name: d.Name, Fields: d.Fields, AutoSign: d.AutoSign, SigningTitles: d.SigningTitles, CompanySignerID: d.CompanySignerID})
		}
		auto = EvaluateAutoSign(heldTmpls, p.Fields)
	} else {
		snap = snapshotFromTemplates(tmpls, p.Fields, now)
	}
	p.AutoSign = auto.Enabled
	p.AutoSignWarning = auto.Warning
	// Refuse to send when an agreement has a block code that would print raw.
	codeDocs := make([]pdf.PackageCodeDocument, 0, len(snap.Documents))
	for _, d := range snap.Documents {
		codeDocs = append(codeDocs, pdf.PackageCodeDocument{Name: d.Name, HeaderHTML: d.HeaderHTML, BodyHTML: d.BodyHTML, FooterHTML: d.FooterHTML, Fields: d.Fields})
	}
	if err := pdf.CheckPackageBlockCodes(codeDocs, p.Fields, pdf.PackageHeaderFooterFor(snap.RendererVersion)); err != nil {
		return store.Package{}, err
	}
	if err := s.freezeSnapshotPictures(ctx, actor.BusinessID, p.ID, &snap); err != nil {
		return store.Package{}, err
	}

	pdfBytes, _, err := pdf.RenderPackage(pdf.PackageRenderInput{
		Title:                     p.Name,
		BusinessName:              biz.Name,
		ClientName:                p.ClientName,
		ClientNames:               packageClientNames(p),
		ClientRoles:               snap.ClientRoles,
		Documents:                 s.fillDocPictures(ctx, snap, renderDocsFromSnapshot(snap)),
		DrawPictures:              pdf.PicturesFor(snap.RendererVersion),
		MarkLayout:                pdf.MarkLayoutFor(snap.RendererVersion),
		FloatMarks:                pdf.FloatMarksFor(snap.RendererVersion),
		PackageHeaderFooterFields: packageHeaderFooterFields(snap),
		Values:                    snap.PrefilledFields,

		CellBlocksOnNewLines: pdf.CellBlocksOnNewLinesFor(snap.RendererVersion),
		CellListMarkers:      pdf.CellListMarkersFor(snap.RendererVersion),
		KeepIndent:           pdf.IndentFor(snap.RendererVersion),
	})
	if err != nil {
		return store.Package{}, err
	}
	snapBytes, err := json.Marshal(snap)
	if err != nil {
		return store.Package{}, err
	}
	reqClients := snap.EffectiveClientCount()
	if len(p.Clients) == 0 {
		p.Clients = p.EffectiveClients()
	}
	for i := 0; i < reqClients; i++ {
		role := snap.RoleForClient(i + 1)
		if i >= len(p.Clients) || strings.TrimSpace(p.Clients[i].Name) == "" {
			if i < len(p.Clients) && strings.TrimSpace(p.Clients[i].Role) != "" {
				role = strings.TrimSpace(p.Clients[i].Role)
			}
			label := fmt.Sprintf("Client %d", i+1)
			if role != "" {
				if reqClients == 1 {
					label = role
				} else {
					label = fmt.Sprintf("%s (Client %d)", role, i+1)
				}
			}
			return store.Package{}, fmt.Errorf("add a name for %s before sending", label)
		}
	}
	if len(p.Clients) > reqClients {
		p.Clients = p.Clients[:reqClients]
	}
	var sendDays []int
	for _, t := range tmpls {
		sendDays = append(sendDays, t.ExpiryDays)
	}
	linkDays, linkErr := templates.EffectiveExpiry(biz.DefaultExpiryDays, templates.TemplateExpiryDays(sendDays), p.ExpiryOverride)
	if linkErr != nil {
		return store.Package{}, linkErr
	}
	// A draft made before package overrides were stored kept a chosen shorter
	// number only in ExpiryDays. Keep that shorter number.
	if p.ExpiryOverride == 0 && p.ExpiryDays > 0 && p.ExpiryDays < linkDays {
		linkDays = p.ExpiryDays
	}
	expiresAt := now.Add(time.Duration(linkDays) * 24 * time.Hour)
	var sentLinks []string
	for i := range p.Clients {
		code, err := crypto.RandomBase62(12)
		if err != nil {
			return store.Package{}, err
		}
		p.Clients[i].Index = i + 1
		if p.Clients[i].Role == "" {
			p.Clients[i].Role = snap.RoleForClient(i + 1)
		}
		p.Clients[i].ShortCode = code
		p.Clients[i].ExpiresAt = expiresAt
		sentLinks = append(sentLinks, "https://signing.co.za/s/"+code)
	}
	// Each send attempt writes its own snapshot and PDF files, so a send that
	// loses a race can never overwrite the files of the send that won.
	attempt, err := crypto.RandomHex(6)
	if err != nil {
		return store.Package{}, err
	}
	snapKey := fmt.Sprintf("packages/%s/%s/snapshot-%s.json", p.BusinessID, p.ID, attempt)
	if err := s.Store.PutBlob(ctx, store.Blob{Key: snapKey, ContentType: "application/json", Bytes: snapBytes}); err != nil {
		return store.Package{}, err
	}
	key := fmt.Sprintf("packages/%s/%s/frozen-%s.pdf", p.BusinessID, p.ID, attempt)
	if err := s.Store.PutBlob(ctx, store.Blob{Key: key, ContentType: "application/pdf", Bytes: pdfBytes}); err != nil {
		return store.Package{}, err
	}
	var docPDFs []store.DocumentPDF
	if snap.SeparateDocumentPDFs {
		docPDFs = make([]store.DocumentPDF, len(snap.Documents))
		for i, d := range snap.Documents {
			docBytes, _, err := pdf.RenderPackage(pdf.PackageRenderInput{
				Title:                     d.Name,
				BusinessName:              biz.Name,
				ClientName:                p.ClientName,
				Documents:                 s.fillDocPictures(ctx, snap, []pdf.DocumentInput{renderDocFromSnapshot(d)}),
				PackageHeaderFooterFields: packageHeaderFooterFields(snap),
				Values:                    snap.PrefilledFields,
				CellBlocksOnNewLines:      pdf.CellBlocksOnNewLinesFor(snap.RendererVersion),
				CellListMarkers:           pdf.CellListMarkersFor(snap.RendererVersion),
				KeepIndent:                pdf.IndentFor(snap.RendererVersion),
				DrawPictures:              pdf.PicturesFor(snap.RendererVersion),
				MarkLayout:                pdf.MarkLayoutFor(snap.RendererVersion),
				FloatMarks:                pdf.FloatMarksFor(snap.RendererVersion),
			})
			if err != nil {
				return store.Package{}, err
			}
			docKey := fmt.Sprintf("packages/%s/%s/frozen-doc-%d-%s.pdf", p.BusinessID, p.ID, i+1, attempt)
			if err := s.Store.PutBlob(ctx, store.Blob{Key: docKey, ContentType: "application/pdf", Bytes: docBytes}); err != nil {
				return store.Package{}, err
			}
			docSum := signing.Digest(docBytes)
			docPDFs[i] = store.DocumentPDF{
				Index:      i,
				TemplateID: d.TemplateID,
				Name:       d.Name,
				PDFKey:     docKey,
				PDFHash:    fmt.Sprintf("%x", docSum[:]),
			}
		}
	}
	sum := signing.Digest(pdfBytes)
	p.SnapshotKey = snapKey
	p.PDFKey = key
	p.PDFHash = fmt.Sprintf("%x", sum[:])
	p.DocumentPDFs = docPDFs
	p.Status = store.PkgSent
	p.ExpiryDays = linkDays
	p.ExpiresAt = expiresAt
	p.SyncLegacyClientFields()
	p.UpdatedAt = now
	ok, err := s.savePackage(ctx, original, p)
	if err != nil {
		return store.Package{}, err
	}
	if !ok {
		// Another request changed the package first, for example a second send.
		cur, err := s.Store.GetPackage(ctx, actor.BusinessID, pkgID)
		if err != nil {
			return store.Package{}, err
		}
		if cur.Status == store.PkgDraft {
			return store.Package{}, ErrPackageChanged
		}
		return s.resendExisting(ctx, actor, cur, clientIndex)
	}
	detail := sentLinks[0]
	if len(sentLinks) > 1 {
		detail = fmt.Sprintf("%d client links (%s)", len(sentLinks), strings.Join(sentLinks, ", "))
	}
	_, _ = s.Audit.Append(ctx, audit.Entry{
		PackageID: p.ID, BusinessID: p.BusinessID, Action: "sent", State: p.Status,
		ActorType: "member", UserID: actor.UserID, Name: actor.Name, Title: actor.Title, Role: actor.Role,
		Detail: detail,
	})
	return p, nil
}

func clientAuditName(c store.PackageClient, idx, total int) string {
	name := strings.TrimSpace(c.Name)
	role := strings.TrimSpace(c.Role)
	if total <= 1 {
		if name != "" {
			return name
		}
		if role != "" {
			return role
		}
		return "Client"
	}
	tag := fmt.Sprintf("Client %d", idx)
	if role != "" {
		tag = fmt.Sprintf("Client %d (%s)", idx, role)
	}
	if name != "" {
		return fmt.Sprintf("%s (%s)", name, tag)
	}
	return tag
}

func packageClientNames(p store.Package) map[int]string {
	out := map[int]string{}
	clients := p.EffectiveClients()
	for i, c := range clients {
		idx := c.Index
		if idx <= 0 {
			idx = i + 1
		}
		if strings.TrimSpace(c.Name) != "" {
			out[idx] = strings.TrimSpace(c.Name)
		} else if strings.TrimSpace(c.Role) != "" {
			out[idx] = strings.TrimSpace(c.Role)
		} else if len(clients) == 1 {
			out[idx] = "Client"
		} else {
			out[idx] = fmt.Sprintf("Client %d", idx)
		}
	}
	return out
}

func (s *Service) openPublicPackageForClient(ctx context.Context, code, pin string, requireEditable bool) (store.Package, store.PackageClient, int, error) {
	return s.openPublicPackageForClientOpt(ctx, code, pin, requireEditable, false)
}

func (s *Service) openPublicPackageForClientOpt(ctx context.Context, code, pin string, requireEditable, pinAlreadyVerified bool) (store.Package, store.PackageClient, int, error) {
	p, err := s.Store.GetPackageByCode(ctx, code)
	if err != nil {
		if !errors.Is(err, store.ErrNotFound) {
			return store.Package{}, store.PackageClient{}, 0, store.StorageFault(err)
		}
		return store.Package{}, store.PackageClient{}, 0, fmt.Errorf("this signing link is not valid")
	}
	if store.PackageInTrash(p) {
		return store.Package{}, store.PackageClient{}, 0, fmt.Errorf("this document is no longer available")
	}
	client, idx, ok := p.ClientByCode(code)
	if !ok {
		return store.Package{}, store.PackageClient{}, 0, fmt.Errorf("this signing link is not valid")
	}
	exp := client.ExpiresAt
	if exp.IsZero() || (len(p.EffectiveClients()) == 1 && !p.ExpiresAt.IsZero() && p.ExpiresAt.Before(exp)) {
		exp = p.ExpiresAt
	}
	if !exp.IsZero() && time.Now().UTC().After(exp) {
		return store.Package{}, store.PackageClient{}, 0, fmt.Errorf("this signing link has expired")
	}
	pinProtected := client.PINProtected || client.PINHash != ""
	pinHash := client.PINHash
	if len(p.EffectiveClients()) == 1 {
		if p.PINProtected {
			pinProtected = true
			if p.PINHash == "" {
				// Fail closed if top-level PINHash was lost on a 1-client package.
				pinHash = ""
			}
		} else if p.PINHash != "" && pinHash == "" {
			pinProtected = true
			pinHash = p.PINHash
		}
	}
	if pinProtected && !pinAlreadyVerified {
		if pinHash == "" || pin == "" || !crypto.EqualHash(crypto.SHA256Hex(pin), pinHash) {
			return store.Package{}, store.PackageClient{}, 0, fmt.Errorf("enter the PIN to open this document")
		}
	}
	if p.SecurityHold && securityPendingHoldExpired(p, time.Now().UTC()) {
		// The check never finished (for example the request was cut off).
		// A check that found nothing wrong must not keep the client out.
		p.SecurityHold = false
		p.SecurityCheck = store.SecurityCheckSkipped
		p.UpdatedAt = time.Now().UTC()
		_ = s.Store.PutPackage(ctx, p)
	}
	if p.SecurityHold {
		return store.Package{}, store.PackageClient{}, 0, fmt.Errorf("this document is on hold while the business checks it")
	}
	if requireEditable {
		if p.Status == store.PkgDeclined {
			return store.Package{}, store.PackageClient{}, 0, fmt.Errorf("this agreement was declined")
		}
		if p.Status == store.PkgCancelled {
			return store.Package{}, store.PackageClient{}, 0, fmt.Errorf("this agreement was cancelled")
		}
		if p.Status == store.PkgSigned || p.Status == store.PkgPendingReview || p.ClientCompletedAt != nil || client.CompletedAt != nil {
			return store.Package{}, store.PackageClient{}, 0, fmt.Errorf("this document has already been completed")
		}
	}
	return p, client, idx, nil
}

// OpenPublicReadOnly loads a public package and its snapshot for read-only
// asset requests (pictures and business logo) without recording a viewed event.
// When pinAlreadyVerified is true (verified by a signed short-lived cookie set
// when the client unlocked the PIN), the PIN check is skipped.
func (s *Service) OpenPublicReadOnly(ctx context.Context, code, pin string, pinAlreadyVerified bool) (store.Package, store.PackageSnapshot, int, error) {
	p, _, idx, err := s.openPublicPackageForClientOpt(ctx, code, pin, false, pinAlreadyVerified)
	if err != nil {
		return store.Package{}, store.PackageSnapshot{}, 0, err
	}
	snap, err := s.LoadSnapshot(ctx, p)
	if err != nil {
		return store.Package{}, store.PackageSnapshot{}, 0, err
	}
	return p, snap, idx, nil
}

func (s *Service) PublicOpen(ctx context.Context, code, pin, ip, ua string) (store.Package, store.PackageSnapshot, error) {
	p, client, idx, err := s.openPublicPackageForClient(ctx, code, pin, false)
	if err != nil {
		return store.Package{}, store.PackageSnapshot{}, err
	}
	snap, err := s.LoadSnapshot(ctx, p)
	if err != nil {
		return store.Package{}, store.PackageSnapshot{}, err
	}
	clients := p.EffectiveClients()
	if client.OpenedAt == nil && !store.PackageInTrash(p) && (p.Status == store.PkgSent || p.Status == store.PkgHalfSigned) {
		now := time.Now().UTC()
		if updated, uerr := s.updatePackageFrom(ctx, p.BusinessID, p.ID, &p, func(cur *store.Package) (bool, error) {
			if len(cur.Clients) == 0 {
				cur.Clients = cur.EffectiveClients()
			}
			if idx-1 < 0 || idx-1 >= len(cur.Clients) || cur.Clients[idx-1].OpenedAt != nil {
				return false, nil
			}
			t := now
			cur.Clients[idx-1].OpenedAt = &t
			return true, nil
		}); uerr == nil {
			p = updated
		}
	}
	_, _ = s.Audit.Append(ctx, audit.Entry{
		PackageID: p.ID, BusinessID: p.BusinessID, Action: "viewed", State: p.Status,
		ActorType: "client", Name: clientAuditName(client, idx, len(clients)), IP: ip, UserAgent: ua,
	})
	return p, snap, nil
}

// PublicDocumentPDF returns the PDF the signer may download through their link:
// the finished signed PDF once the package is signed, otherwise the as-sent PDF.
// The same PIN check applies to both.
func (s *Service) PublicDocumentPDF(ctx context.Context, code, pin, ip, ua string) ([]byte, error) {
	data, _, err := s.PublicDocumentPDFKind(ctx, code, pin, ip, ua)
	return data, err
}

// PublicDocumentPDFKind also reports whether the returned PDF is the signed one.
func (s *Service) PublicDocumentPDFKind(ctx context.Context, code, pin, ip, ua string) ([]byte, bool, error) {
	data, kind, err := s.PublicDocumentPDFChoice(ctx, code, pin, ip, ua, false)
	return data, kind == PDFKindSigned, err
}

// PublicDocumentPDFChoice returns the PDF for a signing link and which kind it
// is: the finished PDF once signed, a copy with the client's details while the
// company has not signed yet, otherwise the document as sent. With
// originalAsSent, the document exactly as it was sent is returned instead. The same PIN and expiry checks apply to all of them. Opening the
// waiting copy adds no line to the signing record.
func (s *Service) PublicDocumentPDFChoice(ctx context.Context, code, pin, ip, ua string, originalAsSent bool) ([]byte, string, error) {
	p, client, idx, err := s.openPublicPackageForClient(ctx, code, pin, false)
	if err != nil {
		return nil, "", err
	}
	actorName := clientAuditName(client, idx, len(p.EffectiveClients()))
	if !originalAsSent && WaitingForCompany(p) && p.SnapshotKey != "" {
		data, err := s.WaitingCopyPDF(ctx, p)
		if err != nil {
			return nil, "", err
		}
		return data, PDFKindWaiting, nil
	}
	if originalAsSent && p.PDFKey != "" {
		blob, err := s.Store.GetBlob(ctx, p.PDFKey)
		if err != nil {
			if !errors.Is(err, store.ErrNotFound) {
				return nil, "", store.StorageFault(err)
			}
			return nil, "", fmt.Errorf("document PDF not found")
		}
		_, _ = s.Audit.Append(ctx, audit.Entry{
			PackageID: p.ID, BusinessID: p.BusinessID, Action: "downloaded_sent_pdf", State: p.Status,
			ActorType: "client", Name: actorName, IP: ip, UserAgent: ua,
		})
		return blob.Bytes, PDFKindSent, nil
	}
	if p.Status == store.PkgSigned && p.SignedPDFKey != "" {
		blob, err := s.Store.GetBlob(ctx, p.SignedPDFKey)
		if err != nil {
			if !errors.Is(err, store.ErrNotFound) {
				return nil, "", store.StorageFault(err)
			}
			return nil, "", fmt.Errorf("signed PDF not found")
		}
		_, _ = s.Audit.Append(ctx, audit.Entry{
			PackageID: p.ID, BusinessID: p.BusinessID, Action: "downloaded_signed_pdf", State: p.Status,
			ActorType: "client", Name: actorName, IP: ip, UserAgent: ua,
		})
		return blob.Bytes, PDFKindSigned, nil
	}
	if p.PDFKey == "" {
		return nil, "", fmt.Errorf("document PDF is not ready")
	}
	blob, err := s.Store.GetBlob(ctx, p.PDFKey)
	if err != nil {
		if !errors.Is(err, store.ErrNotFound) {
			return nil, "", store.StorageFault(err)
		}
		return nil, "", fmt.Errorf("document PDF not found")
	}
	_, _ = s.Audit.Append(ctx, audit.Entry{
		PackageID: p.ID, BusinessID: p.BusinessID, Action: "downloaded_sent_pdf", State: p.Status,
		ActorType: "client", Name: actorName, IP: ip, UserAgent: ua,
	})
	return blob.Bytes, PDFKindSent, nil
}

func clientName(p store.Package) string {
	if p.ClientName != "" {
		return p.ClientName
	}
	return "Client"
}

func (s *Service) Consent(ctx context.Context, code, pin, ip, ua string) error {
	p, client, idx, err := s.openPublicPackageForClient(ctx, code, pin, true)
	if err != nil {
		return err
	}
	clients := p.EffectiveClients()
	if _, err := s.saveClientEdit(ctx, p, func(cur *store.Package) error {
		if len(cur.Clients) == 0 {
			cur.Clients = cur.EffectiveClients()
		}
		if idx-1 >= 0 && idx-1 < len(cur.Clients) {
			if cur.Clients[idx-1].CompletedAt != nil {
				return fmt.Errorf("this document has already been completed")
			}
			cur.Clients[idx-1].Consented = true
		}
		cur.SyncLegacyClientFields()
		return nil
	}); err != nil {
		return err
	}
	_, _ = s.Audit.Append(ctx, audit.Entry{
		PackageID: p.ID, BusinessID: p.BusinessID, Action: "consented", State: p.Status,
		ActorType: "client", Name: clientAuditName(client, idx, len(clients)), IP: ip, UserAgent: ua,
	})
	return nil
}

func fieldDefFromSnapshot(snap store.PackageSnapshot, fieldID string) (store.Field, error) {
	for _, d := range snap.Documents {
		for _, f := range d.Fields {
			if f.ID == fieldID {
				return f, nil
			}
		}
	}
	return store.Field{}, fmt.Errorf("unknown field")
}

func (s *Service) FillField(ctx context.Context, code, pin, fieldID, value, ip, ua string) error {
	p, client, idx, err := s.openPublicPackageForClient(ctx, code, pin, true)
	if err != nil {
		return err
	}
	snap, err := s.LoadSnapshot(ctx, p)
	if err != nil {
		return err
	}
	if p.Fields == nil {
		p.Fields = map[string]store.FieldValue{}
	}
	if p.Fields[fieldID].Locked {
		return fmt.Errorf("this field is locked")
	}
	f, err := fieldDefFromSnapshot(snap, fieldID)
	if err != nil {
		return err
	}
	if store.IsCompanyParty(f.Party) {
		return fmt.Errorf("this field is for the business only")
	}
	if store.PartyClientIndex(f.Party) != idx {
		return fmt.Errorf("this field belongs to another signer")
	}
	if f.Type == store.FieldSignature || f.Type == store.FieldInitials {
		return fmt.Errorf("use the marks endpoint for signature and initials fields")
	}
	if f.MaxLength > 0 && len([]rune(value)) > f.MaxLength {
		return fmt.Errorf("this field is limited to %d characters", f.MaxLength)
	}
	clients := p.EffectiveClients()
	filledBy := store.ClientParty(idx)
	unchanged := false
	if _, err := s.saveClientEdit(ctx, p, func(cur *store.Package) error {
		unchanged = false
		if len(cur.Clients) > 0 && idx-1 < len(cur.Clients) && cur.Clients[idx-1].CompletedAt != nil {
			return fmt.Errorf("this document has already been completed")
		}
		if cur.Fields == nil {
			cur.Fields = map[string]store.FieldValue{}
		}
		if cur.Fields[fieldID].Locked {
			return fmt.Errorf("this field is locked")
		}
		// Saving the value that is already stored is not a change, so it adds
		// no "Filled in" line to the signing record.
		if prev, ok := cur.Fields[fieldID]; ok && prev.Value == value {
			unchanged = true
			return nil
		}
		if f.Type == "phone" && f.PhoneFormat != "" {
			value = FormatPhoneForBlock(value, f.PhoneFormat)
		}
		cur.Fields[fieldID] = store.FieldValue{Value: value, FilledBy: filledBy}
		return nil
	}); err != nil {
		return err
	}
	if unchanged {
		return nil
	}
	_, _ = s.Audit.Append(ctx, audit.Entry{
		PackageID: p.ID, BusinessID: p.BusinessID, Action: "field_filled", State: p.Status,
		ActorType: "client", Name: clientAuditName(client, idx, len(clients)), IP: ip, UserAgent: ua, Detail: fieldID,
	})
	return nil
}

func upsertMark(marks []store.AppliedMark, next store.AppliedMark) []store.AppliedMark {
	out := make([]store.AppliedMark, len(marks))
	copy(out, marks)
	for i := range out {
		if out[i].FieldID == next.FieldID {
			out[i] = next
			return out
		}
	}
	return append(out, next)
}

func (s *Service) ApplyMark(ctx context.Context, code, pin, fieldID, kind, method, imagePNG, ip, ua string, bulk bool) error {
	p, client, idx, err := s.openPublicPackageForClient(ctx, code, pin, true)
	if err != nil {
		return err
	}
	snap, err := s.LoadSnapshot(ctx, p)
	if err != nil {
		return err
	}
	if kind != store.FieldInitials && kind != store.FieldSignature {
		return fmt.Errorf("initials and signature are separate actions")
	}
	normMethod, err := normalizeMarkMethod(method)
	if err != nil {
		return err
	}
	method = normMethod
	clients := p.EffectiveClients()
	storedFieldID := fieldID
	if pageInitIdx := store.PageInitialsClientIndex(fieldID); pageInitIdx > 0 && kind == store.FieldInitials {
		if fieldID != "page-initials" && pageInitIdx != idx {
			return fmt.Errorf("this box belongs to another signer")
		}
		needsPageInit := false
		for _, d := range snap.Documents {
			if d.RequireInitialsEveryPage && d.IncludesClient(idx) {
				needsPageInit = true
				break
			}
		}
		if !needsPageInit {
			return fmt.Errorf("unknown field")
		}
		storedFieldID = store.PageInitialsFieldID(idx)
	} else {
		f, err := fieldDefFromSnapshot(snap, fieldID)
		if err != nil {
			return err
		}
		if store.IsCompanyParty(f.Party) {
			return fmt.Errorf("this box is for the business signer")
		}
		if store.PartyClientIndex(f.Party) != idx {
			return fmt.Errorf("this box belongs to another signer")
		}
		if f.Type != kind {
			return fmt.Errorf("this box only accepts %s", f.Type)
		}
	}
	pngBytes, _, _, err := pdf.DecodePNGDataURL(imagePNG)
	if err != nil {
		return err
	}
	randSuffix, err := crypto.RandomHex(6)
	if err != nil {
		return err
	}
	imageKey := fmt.Sprintf("packages/%s/%s/marks/%s-%s.png", p.BusinessID, p.ID, storedFieldID, randSuffix)
	if err := s.Store.PutBlob(ctx, store.Blob{Key: imageKey, ContentType: "image/png", Bytes: pngBytes}); err != nil {
		return err
	}
	now := time.Now().UTC()
	signerName := strings.TrimSpace(client.Name)
	if signerName == "" {
		signerName = clientAuditName(client, idx, len(clients))
	}
	mark := store.AppliedMark{
		FieldID: storedFieldID, Kind: kind, Method: method, ImageKey: imageKey,
		ClientIndex: idx, SignerName: signerName, AppliedAt: now, Bulk: bulk,
	}
	if _, err := s.saveClientEdit(ctx, p, func(cur *store.Package) error {
		if len(cur.Clients) > 0 && idx-1 < len(cur.Clients) && cur.Clients[idx-1].CompletedAt != nil {
			return fmt.Errorf("this document has already been completed")
		}
		cur.Marks = upsertMark(cur.Marks, mark)
		if cur.Status == store.PkgSent {
			cur.Status = store.PkgHalfSigned
		}
		return nil
	}); err != nil {
		return err
	}
	action := "signed_box"
	if kind == store.FieldInitials {
		action = "initialled_box"
	}
	if bulk {
		action = action + "_bulk"
	}
	_, _ = s.Audit.Append(ctx, audit.Entry{
		PackageID: p.ID, BusinessID: p.BusinessID, Action: action, State: p.Status,
		ActorType: "client", Name: clientAuditName(client, idx, len(clients)), IP: ip, UserAgent: ua, Detail: storedFieldID,
	})
	return nil
}

func markBelongsToClient(m store.AppliedMark, snap store.PackageSnapshot, clientIdx int) bool {
	if m.ClientIndex > 0 {
		return m.ClientIndex == clientIdx
	}
	if pi := store.PageInitialsClientIndex(m.FieldID); pi > 0 {
		return pi == clientIdx
	}
	if f, err := fieldDefFromSnapshot(snap, m.FieldID); err == nil {
		return store.PartyClientIndex(f.Party) == clientIdx
	}
	return clientIdx == 1
}

func (s *Service) ApplyAll(ctx context.Context, code, pin, kind, method, imagePNG, ip, ua string) error {
	p, client, idx, err := s.openPublicPackageForClient(ctx, code, pin, true)
	if err != nil {
		return err
	}
	snap, err := s.LoadSnapshot(ctx, p)
	if err != nil {
		return err
	}
	if kind != store.FieldInitials && kind != store.FieldSignature {
		return fmt.Errorf("initials and signature are separate actions")
	}
	normMethod, err := normalizeMarkMethod(method)
	if err != nil {
		return err
	}
	method = normMethod
	clients := p.EffectiveClients()
	first := false
	for _, m := range p.Marks {
		if m.Kind == kind && markBelongsToClient(m, snap, idx) {
			first = true
			break
		}
	}
	if !first {
		return fmt.Errorf("place the first %s before applying to the rest", kind)
	}
	pngBytes, _, _, err := pdf.DecodePNGDataURL(imagePNG)
	if err != nil {
		return err
	}
	randSuffix, err := crypto.RandomHex(6)
	if err != nil {
		return err
	}
	imageKey := fmt.Sprintf("packages/%s/%s/marks/bulk-%s-%s.png", p.BusinessID, p.ID, kind, randSuffix)
	if err := s.Store.PutBlob(ctx, store.Blob{Key: imageKey, ContentType: "image/png", Bytes: pngBytes}); err != nil {
		return err
	}

	now := time.Now().UTC()
	signerName := strings.TrimSpace(client.Name)
	if signerName == "" {
		signerName = clientAuditName(client, idx, len(clients))
	}
	var appliedIDs []string
	if _, err := s.saveClientEdit(ctx, p, func(cur *store.Package) error {
		if len(cur.Clients) > 0 && idx-1 < len(cur.Clients) && cur.Clients[idx-1].CompletedAt != nil {
			return fmt.Errorf("this document has already been completed")
		}
		appliedNow := map[string]bool{}
		for _, m := range cur.Marks {
			appliedNow[m.FieldID] = true
		}
		appliedIDs = nil
		for _, d := range snap.Documents {
			for _, f := range d.Fields {
				if store.PartyClientIndex(f.Party) != idx {
					continue
				}
				if f.Type != kind || appliedNow[f.ID] {
					continue
				}
				cur.Marks = upsertMark(cur.Marks, store.AppliedMark{
					FieldID: f.ID, Kind: kind, Method: method, ImageKey: imageKey,
					ClientIndex: idx, SignerName: signerName, AppliedAt: now, Bulk: true,
				})
				appliedNow[f.ID] = true
				appliedIDs = append(appliedIDs, f.ID)
			}
		}
		if cur.Status == store.PkgSent {
			cur.Status = store.PkgHalfSigned
		}
		return nil
	}); err != nil {
		return err
	}
	if len(appliedIDs) == 0 {
		return nil
	}
	action := "signed_box_bulk"
	if kind == store.FieldInitials {
		action = "initialled_box_bulk"
	}
	actorName := clientAuditName(client, idx, len(clients))
	for _, fid := range appliedIDs {
		_, _ = s.Audit.Append(ctx, audit.Entry{
			PackageID: p.ID, BusinessID: p.BusinessID, Action: action, State: p.Status,
			ActorType: "client", Name: actorName, IP: ip, UserAgent: ua, Detail: fid,
		})
	}
	return nil
}

func fieldDisplayLabel(f store.Field) string {
	if strings.TrimSpace(f.Label) != "" {
		return f.Label
	}
	return f.ID
}

func isCheckboxChecked(val string) bool {
	switch strings.ToLower(strings.TrimSpace(val)) {
	case "true", "yes", "1", "checked", "on":
		return true
	}
	return false
}

func (s *Service) CompleteClient(ctx context.Context, code, pin, ip, ua string) (store.Package, error) {
	p, client, idx, err := s.openPublicPackageForClient(ctx, code, pin, false)
	if err != nil {
		return store.Package{}, err
	}
	if p.Status == store.PkgDeclined {
		return store.Package{}, fmt.Errorf("this agreement was declined")
	}
	if p.Status == store.PkgCancelled {
		return store.Package{}, fmt.Errorf("this agreement was cancelled")
	}
	if p.Status == store.PkgSigned || p.Status == store.PkgPendingReview {
		return store.Package{}, fmt.Errorf("this document has already been completed")
	}
	if client.CompletedAt != nil && !p.AllClientsCompleted() {
		return store.Package{}, fmt.Errorf("you have already finished signing; waiting for the other signers")
	}
	snap, err := s.LoadSnapshot(ctx, p)
	if err != nil {
		return store.Package{}, err
	}
	if !client.Consented {
		return store.Package{}, fmt.Errorf("confirm that you agree to sign electronically")
	}
	loaded := p.Clone()
	clients := p.EffectiveClients()

	marksByField := map[string]store.AppliedMark{}
	hasClientInitials := false
	for _, m := range p.Marks {
		marksByField[m.FieldID] = m
		if m.Kind == store.FieldInitials && m.ImageKey != "" && markBelongsToClient(m, snap, idx) {
			hasClientInitials = true
		}
	}

	now := time.Now().UTC()
	if p.Fields == nil {
		p.Fields = map[string]store.FieldValue{}
	}
	clientOwnFields := map[string]store.FieldValue{}
	needsPageInitials := false
	needsCompany := false
	for _, d := range snap.Documents {
		if d.RequireInitialsEveryPage && d.IncludesClient(idx) {
			needsPageInitials = true
		}
		if agreementNeedsCompany(d.SigningTitles, d.CompanySignerID, d.Fields) {
			needsCompany = true
		}
		for _, f := range d.Fields {
			if store.PartyClientIndex(f.Party) != idx {
				continue
			}
			switch f.Type {
			case store.FieldSignature:
				m, ok := marksByField[f.ID]
				if !ok || m.Kind != store.FieldSignature || m.ImageKey == "" {
					return store.Package{}, fmt.Errorf("apply your signature to %s", fieldDisplayLabel(f))
				}
			case store.FieldInitials:
				m, ok := marksByField[f.ID]
				if !ok || m.Kind != store.FieldInitials || m.ImageKey == "" {
					return store.Package{}, fmt.Errorf("apply your initials to %s", fieldDisplayLabel(f))
				}
			default:
				if f.Type == "date" && f.AutoFillSigningDate && pdf.IndentFor(snap.RendererVersion) {
					v := store.FieldValue{Value: signingDayString(s.businessTimezone(ctx, p.BusinessID), now), FilledBy: "system"}
					p.Fields[f.ID] = v
					clientOwnFields[f.ID] = v
				} else if f.Type == "date" && f.AutoFillSigningDate && strings.TrimSpace(p.Fields[f.ID].Value) == "" {
					v := store.FieldValue{Value: now.Format("2006-01-02"), FilledBy: "system"}
					p.Fields[f.ID] = v
					clientOwnFields[f.ID] = v
				} else if v, ok := p.Fields[f.ID]; ok {
					clientOwnFields[f.ID] = v
				}
				if f.Required {
					val := strings.TrimSpace(p.Fields[f.ID].Value)
					if f.Type == "checkbox" {
						if !isCheckboxChecked(val) {
							return store.Package{}, fmt.Errorf("complete required field %s", fieldDisplayLabel(f))
						}
					} else if val == "" {
						return store.Package{}, fmt.Errorf("complete required field %s", fieldDisplayLabel(f))
					}
				}
			}
		}
	}
	if needsPageInitials && !hasClientInitials {
		return store.Package{}, fmt.Errorf("apply your initials (required on every page)")
	}

	firstClientCompletion := false
	becameAllDone := false
	p, err = s.updatePackageFrom(ctx, p.BusinessID, p.ID, &loaded, func(cur *store.Package) (bool, error) {
		firstClientCompletion = false
		becameAllDone = false
		if store.PackageInTrash(*cur) {
			return false, fmt.Errorf("this document is no longer available")
		}
		if cur.Status == store.PkgDeclined {
			return false, fmt.Errorf("this agreement was declined")
		}
		if cur.Status == store.PkgCancelled {
			return false, fmt.Errorf("this agreement was cancelled")
		}
		if cur.Status == store.PkgSigned || cur.Status == store.PkgPendingReview {
			return false, errCompleted()
		}
		if len(cur.Clients) == 0 {
			cur.Clients = cur.EffectiveClients()
		}
		if idx-1 < 0 || idx-1 >= len(cur.Clients) {
			return false, fmt.Errorf("this signing link is not valid")
		}
		if cur.Clients[idx-1].CompletedAt != nil {
			// Allow a retry of final sealing when all clients already completed
			// but sealing/auto-sign did not finish yet.
			if cur.AllClientsCompleted() && cur.Status != store.PkgSigned && cur.Status != store.PkgPendingReview {
				becameAllDone = true
				return false, nil
			}
			return false, errCompleted()
		}
		t := now
		cur.Clients[idx-1].CompletedAt = &t
		firstClientCompletion = true
		// Merge ONLY this client's fields so concurrent edits by another client are never overwritten.
		if cur.Fields == nil {
			cur.Fields = map[string]store.FieldValue{}
		}
		for k, v := range clientOwnFields {
			cur.Fields[k] = v
		}
		if cur.AllClientsCompleted() {
			if cur.ClientCompletedAt == nil {
				tt := now
				cur.ClientCompletedAt = &tt
				becameAllDone = true
			}
		} else if cur.Status == store.PkgSent {
			cur.Status = store.PkgHalfSigned
		}
		cur.SyncLegacyClientFields()
		cur.UpdatedAt = now
		return true, nil
	})
	if err != nil {
		return store.Package{}, err
	}
	if firstClientCompletion {
		_, _ = s.Audit.Append(ctx, audit.Entry{
			PackageID: p.ID, BusinessID: p.BusinessID, Action: "client_completed", State: p.Status,
			ActorType: "client", Name: clientAuditName(client, idx, len(clients)), IP: ip, UserAgent: ua,
		})
	}
	if !becameAllDone {
		return p, nil
	}
	legacy := snapshotLacksPerDocAutoSign(snap)
	if p.AutoSign && !legacy {
		// Check again against the frozen snapshot, so a package sent before
		// this rule (for example a mixed package stored as auto-sign) waits
		// for review instead of being signed automatically.
		if again := evaluateAutoSignDocs(autoSignDocsFromSnapshot(snap), p.Fields); !again.Enabled {
			p.AutoSign = false
			for _, d := range snap.Documents {
				if agreementNeedsCompany(d.SigningTitles, d.CompanySignerID, d.Fields) {
					needsCompany = true
				}
			}
		}
	}
	if p.SecurityHold {
		p.AutoSign = false
	}
	if p.AutoSign {
		return s.autoSignAndSeal(ctx, p, snap, legacy)
	}
	if needsCompany {
		return s.waitForCompanyReview(ctx, p)
	}
	return s.seal(ctx, p, snap)
}

// ClientDecline lets any client decline the agreement through their signing link.
// One client declining stops the entire package for all clients and records who declined.
func (s *Service) ClientDecline(ctx context.Context, code, pin, reason, ip, ua string) (store.Package, error) {
	p, client, idx, err := s.openPublicPackageForClient(ctx, code, pin, false)
	if err != nil {
		return store.Package{}, err
	}
	clients := p.EffectiveClients()
	actorName := clientAuditName(client, idx, len(clients))
	reason = strings.TrimSpace(reason)
	now := time.Now().UTC()
	updated, err := s.updatePackageFrom(ctx, p.BusinessID, p.ID, &p, func(cur *store.Package) (bool, error) {
		if store.PackageInTrash(*cur) {
			return false, fmt.Errorf("this document is no longer available")
		}
		if cur.Status == store.PkgSigned {
			return false, fmt.Errorf("this package is already signed, so it cannot be declined")
		}
		if cur.Status == store.PkgDeclined {
			return false, fmt.Errorf("this package was already declined")
		}
		if cur.Status == store.PkgCancelled {
			return false, fmt.Errorf("this agreement was cancelled")
		}
		if len(cur.Clients) == 0 {
			cur.Clients = cur.EffectiveClients()
		}
		if idx-1 >= 0 && idx-1 < len(cur.Clients) {
			t := now
			cur.Clients[idx-1].DeclinedAt = &t
			cur.Clients[idx-1].DeclineReason = reason
		}
		cur.Status = store.PkgDeclined
		cur.DeclineReason = reason
		cur.DeclinedBy = actorName
		cur.UpdatedAt = now
		return true, nil
	})
	if err != nil {
		return store.Package{}, err
	}
	_, _ = s.Audit.Append(ctx, audit.Entry{
		PackageID: updated.ID, BusinessID: updated.BusinessID, Action: "declined", State: updated.Status,
		ActorType: "client", Name: actorName, IP: ip, UserAgent: ua, Detail: reason,
	})
	return updated, nil
}

// memberQualifiesForEveryCompanyAgreement reports whether m may sign for the
// company on every agreement in the package that needs the business.
func memberQualifiesForEveryCompanyAgreement(m store.Member, docs []autoSignDoc) bool {
	for _, d := range docs {
		if !agreementNeedsCompany(d.SigningTitles, d.CompanySignerID, d.Fields) {
			continue
		}
		if id := strings.TrimSpace(d.CompanySignerID); id != "" {
			if m.UserID != id {
				return false
			}
			continue
		}
		if len(d.SigningTitles) == 0 {
			// No person and no signing title chosen. The agreement needs the
			// business only because it has a Business signature block, as the
			// new-template default does. Any active member with an enabled
			// Specimen may sign, as templates without a Business block did.
			continue
		}
		ok := false
		for _, title := range d.SigningTitles {
			if title == m.Title {
				ok = true
			}
		}
		if !ok {
			return false
		}
	}
	return true
}

func (s *Service) waitForCompanyReview(ctx context.Context, p store.Package) (store.Package, error) {
	p, err := s.saveProgress(ctx, p, func(cur *store.Package) {
		cur.Status = store.PkgPendingReview
		cur.UpdatedAt = time.Now().UTC()
	})
	if err != nil {
		return store.Package{}, err
	}
	_, _ = s.Audit.Append(ctx, audit.Entry{
		PackageID: p.ID, BusinessID: p.BusinessID, Action: "pending_review", State: p.Status,
		ActorType: "system", Name: "Signing.co.za",
	})
	return p, nil
}

func (s *Service) autoSignAndSeal(ctx context.Context, p store.Package, snap store.PackageSnapshot, legacy bool) (store.Package, error) {
	members, err := s.Store.ListMembers(ctx, p.BusinessID)
	if err != nil {
		// A failed read must not send the package to review as if nobody could sign.
		return store.Package{}, store.StorageFault(err)
	}
	var signer *store.Member
	var titles []string
	var explicitID string
	for _, d := range snap.Documents {
		titles = append(titles, d.SigningTitles...)
		if d.CompanySignerID != "" {
			explicitID = d.CompanySignerID
		}
	}
	if explicitID != "" {
		// A chosen business signer is the only person Auto-Sign may use.
		// If that person can no longer sign, the package waits for review.
		for i := range members {
			m := members[i]
			if m.UserID != explicitID {
				continue
			}
			if m.Status == store.MemberActive && m.SpecimenEnabled {
				signer = &m
			}
			break
		}
	} else if legacy {
		for i := range members {
			m := members[i]
			if m.Status != store.MemberActive || !m.SpecimenEnabled {
				continue
			}
			for _, title := range titles {
				if m.Title == title {
					signer = &m
					break
				}
			}
			if signer != nil {
				break
			}
		}
	} else {
		// One person must be allowed to sign every agreement that needs the
		// company: the chosen business signer, or a holder of one of that
		// agreement's signing titles.
		docs := autoSignDocsFromSnapshot(snap)
		for i := range members {
			m := members[i]
			if m.Status != store.MemberActive || !m.SpecimenEnabled {
				continue
			}
			if memberQualifiesForEveryCompanyAgreement(m, docs) {
				signer = &m
				break
			}
		}
	}
	if signer == nil {
		return s.waitForCompanyReview(ctx, p)
	}
	spec, err := s.Store.GetSpecimen(ctx, p.BusinessID, signer.UserID)
	if err != nil && !errors.Is(err, store.ErrNotFound) {
		return store.Package{}, store.StorageFault(err)
	}
	if err != nil || spec.ActiveVersion == 0 {
		if saved, err := s.saveProgress(ctx, p, func(cur *store.Package) {
			cur.Status = store.PkgPendingReview
			cur.UpdatedAt = time.Now().UTC()
		}); err == nil {
			p = saved
		}
		return p, nil
	}
	alreadyRecorded := p.CompanySignedBy == signer.UserID && p.CompanySpecimenVer == spec.ActiveVersion
	recordSpecimenImages(&p, signer.UserID, spec)
	p.CompanySignedBy = signer.UserID
	p.CompanySpecimenVer = spec.ActiveVersion
	if snap.SignerIdentity {
		fillSignerIdentityValues(snap, p.Fields, *signer)
	}
	p.UpdatedAt = time.Now().UTC()
	// Persist business signer selection before sealing (status stays non-signed until seal succeeds).
	signerID, signerVer := p.CompanySignedBy, p.CompanySpecimenVer
	sigKey, iniKey := p.CompanySpecimenSigKey, p.CompanySpecimenIniKey
	p, err = s.saveProgress(ctx, p, func(cur *store.Package) {
		cur.CompanySignedBy = signerID
		cur.CompanySpecimenVer = signerVer
		cur.CompanySpecimenSigKey = sigKey
		cur.CompanySpecimenIniKey = iniKey
		if snap.SignerIdentity {
			if cur.Fields == nil {
				cur.Fields = map[string]store.FieldValue{}
			}
			fillSignerIdentityValues(snap, cur.Fields, *signer)
		}
		cur.UpdatedAt = time.Now().UTC()
	})
	if err != nil {
		return store.Package{}, err
	}
	if !alreadyRecorded {
		_, _ = s.Audit.Append(ctx, audit.Entry{
			PackageID: p.ID, BusinessID: p.BusinessID, Action: "auto_signed", State: p.Status,
			ActorType: "member", UserID: signer.UserID, Name: signer.Name, Title: signer.Title, Role: signer.Role,
			Detail: fmt.Sprintf("specimen v%d", spec.ActiveVersion),
		})
	}
	return s.seal(ctx, p, snap)
}

// Countersign is in company_countersign.go.

// Decline lets the business close a package that was sent and is not finished.
// Only the person who created it, an Admin or a Manager may decline, the same
// people who may send it. A signed package can never be declined.
func (s *Service) Decline(ctx context.Context, actor store.Member, pkgID, reason string) error {
	p, err := s.Store.GetPackage(ctx, actor.BusinessID, pkgID)
	if err != nil {
		return err
	}
	if !canManagePackage(actor, p) {
		return fmt.Errorf("only the person who created this package, an Admin or a Manager can decline it")
	}
	for attempt := 0; attempt < 5; attempt++ {
		if store.PackageInTrash(p) {
			return fmt.Errorf("this package is in the Trash, so it cannot be declined")
		}
		switch p.Status {
		case store.PkgSent, store.PkgHalfSigned, store.PkgPendingReview:
		case store.PkgSigned:
			return fmt.Errorf("this package is already signed, so it cannot be declined")
		case store.PkgDeclined:
			return fmt.Errorf("this package was already declined")
		case store.PkgDraft:
			return fmt.Errorf("this package has not been sent yet, so there is nothing to decline; move it to the Trash instead")
		default:
			return fmt.Errorf("this package cannot be declined in its current state")
		}
		next := p.Clone()
		next.Status = store.PkgDeclined
		next.DeclineReason = reason
		next.DeclinedBy = actor.Name
		next.UpdatedAt = time.Now().UTC()
		ok, err := s.savePackage(ctx, p, next)
		if err != nil {
			return err
		}
		if ok {
			_, _ = s.Audit.Append(ctx, audit.Entry{
				PackageID: p.ID, BusinessID: p.BusinessID, Action: "declined", State: next.Status,
				ActorType: "member", UserID: actor.UserID, Name: actor.Name, Title: actor.Title, Role: actor.Role, Detail: reason,
			})
			return nil
		}
		p, err = s.Store.GetPackage(ctx, actor.BusinessID, pkgID)
		if err != nil {
			return err
		}
	}
	return ErrPackageChanged
}

// recordSpecimenImages stores the exact Specimen images active when the business
// signs, so the sealed document uses them even if older version numbers clash.
// A retry of a sealing that failed keeps the images recorded the first time,
// unless a different person is now signing. A package signed before these keys
// existed keeps none, and is resolved from the history by time instead.
func recordSpecimenImages(p *store.Package, signerID string, spec store.Specimen) {
	if p.CompanySignedBy == "" {
		p.CompanySpecimenSigKey = spec.SignatureKey
		p.CompanySpecimenIniKey = spec.InitialsKey
		return
	}
	if p.CompanySignedBy != signerID {
		p.CompanySpecimenSigKey = spec.SignatureKey
		p.CompanySpecimenIniKey = spec.InitialsKey
	}
}

// legacySpecimenKeys finds the Specimen images for a package signed before the
// image keys were recorded. Older history can hold two different rows with the
// same version number, because a swap back used to reuse the old number and the
// next save then reused the number after it. Taking the first row with the
// number could pick the wrong image. Instead, use the row that was active at
// the signing time: the latest row created at or before the business signing
// audit event. If that cannot be decided, fall back to the first row with the
// recorded number, as before. Nothing stored is changed.
func (s *Service) legacySpecimenKeys(ctx context.Context, p store.Package, events []store.AuditEvent) (string, string, error) {
	vers, verr := s.Store.ListSpecimenVersions(ctx, p.BusinessID, p.CompanySignedBy)
	if verr != nil {
		return "", "", verr
	}
	var matching []store.SpecimenVersion
	for _, v := range vers {
		if v.Version == p.CompanySpecimenVer {
			matching = append(matching, v)
		}
	}
	clash := false
	for _, v := range matching {
		if v.SignatureKey != matching[0].SignatureKey || v.InitialsKey != matching[0].InitialsKey {
			clash = true
		}
	}
	if clash {
		var signedAt time.Time
		for _, e := range events {
			if e.Action == "auto_signed" || e.Action == "countersigned" {
				signedAt = e.CreatedAt
			}
		}
		if !signedAt.IsZero() {
			var active *store.SpecimenVersion
			for i := range vers {
				v := vers[i]
				if v.CreatedAt.After(signedAt) {
					continue
				}
				if active == nil || v.CreatedAt.After(active.CreatedAt) {
					active = &vers[i]
				}
			}
			if active != nil && active.SignatureKey != "" {
				return active.SignatureKey, active.InitialsKey, nil
			}
		}
	}
	if len(matching) > 0 {
		return matching[0].SignatureKey, matching[0].InitialsKey, nil
	}
	return "", "", nil
}

func (s *Service) resolveCompanySpecimen(ctx context.Context, p store.Package, events []store.AuditEvent) (*pdf.CompanySignAsset, error) {
	if p.CompanySignedBy == "" {
		return nil, nil
	}
	member, err := s.Store.GetMember(ctx, p.BusinessID, p.CompanySignedBy)
	if err != nil {
		return nil, fmt.Errorf("could not load business signer: %w", err)
	}
	var sigKey, iniKey string
	if p.CompanySpecimenSigKey != "" {
		// Recorded when the business signed: the exact images active then.
		sigKey, iniKey = p.CompanySpecimenSigKey, p.CompanySpecimenIniKey
	} else {
		var lerr error
		sigKey, iniKey, lerr = s.legacySpecimenKeys(ctx, p, events)
		if lerr != nil {
			return nil, fmt.Errorf("could not load company specimen history: %w", store.StorageFault(lerr))
		}
	}
	if sigKey == "" {
		spec, err := s.Store.GetSpecimen(ctx, p.BusinessID, p.CompanySignedBy)
		if err != nil {
			return nil, fmt.Errorf("could not load company specimen: %w", err)
		}
		sigKey = spec.SignatureKey
		iniKey = spec.InitialsKey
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
	action := "countersigned"
	signedAt := time.Now().UTC()
	for _, e := range events {
		if e.Action == "auto_signed" || e.Action == "countersigned" {
			action = e.Action
			signedAt = e.CreatedAt
		}
	}
	return &pdf.CompanySignAsset{
		SignerName:      member.Name,
		SignerTitle:     member.Title,
		Action:          action,
		SpecimenVersion: p.CompanySpecimenVer,
		SignatureBytes:  sigBlob.Bytes,
		InitialsBytes:   iniBytes,
		SignedAt:        signedAt,
	}, nil
}

func (s *Service) loadMarkAssets(ctx context.Context, p store.Package, snap store.PackageSnapshot, errPrefix string) (map[string]pdf.MarkAsset, *pdf.MarkAsset, []pdf.ClientInitialsAsset, error) {
	markAssets := map[string]pdf.MarkAsset{}
	var pageInitials *pdf.MarkAsset
	clientInitByIdx := map[int]pdf.MarkAsset{}
	names := packageClientNames(p)
	clients := p.EffectiveClients()
	for _, m := range p.Marks {
		if m.ImageKey == "" {
			return nil, nil, nil, fmt.Errorf("%s: mark image is missing for field %q", errPrefix, m.FieldID)
		}
		blob, err := s.Store.GetBlob(ctx, m.ImageKey)
		if err != nil {
			if !errors.Is(err, store.ErrNotFound) {
				return nil, nil, nil, store.StorageFault(err)
			}
			return nil, nil, nil, fmt.Errorf("%s: mark image for field %q could not be loaded: %w", errPrefix, m.FieldID, err)
		}
		cIdx := m.ClientIndex
		if cIdx <= 0 {
			if pi := store.PageInitialsClientIndex(m.FieldID); pi > 0 {
				cIdx = pi
			} else if f, ferr := fieldDefFromSnapshot(snap, m.FieldID); ferr == nil {
				cIdx = store.PartyClientIndex(f.Party)
			}
		}
		if cIdx <= 0 {
			cIdx = 1
		}
		signer := strings.TrimSpace(m.SignerName)
		if signer == "" {
			signer = names[cIdx]
		}
		if signer == "" {
			signer = clientName(p)
		}
		asset := pdf.MarkAsset{
			FieldID:    m.FieldID,
			Kind:       m.Kind,
			Method:     m.Method,
			ImageBytes: blob.Bytes,
			AppliedAt:  m.AppliedAt,
			SignerName: signer,
		}
		markAssets[m.FieldID] = asset
		if m.Kind == store.FieldInitials {
			if pageInitials == nil {
				cp := asset
				pageInitials = &cp
			}
			if _, exists := clientInitByIdx[cIdx]; !exists || store.PageInitialsClientIndex(m.FieldID) == cIdx {
				clientInitByIdx[cIdx] = asset
			}
		}
	}
	var clientPageInits []pdf.ClientInitialsAsset
	for i, c := range clients {
		idx := c.Index
		if idx <= 0 {
			idx = i + 1
		}
		if asset, ok := clientInitByIdx[idx]; ok {
			lbl := fmt.Sprintf("C%d", idx)
			if len(clients) <= 3 && strings.TrimSpace(c.Role) != "" {
				lbl = strings.TrimSpace(c.Role)
				if len([]rune(lbl)) > 10 {
					lbl = string([]rune(lbl)[:10])
				}
			}
			clientPageInits = append(clientPageInits, pdf.ClientInitialsAsset{
				ClientIndex: idx,
				Label:       lbl,
				Mark:        asset,
			})
		}
	}
	return markAssets, pageInitials, clientPageInits, nil
}

func packageClientSummaries(p store.Package) []string {
	clients := p.EffectiveClients()
	out := make([]string, 0, len(clients))
	for i, c := range clients {
		idx := c.Index
		if idx <= 0 {
			idx = i + 1
		}
		out = append(out, clientAuditName(c, idx, len(clients)))
	}
	return out
}

func signingDayString(tz string, at time.Time) string {
	loc := time.FixedZone("SAST", 2*60*60)
	if tz = strings.TrimSpace(tz); tz != "" {
		if l, err := time.LoadLocation(tz); err == nil {
			loc = l
		}
	}
	return at.In(loc).Format("2006-01-02")
}

func (s *Service) businessTimezone(ctx context.Context, businessID string) string {
	biz, err := s.Store.GetBusiness(ctx, businessID)
	if err != nil {
		return ""
	}
	return biz.Timezone
}

// fillCompanySigningDays sets Business signing-day date blocks to the day the
// Business signs, including Auto-Sign. Values already stored stay as they are
// only when the block is not a signing-day block.
func fillCompanySigningDays(p *store.Package, snap store.PackageSnapshot, day string) {
	if p.Fields == nil {
		p.Fields = map[string]store.FieldValue{}
	}
	for _, d := range snap.Documents {
		for _, f := range d.Fields {
			if f.Type == "date" && f.AutoFillSigningDate && isCompanyParty(f.Party) {
				p.Fields[f.ID] = store.FieldValue{Value: day, FilledBy: "system"}
			}
		}
	}
}

func (s *Service) seal(ctx context.Context, p store.Package, snap store.PackageSnapshot) (store.Package, error) {
	// Verify frozen.pdf remains intact and matches the recorded sent hash.
	src, err := s.Store.GetBlob(ctx, p.PDFKey)
	if err != nil {
		return store.Package{}, fmt.Errorf("cannot seal package: sent document (frozen.pdf) is missing: %w", err)
	}
	if p.PDFHash != "" {
		actual := fmt.Sprintf("%x", signing.Digest(src.Bytes))
		if actual != p.PDFHash {
			return store.Package{}, fmt.Errorf("cannot seal package: sent document (frozen.pdf) hash mismatch")
		}
	}

	// Resolve every applied mark image; fail closed if any image is missing or unreadable.
	markAssets, pageInitials, clientPageInits, err := s.loadMarkAssets(ctx, p, snap, "cannot seal package")
	if err != nil {
		return store.Package{}, err
	}

	events, err := s.Store.ListAudit(ctx, p.ID)
	if err != nil {
		// Never seal a signed PDF whose Signing Record is missing its history.
		return store.Package{}, fmt.Errorf("cannot seal package: signing record could not be loaded: %w", store.StorageFault(err))
	}
	biz, err := s.Store.GetBusiness(ctx, p.BusinessID)
	if err != nil {
		return store.Package{}, fmt.Errorf("cannot seal package: business could not be loaded: %w", store.StorageFault(err))
	}

	compAsset, err := s.resolveCompanySpecimen(ctx, p, events)
	if err != nil {
		return store.Package{}, fmt.Errorf("cannot seal package: %w", err)
	}
	// When different agreements were signed for the business by different
	// people, each agreement gets its own business signature.
	docAssets, err := s.docCompanyAssets(ctx, p, snap)
	if err != nil {
		return store.Package{}, fmt.Errorf("cannot seal package: %w", err)
	}

	// Each sealing attempt writes to its own unique blob keys so concurrent
	// submissions or retries after a mid-way storage failure can never
	// overwrite a winning attempt's files.
	attempt, err := crypto.RandomHex(6)
	if err != nil {
		return store.Package{}, err
	}

	now := time.Now().UTC()
	if pdf.IndentFor(snap.RendererVersion) {
		fillCompanySigningDays(&p, snap, signingDayString(biz.Timezone, now))
	}
	splitDocs := snap.SeparateDocumentPDFs && len(p.DocumentPDFs) == len(snap.Documents) && len(snap.Documents) >= 2
	var updatedDocPDFs []store.DocumentPDF
	type pendingBlob struct {
		key   string
		bytes []byte
	}
	var blobsToWrite []pendingBlob

	if splitDocs {
		updatedDocPDFs = make([]store.DocumentPDF, len(p.DocumentPDFs))
		copy(updatedDocPDFs, p.DocumentPDFs)
		// Verify every agreement's sent PDF before sealing any of them.
		for i, dp := range updatedDocPDFs {
			if dp.PDFKey == "" {
				return store.Package{}, fmt.Errorf("cannot seal package: sent agreement %d PDF is missing", i+1)
			}
			dSrc, err := s.Store.GetBlob(ctx, dp.PDFKey)
			if err != nil {
				return store.Package{}, fmt.Errorf("cannot seal package: sent agreement %d PDF is missing: %w", i+1, err)
			}
			if dp.PDFHash != "" {
				actual := fmt.Sprintf("%x", signing.Digest(dSrc.Bytes))
				if actual != dp.PDFHash {
					return store.Package{}, fmt.Errorf("cannot seal package: sent agreement %d PDF hash mismatch", i+1)
				}
			}
		}
		allFieldLabels := map[string]string{}
		for _, sd := range snap.Documents {
			for _, f := range sd.Fields {
				if lbl := strings.TrimSpace(f.Label); lbl != "" {
					allFieldLabels[f.ID] = lbl
				}
			}
		}
		for i, d := range snap.Documents {
			var docComp *pdf.CompanySignAsset
			if docHasCompanySign(d) {
				docComp = compAsset
			}
			if docAssets != nil {
				docComp = docAssets[i]
			}
			docSigners := buildSignerSummaries(p, docComp)
			docSignedPDF, _, err := pdf.RenderPackage(pdf.PackageRenderInput{
				Title:                     d.Name,
				BusinessName:              biz.Name,
				ClientName:                clientName(p),
				Documents:                 s.fillDocPictures(ctx, snap, []pdf.DocumentInput{renderDocFromSnapshot(d)}),
				PackageHeaderFooterFields: packageHeaderFooterFields(snap),
				Values:                    p.Fields,
				Marks:                     markAssets,
				DrawPictures:              pdf.PicturesFor(snap.RendererVersion),
				MarkLayout:                pdf.MarkLayoutFor(snap.RendererVersion),
				FloatMarks:                pdf.FloatMarksFor(snap.RendererVersion),
				PageInitials:              pageInitials,
				CompanySign:               docComp,
				SigningDate:               now,
				CellBlocksOnNewLines:      pdf.CellBlocksOnNewLinesFor(snap.RendererVersion),
				CellListMarkers:           pdf.CellListMarkersFor(snap.RendererVersion),
				KeepIndent:                pdf.IndentFor(snap.RendererVersion),
				IncludeRecord: &pdf.LastPageInput{
					BusinessName:   biz.Name,
					AgreementName:  d.Name,
					AgreementNum:   i + 1,
					AgreementTotal: len(snap.Documents),
					PackageName:    p.Name,
					PackageID:      p.ID,
					PDFHash:        updatedDocPDFs[i].PDFHash,
					Signers:        docSigners,
					Events:         events,
					SignedAt:       now,
					CompanySign:    docComp,
					FieldLabels:    allFieldLabels,
				},
			})
			if err != nil {
				return store.Package{}, fmt.Errorf("cannot seal agreement %d: %w", i+1, err)
			}
			dDigest := signing.Digest(docSignedPDF)
			dSig, err := s.Signer.SignHash(ctx, dDigest)
			if err != nil {
				return store.Package{}, err
			}
			dSealed := pdf.AttachSignatureMarker(docSignedPDF, dSig)
			dSealedHash := signing.Digest(dSealed)
			dKey := fmt.Sprintf("packages/%s/%s/signed-doc-%d-%s.pdf", p.BusinessID, p.ID, i+1, attempt)
			blobsToWrite = append(blobsToWrite, pendingBlob{key: dKey, bytes: dSealed})
			updatedDocPDFs[i].SignedPDFKey = dKey
			updatedDocPDFs[i].SignedHash = fmt.Sprintf("%x", dSealedHash[:])
		}
	}

	signedPDF, _, err := pdf.RenderPackage(pdf.PackageRenderInput{
		Title:                     p.Name,
		BusinessName:              biz.Name,
		ClientName:                clientName(p),
		ClientNames:               packageClientNames(p),
		ClientRoles:               snap.ClientRoles,
		Documents:                 s.fillDocPictures(ctx, snap, docsForSeal(snap, docAssets)),
		DrawPictures:              pdf.PicturesFor(snap.RendererVersion),
		MarkLayout:                pdf.MarkLayoutFor(snap.RendererVersion),
		FloatMarks:                pdf.FloatMarksFor(snap.RendererVersion),
		PackageHeaderFooterFields: packageHeaderFooterFields(snap),
		Values:                    p.Fields,
		Marks:                     markAssets,
		PageInitials:              pageInitials,
		ClientPageInitials:        clientPageInits,
		CompanySign:               compAsset,
		SigningDate:               now,

		CellBlocksOnNewLines: pdf.CellBlocksOnNewLinesFor(snap.RendererVersion),
		CellListMarkers:      pdf.CellListMarkersFor(snap.RendererVersion),
		KeepIndent:           pdf.IndentFor(snap.RendererVersion),
		IncludeRecord: &pdf.LastPageInput{
			BusinessName: biz.Name,
			PackageName:  p.Name,
			PackageID:    p.ID,
			PDFHash:      p.PDFHash,
			Events:       events,
			SignedAt:     now,
			CompanySign:  compAsset,
			Signers:      companyRecordSigners(p, docAssets),
			Clients:      packageClientSummaries(p),
		},
	})
	if err != nil {
		return store.Package{}, fmt.Errorf("cannot seal package: %w", err)
	}

	digest := signing.Digest(signedPDF)
	sig, err := s.Signer.SignHash(ctx, digest)
	if err != nil {
		return store.Package{}, err
	}
	sealed := pdf.AttachSignatureMarker(signedPDF, sig)
	key := fmt.Sprintf("packages/%s/%s/signed-%s.pdf", p.BusinessID, p.ID, attempt)
	blobsToWrite = append(blobsToWrite, pendingBlob{key: key, bytes: sealed})

	// All-or-nothing: every PDF must be stored before the package is marked signed.
	for _, b := range blobsToWrite {
		if err := s.Store.PutBlob(ctx, store.Blob{Key: b.key, ContentType: "application/pdf", Bytes: b.bytes}); err != nil {
			return store.Package{}, err
		}
	}
	// Save the signed result only if the package was not declined (or signed)
	// while the PDFs were being built, so a decline is never overwritten and
	// concurrent seals cannot leave conflicting copies.
	alreadySigned := false
	p, err = s.updatePackage(ctx, p.BusinessID, p.ID, func(cur *store.Package) (bool, error) {
		alreadySigned = false
		if cur.Status == store.PkgDeclined {
			return false, fmt.Errorf("this agreement was declined")
		}
		if cur.Status == store.PkgSigned {
			alreadySigned = true
			return false, nil
		}
		cur.SignedPDFKey = key
		if splitDocs {
			cp := make([]store.DocumentPDF, len(updatedDocPDFs))
			copy(cp, updatedDocPDFs)
			cur.DocumentPDFs = cp
		}
		cur.Status = store.PkgSigned
		cur.UpdatedAt = now
		if cur.Fields == nil {
			cur.Fields = map[string]store.FieldValue{}
		}
		for _, d := range snap.Documents {
			for _, f := range d.Fields {
				if pdf.IndentFor(snap.RendererVersion) && f.Type == "date" && f.AutoFillSigningDate && isCompanyParty(f.Party) {
					if v, ok := p.Fields[f.ID]; ok {
						cur.Fields[f.ID] = v
					}
				}
			}
		}
		return true, nil
	})
	if err != nil {
		return store.Package{}, err
	}
	if alreadySigned {
		return p, nil
	}
	_, _ = s.Audit.Append(ctx, audit.Entry{
		PackageID: p.ID, BusinessID: p.BusinessID, Action: "sealed", State: p.Status,
		ActorType: "system", Name: "Signing.co.za", Detail: fmt.Sprintf("%x", digest[:]),
	})
	return p, nil
}

func (s *Service) RecordView(ctx context.Context, actor store.Member, p store.Package, action, ip, ua string) {
	_, _ = s.Audit.Append(ctx, audit.Entry{
		PackageID: p.ID, BusinessID: p.BusinessID, Action: action, State: p.Status,
		ActorType: "member", UserID: actor.UserID, Name: actor.Name, Title: actor.Title, Role: actor.Role,
		IP: ip, UserAgent: ua,
	})
}

func (s *Service) SoftDelete(ctx context.Context, actor store.Member, pkgID string) error {
	if actor.Role != store.RoleAdmin && actor.Role != store.RoleFiler {
		return fmt.Errorf("only an Admin or Filer can delete documents")
	}
	p, err := s.Store.GetPackage(ctx, actor.BusinessID, pkgID)
	if err != nil {
		return err
	}
	if store.PackageHasBeenSigned(p) {
		return fmt.Errorf("this package has been signed, so it is kept forever and cannot be moved to Trash")
	}
	now := time.Now().UTC()
	p.DeletedAt = &now
	p.DeletedBy = actor.UserID
	p.DeletedByName = actor.Name
	p.UpdatedAt = now
	if err := s.Store.PutPackage(ctx, p); err != nil {
		return err
	}
	_, _ = s.Audit.Append(ctx, audit.Entry{
		PackageID: p.ID, BusinessID: p.BusinessID, Action: "deleted", State: p.Status,
		ActorType: "member", UserID: actor.UserID, Name: actor.Name, Title: actor.Title, Role: actor.Role,
		Detail: p.Name,
	})
	return nil
}

func (s *Service) Restore(ctx context.Context, actor store.Member, pkgID string) error {
	if actor.Role != store.RoleAdmin {
		return fmt.Errorf("only an Admin can restore documents")
	}
	p, err := s.Store.GetPackage(ctx, actor.BusinessID, pkgID)
	if err != nil {
		return err
	}
	p.DeletedAt = nil
	p.DeletedBy = ""
	p.UpdatedAt = time.Now().UTC()
	if err := s.Store.PutPackage(ctx, p); err != nil {
		return err
	}
	_, _ = s.Audit.Append(ctx, audit.Entry{
		PackageID: p.ID, BusinessID: p.BusinessID, Action: "restored", State: p.Status,
		ActorType: "member", UserID: actor.UserID, Name: actor.Name, Title: actor.Title, Role: actor.Role,
	})
	return nil
}

func (s *Service) VisiblePackages(ctx context.Context, actor store.Member, includeTrash bool) ([]store.Package, error) {
	all, err := s.Store.ListPackages(ctx, actor.BusinessID)
	if err != nil {
		return nil, err
	}
	var tmpls []store.Template
	loadedTemplates := false
	var out []store.Package
	for _, p := range all {
		if store.PackageInTrash(p) && !includeTrash {
			continue
		}
		if store.PackageInTrash(p) && includeTrash && actor.Role != store.RoleAdmin && actor.Role != store.RoleFiler {
			continue
		}
		if p.DeletedAt != nil && store.PackageFullySigned(p) {
			p.DeletedAt = nil
		}
		check := p
		if includeTrash {
			check.DeletedAt = nil
		}
		if !loadedTemplates && business.PackageViewNeedsTemplates(actor, check) {
			var terr error
			tmpls, terr = s.Store.ListTemplates(ctx, actor.BusinessID)
			if terr != nil {
				return nil, terr
			}
			loadedTemplates = true
		}
		if business.CanViewPackage(actor, check, tmpls) || s.routedCompanySigner(ctx, actor, p) {
			out = append(out, p)
		}
	}
	return out, nil
}

// routedCompanySigner lets the business signer a package is routed to (by Title
// or by member id, as frozen when it was sent) see it in their list, even when
// their Specimen is switched off. Without this they could not find a package
// that is waiting for them, or learn why they cannot sign it yet.
func (s *Service) routedCompanySigner(ctx context.Context, actor store.Member, p store.Package) bool {
	if p.SnapshotKey == "" || p.Status == store.PkgDraft {
		return false
	}
	snap, err := s.LoadSnapshot(ctx, p)
	if err != nil {
		return false
	}
	for _, d := range snap.Documents {
		for _, title := range d.SigningTitles {
			if title == actor.Title {
				return true
			}
		}
		if d.CompanySignerID != "" && d.CompanySignerID == actor.UserID {
			return true
		}
	}
	return false
}

// RecordedCompanySpecimenImages returns the business Specimen images a signed
// package shows: the keys recorded when the business signed, or for older
// packages the history row that was active at the signing time.
func (s *Service) RecordedCompanySpecimenImages(ctx context.Context, p store.Package) (string, string, error) {
	if p.CompanySignedBy == "" {
		return "", "", nil
	}
	if p.CompanySpecimenSigKey != "" {
		return p.CompanySpecimenSigKey, p.CompanySpecimenIniKey, nil
	}
	events, err := s.Store.ListAudit(ctx, p.ID)
	if err != nil {
		return "", "", store.StorageFault(err)
	}
	sig, ini, err := s.legacySpecimenKeys(ctx, p, events)
	if err != nil {
		return "", "", store.StorageFault(err)
	}
	return sig, ini, nil
}
