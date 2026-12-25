package httpapi

import (
	"context"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/thoughtful-za/signing/internal/crypto"
	"github.com/thoughtful-za/signing/internal/notify"
	"github.com/thoughtful-za/signing/internal/store"
)

func csrfOnly(cs []*http.Cookie) []*http.Cookie {
	var out []*http.Cookie
	for _, c := range cs {
		if strings.Contains(c.Name, "csrf") {
			out = append(out, c)
		}
	}
	return out
}

func alertEmails(n *notify.Memory) []notify.Message {
	var out []notify.Message
	for _, m := range n.Messages {
		if m.Channel == "email" && m.Subject != "Invitation to Signing.co.za" {
			out = append(out, m)
		}
	}
	return out
}

func (h *harness) memberID(biz, email string) string {
	u, err := h.store.GetUserByEmail(context.Background(), email)
	if err != nil {
		h.t.Fatal(err)
	}
	return u.ID
}

func (h *harness) addMember(biz, name, email, phone, title, role string, with2FA bool) string {
	h.t.Helper()
	status, body, _ := h.do("POST", "/api/v1/businesses/"+biz+"/invites", map[string]string{"email": email, "name": name, "title": title, "role": role})
	if status != 200 {
		var names []string
		for _, c := range h.cookie {
			names = append(names, c.Name+"="+c.Value[:min(6, len(c.Value))])
		}
		h.t.Fatalf("invite %d %v csrf=%q cookies=%v", status, body, h.csrf, names)
	}
	link := ""
	for _, m := range h.notify.Messages {
		if m.Subject == "Invitation to Signing.co.za" && m.To == email {
			link = m.Body[strings.LastIndex(m.Body, "/invite/")+len("/invite/"):]
		}
	}
	token := strings.TrimSpace(link)
	adminCookies := h.cookie
	h.cookie = csrfOnly(h.cookie)
	h.signup(name, email, phone)
	digits := strings.ReplaceAll(strings.ReplaceAll(phone, " ", ""), "-", "")
	h.verifyBoth(email, "+27"+strings.TrimPrefix(digits, "0"))
	if with2FA {
		h.enable2FA()
	}
	status, body, _ = h.do("POST", "/api/v1/invites/"+token+"/accept", map[string]string{})
	if status != 200 {
		h.t.Fatalf("accept %d %v", status, body)
	}
	id := h.memberID(biz, email)
	h.cookie = adminCookies
	for _, c := range csrfOnly(adminCookies) {
		h.csrf = c.Value
	}
	return id
}

func (h *harness) saveTemplate(biz, name string, signing []string) string {
	h.t.Helper()
	status, body, _ := h.do("POST", "/api/v1/businesses/"+biz+"/templates", map[string]any{
		"name": name, "kind": "html", "bodyHtml": "<p>Terms</p>", "signingTitles": signing, "expiryDays": 30,
	})
	if status != 200 {
		h.t.Fatalf("template %d %v", status, body)
	}
	if t, ok := body["template"].(map[string]any); ok {
		return t["id"].(string)
	}
	return body["id"].(string)
}

