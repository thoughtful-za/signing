package httpapi

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"reflect"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/pquerna/otp/totp"
	"github.com/thoughtful-za/signing/internal/crypto"
	"github.com/thoughtful-za/signing/internal/store"
)

type keyReachEnv struct {
	h                  *harness
	owner              store.User
	bizA, bizB         string
	adminKey, clerkKey string
}

func setupKeyReach(t *testing.T) *keyReachEnv {
	t.Helper()
	h := newHarness(t)
	a, _ := h.readyAdmin()
	st, body, _ := h.do("POST", "/api/v1/businesses", map[string]any{"name": "Second Business", "title": "Administrator"})
	if st != 200 {
		t.Fatalf("second business %d %v", st, body)
	}
	b := body["business"].(map[string]any)["id"].(string)
	mk := func(role string) string {
		st, body, _ := h.do("POST", "/api/v1/businesses/"+a+"/apikeys", map[string]any{"name": "test " + role, "role": role, "title": "Administrator"})
		if st != 200 {
			t.Fatalf("apikey %d %v", st, body)
		}
		return body["secret"].(string)
	}
	u, _ := h.store.GetUserByEmail(t.Context(), "thandi@example.co.za")
	return &keyReachEnv{h: h, owner: u, bizA: a, bizB: b, adminKey: mk("Admin"), clerkKey: mk("Clerk")}
}

func businessIDs(body map[string]any) []string {
	var ids []string
	list, _ := body["businesses"].([]any)
	for _, b := range list {
		ids = append(ids, b.(map[string]any)["id"].(string))
	}
	sort.Strings(ids)
	return ids
}

func TestAPIKeyListsOnlyItsOwnBusiness(t *testing.T) {
	e := setupKeyReach(t)
	h := e.h
	st, body, _ := h.do("GET", "/api/v1/businesses", nil)
	if st != 200 || len(businessIDs(body)) != 2 {
		t.Fatalf("browser should list both businesses: %d %v", st, body)
	}
	for _, key := range []string{e.adminKey, e.clerkKey} {
		st, body := h.doKey("GET", "/api/v1/businesses", key, nil)
		if st != 200 {
			t.Fatalf("key list %d %v", st, body)
		}
		if got := businessIDs(body); !reflect.DeepEqual(got, []string{e.bizA}) {
			t.Fatalf("key must list only its own business, got %v (A=%s B=%s)", got, e.bizA, e.bizB)
		}
		if _, ok := body["businesses"].([]any)[0].(map[string]any)["name"]; !ok {
			t.Fatalf("response shape changed: %v", body)
		}
	}
	// Same shape as the browser response for that business.
	_, browser, _ := h.do("GET", "/api/v1/businesses/"+e.bizA, nil)
	_, keyed := h.doKey("GET", "/api/v1/businesses", e.adminKey, nil)
	want := browser["business"].(map[string]any)
	got := keyed["businesses"].([]any)[0].(map[string]any)
	if !reflect.DeepEqual(want, got) {
		t.Fatalf("key list entry differs from GET business:\n%v\n%v", want, got)
	}
	if st, _ := h.doKey("GET", "/api/v1/businesses", "sk_deadbeef", nil); st != 401 {
		t.Fatalf("bad key should be 401, got %d", st)
	}
}

