package clients

import (
	"context"
	"encoding/json"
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
	weeklyTidyRetrySoon     = time.Hour
	weeklyTidyRetryContinue = 15 * time.Minute
	weeklyTidyClaimDuration = 45 * time.Second
	weeklyTidyActorID       = "ai_weekly_tidy"
	weeklyTidyActorName     = "Weekly AI tidy"
	weeklyTidyActorRole     = "AI"

	// The tidy runs inside a GET request and the Lambda timeout is 29s.
	// Stop starting new work after this budget and leave time to save.
	weeklyTidyWorkBudget = 16 * time.Second
	weeklyTidyAIBudget   = 9 * time.Second
	weeklyTidySaveMargin = 4 * time.Second

	tidyMaxActiveClients = 500
	tidyMaxChanges       = 150
	tidyMaxFlagged       = 60
	tidyMaxSkips         = 300
	// DynamoDB items are limited to 400 KB. Keep the stored report well under.
	tidyReportMaxBytes = 280 * 1024
	tidyMaxTextLen     = 300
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
	enabled, err := s.clientsAIEnabled(ctx, actor.BusinessID)
	if err != nil {
		return TidyReportView{}, err
	}
	rep, exists, err := s.Store.GetClientTidyReport(ctx, actor.BusinessID)
	if err != nil {
		return TidyReportView{}, err
	}
	if !enabled {
		if exists {
			rep = s.markUndoneMerges(ctx, actor.BusinessID, rep)
		}
		view := filterTidyReportForActor(rep, exists, actor, false)
		view.Status = "off"
		view.JustRan = false
		view.Message = "Weekly AI tidy is paused because AI organizing of client data is turned off. Earlier changes can still be undone."
		if actor.Role != store.RoleAdmin {
			view.Message = clientsAIOffStaffMsg
		}
		return view, nil
	}

	justRan := false
	due := !exists || rep.NextRunAt.IsZero() || !now.Before(rep.NextRunAt)
	noClients := rep.NoClients || strings.HasPrefix(rep.Message, "No active clients")
	if exists && noClients && !rep.LastRunAt.IsZero() && !now.Before(rep.LastRunAt.Add(weeklyTidyRetrySoon)) {
		due = true
	}
	inFlight := exists && rep.RunningUntil != nil && now.Before(*rep.RunningUntil)
	// A claimed run that never finished (for example the request was cut off)
	// is resumed once its claim expires, keeping every change it recorded.
	interrupted := exists && rep.RunInProgress && !inFlight

	if (due || interrupted) && !inFlight {
		claim := rep
		claim.BusinessID = actor.BusinessID
		until := now.Add(weeklyTidyClaimDuration)
		claim.RunningUntil = &until
		claim.RunInProgress = true
		claim.Rev = rep.Rev + 1
		claimed, cerr := s.Store.CompareAndSwapClientTidyReport(ctx, claim, rep.Rev, exists)
		if cerr != nil {
			return TidyReportView{}, cerr
		}
		if claimed {
			finished, rerr := s.runWeeklyTidy(ctx, actor.BusinessID, now, claim, interrupted || rep.Incomplete)
			if rerr != nil {
				// Release claim on unexpected storage error, keeping recorded items.
				latest, lok, lerr := s.Store.GetClientTidyReport(ctx, actor.BusinessID)
				if lerr == nil && lok {
					oldRev := latest.Rev
					latest.RunningUntil = nil
					latest.Rev = oldRev + 1
					_, _ = s.Store.CompareAndSwapClientTidyReport(ctx, latest, oldRev, true)
				}
				return TidyReportView{}, rerr
			}
			finished.BusinessID = actor.BusinessID
			finished.RunningUntil = nil
			finished.RunInProgress = false
			saved, serr := s.saveTidyReport(ctx, finished, claim.Rev)
			if serr != nil {
				return TidyReportView{}, serr
			}
			rep = saved
			exists = true
			justRan = true
		} else {
			if fresh, fok, ferr := s.Store.GetClientTidyReport(ctx, actor.BusinessID); ferr == nil && fok {
				rep = fresh
				exists = true
			}
		}
	}

	if exists {
		rep = s.markUndoneMerges(ctx, actor.BusinessID, rep)
	}
	return filterTidyReportForActor(rep, exists, actor, justRan), nil
}

// saveTidyReport writes the report with optimistic concurrency, merging in any
// undo that happened meanwhile, and returns an error if it cannot be saved.
func (s *Service) saveTidyReport(ctx context.Context, rep store.ClientTidyReport, expectRev int64) (store.ClientTidyReport, error) {
	var lastErr error
	for attempt := 0; attempt < 8; attempt++ {
		next := rep
		next.Rev = expectRev + 1
		fitTidyReport(&next)
		ok, err := s.Store.CompareAndSwapClientTidyReport(ctx, next, expectRev, true)
		if err != nil {
			lastErr = err
			continue
		}
		if ok {
			return next, nil
		}
		fresh, fok, ferr := s.Store.GetClientTidyReport(ctx, rep.BusinessID)
		if ferr != nil {
			lastErr = ferr
			continue
		}
		if !fok {
			return store.ClientTidyReport{}, errors.New("weekly tidy report disappeared while saving")
		}
		rep = mergeConcurrentTidyState(rep, fresh)
		expectRev = fresh.Rev
	}
	if lastErr == nil {
		lastErr = errors.New("weekly tidy report changed concurrently")
	}
	return store.ClientTidyReport{}, fmt.Errorf("could not save weekly tidy report: %w", lastErr)
}

