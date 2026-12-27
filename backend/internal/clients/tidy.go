package clients

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/thoughtful-za/signing/internal/store"
)

const (
	WeeklyTidyInterval      = 7 * 24 * time.Hour
	weeklyTidyRetryBudget   = 24 * time.Hour
	weeklyTidyClaimDuration = 2 * time.Minute
	weeklyTidyActorID       = "ai_weekly_tidy"
	weeklyTidyActorName     = "Weekly AI tidy"
	weeklyTidyActorRole     = "AI"
)

type TidyReportView struct {
	LastRunAt      *time.Time             `json:"lastRunAt,omitempty"`
	NextRunAt      *time.Time             `json:"nextRunAt,omitempty"`
	Status         string                 `json:"status"`
	Message        string                 `json:"message,omitempty"`
	JustRan        bool                   `json:"justRan,omitempty"`
	FormattedCount int                    `json:"formattedCount"`
	MergedCount    int                    `json:"mergedCount"`
	FlaggedCount   int                    `json:"flaggedCount"`
	Items          []store.ClientTidyItem `json:"items"`
}

// GetWeeklyTidyReport returns the latest weekly AI tidy report filtered to the
// clients the actor can manage/see (all business items for Admin, Manager and
// Filer; only items involving clients they created for Clerk).
// If 7 days have passed since the last run (or it has never run), it atomically
// claims and executes the weekly tidy using the existing Gemini Clients AI setup.
func (s *Service) GetWeeklyTidyReport(ctx context.Context, actor store.Member) (TidyReportView, error) {
	now := s.now()
	rep, exists, err := s.Store.GetClientTidyReport(ctx, actor.BusinessID)
	if err != nil {
		return TidyReportView{}, err
	}

	justRan := false
	due := !exists || rep.NextRunAt.IsZero() || !now.Before(rep.NextRunAt)
	inFlight := exists && rep.RunningUntil != nil && now.Before(*rep.RunningUntil)

	if due && !inFlight {
		claim := rep
		claim.BusinessID = actor.BusinessID
		until := now.Add(weeklyTidyClaimDuration)
		claim.RunningUntil = &until
		claim.Rev = rep.Rev + 1
		claimed, cerr := s.Store.CompareAndSwapClientTidyReport(ctx, claim, rep.Rev, exists)
		if cerr != nil {
			return TidyReportView{}, cerr
		}
		if claimed {
			finished, rerr := s.runWeeklyTidy(ctx, actor.BusinessID, now)
			if rerr != nil {
				// Release claim on unexpected storage error.
				claim.RunningUntil = nil
				claim.Rev++
				_, _ = s.Store.CompareAndSwapClientTidyReport(ctx, claim, claim.Rev-1, true)
				return TidyReportView{}, rerr
			}
			finished.BusinessID = actor.BusinessID
			finished.RunningUntil = nil
			finished.Rev = claim.Rev + 1
			_, _ = s.Store.CompareAndSwapClientTidyReport(ctx, finished, claim.Rev, true)
			rep = finished
			exists = true
			justRan = true
		} else {
			if fresh, fok, ferr := s.Store.GetClientTidyReport(ctx, actor.BusinessID); ferr == nil && fok {
				rep = fresh
				exists = true
			}
		}
	}

	return filterTidyReportForActor(rep, exists, actor, justRan), nil
}

func filterTidyReportForActor(rep store.ClientTidyReport, exists bool, actor store.Member, justRan bool) TidyReportView {
	if !exists {
		return TidyReportView{
			Status: "pending",
			Items:  []store.ClientTidyItem{},
		}
	}
	view := TidyReportView{
		Status:  rep.Status,
		Message: rep.Message,
		JustRan: justRan,
		Items:   []store.ClientTidyItem{},
	}
	if !rep.LastRunAt.IsZero() {
		t := rep.LastRunAt
		view.LastRunAt = &t
	}
	if !rep.NextRunAt.IsZero() {
		t := rep.NextRunAt
		view.NextRunAt = &t
	}
	for _, it := range rep.Items {
		if actor.Role == store.RoleClerk {
			ownTarget := actor.UserID != "" && it.ClientCreatedBy != "" && it.ClientCreatedBy == actor.UserID
			ownSource := actor.UserID != "" && it.SourceCreatedBy != "" && it.SourceCreatedBy == actor.UserID
			if !ownTarget && !ownSource {
				continue
			}
		}
		view.Items = append(view.Items, it)
		if it.Undone {
			continue
		}
		switch it.Kind {
		case "format":
			view.FormattedCount++
		case "merged":
			view.MergedCount++
		case "flagged":
			view.FlaggedCount++
		}
	}
	return view
}

