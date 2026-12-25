package httpapi

import (
	"testing"
	"time"

	"github.com/thoughtful-za/signing/internal/store"
)

func resetActivityThrottle() {
	activityMu.Lock()
	activityLast = map[string]time.Time{}
	activityMu.Unlock()
}

func summaryOf(t *testing.T, h *harness, bizID string) map[string]any {
	t.Helper()
	status, body, _ := h.do("GET", "/api/v1/businesses/"+bizID+"/summary", nil)
	if status != 200 {
		t.Fatalf("summary %d %v", status, body)
	}
	return body
}

func TestActiveAPIKeyCount(t *testing.T) {
	resetActivityThrottle()
	h := newHarness(t)
	bizID, _ := h.readyAdmin()
	ctx := t.Context()
	now := time.Now().UTC()

	mk := func(name string) (string, string) {
		status, body, _ := h.do("POST", "/api/v1/businesses/"+bizID+"/apikeys", map[string]any{"name": name, "role": "Admin", "title": "Administrator"})
		if status != 200 {
			t.Fatalf("create key %v", body)
		}
		return body["secret"].(string), body["key"].(map[string]any)["id"].(string)
	}
	recentSecret, recentID := mk("recent")
	_, sixID := mk("six days")
	_, eightID := mk("eight days")
	_, neverID := mk("never")
	offSecret, offID := mk("deactivated")
	delSecret, delID := mk("deleted")
	_ = neverID

	if st, b := h.doKey("GET", "/api/v1/businesses/"+bizID, recentSecret, nil); st != 200 {
		t.Fatalf("key call %d %v", st, b)
	}
	if st, _ := h.doKey("GET", "/api/v1/businesses/"+bizID, offSecret, nil); st != 200 {
		t.Fatal("off key call")
	}
	if st, _ := h.doKey("GET", "/api/v1/businesses/"+bizID, delSecret, nil); st != 200 {
		t.Fatal("del key call")
	}
	// A refused call must not count.
	if st, _ := h.doKey("GET", "/api/v1/businesses/not-this-business", recentSecret, nil); st == 200 {
		t.Fatal("other business should be refused")
	}

	_ = h.store.TouchAPIKeyUsed(ctx, bizID, sixID, now.Add(-6*24*time.Hour))
	_ = h.store.TouchAPIKeyUsed(ctx, bizID, eightID, now.Add(-8*24*time.Hour))
	_ = h.store.TouchAPIKeyUsed(ctx, "other-biz", "foreign", now)

	if st, b, _ := h.do("POST", "/api/v1/businesses/"+bizID+"/apikeys/"+offID+"/revoke", map[string]any{}); st != 200 {
		t.Fatalf("revoke %d %v", st, b)
	}
	if st, b, _ := h.do("DELETE", "/api/v1/businesses/"+bizID+"/apikeys/"+delID, nil); st != 200 {
		t.Fatalf("delete %d %v", st, b)
	}

	body := summaryOf(t, h, bizID)
	if got := body["activeApiKeys"].(float64); got != 2 {
		t.Fatalf("active API keys %v want 2 (recent and six days)", got)
	}
	uses, _ := h.store.ListAPIKeyUses(ctx, bizID)
	if _, ok := uses[recentID]; !ok {
		t.Fatal("successful key call was not recorded")
	}
}

func TestActiveAPIKeyCountHiddenFromNonAdmins(t *testing.T) {
	h := newHarness(t)
	bizID, _ := h.readyAdmin()
	if _, ok := summaryOf(t, h, bizID)["activeApiKeys"]; !ok {
		t.Fatal("admin should see the key count")
	}
	ctx := t.Context()
	for _, role := range []string{store.RoleManager, store.RoleFiler, store.RoleClerk} {
		u := store.User{ID: "u-" + role, FullName: role, Email: role + "@example.co.za", EmailVerified: true, PhoneVerified: true}
		_ = h.store.PutUser(ctx, u)
		_ = h.store.PutMember(ctx, store.Member{BusinessID: bizID, UserID: u.ID, Name: role, Title: role, Role: role, Status: store.MemberActive})
	}
	// The summary uses the caller's own membership, so check the rule directly
	// through a key owned by a Manager, which carries the Manager role.
	status, body, _ := h.do("POST", "/api/v1/businesses/"+bizID+"/apikeys", map[string]any{"name": "manager key", "role": "Manager", "title": "Manager"})
	if status != 200 {
		t.Fatalf("key %v", body)
	}
	st, got := h.doKey("GET", "/api/v1/businesses/"+bizID+"/summary", body["secret"].(string), nil)
	if st != 200 {
		t.Fatalf("manager key summary %d %v", st, got)
	}
	if _, ok := got["activeApiKeys"]; ok {
		t.Fatal("a Manager must not get the API key count")
	}
}