// mergeConcurrentTidyState carries undo marks and remembered undos from a
// concurrently written report into the report being saved.
func mergeConcurrentTidyState(rep, fresh store.ClientTidyReport) store.ClientTidyReport {
	undone := map[string]store.ClientTidyItem{}
	for _, it := range fresh.Items {
		if it.Undone {
			undone[it.ID] = it
		}
	}
	for i := range rep.Items {
		if f, ok := undone[rep.Items[i].ID]; ok && !rep.Items[i].Undone {
			rep.Items[i].Undone = true
			rep.Items[i].UndoneAt = f.UndoneAt
			rep.Items[i].UndoneBy = f.UndoneBy
		}
	}
	for _, sk := range fresh.Undone {
		rep.Undone = addTidySkip(rep.Undone, sk)
	}
	return rep
}

func addTidySkip(list []store.ClientTidySkip, sk store.ClientTidySkip) []store.ClientTidySkip {
	for _, e := range list {
		if e == sk {
			return list
		}
	}
	list = append(list, sk)
	if len(list) > tidyMaxSkips {
		list = list[len(list)-tidyMaxSkips:]
	}
	return list
}

func pairKey(a, b string) string {
	if a > b {
		a, b = b, a
	}
	return a + ":" + b
}

func mergeUndoneBefore(skips []store.ClientTidySkip, a, b string) bool {
	k := pairKey(a, b)
	for _, sk := range skips {
		if sk.Kind == "merge" && pairKey(sk.ClientID, sk.OtherID) == k {
			return true
		}
	}
	return false
}

func formatUndoneBefore(skips []store.ClientTidySkip, clientID, field, before, after string) bool {
	for _, sk := range skips {
		if sk.Kind == "format" && sk.ClientID == clientID && sk.Field == field && sk.After == after && sk.Before == before {
			return true
		}
	}
	return false
}

func clipText(s string) string {
	if len(s) <= tidyMaxTextLen {
		return s
	}
	r := []rune(s)
	for len(string(r)) > tidyMaxTextLen && len(r) > 0 {
		r = r[:len(r)-1]
	}
	return string(r) + "..."
}

// fitTidyReport keeps the stored report safely under the DynamoDB item limit.
// Flagged items go first, then the oldest items, then the oldest remembered undos.
func fitTidyReport(rep *store.ClientTidyReport) {
	for i := range rep.Items {
		rep.Items[i].Summary = clipText(rep.Items[i].Summary)
		rep.Items[i].Reason = clipText(rep.Items[i].Reason)
		rep.Items[i].ClientName = clipText(rep.Items[i].ClientName)
		rep.Items[i].SourceName = clipText(rep.Items[i].SourceName)
	}
	size := func() int {
		b, err := json.Marshal(rep)
		if err != nil {
			return 0
		}
		return len(b)
	}
	for size() > tidyReportMaxBytes {
		drop := -1
		for i, it := range rep.Items {
			if it.Kind == "flagged" {
				drop = i
				break
			}
		}
		if drop < 0 && len(rep.Items) > 0 {
			drop = 0
		}
		if drop >= 0 {
			rep.Items = append(rep.Items[:drop:drop], rep.Items[drop+1:]...)
			continue
		}
		if len(rep.Undone) > 0 {
			rep.Undone = rep.Undone[1:]
			continue
		}
		return
	}
}