func (s *Service) runWeeklyTidy(ctx context.Context, bizID string, now time.Time) (store.ClientTidyReport, error) {
	rep := store.ClientTidyReport{
		BusinessID: bizID,
		LastRunAt:  now,
		NextRunAt:  now.Add(WeeklyTidyInterval),
		Status:     "ok",
	}

	active, err := s.listAllActiveClients(ctx, bizID, 500)
	if err != nil {
		return rep, err
	}
	if len(active) == 0 {
		rep.Message = "No active clients to tidy this week."
		return rep, nil
	}

	// Consult Gemini using the existing Clients AI budget share.
	var aiPlan AITidyPlan
	if s.AI == nil || !s.AI.Configured() {
		rep.Status = "not_configured"
		rep.Message = "Weekly AI tidy is not configured right now."
		return rep, nil
	}
	plan, aiStatus, aiMsg, err := s.AI.TidyClients(ctx, active)
	if aiStatus == "budget_exhausted" {
		rep.Status = "budget_exhausted"
		rep.Message = aiMsg
		rep.NextRunAt = now.Add(weeklyTidyRetryBudget)
		return rep, nil
	}
	if err != nil || aiStatus == "error" {
		rep.Status = "error"
		if aiMsg != "" {
			rep.Message = aiMsg
		} else {
			rep.Message = "Weekly AI tidy could not run right now."
		}
		rep.NextRunAt = now.Add(weeklyTidyRetryBudget)
		return rep, nil
	}
	aiPlan = plan

	byID := make(map[string]store.Client, len(active))
	for _, c := range active {
		byID[c.ID] = c
	}

	// Index AI formatting proposals (strictly verified to never invent data).
	aiFormats := make(map[string]AITidyFormat, len(aiPlan.Formats))
	for _, f := range aiPlan.Formats {
		aiFormats[f.ClientID] = f
	}

	var items []store.ClientTidyItem

	// 1. Safe reversible formatting fixes (phone, email, name, company).
	for _, orig := range active {
		cur := byID[orig.ID]
		if cur.Status != store.ClientStatusActive {
			continue
		}
		newName := cur.DisplayName
		newEmail := cur.Email
		newPhone := cur.Phone
		newCompany := cur.CompanyName
		var notes []string

		if cur.Phone != "" {
			if pretty := FormatPhoneDisplay(cur.Phone); pretty != "" && pretty != cur.Phone {
				newPhone = pretty
				notes = append(notes, fmt.Sprintf("phone %q -> %q", cur.Phone, pretty))
			}
		}
		if cur.Email != "" {
			if norm := NormalizeEmail(cur.Email); norm != "" && norm != cur.Email {
				newEmail = norm
				notes = append(notes, fmt.Sprintf("email %q -> %q", cur.Email, norm))
			}
		}
		if cur.DisplayName != "" {
			if tidy := TidyName(cur.DisplayName); tidy != "" && tidy != cur.DisplayName && sameNormalizedText(cur.DisplayName, tidy) {
				newName = tidy
				notes = append(notes, fmt.Sprintf("name %q -> %q", cur.DisplayName, tidy))
			}
		}
		if f, ok := aiFormats[cur.ID]; ok {
			if f.DisplayName != "" && f.DisplayName != newName && sameNormalizedText(cur.DisplayName, f.DisplayName) {
				newName = f.DisplayName
				notes = append(notes, fmt.Sprintf("name %q -> %q", cur.DisplayName, f.DisplayName))
			}
			if f.CompanyName != "" && f.CompanyName != newCompany && sameNormalizedText(cur.CompanyName, f.CompanyName) {
				newCompany = f.CompanyName
				notes = append(notes, fmt.Sprintf("company %q -> %q", cur.CompanyName, f.CompanyName))
			}
		}

		if len(notes) == 0 {
			continue
		}

		before := store.ClientTidySnapshot{
			DisplayName: cur.DisplayName,
			Email:       cur.Email,
			Phone:       cur.Phone,
			CompanyName: cur.CompanyName,
		}
		after := store.ClientTidySnapshot{
			DisplayName: newName,
			Email:       newEmail,
			Phone:       newPhone,
			CompanyName: newCompany,
		}

		next := cur
		if newName != cur.DisplayName && cur.DisplayName != "" {
			next.Fields = append(next.Fields, store.ClientField{
				ID:              newID("cf"),
				Key:             "previous_name",
				Label:           "Previous name",
				Value:           cur.DisplayName,
				Current:         false,
				SourceKind:      store.ClientSourceAIWeeklyTidy,
				SourceActorID:   weeklyTidyActorID,
				SourceActorName: weeklyTidyActorName,
				OriginClientID:  cur.ID,
				RecordedAt:      now,
			})
		}
		if newPhone != cur.Phone && cur.Phone != "" {
			next.Fields = append(next.Fields, store.ClientField{
				ID:              newID("cf"),
				Key:             "previous_phone",
				Label:           "Previous phone",
				Value:           cur.Phone,
				Current:         false,
				SourceKind:      store.ClientSourceAIWeeklyTidy,
				SourceActorID:   weeklyTidyActorID,
				SourceActorName: weeklyTidyActorName,
				OriginClientID:  cur.ID,
				RecordedAt:      now,
			})
		}
		if newEmail != cur.Email && cur.Email != "" {
			next.Fields = append(next.Fields, store.ClientField{
				ID:              newID("cf"),
				Key:             "previous_email",
				Label:           "Previous email",
				Value:           cur.Email,
				Current:         false,
				SourceKind:      store.ClientSourceAIWeeklyTidy,
				SourceActorID:   weeklyTidyActorID,
				SourceActorName: weeklyTidyActorName,
				OriginClientID:  cur.ID,
				RecordedAt:      now,
			})
		}
		next.DisplayName = newName
		next.Email = newEmail
		next.EmailNormalized = NormalizeEmail(newEmail)
		next.Phone = newPhone
		next.PhoneNormalized = NormalizePhone(newPhone)
		next.CompanyName = newCompany
		next.UpdatedAt = now
		next.Rev = cur.Rev + 1

		ok, cerr := s.Store.CompareAndSwapClient(ctx, next, cur.Rev, true)
		if cerr != nil || !ok {
			continue
		}
		byID[cur.ID] = next
		summary := fmt.Sprintf("Formatted %s: %s", displayLabel(next), strings.Join(notes, ", "))
		_ = s.Store.AppendClientHistory(ctx, store.ClientHistoryEvent{
			ID:         newID("ch"),
			BusinessID: bizID,
			ClientID:   next.ID,
			Action:     "ai_weekly_tidy",
			ActorID:    weeklyTidyActorID,
			ActorName:  weeklyTidyActorName,
			ActorRole:  weeklyTidyActorRole,
			Summary:    summary,
			CreatedAt:  now,
		})
		items = append(items, store.ClientTidyItem{
			ID:              newID("tdy"),
			Kind:            "format",
			ClientID:        next.ID,
			ClientName:      displayLabel(next),
			ClientCreatedBy: next.CreatedBy,
			Summary:         summary,
			Before:          &before,
			After:           &after,
		})
	}

	// 2. Collect duplicate candidate pairs (deterministic same phone/email + Gemini proposals).
	type dupPair struct {
		aID    string
		bID    string
		reason string
	}
	var pairs []dupPair
	seenPair := map[string]bool{}
	addPair := func(aID, bID, reason string) {
		if aID == "" || bID == "" || aID == bID {
			return
		}
		k1, k2 := aID, bID
		if k1 > k2 {
			k1, k2 = k2, k1
		}
		pk := k1 + ":" + k2
		if seenPair[pk] {
			return
		}
		seenPair[pk] = true
		pairs = append(pairs, dupPair{aID: aID, bID: bID, reason: reason})
	}

	byPhone := map[string][]string{}
	byEmail := map[string][]string{}
	// Deterministic ordering for repeatable results.
	sortedIDs := make([]string, 0, len(byID))
	for id := range byID {
		sortedIDs = append(sortedIDs, id)
	}
	sort.Strings(sortedIDs)
	for _, id := range sortedIDs {
		c := byID[id]
		if c.Status != store.ClientStatusActive {
			continue
		}
		if c.PhoneNormalized != "" {
			byPhone[c.PhoneNormalized] = append(byPhone[c.PhoneNormalized], id)
		}
		if c.EmailNormalized != "" {
			byEmail[c.EmailNormalized] = append(byEmail[c.EmailNormalized], id)
		}
	}
	for _, ids := range byPhone {
		for i := 0; i < len(ids); i++ {
			for j := i + 1; j < len(ids); j++ {
				addPair(ids[i], ids[j], "Same phone number")
			}
		}
	}
	for _, ids := range byEmail {
		for i := 0; i < len(ids); i++ {
			for j := i + 1; j < len(ids); j++ {
				addPair(ids[i], ids[j], "Same email address")
			}
		}
	}
	for _, d := range aiPlan.Duplicates {
		reason := d.Reason
		if reason == "" {
			reason = "Matching client details"
		}
		addPair(d.ClientID, d.OtherClientID, reason)
	}

	// 3. Evaluate each candidate pair: auto-merge only when safe; otherwise flag!
	mergedAway := map[string]bool{}
	aiActor := store.Member{
		BusinessID: bizID,
		UserID:     weeklyTidyActorID,
		Name:       weeklyTidyActorName,
		Role:       store.RoleAdmin,
	}

	for _, pair := range pairs {
		if mergedAway[pair.aID] || mergedAway[pair.bID] {
			continue
		}
		a, okA := byID[pair.aID]
		b, okB := byID[pair.bID]
		if !okA || !okB || a.Status != store.ClientStatusActive || b.Status != store.ClientStatusActive {
			continue
		}

		// Hard safety check 1: conflicting ID / passport / registration numbers -> NEVER merge.
		if hasConflictingIdentity(a, b) {
			items = append(items, store.ClientTidyItem{
				ID:              newID("tdy"),
				Kind:            "flagged",
				ClientID:        a.ID,
				ClientName:      displayLabel(a),
				ClientCreatedBy: a.CreatedBy,
				SourceClientID:  b.ID,
				SourceName:      displayLabel(b),
				SourceCreatedBy: b.CreatedBy,
				Summary:         fmt.Sprintf("Flagged %s and %s for review", displayLabel(a), displayLabel(b)),
				Reason:          pair.reason + ", but they have different ID numbers so they were not combined.",
			})
			continue
		}

		// Hard safety check 2: clearly different names -> NEVER merge.
		if !NamesCompatible(a.DisplayName, b.DisplayName) {
			items = append(items, store.ClientTidyItem{
				ID:              newID("tdy"),
				Kind:            "flagged",
				ClientID:        a.ID,
				ClientName:      displayLabel(a),
				ClientCreatedBy: a.CreatedBy,
				SourceClientID:  b.ID,
				SourceName:      displayLabel(b),
				SourceCreatedBy: b.CreatedBy,
				Summary:         fmt.Sprintf("Flagged %s and %s for review", displayLabel(a), displayLabel(b)),
				Reason:          pair.reason + ", but the names differ so they were not combined.",
			})
			continue
		}

		// Safe duplicate: pick the richer/older record as target and perform a reversible merge.
		target, source := chooseMergeTarget(a, b)
		merged, snap, merr := s.Merge(ctx, aiActor, target.ID, source.ID)
		if merr != nil {
			continue
		}
		mergedAway[source.ID] = true
		byID[target.ID] = merged
		source.Status = store.ClientStatusMerged
		byID[source.ID] = source

		items = append(items, store.ClientTidyItem{
			ID:              newID("tdy"),
			Kind:            "merged",
			ClientID:        target.ID,
			ClientName:      displayLabel(merged),
			ClientCreatedBy: target.CreatedBy,
			SourceClientID:  source.ID,
			SourceName:      displayLabel(source),
			SourceCreatedBy: source.CreatedBy,
			MergeID:         snap.ID,
			Summary:         fmt.Sprintf("Combined %s into %s (%s)", displayLabel(source), displayLabel(merged), strings.ToLower(pair.reason)),
			Reason:          pair.reason,
		})
	}

	rep.Items = items
	if len(items) == 0 {
		rep.Message = "All client records look tidy this week."
	}
	return rep, nil
}

