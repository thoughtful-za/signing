package templates

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/thoughtful-za/signing/internal/business"
	"github.com/thoughtful-za/signing/internal/crypto"
	"github.com/thoughtful-za/signing/internal/limits"
	"github.com/thoughtful-za/signing/internal/pdf"
	"github.com/thoughtful-za/signing/internal/store"
	"github.com/thoughtful-za/signing/internal/validate"
)

var allowedTypes = map[string]struct{}{
	"multiline": {}, "short": {}, "fullname": {}, "location": {}, "date": {},
	"idpassport": {}, "phone": {}, "email": {}, "number": {}, "dropdown": {},
	"radio": {}, "checkbox": {}, "initials": {}, "signature": {},
	"signername": {}, "signertitle": {},
}

func isMarkFieldType(t string) bool {
	return t == "signature" || t == "initials"
}

func isSignerIdentityType(t string) bool {
	return t == store.FieldSignerName || t == store.FieldSignerTitle
}

func templateNeedsCompany(t store.Template) bool {
	if len(t.SigningTitles) > 0 || strings.TrimSpace(t.CompanySignerID) != "" {
		return true
	}
	for _, f := range t.Fields {
		if store.IsCompanyParty(f.Party) && (f.Type == store.FieldSignature || f.Type == store.FieldInitials) {
			return true
		}
	}
	return false
}

type Service struct {
	Store    store.Store
	Business *business.Service
}

