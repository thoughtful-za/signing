package httpapi

import (
	"strings"
	"testing"

	"github.com/thoughtful-za/signing/internal/store"
)

func TestCannotPauseOwnMembership(t *testing.T) {
	e := setupKeyReach(t)
	h := e.h
	ctx := t.Context()
	base := "/api/v1/businesses/" + e.bizA + "/members/"
	own, err := h.store.GetMember(ctx, e.bizA, e.owner.ID)
	if err != nil {
		t.Fatal(err)
	}

	st, body, _ := h.do("PATCH", base+e.owner.ID, map[string]any{"role": "Manager"})
	if st != 400 || !strings.Contains(body["error"].(string), "at least one active Admin") {
		t.Fatalf("last Admin demotion should fail: %d %v", st, body)
	}
	st, body = h.doKey("PATCH", base+e.owner.ID, e.adminKey, map[string]any{"role": "Manager"})
	if st != 400 {
		t.Fatalf("API last Admin demotion should fail: %d %v", st, body)
	}

	other := own
	other.UserID = "second-admin"
	other.Name = "Second Admin"
	other.Role = store.RoleAdmin
	other.Status = store.MemberActive
	if err := h.store.PutMember(ctx, other); err != nil {
		t.Fatal(err)
	}

	st, body, _ = h.do("POST", base+e.owner.ID+"/pause", map[string]any{})
	if st != 400 || !strings.Contains(body["error"].(string), "cannot pause yourself") {
		t.Fatalf("self pause should fail: %d %v", st, body)
	}
	st, body = h.doKey("POST", base+e.owner.ID+"/pause", e.adminKey, map[string]any{})
	if st != 400 || !strings.Contains(body["error"].(string), "cannot pause yourself") {
		t.Fatalf("API self pause should fail: %d %v", st, body)
	}
	got, _ := h.store.GetMember(ctx, e.bizA, e.owner.ID)
	if got.Status != store.MemberActive || got.Role != store.RoleAdmin {
		t.Fatalf("own membership changed: %+v", got)
	}

	st, body, _ = h.do("POST", base+other.UserID+"/pause", map[string]any{})
	if st != 200 {
		t.Fatalf("pausing another member should work: %d %v", st, body)
	}
	got, _ = h.store.GetMember(ctx, e.bizA, other.UserID)
	if got.Status != store.MemberPaused {
		t.Fatalf("other member not paused: %+v", got)
	}
}