func TestActiveMemberCount(t *testing.T) {
	resetActivityThrottle()
	h := newHarness(t)
	bizID, _ := h.readyAdmin()
	ctx := t.Context()
	now := time.Now().UTC()
	day := 24 * time.Hour

	add := func(id, status string) {
		_ = h.store.PutUser(ctx, store.User{ID: id, FullName: id, Email: id + "@example.co.za"})
		_ = h.store.PutMember(ctx, store.Member{BusinessID: bizID, UserID: id, Name: id, Title: "Staff", Role: store.RoleClerk, Status: status})
	}
	add("seen29", store.MemberActive)
	add("seen31", store.MemberActive)
	add("oldsignin", store.MemberActive)
	add("signedout", store.MemberActive)
	add("removed", store.MemberRemoved)
	add("disabled", store.MemberActive)
	add("paused", store.MemberPaused)
	add("never", store.MemberActive)

	_ = h.store.TouchUserSeen(ctx, "seen29", now.Add(-29*day))
	_ = h.store.TouchUserSeen(ctx, "seen31", now.Add(-31*day))
	_ = h.store.PutSession(ctx, store.Session{ID: "s-old", UserID: "oldsignin", CreatedAt: now.Add(-100 * day), LastActive: now.Add(-2 * day)})
	_ = h.store.PutSession(ctx, store.Session{ID: "s-out", UserID: "signedout", CreatedAt: now.Add(-3 * day), LastActive: now.Add(-1 * day), Revoked: true})
	_ = h.store.TouchUserSeen(ctx, "removed", now)
	_ = h.store.TouchUserSeen(ctx, "disabled", now)
	_ = h.store.TouchUserSeen(ctx, "paused", now)
	if ok, err := h.store.CompareAndSwapAccountState(ctx, store.AccountState{UserID: "disabled", Disabled: true, DisabledAt: now}, 0); err != nil || !ok {
		t.Fatalf("disable %v %v", ok, err)
	}

	// invited only
	_ = h.store.PutInvite(ctx, store.Invite{ID: "inv1", BusinessID: bizID, Email: "invited@example.co.za"})

	body := summaryOf(t, h, bizID)
	// owner (just signed in), seen29, oldsignin, signedout = 4
	if got := body["activeMembers"].(float64); got != 4 {
		t.Fatalf("active members %v want 4", got)
	}
}

func TestSamePersonInTwoBusinessesCountedInEach(t *testing.T) {
	h := newHarness(t)
	bizID, _ := h.readyAdmin()
	ctx := t.Context()
	owner, _ := h.store.GetUserByEmail(ctx, "thandi@example.co.za")
	status, body, _ := h.do("POST", "/api/v1/businesses", map[string]any{"name": "Second Business", "title": "Administrator"})
	if status != 200 {
		t.Fatalf("second business %v", body)
	}
	second := body["business"].(map[string]any)["id"].(string)
	_ = owner
	for _, id := range []string{bizID, second} {
		if got := summaryOf(t, h, id)["activeMembers"].(float64); got != 1 {
			t.Fatalf("business %s active members %v", id, got)
		}
	}
	_ = ctx
}

func TestFailedKeyCallIsNotRecorded(t *testing.T) {
	resetActivityThrottle()
	h := newHarness(t)
	bizID, _ := h.readyAdmin()
	status, body, _ := h.do("POST", "/api/v1/businesses/"+bizID+"/apikeys", map[string]any{"name": "clerk key", "role": "Clerk", "title": "Clerk"})
	if status != 200 {
		t.Fatalf("key %v", body)
	}
	secret := body["secret"].(string)
	id := body["key"].(map[string]any)["id"].(string)
	// A Clerk key cannot list API keys.
	if st, _ := h.doKey("GET", "/api/v1/businesses/"+bizID+"/apikeys", secret, nil); st < 400 {
		t.Fatalf("expected refusal, got %d", st)
	}
	uses, _ := h.store.ListAPIKeyUses(t.Context(), bizID)
	if _, ok := uses[id]; ok {
		t.Fatal("refused call was recorded as use")
	}
	if st, _ := h.doKey("GET", "/v1/businesses/"+bizID, "sk_wrong", nil); st < 400 {
		t.Fatal("bad key should fail")
	}
}