func TestTitleAlertSpecimenOffEmail(t *testing.T) {
	h := newHarness(t)
	biz, _ := h.readyAdmin()
	me := h.memberID(biz, "thandi@example.co.za")
	status, body, _ := h.do("PATCH", "/api/v1/businesses/"+biz+"/members/"+me, map[string]string{"title": "Managing Director"})
	if status != 200 {
		t.Fatalf("title %d %v", status, body)
	}
	h.saveTemplate(biz, "Staff Agreement", []string{"Managing Director"})
	status, body, _ = h.do("GET", "/api/v1/businesses/"+biz+"/alerts", nil)
	alerts := body["alerts"].([]any)
	if len(alerts) != 1 {
		t.Fatalf("alerts %v", body)
	}
	a := alerts[0].(map[string]any)
	if a["reason"] != "specimen_off" || a["templateName"] != "Staff Agreement" {
		t.Fatalf("alert %v", a)
	}
	holders := a["holders"].([]any)
	if len(holders) != 1 || holders[0].(map[string]any)["name"] != "Thandi Mokoena" {
		t.Fatalf("holders %v", holders)
	}
	mails := alertEmails(h.notify)
	if len(mails) != 1 {
		t.Fatalf("expected 1 email, got %d %+v", len(mails), mails)
	}
	m := mails[0]
	if m.Subject != "Turn on your Specimen so you can sign for Mokoena Advisory" {
		t.Fatalf("subject %q", m.Subject)
	}
	for _, want := range []string{"your Specimen is off", "Enable Specimen on your row", "https://signing.co.za/help/enable-2fa", "?tab=team", "?tab=specimen", "Clients can still sign", "\"Staff Agreement\""} {
		if !strings.Contains(m.Body, want) {
			t.Fatalf("body missing %q:\n%s", want, m.Body)
		}
	}
	if strings.Contains(strings.ToLower(m.Subject+m.Body), "mismatch") {
		t.Fatalf("specimen-off email must not say mismatch:\n%s\n%s", m.Subject, m.Body)
	}

	// Unrelated refresh (saving the same template again) must not email again.
	h.saveTemplate(biz, "Another Template", nil)
	if got := len(alertEmails(h.notify)); got != 1 {
		t.Fatalf("repeat email on unrelated refresh: %d", got)
	}

	// Turning the Specimen on clears the alert.
	status, body, _ = h.do("POST", "/api/v1/businesses/"+biz+"/members/"+me+"/specimen/enable", map[string]any{})
	if status != 200 {
		t.Fatalf("enable %d %v", status, body)
	}
	_, body, _ = h.do("GET", "/api/v1/businesses/"+biz+"/alerts", nil)
	if al, _ := body["alerts"].([]any); len(al) != 0 {
		t.Fatalf("alerts after enable %v", body)
	}
}

func TestTitleAlertNobodyHoldsTitleEmail(t *testing.T) {
	h := newHarness(t)
	biz, _ := h.readyAdmin()
	h.saveTemplate(biz, "Lease", []string{"Finance Director"})
	_, body, _ := h.do("GET", "/api/v1/businesses/"+biz+"/alerts", nil)
	a := body["alerts"].([]any)[0].(map[string]any)
	if a["reason"] != "no_holder" {
		t.Fatalf("alert %v", a)
	}
	mails := alertEmails(h.notify)
	if len(mails) != 1 {
		t.Fatalf("emails %d", len(mails))
	}
	if mails[0].Subject != "No active team member holds the signing title \"Finance Director\" for Mokoena Advisory" {
		t.Fatalf("subject %q", mails[0].Subject)
	}
	for _, want := range []string{"no active team member holds that title", "Edit job title", "\"Signing job title(s)\"", "?tab=team", "?tab=templates", "Clients can still sign"} {
		if !strings.Contains(mails[0].Body, want) {
			t.Fatalf("missing %q:\n%s", want, mails[0].Body)
		}
	}
}

func TestTitleAlertBothFineNoEmail(t *testing.T) {
	h := newHarness(t)
	biz, _ := h.readyAdmin()
	me := h.memberID(biz, "thandi@example.co.za")
	h.do("POST", "/api/v1/businesses/"+biz+"/members/"+me+"/specimen/enable", map[string]any{})
	h.saveTemplate(biz, "Fine", []string{"Administrator"})
	_, body, _ := h.do("GET", "/api/v1/businesses/"+biz+"/alerts", nil)
	if al, _ := body["alerts"].([]any); len(al) != 0 {
		t.Fatalf("expected no alerts %v", body)
	}
	if got := len(alertEmails(h.notify)); got != 0 {
		t.Fatalf("expected no emails, got %d", got)
	}
}

func TestTitleAlertLegacyNotReEmailed(t *testing.T) {
	h := newHarness(t)
	biz, _ := h.readyAdmin()
	tid := h.saveTemplate(biz, "Lease", []string{"Finance Director"})
	// Simulate an alert stored by the old code, which had no reason.
	_ = h.store.ClearTitleAlerts(context.Background(), biz)
	_ = h.store.PutTitleAlert(context.Background(), store.TitleAlert{BusinessID: biz, Title: "Finance Director", Kind: "signing", TemplateID: tid})
	before := len(alertEmails(h.notify))
	h.saveTemplate(biz, "Other", nil)
	if got := len(alertEmails(h.notify)); got != before {
		t.Fatalf("legacy alert re-emailed: %d -> %d", before, got)
	}
	_, body, _ := h.do("GET", "/api/v1/businesses/"+biz+"/alerts", nil)
	a := body["alerts"].([]any)[0].(map[string]any)
	if a["reason"] != "no_holder" {
		t.Fatalf("reason not filled %v", a)
	}
}

