package clients

import (
	"context"
	"fmt"
	"strings"

	"github.com/thoughtful-za/signing/internal/store"
)

// OrganizeSummary is a count-only picture of this business's visible clients.
// It never includes ID, passport, tax or bank numbers.
type OrganizeSummary struct {
	People             int `json:"people"`
	Companies          int `json:"companies"`
	MissingEmail       int `json:"missingEmail"`
	MissingPhone       int `json:"missingPhone"`
	WaitingToSign      int `json:"waitingToSign"`
	SignedAgreements   int `json:"signedAgreements"`
	PossibleDuplicates int `json:"possibleDuplicates"`
}

// ComparePair is a same-business comparison of two client records.
type ComparePair struct {
	ClientID      string   `json:"clientId"`
	ClientName    string   `json:"clientName"`
	OtherClientID string   `json:"otherClientId"`
	OtherName     string   `json:"otherName"`
	Shared        []string `json:"shared"`
	Differences   []string `json:"differences"`
}

// AutofillSuggestion reuses a detail this business already holds on another
// record of the same person or company. It never invents a value.
type AutofillSuggestion struct {
	ID             string `json:"id"`
	ClientID       string `json:"clientId"`
	ClientName     string `json:"clientName"`
	Field          string `json:"field"`
	ProposedValue  string `json:"proposedValue"`
	SourceClientID string `json:"sourceClientId"`
	SourceName     string `json:"sourceName"`
	Reason         string `json:"reason"`
}

// OrganizeResult is the modest organizing view shown while the Admin opt-in is on.
type OrganizeResult struct {
	Enabled     bool                 `json:"enabled"`
	Message     string               `json:"message,omitempty"`
	Summary     OrganizeSummary      `json:"summary"`
	Comparisons []ComparePair        `json:"comparisons"`
	Autofill    []AutofillSuggestion `json:"autofill"`
}