func TestAPIKeyRefusedOnPersonalAndSessionRoutes(t *testing.T) {
	e := setupKeyReach(t)
	h := e.h
	ctx := context.Background()
	before, _ := h.store.GetUser(ctx, e.owner.ID)
	sessionsBefore, _ := h.store.ListSessionsByUser(ctx, e.owner.ID)

	routes := []struct {
		method, path string
		body         any
	}{
		{"GET", "/api/v1/auth/me", nil},
		{"GET", "/api/v1/auth/sessions", nil},
		{"DELETE", "/api/v1/auth/sessions/" + sessionsBefore[0].ID, nil},
		{"POST", "/api/v1/auth/logout", nil},
		{"POST", "/api/v1/auth/logout-all", nil},
		{"POST", "/api/v1/auth/2fa/login", map[string]any{"code": "000000"}},
		{"POST", "/api/v1/auth/2fa/setup", map[string]any{}},
		{"POST", "/api/v1/auth/2fa/confirm", map[string]any{"code": "000000"}},
		{"POST", "/api/v1/auth/2fa/disable", map[string]any{"code": "000000"}},
		{"POST", "/api/v1/auth/password", map[string]any{"password": "AnotherPassword123!"}},
		{"PATCH", "/api/v1/auth/profile", map[string]any{"fullName": "Renamed By Key"}},
		{"POST", "/api/v1/auth/otp/email", nil},
		{"POST", "/api/v1/auth/otp/email/verify", map[string]any{"code": "000000"}},
		{"POST", "/api/v1/auth/otp/whatsapp", map[string]any{"countryCode": "+27", "localNumber": "0829998877"}},
		{"POST", "/api/v1/auth/otp/whatsapp/verify", map[string]any{"code": "000000"}},
		{"POST", "/api/v1/businesses", map[string]any{"name": "Made By Key", "title": "Administrator"}},
		{"POST", "/api/v1/invites/bogus/accept", map[string]any{}},
		{"GET", "/api/v1/auth/account/disable", nil},
		{"POST", "/api/v1/auth/account/disable", map[string]any{"confirm": true}},
	}
	for _, key := range []string{e.adminKey, e.clerkKey} {
		for _, rt := range routes {
			st, body := h.doKey(rt.method, rt.path, key, rt.body)
			if st != 403 || body["code"] != "session_required" {
				t.Errorf("%s %s with key: want 403 session_required, got %d %v", rt.method, rt.path, st, body)
			}
		}
	}
	after, _ := h.store.GetUser(ctx, e.owner.ID)
	if before.FullName != after.FullName || before.Phone != after.Phone || before.PhoneVerified != after.PhoneVerified ||
		before.TOTPSecretEnc != after.TOTPSecretEnc || before.TOTPEnabled != after.TOTPEnabled || before.PasswordHash != after.PasswordHash {
		t.Fatalf("owner account changed by an API key")
	}
	if _, err := h.store.GetSession(ctx, ""); err == nil {
		t.Fatalf("logout by key wrote a session with an empty id")
	}
	sessionsAfter, _ := h.store.ListSessionsByUser(ctx, e.owner.ID)
	for _, s := range sessionsAfter {
		if s.Revoked {
			t.Fatalf("session %s revoked by an API key", s.ID)
		}
	}
	if st, _, _ := h.do("GET", "/api/v1/auth/me", nil); st != 200 {
		t.Fatalf("browser session should still work, got %d", st)
	}
	list, _ := h.store.ListBusinessesForUser(ctx, e.owner.ID)
	if len(list) != 2 {
		t.Fatalf("key must not create a business, owner has %d", len(list))
	}
}

func TestAPIKeyCannotAcceptInviteIntoAnotherBusiness(t *testing.T) {
	e := setupKeyReach(t)
	h := e.h
	ownerCookies := h.cookie
	h.cookie = nil
	h.refreshCSRF()
	h.signup("Sipho Dlamini", "sipho@example.co.za", "071 000 1111")
	h.verifyBoth("sipho@example.co.za", "+27710001111")
	h.enable2FA()
	st, body, _ := h.do("POST", "/api/v1/businesses", map[string]any{"name": "Dlamini Trading", "title": "Administrator"})
	if st != 200 {
		t.Fatalf("third business %d %v", st, body)
	}
	c := body["business"].(map[string]any)["id"].(string)
	st, body, _ = h.do("POST", "/api/v1/businesses/"+c+"/invites", map[string]any{"email": "thandi@example.co.za", "name": "Thandi Mokoena", "title": "Advisor", "role": "Clerk"})
	if st != 200 {
		t.Fatalf("invite %d %v", st, body)
	}
	token := body["token"].(string)
	st, body = h.doKey("POST", "/api/v1/invites/"+token+"/accept", e.adminKey, map[string]any{})
	if st != 403 || body["code"] != "session_required" {
		t.Fatalf("key accepting invite: want 403 session_required, got %d %v", st, body)
	}
	if _, err := h.store.GetMember(context.Background(), c, e.owner.ID); err == nil {
		t.Fatalf("owner joined another business through an API key")
	}
	// The owner can still accept it from the browser.
	h.cookie = ownerCookies
	h.refreshCSRF()
	if st, body, _ := h.do("POST", "/api/v1/invites/"+token+"/accept", map[string]any{}); st != 200 {
		t.Fatalf("browser accept %d %v", st, body)
	}
}