// markUndoneMerges shows tidy merges that were undone from the client details
// page as undone in the report.
func (s *Service) markUndoneMerges(ctx context.Context, bizID string, rep store.ClientTidyReport) store.ClientTidyReport {
	need := false
	for _, it := range rep.Items {
		if it.Kind == "merged" && !it.Undone && it.MergeID != "" {
			need = true
			break
		}
	}
	if !need {
		return rep
	}
	merges, err := s.Store.ListClientMerges(ctx, bizID)
	if err != nil {
		return rep
	}
	undone := map[string]bool{}
	for _, m := range merges {
		if m.Undone {
			undone[m.ID] = true
		}
	}
	items := make([]store.ClientTidyItem, len(rep.Items))
	copy(items, rep.Items)
	for i := range items {
		if items[i].Kind == "merged" && !items[i].Undone && undone[items[i].MergeID] {
			items[i].Undone = true
		}
	}
	rep.Items = items
	return rep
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
		if it.Pending {
			continue
		}
		if actor.Role == store.RoleClerk {
			ownTarget := actor.UserID != "" && it.ClientCreatedBy != "" && it.ClientCreatedBy == actor.UserID
			ownSource := actor.UserID != "" && it.SourceCreatedBy != "" && it.SourceCreatedBy == actor.UserID
			if !ownTarget && !ownSource {
				continue
			}
		}
		it.Pending = false
		it.Summary = naturalTidySummary(it)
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

// tidyRun holds the state of one weekly run and persists progress as it goes.
type tidyRun struct {
	s        *Service
	ctx      context.Context
	bizID    string
	rep      store.ClientTidyReport
	rev      int64
	deadline time.Time
	changes  int
	flagged  int
	stopped  bool
	saveErr  error
}

func (r *tidyRun) outOfTime() bool {
	if r.stopped {
		return true
	}
	if time.Now().After(r.deadline) || r.changes >= tidyMaxChanges {
		r.stopped = true
	}
	return r.stopped
}

// persist saves the current progress. A failure stops further changes so no
// applied change can go unrecorded.
func (r *tidyRun) persist() error {
	saved, err := r.s.saveTidyReport(r.ctx, r.rep, r.rev)
	if err != nil {
		r.saveErr = err
		r.stopped = true
		return err
	}
	r.rep = saved
	r.rev = saved.Rev
	return nil
}

func (r *tidyRun) addItem(it store.ClientTidyItem) int {
	r.rep.Items = append(r.rep.Items, it)
	return len(r.rep.Items) - 1
}

func (s *Service) runWeeklyTidy(ctx context.Context, bizID string, now time.Time, claimed store.ClientTidyReport, resume bool) (store.ClientTidyReport, error) {
	deadline := time.Now().Add(weeklyTidyWorkBudget)
	if d, ok := ctx.Deadline(); ok && d.Add(-weeklyTidySaveMargin).Before(deadline) {
		deadline = d.Add(-weeklyTidySaveMargin)
	}
	run := &tidyRun{s: s, ctx: ctx, bizID: bizID, rev: claimed.Rev, deadline: deadline}

	rep := store.ClientTidyReport{
		BusinessID:    bizID,
		LastRunAt:     now,
		NextRunAt:     now.Add(WeeklyTidyInterval),
		Status:        "ok",
		RunningUntil:  claimed.RunningUntil,
		RunInProgress: true,
		Undone:        claimed.Undone,
	}
	if resume {
		// Continue an unfinished run and keep everything it already recorded.
		rep.Items = append([]store.ClientTidyItem(nil), claimed.Items...)
		if !claimed.LastRunAt.IsZero() {
			rep.LastRunAt = claimed.LastRunAt
		}
		if err := s.reconcilePendingTidy(ctx, bizID, &rep); err != nil {
			return rep, err
		}
	}
	run.rep = rep
	for _, it := range rep.Items {
		if it.Kind == "flagged" {
			run.flagged++
		} else {
			run.changes++
		}
	}

	if enabled, err := s.clientsAIEnabled(ctx, bizID); err != nil {
		return rep, err
	} else if !enabled {
		rep.Status = "off"
		rep.Message = "Weekly AI tidy stopped because AI organizing of client data was turned off. Earlier changes can still be undone."
		rep.RunInProgress = false
		rep.Incomplete = false
		return rep, nil
	}

	active, err := s.listAllActiveClients(ctx, bizID, tidyMaxActiveClients)
	if err != nil {
		return rep, err
	}
	if len(active) == 0 {
		if len(rep.Items) == 0 {
			rep.Message = "No active clients to tidy yet. The weekly AI tidy will check again soon."
		}
		rep.NoClients = true
		rep.NextRunAt = now.Add(weeklyTidyRetrySoon)
		return rep, nil
	}

	// Consult Gemini using the existing Clients AI budget share.
	var aiPlan AITidyPlan
	if s.AI == nil || !s.AI.Configured() {
		rep.Status = "not_configured"
		rep.Message = "Weekly AI tidy is not configured right now."
		return rep, nil
	}
	aiCtx, cancel := context.WithTimeout(ctx, weeklyTidyAIBudget)
	plan, aiStatus, aiMsg, err := s.AI.TidyClients(aiCtx, active)
	cancel()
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

	// Changes already recorded by an unfinished earlier run.
	doneFormat := map[string]bool{}
	donePair := map[string]bool{}
	for _, it := range rep.Items {
		switch it.Kind {
		case "format":
			doneFormat[it.ClientID] = true
		case "merged", "flagged":
			donePair[pairKey(it.ClientID, it.SourceClientID)] = true
		}
	}

	// 1. Safe reversible formatting fixes (phone, email, name, company).
	for _, orig := range active {
		if enabled, err := s.clientsAIEnabled(ctx, bizID); err != nil {
			return run.rep, err
		} else if !enabled {
			run.rep.Status = "off"
			run.rep.Message = "Weekly AI tidy stopped because AI organizing of client data was turned off. Earlier changes can still be undone."
			run.rep.RunInProgress = false
			run.rep.Incomplete = false
			return run.rep, nil
		}
		if run.outOfTime() {
			break
		}
		cur := byID[orig.ID]
		if cur.Status != store.ClientStatusActive || doneFormat[cur.ID] {
			continue
		}
		newName := cur.DisplayName
		newEmail := cur.Email
		newPhone := cur.Phone
		newCompany := cur.CompanyName
		var notes []string
		skips := run.rep.Undone

		if cur.Phone != "" {
			if pretty := FormatPhoneDisplay(cur.Phone); pretty != "" && pretty != cur.Phone &&
				!formatUndoneBefore(skips, cur.ID, "phone", cur.Phone, pretty) {
				newPhone = pretty
				notes = append(notes, fmt.Sprintf("Phone changed from %s to %s", cur.Phone, pretty))
			}
		}
		if cur.Email != "" {
			if norm := NormalizeEmail(cur.Email); norm != "" && norm != cur.Email &&
				!formatUndoneBefore(skips, cur.ID, "email", cur.Email, norm) {
				newEmail = norm
				notes = append(notes, fmt.Sprintf("Email changed from %s to %s", cur.Email, norm))
			}
		}
		if cur.DisplayName != "" {
			if tidy := TidyName(cur.DisplayName); tidy != "" && tidy != cur.DisplayName && sameNormalizedText(cur.DisplayName, tidy) &&
				!formatUndoneBefore(skips, cur.ID, "displayName", cur.DisplayName, tidy) {
				newName = tidy
				notes = append(notes, fmt.Sprintf("Name changed from %s to %s", cur.DisplayName, tidy))
			}
		}
		if f, ok := aiFormats[cur.ID]; ok {
			if f.DisplayName != "" && f.DisplayName != newName && sameNormalizedText(cur.DisplayName, f.DisplayName) &&
				!formatUndoneBefore(skips, cur.ID, "displayName", cur.DisplayName, f.DisplayName) {
				newName = f.DisplayName
				notes = append(notes, fmt.Sprintf("Name changed from %s to %s", cur.DisplayName, f.DisplayName))
			}
			if f.CompanyName != "" && f.CompanyName != newCompany && sameNormalizedText(cur.CompanyName, f.CompanyName) &&
				!formatUndoneBefore(skips, cur.ID, "companyName", cur.CompanyName, f.CompanyName) {
				newCompany = f.CompanyName
				notes = append(notes, fmt.Sprintf("Company name changed from %s to %s", cur.CompanyName, f.CompanyName))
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
		addPrev := func(key, label, val string) {
			next.Fields = append(next.Fields, store.ClientField{
				ID:              newID("cf"),
				Key:             key,
				Label:           label,
				Value:           val,
				Current:         false,
				SourceKind:      store.ClientSourceAIWeeklyTidy,
				SourceActorID:   weeklyTidyActorID,
				SourceActorName: weeklyTidyActorName,
				OriginClientID:  cur.ID,
				RecordedAt:      now,
			})
		}
		if newName != cur.DisplayName && cur.DisplayName != "" {
			addPrev("previous_name", "Previous name", cur.DisplayName)
		}
		if newPhone != cur.Phone && cur.Phone != "" {
			addPrev("previous_phone", "Previous phone", cur.Phone)
		}
		if newEmail != cur.Email && cur.Email != "" {
			addPrev("previous_email", "Previous email", cur.Email)
		}
		next.DisplayName = newName
		next.Email = newEmail
		next.EmailNormalized = NormalizeEmail(newEmail)
		next.Phone = newPhone
		next.PhoneNormalized = NormalizePhone(newPhone)
		next.CompanyName = newCompany
		next.UpdatedAt = now
		next.Rev = cur.Rev + 1

		shown := next
		summary := tidyFormatSummary(displayLabel(shown), notes)
		item := store.ClientTidyItem{
			ID:              newID("tdy"),
			Kind:            "format",
			ClientID:        next.ID,
			ClientName:      displayLabel(shown),
			ClientCreatedBy: next.CreatedBy,
			Summary:         summary,
			Before:          &before,
			After:           &after,
			Pending:         true,
		}
		// Record the change before applying it, so a cut-off request still
		// leaves an undoable record.
		idx := run.addItem(item)
		if err := run.persist(); err != nil {
			return run.rep, err
		}
		idx = findTidyItem(run.rep.Items, item.ID)

		if enabled, err := s.clientsAIEnabled(ctx, bizID); err != nil {
			return run.rep, err
		} else if !enabled {
			if idx >= 0 {
				run.rep.Items = append(run.rep.Items[:idx:idx], run.rep.Items[idx+1:]...)
			}
			run.rep.Status = "off"
			run.rep.Message = "Weekly AI tidy stopped because AI organizing of client data was turned off. Earlier changes can still be undone."
			run.rep.RunInProgress = false
			run.rep.Incomplete = false
			_ = run.persist()
			return run.rep, nil
		}
		ok, cerr := s.Store.CompareAndSwapClient(ctx, next, cur.Rev, true)
		if cerr != nil || !ok {
			if idx >= 0 {
				run.rep.Items = append(run.rep.Items[:idx:idx], run.rep.Items[idx+1:]...)
				_ = run.persist()
			}
			continue
		}
		byID[cur.ID] = next
		run.changes++
		if idx >= 0 {
			run.rep.Items[idx].Pending = false
		}
		if err := run.persist(); err != nil {
			return run.rep, err
		}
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
	}

	// 2. Collect duplicate candidate pairs.
	// Hard matches (same normalised phone or email) may be combined.
	// Pairs only proposed by AI are flagged for review, never combined.
	type dupPair struct {
		aID    string
		bID    string
		reason string
		hard   bool
	}
	var pairs []dupPair
	pairIdx := map[string]int{}
	addPair := func(aID, bID, reason string, hard bool) {
		if aID == "" || bID == "" || aID == bID {
			return
		}
		pk := pairKey(aID, bID)
		if i, ok := pairIdx[pk]; ok {
			if hard && !pairs[i].hard {
				pairs[i].hard = true
				pairs[i].reason = reason
			}
			return
		}
		pairIdx[pk] = len(pairs)
		pairs = append(pairs, dupPair{aID: aID, bID: bID, reason: reason, hard: hard})
	}

	byPhone := map[string][]string{}
	byEmail := map[string][]string{}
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
	groupPairs := func(groups map[string][]string, reason string) {
		keys := make([]string, 0, len(groups))
		for k := range groups {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			ids := groups[k]
			for i := 0; i < len(ids); i++ {
				for j := i + 1; j < len(ids); j++ {
					addPair(ids[i], ids[j], reason, true)
				}
			}
		}
	}
	groupPairs(byPhone, "Same phone number")
	groupPairs(byEmail, "Same email address")
	for _, d := range aiPlan.Duplicates {
		reason := d.Reason
		if reason == "" {
			reason = "Matching client details"
		}
		addPair(d.ClientID, d.OtherClientID, reason, false)
	}

	// 3. Evaluate each candidate pair: auto-merge only when safe; otherwise flag!
	mergedAway := map[string]bool{}
	aiActor := store.Member{
		BusinessID: bizID,
		UserID:     weeklyTidyActorID,
		Name:       weeklyTidyActorName,
		Role:       store.RoleAdmin,
	}

	flag := func(a, b store.Client, summary, reason string) error {
		if run.flagged >= tidyMaxFlagged {
			return nil
		}
		run.flagged++
		run.addItem(store.ClientTidyItem{
			ID:              newID("tdy"),
			Kind:            "flagged",
			ClientID:        a.ID,
			ClientName:      displayLabel(a),
			ClientCreatedBy: a.CreatedBy,
			SourceClientID:  b.ID,
			SourceName:      displayLabel(b),
			SourceCreatedBy: b.CreatedBy,
			Summary:         summary,
			Reason:          reason,
		})
		return run.persist()
	}

	for _, pair := range pairs {
		if enabled, err := s.clientsAIEnabled(ctx, bizID); err != nil {
			return run.rep, err
		} else if !enabled {
			run.rep.Status = "off"
			run.rep.Message = "Weekly AI tidy stopped because AI organizing of client data was turned off. Earlier changes can still be undone."
			run.rep.RunInProgress = false
			run.rep.Incomplete = false
			return run.rep, nil
		}
		if run.outOfTime() {
			break
		}
		if mergedAway[pair.aID] || mergedAway[pair.bID] {
			continue
		}
		if donePair[pairKey(pair.aID, pair.bID)] {
			continue
		}
		// Respect a merge an Admin undid earlier, including from client details.
		if mergeUndoneBefore(run.rep.Undone, pair.aID, pair.bID) {
			continue
		}
		a, okA := byID[pair.aID]
		b, okB := byID[pair.bID]
		if !okA || !okB || a.Status != store.ClientStatusActive || b.Status != store.ClientStatusActive {
			continue
		}

		if hasConflictingIdentity(a, b) {
			if err := flag(a, b, tidyFlagSummary(displayLabel(a), displayLabel(b)),
				pair.reason+", but they have different ID numbers so they were not combined."); err != nil {
				return run.rep, err
			}
			continue
		}
		if !NamesCompatible(a.DisplayName, b.DisplayName) {
			if err := flag(a, b, tidyFlagSummary(displayLabel(a), displayLabel(b)),
				pair.reason+", but the names differ so they were not combined."); err != nil {
				return run.rep, err
			}
			continue
		}
		if !pair.hard {
			// AI-only proposal without a shared phone or email: two different
			// people can share a name, so ask a person to check.
			if err := flag(a, b, tidyFlagSummary(displayLabel(a), displayLabel(b)),
				"AI suggested these may be the same client ("+pair.reason+"), but they do not share a phone number or email address, so they were not combined. Combine them yourself if they are the same client."); err != nil {
				return run.rep, err
			}
			continue
		}

		target, source := chooseMergeTarget(a, b)
		item := store.ClientTidyItem{
			ID:              newID("tdy"),
			Kind:            "merged",
			ClientID:        target.ID,
			ClientName:      displayLabel(target),
			ClientCreatedBy: target.CreatedBy,
			SourceClientID:  source.ID,
			SourceName:      displayLabel(source),
			SourceCreatedBy: source.CreatedBy,
			Summary:         tidyMergeSummary(displayLabel(source), displayLabel(target), pair.reason),
			Reason:          pair.reason,
			Pending:         true,
		}
		run.addItem(item)
		if err := run.persist(); err != nil {
			return run.rep, err
		}
		if enabled, err := s.clientsAIEnabled(ctx, bizID); err != nil {
			return run.rep, err
		} else if !enabled {
			idx := findTidyItem(run.rep.Items, item.ID)
			if idx >= 0 {
				run.rep.Items = append(run.rep.Items[:idx:idx], run.rep.Items[idx+1:]...)
				_ = run.persist()
			}
			run.rep.Status = "off"
			run.rep.Message = "Weekly AI tidy stopped because AI organizing of client data was turned off. Earlier changes can still be undone."
			run.rep.RunInProgress = false
			run.rep.Incomplete = false
			return run.rep, nil
		}

		merged, snap, merr := s.Merge(ctx, aiActor, target.ID, source.ID)
		idx := findTidyItem(run.rep.Items, item.ID)
		if merr != nil {
			if idx >= 0 {
				run.rep.Items = append(run.rep.Items[:idx:idx], run.rep.Items[idx+1:]...)
				_ = run.persist()
			}
			continue
		}
		mergedAway[source.ID] = true
		byID[target.ID] = merged
		source.Status = store.ClientStatusMerged
		byID[source.ID] = source
		run.changes++
		if idx >= 0 {
			run.rep.Items[idx].Pending = false
			run.rep.Items[idx].MergeID = snap.ID
			run.rep.Items[idx].ClientName = displayLabel(merged)
			run.rep.Items[idx].Summary = tidyMergeSummary(displayLabel(source), displayLabel(merged), pair.reason)
		}
		if err := run.persist(); err != nil {
			return run.rep, err
		}
	}

	rep = run.rep
	if err := s.reconcilePendingTidy(ctx, bizID, &rep); err != nil {
		return rep, err
	}
	if run.stopped {
		rep.Incomplete = true
		rep.NextRunAt = now.Add(weeklyTidyRetryContinue)
		rep.Message = "The weekly AI tidy checked part of the client list and will continue shortly."
	} else {
		rep.Incomplete = false
	}
	if len(rep.Items) == 0 && rep.Message == "" {
		rep.Message = "All client records look tidy this week."
	}
	return rep, nil
}

func findTidyItem(items []store.ClientTidyItem, id string) int {
	for i := range items {
		if items[i].ID == id {
			return i
		}
	}
	return -1
}

// reconcilePendingTidy settles items recorded just before they were applied
// when the request was cut off in between. Applied changes are kept (and made
// undoable); changes that never happened are dropped.
func (s *Service) reconcilePendingTidy(ctx context.Context, bizID string, rep *store.ClientTidyReport) error {
	var merges []store.ClientMergeSnapshot
	loaded := false
	out := make([]store.ClientTidyItem, 0, len(rep.Items))
	for _, it := range rep.Items {
		if !it.Pending {
			out = append(out, it)
			continue
		}
		switch it.Kind {
		case "format":
			cur, err := s.Store.GetClient(ctx, bizID, it.ClientID)
			if err != nil || it.After == nil || cur.Status == store.ClientStatusRemoved {
				continue
			}
			if snapshotMatches(cur, it.After) && (it.Before == nil || !snapshotEqual(*it.Before, *it.After)) {
				it.Pending = false
				out = append(out, it)
			}
		case "merged":
			if !loaded {
				var err error
				merges, err = s.Store.ListClientMerges(ctx, bizID)
				if err != nil {
					return err
				}
				loaded = true
			}
			src, err := s.Store.GetClient(ctx, bizID, it.SourceClientID)
			if err != nil || src.Status != store.ClientStatusMerged || src.MergedIntoID != it.ClientID {
				continue
			}
			var best *store.ClientMergeSnapshot
			for i := range merges {
				m := merges[i]
				if m.TargetClientID != it.ClientID || m.SourceClientID != it.SourceClientID || m.ActorID != weeklyTidyActorID {
					continue
				}
				if best == nil || m.CreatedAt.After(best.CreatedAt) {
					best = &merges[i]
				}
			}
			if best == nil {
				continue
			}
			it.Pending = false
			it.MergeID = best.ID
			if best.Undone {
				it.Undone = true
			}
			out = append(out, it)
		}
	}
	rep.Items = out
	return nil
}

func snapshotEqual(a, b store.ClientTidySnapshot) bool {
	return a == b
}

func snapshotMatches(c store.Client, s *store.ClientTidySnapshot) bool {
	return c.DisplayName == s.DisplayName && c.Email == s.Email && c.Phone == s.Phone && c.CompanyName == s.CompanyName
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
	if err := s.reconcilePendingTidy(ctx, actor.BusinessID, &rep); err != nil {
		return store.Client{}, err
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
	if item.Redacted {
		return store.Client{}, fmt.Errorf("%w: this client was removed under POPIA", ErrBadInput)
	}

	now := s.now()
	var restored store.Client
	var skips []store.ClientTidySkip
	switch item.Kind {
	case "merged":
		if item.MergeID == "" {
			return store.Client{}, ErrBadInput
		}
		target, _, uerr := s.UndoMerge(ctx, actor, item.ClientID, item.MergeID)
		if uerr != nil {
			snap, gerr := s.Store.GetClientMerge(ctx, actor.BusinessID, item.MergeID)
			if gerr != nil || !snap.Undone {
				return store.Client{}, uerr
			}
			target, _ = s.Store.GetClient(ctx, actor.BusinessID, item.ClientID)
		}
		restored = target
		skips = append(skips, store.ClientTidySkip{Kind: "merge", ClientID: item.ClientID, OtherID: item.SourceClientID})
	case "format":
		if item.Before == nil || item.After == nil {
			return store.Client{}, ErrBadInput
		}
		before, after := *item.Before, *item.After
		// Remember every field this change touched, so next week does not redo it.
		if before.DisplayName != after.DisplayName {
			skips = append(skips, store.ClientTidySkip{Kind: "format", ClientID: item.ClientID, Field: "displayName", Before: before.DisplayName, After: after.DisplayName})
		}
		if before.Email != after.Email {
			skips = append(skips, store.ClientTidySkip{Kind: "format", ClientID: item.ClientID, Field: "email", Before: before.Email, After: after.Email})
		}
		if before.Phone != after.Phone {
			skips = append(skips, store.ClientTidySkip{Kind: "format", ClientID: item.ClientID, Field: "phone", Before: before.Phone, After: after.Phone})
		}
		if before.CompanyName != after.CompanyName {
			skips = append(skips, store.ClientTidySkip{Kind: "format", ClientID: item.ClientID, Field: "companyName", Before: before.CompanyName, After: after.CompanyName})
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
			changed := false
			// Only restore a field that still holds the value the tidy wrote,
			// so later manual edits are kept.
			if before.DisplayName != after.DisplayName && cur.DisplayName == after.DisplayName {
				next.DisplayName = before.DisplayName
				next.NeedsName = strings.TrimSpace(next.DisplayName) == ""
				changed = true
			}
			if before.Email != after.Email && cur.Email == after.Email {
				next.Email = before.Email
				next.EmailNormalized = NormalizeEmail(before.Email)
				changed = true
			}
			if before.Phone != after.Phone && cur.Phone == after.Phone {
				next.Phone = before.Phone
				next.PhoneNormalized = NormalizePhone(before.Phone)
				changed = true
			}
			if before.CompanyName != after.CompanyName && cur.CompanyName == after.CompanyName {
				next.CompanyName = before.CompanyName
				changed = true
			}
			if !changed {
				restored = MaskClientForResponse(cur)
				saved = true
				break
			}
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

	// Mark the item undone and remember the undo for future weekly runs.
	for attempt := 0; attempt < 8; attempt++ {
		fresh, fok, ferr := s.Store.GetClientTidyReport(ctx, actor.BusinessID)
		if ferr != nil {
			return store.Client{}, ferr
		}
		if !fok {
			return store.Client{}, ErrNotFound
		}
		found := false
		for i := range fresh.Items {
			if fresh.Items[i].ID == changeID {
				fresh.Items[i].Undone = true
				t := now
				fresh.Items[i].UndoneAt = &t
				fresh.Items[i].UndoneBy = actor.UserID
				found = true
			}
		}
		_ = found
		for _, sk := range skips {
			fresh.Undone = addTidySkip(fresh.Undone, sk)
		}
		oldRev := fresh.Rev
		fresh.Rev = oldRev + 1
		fitTidyReport(&fresh)
		ok, cerr := s.Store.CompareAndSwapClientTidyReport(ctx, fresh, oldRev, true)
		if cerr != nil {
			return store.Client{}, cerr
		}
		if ok {
			return restored, nil
		}
	}
	return restored, errors.New("could not record the undo in the weekly tidy report; please try again")
}

// rememberUndoneMerge records a merge undone from client details so the weekly
// tidy does not combine the same pair again.
func (s *Service) rememberUndoneMerge(ctx context.Context, bizID, targetID, sourceID string) {
	if targetID == "" || sourceID == "" {
		return
	}
	for attempt := 0; attempt < 6; attempt++ {
		rep, exists, err := s.Store.GetClientTidyReport(ctx, bizID)
		if err != nil {
			return
		}
		if !exists {
			rep = store.ClientTidyReport{BusinessID: bizID, Status: "pending"}
		}
		rep.Undone = addTidySkip(rep.Undone, store.ClientTidySkip{Kind: "merge", ClientID: targetID, OtherID: sourceID})
		for i := range rep.Items {
			it := &rep.Items[i]
			if it.Kind == "merged" && !it.Undone && pairKey(it.ClientID, it.SourceClientID) == pairKey(targetID, sourceID) {
				it.Undone = true
			}
		}
		oldRev := rep.Rev
		rep.Rev = oldRev + 1
		ok, cerr := s.Store.CompareAndSwapClientTidyReport(ctx, rep, oldRev, exists)
		if cerr == nil && ok {
			return
		}
	}
}

// scrubTidyReportForRemovedClient removes a POPIA-removed client's personal
// data from the stored weekly tidy report and remembered undos.
func (s *Service) scrubTidyReportForRemovedClient(ctx context.Context, bizID, clientID string) error {
	for attempt := 0; attempt < 8; attempt++ {
		rep, exists, err := s.Store.GetClientTidyReport(ctx, bizID)
		if err != nil {
			return err
		}
		if !exists {
			return nil
		}
		changed := false
		for i := range rep.Items {
			it := &rep.Items[i]
			isTarget := it.ClientID == clientID
			isSource := it.SourceClientID == clientID
			if !isTarget && !isSource {
				continue
			}
			changed = true
			it.Redacted = true
			it.Before = nil
			it.After = nil
			it.Reason = ""
			if isTarget {
				it.ClientName = "(removed)"
			}
			if isSource {
				it.SourceName = "(removed)"
			}
			switch it.Kind {
			case "format":
				it.Summary = "Formatted a client record that was later removed under POPIA"
			case "merged":
				it.Summary = "Combined client records; one was later removed under POPIA"
			default:
				it.Summary = "Flagged client records for review; one was later removed under POPIA"
			}
		}
		kept := rep.Undone[:0:0]
		for _, sk := range rep.Undone {
			if sk.ClientID == clientID || sk.OtherID == clientID {
				changed = true
				continue
			}
			kept = append(kept, sk)
		}
		rep.Undone = kept
		if !changed {
			return nil
		}
		oldRev := rep.Rev
		rep.Rev = oldRev + 1
		ok, cerr := s.Store.CompareAndSwapClientTidyReport(ctx, rep, oldRev, true)
		if cerr != nil {
			return cerr
		}
		if ok {
			return nil
		}
	}
	return errors.New("could not scrub the weekly tidy report")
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

// joinPhrases joins phrases as "a", "a and b" or "a, b and c".
func joinPhrases(parts []string) string {
	switch len(parts) {
	case 0:
		return ""
	case 1:
		return parts[0]
	case 2:
		return parts[0] + " and " + parts[1]
	}
	return strings.Join(parts[:len(parts)-1], ", ") + " and " + parts[len(parts)-1]
}

func sameTidyName(a, b string) bool {
	return strings.EqualFold(strings.Join(strings.Fields(a), " "), strings.Join(strings.Fields(b), " "))
}

// tidyFormatSummary reads like "Zanele Khumalo: Phone changed from 0824445555 to +27 82 444 5555".
// The name is left off when the sentence already shows it, for example after a name change.
func tidyFormatSummary(clientName string, notes []string) string {
	body := joinPhrases(notes)
	name := strings.TrimSpace(clientName)
	if body == "" {
		return name
	}
	if name == "" || strings.Contains(strings.ToLower(body), strings.ToLower(name)) {
		return body
	}
	return name + ": " + body
}

func tidyBecause(reason string) string {
	r := strings.TrimSpace(reason)
	if r == "" {
		return ""
	}
	low := strings.ToLower(r[:1]) + r[1:]
	if strings.HasPrefix(strings.ToLower(r), "same ") {
		return " because they have the " + low
	}
	return " (" + r + ")"
}

func tidyMergeSummary(source, target, reason string) string {
	if sameTidyName(source, target) {
		return "Combined two records for " + target + tidyBecause(reason)
	}
	return "Combined " + source + " into " + target + tidyBecause(reason)
}

func tidyFlagSummary(a, b string) string {
	if sameTidyName(a, b) {
		return "Flagged two records named " + a + " for review"
	}
	return "Flagged " + a + " and " + b + " for review"
}

// naturalTidySummary rewrites summaries saved by earlier runs, which used
// arrows and quoted values, into the plain wording used now.
func naturalTidySummary(it store.ClientTidyItem) string {
	if it.Redacted {
		return it.Summary
	}
	switch it.Kind {
	case "format":
		if it.Before == nil || it.After == nil {
			return it.Summary
		}
		var notes []string
		if it.Before.Phone != it.After.Phone {
			notes = append(notes, fmt.Sprintf("Phone changed from %s to %s", it.Before.Phone, it.After.Phone))
		}
		if it.Before.Email != it.After.Email {
			notes = append(notes, fmt.Sprintf("Email changed from %s to %s", it.Before.Email, it.After.Email))
		}
		if it.Before.DisplayName != it.After.DisplayName {
			notes = append(notes, fmt.Sprintf("Name changed from %s to %s", it.Before.DisplayName, it.After.DisplayName))
		}
		if it.Before.CompanyName != it.After.CompanyName {
			notes = append(notes, fmt.Sprintf("Company name changed from %s to %s", it.Before.CompanyName, it.After.CompanyName))
		}
		if len(notes) == 0 {
			return it.Summary
		}
		return tidyFormatSummary(it.ClientName, notes)
	case "merged":
		if it.SourceName == "" || it.ClientName == "" {
			return it.Summary
		}
		return tidyMergeSummary(it.SourceName, it.ClientName, it.Reason)
	case "flagged":
		if it.SourceName == "" || it.ClientName == "" {
			return it.Summary
		}
		return tidyFlagSummary(it.ClientName, it.SourceName)
	}
	return it.Summary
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
