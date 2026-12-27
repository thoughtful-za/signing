package clients

import (
	"context"
	"fmt"
	"strings"

	"github.com/thoughtful-za/signing/internal/crypto"
	"github.com/thoughtful-za/signing/internal/store"
)

const (
	clientsAIOffAdminMsg = "AI organizing of client data is off for this business. An Admin can turn it on in Settings, or from the Clients tab."
	clientsAIOffStaffMsg = "AI organizing of client data is off for this business. An Admin needs to turn it on."
)

// ClientsAIConsentView is what members see about the current business setting.
type ClientsAIConsentView struct {
	Enabled       bool   `json:"enabled"`
	Decided       bool   `json:"decided"`
	CanChange     bool   `json:"canChange"`
	ChangedByName string `json:"changedByName,omitempty"`
	ChangedAt     string `json:"changedAt,omitempty"`
	Message       string `json:"message,omitempty"`
}

func (s *Service) loadClientsAIConsent(ctx context.Context, businessID string) (store.ClientsAIConsent, error) {
	c, _, err := s.Store.GetClientsAIConsent(ctx, businessID)
	if err != nil {
		return store.ClientsAIConsent{}, err
	}
	c.BusinessID = businessID
	return c, nil
}

func (s *Service) clientsAIEnabled(ctx context.Context, businessID string) (bool, error) {
	c, err := s.loadClientsAIConsent(ctx, businessID)
	if err != nil {
		return false, err
	}
	return c.Enabled, nil
}

func clientsAIOffMessage(role string) string {
	if role == store.RoleAdmin {
		return clientsAIOffAdminMsg
	}
	return clientsAIOffStaffMsg
}

// GetClientsAIConsent returns the current business setting. Missing records
// are off and not yet decided.
func (s *Service) GetClientsAIConsent(ctx context.Context, actor store.Member) (ClientsAIConsentView, error) {
	c, err := s.loadClientsAIConsent(ctx, actor.BusinessID)
	if err != nil {
		return ClientsAIConsentView{}, err
	}
	view := ClientsAIConsentView{
		Enabled:       c.Enabled,
		Decided:       c.Decided,
		CanChange:     actor.Role == store.RoleAdmin,
		ChangedByName: c.ChangedByName,
	}
	if !c.ChangedAt.IsZero() {
		view.ChangedAt = c.ChangedAt.UTC().Format("2006-01-02T15:04:05Z")
	}
	if !c.Enabled {
		view.Message = clientsAIOffMessage(actor.Role)
	}
	return view, nil
}

// SetClientsAIConsent records an Admin decision for this business only.
// Turning it on requires confirmedPermission, meaning the Admin confirms they
// have permission from their clients for this processing.
func (s *Service) SetClientsAIConsent(ctx context.Context, actor store.Member, enabled, confirmedPermission bool) (ClientsAIConsentView, error) {
	if actor.Role != store.RoleAdmin {
		return ClientsAIConsentView{}, fmt.Errorf("%w: only an Admin can change AI organizing of client data", ErrForbidden)
	}
	if enabled && !confirmedPermission {
		return ClientsAIConsentView{}, fmt.Errorf("%w: confirm that you have permission from your clients before turning this on", ErrBadInput)
	}
	now := s.now()
	next := store.ClientsAIConsent{
		BusinessID:    actor.BusinessID,
		Enabled:       enabled,
		Decided:       true,
		ChangedBy:     actor.UserID,
		ChangedByName: actor.Name,
		ChangedByRole: actor.Role,
		ChangedAt:     now,
	}
	prev, _, err := s.Store.GetClientsAIConsent(ctx, actor.BusinessID)
	if err != nil {
		return ClientsAIConsentView{}, err
	}
	next.Rev = prev.Rev + 1
	if err := s.Store.PutClientsAIConsent(ctx, next); err != nil {
		return ClientsAIConsentView{}, err
	}

	action := "clients_ai_off"
	summary := "Turned off AI organizing of client data for this business"
	if enabled {
		action = "clients_ai_on"
		summary = "Turned on AI organizing of client data for this business, confirming permission from clients"
	} else if !prev.Decided {
		summary = "Declined AI organizing of client data for this business"
	}
	hid, herr := crypto.RandomHex(8)
	if herr != nil {
		return ClientsAIConsentView{}, herr
	}
	_ = s.Store.AppendClientHistory(ctx, store.ClientHistoryEvent{
		ID:         hid,
		BusinessID: actor.BusinessID,
		ClientID:   store.ClientsAIHistoryID,
		Action:     action,
		ActorID:    actor.UserID,
		ActorName:  actor.Name,
		ActorRole:  actor.Role,
		Summary:    summary,
		CreatedAt:  now,
	})

	if !enabled {
		if err := s.stopClientsAIWork(ctx, actor.BusinessID); err != nil {
			return ClientsAIConsentView{}, err
		}
	}
	return s.GetClientsAIConsent(ctx, actor)
}

func (s *Service) stopClientsAIWork(ctx context.Context, businessID string) error {
	rep, exists, err := s.Store.GetClientTidyReport(ctx, businessID)
	if err != nil || !exists {
		return err
	}
	if !rep.RunInProgress && rep.RunningUntil == nil && !rep.Incomplete {
		if strings.TrimSpace(rep.Status) == "" || rep.Status == "ok" || rep.Status == "pending" {
			// Keep the last finished report so undo still works.
		}
		rep.Status = "off"
		if strings.TrimSpace(rep.Message) == "" || !strings.Contains(strings.ToLower(rep.Message), "turned off") {
			rep.Message = "Weekly AI tidy is paused because AI organizing of client data is turned off. Earlier changes can still be undone."
		}
		oldRev := rep.Rev
		rep.Rev = oldRev + 1
		_, err = s.Store.CompareAndSwapClientTidyReport(ctx, rep, oldRev, true)
		return err
	}
	oldRev := rep.Rev
	rep.RunningUntil = nil
	rep.RunInProgress = false
	rep.Incomplete = false
	rep.Status = "off"
	rep.Message = "Weekly AI tidy stopped because AI organizing of client data was turned off. Earlier changes can still be undone."
	rep.Rev = oldRev + 1
	_, err = s.Store.CompareAndSwapClientTidyReport(ctx, rep, oldRev, true)
	return err
}