// Every route under /v1/businesses/{id} must refuse a key for another business.
func TestAPIKeyBlockedOnEveryOtherBusinessRoute(t *testing.T) {
	e := setupKeyReach(t)
	h := e.h
	b := e.bizB
	routes := []struct{ method, path string }{
		{"GET", ""}, {"PATCH", ""},
		{"GET", "/members"}, {"POST", "/invites"},
		{"POST", "/members/x/pause"}, {"POST", "/members/x/remove"}, {"PATCH", "/members/x"},
		{"POST", "/members/x/specimen/enable"}, {"POST", "/members/x/specimen/disable"},
		{"POST", "/specimen"}, {"GET", "/specimen/history"}, {"POST", "/specimen/swap"},
		{"GET", "/title-matcher"}, {"POST", "/title-matcher/resolve"}, {"GET", "/alerts"},
		{"GET", "/templates"}, {"POST", "/templates"}, {"GET", "/templates/x"}, {"PUT", "/templates/x"},
		{"POST", "/templates/x/archive"}, {"POST", "/templates/x/publish"}, {"POST", "/templates/x/unpublish"}, {"GET", "/templates/x/preview"},
		{"GET", "/templates/x/preview-link"}, {"POST", "/templates/x/preview-link"},
		{"POST", "/templates/x/preview-link/off"}, {"DELETE", "/templates/x/preview-link"},
		{"GET", "/packages"}, {"POST", "/packages"}, {"GET", "/packages/x"}, {"POST", "/packages/x/send"},
		{"POST", "/packages/x/countersign"}, {"POST", "/packages/x/decline"}, {"GET", "/packages/x/pdf"},
		{"GET", "/packages/x/audit"}, {"POST", "/packages/x/delete"}, {"POST", "/packages/x/restore"},
		{"GET", "/trash"},
		{"GET", "/apikeys"}, {"POST", "/apikeys"}, {"POST", "/apikeys/x/revoke"},
		{"POST", "/apikeys/x/reactivate"}, {"DELETE", "/apikeys/x"},
		{"GET", "/webhooks"}, {"POST", "/webhooks"},
	}
	for _, rt := range routes {
		st, body := h.doKey(rt.method, "/api/v1/businesses/"+b+rt.path, e.adminKey, map[string]any{})
		// API key management is browser-only since the API key list release,
		// so a key is refused there with session_required before the business check.
		keyMgmt := strings.Contains(rt.path, "/apikeys")
		if keyMgmt {
			if st != 403 || body["code"] != "session_required" {
				t.Errorf("%s %s: want 403 session_required, got %d %v", rt.method, rt.path, st, body)
			}
		} else if st != 403 || body["error"] != "this API key is scoped to another business" {
			t.Errorf("%s %s: want 403 scoped to another business, got %d %v", rt.method, rt.path, st, body)
		}
	}
	// A path that does not exist under the other business is a plain 404 from the router.
	_ = http.StatusNotFound
}