// UndoTidyChange reverses an automatic weekly tidy format or merge change. Admin only.
func (s *Service) UndoTidyChange(ctx context.Context, actor store.Member, changeID string) (store.Client, error) {
	if actor.Role != store.RoleAdmin {
		return store.Client{}, ErrForbidden
	}
	changeID = strings.TrimSpace(changeID)
	if changeID == "" {
		return store.Client{}, fmt.Errorf("%w: changeId is required", ErrBadInput)
	}
	rep, exists, err := s.Store.GetClientTidyReport(ctx, actor.BusinessID)
	if err != nil {
		return store.Client{}, err
	}
	if !exists {
		return store.Client{}, ErrNotFound
	}
	idx := -1
	for i := range rep.Items {
		if rep.Items[i].ID == changeID {
			idx = i
			break
		}
	}
	if idx < 0 {
		return store.Client{}, ErrNotFound
	}
	item := rep.Items[idx]
	if item.Undone {
		return store.Client{}, fmt.Errorf("%w: this weekly tidy change was already undone", ErrBadInput)
	}

	now := s.now()
	var restored store.Client
	switch item.Kind {
	case "merged":
		if item.MergeID == "" {
			return store.Client{}, ErrBadInput
		}
		target, _, uerr := s.UndoMerge(ctx, actor, item.ClientID, item.MergeID)
		if uerr != nil {
			return store.Client{}, uerr
		}
		restored = target
	case "format":
		if item.Before == nil {
			return store.Client{}, ErrBadInput
		}
		var saved bool
		for attempt := 0; attempt < 6; attempt++ {
			cur, gerr := s.Store.GetClient(ctx, actor.BusinessID, item.ClientID)
			if gerr != nil {
				if errors.Is(gerr, store.ErrNotFound) {
					return store.Client{}, ErrNotFound
				}
				return store.Client{}, gerr
			}
			if cur.Status == store.ClientStatusRemoved {
				return store.Client{}, ErrNotFound
			}
			next := cur
			next.DisplayName = item.Before.DisplayName
			next.NeedsName = strings.TrimSpace(next.DisplayName) == ""
			next.Email = item.Before.Email
			next.EmailNormalized = NormalizeEmail(item.Before.Email)
			next.Phone = item.Before.Phone
			next.PhoneNormalized = NormalizePhone(item.Before.Phone)
			next.CompanyName = item.Before.CompanyName
			next.UpdatedAt = now
			next.Rev = cur.Rev + 1
			ok, cerr := s.Store.CompareAndSwapClient(ctx, next, cur.Rev, true)
			if cerr != nil {
				return store.Client{}, cerr
			}
			if ok {
				restored = MaskClientForResponse(next)
				saved = true
				_ = s.Store.AppendClientHistory(ctx, store.ClientHistoryEvent{
					ID:         newID("ch"),
					BusinessID: actor.BusinessID,
					ClientID:   next.ID,
					Action:     "ai_weekly_tidy_undone",
					ActorID:    actor.UserID,
					ActorName:  actor.Name,
					ActorRole:  actor.Role,
					Summary:    "Undid weekly AI tidy formatting change",
					CreatedAt:  now,
				})
				break
			}
		}
		if !saved {
			return store.Client{}, fmt.Errorf("client changed concurrently; please try again")
		}
	default:
		return store.Client{}, fmt.Errorf("%w: flagged items have no automatic change to undo", ErrBadInput)
	}

	rep.Items[idx].Undone = true
	t := now
	rep.Items[idx].UndoneAt = &t
	rep.Items[idx].UndoneBy = actor.UserID
	oldRev := rep.Rev
	rep.Rev++
	_, _ = s.Store.CompareAndSwapClientTidyReport(ctx, rep, oldRev, true)
	return restored, nil
}

