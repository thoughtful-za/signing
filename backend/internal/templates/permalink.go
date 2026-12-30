package templates

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/thoughtful-za/signing/internal/crypto"
	"github.com/thoughtful-za/signing/internal/store"
	"github.com/thoughtful-za/signing/internal/validate"
)

const (
	publicIDLen      = 16
	publicIDAlphabet = "abcdefghijklmnopqrstuvwxyz0123456789"
)

func newPublicID() (string, error) {
	out := make([]byte, 0, publicIDLen)
	for len(out) < publicIDLen {
		b, err := crypto.RandomBytes(publicIDLen)
		if err != nil {
			return "", err
		}
		for _, c := range b {
			if c >= 252 {
				continue
			}
			out = append(out, publicIDAlphabet[int(c)%len(publicIDAlphabet)])
			if len(out) == publicIDLen {
				break
			}
		}
	}
	return string(out), nil
}

// EnsurePublicID assigns and registers an unguessable /doc/<publicId> token on
// a template if it does not have one yet.
func EnsurePublicID(ctx context.Context, st store.Store, t *store.Template) error {
	if strings.TrimSpace(t.PublicID) != "" {
		return nil
	}
	hs, ok := st.(store.HandleStore)
	if !ok {
		return nil
	}
	for attempt := 0; attempt < 5; attempt++ {
		id, err := newPublicID()
		if err != nil {
			return err
		}
		rec := store.TemplatePublicIDRecord{
			PublicID:   id,
			BusinessID: t.BusinessID,
			TemplateID: t.ID,
			CreatedAt:  time.Now().UTC(),
		}
		ok, err := hs.PutTemplatePublicIDIfAbsent(ctx, rec)
		if err != nil {
			return err
		}
		if ok {
			t.PublicID = id
			return nil
		}
	}
	return errors.New("could not allocate a public template id")
}

func (s *Service) validateTemplateHandle(ctx context.Context, businessID, templateID, raw string, names ...string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", nil
	}
	name := ""
	if len(names) > 0 {
		name = names[0]
	}
	h, err := validate.TemplateHandleFor(trimmed, name, businessID, templateID)
	if err != nil {
		return "", err
	}
	list, err := s.Store.ListTemplates(ctx, businessID)
	if err != nil {
		return "", err
	}
	for _, other := range list {
		if other.ID == templateID {
			continue
		}
		if strings.EqualFold(other.Handle, h) {
			return "", store.ErrTemplateHandleTaken
		}
	}
	if cs, ok := s.Store.(store.TemplateClaimStore); ok {
		c, err := cs.GetTemplateHandleClaim(ctx, businessID, h)
		if err == nil && c.TemplateID != templateID {
			return "", store.ErrTemplateHandleTaken
		}
		if err != nil && !errors.Is(err, store.ErrNotFound) {
			return "", err
		}
	}
	return h, nil
}

// UpdatePermalink sets or clears a template's permalink handle and its
// "List on public profile" flag. Works on both draft and published templates
// without changing the agreement wording.
func (s *Service) UpdatePermalink(ctx context.Context, actor store.Member, biz store.Business, id string, handle *string, publicProfile *bool) (store.Template, error) {
	if actor.Role != store.RoleAdmin && actor.Role != store.RoleManager {
		return store.Template{}, fmt.Errorf("only a Manager or Admin can change template links")
	}
	t, err := s.Store.GetTemplate(ctx, actor.BusinessID, id)
	if err != nil {
		return store.Template{}, err
	}
	if err := EnsurePublicID(ctx, s.Store, &t); err != nil {
		return store.Template{}, err
	}

	prevHandle := strings.TrimSpace(t.Handle)
	if handle != nil {
		norm, err := s.validateTemplateHandle(ctx, actor.BusinessID, t.ID, *handle, t.Name)
		if err != nil {
			return store.Template{}, err
		}
		t.Handle = norm
		if norm == "" {
			// Removing the permalink automatically unlists the template.
			t.PublicProfile = false
		} else if prevHandle == "" && publicProfile == nil && strings.TrimSpace(biz.Handle) != "" {
			// Setting a permalink for the first time turns listing ON by default.
			t.PublicProfile = true
		}
	}
	if publicProfile != nil {
		if *publicProfile {
			if strings.TrimSpace(biz.Handle) == "" {
				return store.Template{}, fmt.Errorf("claim a business handle in Business settings before listing templates")
			}
			if strings.TrimSpace(t.Handle) == "" {
				return store.Template{}, fmt.Errorf("set a template handle before listing it on your public profile")
			}
			t.PublicProfile = true
		} else {
			t.PublicProfile = false
		}
	}
	if prevHandle != "" && prevHandle != t.Handle {
		if cs, ok := s.Store.(store.TemplateClaimStore); ok {
			if err := cs.ClaimTemplateHandle(ctx, store.TemplateHandleClaim{BusinessID: actor.BusinessID, Handle: prevHandle, TemplateID: t.ID, UpdatedAt: time.Now().UTC()}); err != nil {
				return store.Template{}, err
			}
		}
	}
	if t.Handle != "" {
		if err := store.ReserveTemplateHandle(ctx, s.Store, actor.BusinessID, t.ID, t.Handle); err != nil {
			return store.Template{}, err
		}
	}
	t.UpdatedAt = time.Now().UTC()
	if err := s.Store.PutTemplate(ctx, t); err != nil {
		return store.Template{}, err
	}
	return t, nil
}

// CheckPermalinkHandle reports whether a handle can be used by this template.
func (s *Service) CheckPermalinkHandle(ctx context.Context, actor store.Member, id, raw string) error {
	if actor.Role != store.RoleAdmin && actor.Role != store.RoleManager {
		return fmt.Errorf("only a Manager or Admin can change template links")
	}
	t, err := s.Store.GetTemplate(ctx, actor.BusinessID, id)
	if err != nil {
		return err
	}
	_, err = s.validateTemplateHandle(ctx, actor.BusinessID, t.ID, raw, t.Name)
	return err
}
