package httpapi

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/thoughtful-za/signing/internal/business"
	"github.com/thoughtful-za/signing/internal/store"
	"github.com/thoughtful-za/signing/internal/validate"
)

type handleFix struct {
	Kind       string
	BusinessID string
	TemplateID string
	Old        string
	New        string
	Error      string
}

func (s *Server) handleFixExistingHandles(w http.ResponseWriter, ctx context.Context, ms store.LibraryMergeStore, hs store.HandleStore, action, backupHash string) {
	bs, ts, handles, err := ms.MergeAllHandles(ctx)
	if err != nil {
		writeStorageErr(w, err)
		return
	}
	sort.Slice(bs, func(i, j int) bool { return bs[i].ID < bs[j].ID })
	sort.Slice(ts, func(i, j int) bool {
		if ts[i].BusinessID != ts[j].BusinessID {
			return ts[i].BusinessID < ts[j].BusinessID
		}
		return ts[i].ID < ts[j].ID
	})
	cs, ok := s.Store.(store.TemplateClaimStore)
	if !ok {
		writeErr(w, 500, "template handle claims are unavailable")
		return
	}
	usedBiz := map[string]bool{}
	for _, h := range handles {
		usedBiz[h.Handle] = true
	}
	byBiz := map[string]store.Business{}
	for _, b := range bs {
		byBiz[b.ID] = b
		if b.Handle != "" {
			usedBiz[b.Handle] = true
		}
	}
	var fixes []handleFix
	candidate := func(base, name string, available func(string) bool) string {
		if base == "" {
			return ""
		}
		if available(base) {
			return base
		}
		limit := validate.HandleLimit(name)
		for i := 2; i < 1000; i++ {
			suffix := fmt.Sprintf("-%d", i)
			if limit-len(suffix) < 1 {
				return ""
			}
			b := base
			if len(b) > limit-len(suffix) {
				b = b[:limit-len(suffix)]
			}
			c := strings.TrimRight(b, "-") + suffix
			if available(c) {
				return c
			}
		}
		return ""
	}

	for _, b := range bs {
		if b.Handle == "" {
			continue
		}
		norm, verr := validate.BusinessHandleFor(b.Handle, b.Name, b.ID)
		if verr == nil && norm == b.Handle {
			continue
		}
		f := handleFix{Kind: "business", BusinessID: b.ID, Old: b.Handle}
		f.New = candidate(validate.FixHandle(b.Handle, b.Name), b.Name, func(c string) bool {
			if _, err := validate.BusinessHandleFor(c, b.Name, b.ID); err != nil || usedBiz[c] {
				return false
			}
			if _, err := hs.GetTemplatePublicID(ctx, c); err == nil {
				return false
			} else if !errors.Is(err, store.ErrNotFound) {
				return false
			}
			return true
		})
		if f.New == "" {
			f.Error = "no compliant replacement is possible without changing the business name"
		} else {
			usedBiz[f.New] = true
		}
		fixes = append(fixes, f)
	}

	usedTpl := map[string]map[string]string{}
	for _, t := range ts {
		if t.Handle == "" {
			continue
		}
		if usedTpl[t.BusinessID] == nil {
			usedTpl[t.BusinessID] = map[string]string{}
		}
	}
	// Record valid first occurrences; duplicate legacy handles are renamed.
	for _, t := range ts {
		if t.Handle == "" {
			continue
		}
		used := usedTpl[t.BusinessID]
		norm, verr := validate.TemplateHandleFor(t.Handle, t.Name, t.BusinessID, t.ID)
		_, dup := used[strings.ToLower(t.Handle)]
		if verr == nil && norm == t.Handle && !dup {
			used[strings.ToLower(t.Handle)] = t.ID
		}
	}
	for _, t := range ts {
		if t.Handle == "" {
			continue
		}
		used := usedTpl[t.BusinessID]
		if used[t.Handle] == t.ID {
			continue
		}
		f := handleFix{Kind: "template", BusinessID: t.BusinessID, TemplateID: t.ID, Old: t.Handle}
		f.New = candidate(validate.FixHandle(t.Handle, t.Name), t.Name, func(c string) bool {
			if _, err := validate.TemplateHandleFor(c, t.Name, t.BusinessID, t.ID); err != nil {
				return false
			}
			if _, taken := used[c]; taken {
				return false
			}
			for _, other := range ts {
				if other.BusinessID == t.BusinessID && other.ID != t.ID && strings.EqualFold(other.Handle, c) {
					return false
				}
			}
			claim, err := cs.GetTemplateHandleClaim(ctx, t.BusinessID, c)
			if err == nil {
				return claim.TemplateID == t.ID
			}
			return errors.Is(err, store.ErrNotFound)
		})
		if f.New == "" {
			f.Error = "no compliant replacement is possible without changing the template name"
		} else {
			used[f.New] = t.ID
		}
		fixes = append(fixes, f)
	}

	// Hash only the handles and content needed to restore them.
	type saved struct {
		Kind          string
		BusinessID    string
		TemplateID    string
		Handle        string
		PublicProfile bool
	}
	var snapshot []saved
	for _, b := range bs {
		if b.Handle != "" {
			snapshot = append(snapshot, saved{Kind: "business", BusinessID: b.ID, Handle: b.Handle})
		}
	}
	for _, t := range ts {
		if t.Handle != "" {
			snapshot = append(snapshot, saved{Kind: "template", BusinessID: t.BusinessID, TemplateID: t.ID, Handle: t.Handle, PublicProfile: t.PublicProfile})
		}
	}
	hash := mergeHash(snapshot)
	if action == "handles-inspect" {
		writeJSON(w, 200, map[string]any{"businesses": len(bs), "templates": len(ts), "handles": len(snapshot), "fixes": fixes, "backupHash": hash})
		return
	}
	if action == "handles-backup" || action == "handles-save" {
		writeJSON(w, 200, map[string]any{"snapshot": snapshot, "handles": handles, "fixes": fixes, "backupHash": hash})
		return
	}
	if action != "handles-fix" {
		writeErr(w, 400, "unknown handle action")
		return
	}
	if backupHash == "" || backupHash != hash {
		writeErr(w, 409, "backup does not match current handles")
		return
	}
	for _, f := range fixes {
		if f.Error != "" {
			writeErr(w, 409, "cannot fix "+f.Kind+" "+f.Old+": "+f.Error)
			return
		}
	}
	now := time.Now().UTC()
	fail := func(err error) { writeErr(w, 409, err.Error()) }

	// Backfill uniqueness claims for current handles.
	fixedTemplates := map[string]bool{}
	for _, f := range fixes {
		if f.Kind == "template" {
			fixedTemplates[f.BusinessID+"/"+f.TemplateID] = true
		}
	}
	claimed := 0
	for _, t := range ts {
		if t.Handle == "" || fixedTemplates[t.BusinessID+"/"+t.ID] {
			continue
		}
		if err := cs.ClaimTemplateHandle(ctx, store.TemplateHandleClaim{BusinessID: t.BusinessID, Handle: t.Handle, TemplateID: t.ID, UpdatedAt: now}); err != nil {
			fail(fmt.Errorf("template %s: %w", t.ID, err))
			return
		}
		claimed++
	}
	for _, b := range bs {
		if b.Handle == "" {
			continue
		}
		_, err := hs.GetBusinessHandle(ctx, b.Handle)
		if errors.Is(err, store.ErrNotFound) {
			if _, err := hs.PutBusinessHandleIfAbsent(ctx, store.BusinessHandleRecord{Handle: b.Handle, BusinessID: b.ID, UpdatedAt: now}); err != nil {
				fail(err)
				return
			}
		} else if err != nil {
			fail(err)
			return
		}
	}

	for _, f := range fixes {
		if f.Kind == "business" {
			b, err := s.Store.GetBusiness(ctx, f.BusinessID)
			if err != nil {
				fail(err)
				return
			}
			if b.Handle != f.Old {
				fail(errors.New("business handle changed during migration"))
				return
			}
			created, err := hs.PutBusinessHandleIfAbsent(ctx, store.BusinessHandleRecord{Handle: f.New, BusinessID: b.ID, UpdatedAt: now})
			if err != nil {
				fail(err)
				return
			}
			if !created {
				fail(errors.New("business handle was claimed during migration"))
				return
			}
			oldKey := strings.ToLower(strings.TrimSpace(f.Old))
			if oldKey != "" {
				ex, err := hs.GetBusinessHandle(ctx, oldKey)
				if err == nil && ex.BusinessID != b.ID {
					fail(errors.New("old business handle belongs to another business"))
					return
				}
				if err != nil && !errors.Is(err, store.ErrNotFound) {
					fail(err)
					return
				}
				if err := hs.PutBusinessHandle(ctx, store.BusinessHandleRecord{Handle: oldKey, BusinessID: b.ID, RedirectTo: f.New, UpdatedAt: now}); err != nil {
					fail(err)
					return
				}
			}
			for _, h := range handles {
				if h.BusinessID == b.ID && h.RedirectTo != "" && strings.EqualFold(h.RedirectTo, f.Old) {
					h.RedirectTo = f.New
					h.UpdatedAt = now
					if err := hs.PutBusinessHandle(ctx, h); err != nil {
						fail(err)
						return
					}
				}
			}
			b.Handle = f.New
			if err := s.Store.PutBusiness(ctx, b); err != nil {
				fail(err)
				return
			}
			continue
		}
		t, err := s.Store.GetTemplate(ctx, f.BusinessID, f.TemplateID)
		if err != nil {
			fail(err)
			return
		}
		if t.Handle != f.Old {
			fail(errors.New("template handle changed during migration"))
			return
		}
		if err := store.ReserveTemplateHandle(ctx, s.Store, t.BusinessID, t.ID, f.New); err != nil {
			fail(err)
			return
		}
		oldKey := strings.ToLower(strings.TrimSpace(f.Old))
		keepOldClaim := true
		for _, other := range ts {
			if other.BusinessID == t.BusinessID && other.ID != t.ID && strings.EqualFold(other.Handle, oldKey) {
				keepOldClaim = false
			}
		}
		if oldKey != "" && keepOldClaim {
			if err := cs.ClaimTemplateHandle(ctx, store.TemplateHandleClaim{BusinessID: t.BusinessID, Handle: oldKey, TemplateID: t.ID, UpdatedAt: now}); err != nil {
				fail(err)
				return
			}
		}
		t.Handle = f.New
		if err := s.Store.PutTemplate(ctx, t); err != nil {
			fail(err)
			return
		}
	}
	writeJSON(w, 200, map[string]any{"fixed": fixes, "templateClaims": claimed})
}

