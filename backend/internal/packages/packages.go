package packages

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/thoughtful-za/signing/internal/audit"
	"github.com/thoughtful-za/signing/internal/business"
	"github.com/thoughtful-za/signing/internal/crypto"
	"github.com/thoughtful-za/signing/internal/pdf"
	"github.com/thoughtful-za/signing/internal/signing"
	"github.com/thoughtful-za/signing/internal/store"
	"github.com/thoughtful-za/signing/internal/templates"
)

const AutoSignWarning = "Client input on this field disables Company Auto-Sign, so a [Title] Specimen will need to review and countersign after the client signs. Fill and lock it now to keep Auto-Sign."

type Service struct {
	Store    store.Store
	Audit    *audit.Logger
	Business *business.Service
	Signer   signing.HashSigner
	Origin   string
}

type DraftInput struct {
	Name        string
	TemplateIDs []string
	ClientName  string
	ClientEmail string
	ClientPhone string
	Fields      map[string]store.FieldValue
	ExpiryDays  int
	PIN         string
	RedirectURL string
	Message     string
}

type AutoSignResult struct {
	Enabled bool     `json:"enabled"`
	Warning string   `json:"warning,omitempty"`
	Open    []string `json:"open,omitempty"`
}

func EvaluateAutoSign(tmpls []store.Template, values map[string]store.FieldValue) AutoSignResult {
	want := false
	title := "assigned"
	for _, t := range tmpls {
		if t.AutoSign {
			want = true
		}
		if len(t.SigningTitles) > 0 {
			title = t.SigningTitles[0]
		}
	}
	if !want {
		return AutoSignResult{Enabled: false}
	}
	var open []string
	for _, t := range tmpls {
		for _, f := range t.Fields {
			if f.Type == store.FieldInitials || f.Type == store.FieldSignature {
				continue
			}
			if f.Party != "" && f.Party != "client" && f.Party != "Client" {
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
	return AutoSignResult{Enabled: true}
}

func (s *Service) Draft(ctx context.Context, actor store.Member, biz store.Business, in DraftInput) (store.Package, AutoSignResult, error) {
	if actor.Role != store.RoleAdmin && actor.Role != store.RoleManager && actor.Role != store.RoleFiler && actor.Role != store.RoleClerk {
		return store.Package{}, AutoSignResult{}, fmt.Errorf("you cannot create packages")
	}
	if len(in.TemplateIDs) == 0 {
		return store.Package{}, AutoSignResult{}, fmt.Errorf("pick at least one template")
	}
	var tmpls []store.Template
	minTmpl := 0
	for _, id := range in.TemplateIDs {
		t, err := s.Store.GetTemplate(ctx, actor.BusinessID, id)
		if err != nil {
			return store.Package{}, AutoSignResult{}, err
		}
		if !business.CanUseTemplate(actor, t) {
			return store.Package{}, AutoSignResult{}, fmt.Errorf("this template is not visible to your Title")
		}
		tmpls = append(tmpls, t)
		if minTmpl == 0 || (t.ExpiryDays > 0 && t.ExpiryDays < minTmpl) {
			minTmpl = t.ExpiryDays
		}
	}
	if in.Fields == nil {
		in.Fields = map[string]store.FieldValue{}
	}
	auto := EvaluateAutoSign(tmpls, in.Fields)
	expiry, err := templates.EffectiveExpiry(biz.DefaultExpiryDays, minTmpl, in.ExpiryDays)
	if err != nil {
		return store.Package{}, auto, err
	}
	id, err := crypto.RandomHex(10)
	if err != nil {
		return store.Package{}, auto, err
	}
	now := time.Now().UTC()
	p := store.Package{
		ID:             id,
		BusinessID:     actor.BusinessID,
		Name:           in.Name,
		TemplateIDs:    in.TemplateIDs,
		CreatedBy:      actor.UserID,
		CreatedByName:  actor.Name,
		CreatedByTitle: actor.Title,
		Status:         store.PkgDraft,
		ExpiryDays:     expiry,
		AutoSign:       auto.Enabled,
		AutoSignWarning: auto.Warning,
		Fields:         in.Fields,
		ClientName:     in.ClientName,
		ClientEmail:    in.ClientEmail,
		ClientPhone:    in.ClientPhone,
		RedirectURL:    in.RedirectURL,
		Message:        in.Message,
		CreatedAt:      now,
		UpdatedAt:      now,
	}
	if p.Name == "" {
		p.Name = tmpls[0].Name
	}
	if in.PIN != "" {
		p.PINProtected = true
		p.PINHash = crypto.SHA256Hex(in.PIN)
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

func (s *Service) Send(ctx context.Context, actor store.Member, biz store.Business, pkgID string) (store.Package, error) {
	p, err := s.Store.GetPackage(ctx, actor.BusinessID, pkgID)
	if err != nil {
		return store.Package{}, err
	}
	if p.CreatedBy != actor.UserID && actor.Role != store.RoleAdmin && actor.Role != store.RoleManager {
		return store.Package{}, fmt.Errorf("you cannot send this package")
	}
	var tmpls []store.Template
	var fields []store.Field
	body := strings.Builder{}
	for _, id := range p.TemplateIDs {
		t, err := s.Store.GetTemplate(ctx, actor.BusinessID, id)
		if err != nil {
			return store.Package{}, err
		}
		tmpls = append(tmpls, t)
		fields = append(fields, t.Fields...)
		body.WriteString(t.BodyHTML)
		body.WriteString("\n")
	}
	auto := EvaluateAutoSign(tmpls, p.Fields)
	p.AutoSign = auto.Enabled
	p.AutoSignWarning = auto.Warning
	pdfBytes, err := pdf.RenderA4(pdf.RenderInput{
		Title: p.Name, BodyHTML: body.String(), Fields: fields, Values: p.Fields, BrandName: biz.Name,
	})
	if err != nil {
		return store.Package{}, err
	}
	code, err := crypto.RandomBase62(12)
	if err != nil {
		return store.Package{}, err
	}
	key := fmt.Sprintf("packages/%s/%s/frozen.pdf", p.BusinessID, p.ID)
	if err := s.Store.PutBlob(ctx, store.Blob{Key: key, ContentType: "application/pdf", Bytes: pdfBytes}); err != nil {
		return store.Package{}, err
	}
	sum := signing.Digest(pdfBytes)
	p.PDFKey = key
	p.PDFHash = fmt.Sprintf("%x", sum[:])
	p.ShortCode = code
	p.Status = store.PkgSent
	p.ExpiresAt = time.Now().UTC().Add(time.Duration(p.ExpiryDays) * 24 * time.Hour)
	p.UpdatedAt = time.Now().UTC()
	if err := s.Store.PutPackage(ctx, p); err != nil {
		return store.Package{}, err
	}
	_, _ = s.Audit.Append(ctx, audit.Entry{
		PackageID: p.ID, BusinessID: p.BusinessID, Action: "sent", State: p.Status,
		ActorType: "member", UserID: actor.UserID, Name: actor.Name, Title: actor.Title, Role: actor.Role,
		Detail: "https://signing.co.za/s/" + code,
	})
	return p, nil
}

func (s *Service) PublicOpen(ctx context.Context, code, pin, ip, ua string) (store.Package, error) {
	p, err := s.Store.GetPackageByCode(ctx, code)
	if err != nil {
		return store.Package{}, fmt.Errorf("this signing link is not valid")
	}
	if p.DeletedAt != nil {
		return store.Package{}, fmt.Errorf("this document is no longer available")
	}
	if !p.ExpiresAt.IsZero() && time.Now().UTC().After(p.ExpiresAt) {
		return store.Package{}, fmt.Errorf("this signing link has expired")
	}
	if p.PINProtected || p.PINHash != "" {
		if p.PINHash == "" || pin == "" || !crypto.EqualHash(crypto.SHA256Hex(pin), p.PINHash) {
			return store.Package{}, fmt.Errorf("enter the PIN to open this document")
		}
	}
	_, _ = s.Audit.Append(ctx, audit.Entry{
		PackageID: p.ID, BusinessID: p.BusinessID, Action: "viewed", State: p.Status,
		ActorType: "client", Name: clientName(p), IP: ip, UserAgent: ua,
	})
	return p, nil
}

func clientName(p store.Package) string {
	if p.ClientName != "" {
		return p.ClientName
	}
	return "Client"
}

func (s *Service) Consent(ctx context.Context, code, ip, ua string) error {
	p, err := s.Store.GetPackageByCode(ctx, code)
	if err != nil {
		return err
	}
	p.Consented = true
	p.UpdatedAt = time.Now().UTC()
	if err := s.Store.PutPackage(ctx, p); err != nil {
		return err
	}
	_, _ = s.Audit.Append(ctx, audit.Entry{
		PackageID: p.ID, BusinessID: p.BusinessID, Action: "consented", State: p.Status,
		ActorType: "client", Name: clientName(p), IP: ip, UserAgent: ua,
	})
	return nil
}

func (s *Service) FillField(ctx context.Context, code, fieldID, value, ip, ua string) error {
	p, err := s.Store.GetPackageByCode(ctx, code)
	if err != nil {
		return err
	}
	if p.Fields == nil {
		p.Fields = map[string]store.FieldValue{}
	}
	if p.Fields[fieldID].Locked {
		return fmt.Errorf("this field is locked")
	}
	f, err := s.fieldDef(ctx, p, fieldID)
	if err != nil {
		return err
	}
	if f.MaxLength > 0 && len([]rune(value)) > f.MaxLength {
		return fmt.Errorf("this field is limited to %d characters", f.MaxLength)
	}
	p.Fields[fieldID] = store.FieldValue{Value: value, FilledBy: "client"}
	p.UpdatedAt = time.Now().UTC()
	if err := s.Store.PutPackage(ctx, p); err != nil {
		return err
	}
	_, _ = s.Audit.Append(ctx, audit.Entry{
		PackageID: p.ID, BusinessID: p.BusinessID, Action: "field_filled", State: p.Status,
		ActorType: "client", Name: clientName(p), IP: ip, UserAgent: ua, Detail: fieldID,
	})
	return nil
}

func (s *Service) fieldDef(ctx context.Context, p store.Package, fieldID string) (store.Field, error) {
	for _, tid := range p.TemplateIDs {
		t, err := s.Store.GetTemplate(ctx, p.BusinessID, tid)
		if err != nil {
			continue
		}
		for _, f := range t.Fields {
			if f.ID == fieldID {
				return f, nil
			}
		}
	}
	return store.Field{}, fmt.Errorf("unknown field")
}

func (s *Service) ApplyMark(ctx context.Context, code, fieldID, kind, method, imageKey, ip, ua string, bulk bool) error {
	p, err := s.Store.GetPackageByCode(ctx, code)
	if err != nil {
		return err
	}
	if kind != store.FieldInitials && kind != store.FieldSignature {
		return fmt.Errorf("initials and signature are separate actions")
	}
	f, err := s.fieldDef(ctx, p, fieldID)
	if err != nil {
		return err
	}
	if f.Type != kind {
		return fmt.Errorf("this box only accepts %s", f.Type)
	}
	if method != "draw" && method != "upload" && method != "typed" {
		return fmt.Errorf("draw, upload or choose a typed style")
	}
	p.Marks = append(p.Marks, store.AppliedMark{
		FieldID: fieldID, Kind: kind, Method: method, ImageKey: imageKey, AppliedAt: time.Now().UTC(), Bulk: bulk,
	})
	if p.Status == store.PkgSent {
		p.Status = store.PkgHalfSigned
	}
	p.UpdatedAt = time.Now().UTC()
	if err := s.Store.PutPackage(ctx, p); err != nil {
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
		ActorType: "client", Name: clientName(p), IP: ip, UserAgent: ua, Detail: fieldID,
	})
	return nil
}

func (s *Service) ApplyAll(ctx context.Context, code, kind, method, imageKey, ip, ua string) error {
	p, err := s.Store.GetPackageByCode(ctx, code)
	if err != nil {
		return err
	}
	applied := map[string]bool{}
	first := false
	for _, m := range p.Marks {
		applied[m.FieldID] = true
		if m.Kind == kind {
			first = true
		}
	}
	if !first {
		return fmt.Errorf("place the first %s before applying to the rest", kind)
	}
	for _, tid := range p.TemplateIDs {
		t, err := s.Store.GetTemplate(ctx, p.BusinessID, tid)
		if err != nil {
			return err
		}
		for _, f := range t.Fields {
			if f.Type != kind || applied[f.ID] {
				continue
			}
			if err := s.ApplyMark(ctx, code, f.ID, kind, method, imageKey, ip, ua, true); err != nil {
				return err
			}
		}
	}
	return nil
}

func (s *Service) CompleteClient(ctx context.Context, code, ip, ua string) (store.Package, error) {
	p, err := s.Store.GetPackageByCode(ctx, code)
	if err != nil {
		return store.Package{}, err
	}
	if !p.Consented {
		return store.Package{}, fmt.Errorf("confirm that you agree to sign electronically")
	}
	neededSig, neededInit := 0, 0
	for _, tid := range p.TemplateIDs {
		t, _ := s.Store.GetTemplate(ctx, p.BusinessID, tid)
		for _, f := range t.Fields {
			if f.Party == "company" || f.Party == "Company" {
				continue
			}
			if f.Type == store.FieldSignature {
				neededSig++
			}
			if f.Type == store.FieldInitials {
				neededInit++
			}
		}
		if t.RequireInitialsEveryPage {
			neededInit++
		}
	}
	gotSig, gotInit := 0, 0
	for _, m := range p.Marks {
		if m.Kind == store.FieldSignature {
			gotSig++
		}
		if m.Kind == store.FieldInitials {
			gotInit++
		}
	}
	if neededSig > 0 && gotSig < neededSig {
		return store.Package{}, fmt.Errorf("apply every signature")
	}
	if neededInit > 0 && gotInit < 1 {
		return store.Package{}, fmt.Errorf("apply your initials")
	}
	_, _ = s.Audit.Append(ctx, audit.Entry{
		PackageID: p.ID, BusinessID: p.BusinessID, Action: "client_completed", State: p.Status,
		ActorType: "client", Name: clientName(p), IP: ip, UserAgent: ua,
	})
	if p.AutoSign {
		return s.autoSignAndSeal(ctx, p)
	}
	needsCompany := false
	for _, tid := range p.TemplateIDs {
		t, _ := s.Store.GetTemplate(ctx, p.BusinessID, tid)
		if len(t.SigningTitles) > 0 || t.CompanySignerID != "" {
			needsCompany = true
		}
	}
	if needsCompany {
		p.Status = store.PkgPendingReview
		p.UpdatedAt = time.Now().UTC()
		_ = s.Store.PutPackage(ctx, p)
		_, _ = s.Audit.Append(ctx, audit.Entry{
			PackageID: p.ID, BusinessID: p.BusinessID, Action: "pending_review", State: p.Status,
			ActorType: "system", Name: "signing.co.za",
		})
		return p, nil
	}
	return s.seal(ctx, p)
}

func (s *Service) autoSignAndSeal(ctx context.Context, p store.Package) (store.Package, error) {
	members, _ := s.Store.ListMembers(ctx, p.BusinessID)
	var signer *store.Member
	var titles []string
	for _, tid := range p.TemplateIDs {
		t, _ := s.Store.GetTemplate(ctx, p.BusinessID, tid)
		titles = append(titles, t.SigningTitles...)
	}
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
	}
	if signer == nil {
		p.Status = store.PkgPendingReview
		_ = s.Store.PutPackage(ctx, p)
		return p, nil
	}
	spec, err := s.Store.GetSpecimen(ctx, p.BusinessID, signer.UserID)
	if err != nil || spec.ActiveVersion == 0 {
		p.Status = store.PkgPendingReview
		_ = s.Store.PutPackage(ctx, p)
		return p, nil
	}
	p.CompanySignedBy = signer.UserID
	p.CompanySpecimenVer = spec.ActiveVersion
	_, _ = s.Audit.Append(ctx, audit.Entry{
		PackageID: p.ID, BusinessID: p.BusinessID, Action: "auto_signed", State: p.Status,
		ActorType: "member", UserID: signer.UserID, Name: signer.Name, Title: signer.Title, Role: signer.Role,
		Detail: fmt.Sprintf("specimen v%d", spec.ActiveVersion),
	})
	return s.seal(ctx, p)
}

func (s *Service) Countersign(ctx context.Context, actor store.Member, u store.User, pkgID string) (store.Package, error) {
	p, err := s.Store.GetPackage(ctx, actor.BusinessID, pkgID)
	if err != nil {
		return store.Package{}, err
	}
	if !actor.SpecimenEnabled || !u.TOTPEnabled {
		return store.Package{}, fmt.Errorf("an enabled Specimen and 2FA are required to countersign")
	}
	if p.Status != store.PkgPendingReview && p.Status != store.PkgHalfSigned {
		return store.Package{}, fmt.Errorf("this package is not waiting for a company signature")
	}
	ok := false
	for _, tid := range p.TemplateIDs {
		t, _ := s.Store.GetTemplate(ctx, p.BusinessID, tid)
		for _, title := range t.SigningTitles {
			if title == actor.Title {
				ok = true
			}
		}
		if t.CompanySignerID == actor.UserID {
			ok = true
		}
	}
	if !ok {
		return store.Package{}, fmt.Errorf("this package is not routed to your Title")
	}
	spec, err := s.Store.GetSpecimen(ctx, actor.BusinessID, actor.UserID)
	if err != nil || spec.ActiveVersion == 0 {
		return store.Package{}, fmt.Errorf("register your Specimen signature first")
	}
	p.CompanySignedBy = actor.UserID
	p.CompanySpecimenVer = spec.ActiveVersion
	_, _ = s.Audit.Append(ctx, audit.Entry{
		PackageID: p.ID, BusinessID: p.BusinessID, Action: "countersigned", State: p.Status,
		ActorType: "member", UserID: actor.UserID, Name: actor.Name, Title: actor.Title, Role: actor.Role,
		Detail: fmt.Sprintf("specimen v%d", spec.ActiveVersion),
	})
	return s.seal(ctx, p)
}

func (s *Service) Decline(ctx context.Context, actor store.Member, pkgID, reason string) error {
	p, err := s.Store.GetPackage(ctx, actor.BusinessID, pkgID)
	if err != nil {
		return err
	}
	p.Status = store.PkgDeclined
	p.DeclineReason = reason
	p.UpdatedAt = time.Now().UTC()
	if err := s.Store.PutPackage(ctx, p); err != nil {
		return err
	}
	_, _ = s.Audit.Append(ctx, audit.Entry{
		PackageID: p.ID, BusinessID: p.BusinessID, Action: "declined", State: p.Status,
		ActorType: "member", UserID: actor.UserID, Name: actor.Name, Title: actor.Title, Role: actor.Role, Detail: reason,
	})
	return nil
}

func (s *Service) seal(ctx context.Context, p store.Package) (store.Package, error) {
	src, err := s.Store.GetBlob(ctx, p.PDFKey)
	if err != nil {
		return store.Package{}, err
	}
	events, _ := s.Store.ListAudit(ctx, p.ID)
	biz, _ := s.Store.GetBusiness(ctx, p.BusinessID)
	last, err := pdf.AppendLastPage(src.Bytes, pdf.LastPageInput{
		BusinessName: biz.Name, PackageName: p.Name, PackageID: p.ID, PDFHash: p.PDFHash,
		PageCount: 1, Events: events, SignedAt: time.Now().UTC(),
	})
	if err != nil {
		return store.Package{}, err
	}
	digest := signing.Digest(last)
	sig, err := s.Signer.SignHash(ctx, digest)
	if err != nil {
		return store.Package{}, err
	}
	sealed := pdf.AttachSignatureMarker(last, sig)
	key := fmt.Sprintf("packages/%s/%s/signed.pdf", p.BusinessID, p.ID)
	if err := s.Store.PutBlob(ctx, store.Blob{Key: key, ContentType: "application/pdf", Bytes: sealed}); err != nil {
		return store.Package{}, err
	}
	p.SignedPDFKey = key
	p.Status = store.PkgSigned
	p.UpdatedAt = time.Now().UTC()
	if err := s.Store.PutPackage(ctx, p); err != nil {
		return store.Package{}, err
	}
	_, _ = s.Audit.Append(ctx, audit.Entry{
		PackageID: p.ID, BusinessID: p.BusinessID, Action: "sealed", State: p.Status,
		ActorType: "system", Name: "signing.co.za", Detail: fmt.Sprintf("%x", digest[:]),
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
	tmpls, err := s.Store.ListTemplates(ctx, actor.BusinessID)
	if err != nil {
		return nil, err
	}
	var out []store.Package
	for _, p := range all {
		if p.DeletedAt != nil && !includeTrash {
			continue
		}
		if p.DeletedAt != nil && includeTrash && actor.Role != store.RoleAdmin && actor.Role != store.RoleFiler {
			continue
		}
		check := p
		if includeTrash {
			check.DeletedAt = nil
		}
		if business.CanViewPackage(actor, check, tmpls) {
			out = append(out, p)
		}
	}
	return out, nil
}