func (s *Service) Organize(ctx context.Context, actor store.Member) (OrganizeResult, error) {
	enabled, err := s.clientsAIEnabled(ctx, actor.BusinessID)
	if err != nil {
		return OrganizeResult{}, err
	}
	out := OrganizeResult{
		Enabled:     enabled,
		Comparisons: []ComparePair{},
		Autofill:    []AutofillSuggestion{},
	}
	if !enabled {
		out.Message = clientsAIOffMessage(actor.Role)
		return out, nil
	}

	if _, err := s.applyFormattingOnlyChanges(ctx, actor.BusinessID); err != nil {
		return OrganizeResult{}, err
	}

	vis, err := s.buildVisibility(ctx, actor)
	if err != nil {
		return OrganizeResult{}, err
	}
	now := s.now()
	rawList, _, err := s.collectVisibleForFilter(ctx, actor.BusinessID, vis, "", 500, now)
	if err != nil {
		return OrganizeResult{}, err
	}

	byEmail := map[string][]store.Client{}
	byPhone := map[string][]store.Client{}
	byNamePhone := map[string][]store.Client{}
	byNameEmail := map[string][]store.Client{}

	for _, c := range rawList {
		if c.Kind == store.ClientKindCompany {
			out.Summary.Companies++
		} else {
			out.Summary.People++
		}
		if strings.TrimSpace(c.Email) == "" {
			out.Summary.MissingEmail++
		}
		if strings.TrimSpace(c.Phone) == "" {
			out.Summary.MissingPhone++
		}
		for _, l := range c.PackageLinks {
			switch l.Status {
			case "signed":
				out.Summary.SignedAgreements++
			case "sent", "half-signed", "pending_review":
				out.Summary.WaitingToSign++
			}
		}
		if c.EmailNormalized != "" {
			byEmail[c.EmailNormalized] = append(byEmail[c.EmailNormalized], c)
		}
		if c.PhoneNormalized != "" {
			byPhone[c.PhoneNormalized] = append(byPhone[c.PhoneNormalized], c)
		}
		nameKey := strings.ToLower(strings.TrimSpace(c.DisplayName))
		if nameKey != "" && c.PhoneNormalized != "" {
			k := nameKey + "|p|" + c.PhoneNormalized
			byNamePhone[k] = append(byNamePhone[k], c)
		}
		if nameKey != "" && c.EmailNormalized != "" {
			k := nameKey + "|e|" + c.EmailNormalized
			byNameEmail[k] = append(byNameEmail[k], c)
		}
	}

	seenPair := map[string]bool{}
	addCompare := func(a, b store.Client) {
		k1, k2 := a.ID, b.ID
		if k1 > k2 {
			k1, k2 = k2, k1
			a, b = b, a
		}
		pk := k1 + ":" + k2
		if seenPair[pk] || len(out.Comparisons) >= 8 {
			return
		}
		seenPair[pk] = true
		out.Summary.PossibleDuplicates++
		pair := ComparePair{
			ClientID:      a.ID,
			ClientName:    displayOrNeedsName(a.DisplayName),
			OtherClientID: b.ID,
			OtherName:     displayOrNeedsName(b.DisplayName),
		}
		pair.Shared, pair.Differences = compareClientFacts(a, b)
		out.Comparisons = append(out.Comparisons, pair)
	}
	for _, group := range byEmail {
		for i := 0; i < len(group); i++ {
			for j := i + 1; j < len(group); j++ {
				addCompare(group[i], group[j])
			}
		}
	}
	for _, group := range byPhone {
		for i := 0; i < len(group); i++ {
			for j := i + 1; j < len(group); j++ {
				addCompare(group[i], group[j])
			}
		}
	}

	// Identity checks use the stored records, because the view above masks
	// ID and passport numbers. The numbers themselves are never returned.
	rawByID := map[string]store.Client{}
	rawOf := func(c store.Client) store.Client {
		if got, ok := rawByID[c.ID]; ok {
			return got
		}
		full, err := s.Store.GetClient(ctx, actor.BusinessID, c.ID)
		if err != nil {
			rawByID[c.ID] = c
			return c
		}
		rawByID[c.ID] = full
		return full
	}

	addFill := func(target, source store.Client, field, value, reason string) {
		if !canEditClient(actor, target) {
			return
		}
		if strings.TrimSpace(value) == "" || len(out.Autofill) >= 8 {
			return
		}
		out.Autofill = append(out.Autofill, AutofillSuggestion{
			ID:             fmt.Sprintf("fill:%s:%s:%s", target.ID, field, source.ID),
			ClientID:       target.ID,
			ClientName:     displayOrNeedsName(target.DisplayName),
			Field:          field,
			ProposedValue:  value,
			SourceClientID: source.ID,
			SourceName:     displayOrNeedsName(source.DisplayName),
			Reason:         reason,
		})
	}

	clearlySame := func(target, source store.Client) bool {
		if target.Kind != source.Kind {
			return false
		}
		if hasConflictingIdentity(rawOf(target), rawOf(source)) {
			return false
		}
		// If the other contact is present on both and differs, they may be
		// different people who share a name and one contact.
		if target.EmailNormalized != "" && source.EmailNormalized != "" && target.EmailNormalized != source.EmailNormalized {
			return false
		}
		if target.PhoneNormalized != "" && source.PhoneNormalized != "" && target.PhoneNormalized != source.PhoneNormalized {
			return false
		}
		return true
	}

	type fillCand struct {
		source store.Client
		value  string
		norm   string
	}
	seenFill := map[string]bool{}
	tryFillGroup := func(group []store.Client) {
		for i := range group {
			target := group[i]
			collect := func(field string, empty bool, valueOf func(store.Client) (string, string)) {
				if !empty {
					return
				}
				key := target.ID + ":" + field
				if seenFill[key] {
					return
				}
				var cands []fillCand
				norms := map[string]bool{}
				for j := range group {
					if i == j {
						continue
					}
					source := group[j]
					if !clearlySame(target, source) {
						continue
					}
					val, norm := valueOf(source)
					if strings.TrimSpace(val) == "" {
						continue
					}
					if norm == "" {
						norm = strings.ToLower(strings.TrimSpace(val))
					}
					cands = append(cands, fillCand{source: source, value: val, norm: norm})
					norms[norm] = true
				}
				// Only reuse a detail when every matching record agrees.
				if len(cands) == 0 || len(norms) != 1 {
					return
				}
				seenFill[key] = true
				src := cands[0]
				label := field
				if field == "companyName" {
					label = "company name"
				}
				addFill(target, src.source, field, src.value, fmt.Sprintf("Same name and matching contact as %s, who already has this %s on this business.", displayOrNeedsName(src.source.DisplayName), label))
			}
			collect("email", strings.TrimSpace(target.Email) == "", func(c store.Client) (string, string) { return c.Email, c.EmailNormalized })
			collect("phone", strings.TrimSpace(target.Phone) == "", func(c store.Client) (string, string) { return c.Phone, c.PhoneNormalized })
			collect("companyName", strings.TrimSpace(target.CompanyName) == "", func(c store.Client) (string, string) { return c.CompanyName, "" })
		}
	}
	for _, group := range byNamePhone {
		tryFillGroup(group)
	}
	for _, group := range byNameEmail {
		tryFillGroup(group)
	}

	if out.Comparisons == nil {
		out.Comparisons = []ComparePair{}
	}
	if out.Autofill == nil {
		out.Autofill = []AutofillSuggestion{}
	}
	return out, nil
}