func (s *Service) Save(ctx context.Context, actor store.Member, biz store.Business, t store.Template) (store.Template, error) {
	if actor.Role != store.RoleAdmin && actor.Role != store.RoleManager {
		return store.Template{}, fmt.Errorf("only a Manager or Admin can edit templates")
	}
	if pauses, err := s.Store.ListSecurityPauses(ctx, actor.BusinessID); err == nil {
		for _, p := range pauses {
			if p.Kind == store.SecurityPauseMember && p.TargetID == actor.UserID {
				return store.Template{}, fmt.Errorf("Security has paused editing for you until an Admin or Manager clears the alert")
			}
			if t.ID != "" && p.Kind == store.SecurityPauseTemplate && p.TargetID == t.ID {
				return store.Template{}, fmt.Errorf("Security has paused editing on this template until an Admin or Manager clears the alert")
			}
		}
	}
	if t.Name == "" {
		return store.Template{}, fmt.Errorf("template name is required")
	}
	if t.Kind == "" {
		t.Kind = "html"
	}
	if strings.EqualFold(t.Kind, "pdf") || strings.TrimSpace(t.PDFKey) != "" {
		return store.Template{}, fmt.Errorf("uploaded PDF templates cannot be sent yet; create an HTML template instead")
	}
	t.HeaderHTML, t.BodyHTML, t.FooterHTML, t.Fields = pdf.ApplyFieldPlacement(t.HeaderHTML, t.BodyHTML, t.FooterHTML, t.Fields)
	if err := pdf.ValidateTemplateHTML(t.Name, t.HeaderHTML, t.BodyHTML, t.FooterHTML); err != nil {
		return store.Template{}, err
	}
	for i, title := range t.ViewableByTitles {
		n, err := validate.Title(title)
		if err != nil {
			return store.Template{}, err
		}
		t.ViewableByTitles[i] = n
	}
	for i, title := range t.SigningTitles {
		n, err := validate.Title(title)
		if err != nil {
			return store.Template{}, err
		}
		t.SigningTitles[i] = n
	}
	if t.ClientCount == 0 {
		t.ClientCount = 1
	}
	if t.ClientCount < 1 || t.ClientCount > store.MaxClientCount {
		return store.Template{}, fmt.Errorf("number of clients must be between 1 and %d", store.MaxClientCount)
	}
	if len(t.ClientRoles) > t.ClientCount {
		t.ClientRoles = t.ClientRoles[:t.ClientCount]
	}
	hasAnyRole := false
	for i := range t.ClientRoles {
		r := strings.TrimSpace(t.ClientRoles[i])
		if len([]rune(r)) > 60 {
			return store.Template{}, fmt.Errorf("client role name is limited to 60 characters")
		}
		t.ClientRoles[i] = r
		if r != "" {
			hasAnyRole = true
		}
	}
	if !hasAnyRole {
		t.ClientRoles = nil
	}
	var orphaned []string
	for i := range t.Fields {
		f := &t.Fields[i]
		if _, ok := allowedTypes[f.Type]; !ok {
			return store.Template{}, fmt.Errorf("unknown field type %s", f.Type)
		}
		normParty, err := store.NormalizeParty(f.Party)
		if err != nil {
			return store.Template{}, err
		}
		f.Party = normParty
		if idx := store.PartyClientIndex(f.Party); idx > t.ClientCount {
			lbl := strings.TrimSpace(f.Label)
			if lbl == "" {
				lbl = f.ID
			}
			orphaned = append(orphaned, fmt.Sprintf("%s (Client %d)", lbl, idx))
		}
		if f.MaxLength < 0 {
			return store.Template{}, fmt.Errorf("max length cannot be negative")
		}
		f.PhoneFormat = strings.ToLower(strings.TrimSpace(f.PhoneFormat))
		if f.PhoneFormat != "" {
			if f.Type != "phone" {
				f.PhoneFormat = ""
			} else if f.PhoneFormat != "international" && f.PhoneFormat != "local" {
				return store.Template{}, fmt.Errorf("phone format must be international or local")
			}
		}
		if f.Type != store.FieldSignature && f.Type != store.FieldInitials {
			f.Placed = false
			f.PlaceDx = 0
			f.PlaceDy = 0
		}
		if f.Type == store.FieldSignerName || f.Type == store.FieldSignerTitle {
			f.Party = "company"
			f.Required = false
			f.SafeForAutoSign = true
		}
	}
	if len(orphaned) > 0 {
		return store.Template{}, fmt.Errorf("cannot lower clients to %d while these blocks still belong to removed clients: %s; reassign or delete them first", t.ClientCount, strings.Join(orphaned, ", "))
	}
	// 0 means this template uses the business setting when a signing link is made.
	if t.ExpiryDays < 0 || t.ExpiryDays > 90 {
		return store.Template{}, fmt.Errorf("signing links expire after must be between 1 and 90 days")
	}
	now := time.Now().UTC()
	creating := t.ID == ""
	wasArchived := false
	saveAsDraft := t.SaveAsDraft
	t.SaveAsDraft = false
	if creating {
		id, err := crypto.RandomHex(8)
		if err != nil {
			return store.Template{}, err
		}
		t.ID = id
		t.CreatedAt = now
		t.CreatedBy = actor.UserID
		t.CurrentVersion = 1
		t.CurrentVersionMajor = 1
		t.CurrentVersionMinor = 0
		t.CurrentVersionLabel = "v1.0"
		if saveAsDraft {
			t.PublishState = "draft"
		} else {
			t.PublishState = "published"
		}
	} else {
		existing, err := s.Store.GetTemplate(ctx, actor.BusinessID, t.ID)
		if err != nil {
			return store.Template{}, err
		}
		wasArchived = existing.Archived
		t.CreatedAt = existing.CreatedAt
		t.CreatedBy = existing.CreatedBy
		serial, maj, min, lbl := EffectiveVersionInfo(existing)
		t.CurrentVersion = serial
		t.CurrentVersionMajor = maj
		t.CurrentVersionMinor = min
		t.CurrentVersionLabel = lbl
		t.PublishedVersion = existing.PublishedVersion
		t.PublishedVersionLabel = existing.PublishedVersionLabel
		if t.PublicID == "" {
			t.PublicID = existing.PublicID
		}
		if existing.IsPublished() {
			// Restoring an archived published template is not a content edit.
			// Keep the stored wording and settings, and only clear Archived.
			if existing.Archived && !t.Archived {
				return s.unarchiveStored(ctx, actor, biz, existing)
			}
			return store.Template{}, fmt.Errorf("%s", store.PublishedEditError)
		}
		if len(t.Pictures) == 0 {
			t.Pictures = existing.Pictures
		}
		oldTypes := map[string]string{}
		for _, f := range existing.Fields {
			oldTypes[f.ID] = f.Type
		}
		for _, f := range t.Fields {
			old, ok := oldTypes[f.ID]
			if !ok {
				continue
			}
			if old != f.Type && (isMarkFieldType(old) || isMarkFieldType(f.Type) || isSignerIdentityType(old) || isSignerIdentityType(f.Type)) {
				return store.Template{}, fmt.Errorf("a signature, initials, or Business signer block cannot be changed into another type, and a text block cannot be changed into one of those blocks")
			}
		}
	}
	if err := pdf.ValidateTemplateHTML(t.Name, t.HeaderHTML, t.BodyHTML, t.FooterHTML); err != nil {
		return store.Template{}, err
	}
	t.BusinessID = actor.BusinessID
	t.UpdatedAt = now
	if t.InitialsCorner == "" {
		t.InitialsCorner = "bottom-right"
	}
	t.CompanySignerID = strings.TrimSpace(t.CompanySignerID)
	if t.CompanySignerID != "" {
		if _, err := s.Store.GetMember(ctx, actor.BusinessID, t.CompanySignerID); err != nil {
			return store.Template{}, fmt.Errorf("the chosen business signer is not a member of this business")
		}
	}
	lim := limits.ForBusiness(biz)
	if t.ID == "" {
		return store.Template{}, fmt.Errorf("template id is required")
	}
	if err := claimTemplatePictures(ctx, s.Store, &t, lim.MaxPictures); err != nil {
		return store.Template{}, err
	}
	if !creating {
		t.PublishState = "draft"
	}
	pics := LoadTemplatePictures(ctx, s.Store, t)
	if err := checkTemplatePages(t, pics, lim.MaxPages); err != nil {
		return store.Template{}, err
	}
	if !t.Archived && (creating || wasArchived) {
		if err := limits.CheckActiveTemplates(ctx, s.Store, biz); err != nil {
			return store.Template{}, err
		}
	}
	if t.Handle != "" {
		normH, err := s.validateTemplateHandle(ctx, actor.BusinessID, t.ID, t.Handle, t.Name)
		if err != nil {
			return store.Template{}, err
		}
		t.Handle = normH
		if err := store.ReserveTemplateHandle(ctx, s.Store, actor.BusinessID, t.ID, normH); err != nil {
			return store.Template{}, err
		}
	}
	if !creating {
		previous, err := s.Store.GetTemplate(ctx, actor.BusinessID, t.ID)
		if err != nil {
			return store.Template{}, err
		}
		if previous.Handle != "" && previous.Handle != t.Handle {
			if cs, ok := s.Store.(store.TemplateClaimStore); ok {
				if err := cs.ClaimTemplateHandle(ctx, store.TemplateHandleClaim{BusinessID: actor.BusinessID, Handle: previous.Handle, TemplateID: t.ID, UpdatedAt: now}); err != nil {
					return store.Template{}, err
				}
			}
		}
	}
	if t.PublicProfile && (strings.TrimSpace(biz.Handle) == "" || strings.TrimSpace(t.Handle) == "") {
		t.PublicProfile = false
	}
	if err := EnsurePublicID(ctx, s.Store, &t); err != nil {
		return store.Template{}, err
	}
	if err := s.Store.PutTemplate(ctx, t); err != nil {
		return store.Template{}, err
	}
	if creating {
		_, _ = s.EnsureBaselineVersion(ctx, t)
		s.appendAudit(ctx, t.BusinessID, t.ID, "version.created", actor.UserID, s.userName(ctx, actor.UserID), t.CurrentVersion, t.CurrentVersionLabel, "", map[string]any{"changeKind": "initial"})
	}
	_ = s.Business.RefreshTitleAlerts(ctx, actor.BusinessID)
	return t, nil
}