// PublicDocumentRedirect returns the canonical path for an old public document
// link, so the page itself can answer with HTTP 301.
func (s *Server) PublicDocumentRedirect(ctx context.Context, path string) string {
	parts := strings.Split(strings.Trim(strings.TrimPrefix(path, "/doc/"), "/"), "/")
	if len(parts) < 1 || len(parts) > 2 || parts[0] == "" {
		return ""
	}
	first := strings.ToLower(parts[0])
	hs, ok := s.handleStore()
	if !ok {
		return ""
	}
	rec, final, redirected, err := s.resolveBusinessHandle(ctx, first)
	if err != nil {
		if len(parts) == 1 && errors.Is(err, store.ErrNotFound) {
			p, err := hs.GetTemplatePublicID(ctx, first)
			if err != nil {
				return ""
			}
			b, err := s.Store.GetBusiness(ctx, p.BusinessID)
			if err != nil {
				return ""
			}
			t, err := s.Store.GetTemplate(ctx, p.BusinessID, p.TemplateID)
			if err != nil || t.Archived || !t.IsPublished() || b.Handle == "" || t.Handle == "" {
				return ""
			}
			return "/doc/" + b.Handle + "/" + t.Handle
		}
		return ""
	}
	if len(parts) == 1 {
		if redirected {
			return "/doc/" + final
		}
		return ""
	}
	th := strings.ToLower(parts[1])
	if cs, ok := s.Store.(store.TemplateClaimStore); ok {
		if c, err := cs.GetTemplateHandleClaim(ctx, rec.BusinessID, th); err == nil {
			t, err := s.Store.GetTemplate(ctx, rec.BusinessID, c.TemplateID)
			if err == nil && !t.Archived && t.IsPublished() && t.Handle != "" {
				if redirected || t.Handle != parts[1] {
					return "/doc/" + final + "/" + t.Handle
				}
			}
		}
	}
	if redirected {
		return "/doc/" + final + "/" + th
	}
	return ""
}