func displayOrNeedsName(name string) string {
	if strings.TrimSpace(name) == "" {
		return "(needs a name)"
	}
	return name
}

func compareClientFacts(a, b store.Client) (shared, differences []string) {
	add := func(label, av, bv string) {
		av = strings.TrimSpace(av)
		bv = strings.TrimSpace(bv)
		if av == "" && bv == "" {
			return
		}
		if strings.EqualFold(av, bv) && av != "" {
			shared = append(shared, label+": "+av)
			return
		}
		if av == "" {
			differences = append(differences, label+" is missing on "+displayOrNeedsName(a.DisplayName))
			return
		}
		if bv == "" {
			differences = append(differences, label+" is missing on "+displayOrNeedsName(b.DisplayName))
			return
		}
		differences = append(differences, label+" differs")
	}
	add("Name", a.DisplayName, b.DisplayName)
	add("Email", a.Email, b.Email)
	add("Phone", a.Phone, b.Phone)
	add("Company", a.CompanyName, b.CompanyName)
	if shared == nil {
		shared = []string{}
	}
	if differences == nil {
		differences = []string{}
	}
	return shared, differences
}

// applyFormattingOnlyChanges formats client phone, email, name and company
// values into their standard form when AI organizing is on. It only changes a
// value when the new value is the same value, checked here on the server. Each
// change is recorded in the weekly tidy report so an Admin can undo it, and a
// change an Admin undid is not applied again. It runs as the organizing
// process, not as the member who opened the page.
func (s *Service) applyFormattingOnlyChanges(ctx context.Context, bizID string) (int, error) {
	enabled, err := s.clientsAIEnabled(ctx, bizID)
	if err != nil || !enabled {
		return 0, err
	}
	rep, exists, err := s.Store.GetClientTidyReport(ctx, bizID)
	if err != nil {
		return 0, err
	}
	now := s.now()
	if exists && rep.RunInProgress && rep.RunningUntil != nil && now.Before(*rep.RunningUntil) {
		// A weekly tidy run is writing the report; it formats records itself.
		return 0, nil
	}
	active, err := s.listAllActiveClients(ctx, bizID, tidyMaxActiveClients)
	if err != nil {
		return 0, err
	}
	applied := 0
	for _, c := range active {
		if c.Status != store.ClientStatusActive {
			continue
		}
		cur, err := s.Store.GetClient(ctx, bizID, c.ID)
		if err != nil || cur.Status != store.ClientStatusActive {
			continue
		}
		skips := rep.Undone
		newName, newEmail, newPhone, newCompany := cur.DisplayName, cur.Email, cur.Phone, cur.CompanyName
		var notes []string
		if cur.Phone != "" {
			if pretty := FormatPhoneDisplay(cur.Phone); pretty != "" && pretty != cur.Phone &&
				NormalizePhone(pretty) == NormalizePhone(cur.Phone) && NormalizePhone(cur.Phone) != "" &&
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
		if cur.CompanyName != "" {
			if tidy := TidyName(cur.CompanyName); tidy != "" && tidy != cur.CompanyName && sameNormalizedText(cur.CompanyName, tidy) &&
				!formatUndoneBefore(skips, cur.ID, "companyName", cur.CompanyName, tidy) {
				newCompany = tidy
				notes = append(notes, fmt.Sprintf("Company name changed from %s to %s", cur.CompanyName, tidy))
			}
		}
		if len(notes) == 0 {
			continue
		}
		// Re-check consent right before writing, so turning it off stops writes.
		if enabled, err := s.clientsAIEnabled(ctx, bizID); err != nil || !enabled {
			return applied, err
		}

		before := store.ClientTidySnapshot{DisplayName: cur.DisplayName, Email: cur.Email, Phone: cur.Phone, CompanyName: cur.CompanyName}
		after := store.ClientTidySnapshot{DisplayName: newName, Email: newEmail, Phone: newPhone, CompanyName: newCompany}
		next := cur
		addPrev := func(key, label, val string) {
			next.Fields = append(append([]store.ClientField(nil), next.Fields...), store.ClientField{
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

		item := store.ClientTidyItem{
			ID:              newID("tdy"),
			Kind:            "format",
			ClientID:        next.ID,
			ClientName:      displayLabel(next),
			ClientCreatedBy: next.CreatedBy,
			Summary:         tidyFormatSummary(displayLabel(next), notes),
			Before:          &before,
			After:           &after,
			Pending:         true,
		}
		// Record first so a cut-off request still leaves an undoable record.
		if !s.saveFormatItem(ctx, bizID, item, false) {
			continue
		}
		ok, cerr := s.Store.CompareAndSwapClient(ctx, next, cur.Rev, true)
		if cerr != nil || !ok {
			s.dropFormatItem(ctx, bizID, item.ID)
			continue
		}
		item.Pending = false
		s.saveFormatItem(ctx, bizID, item, true)
		applied++
		_ = s.Store.AppendClientHistory(ctx, store.ClientHistoryEvent{
			ID:         newID("ch"),
			BusinessID: bizID,
			ClientID:   next.ID,
			Action:     "ai_weekly_tidy",
			ActorID:    weeklyTidyActorID,
			ActorName:  weeklyTidyActorName,
			ActorRole:  weeklyTidyActorRole,
			Summary:    item.Summary,
			CreatedAt:  now,
		})
	}
	return applied, nil
}

// saveFormatItem adds (or updates) a formatting item in the tidy report with a
// compare-and-swap retry. It returns false if the item could not be saved.
func (s *Service) saveFormatItem(ctx context.Context, bizID string, item store.ClientTidyItem, update bool) bool {
	for attempt := 0; attempt < 4; attempt++ {
		rep, exists, err := s.Store.GetClientTidyReport(ctx, bizID)
		if err != nil {
			return false
		}
		if !exists {
			rep = store.ClientTidyReport{BusinessID: bizID, Status: "ok"}
		}
		if update {
			found := false
			for i := range rep.Items {
				if rep.Items[i].ID == item.ID {
					rep.Items[i] = item
					found = true
				}
			}
			if !found {
				return false
			}
		} else {
			rep.Items = append(rep.Items, item)
		}
		oldRev := rep.Rev
		rep.Rev = oldRev + 1
		ok, err := s.Store.CompareAndSwapClientTidyReport(ctx, rep, oldRev, exists)
		if err == nil && ok {
			return true
		}
	}
	return false
}

func (s *Service) dropFormatItem(ctx context.Context, bizID, itemID string) {
	for attempt := 0; attempt < 4; attempt++ {
		rep, exists, err := s.Store.GetClientTidyReport(ctx, bizID)
		if err != nil || !exists {
			return
		}
		out := rep.Items[:0]
		for _, it := range rep.Items {
			if it.ID != itemID {
				out = append(out, it)
			}
		}
		rep.Items = out
		oldRev := rep.Rev
		rep.Rev = oldRev + 1
		if ok, err := s.Store.CompareAndSwapClientTidyReport(ctx, rep, oldRev, true); err == nil && ok {
			return
		}
	}
}