func (s *Service) Unarchive(ctx context.Context, actor store.Member, biz store.Business, id string) (store.Template, error) {
	t, err := s.Store.GetTemplate(ctx, actor.BusinessID, id)
	if err != nil {
		return store.Template{}, err
	}
	return s.unarchiveStored(ctx, actor, biz, t)
}

func (s *Service) unarchiveStored(ctx context.Context, actor store.Member, biz store.Business, t store.Template) (store.Template, error) {
	if actor.Role != store.RoleAdmin && actor.Role != store.RoleManager {
		return store.Template{}, fmt.Errorf("only a Manager or Admin can edit templates")
	}
	if pauses, err := s.Store.ListSecurityPauses(ctx, actor.BusinessID); err == nil {
		for _, p := range pauses {
			if p.Kind == store.SecurityPauseMember && p.TargetID == actor.UserID {
				return store.Template{}, fmt.Errorf("Security has paused editing for you until an Admin or Manager clears the alert")
			}
			if p.Kind == store.SecurityPauseTemplate && p.TargetID == t.ID {
				return store.Template{}, fmt.Errorf("Security has paused editing on this template until an Admin or Manager clears the alert")
			}
		}
	}
	if !t.Archived {
		return t, nil
	}
	if err := limits.CheckActiveTemplates(ctx, s.Store, biz); err != nil {
		return store.Template{}, err
	}
	t.Archived = false
	t.UpdatedAt = time.Now().UTC()
	if err := s.Store.PutTemplate(ctx, t); err != nil {
		return store.Template{}, err
	}
	_ = s.Business.RefreshTitleAlerts(ctx, actor.BusinessID)
	return t, nil
}

