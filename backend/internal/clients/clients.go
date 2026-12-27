package clients

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/thoughtful-za/signing/internal/ask"
	"github.com/thoughtful-za/signing/internal/business"
	"github.com/thoughtful-za/signing/internal/crypto"
	"github.com/thoughtful-za/signing/internal/store"
)

func askLooksLikeClientsCapability(q string) bool {
	return ask.LooksLikeCapability(q)
}

var (
	ErrForbidden = errors.New("you do not have permission for this client action")
	ErrNotFound  = errors.New("client not found")
	ErrBadInput  = errors.New("invalid client input")
)

type Service struct {
	Store             store.Store
	AI                *AIService
	SuppressionSecret string
	Now               func() time.Time
}

func (s *Service) now() time.Time {
	if s.Now != nil {
		return s.Now().UTC()
	}
	return time.Now().UTC()
}

// EffectivePackageStatus returns the current status of a package,
// accounting for Trash and link expiry.
func EffectivePackageStatus(p store.Package, now time.Time) string {
	if store.PackageInTrash(p) {
		return "trash"
	}
	switch p.Status {
	case store.PkgSigned:
		return "signed"
	case store.PkgPendingReview:
		return "pending_review"
	case store.PkgDeclined:
		return "declined"
	case store.PkgCancelled:
		return "cancelled"
	case store.PkgDraft:
		return "draft"
	}
	if !p.ExpiresAt.IsZero() && now.After(p.ExpiresAt) {
		return "expired"
	}
	if p.Status == "" {
		return "draft"
	}
	return p.Status
}

// PackageClientEntry represents one client on a package. Single-client packages
// pass 1 entry; multi-client packages (up to 10) pass 1..N entries.
type PackageClientEntry struct {
	ClientIndex int
	ClientID    string
	Name        string
	Email       string
	Phone       string
	Submitted   bool
	Fields      map[string]store.FieldValue
	FieldDefs   []store.Field
}

// ExtractSingleClientEntry builds the default 1-client entry from a Package.
func ExtractSingleClientEntry(p store.Package, fieldDefs []store.Field) []PackageClientEntry {
	name := strings.TrimSpace(p.ClientName)
	email := strings.TrimSpace(p.ClientEmail)
	phone := strings.TrimSpace(p.ClientPhone)
	cid := strings.TrimSpace(p.ClientID)
	if cid == "" && len(p.ClientIDs) > 0 {
		cid = strings.TrimSpace(p.ClientIDs[0])
	}
	if cid == "" && name == "" && email == "" && phone == "" {
		return nil
	}
	return []PackageClientEntry{{
		ClientIndex: 1,
		ClientID:    cid,
		Name:        name,
		Email:       email,
		Phone:       phone,
		Submitted:   p.ClientCompletedAt != nil,
		Fields:      p.Fields,
		FieldDefs:   fieldDefs,
	}}
}

// GatherFromPackage links a package to its client(s) and, when submitted,
// gathers non-excluded client-filled answers into each client's flexible fields.
// Safe to call repeatedly (idempotent) and safe under concurrent submissions (CAS).
func (s *Service) GatherFromPackage(ctx context.Context, p store.Package, tmpls []store.Template, entries []PackageClientEntry) ([]string, error) {
	if len(entries) == 0 {
		var defs []store.Field
		for _, t := range tmpls {
			defs = append(defs, t.Fields...)
		}
		if p.SnapshotKey != "" {
			if blob, err := s.Store.GetBlob(ctx, p.SnapshotKey); err == nil {
				var snap store.PackageSnapshot
				if json.Unmarshal(blob.Bytes, &snap) == nil {
					defs = nil
					for _, doc := range snap.Documents {
						defs = append(defs, doc.Fields...)
					}
				}
			}
		}
		entries = ExtractSingleClientEntry(p, defs)
	}
	if len(entries) == 0 {
		return nil, nil
	}

	removed, err := s.Store.ListRemovedClients(ctx, p.BusinessID)
	if err != nil {
		return nil, err
	}

	now := s.now()
	effStatus := EffectivePackageStatus(p, now)
	var linkedIDs []string

	for _, entry := range entries {
		emailNorm := NormalizeEmail(entry.Email)
		phoneNorm := NormalizePhone(entry.Phone)

		if s.isSuppressed(p, emailNorm, phoneNorm, removed) {
			continue
		}

		clientID, err := s.resolveOrCreateClientForEntry(ctx, p, entry, emailNorm, phoneNorm, effStatus, now)
		if err != nil {
			return linkedIDs, err
		}
		if clientID != "" {
			linkedIDs = append(linkedIDs, clientID)
		}
	}
	return linkedIDs, nil
}

func (s *Service) isSuppressed(p store.Package, emailNorm, phoneNorm string, removed []store.Client) bool {
	if len(removed) == 0 {
		return false
	}
	emailHash := SuppressionHash(s.SuppressionSecret, p.BusinessID, "email", emailNorm)
	phoneHash := SuppressionHash(s.SuppressionSecret, p.BusinessID, "phone", phoneNorm)
	for _, r := range removed {
		for _, pid := range r.SuppressedPackageIDs {
			if pid == p.ID {
				return true
			}
		}
		// Old packages created at or before removal time with matching keyed contact
		// hash never resurrect a removed client. A brand-new package created AFTER
		// removal is NOT suppressed, so the person is added afresh from that new package only.
		if r.RemovedAt != nil && !p.CreatedAt.After(*r.RemovedAt) {
			for _, h := range r.SuppressedHashes {
				if (emailHash != "" && h == emailHash) || (phoneHash != "" && h == phoneHash) {
					return true
				}
			}
		}
	}
	return false
}

func (s *Service) resolveOrCreateClientForEntry(
	ctx context.Context,
	p store.Package,
	entry PackageClientEntry,
	emailNorm, phoneNorm, effStatus string,
	now time.Time,
) (string, error) {
	var targetID string
	if entry.ClientID != "" {
		if c, err := s.followMerged(ctx, p.BusinessID, entry.ClientID); err == nil {
			// If explicitly pointing at a removed client, do NOT reuse that removed record;
			// if this is a brand-new package (passed isSuppressed), we create a fresh record below.
			if c.Status == store.ClientStatusActive {
				targetID = c.ID
			}
		}
	}

	if targetID == "" && emailNorm != "" {
		matches, err := s.Store.FindClientsByEmail(ctx, p.BusinessID, emailNorm)
		if err != nil {
			return "", err
		}
		for _, m := range matches {
			if NamesCompatible(m.DisplayName, entry.Name) {
				targetID = m.ID
				break
			}
		}
	}
	if targetID == "" && phoneNorm != "" {
		matches, err := s.Store.FindClientsByPhone(ctx, p.BusinessID, phoneNorm)
		if err != nil {
			return "", err
		}
		for _, m := range matches {
			if NamesCompatible(m.DisplayName, entry.Name) {
				targetID = m.ID
				break
			}
		}
	}

	if targetID == "" {
		display := strings.TrimSpace(entry.Name)
		// Rule: older packages with no client name still appear, clearly marked as
		// needing a name (NeedsName = true), without inventing a name.
		needsName := display == ""
		c := store.Client{
			ID:              newID("cli"),
			BusinessID:      p.BusinessID,
			Kind:            store.ClientKindPerson,
			Status:          store.ClientStatusActive,
			DisplayName:     display,
			NeedsName:       needsName,
			Email:           strings.TrimSpace(entry.Email),
			EmailNormalized: emailNorm,
			Phone:           strings.TrimSpace(entry.Phone),
			PhoneNormalized: phoneNorm,
			CreatedBy:       p.CreatedBy,
			CreatedByName:   p.CreatedByName,
			CreatedAt:       now,
			UpdatedAt:       now,
			LastActivityAt:  latestTime(p.UpdatedAt, now),
			Rev:             1,
		}
		applyPackageToClient(&c, p, entry, effStatus, now)
		ok, err := s.Store.CompareAndSwapClient(ctx, c, 0, false)
		if err != nil {
			return "", err
		}
		if ok {
			_ = s.Store.AppendClientHistory(ctx, store.ClientHistoryEvent{
				ID:         newID("ch"),
				BusinessID: p.BusinessID,
				ClientID:   c.ID,
				Action:     "synced_from_package",
				ActorID:    p.CreatedBy,
				ActorName:  p.CreatedByName,
				Summary:    fmt.Sprintf("Added from package %q", p.Name),
				CreatedAt:  now,
			})
			return c.ID, nil
		}
	}

	for attempt := 0; attempt < 8; attempt++ {
		cur, err := s.Store.GetClient(ctx, p.BusinessID, targetID)
		if err != nil {
			return "", err
		}
		if cur.Status == store.ClientStatusMerged && cur.MergedIntoID != "" {
			targetID = cur.MergedIntoID
			continue
		}
		if cur.Status == store.ClientStatusRemoved {
			return "", nil
		}
		next := cur
		changed := applyPackageToClient(&next, p, entry, effStatus, now)
		if !changed {
			return cur.ID, nil
		}
		next.Rev = cur.Rev + 1
		next.UpdatedAt = now
		ok, err := s.Store.CompareAndSwapClient(ctx, next, cur.Rev, true)
		if err != nil {
			return "", err
		}
		if ok {
			return next.ID, nil
		}
	}
	return targetID, fmt.Errorf("could not update client after concurrent writes")
}