func TestTitleEditPermissions(t *testing.T) {
	h := newHarness(t)
	biz, _ := h.readyAdmin()
	clerk := h.addMember(biz, "Sipho Dlamini", "sipho@example.co.za", "082 555 0101", "Clerk Desk", "Clerk", false)
	other := h.addMember(biz, "Lerato Nkosi", "lerato@example.co.za", "082 555 0102", "Sales Lead", "Clerk", false)

	// Admin edits someone else's title, including their own row.
	status, body, _ := h.do("PATCH", "/api/v1/businesses/"+biz+"/members/"+clerk, map[string]string{"title": "HR Manager"})
	if status != 200 {
		t.Fatalf("admin edit %d %v", status, body)
	}
	m, _ := h.store.GetMember(context.Background(), biz, clerk)
	if m.Title != "HR Manager" {
		t.Fatalf("title %q", m.Title)
	}
	status, body, _ = h.do("PATCH", "/api/v1/businesses/"+biz+"/members/"+clerk, map[string]string{"title": "HR 2"})
	if status != 400 {
		t.Fatalf("invalid title should fail %d %v", status, body)
	}

	// Sign in as the clerk.
	adminCookies := h.cookie
	h.cookie = csrfOnly(h.cookie)
	status, body, _ = h.do("POST", "/api/v1/auth/login", map[string]string{"email": "sipho@example.co.za", "password": "correct horse battery"})
	if status != 200 {
		t.Fatalf("login %d %v", status, body)
	}
	status, body, _ = h.do("PATCH", "/api/v1/businesses/"+biz+"/members/"+other, map[string]string{"title": "Office Lead"})
	if status != 403 {
		t.Fatalf("non-admin editing someone else should get 403, got %d %v", status, body)
	}
	m, _ = h.store.GetMember(context.Background(), biz, other)
	if m.Title != "Sales Lead" {
		t.Fatalf("other title changed to %q", m.Title)
	}
	status, body, _ = h.do("PATCH", "/api/v1/businesses/"+biz+"/members/"+clerk, map[string]string{"title": "Managing Director"})
	if status != 403 || body["error"] != "only an Admin can change a job title" {
		t.Fatalf("non-admin changing own title should get a clear 403, got %d %v", status, body)
	}
	m, _ = h.store.GetMember(context.Background(), biz, clerk)
	if m.Title != "HR Manager" {
		t.Fatalf("clerk title changed to %q", m.Title)
	}
	// Other self changes stay as they are: nothing else is touched here.

	h.cookie = adminCookies
	for _, c := range csrfOnly(adminCookies) {
		h.csrf = c.Value
	}
	// Joining route: check whether the invitee can pick a different title.
	status, body, _ = h.do("POST", "/api/v1/businesses/"+biz+"/invites", map[string]string{"email": "nomsa@example.co.za", "name": "Nomsa Khumalo", "title": "Clerk Desk", "role": "Clerk"})
	if status != 200 {
		t.Fatalf("invite %d %v", status, body)
	}
	token := ""
	for _, msg := range h.notify.Messages {
		if msg.Subject == "Invitation to Signing.co.za" && msg.To == "nomsa@example.co.za" {
			token = strings.TrimSpace(msg.Body[strings.LastIndex(msg.Body, "/invite/")+len("/invite/"):])
		}
	}
	h.cookie = csrfOnly(h.cookie)
	h.signup("Nomsa Khumalo", "nomsa@example.co.za", "082 555 0103")
	h.verifyBoth("nomsa@example.co.za", "+27825550103")
	status, body, _ = h.do("POST", "/api/v1/invites/"+token+"/accept", map[string]string{"title": "Managing Director"})
	if status != 200 {
		t.Fatalf("accept %d %v", status, body)
	}
	nomsa := h.memberID(biz, "nomsa@example.co.za")
	m, _ = h.store.GetMember(context.Background(), biz, nomsa)
	t.Logf("invitee joined with title %q (invited as Clerk Desk)", m.Title)
	status, body, _ = h.do("PATCH", "/api/v1/businesses/"+biz+"/members/"+nomsa, map[string]string{"title": "Finance Director"})
	if status != 403 {
		t.Fatalf("joined clerk changing own title later should get 403, got %d %v", status, body)
	}
	h.cookie = adminCookies
	for _, c := range csrfOnly(adminCookies) {
		h.csrf = c.Value
	}

	me := h.memberID(biz, "thandi@example.co.za")
	status, body, _ = h.do("PATCH", "/api/v1/businesses/"+biz+"/members/"+me, map[string]string{"title": "Managing Director"})
	if status != 200 {
		t.Fatalf("admin editing own title %d %v", status, body)
	}
	// An API key owned by the Admin can change titles even if the key's own role is Clerk.
	status, body, _ = h.do("POST", "/api/v1/businesses/"+biz+"/apikeys", map[string]any{"name": "clerk key", "role": "Clerk"})
	if status != 200 {
		t.Fatalf("create key %d %v", status, body)
	}
	secret, _ := body["secret"].(string)
	if secret == "" {
		secret, _ = body["key"].(string)
	}
	st, kb := h.doKey("PATCH", "/api/v1/businesses/"+biz+"/members/"+clerk, secret, map[string]string{"title": "Office Lead"})
	if st != 200 {
		t.Fatalf("admin-owned key title change %d %v (secret omitted)", st, kb)
	}
	h.cookie = adminCookies
	for _, c := range csrfOnly(adminCookies) {
		h.csrf = c.Value
	}
}

