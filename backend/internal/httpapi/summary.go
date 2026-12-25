package httpapi

import (
	"context"
	"net/http"
	"time"

	"github.com/thoughtful-za/signing/internal/business"
	"github.com/thoughtful-za/signing/internal/store"
)

// handleBusinessSummary returns counts for one business card on the dashboard.
// It returns numbers only, never names or document details.
// A count that cannot be read is left out, so the page does not show 0 by mistake.
//
// Signed documents: a package whose status is "signed", meaning every required
// signature is done, including the company's. One package is one signed document,
// even when it bundles several templates, because it is signed once and sealed as
// one PDF. Signed packages in Trash are not counted.
//
// A caller only counts packages and templates they are already allowed to see,
// using the same rules as the package and template lists.
func (s *Server) handleBusinessSummary(w http.ResponseWriter, r *http.Request) {
	_, m, _, ok := s.memberOf(w, r, r.PathValue("id"))
	if !ok {
		return
	}
	out := map[string]any{}
	ctx := r.Context()

	if members, err := s.Store.ListMembers(ctx, m.BusinessID); err == nil {
		if active, err := s.countActiveMembers(ctx, members, time.Now().UTC()); err == nil {
			out["activeMembers"] = active
		}
	}

	// Only an Admin can see a business's API keys, so only an Admin gets this count.
	if m.Role == store.RoleAdmin {
		if n, err := s.countActiveAPIKeys(ctx, m.BusinessID, time.Now().UTC()); err == nil {
			out["activeApiKeys"] = n
		}
	}

	tmpls, tmplErr := s.Store.ListTemplates(ctx, m.BusinessID)
	if tmplErr == nil {
		n := 0
		for _, t := range tmpls {
			if t.Archived {
				continue
			}
			if business.CanUseTemplate(m, t) || m.Role == store.RoleAdmin || m.Role == store.RoleManager {
				n++
			}
		}
		out["templates"] = n
	}

	if pkgs, err := s.Store.ListPackages(ctx, m.BusinessID); err == nil && tmplErr == nil {
		signed := 0
		for _, p := range pkgs {
			if p.Status != store.PkgSigned || p.DeletedAt != nil {
				continue
			}
			if business.CanViewPackage(m, p, tmpls) {
				signed++
			}
		}
		out["documentsSigned"] = signed
		sent := 0
		for _, pk := range pkgs {
			if pk.DeletedAt != nil || pk.Status == store.PkgDraft {
				continue
			}
			if business.CanViewPackage(m, pk, tmpls) {
				sent++
			}
		}
		out["sentPackages"] = sent
	}

	writeJSON(w, 200, out)
}

// countActiveMembers counts current members (not removed, not paused, account not
// disabled) who signed in or used the website while signed in during the past
// 30 days. Pending invitations are not members yet.
//
// Last seen is the newest of the stored last-seen time and the person's newest
// session activity, including sessions they later signed out of. No date is invented.
func (s *Server) countActiveMembers(ctx context.Context, members []store.Member, now time.Time) (int, error) {
	cutoff := now.Add(-30 * 24 * time.Hour)
	active := 0
	for _, mem := range members {
		if mem.Status != store.MemberActive {
			continue
		}
		if s.Account != nil {
			disabled, err := s.Account.IsDisabled(ctx, mem.UserID)
			if err != nil {
				return 0, err
			}
			if disabled {
				continue
			}
		}
		seen, err := s.Store.GetUserSeen(ctx, mem.UserID)
		if err != nil {
			return 0, err
		}
		sessions, err := s.Store.ListUserSessionsAll(ctx, mem.UserID)
		if err != nil {
			return 0, err
		}
		for _, sess := range sessions {
			if sess.Pending2FA {
				continue
			}
			if sess.LastActive.After(seen) {
				seen = sess.LastActive
			}
			if sess.CreatedAt.After(seen) {
				seen = sess.CreatedAt
			}
		}
		if !seen.IsZero() && !seen.Before(cutoff) {
			active++
		}
	}
	return active, nil
}

// countActiveAPIKeys counts this business's keys that made a successful call in
// the past 7 days (168 hours) and are not deactivated or deleted.
func (s *Server) countActiveAPIKeys(ctx context.Context, businessID string, now time.Time) (int, error) {
	keys, err := s.Store.ListAPIKeys(ctx, businessID)
	if err != nil {
		return 0, err
	}
	uses, err := s.Store.ListAPIKeyUses(ctx, businessID)
	if err != nil {
		return 0, err
	}
	cutoff := now.Add(-7 * 24 * time.Hour)
	n := 0
	for _, k := range keys {
		if k.Deleted || k.Revoked {
			continue
		}
		if at, ok := uses[k.ID]; ok && !at.Before(cutoff) {
			n++
		}
	}
	return n, nil
}