func (s *Service) followMerged(ctx context.Context, bizID, clientID string) (store.Client, error) {
	curID := clientID
	for hop := 0; hop < 5; hop++ {
		c, err := s.Store.GetClient(ctx, bizID, curID)
		if err != nil {
			return store.Client{}, err
		}
		if c.Status == store.ClientStatusMerged && c.MergedIntoID != "" {
			curID = c.MergedIntoID
			continue
		}
		return c, nil
	}
	return store.Client{}, ErrNotFound
}

func applyPackageToClient(c *store.Client, p store.Package, entry PackageClientEntry, effStatus string, now time.Time) bool {
	changed := false
	if c.DisplayName == "" && strings.TrimSpace(entry.Name) != "" {
		c.DisplayName = strings.TrimSpace(entry.Name)
		c.NeedsName = false
		changed = true
	}
	if c.DisplayName == "" && !c.NeedsName {
		c.NeedsName = true
		changed = true
	}
	if c.EmailNormalized == "" && strings.TrimSpace(entry.Email) != "" {
		c.Email = strings.TrimSpace(entry.Email)
		c.EmailNormalized = NormalizeEmail(entry.Email)
		changed = true
	}
	if c.PhoneNormalized == "" && strings.TrimSpace(entry.Phone) != "" {
		c.Phone = strings.TrimSpace(entry.Phone)
		c.PhoneNormalized = NormalizePhone(entry.Phone)
		changed = true
	}

	idx := entry.ClientIndex
	if idx <= 0 {
		idx = 1
	}
	pkgTime := p.UpdatedAt
	if pkgTime.IsZero() {
		pkgTime = p.CreatedAt
	}
	if pkgTime.IsZero() {
		pkgTime = now
	}
	foundLink := false
	for i := range c.PackageLinks {
		if c.PackageLinks[i].PackageID == p.ID && c.PackageLinks[i].ClientIndex == idx {
			foundLink = true
			if c.PackageLinks[i].Status != effStatus || c.PackageLinks[i].PackageName != p.Name || !c.PackageLinks[i].UpdatedAt.Equal(pkgTime) {
				c.PackageLinks[i].Status = effStatus
				c.PackageLinks[i].PackageName = p.Name
				c.PackageLinks[i].UpdatedAt = pkgTime
				changed = true
			}
			break
		}
	}
	if !foundLink {
		c.PackageLinks = append(c.PackageLinks, store.ClientPackageLink{
			PackageID:   p.ID,
			PackageName: p.Name,
			ClientIndex: idx,
			Status:      effStatus,
			UpdatedAt:   pkgTime,
			LinkedAt:    now,
		})
		changed = true
	}
	if pkgTime.After(c.LastActivityAt) {
		c.LastActivityAt = pkgTime
		changed = true
	}

	// Gather client-filled answers ONLY once their part is submitted (never half-typed drafts).
	if !entry.Submitted || len(entry.Fields) == 0 {
		return changed
	}

	defByID := map[string]store.Field{}
	for _, fd := range entry.FieldDefs {
		defByID[fd.ID] = fd
	}
	keys := make([]string, 0, len(entry.Fields))
	for k := range entry.Fields {
		keys = append(keys, k)
	}
	sort.Strings(keys)

	recordedAt := now
	if p.ClientCompletedAt != nil && !p.ClientCompletedAt.IsZero() {
		recordedAt = p.ClientCompletedAt.UTC()
	}

	for _, fid := range keys {
		fv := entry.Fields[fid]
		val := strings.TrimSpace(fv.Value)
		if val == "" {
			continue
		}
		fd, hasDef := defByID[fid]
		label := fid
		fieldType := ""
		if hasDef {
			if strings.TrimSpace(fd.Label) != "" {
				label = strings.TrimSpace(fd.Label)
			}
			fieldType = fd.Type
			if strings.EqualFold(fd.Party, "company") {
				continue
			}
		}
		if IsExcludedFromGathering(fieldType, fid, label) {
			continue
		}
		key := SlugKey(label)
		if key == "detail" && fid != "" {
			key = SlugKey(fid)
		}
		dup := false
		for _, ef := range c.Fields {
			if ef.SourcePackageID == p.ID && ef.Key == key && ef.Value == val {
				dup = true
				break
			}
		}
		if dup {
			continue
		}
		for i := range c.Fields {
			if c.Fields[i].Key == key && c.Fields[i].Current {
				c.Fields[i].Current = false
			}
		}
		c.Fields = append(c.Fields, store.ClientField{
			ID:                newID("cf"),
			Key:               key,
			Label:             label,
			Value:             val,
			Sensitive:         IsSensitiveField(key, label, val),
			Current:           true,
			SourceKind:        store.ClientSourcePackage,
			SourcePackageID:   p.ID,
			SourcePackageName: p.Name,
			OriginClientID:    c.ID,
			RecordedAt:        recordedAt,
		})
		changed = true
	}
	return changed
}

func latestTime(a, b time.Time) time.Time {
	if a.After(b) {
		return a
	}
	return b
}

type SyncResult struct {
	Processed int  `json:"processed"`
	Remaining int  `json:"remaining"`
	Total     int  `json:"total"`
	Done      bool `json:"done"`
}

func (s *Service) SyncPackagesBatch(ctx context.Context, bizID string, offset, limit int) (SyncResult, error) {
	if limit <= 0 {
		limit = 50
	}
	if limit > 100 {
		limit = 100
	}
	if offset < 0 {
		offset = 0
	}
	pkgs, err := s.Store.ListPackages(ctx, bizID)
	if err != nil {
		return SyncResult{}, err
	}
	tmpls, err := s.Store.ListTemplates(ctx, bizID)
	if err != nil {
		return SyncResult{}, err
	}
	sort.Slice(pkgs, func(i, j int) bool {
		if pkgs[i].CreatedAt.Equal(pkgs[j].CreatedAt) {
			return pkgs[i].ID < pkgs[j].ID
		}
		return pkgs[i].CreatedAt.Before(pkgs[j].CreatedAt)
	})
	total := len(pkgs)
	if offset >= total {
		st := store.ClientSyncState{
			BusinessID:     bizID,
			LastSyncedAt:   s.now(),
			TotalPackages:  total,
			ProcessedCount: total,
			Done:           true,
		}
		_ = s.Store.PutClientSyncState(ctx, st)
		return SyncResult{Processed: total, Remaining: 0, Total: total, Done: true}, nil
	}
	end := offset + limit
	if end > total {
		end = total
	}
	for _, p := range pkgs[offset:end] {
		if _, err := s.GatherFromPackage(ctx, p, tmpls, nil); err != nil {
			return SyncResult{}, err
		}
	}
	remaining := total - end
	done := remaining == 0
	_ = s.Store.PutClientSyncState(ctx, store.ClientSyncState{
		BusinessID:     bizID,
		LastSyncedAt:   s.now(),
		TotalPackages:  total,
		ProcessedCount: end,
		Done:           done,
	})
	return SyncResult{Processed: end, Remaining: remaining, Total: total, Done: done}, nil
}

// --- Visibility & Role Helpers ---

func canManageLifecycle(role string) bool {
	return role == store.RoleAdmin || role == store.RoleManager
}

func canCreateClient(role string) bool {
	return role == store.RoleAdmin || role == store.RoleManager || role == store.RoleClerk
}

func canUndeleteClient(role string) bool {
	return role == store.RoleAdmin
}

func isOwnClient(actor store.Member, c store.Client) bool {
	return actor.UserID != "" && c.CreatedBy != "" && c.CreatedBy == actor.UserID
}

func canEditClient(actor store.Member, c store.Client) bool {
	switch actor.Role {
	case store.RoleAdmin, store.RoleManager:
		return true
	case store.RoleClerk:
		return isOwnClient(actor, c)
	default:
		return false
	}
}

func canDeleteClient(actor store.Member, c store.Client) bool {
	return canEditClient(actor, c)
}

func canMergeClients(actor store.Member, target, source store.Client) bool {
	switch actor.Role {
	case store.RoleAdmin, store.RoleManager:
		return true
	case store.RoleClerk:
		return isOwnClient(actor, target) && isOwnClient(actor, source)
	default:
		return false
	}
}

func canUndoMerge(actor store.Member, snap store.ClientMergeSnapshot) bool {
	switch actor.Role {
	case store.RoleAdmin, store.RoleManager:
		return true
	case store.RoleClerk:
		return isOwnClient(actor, snap.TargetBefore) && isOwnClient(actor, snap.SourceBefore)
	default:
		return false
	}
}

type visibilityScope struct {
	all         bool
	isAdmin     bool
	visiblePkgs map[string]store.Package
	allPkgs     map[string]store.Package
	actorID     string
}

func (s *Service) buildVisibility(ctx context.Context, actor store.Member) (visibilityScope, error) {
	pkgs, err := s.Store.ListPackages(ctx, actor.BusinessID)
	if err != nil {
		return visibilityScope{}, err
	}
	allPkgs := make(map[string]store.Package, len(pkgs))
	for _, p := range pkgs {
		allPkgs[p.ID] = p
	}
	if actor.Role != store.RoleClerk {
		return visibilityScope{
			all:         true,
			isAdmin:     actor.Role == store.RoleAdmin,
			visiblePkgs: allPkgs,
			allPkgs:     allPkgs,
			actorID:     actor.UserID,
		}, nil
	}
	tmpls, err := s.Store.ListTemplates(ctx, actor.BusinessID)
	if err != nil {
		return visibilityScope{}, err
	}
	vis := make(map[string]store.Package)
	for _, p := range pkgs {
		if business.CanViewPackage(actor, p, tmpls) {
			vis[p.ID] = p
		}
	}
	return visibilityScope{
		all:         false,
		isAdmin:     false,
		visiblePkgs: vis,
		allPkgs:     allPkgs,
		actorID:     actor.UserID,
	}, nil
}

