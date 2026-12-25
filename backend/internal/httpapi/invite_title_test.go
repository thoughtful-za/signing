package httpapi

import (
	"strings"
	"testing"
)

func inviteToken(t *testing.T, h *harness, email string) string {
	t.Helper()
	token := ""
	for _, msg := range h.notify.Messages {
		if msg.Subject == "Invitation to Signing.co.za" && msg.To == email {
			token = strings.TrimSpace(msg.Body[strings.LastIndex(msg.Body, "/invite/")+len("/invite/"):])
		}
	}
	if token == "" {
		t.Fatalf("no invite email for %s", email)
	}
	return token
}

func TestInviteAcceptKeepsAdminTitle(t *testing.T) {
	h := newHarness(t)
	biz, _ := h.readyAdmin()
	adminCookies := h.cookie
	adminCSRF := h.csrf

	join := func(email, phone, local, invitedTitle string, body map[string]string) string {
		h.cookie = adminCookies
		h.csrf = adminCSRF
		in := map[string]string{"email": email, "name": "Invitee Person", "role": "Clerk"}
		if invitedTitle != "" {
			in["title"] = invitedTitle
		}
		st, b, _ := h.do("POST", "/api/v1/businesses/"+biz+"/invites", in)
		if st != 200 {
			t.Fatalf("invite %d %v", st, b)
		}
		tok := inviteToken(t, h, email)
		h.cookie = csrfOnly(h.cookie)
		h.signup("Invitee Person", email, local)
		h.verifyBoth(email, phone)
		st, b, _ = h.do("POST", "/api/v1/invites/"+tok+"/accept", body)
		if st != 200 {
			t.Fatalf("accept %d %v", st, b)
		}
		return b["member"].(map[string]any)["title"].(string)
	}

	if got := join("nomsa@example.co.za", "+27825550103", "082 555 0103", "Clerk Desk", map[string]string{"title": "Managing Director"}); got != "Clerk Desk" {
		t.Fatalf("invitee replaced the Admin title: joined as %q", got)
	}
	if got := join("sipho@example.co.za", "+27825550104", "082 555 0104", "", map[string]string{"title": "Managing Director"}); got != "" {
		t.Fatalf("invitee with no invited title should join without one, got %q", got)
	}
	if got := join("lerato@example.co.za", "+27825550105", "082 555 0105", "HR Manager", map[string]string{}); got != "HR Manager" {
		t.Fatalf("invited title not kept: %q", got)
	}
}
