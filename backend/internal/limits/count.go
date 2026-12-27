package limits

import (
	"context"
	"errors"
	"time"

	"github.com/thoughtful-za/signing/internal/store"
)

// CountActiveTemplates counts templates that are not archived.
func CountActiveTemplates(ctx context.Context, st store.Store, businessID string) (int, error) {
	list, err := st.ListTemplates(ctx, businessID)
	if err != nil {
		return 0, err
	}
	n := 0
	for _, t := range list {
		if !t.Archived {
			n++
		}
	}
	return n, nil
}

// CountMembersAndInvites counts members who have not been removed, plus
// invitations that are still pending and unexpired.
func CountMembersAndInvites(ctx context.Context, st store.Store, businessID string) (int, error) {
	members, err := st.ListMembers(ctx, businessID)
	if err != nil {
		return 0, err
	}
	n := 0
	for _, m := range members {
		if m.Status != store.MemberRemoved {
			n++
		}
	}
	invites, err := st.ListInvites(ctx, businessID)
	if err != nil {
		return 0, err
	}
	now := time.Now().UTC()
	for _, inv := range invites {
		if !inv.Accepted && now.Before(inv.ExpiresAt) {
			n++
		}
	}
	return n, nil
}

// CountBusinessesForUser counts businesses the person still belongs to.
// A paused membership still counts. A removed membership does not.
func CountBusinessesForUser(ctx context.Context, st store.Store, userID string) (int, error) {
	list, err := st.ListMemberships(ctx, userID)
	if err != nil {
		return 0, err
	}
	n := 0
	for _, m := range list {
		if m.Status != store.MemberRemoved {
			n++
		}
	}
	return n, nil
}

// CountActiveAPIKeys counts keys that still work: not deleted and not deactivated.
func CountActiveAPIKeys(ctx context.Context, st store.Store, businessID string) (int, error) {
	list, err := st.ListAPIKeys(ctx, businessID)
	if err != nil {
		return 0, err
	}
	n := 0
	for _, k := range list {
		if !k.Deleted && !k.Revoked {
			n++
		}
	}
	return n, nil
}

func CheckActiveTemplates(ctx context.Context, st store.Store, biz store.Business) error {
	lim := ForBusiness(biz)
	n, err := CountActiveTemplates(ctx, st, biz.ID)
	if err != nil {
		return err
	}
	if n >= lim.MaxActiveTemplates {
		return ErrActiveTemplates(lim.MaxActiveTemplates)
	}
	return nil
}

func CheckMembers(ctx context.Context, st store.Store, biz store.Business) error {
	lim := ForBusiness(biz)
	n, err := CountMembersAndInvites(ctx, st, biz.ID)
	if err != nil {
		return err
	}
	if n >= lim.MaxMembers {
		return ErrMembers(lim.MaxMembers)
	}
	return nil
}

func CheckBusinesses(ctx context.Context, st store.Store, userID string) error {
	lim := ForPerson()
	n, err := CountBusinessesForUser(ctx, st, userID)
	if err != nil {
		return err
	}
	if n >= lim.MaxBusinessesPerPerson {
		return ErrBusinesses(lim.MaxBusinessesPerPerson)
	}
	return nil
}

func CheckAPIKeys(ctx context.Context, st store.Store, biz store.Business) error {
	lim := ForBusiness(biz)
	n, err := CountActiveAPIKeys(ctx, st, biz.ID)
	if err != nil {
		return err
	}
	if n >= lim.MaxActiveAPIKeys {
		return ErrAPIKeys(lim.MaxActiveAPIKeys)
	}
	return nil
}

func CheckPackageTemplates(biz store.Business, n int) error {
	lim := ForBusiness(biz)
	if n > lim.MaxTemplatesPerPackage {
		return ErrPackageTemplates(lim.MaxTemplatesPerPackage)
	}
	return nil
}

// AlreadyMember reports whether the person already belongs to the business
// and has not been removed.
func AlreadyMember(ctx context.Context, st store.Store, businessID, userID string) (bool, error) {
	m, err := st.GetMember(ctx, businessID, userID)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return false, nil
		}
		return false, err
	}
	return m.Status != store.MemberRemoved, nil
}