func TestAPIKeyDocumentedBusinessCallsStillWork(t *testing.T) {
	e := setupKeyReach(t)
	h := e.h
	a := e.bizA
	key := e.adminKey
	call := func(method, path string, body any, want int) map[string]any {
		t.Helper()
		st, b := h.doKey(method, "/api/v1/businesses/"+a+path, key, body)
		if st != want {
			t.Fatalf("%s %s with key: want %d, got %d %v", method, path, want, st, b)
		}
		return b
	}
	call("GET", "", nil, 200)
	call("PATCH", "", map[string]any{"name": "Mokoena Advisory"}, 200)
	call("GET", "/members", nil, 200)
	tmpl := call("POST", "/templates", map[string]any{"name": "Service Agreement", "kind": "contract", "bodyHtml": "<p>Hello</p>", "autoSign": true, "fields": []map[string]any{{"id": "sig", "type": "signature", "party": "client", "label": "Signature"}}}, 200)
	tid := tmpl["template"].(map[string]any)["id"].(string)
	call("GET", "/templates", nil, 200)
	call("GET", "/templates/"+tid, nil, 200)
	call("POST", "/templates/"+tid+"/unpublish", map[string]any{}, 200)
	call("PUT", "/templates/"+tid, map[string]any{"name": "Service Agreement", "kind": "contract", "bodyHtml": "<p>Hello again</p>", "autoSign": true, "fields": []map[string]any{{"id": "sig", "type": "signature", "party": "client", "label": "Signature"}, {"id": "co_sig", "type": "signature", "party": "company", "label": "Business signature"}}}, 200)
	call("POST", "/templates/"+tid+"/publish", map[string]any{}, 200)
	if st, b := h.doKey("POST", "/api/v1/businesses/"+a+"/templates/"+tid+"/unpublish", e.clerkKey, map[string]any{}); st == 200 {
		t.Fatalf("clerk key should not unpublish: %d %v", st, b)
	}
	pkg := call("POST", "/packages", map[string]any{"name": "Key draft", "templateIds": []string{tid}}, 200)
	pid := pkg["package"].(map[string]any)["id"].(string)
	call("GET", "/packages", nil, 200)
	call("GET", "/packages/"+pid, nil, 200)
	call("GET", "/packages/"+pid+"/audit", nil, 200)
	call("POST", "/packages/"+pid+"/delete", map[string]any{}, 200)
	call("GET", "/trash", nil, 200)
	call("POST", "/packages/"+pid+"/restore", map[string]any{}, 200)
	call("GET", "/alerts", nil, 200)
	call("GET", "/title-matcher", nil, 200)
	call("GET", "/webhooks", nil, 200)
	// API key management is browser-only, so even an Admin key is refused.
	if st, b := h.doKey("GET", "/api/v1/businesses/"+a+"/apikeys", key, nil); st != 403 || b["code"] != "session_required" {
		t.Fatalf("key listing keys: want 403 session_required, got %d %v", st, b)
	}
	// Clerk key keeps its own role inside its business.
	if st, b := h.doKey("PATCH", "/api/v1/businesses/"+a, e.clerkKey, map[string]any{"name": "Clerk Renamed"}); st != 400 {
		t.Fatalf("clerk key should not change settings: %d %v", st, b)
	}
	if st, b := h.doKey("GET", "/api/v1/businesses/"+a+"/packages", e.clerkKey, nil); st != 200 {
		t.Fatalf("clerk key list packages: %d %v", st, b)
	}
}