func (s *Service) listAllActiveClients(ctx context.Context, bizID string, max int) ([]store.Client, error) {
	var out []store.Client
	cursor := ""
	for len(out) < max {
		page, err := s.Store.ListClientsPage(ctx, bizID, 100, cursor)
		if err != nil {
			return nil, err
		}
		for _, c := range page.Items {
			if c.Status == store.ClientStatusActive {
				out = append(out, c)
				if len(out) >= max {
					break
				}
			}
		}
		if page.NextCursor == "" {
			break
		}
		cursor = page.NextCursor
	}
	return out, nil
}

func displayLabel(c store.Client) string {
	if strings.TrimSpace(c.DisplayName) != "" {
		return c.DisplayName
	}
	if strings.TrimSpace(c.Email) != "" {
		return c.Email
	}
	if strings.TrimSpace(c.Phone) != "" {
		return c.Phone
	}
	return "(needs a name)"
}

func sameNormalizedText(a, b string) bool {
	na := strings.Join(strings.Fields(strings.ToLower(strings.TrimSpace(a))), " ")
	nb := strings.Join(strings.Fields(strings.ToLower(strings.TrimSpace(b))), " ")
	return na != "" && na == nb
}

func extractIdentityNumbers(c store.Client) []string {
	var ids []string
	seen := map[string]bool{}
	for _, f := range c.Fields {
		if !f.Current {
			continue
		}
		kl := strings.ToLower(f.Key + " " + f.Label)
		isID := strings.Contains(kl, "id_number") ||
			strings.Contains(kl, "id number") ||
			strings.Contains(kl, "sa_id") ||
			strings.Contains(kl, "identity") ||
			strings.Contains(kl, "passport") ||
			strings.Contains(kl, "registration") ||
			strings.Contains(kl, "reg_number") ||
			strings.Contains(kl, "reg no")
		if !isID {
			continue
		}
		val := strings.ToUpper(strings.ReplaceAll(strings.ReplaceAll(strings.TrimSpace(f.Value), " ", ""), "-", ""))
		if len(val) >= 5 && !seen[val] {
			seen[val] = true
			ids = append(ids, val)
		}
	}
	return ids
}

