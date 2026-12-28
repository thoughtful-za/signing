package packages

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/thoughtful-za/signing/internal/audit"
	"github.com/thoughtful-za/signing/internal/store"
)

// ErrPackageChanged is returned when a package kept changing while a request
// tried to save it, so nothing was written.
var ErrPackageChanged = errors.New("this package was changed by another request at the same moment; please try again")

// savePackage writes next only if the stored package is still prev. Stores that
// cannot compare and swap fall back to a plain write.
func (s *Service) savePackage(ctx context.Context, prev, next store.Package) (bool, error) {
	if cas, ok := s.Store.(store.PackageCAS); ok {
		return cas.CompareAndSwapPackage(ctx, prev, next)
	}
	return true, s.Store.PutPackage(ctx, next)
}

func isExpired(p store.Package, now time.Time) bool {
	return !p.ExpiresAt.IsZero() && now.After(p.ExpiresAt)
}

// clientStillSigning reports whether the client can still open and sign.
func clientStillSigning(p store.Package) bool {
	return (p.Status == store.PkgSent || p.Status == store.PkgHalfSigned) && p.ClientCompletedAt == nil
}

func canManagePackage(actor store.Member, p store.Package) bool {
	return p.CreatedBy == actor.UserID || actor.Role == store.RoleAdmin || actor.Role == store.RoleManager
}

// resendExisting handles Send on a package that already has links. The same
// link(s) and the same frozen document are kept, so a client who already opened
// the link, or started signing, carries on where they were. If a link has
// expired, the same link is given a new expiry period.
// When clientIndex > 0, only that client's link is checked/refreshed.
func (s *Service) resendExisting(ctx context.Context, actor store.Member, p store.Package, clientIndex int) (store.Package, error) {
	for attempt := 0; attempt < 5; attempt++ {
		if store.PackageInTrash(p) {
			return store.Package{}, fmt.Errorf("this package is in the Trash; restore it before sending")
		}
		switch p.Status {
		case store.PkgSent, store.PkgHalfSigned:
			if p.ClientCompletedAt != nil {
				return store.Package{}, fmt.Errorf("the client has already signed this package, so it cannot be sent again")
			}
		case store.PkgPendingReview:
			return store.Package{}, fmt.Errorf("the client has already signed this package, so it cannot be sent again")
		case store.PkgSigned:
			return store.Package{}, fmt.Errorf("this package is already signed, so it cannot be sent again")
		case store.PkgDeclined:
			return store.Package{}, fmt.Errorf("this package was declined, so it cannot be sent again; create a new package instead")
		default:
			return store.Package{}, fmt.Errorf("this package cannot be sent again in its current state")
		}
		if p.SnapshotKey == "" || (p.ShortCode == "" && len(p.AllShortCodes()) == 0) {
			return store.Package{}, fmt.Errorf("this package was made with an older version of Signing.co.za and cannot be sent again; create a new package instead")
		}
		clients := p.EffectiveClients()
		if clientIndex < 0 || clientIndex > len(clients) {
			return store.Package{}, fmt.Errorf("client %d does not exist on this package", clientIndex)
		}
		now := time.Now().UTC()
		days := p.ExpiryDays
		if days <= 0 {
			days = 30
		}
		newExp := now.Add(time.Duration(days) * 24 * time.Hour)

		next := p.Clone()
		if len(next.Clients) == 0 {
			next.Clients = clients
		}
		var refreshed []string
		if clientIndex > 0 {
			c := &next.Clients[clientIndex-1]
			if c.CompletedAt != nil {
				return store.Package{}, fmt.Errorf("%s has already signed this package, so their link cannot be sent again", clientAuditName(*c, clientIndex, len(next.Clients)))
			}
			exp := c.ExpiresAt
			if exp.IsZero() || (len(next.Clients) == 1 && !p.ExpiresAt.IsZero() && p.ExpiresAt.Before(exp)) {
				exp = p.ExpiresAt
			}
			if exp.IsZero() || !now.After(exp) {
				return p, nil
			}
			c.ExpiresAt = newExp
			refreshed = append(refreshed, fmt.Sprintf("%s: https://signing.co.za/s/%s", clientAuditName(*c, clientIndex, len(next.Clients)), c.ShortCode))
		} else {
			for i := range next.Clients {
				c := &next.Clients[i]
				if c.CompletedAt != nil {
					continue
				}
				exp := c.ExpiresAt
				if exp.IsZero() || (len(next.Clients) == 1 && !p.ExpiresAt.IsZero() && p.ExpiresAt.Before(exp)) {
					exp = p.ExpiresAt
				}
				if !exp.IsZero() && now.After(exp) {
					c.ExpiresAt = newExp
					refreshed = append(refreshed, fmt.Sprintf("https://signing.co.za/s/%s", c.ShortCode))
				}
			}
			if len(refreshed) == 0 {
				return p, nil
			}
		}
		next.SyncLegacyClientFields()
		next.UpdatedAt = now
		ok, err := s.savePackage(ctx, p, next)
		if err != nil {
			return store.Package{}, err
		}
		if ok {
			detail := "same link, new expiry " + refreshed[0]
			if len(refreshed) > 1 {
				detail = fmt.Sprintf("same links, new expiry (%d clients)", len(refreshed))
			}
			_, _ = s.Audit.Append(ctx, audit.Entry{
				PackageID: p.ID, BusinessID: p.BusinessID, Action: "resent", State: next.Status,
				ActorType: "member", UserID: actor.UserID, Name: actor.Name, Title: actor.Title, Role: actor.Role,
				Detail: detail,
			})
			return next, nil
		}
		p, err = s.Store.GetPackage(ctx, p.BusinessID, p.ID)
		if err != nil {
			return store.Package{}, err
		}
	}
	return store.Package{}, ErrPackageChanged
}