// canSeeClient reports whether the actor may view or search this client record.
// All business roles (including Clerks) can view and search active clients so
// they can pick any client for a new package; package links and package-sourced
// fields remain scoped to packages the Clerk can view. Hidden (soft-deleted)
// clients are visible to Admins only so they can undelete them.
func (v visibilityScope) canSeeClient(c store.Client) bool {
	if c.Status == store.ClientStatusActive {
		return true
	}
	if c.Status == store.ClientStatusHidden {
		return v.isAdmin
	}
	return false
}

func (v visibilityScope) sanitizeClientForView(c store.Client, now time.Time) store.Client {
	out := MaskClientForResponse(c)
	out.NeedsName = strings.TrimSpace(out.DisplayName) == ""
	var links []store.ClientPackageLink
	for _, l := range out.PackageLinks {
		if !v.all {
			if _, ok := v.visiblePkgs[l.PackageID]; !ok {
				continue
			}
		}
		if live, ok := v.allPkgs[l.PackageID]; ok {
			l.Status = EffectivePackageStatus(live, now)
			l.PackageName = live.Name
			if !live.UpdatedAt.IsZero() {
				l.UpdatedAt = live.UpdatedAt
			}
		}
		links = append(links, l)
	}
	out.PackageLinks = links
	if !v.all && len(out.Fields) > 0 {
		var allowed []store.ClientField
		for _, f := range out.Fields {
			if f.SourcePackageID != "" {
				if _, ok := v.visiblePkgs[f.SourcePackageID]; !ok {
					continue
				}
			}
			allowed = append(allowed, f)
		}
		out.Fields = allowed
	}
	return out
}

// --- List & Search ---

type ListQuery struct {
	Q      string
	Status string
	Kind   string
	Tag    string
	Limit  int
	Cursor string
	UseAI  bool
}

type ListResult struct {
	Clients     []store.Client `json:"clients"`
	NextCursor  string         `json:"nextCursor,omitempty"`
	AIStatus    string         `json:"aiStatus,omitempty"`
	AIMessage   string         `json:"aiMessage,omitempty"`
	SyncPending bool           `json:"syncPending"`
	HiddenCount int            `json:"hiddenCount,omitempty"`
}

func (s *Service) List(ctx context.Context, actor store.Member, q ListQuery) (ListResult, error) {
	if q.Limit <= 0 {
		q.Limit = 25
	}
	if q.Limit > 100 {
		q.Limit = 100
	}
	vis, err := s.buildVisibility(ctx, actor)
	if err != nil {
		return ListResult{}, err
	}
	syncState, hasSync, err := s.Store.GetClientSyncState(ctx, actor.BusinessID)
	if err != nil {
		return ListResult{}, err
	}
	syncPending := len(vis.allPkgs) > 0 && (!hasSync || !syncState.Done)

	now := s.now()
	trimmedQ := strings.TrimSpace(q.Q)
	statusFilter := strings.ToLower(strings.TrimSpace(q.Status))
	kindFilter := strings.ToLower(strings.TrimSpace(q.Kind))
	tagFilter := strings.ToLower(strings.TrimSpace(q.Tag))

	hiddenCount := 0
	if actor.Role == store.RoleAdmin {
		if hiddenList, herr := s.Store.ListHiddenClients(ctx, actor.BusinessID); herr == nil {
			hiddenCount = len(hiddenList)
			if statusFilter == "hidden" {
				var matched []store.Client
				for _, c := range hiddenList {
					san := vis.sanitizeClientForView(c, now)
					if matchesFilters(san, trimmedQ, "", kindFilter, tagFilter) {
						matched = append(matched, san)
					}
				}
				if len(matched) > q.Limit {
					matched = matched[:q.Limit]
				}
				if matched == nil {
					matched = []store.Client{}
				}
				return ListResult{Clients: matched, SyncPending: syncPending, HiddenCount: hiddenCount}, nil
			}
		}
	} else if statusFilter == "hidden" {
		return ListResult{}, ErrForbidden
	}

	if trimmedQ == "" && statusFilter == "" && kindFilter == "" && tagFilter == "" && !q.UseAI {
		res, err := s.listUnfilteredPage(ctx, actor.BusinessID, vis, q.Limit, q.Cursor, syncPending, now)
		res.HiddenCount = hiddenCount
		return res, err
	}

	if trimmedQ != "" && statusFilter == "" && kindFilter == "" && tagFilter == "" && !q.UseAI {
		if strings.Contains(trimmedQ, "@") && !strings.Contains(trimmedQ, " ") {
			exact, err := s.Store.FindClientsByEmail(ctx, actor.BusinessID, NormalizeEmail(trimmedQ))
			if err == nil && len(exact) > 0 {
				var out []store.Client
				for _, c := range exact {
					if vis.canSeeClient(c) {
						out = append(out, vis.sanitizeClientForView(c, now))
					}
				}
				if len(out) > 0 {
					return ListResult{Clients: out, SyncPending: syncPending, HiddenCount: hiddenCount}, nil
				}
			}
		}
		if looksLikePhoneQuery(trimmedQ) {
			exact, err := s.Store.FindClientsByPhone(ctx, actor.BusinessID, NormalizePhone(trimmedQ))
			if err == nil && len(exact) > 0 {
				var out []store.Client
				for _, c := range exact {
					if vis.canSeeClient(c) {
						out = append(out, vis.sanitizeClientForView(c, now))
					}
				}
				if len(out) > 0 {
					return ListResult{Clients: out, SyncPending: syncPending, HiddenCount: hiddenCount}, nil
				}
			}
		}
	}

	inferredStatus, remainingQ := parsePlainLanguageIntent(trimmedQ)
	if statusFilter == "" && inferredStatus != "" {
		statusFilter = inferredStatus
	}

	candidates, nextCursor, err := s.collectVisibleForFilter(ctx, actor.BusinessID, vis, q.Cursor, 2000, now)
	if err != nil {
		return ListResult{}, err
	}

	var matched []store.Client
	for _, c := range candidates {
		if matchesFilters(c, remainingQ, statusFilter, kindFilter, tagFilter) {
			matched = append(matched, c)
		}
	}

	res := ListResult{SyncPending: syncPending, HiddenCount: hiddenCount}

	if len(matched) > 0 || !q.UseAI || trimmedQ == "" {
		if len(matched) > q.Limit {
			matched = matched[:q.Limit]
		} else if len(matched) == 0 {
			matched = []store.Client{}
		}
		res.Clients = matched
		if len(matched) >= q.Limit && nextCursor != "" {
			res.NextCursor = nextCursor
		}
		return res, nil
	}

	enabled, cerr := s.clientsAIEnabled(ctx, actor.BusinessID)
	if cerr != nil {
		return ListResult{}, cerr
	}
	if !enabled {
		res.Clients = []store.Client{}
		res.AIStatus = "opt_in_required"
		res.AIMessage = clientsAIOffMessage(actor.Role)
		return res, nil
	}

	if s.AI == nil || !s.AI.Configured() {
		res.Clients = []store.Client{}
		res.AIStatus = "not_configured"
		res.AIMessage = "AI search is not turned on right now. Try searching by name, email, phone, tag or status."
		return res, nil
	}

	aiMatches, status, msg, unmetSum, err := s.AI.SearchClients(ctx, actor.BusinessID, trimmedQ, candidates)
	if err != nil {
		res.Clients = []store.Client{}
		res.AIStatus = "error"
		res.AIMessage = "AI search could not run right now. Standard search still works."
		return res, nil
	}
	res.AIStatus = status
	res.AIMessage = msg
	if unmetSum != "" {
		_ = s.Store.RecordFeatureRequest(ctx, "clients-ai", unmetSum, s.now())
	} else if askLooksLikeClientsCapability(trimmedQ) && len(aiMatches) == 0 {
		res.AIMessage = strings.TrimSpace(msg + " Signing.co.za is AI driven, so we move quickly and will add this for you.")
		_ = s.Store.RecordFeatureRequest(ctx, "clients-ai", ask.CapabilitySummary(ask.Redact(trimmedQ)), s.now())
	}
	if len(aiMatches) > q.Limit {
		aiMatches = aiMatches[:q.Limit]
	}
	if aiMatches == nil {
		aiMatches = []store.Client{}
	}
	res.Clients = aiMatches
	return res, nil
}

func (s *Service) listUnfilteredPage(
	ctx context.Context,
	bizID string,
	vis visibilityScope,
	limit int,
	cursor string,
	syncPending bool,
	now time.Time,
) (ListResult, error) {
	out := make([]store.Client, 0, limit)
	cur := cursor
	for round := 0; round < 10 && len(out) < limit; round++ {
		page, err := s.Store.ListClientsPage(ctx, bizID, limit, cur)
		if err != nil {
			return ListResult{}, err
		}
		for _, c := range page.Items {
			if !vis.canSeeClient(c) {
				continue
			}
			out = append(out, vis.sanitizeClientForView(c, now))
			if len(out) == limit {
				break
			}
		}
		cur = page.NextCursor
		if cur == "" {
			break
		}
	}
	return ListResult{
		Clients:     out,
		NextCursor:  cur,
		SyncPending: syncPending,
	}, nil
}