func hasConflictingIdentity(a, b store.Client) bool {
	idsA := extractIdentityNumbers(a)
	idsB := extractIdentityNumbers(b)
	if len(idsA) == 0 || len(idsB) == 0 {
		return false
	}
	setB := make(map[string]bool, len(idsB))
	for _, v := range idsB {
		setB[v] = true
	}
	for _, v := range idsA {
		if setB[v] {
			return false
		}
	}
	return true
}

func chooseMergeTarget(a, b store.Client) (target, source store.Client) {
	// Prefer a named record over a nameless record.
	aNamed := strings.TrimSpace(a.DisplayName) != ""
	bNamed := strings.TrimSpace(b.DisplayName) != ""
	if aNamed && !bNamed {
		return a, b
	}
	if bNamed && !aNamed {
		return b, a
	}
	// Prefer the record with more linked packages.
	if len(a.PackageLinks) != len(b.PackageLinks) {
		if len(a.PackageLinks) > len(b.PackageLinks) {
			return a, b
		}
		return b, a
	}
	// Prefer the older record.
	if !a.CreatedAt.Equal(b.CreatedAt) {
		if a.CreatedAt.Before(b.CreatedAt) {
			return a, b
		}
		return b, a
	}
	if a.ID <= b.ID {
		return a, b
	}
	return b, a
}