// updatePackage applies change to the stored package and saves it only if no
// other write landed in between; otherwise it reloads and applies change again.
// change returns false when the package should not be written (for example it
// was declined meanwhile); its error is then returned to the caller.
func (s *Service) updatePackage(ctx context.Context, businessID, pkgID string, change func(cur *store.Package) (bool, error)) (store.Package, error) {
	return s.updatePackageFrom(ctx, businessID, pkgID, nil, change)
}

// updatePackageFrom is updatePackage. When known is the package as this
// request read it and nothing in this request has written it since, the first
// attempt starts from known instead of reading it again. The compare-and-swap
// still checks the stored package, so a change made meanwhile is never
// overwritten; after a conflict the next attempt reads fresh.
func (s *Service) updatePackageFrom(ctx context.Context, businessID, pkgID string, known *store.Package, change func(cur *store.Package) (bool, error)) (store.Package, error) {
	for attempt := 0; attempt < 8; attempt++ {
		var cur store.Package
		if attempt == 0 && known != nil {
			cur = known.Clone()
		} else {
			// Always read what is stored now, never a copy read earlier in this request.
			var err error
			cur, err = s.Store.GetPackage(store.WithoutRequestCache(ctx), businessID, pkgID)
			if err != nil {
				return store.Package{}, err
			}
		}
		prev := cur.Clone()
		write, err := change(&cur)
		if err != nil {
			return cur, err
		}
		if !write {
			return cur, nil
		}
		ok, err := s.savePackage(ctx, prev, cur)
		if err != nil {
			return store.Package{}, err
		}
		if ok {
			return cur, nil
		}
	}
	return store.Package{}, ErrPackageChanged
}

func errCompleted() error {
	return fmt.Errorf("this document has already been completed")
}

// clientEditableNow re-checks, on the freshly loaded package, what
// openPublicPackage checked when the request started.
func clientEditableNow(p store.Package) error {
	if store.PackageInTrash(p) {
		return fmt.Errorf("this document is no longer available")
	}
	if p.Status == store.PkgDeclined {
		return fmt.Errorf("this agreement was declined")
	}
	if p.Status == store.PkgSigned || p.Status == store.PkgPendingReview || p.ClientCompletedAt != nil {
		return errCompleted()
	}
	if p.Status != store.PkgSent && p.Status != store.PkgHalfSigned {
		return errCompleted()
	}
	return nil
}

// saveClientEdit saves a change made by the client through their link, applied
// to the latest stored package so a decline or another client change that
// landed meanwhile is never overwritten.
func (s *Service) saveClientEdit(ctx context.Context, p store.Package, edit func(cur *store.Package) error) (store.Package, error) {
	known := p.Clone()
	return s.updatePackageFrom(ctx, p.BusinessID, p.ID, &known, func(cur *store.Package) (bool, error) {
		if err := clientEditableNow(*cur); err != nil {
			return false, err
		}
		if err := edit(cur); err != nil {
			return false, err
		}
		cur.UpdatedAt = time.Now().UTC()
		return true, nil
	})
}

// saveProgress saves a status or business-signer change made while finishing a
// package. It never overwrites a package that was declined or signed meanwhile.
func (s *Service) saveProgress(ctx context.Context, p store.Package, edit func(cur *store.Package)) (store.Package, error) {
	return s.updatePackage(ctx, p.BusinessID, p.ID, func(cur *store.Package) (bool, error) {
		if cur.Status == store.PkgDeclined {
			return false, fmt.Errorf("this agreement was declined")
		}
		if cur.Status == store.PkgSigned {
			return false, errCompleted()
		}
		edit(cur)
		return true, nil
	})
}