func TestBrowserSessionsUnaffectedByKeyRules(t *testing.T) {
	e := setupKeyReach(t)
	h := e.h
	for _, rt := range []struct{ method, path string }{
		{"GET", "/api/v1/auth/me"}, {"GET", "/api/v1/auth/sessions"}, {"GET", "/api/v1/businesses"},
		{"GET", "/api/v1/businesses/" + e.bizB}, {"GET", "/api/v1/businesses/" + e.bizB + "/packages"},
	} {
		if st, b, _ := h.do(rt.method, rt.path, nil); st != 200 {
			t.Errorf("browser %s %s: %d %v", rt.method, rt.path, st, b)
		}
	}
	if st, b, _ := h.do("PATCH", "/api/v1/auth/profile", map[string]any{"fullName": "Thandi Mokoena"}); st != 200 {
		t.Errorf("browser profile: %d %v", st, b)
	}
	if st, b, _ := h.do("POST", "/api/v1/auth/otp/email", nil); st != 200 {
		t.Errorf("browser email otp: %d %v", st, b)
	}
	st, body, _ := h.do("GET", "/api/v1/auth/sessions", nil)
	if st != 200 {
		t.Fatalf("sessions %d", st)
	}
	sid := body["sessions"].([]any)[0].(map[string]any)["id"].(string)
	if st, b, _ := h.do("DELETE", "/api/v1/auth/sessions/"+sid, nil); st != 200 {
		t.Errorf("browser revoke session: %d %v", st, b)
	}
	_ = sid
}

func TestBrowserLogoutWithoutSessionStillOK(t *testing.T) {
	h := newHarness(t)
	// Unchanged from before: logout without a session answers 401.
	if st, b, _ := h.do("POST", "/api/v1/auth/logout", nil); st != 401 {
		t.Fatalf("logout without a session: got %d %v", st, b)
	}
	h.signup("Thandi Mokoena", "thandi@example.co.za", "071 777 2233")
	if st, _, _ := h.do("POST", "/api/v1/auth/logout", nil); st != 200 {
		t.Fatalf("logout %d", st)
	}
	if st, _, _ := h.do("GET", "/api/v1/auth/me", nil); st != 401 {
		t.Fatalf("after logout me should be 401, got %d", st)
	}
}

func TestPending2FASessionStillGatedOnBusinessRoutes(t *testing.T) {
	h := newHarness(t)
	biz, secret := h.readyAdmin()
	h.cookie = nil
	h.refreshCSRF()
	if st, b, _ := h.do("POST", "/api/v1/auth/login", map[string]any{"email": "thandi@example.co.za", "password": "correct horse battery"}); st != 200 {
		t.Fatalf("login %d %v", st, b)
	}
	for _, p := range []string{"/api/v1/businesses", "/api/v1/businesses/" + biz, "/api/v1/businesses/" + biz + "/packages"} {
		if st, b, _ := h.do("GET", p, nil); st != 403 || b["code"] != "2fa_pending" {
			t.Errorf("pending 2FA %s: want 403 2fa_pending, got %d %v", p, st, b)
		}
	}
	if st, b, _ := h.do("GET", "/api/v1/auth/me", nil); st != 200 || b["pending2fa"] != true {
		t.Errorf("pending me: %d %v", st, b)
	}
	code, _ := totp.GenerateCode(secret, time.Now())
	if st, b, _ := h.do("POST", "/api/v1/auth/2fa/login", map[string]any{"code": code}); st != 200 {
		t.Fatalf("2fa login %d %v", st, b)
	}
	for _, p := range []string{"/api/v1/businesses", "/api/v1/businesses/" + biz} {
		if st, b, _ := h.do("GET", p, nil); st != 200 {
			t.Errorf("after 2FA %s: %d %v", p, st, b)
		}
	}
}

// Records current behaviour that this change leaves alone.
func TestReportClerkKeyChangesOwnTitleAndKeyCountersignPath(t *testing.T) {
	e := setupKeyReach(t)
	h := e.h
	st, b := h.doKey("PATCH", "/api/v1/businesses/"+e.bizA+"/members/"+e.owner.ID, e.clerkKey, map[string]any{"title": "Clerk Title"})
	m, _ := h.store.GetMember(context.Background(), e.bizA, e.owner.ID)
	t.Logf("REPORT clerk key changing the owner's own Title: %d %v; stored title now %q", st, b, m.Title)
	st, b = h.doKey("POST", "/api/v1/businesses/"+e.bizA+"/apikeys", e.adminKey, map[string]any{"name": "made by key", "role": "Admin", "scopes": []string{"read"}})
	t.Logf("REPORT admin key creating another key: %d", st)
	_, _ = json.Marshal, crypto.SHA256Hex
}