// PublicPageRedirect handles old links to public documents and library articles.
func (s *Server) PublicPageRedirect(ctx context.Context, path string) string {
	if strings.HasPrefix(path, "/doc/") {
		return s.PublicDocumentRedirect(ctx, path)
	}
	if strings.HasPrefix(path, "/lib/") {
		parts := strings.Split(strings.Trim(strings.TrimPrefix(path, "/lib/"), "/"), "/")
		if len(parts) != 2 {
			return ""
		}
		rec, _, _, err := s.resolveBusinessHandle(ctx, "thought")
		if err != nil {
			return ""
		}
		if cs, ok := s.Store.(store.TemplateClaimStore); ok {
			c, err := cs.GetTemplateHandleClaim(ctx, rec.BusinessID, parts[1])
			if err == nil {
				t, err := s.Store.GetTemplate(ctx, rec.BusinessID, c.TemplateID)
				if err == nil && t.Handle != "" && !strings.EqualFold(t.Handle, parts[1]) && !t.Archived && t.IsPublished() && t.PublicProfile {
					cat := t.Category
					if cat == "" {
						cat = "general"
					}
					return "/lib/" + cat + "/" + t.Handle
				}
			}
		}
	}
	return ""
}

func (s *Server) handleCheckTemplateHandle(w http.ResponseWriter, r *http.Request) {
	_, m, _, ok := s.memberOf(w, r, r.PathValue("id"))
	if !ok {
		return
	}
	if m.Role != store.RoleAdmin && m.Role != store.RoleManager {
		writeErr(w, 403, "only a Manager or Admin can change template links")
		return
	}
	raw := r.URL.Query().Get("handle")
	err := s.Templates.CheckPermalinkHandle(r.Context(), m, r.PathValue("tid"), raw)
	out := business.HandleCheck{Available: err == nil, Normalized: strings.ToLower(strings.TrimSpace(raw))}
	if err != nil {
		out.Reason = err.Error()
	}
	writeJSON(w, 200, out)
}