func (s *Service) collectVisibleForFilter(
	ctx context.Context,
	bizID string,
	vis visibilityScope,
	startCursor string,
	maxScan int,
	now time.Time,
) ([]store.Client, string, error) {
	var out []store.Client
	cur := startCursor
	scanned := 0
	for scanned < maxScan {
		page, err := s.Store.ListClientsPage(ctx, bizID, 200, cur)
		if err != nil {
			return nil, "", err
		}
		scanned += len(page.Items)
		for _, c := range page.Items {
			if vis.canSeeClient(c) {
				out = append(out, vis.sanitizeClientForView(c, now))
			}
		}
		cur = page.NextCursor
		if cur == "" {
			break
		}
	}
	return out, cur, nil
}

func looksLikePhoneQuery(q string) bool {
	digits := onlyDigits(q)
	if len(digits) < 7 || len(digits) > 15 {
		return false
	}
	for _, r := range q {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') {
			return false
		}
	}
	return true
}

func parsePlainLanguageIntent(q string) (status string, remaining string) {
	low := strings.ToLower(strings.TrimSpace(q))
	if low == "" {
		return "", ""
	}
	switch {
	case strings.Contains(low, "haven't signed") || strings.Contains(low, "have not signed") || strings.Contains(low, "not signed") || strings.Contains(low, "unsigned") || strings.Contains(low, "waiting to sign"):
		return "unsigned", ""
	case low == "signed" || low == "clients who signed" || low == "completed":
		return "signed", ""
	case low == "declined" || low == "clients who declined":
		return "declined", ""
	case low == "expired" || low == "expired links" || low == "clients with expired links":
		return "expired", ""
	case low == "trash" || low == "in trash":
		return "trash", ""
	case low == "waiting for company" || low == "pending review" || low == "countersign":
		return "pending_review", ""
	case low == "needs name" || low == "missing name" || low == "no name":
		return "needs_name", ""
	}
	return "", q
}

func matchesFilters(c store.Client, q, status, kind, tag string) bool {
	if kind != "" && !strings.EqualFold(c.Kind, kind) {
		return false
	}
	if tag != "" {
		hasTag := false
		for _, t := range c.Tags {
			if strings.EqualFold(strings.TrimSpace(t), tag) {
				hasTag = true
				break
			}
		}
		if !hasTag {
			return false
		}
	}
	if status == "needs_name" {
		if !c.NeedsName && strings.TrimSpace(c.DisplayName) != "" {
			return false
		}
	} else if status != "" {
		hasStatus := false
		for _, l := range c.PackageLinks {
			switch status {
			case "unsigned":
				if l.Status == "sent" || l.Status == "half-signed" || l.Status == "draft" {
					hasStatus = true
				}
			default:
				if strings.EqualFold(l.Status, status) {
					hasStatus = true
				}
			}
		}
		if !hasStatus {
			return false
		}
	}
	if q == "" {
		return true
	}
	needle := strings.ToLower(strings.TrimSpace(q))
	if strings.Contains(strings.ToLower(c.DisplayName), needle) ||
		strings.Contains(strings.ToLower(c.Email), needle) ||
		strings.Contains(strings.ToLower(c.Phone), needle) ||
		strings.Contains(strings.ToLower(c.PhoneNormalized), needle) ||
		strings.Contains(strings.ToLower(c.CompanyName), needle) ||
		strings.Contains(strings.ToLower(c.Notes), needle) {
		return true
	}
	for _, t := range c.Tags {
		if strings.Contains(strings.ToLower(t), needle) {
			return true
		}
	}
	for _, ct := range c.Contacts {
		if strings.Contains(strings.ToLower(ct.Name), needle) || strings.Contains(strings.ToLower(ct.Email), needle) {
			return true
		}
	}
	for _, l := range c.PackageLinks {
		if strings.Contains(strings.ToLower(l.PackageName), needle) {
			return true
		}
	}
	for _, f := range c.Fields {
		if f.Sensitive || f.Masked {
			continue
		}
		if strings.Contains(strings.ToLower(f.Label), needle) || strings.Contains(strings.ToLower(f.Value), needle) {
			return true
		}
	}
	return false
}

// --- Detail, Create, Update, Reveal ---

type DetailResult struct {
	Client  store.Client               `json:"client"`
	History []store.ClientHistoryEvent `json:"history"`
}

func (s *Service) Get(ctx context.Context, actor store.Member, clientID string) (DetailResult, error) {
	c, err := s.Store.GetClient(ctx, actor.BusinessID, clientID)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return DetailResult{}, ErrNotFound
		}
		return DetailResult{}, err
	}
	if c.Status == store.ClientStatusMerged && c.MergedIntoID != "" {
		c, err = s.followMerged(ctx, actor.BusinessID, c.MergedIntoID)
		if err != nil {
			return DetailResult{}, ErrNotFound
		}
	}
	vis, err := s.buildVisibility(ctx, actor)
	if err != nil {
		return DetailResult{}, err
	}
	if !vis.canSeeClient(c) {
		return DetailResult{}, ErrNotFound
	}
	hist, err := s.Store.ListClientHistory(ctx, actor.BusinessID, c.ID, 50)
	if err != nil {
		return DetailResult{}, err
	}
	if hist == nil {
		hist = []store.ClientHistoryEvent{}
	}
	return DetailResult{
		Client:  vis.sanitizeClientForView(c, s.now()),
		History: hist,
	}, nil
}

type FieldInput struct {
	Key       string `json:"key,omitempty"`
	Label     string `json:"label"`
	Value     string `json:"value"`
	Sensitive *bool  `json:"sensitive,omitempty"`
}

type CreateInput struct {
	Kind        string                `json:"kind"`
	DisplayName string                `json:"displayName"`
	Email       string                `json:"email"`
	Phone       string                `json:"phone"`
	CompanyName string                `json:"companyName"`
	Contacts    []store.ClientContact `json:"contacts"`
	Tags        []string              `json:"tags"`
	Notes       string                `json:"notes"`
	Fields      []FieldInput          `json:"fields"`
}

func (s *Service) Create(ctx context.Context, actor store.Member, in CreateInput) (store.Client, error) {
	if !canCreateClient(actor.Role) {
		return store.Client{}, ErrForbidden
	}
	name := strings.TrimSpace(in.DisplayName)
	if name == "" {
		return store.Client{}, fmt.Errorf("%w: enter a client name", ErrBadInput)
	}
	kind := strings.ToLower(strings.TrimSpace(in.Kind))
	if kind != store.ClientKindCompany {
		kind = store.ClientKindPerson
	}
	now := s.now()
	cid := newID("cli")
	c := store.Client{
		ID:              cid,
		BusinessID:      actor.BusinessID,
		Kind:            kind,
		Status:          store.ClientStatusActive,
		DisplayName:     name,
		NeedsName:       false,
		Email:           strings.TrimSpace(in.Email),
		EmailNormalized: NormalizeEmail(in.Email),
		Phone:           strings.TrimSpace(in.Phone),
		PhoneNormalized: NormalizePhone(in.Phone),
		CompanyName:     strings.TrimSpace(in.CompanyName),
		Contacts:        cleanContacts(in.Contacts, cid),
		Tags:            cleanTags(in.Tags),
		Notes:           strings.TrimSpace(in.Notes),
		CreatedBy:       actor.UserID,
		CreatedByName:   actor.Name,
		CreatedAt:       now,
		UpdatedAt:       now,
		LastActivityAt:  now,
		Rev:             1,
	}
	for _, fi := range in.Fields {
		lbl := strings.TrimSpace(fi.Label)
		val := strings.TrimSpace(fi.Value)
		if lbl == "" || val == "" {
			continue
		}
		key := SlugKey(fi.Key)
		if strings.TrimSpace(fi.Key) == "" {
			key = SlugKey(lbl)
		}
		sens := IsSensitiveField(key, lbl, val)
		if fi.Sensitive != nil && *fi.Sensitive {
			sens = true
		}
		c.Fields = append(c.Fields, store.ClientField{
			ID:              newID("cf"),
			Key:             key,
			Label:           lbl,
			Value:           val,
			Sensitive:       sens,
			Current:         true,
			SourceKind:      store.ClientSourceManual,
			SourceActorID:   actor.UserID,
			SourceActorName: actor.Name,
			OriginClientID:  cid,
			RecordedAt:      now,
		})
	}
	if err := s.Store.PutClient(ctx, c); err != nil {
		return store.Client{}, err
	}
	_ = s.Store.AppendClientHistory(ctx, store.ClientHistoryEvent{
		ID:         newID("ch"),
		BusinessID: actor.BusinessID,
		ClientID:   c.ID,
		Action:     "created",
		ActorID:    actor.UserID,
		ActorName:  actor.Name,
		ActorRole:  actor.Role,
		Summary:    "Client record created manually",
		CreatedAt:  now,
	})
	return MaskClientForResponse(c), nil
}

type UpdateInput struct {
	Kind        *string                `json:"kind,omitempty"`
	DisplayName *string                `json:"displayName,omitempty"`
	Email       *string                `json:"email,omitempty"`
	Phone       *string                `json:"phone,omitempty"`
	CompanyName *string                `json:"companyName,omitempty"`
	Contacts    *[]store.ClientContact `json:"contacts,omitempty"`
	Tags        *[]string              `json:"tags,omitempty"`
	Notes       *string                `json:"notes,omitempty"`
	AddFields   []FieldInput           `json:"addFields,omitempty"`
	SourceKind  string                 `json:"sourceKind,omitempty"`
}