// The API key list release added turn-on-again and delete. A key for business A
// must not change keys of business B, or manage keys of its own business.
func TestAPIKeyCannotManageKeysOfAnyBusiness(t *testing.T) {
	e := setupKeyReach(t)
	h := e.h
	ctx := context.Background()
	mk := func(biz, name string) string {
		st, body, _ := h.do("POST", "/api/v1/businesses/"+biz+"/apikeys", map[string]any{"name": name, "role": "Clerk", "title": "Administrator"})
		if st != 200 {
			t.Fatalf("create key in %s: %d %v", biz, st, body)
		}
		return body["key"].(map[string]any)["id"].(string)
	}
	targetB := mk(e.bizB, "B target")
	targetA := mk(e.bizA, "A target")
	if st, body, _ := h.do("POST", "/api/v1/businesses/"+e.bizB+"/apikeys/"+targetB+"/revoke", map[string]any{}); st != 200 {
		t.Fatalf("deactivate B target %d %v", st, body)
	}
	state := func(biz, id string) string {
		list, _ := h.store.ListAPIKeys(ctx, biz)
		for _, k := range list {
			if k.ID == id {
				return fmt.Sprintf("revoked=%v deleted=%v", k.Revoked, k.Deleted)
			}
		}
		return "missing"
	}
	beforeB, beforeA := state(e.bizB, targetB), state(e.bizA, targetA)
	for _, key := range []string{e.adminKey, e.clerkKey} {
		for _, c := range []struct{ method, biz, kid, action string }{
			{"GET", e.bizB, "", ""}, {"POST", e.bizB, "", ""},
			{"POST", e.bizB, targetB, "/revoke"}, {"POST", e.bizB, targetB, "/reactivate"}, {"DELETE", e.bizB, targetB, ""},
			{"GET", e.bizA, "", ""}, {"POST", e.bizA, "", ""},
			{"POST", e.bizA, targetA, "/revoke"}, {"POST", e.bizA, targetA, "/reactivate"}, {"DELETE", e.bizA, targetA, ""},
		} {
			path := "/api/v1/businesses/" + c.biz + "/apikeys"
			if c.kid != "" {
				path += "/" + c.kid
			}
			st, body := h.doKey(c.method, path+c.action, key, map[string]any{"name": "by key", "role": "Admin"})
			if st != 403 || body["code"] != "session_required" {
				t.Errorf("%s %s with key: want 403 session_required, got %d %v", c.method, path+c.action, st, body)
			}
		}
	}
	if got := state(e.bizB, targetB); got != beforeB {
		t.Errorf("B key changed: %s -> %s", beforeB, got)
	}
	if got := state(e.bizA, targetA); got != beforeA {
		t.Errorf("A key changed: %s -> %s", beforeA, got)
	}
	for _, biz := range []string{e.bizA, e.bizB} {
		list, _ := h.store.ListAPIKeys(ctx, biz)
		for _, k := range list {
			if k.Name == "by key" {
				t.Errorf("a key created another key in %s", biz)
			}
		}
	}
	// The browser Admin can still turn the B key back on and delete it.
	if st, body, _ := h.do("POST", "/api/v1/businesses/"+e.bizB+"/apikeys/"+targetB+"/reactivate", map[string]any{}); st != 200 {
		t.Errorf("browser reactivate %d %v", st, body)
	}
	if st, body, _ := h.do("DELETE", "/api/v1/businesses/"+e.bizB+"/apikeys/"+targetB, nil); st != 200 {
		t.Errorf("browser delete %d %v", st, body)
	}
}
