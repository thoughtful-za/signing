package security

import (
	"context"
	"fmt"
	"strings"

	"github.com/thoughtful-za/signing/internal/clients"
	"github.com/thoughtful-za/signing/internal/store"
)

func (s *Service) notifyWhatsApp(ctx context.Context, biz store.Business, alert store.SecurityAlert) {
	if !s.WhatsAppOn || s.Notify == nil {
		return
	}
	caused := map[string]bool{alert.ActorUserID: true}
	for _, f := range alert.Findings {
		if f.EnteredBy != "" {
			caused[f.EnteredBy] = true
		}
	}
	members, err := s.Store.ListMembers(ctx, biz.ID)
	if err != nil {
		return
	}
	imageURL := s.IssueSnippetURL(ctx, alert)
	summary := oneLine(alert.Summary)
	if summary == "" {
		summary = "A package needs a look."
	}
	for _, m := range members {
		if m.Status != store.MemberActive {
			continue
		}
		if m.Role != store.RoleAdmin && m.Role != store.RoleManager {
			continue
		}
		if caused[m.UserID] {
			continue
		}
		u, err := s.Store.GetUser(ctx, m.UserID)
		if err != nil || !u.PhoneVerified || strings.TrimSpace(u.Phone) == "" {
			continue
		}
		phone := clients.NormalizePhone(u.Phone)
		if phone == "" {
			continue
		}
		ping, err := s.Store.GetSecurityPing(ctx, phone)
		grouped := err == nil && s.now().Sub(ping.SentAt) <= pingGroupWindow && ping.RepliedAt.IsZero()
		if grouped {
			ping.AlertIDs = append(ping.AlertIDs, alert.ID)
			_ = s.Store.PutSecurityPing(ctx, ping)
			alert.WhatsAppSent = append(alert.WhatsAppSent, phone)
			_ = s.Store.PutSecurityAlert(ctx, alert)
			continue
		}
		if err := s.Notify.SendWhatsAppSecurityAlert(ctx, phone, biz.Name, summary, alert.ID, imageURL); err != nil {
			continue
		}
		_ = s.Store.PutSecurityPing(ctx, store.SecurityPing{Phone: phone, AlertIDs: []string{alert.ID}, SentAt: s.now()})
		alert.WhatsAppSent = append(alert.WhatsAppSent, phone)
		_ = s.Store.PutSecurityAlert(ctx, alert)
	}
}

// HandleIncomingWhatsApp answers a verified reply with full alert details.
func (s *Service) HandleIncomingWhatsApp(ctx context.Context, phone, text string) error {
	if !s.WhatsAppOn {
		return nil
	}
	phone = clients.NormalizePhone(phone)
	if phone == "" {
		return nil
	}
	ping, err := s.Store.GetSecurityPing(ctx, phone)
	if err != nil || len(ping.AlertIDs) == 0 {
		return nil
	}
	if s.Notify == nil {
		return nil
	}
	var b strings.Builder
	for i, id := range ping.AlertIDs {
		a, err := s.Store.GetSecurityAlert(ctx, id)
		if err != nil {
			continue
		}
		if !s.phoneStillAlerted(ctx, a, phone) {
			continue
		}
		if i > 0 {
			b.WriteString("\n\n")
		}
		fmt.Fprintf(&b, "Security alert for %s\nPackage: %s\n%s\n", a.BusinessName, a.PackageName, a.Summary)
		for _, f := range a.Findings {
			fmt.Fprintf(&b, "\n%s: %s\nWhy: %s\nEntered by: %s", f.Block, f.Value, f.Why, f.EnteredByName)
			if f.Usual != "" {
				fmt.Fprintf(&b, "\nUsual: %s", f.Usual)
			}
		}
		fmt.Fprintf(&b, "\nOpen: https://signing.co.za/app/alerts/%s", a.ID)
	}
	if b.Len() == 0 {
		return nil
	}
	if err := s.Notify.SendWhatsAppSession(ctx, phone, b.String()); err != nil {
		return err
	}
	ping.RepliedAt = s.now()
	_ = s.Store.PutSecurityPing(ctx, ping)
	_ = text
	return nil
}

// phoneStillAlerted reports whether this phone still belongs to an active
// Admin or Manager of the alert's business who was sent that alert.
func (s *Service) phoneStillAlerted(ctx context.Context, a store.SecurityAlert, phone string) bool {
	sent := false
	for _, p := range a.WhatsAppSent {
		if p == phone {
			sent = true
			break
		}
	}
	if !sent {
		return false
	}
	members, err := s.Store.ListMembers(ctx, a.BusinessID)
	if err != nil {
		return false
	}
	for _, m := range members {
		if m.Status != store.MemberActive || (m.Role != store.RoleAdmin && m.Role != store.RoleManager) {
			continue
		}
		u, err := s.Store.GetUser(ctx, m.UserID)
		if err != nil || !u.PhoneVerified {
			continue
		}
		if clients.NormalizePhone(u.Phone) == phone {
			return true
		}
	}
	return false
}