func (s *Service) Archive(ctx context.Context, actor store.Member, id string) error {
	if actor.Role != store.RoleAdmin && actor.Role != store.RoleManager {
		return fmt.Errorf("only a Manager or Admin can archive templates")
	}
	t, err := s.Store.GetTemplate(ctx, actor.BusinessID, id)
	if err != nil {
		return err
	}
	if pauses, perr := s.Store.ListSecurityPauses(ctx, actor.BusinessID); perr == nil {
		for _, pz := range pauses {
			if pz.Kind == store.SecurityPauseMember && pz.TargetID == actor.UserID {
				return fmt.Errorf("Security has paused editing for you until an Admin or Manager clears the alert")
			}
			if pz.Kind == store.SecurityPauseTemplate && pz.TargetID == t.ID {
				return fmt.Errorf("Security has paused editing on this template until an Admin or Manager clears the alert")
			}
		}
	}
	t.Archived = true
	t.UpdatedAt = time.Now().UTC()
	return s.Store.PutTemplate(ctx, t)
}

func (s *Service) Preview(ctx context.Context, t store.Template) ([]byte, error) {
	return pdf.RenderA4(pdf.RenderInput{
		Title:                     t.Name,
		HeaderHTML:                t.HeaderHTML,
		BodyHTML:                  t.BodyHTML,
		FooterHTML:                t.FooterHTML,
		Fields:                    t.Fields,
		RequireInitialsEveryPage:  t.RequireInitialsEveryPage,
		InitialsCorner:            t.InitialsCorner,
		ExcludeFinalSignaturePage: t.ExcludeFinalSignaturePage,
		Pictures:                  LoadTemplatePictures(ctx, s.Store, t),
	})
}

// EffectiveExpiry picks the signing-link lifetime for a new link.
// A package value wins, then a template value, then the business setting, then 30.
// 0 means that level did not choose a number. The result is capped at 90 days.
func EffectiveExpiry(bizDays, tmplDays, pkgDays int) (int, error) {
	if pkgDays < 0 || tmplDays < 0 || bizDays < 0 {
		return 0, fmt.Errorf("signing links expire after must be between 1 and 90 days")
	}
	if pkgDays > 90 || tmplDays > 90 {
		return 0, fmt.Errorf("signing links expire after must be between 1 and 90 days")
	}
	days := 30
	if bizDays > 0 {
		days = bizDays
	}
	if tmplDays > 0 {
		days = tmplDays
	}
	if pkgDays > 0 {
		days = pkgDays
	}
	if days > 90 {
		days = 90
	}
	if days < 1 {
		days = 30
	}
	return days, nil
}

// TemplateExpiryDays returns the template override for a package.
// 0 means every template uses the business setting.
// When several templates set their own number, the shortest one is used.
func TemplateExpiryDays(days []int) int {
	min := 0
	for _, d := range days {
		if d > 0 && (min == 0 || d < min) {
			min = d
		}
	}
	return min
}