func TestTitleAlertConcurrentRefreshEmailsOnce(t *testing.T) {
	h := newHarness(t)
	biz, _ := h.readyAdmin()
	tid, err := crypto.RandomHex(8)
	if err != nil {
		t.Fatal(err)
	}
	_ = h.store.PutTemplate(context.Background(), store.Template{ID: tid, BusinessID: biz, Name: "Lease", Kind: "html", SigningTitles: []string{"Finance Director"}})
	svc := h.app.Business
	var wg sync.WaitGroup
	for i := 0; i < 12; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_ = svc.RefreshTitleAlerts(context.Background(), biz)
		}()
	}
	wg.Wait()
	if got := len(alertEmails(h.notify)); got != 1 {
		t.Fatalf("concurrent refreshes sent %d emails, want 1", got)
	}
}

func TestTitleAlertResolvedThenBackAndFlapping(t *testing.T) {
	h := newHarness(t)
	biz, _ := h.readyAdmin()
	me := h.memberID(biz, "thandi@example.co.za")
	h.saveTemplate(biz, "Lease", []string{"Finance Director"})
	if got := len(alertEmails(h.notify)); got != 1 {
		t.Fatalf("new problem emails %d", got)
	}
	// Fix it: give the Admin the title and a Specimen.
	h.do("PATCH", "/api/v1/businesses/"+biz+"/members/"+me, map[string]string{"title": "Finance Director"})
	h.do("POST", "/api/v1/businesses/"+biz+"/members/"+me+"/specimen/enable", map[string]any{})
	_, body, _ := h.do("GET", "/api/v1/businesses/"+biz+"/alerts", nil)
	if al, _ := body["alerts"].([]any); len(al) != 0 {
		t.Fatalf("still open %v", body)
	}
	// Comes back straight away (flapping): no email within 24 hours.
	h.do("POST", "/api/v1/businesses/"+biz+"/members/"+me+"/specimen/disable", map[string]any{})
	if got := len(alertEmails(h.notify)); got != 1 {
		t.Fatalf("flap emailed again: %d", got)
	}
	// Fix again, then pretend the last notice was 25 hours ago: coming back emails once.
	h.do("POST", "/api/v1/businesses/"+biz+"/members/"+me+"/specimen/enable", map[string]any{})
	st, found, _ := h.store.GetTitleAlertState(context.Background(), biz)
	if !found {
		t.Fatal("no notice state")
	}
	for k, n := range st.Notices {
		n.NotifiedAt = n.NotifiedAt.Add(-25 * time.Hour)
		st.Notices[k] = n
	}
	st.Rev++
	if ok, _ := h.store.CompareAndSwapTitleAlertState(context.Background(), st, st.Rev-1, true); !ok {
		t.Fatal("cas")
	}
	h.do("POST", "/api/v1/businesses/"+biz+"/members/"+me+"/specimen/disable", map[string]any{})
	if got := len(alertEmails(h.notify)); got != 2 {
		t.Fatalf("return after 24h emails %d, want 2", got)
	}
	h.saveTemplate(biz, "Unrelated", nil)
	if got := len(alertEmails(h.notify)); got != 2 {
		t.Fatalf("unrelated refresh emailed: %d", got)
	}
}