func (s *Service) Update(ctx context.Context, actor store.Member, clientID string, in UpdateInput) (store.Client, error) {
	if !canCreateClient(actor.Role) {
		return store.Client{}, ErrForbidden
	}
	vis, err := s.buildVisibility(ctx, actor)
	if err != nil {
		return store.Client{}, err
	}
	now := s.now()
	srcKind := store.ClientSourceManual
	histAction := "edited"
	if in.SourceKind == store.ClientSourceAIApproved {
		srcKind = store.ClientSourceAIApproved
		histAction = "ai_suggestion_applied"
	}

	for attempt := 0; attempt < 6; attempt++ {
		cur, err := s.Store.GetClient(ctx, actor.BusinessID, clientID)
		if err != nil {
			if errors.Is(err, store.ErrNotFound) {
				return store.Client{}, ErrNotFound
			}
			return store.Client{}, err
		}
		if cur.Status != store.ClientStatusActive {
			return store.Client{}, ErrNotFound
		}
		if !canEditClient(actor, cur) {
			return store.Client{}, ErrForbidden
		}
		next := cur
		var changes []string

		if in.Kind != nil {
			k := strings.ToLower(strings.TrimSpace(*in.Kind))
			if k == store.ClientKindPerson || k == store.ClientKindCompany {
				next.Kind = k
				changes = append(changes, "kind")
			}
		}
		if in.DisplayName != nil {
			n := strings.TrimSpace(*in.DisplayName)
			if n == "" {
				return store.Client{}, fmt.Errorf("%w: client name cannot be empty", ErrBadInput)
			}
			if n != cur.DisplayName {
				if cur.DisplayName != "" {
					next.Fields = append(next.Fields, store.ClientField{
						ID:              newID("cf"),
						Key:             "previous_name",
						Label:           "Previous name",
						Value:           cur.DisplayName,
						Current:         false,
						SourceKind:      srcKind,
						SourceActorID:   actor.UserID,
						SourceActorName: actor.Name,
						OriginClientID:  cur.ID,
						RecordedAt:      now,
					})
				}
				next.DisplayName = n
				next.NeedsName = false
				changes = append(changes, "name")
			}
		}
		if in.Email != nil {
			em := strings.TrimSpace(*in.Email)
			if em != cur.Email {
				next.Email = em
				next.EmailNormalized = NormalizeEmail(em)
				changes = append(changes, "email")
			}
		}
		if in.Phone != nil {
			ph := strings.TrimSpace(*in.Phone)
			if ph != cur.Phone {
				next.Phone = ph
				next.PhoneNormalized = NormalizePhone(ph)
				changes = append(changes, "phone")
			}
		}
		if in.CompanyName != nil {
			next.CompanyName = strings.TrimSpace(*in.CompanyName)
			changes = append(changes, "company")
		}
		if in.Contacts != nil {
			next.Contacts = cleanContacts(*in.Contacts, cur.ID)
			changes = append(changes, "contacts")
		}
		if in.Tags != nil {
			next.Tags = cleanTags(*in.Tags)
			changes = append(changes, "tags")
		}
		if in.Notes != nil {
			next.Notes = strings.TrimSpace(*in.Notes)
			changes = append(changes, "notes")
		}
		for _, fi := range in.AddFields {
			lbl := strings.TrimSpace(fi.Label)
			val := strings.TrimSpace(fi.Value)
			if lbl == "" || val == "" {
				continue
			}
			key := SlugKey(fi.Key)
			if strings.TrimSpace(fi.Key) == "" {
				key = SlugKey(lbl)
			}
			for i := range next.Fields {
				if next.Fields[i].Key == key && next.Fields[i].Current {
					next.Fields[i].Current = false
				}
			}
			sens := IsSensitiveField(key, lbl, val)
			if fi.Sensitive != nil && *fi.Sensitive {
				sens = true
			}
			next.Fields = append(next.Fields, store.ClientField{
				ID:              newID("cf"),
				Key:             key,
				Label:           lbl,
				Value:           val,
				Sensitive:       sens,
				Current:         true,
				SourceKind:      srcKind,
				SourceActorID:   actor.UserID,
				SourceActorName: actor.Name,
				OriginClientID:  cur.ID,
				RecordedAt:      now,
			})
			changes = append(changes, "field:"+lbl)
		}

		next.Rev = cur.Rev + 1
		next.UpdatedAt = now
		next.LastActivityAt = now
		ok, err := s.Store.CompareAndSwapClient(ctx, next, cur.Rev, true)
		if err != nil {
			return store.Client{}, err
		}
		if ok {
			summary := "Updated client details"
			if len(changes) > 0 {
				summary = "Updated: " + strings.Join(changes, ", ")
			}
			_ = s.Store.AppendClientHistory(ctx, store.ClientHistoryEvent{
				ID:         newID("ch"),
				BusinessID: actor.BusinessID,
				ClientID:   next.ID,
				Action:     histAction,
				ActorID:    actor.UserID,
				ActorName:  actor.Name,
				ActorRole:  actor.Role,
				Summary:    summary,
				CreatedAt:  now,
			})
			return vis.sanitizeClientForView(next, now), nil
		}
	}
	return store.Client{}, fmt.Errorf("client changed concurrently; please try again")
}

func (s *Service) RevealField(ctx context.Context, actor store.Member, clientID, fieldID string) (string, string, error) {
	c, err := s.Store.GetClient(ctx, actor.BusinessID, clientID)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return "", "", ErrNotFound
		}
		return "", "", err
	}
	vis, err := s.buildVisibility(ctx, actor)
	if err != nil {
		return "", "", err
	}
	if !vis.canSeeClient(c) {
		return "", "", ErrNotFound
	}
	for _, f := range c.Fields {
		if f.ID != fieldID {
			continue
		}
		if !vis.all && f.SourcePackageID != "" {
			if _, ok := vis.visiblePkgs[f.SourcePackageID]; !ok {
				return "", "", ErrNotFound
			}
		}
		_ = s.Store.AppendClientHistory(ctx, store.ClientHistoryEvent{
			ID:         newID("ch"),
			BusinessID: actor.BusinessID,
			ClientID:   c.ID,
			Action:     "unmasked_sensitive",
			ActorID:    actor.UserID,
			ActorName:  actor.Name,
			ActorRole:  actor.Role,
			FieldLabel: f.Label,
			Summary:    fmt.Sprintf("Viewed masked value for %s", f.Label),
			CreatedAt:  s.now(),
		})
		return f.Label, f.Value, nil
	}
	return "", "", ErrNotFound
}

// --- Merge & Undo Merge (Admin, Manager, or Clerk for own clients) ---

