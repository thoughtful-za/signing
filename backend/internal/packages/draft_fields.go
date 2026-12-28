package packages

import (
	"context"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/thoughtful-za/signing/internal/store"
	"github.com/thoughtful-za/signing/internal/templates"
)

// DraftFieldInput is one staff fill or lock on a draft package.
type DraftFieldInput struct {
	Value  string `json:"value"`
	Locked *bool  `json:"locked,omitempty"`
}

// UpdateDraftFields lets staff fill and lock boxes on a draft package.
// Clients cannot call this. Once the package is sent, it is refused.
func (s *Service) UpdateDraftFields(ctx context.Context, actor store.Member, pkgID string, in map[string]DraftFieldInput) (store.Package, AutoSignResult, error) {
	p, err := s.Store.GetPackage(ctx, actor.BusinessID, pkgID)
	if err != nil {
		return store.Package{}, AutoSignResult{}, err
	}
	if !canManagePackage(actor, p) {
		return store.Package{}, AutoSignResult{}, fmt.Errorf("you cannot edit this package")
	}
	if p.DeletedAt != nil {
		return store.Package{}, AutoSignResult{}, fmt.Errorf("this package is in the Trash; restore it before editing")
	}
	if p.Status != store.PkgDraft {
		return store.Package{}, AutoSignResult{}, fmt.Errorf("blocks can only be filled in while a package is a draft")
	}
	var tmpls []store.Template
	fieldsByID := map[string]store.Field{}
	for _, tid := range p.TemplateIDs {
		t, err := s.Store.GetTemplate(ctx, actor.BusinessID, tid)
		if err != nil {
			return store.Package{}, AutoSignResult{}, err
		}
		t, err = templates.TemplateForPackage(t)
		if err != nil {
			return store.Package{}, AutoSignResult{}, err
		}
		tmpls = append(tmpls, t)
		for _, f := range t.Fields {
			fieldsByID[f.ID] = f
		}
	}
	if p.Fields == nil {
		p.Fields = map[string]store.FieldValue{}
	}
	for id, next := range in {
		f, ok := fieldsByID[id]
		if !ok {
			return store.Package{}, AutoSignResult{}, fmt.Errorf("unknown block %s", id)
		}
		if f.Type == store.FieldSignature || f.Type == store.FieldInitials {
			return store.Package{}, AutoSignResult{}, fmt.Errorf("signature and initials blocks cannot be filled in here")
		}
		if isSignerIdentityField(f) {
			return store.Package{}, AutoSignResult{}, fmt.Errorf("the Business signer name and title are filled in automatically")
		}
		val := next.Value
		if f.MaxLength > 0 && utf8.RuneCountInString(val) > f.MaxLength {
			return store.Package{}, AutoSignResult{}, fmt.Errorf("%s is limited to %d characters", fieldLabelOrID(f), f.MaxLength)
		}
		locked := p.Fields[id].Locked
		if next.Locked != nil {
			locked = *next.Locked
		} else if store.IsClientParty(f.Party) && !f.SafeForAutoSign && strings.TrimSpace(val) != "" {
			locked = true
		}
		if locked && f.Required && strings.TrimSpace(val) == "" && !(f.Type == "date" && f.AutoFillSigningDate) {
			return store.Package{}, AutoSignResult{}, fmt.Errorf("cannot lock %s while it is empty, because the client could then never finish", fieldLabelOrID(f))
		}
		p.Fields[id] = store.FieldValue{Value: val, Locked: locked, FilledBy: "team"}
	}
	applyPhoneFormats(tmpls, p.Fields)
	auto := EvaluateAutoSign(tmpls, p.Fields)
	p.AutoSign = auto.Enabled
	p.AutoSignWarning = auto.Warning
	p.UpdatedAt = time.Now().UTC()
	if err := s.Store.PutPackage(ctx, p); err != nil {
		return store.Package{}, AutoSignResult{}, err
	}
	return p, auto, nil
}

func fieldLabelOrID(f store.Field) string {
	if strings.TrimSpace(f.Label) != "" {
		return f.Label
	}
	return f.ID
}

func filledByClient(filledBy string) bool {
	s := strings.ToLower(strings.TrimSpace(filledBy))
	return s == "client" || strings.HasPrefix(s, "client:")
}
