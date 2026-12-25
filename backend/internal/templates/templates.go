package templates

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/thoughtful-za/signing/internal/business"
	"github.com/thoughtful-za/signing/internal/crypto"
	"github.com/thoughtful-za/signing/internal/pdf"
	"github.com/thoughtful-za/signing/internal/store"
	"github.com/thoughtful-za/signing/internal/validate"
)

var allowedTypes = map[string]struct{}{
	"multiline": {}, "short": {}, "fullname": {}, "location": {}, "date": {},
	"idpassport": {}, "phone": {}, "email": {}, "number": {}, "dropdown": {},
	"radio": {}, "checkbox": {}, "initials": {}, "signature": {},
}

type Service struct {
	Store    store.Store
	Business *business.Service
}

func (s *Service) Save(ctx context.Context, actor store.Member, biz store.Business, t store.Template) (store.Template, error) {
	if actor.Role != store.RoleAdmin && actor.Role != store.RoleManager {
		return store.Template{}, fmt.Errorf("only a Manager or Admin can edit templates")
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
	for _, f := range t.Fields {
		if _, ok := allowedTypes[f.Type]; !ok {
			return store.Template{}, fmt.Errorf("unknown field type %s", f.Type)
		}
		if f.Type != "initials" && f.Type != "signature" && f.Party == "" {
			f.Party = "client"
		}
		if f.MaxLength < 0 {
			return store.Template{}, fmt.Errorf("max length cannot be negative")
		}
	}
	if t.ExpiryDays == 0 {
		t.ExpiryDays = biz.DefaultExpiryDays
	}
	if t.ExpiryDays > biz.DefaultExpiryDays {
		return store.Template{}, fmt.Errorf("a template can only shorten the business signing-link expiry")
	}
	if t.ExpiryDays < 1 || t.ExpiryDays > 90 {
		return store.Template{}, fmt.Errorf("expiry must be between 1 and 90 days")
	}
	now := time.Now().UTC()
	if t.ID == "" {
		id, err := crypto.RandomHex(8)
		if err != nil {
			return store.Template{}, err
		}
		t.ID = id
		t.CreatedAt = now
		t.CreatedBy = actor.UserID
	} else {
		existing, err := s.Store.GetTemplate(ctx, actor.BusinessID, t.ID)
		if err != nil {
			return store.Template{}, err
		}
		t.CreatedAt = existing.CreatedAt
		t.CreatedBy = existing.CreatedBy
	}
	t.BusinessID = actor.BusinessID
	t.UpdatedAt = now
	if t.InitialsCorner == "" {
		t.InitialsCorner = "bottom-right"
	}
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
	})
}

func EffectiveExpiry(bizDays, tmplDays, pkgDays int) (int, error) {
	if bizDays <= 0 {
		bizDays = 30
	}
	if bizDays > 90 {
		return 0, fmt.Errorf("business expiry cannot exceed 90 days")
	}
	cap := bizDays
	if tmplDays > 0 {
		if tmplDays > cap {
			return 0, fmt.Errorf("a template can only shorten the business signing-link expiry")
		}
		cap = tmplDays
	}
	if pkgDays > 0 {
		if pkgDays > cap {
			return 0, fmt.Errorf("a package can only shorten the expiry set above it")
		}
		cap = pkgDays
	}
	return cap, nil
}