func (s *Service) Merge(ctx context.Context, actor store.Member, targetID, sourceID string) (store.Client, store.ClientMergeSnapshot, error) {
	if !canCreateClient(actor.Role) {
		return store.Client{}, store.ClientMergeSnapshot{}, ErrForbidden
	}
	if targetID == "" || sourceID == "" || targetID == sourceID {
		return store.Client{}, store.ClientMergeSnapshot{}, fmt.Errorf("%w: choose two different clients to merge", ErrBadInput)
	}
	target, err := s.Store.GetClient(ctx, actor.BusinessID, targetID)
	if err != nil || target.Status != store.ClientStatusActive {
		return store.Client{}, store.ClientMergeSnapshot{}, ErrNotFound
	}
	source, err := s.Store.GetClient(ctx, actor.BusinessID, sourceID)
	if err != nil || source.Status != store.ClientStatusActive {
		return store.Client{}, store.ClientMergeSnapshot{}, ErrNotFound
	}
	if !canMergeClients(actor, target, source) {
		return store.Client{}, store.ClientMergeSnapshot{}, ErrForbidden
	}
	now := s.now()
	mergeID := newID("mrg")
	snap := store.ClientMergeSnapshot{
		ID:             mergeID,
		BusinessID:     actor.BusinessID,
		TargetClientID: target.ID,
		SourceClientID: source.ID,
		TargetBefore:   target,
		SourceBefore:   source,
		ActorID:        actor.UserID,
		ActorName:      actor.Name,
		CreatedAt:      now,
	}
	if err := s.Store.PutClientMerge(ctx, snap); err != nil {
		return store.Client{}, store.ClientMergeSnapshot{}, err
	}

	merged := target
	if merged.DisplayName == "" && source.DisplayName != "" {
		merged.DisplayName = source.DisplayName
		merged.NeedsName = false
	}
	if merged.Email == "" && source.Email != "" {
		merged.Email = source.Email
		merged.EmailNormalized = source.EmailNormalized
	} else if source.Email != "" && !strings.EqualFold(source.EmailNormalized, merged.EmailNormalized) {
		merged.Fields = append(merged.Fields, store.ClientField{
			ID: newID("cf"), Key: "alternate_email", Label: "Alternate email",
			Value: source.Email, Current: true, SourceKind: store.ClientSourceManual,
			SourceActorID: actor.UserID, SourceActorName: actor.Name, OriginClientID: source.ID, RecordedAt: now,
		})
	}
	if merged.Phone == "" && source.Phone != "" {
		merged.Phone = source.Phone
		merged.PhoneNormalized = source.PhoneNormalized
	} else if source.Phone != "" && source.PhoneNormalized != merged.PhoneNormalized {
		merged.Fields = append(merged.Fields, store.ClientField{
			ID: newID("cf"), Key: "alternate_phone", Label: "Alternate phone",
			Value: source.Phone, Current: true, SourceKind: store.ClientSourceManual,
			SourceActorID: actor.UserID, SourceActorName: actor.Name, OriginClientID: source.ID, RecordedAt: now,
		})
	}
	if source.DisplayName != "" && !strings.EqualFold(source.DisplayName, merged.DisplayName) {
		merged.Fields = append(merged.Fields, store.ClientField{
			ID: newID("cf"), Key: "merged_name", Label: "Merged name",
			Value: source.DisplayName, Current: false, SourceKind: store.ClientSourceManual,
			SourceActorID: actor.UserID, SourceActorName: actor.Name, OriginClientID: source.ID, RecordedAt: now,
		})
	}
	if merged.CompanyName == "" && source.CompanyName != "" {
		merged.CompanyName = source.CompanyName
	}
	if source.Notes != "" {
		if merged.Notes == "" {
			merged.Notes = source.Notes
		} else if !strings.Contains(merged.Notes, source.Notes) {
			merged.Notes = merged.Notes + "\n\n" + source.Notes
		}
	}
	merged.Tags = cleanTags(append(append([]string(nil), merged.Tags...), source.Tags...))
	merged.Contacts = mergeContacts(merged.Contacts, source.Contacts, source.ID)
	merged.Fields = mergeFields(merged.Fields, source.Fields, source.ID)
	merged.PackageLinks = mergePackageLinks(merged.PackageLinks, source.PackageLinks)
	merged.Merges = append(merged.Merges, store.ClientMergeRef{
		MergeID:        mergeID,
		SourceClientID: source.ID,
		SourceName:     source.DisplayName,
		MergedBy:       actor.UserID,
		MergedByName:   actor.Name,
		MergedAt:       now,
	})
	merged.LastActivityAt = latestTime(merged.LastActivityAt, source.LastActivityAt)
	merged.UpdatedAt = now
	merged.Rev = target.Rev + 1

	sourceAfter := source
	sourceAfter.Status = store.ClientStatusMerged
	sourceAfter.MergedIntoID = target.ID
	sourceAfter.UpdatedAt = now
	sourceAfter.Rev = source.Rev + 1

	if err := s.Store.PutClient(ctx, merged); err != nil {
		return store.Client{}, store.ClientMergeSnapshot{}, err
	}
	if err := s.Store.PutClient(ctx, sourceAfter); err != nil {
		return store.Client{}, store.ClientMergeSnapshot{}, err
	}
	_ = s.Store.AppendClientHistory(ctx, store.ClientHistoryEvent{
		ID:         newID("ch"),
		BusinessID: actor.BusinessID,
		ClientID:   merged.ID,
		Action:     "merged",
		ActorID:    actor.UserID,
		ActorName:  actor.Name,
		ActorRole:  actor.Role,
		Summary:    fmt.Sprintf("Merged %q (%s) into this client", source.DisplayName, source.ID),
		CreatedAt:  now,
	})
	return MaskClientForResponse(merged), snap, nil
}

func (s *Service) UndoMerge(ctx context.Context, actor store.Member, targetID, mergeID string) (store.Client, store.Client, error) {
	if !canCreateClient(actor.Role) {
		return store.Client{}, store.Client{}, ErrForbidden
	}
	snap, err := s.Store.GetClientMerge(ctx, actor.BusinessID, mergeID)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return store.Client{}, store.Client{}, ErrNotFound
		}
		return store.Client{}, store.Client{}, err
	}
	if snap.TargetClientID != targetID {
		return store.Client{}, store.Client{}, ErrNotFound
	}
	if !canUndoMerge(actor, snap) {
		return store.Client{}, store.Client{}, ErrForbidden
	}
	if snap.Removed {
		return store.Client{}, store.Client{}, fmt.Errorf("%w: cannot undo this merge because one of the client records was removed under POPIA", ErrBadInput)
	}
	if snap.Undone {
		return store.Client{}, store.Client{}, fmt.Errorf("%w: this merge was already undone", ErrBadInput)
	}
	curTarget, err := s.Store.GetClient(ctx, actor.BusinessID, targetID)
	if err != nil || curTarget.Status == store.ClientStatusRemoved {
		return store.Client{}, store.Client{}, ErrNotFound
	}
	curSource, err := s.Store.GetClient(ctx, actor.BusinessID, snap.SourceClientID)
	if err == nil && curSource.Status == store.ClientStatusRemoved {
		return store.Client{}, store.Client{}, fmt.Errorf("%w: cannot undo this merge because the merged client was removed under POPIA", ErrBadInput)
	}
	now := s.now()

	restoredTarget := snap.TargetBefore
	knownPre := map[string]bool{}
	for _, l := range snap.TargetBefore.PackageLinks {
		knownPre[l.PackageID] = true
	}
	for _, l := range snap.SourceBefore.PackageLinks {
		knownPre[l.PackageID] = true
	}
	for _, l := range curTarget.PackageLinks {
		if !knownPre[l.PackageID] {
			restoredTarget.PackageLinks = append(restoredTarget.PackageLinks, l)
		}
	}
	restoredTarget.Rev = curTarget.Rev + 1
	restoredTarget.UpdatedAt = now
	for i := range restoredTarget.Merges {
		if restoredTarget.Merges[i].MergeID == mergeID {
			restoredTarget.Merges[i].Undone = true
			restoredTarget.Merges[i].UndoneAt = &now
		}
	}

	restoredSource := snap.SourceBefore
	restoredSource.Status = store.ClientStatusActive
	restoredSource.MergedIntoID = ""
	restoredSource.Rev = curSource.Rev + 1
	restoredSource.UpdatedAt = now

	snap.Undone = true
	snap.UndoneAt = &now

	if err := s.Store.PutClient(ctx, restoredTarget); err != nil {
		return store.Client{}, store.Client{}, err
	}
	if err := s.Store.PutClient(ctx, restoredSource); err != nil {
		return store.Client{}, store.Client{}, err
	}
	if err := s.Store.PutClientMerge(ctx, snap); err != nil {
		return store.Client{}, store.Client{}, err
	}
	s.rememberUndoneMerge(ctx, actor.BusinessID, restoredTarget.ID, restoredSource.ID)
	_ = s.Store.AppendClientHistory(ctx, store.ClientHistoryEvent{
		ID:         newID("ch"),
		BusinessID: actor.BusinessID,
		ClientID:   restoredTarget.ID,
		Action:     "merge_undone",
		ActorID:    actor.UserID,
		ActorName:  actor.Name,
		ActorRole:  actor.Role,
		Summary:    fmt.Sprintf("Undid merge of %q (%s)", restoredSource.DisplayName, restoredSource.ID),
		CreatedAt:  now,
	})
	return MaskClientForResponse(restoredTarget), MaskClientForResponse(restoredSource), nil
}

// --- Soft Delete (Hide) & Admin Undelete ---

// Hide soft-deletes an active client record so it is removed from active views
// without destroying its data. Admins can restore it with Undelete.
// Admin and Manager may hide any active client; Clerk may hide only clients
// they created; Filer is forbidden.
func (s *Service) Hide(ctx context.Context, actor store.Member, clientID string) (store.Client, error) {
	if !canCreateClient(actor.Role) {
		return store.Client{}, ErrForbidden
	}
	now := s.now()
	for attempt := 0; attempt < 6; attempt++ {
		cur, err := s.Store.GetClient(ctx, actor.BusinessID, clientID)
		if err != nil {
			if errors.Is(err, store.ErrNotFound) {
				return store.Client{}, ErrNotFound
			}
			return store.Client{}, err
		}
		if cur.Status != store.ClientStatusActive {
			return store.Client{}, ErrNotFound
		}
		if !canDeleteClient(actor, cur) {
			return store.Client{}, ErrForbidden
		}
		next := cur
		next.Status = store.ClientStatusHidden
		t := now
		next.HiddenAt = &t
		next.HiddenBy = actor.UserID
		next.HiddenByName = actor.Name
		next.HiddenByRole = actor.Role
		next.UpdatedAt = now
		next.Rev = cur.Rev + 1
		ok, err := s.Store.CompareAndSwapClient(ctx, next, cur.Rev, true)
		if err != nil {
			return store.Client{}, err
		}
		if ok {
			_ = s.Store.AppendClientHistory(ctx, store.ClientHistoryEvent{
				ID:         newID("ch"),
				BusinessID: actor.BusinessID,
				ClientID:   next.ID,
				Action:     "deleted",
				ActorID:    actor.UserID,
				ActorName:  actor.Name,
				ActorRole:  actor.Role,
				Summary:    "Deleted (hidden) client record",
				CreatedAt:  now,
			})
			return MaskClientForResponse(next), nil
		}
	}
	return store.Client{}, fmt.Errorf("client changed concurrently; please try again")
}

