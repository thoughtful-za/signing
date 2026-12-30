package business

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/thoughtful-za/signing/internal/store"
	"github.com/thoughtful-za/signing/internal/validate"
)

type HandleCheck struct {
	Available  bool   `json:"available"`
	Normalized string `json:"normalized"`
	Reason     string `json:"reason,omitempty"`
}

func (s *Service) CheckHandle(ctx context.Context, businessID, raw string) (HandleCheck, error) {
	biz, berr := s.Store.GetBusiness(ctx, businessID)
	if berr != nil {
		return HandleCheck{}, berr
	}
	norm, err := validate.BusinessHandleFor(raw, biz.Name, biz.ID)
	if err != nil {
		return HandleCheck{Available: false, Normalized: strings.ToLower(strings.TrimSpace(raw)), Reason: err.Error()}, nil
	}
	hs, ok := s.Store.(store.HandleStore)
	if !ok {
		return HandleCheck{Available: false, Normalized: norm, Reason: "handles are not enabled"}, nil
	}
	if _, err := hs.GetTemplatePublicID(ctx, norm); err == nil {
		return HandleCheck{Available: false, Normalized: norm, Reason: "That handle is already taken. Choose a different one."}, nil
	} else if !errors.Is(err, store.ErrNotFound) {
		return HandleCheck{}, err
	}
	rec, err := hs.GetBusinessHandle(ctx, norm)
	if errors.Is(err, store.ErrNotFound) {
		return HandleCheck{Available: true, Normalized: norm}, nil
	}
	if err != nil {
		return HandleCheck{}, err
	}
	if rec.BusinessID == businessID {
		return HandleCheck{Available: true, Normalized: norm}, nil
	}
	return HandleCheck{Available: false, Normalized: norm, Reason: "That handle is already taken."}, nil
}

// SetHandle claims, changes, or clears a business's permalink handle (Admin only).
// Changing a handle keeps the old handle as a 301 redirect to the new handle.
func (s *Service) SetHandle(ctx context.Context, actor store.Member, b store.Business, raw string) (store.Business, error) {
	if actor.Role != store.RoleAdmin {
		return b, fmt.Errorf("only an Admin can change the business handle")
	}
	hs, ok := s.Store.(store.HandleStore)
	if !ok {
		return b, fmt.Errorf("handles are not enabled")
	}
	trimmed := strings.TrimSpace(raw)
	oldHandle := strings.ToLower(strings.TrimSpace(b.Handle))
	now := time.Now().UTC()

	// Clearing the handle removes the active record so /doc/<publicId> serves directly again.
	if trimmed == "" {
		if oldHandle != "" {
			if err := hs.DeleteBusinessHandle(ctx, oldHandle); err != nil {
				return b, err
			}
			b.Handle = ""
			b.UpdatedAt = now
			return b, s.Store.PutBusiness(ctx, b)
		}
		return b, nil
	}

	newHandle, err := validate.BusinessHandleFor(trimmed, b.Name, b.ID)
	if err != nil {
		return b, err
	}
	if newHandle == oldHandle {
		return b, nil
	}
	if _, err := hs.GetTemplatePublicID(ctx, newHandle); err == nil {
		return b, fmt.Errorf("that handle is already taken")
	} else if !errors.Is(err, store.ErrNotFound) {
		return b, err
	}

	// Claim atomically if absent; if already owned by this business (e.g. an old redirect), reclaim it.
	rec := store.BusinessHandleRecord{
		Handle:     newHandle,
		BusinessID: b.ID,
		UpdatedAt:  now,
	}
	claimed, err := hs.PutBusinessHandleIfAbsent(ctx, rec)
	if err != nil {
		return b, err
	}
	if !claimed {
		existing, err := hs.GetBusinessHandle(ctx, newHandle)
		if err != nil {
			return b, err
		}
		if existing.BusinessID != b.ID {
			return b, fmt.Errorf("that handle is already taken")
		}
		if err := hs.PutBusinessHandle(ctx, rec); err != nil {
			return b, err
		}
	}

	// Turn the previous handle into a 301 redirect pointing at the new handle.
	if oldHandle != "" && oldHandle != newHandle {
		if err := hs.PutBusinessHandle(ctx, store.BusinessHandleRecord{
			Handle:     oldHandle,
			BusinessID: b.ID,
			RedirectTo: newHandle,
			UpdatedAt:  now,
		}); err != nil {
			return b, err
		}
	}

	b.Handle = newHandle
	b.UpdatedAt = now
	return b, s.Store.PutBusiness(ctx, b)
}

// PrecheckHandle rejects invalid or taken handles before other settings change.
// SetHandle still claims the handle atomically.
func (s *Service) PrecheckHandle(ctx context.Context, b store.Business, raw string) error {
	h, err := validate.BusinessHandleFor(raw, b.Name, b.ID)
	if err != nil {
		return err
	}
	hs, ok := s.Store.(store.HandleStore)
	if !ok {
		return nil
	}
	taken := fmt.Errorf("That handle is already taken. Choose a different one.")
	if _, err := hs.GetTemplatePublicID(ctx, h); err == nil {
		return taken
	} else if !errors.Is(err, store.ErrNotFound) {
		return err
	}
	rec, err := hs.GetBusinessHandle(ctx, h)
	if err == nil && rec.BusinessID != b.ID {
		return taken
	}
	if err != nil && !errors.Is(err, store.ErrNotFound) {
		return err
	}
	return nil
}
