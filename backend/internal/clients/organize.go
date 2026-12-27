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

	seenFill := map[string]bool{}
	tryFillGroup := func(group []store.Client) {
		for i := range group {
			for j := range group {
				if i == j {
					continue
				}
				target, source := group[i], group[j]
				if target.Email == "" && source.Email != "" {
					key := target.ID + ":email"
					if !seenFill[key] {
						seenFill[key] = true
						addFill(target, source, "email", source.Email, fmt.Sprintf("Same name and matching contact as %s, who already has this email on this business.", displayOrNeedsName(source.DisplayName)))
					}
				}
				if target.Phone == "" && source.Phone != "" {
					key := target.ID + ":phone"
					if !seenFill[key] {
						seenFill[key] = true
						addFill(target, source, "phone", source.Phone, fmt.Sprintf("Same name and matching contact as %s, who already has this phone on this business.", displayOrNeedsName(source.DisplayName)))
					}
				}
				if target.CompanyName == "" && source.CompanyName != "" {
					key := target.ID + ":company"
					if !seenFill[key] {
						seenFill[key] = true
						addFill(target, source, "companyName", source.CompanyName, fmt.Sprintf("Same name and matching contact as %s, who already has this company name on this business.", displayOrNeedsName(source.DisplayName)))
					}
				}
			}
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