// Undelete restores a soft-deleted (hidden) client record back to active.
// Admin only.
func (s *Service) Undelete(ctx context.Context, actor store.Member, clientID string) (store.Client, error) {
	if !canUndeleteClient(actor.Role) {
		return store.Client{}, ErrForbidden
	}
	now := s.now()
	for attempt := 0; attempt < 6; attempt++ {
		cur, err := s.Store.GetClient(ctx, actor.BusinessID, clientID)
		if err != nil {
			if errors.Is(err, store.ErrNotFound) {
				return store.Client{}, ErrNotFound
			}
			return store.Client{}, err
		}
		if cur.Status != store.ClientStatusHidden {
			return store.Client{}, ErrNotFound
		}
		next := cur
		next.Status = store.ClientStatusActive
		next.HiddenAt = nil
		next.HiddenBy = ""
		next.HiddenByName = ""
		next.HiddenByRole = ""
		next.UpdatedAt = now
		next.Rev = cur.Rev + 1
		ok, err := s.Store.CompareAndSwapClient(ctx, next, cur.Rev, true)
		if err != nil {
			return store.Client{}, err
		}
		if ok {
			_ = s.Store.AppendClientHistory(ctx, store.ClientHistoryEvent{
				ID:         newID("ch"),
				BusinessID: actor.BusinessID,
				ClientID:   next.ID,
				Action:     "undeleted",
				ActorID:    actor.UserID,
				ActorName:  actor.Name,
				ActorRole:  actor.Role,
				Summary:    "Restored hidden client record",
				CreatedAt:  now,
			})
			return MaskClientForResponse(next), nil
		}
	}
	return store.Client{}, fmt.Errorf("client changed concurrently; please try again")
}

// --- POPIA Export & Thorough Removal (Admin / Manager only) ---

type ExportPayload struct {
	ExportedAt time.Time                  `json:"exportedAt"`
	ExportedBy string                     `json:"exportedBy"`
	Notice     string                     `json:"notice"`
	Client     store.Client               `json:"client"`
	History    []store.ClientHistoryEvent `json:"history"`
}

func (s *Service) Export(ctx context.Context, actor store.Member, clientID string) (ExportPayload, error) {
	if !canManageLifecycle(actor.Role) {
		return ExportPayload{}, ErrForbidden
	}
	c, err := s.Store.GetClient(ctx, actor.BusinessID, clientID)
	if err != nil || c.Status != store.ClientStatusActive {
		return ExportPayload{}, ErrNotFound
	}
	now := s.now()
	_ = s.Store.AppendClientHistory(ctx, store.ClientHistoryEvent{
		ID:         newID("ch"),
		BusinessID: actor.BusinessID,
		ClientID:   c.ID,
		Action:     "exported",
		ActorID:    actor.UserID,
		ActorName:  actor.Name,
		ActorRole:  actor.Role,
		Summary:    "Exported full client record (POPIA)",
		CreatedAt:  now,
	})
	hist, err := s.Store.ListClientHistory(ctx, actor.BusinessID, c.ID, 100)
	if err != nil {
		return ExportPayload{}, err
	}
	c.SuppressedHashes = nil
	c.SuppressedPackageIDs = nil
	return ExportPayload{
		ExportedAt: now,
		ExportedBy: actor.Name,
		Notice:     "Exported from Signing.co.za Clients directory under POPIA. Signed agreements and signing records remain stored separately.",
		Client:     c,
		History:    hist,
	}, nil
}

// Remove erases a client's personal details under POPIA:
// - Erases all fields, older values, contacts, notes, tags on the client record
// - Scrubs their personal details from CLIENTMERGE# snapshots and blocks undo-merge
// - Redacts personal details in CLIENTHIST#
// - Strips fields/contacts from any target client they were merged into that came solely from them
// - Keeps only SuppressedPackageIDs + keyed HMAC hashes so old packages/backfill never bring them back
// - Signed agreements and PDFs remain untouched.
func (s *Service) Remove(ctx context.Context, actor store.Member, clientID string) error {
	if !canManageLifecycle(actor.Role) {
		return ErrForbidden
	}
	cur, err := s.Store.GetClient(ctx, actor.BusinessID, clientID)
	if err != nil || cur.Status == store.ClientStatusRemoved {
		return ErrNotFound
	}
	now := s.now()
	var supPkgs []string
	for _, l := range cur.PackageLinks {
		supPkgs = append(supPkgs, l.PackageID)
	}
	var supHashes []string
	if h := SuppressionHash(s.SuppressionSecret, actor.BusinessID, "email", cur.EmailNormalized); h != "" {
		supHashes = append(supHashes, h)
	}
	if h := SuppressionHash(s.SuppressionSecret, actor.BusinessID, "phone", cur.PhoneNormalized); h != "" {
		supHashes = append(supHashes, h)
	}

	// 1. Scrub any merge snapshots involving this client and prevent undo-merge from restoring them.
	if merges, err := s.Store.ListClientMerges(ctx, actor.BusinessID); err == nil {
		for _, snap := range merges {
			if snap.TargetClientID != cur.ID && snap.SourceClientID != cur.ID {
				continue
			}
			snap.Removed = true
			snap.Undone = true
			snap.UndoneAt = &now
			if snap.TargetClientID == cur.ID {
				snap.TargetBefore = store.Client{ID: cur.ID, BusinessID: cur.BusinessID, Status: store.ClientStatusRemoved}
			}
			if snap.SourceClientID == cur.ID {
				snap.SourceBefore = store.Client{ID: cur.ID, BusinessID: cur.BusinessID, Status: store.ClientStatusRemoved}
			}
			_ = s.Store.PutClientMerge(ctx, snap)
		}
	}

	// 2. If this client was merged into another active client, strip values on the target
	// that came solely from this removed client.
	if cur.MergedIntoID != "" {
		if target, err := s.Store.GetClient(ctx, actor.BusinessID, cur.MergedIntoID); err == nil && target.Status == store.ClientStatusActive {
			var keptFields []store.ClientField
			for _, f := range target.Fields {
				if f.OriginClientID == cur.ID {
					continue
				}
				keptFields = append(keptFields, f)
			}
			var keptContacts []store.ClientContact
			for _, ct := range target.Contacts {
				if ct.OriginClientID == cur.ID {
					continue
				}
				keptContacts = append(keptContacts, ct)
			}
			for i := range target.Merges {
				if target.Merges[i].SourceClientID == cur.ID {
					target.Merges[i].SourceName = "(removed)"
					target.Merges[i].Undone = true
				}
			}
			target.Fields = keptFields
			target.Contacts = keptContacts
			target.UpdatedAt = now
			target.Rev++
			_ = s.Store.PutClient(ctx, target)
		}
	}

	// 3. Replace client record with minimal suppression tombstone (no raw personal data).
	tombstone := store.Client{
		ID:                   cur.ID,
		BusinessID:           cur.BusinessID,
		Kind:                 cur.Kind,
		Status:               store.ClientStatusRemoved,
		DisplayName:          "",
		SuppressedPackageIDs: supPkgs,
		SuppressedHashes:     supHashes,
		RemovedAt:            &now,
		RemovedBy:            actor.UserID,
		CreatedAt:            cur.CreatedAt,
		UpdatedAt:            now,
		LastActivityAt:       now,
		Rev:                  cur.Rev + 1,
	}
	if err := s.Store.PutClient(ctx, tombstone); err != nil {
		return err
	}

	// 3b. Scrub this client's personal data from the weekly AI tidy report.
	_ = s.scrubTidyReportForRemovedClient(ctx, actor.BusinessID, cur.ID)

	// 4. Redact personal text from history and record the removal event.
	_ = s.Store.RedactClientHistory(ctx, actor.BusinessID, cur.ID)
	_ = s.Store.AppendClientHistory(ctx, store.ClientHistoryEvent{
		ID:         newID("ch"),
		BusinessID: actor.BusinessID,
		ClientID:   cur.ID,
		Action:     "removed",
		ActorID:    actor.UserID,
		ActorName:  actor.Name,
		ActorRole:  actor.Role,
		Summary:    "Removed client record under POPIA (signed agreements untouched)",
		CreatedAt:  now,
	})
	return nil
}

// --- Deterministic & AI Suggestions ---

type Suggestion struct {
	ID            string   `json:"id"`
	Kind          string   `json:"kind"`
	Title         string   `json:"title"`
	Reason        string   `json:"reason"`
	Source        string   `json:"source"`
	ClientID      string   `json:"clientId"`
	ClientName    string   `json:"clientName"`
	OtherClientID string   `json:"otherClientId,omitempty"`
	OtherName     string   `json:"otherName,omitempty"`
	ProposedValue string   `json:"proposedValue,omitempty"`
	ProposedTags  []string `json:"proposedTags,omitempty"`
}

type SuggestionsResult struct {
	Suggestions []Suggestion `json:"suggestions"`
	AIStatus    string       `json:"aiStatus,omitempty"`
	AIMessage   string       `json:"aiMessage,omitempty"`
}

func (s *Service) Suggestions(ctx context.Context, actor store.Member, useAI bool) (SuggestionsResult, error) {
	vis, err := s.buildVisibility(ctx, actor)
	if err != nil {
		return SuggestionsResult{}, err
	}
	if !canCreateClient(actor.Role) {
		return SuggestionsResult{Suggestions: []Suggestion{}}, nil
	}
	now := s.now()
	rawList, _, err := s.collectVisibleForFilter(ctx, actor.BusinessID, vis, "", 500, now)
	if err != nil {
		return SuggestionsResult{}, err
	}
	var list []store.Client
	for _, c := range rawList {
		if canEditClient(actor, c) {
			list = append(list, c)
		}
	}

	var out []Suggestion
	byEmail := map[string][]store.Client{}
	byPhone := map[string][]store.Client{}

	for _, c := range list {
		if c.EmailNormalized != "" {
			byEmail[c.EmailNormalized] = append(byEmail[c.EmailNormalized], c)
		}
		if c.PhoneNormalized != "" {
			byPhone[c.PhoneNormalized] = append(byPhone[c.PhoneNormalized], c)
		}
		labelName := c.DisplayName
		if labelName == "" {
			labelName = "(needs a name)"
		}
		if c.Phone != "" {
			pretty := FormatPhoneDisplay(c.Phone)
			if pretty != "" && pretty != c.Phone {
				out = append(out, Suggestion{
					ID:            "rule:phone:" + c.ID,
					Kind:          "tidy_phone",
					Title:         fmt.Sprintf("Format phone for %s", labelName),
					Reason:        fmt.Sprintf("Change %q to standard format %q", c.Phone, pretty),
					Source:        "rule",
					ClientID:      c.ID,
					ClientName:    labelName,
					ProposedValue: pretty,
				})
			}
		}
		if c.Email != "" && c.Email != NormalizeEmail(c.Email) {
			norm := NormalizeEmail(c.Email)
			out = append(out, Suggestion{
				ID:            "rule:email:" + c.ID,
				Kind:          "tidy_email",
				Title:         fmt.Sprintf("Lowercase email for %s", labelName),
				Reason:        fmt.Sprintf("Change %q to %q", c.Email, norm),
				Source:        "rule",
				ClientID:      c.ID,
				ClientName:    labelName,
				ProposedValue: norm,
			})
		}
		if c.DisplayName != "" {
			tidy := TidyName(c.DisplayName)
			if tidy != "" && tidy != c.DisplayName {
				out = append(out, Suggestion{
					ID:            "rule:name:" + c.ID,
					Kind:          "tidy_name",
					Title:         fmt.Sprintf("Tidy name for %s", c.DisplayName),
					Reason:        fmt.Sprintf("Change %q to %q", c.DisplayName, tidy),
					Source:        "rule",
					ClientID:      c.ID,
					ClientName:    c.DisplayName,
					ProposedValue: tidy,
				})
			}
		}
	}

	seenPair := map[string]bool{}
	addDup := func(a, b store.Client, reason string) {
		if !canMergeClients(actor, a, b) {
			return
		}
		k1, k2 := a.ID, b.ID
		if k1 > k2 {
			k1, k2 = k2, k1
		}
		pk := k1 + ":" + k2
		if seenPair[pk] {
			return
		}
		seenPair[pk] = true
		an, bn := a.DisplayName, b.DisplayName
		if an == "" {
			an = "(needs a name)"
		}
		if bn == "" {
			bn = "(needs a name)"
		}
		out = append(out, Suggestion{
			ID:            "rule:dup:" + pk,
			Kind:          "merge_duplicate",
			Title:         fmt.Sprintf("Possible duplicate: %s and %s", an, bn),
			Reason:        reason,
			Source:        "rule",
			ClientID:      a.ID,
			ClientName:    an,
			OtherClientID: b.ID,
			OtherName:     bn,
		})
	}
	for _, group := range byEmail {
		for i := 0; i < len(group); i++ {
			for j := i + 1; j < len(group); j++ {
				addDup(group[i], group[j], "Both records share the same email address. Merge only if they are the same person or company.")
			}
		}
	}
	for _, group := range byPhone {
		for i := 0; i < len(group); i++ {
			for j := i + 1; j < len(group); j++ {
				addDup(group[i], group[j], "Both records share the same phone number. Merge only if they are the same person or company.")
			}
		}
	}

	res := SuggestionsResult{Suggestions: out}
	if !useAI || len(list) == 0 {
		if res.Suggestions == nil {
			res.Suggestions = []Suggestion{}
		}
		return res, nil
	}

	enabled, cerr := s.clientsAIEnabled(ctx, actor.BusinessID)
	if cerr != nil {
		return SuggestionsResult{}, cerr
	}
	if !enabled {
		res.AIStatus = "opt_in_required"
		res.AIMessage = clientsAIOffMessage(actor.Role)
		if res.Suggestions == nil {
			res.Suggestions = []Suggestion{}
		}
		return res, nil
	}

	if s.AI == nil || !s.AI.Configured() {
		res.AIStatus = "not_configured"
		res.AIMessage = "AI suggestions are not turned on right now. Built-in tidy and duplicate checks are shown above."
		if res.Suggestions == nil {
			res.Suggestions = []Suggestion{}
		}
		return res, nil
	}

	aiSugs, status, msg, err := s.AI.SuggestImprovements(ctx, actor.BusinessID, list, canCreateClient(actor.Role))
	if err != nil {
		res.AIStatus = "error"
		res.AIMessage = "AI suggestions could not run right now. Built-in checks still work."
		if res.Suggestions == nil {
			res.Suggestions = []Suggestion{}
		}
		return res, nil
	}
	res.AIStatus = status
	res.AIMessage = msg
	res.Suggestions = append(res.Suggestions, aiSugs...)
	if on, cerr := s.clientsAIEnabled(ctx, actor.BusinessID); cerr == nil && on {
		// While organizing is on, formatting-only changes are applied by the
		// organizing process, so they are not listed for approval. A tidy
		// suggestion that would change the actual value stays listed.
		byID := map[string]store.Client{}
		for _, c := range list {
			byID[c.ID] = c
		}
		kept := res.Suggestions[:0]
		for _, sg := range res.Suggestions {
			if c, ok := byID[sg.ClientID]; ok && formattingOnlySuggestion(sg, c) {
				continue
			}
			kept = append(kept, sg)
		}
		res.Suggestions = kept
	}
	if res.Suggestions == nil {
		res.Suggestions = []Suggestion{}
	}
	return res, nil
}

// formattingOnlySuggestion reports whether a tidy suggestion only rewrites the
// current value in its standard format, checked deterministically here.
func formattingOnlySuggestion(sg Suggestion, c store.Client) bool {
	v := strings.TrimSpace(sg.ProposedValue)
	if v == "" {
		return false
	}
	switch sg.Kind {
	case "tidy_phone":
		return c.Phone != "" && NormalizePhone(c.Phone) != "" && NormalizePhone(v) == NormalizePhone(c.Phone)
	case "tidy_email":
		return c.Email != "" && NormalizeEmail(v) == NormalizeEmail(c.Email)
	case "tidy_name":
		return c.DisplayName != "" && sameNormalizedText(c.DisplayName, v)
	case "tidy_company":
		return c.CompanyName != "" && sameNormalizedText(c.CompanyName, v)
	}
	return false
}

// --- Slice Helpers ---

func cleanTags(in []string) []string {
	seen := map[string]bool{}
	var out []string
	for _, t := range in {
		t = strings.TrimSpace(t)
		if t == "" {
			continue
		}
		low := strings.ToLower(t)
		if seen[low] {
			continue
		}
		seen[low] = true
		out = append(out, t)
	}
	return out
}

func cleanContacts(in []store.ClientContact, originID string) []store.ClientContact {
	var out []store.ClientContact
	for _, ct := range in {
		ct.Name = strings.TrimSpace(ct.Name)
		ct.Role = strings.TrimSpace(ct.Role)
		ct.Email = strings.TrimSpace(ct.Email)
		ct.Phone = strings.TrimSpace(ct.Phone)
		if ct.Name == "" && ct.Email == "" && ct.Phone == "" {
			continue
		}
		if ct.ID == "" {
			ct.ID = newID("cnt")
		}
		if ct.OriginClientID == "" {
			ct.OriginClientID = originID
		}
		out = append(out, ct)
	}
	return out
}

func mergeContacts(a, b []store.ClientContact, sourceID string) []store.ClientContact {
	out := append([]store.ClientContact(nil), a...)
	seen := map[string]bool{}
	for _, ct := range a {
		seen[strings.ToLower(ct.Name+"|"+ct.Email)] = true
	}
	for _, ct := range b {
		k := strings.ToLower(ct.Name + "|" + ct.Email)
		if !seen[k] {
			seen[k] = true
			if ct.OriginClientID == "" {
				ct.OriginClientID = sourceID
			}
			out = append(out, ct)
		}
	}
	return out
}

func mergeFields(a, b []store.ClientField, sourceID string) []store.ClientField {
	out := append([]store.ClientField(nil), a...)
	hasKey := map[string]bool{}
	seen := map[string]bool{}
	for _, f := range a {
		if f.Current {
			hasKey[f.Key] = true
		}
		seen[f.Key+"|"+f.Value+"|"+f.SourcePackageID] = true
	}
	for _, f := range b {
		sig := f.Key + "|" + f.Value + "|" + f.SourcePackageID
		if seen[sig] {
			continue
		}
		seen[sig] = true
		if f.Current && hasKey[f.Key] {
			f.Current = false
		}
		if f.OriginClientID == "" {
			f.OriginClientID = sourceID
		}
		out = append(out, f)
	}
	return out
}

func mergePackageLinks(a, b []store.ClientPackageLink) []store.ClientPackageLink {
	out := append([]store.ClientPackageLink(nil), a...)
	seen := map[string]bool{}
	for _, l := range a {
		seen[fmt.Sprintf("%s:%d", l.PackageID, l.ClientIndex)] = true
	}
	for _, l := range b {
		k := fmt.Sprintf("%s:%d", l.PackageID, l.ClientIndex)
		if !seen[k] {
			seen[k] = true
			out = append(out, l)
		}
	}
	return out
}

func newID(prefix string) string {
	h, err := crypto.RandomHex(8)
	if err != nil {
		return fmt.Sprintf("%s_%d", prefix, time.Now().UnixNano())
	}
	return prefix + "_" + h
}
