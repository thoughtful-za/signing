package httpapi

import (
	"context"
	"testing"
	"time"

	"github.com/thoughtful-za/signing/internal/crypto"
	"github.com/thoughtful-za/signing/internal/store"
)

func (h *harness) loginAs(t *testing.T, email string) {
	t.Helper()
	h.cookie = csrfOnly(h.cookie)
	st, body, _ := h.do("POST", "/api/v1/auth/login", map[string]string{"email": email, "password": "correct horse battery"})
	if st != 200 {
		t.Fatalf("login %s %d %v", email, st, body)
	}
}

func (h *harness) memberRole(biz, uid string) string {
	m, _ := h.store.GetMember(context.Background(), biz, uid)
	return m.Role
}

func TestChangeRoleRules(t *testing.T) {
	h := newHarness(t)
	biz, _ := h.readyAdmin()
	admin := h.memberID(biz, "thandi@example.co.za")
	clerk := h.addMember(biz, "Sipho Dlamini", "sipho@example.co.za", "082 555 0101", "Clerk Desk", "Clerk", false)
	clerk2FA := h.addMember(biz, "Nomsa Khumalo", "nomsa@example.co.za", "082 555 0103", "Clerk Desk", "Clerk", true)

	// The last active Admin cannot be moved to another role.
	st, body, _ := h.do("PATCH", "/api/v1/businesses/"+biz+"/members/"+admin, map[string]string{"role": "Manager"})
	if st != 400 || body["error"] != "a business must always have at least one active Admin" {
		t.Fatalf("demoting the last Admin: %d %v", st, body)
	}
	if h.memberRole(biz, admin) != "Admin" {
		t.Fatal("last Admin was demoted")
	}

	// A person without 2FA cannot be moved to a role that needs 2FA.
	for _, role := range []string{"Admin", "Manager", "Filer"} {
		st, body, _ = h.do("PATCH", "/api/v1/businesses/"+biz+"/members/"+clerk, map[string]string{"role": role})
		if st != 400 || body["code"] != "2fa_required" {
			t.Fatalf("to %s without 2FA: %d %v", role, st, body)
		}
	}
	st, body, _ = h.do("PATCH", "/api/v1/businesses/"+biz+"/members/"+clerk2FA, map[string]string{"role": "Filer"})
	if st != 200 || h.memberRole(biz, clerk2FA) != "Filer" {
		t.Fatalf("clerk with 2FA to Filer: %d %v", st, body)
	}

	// A removed person cannot have their role changed.
	h.do("POST", "/api/v1/businesses/"+biz+"/members/"+clerk+"/remove", map[string]any{})
	st, body, _ = h.do("PATCH", "/api/v1/businesses/"+biz+"/members/"+clerk, map[string]string{"role": "Clerk"})
	if st != 400 {
		t.Fatalf("removed member role change: %d %v", st, body)
	}

	// The member list says who has 2FA.
	_, _, raw := h.do("GET", "/api/v1/businesses/"+biz+"/members", nil)
	_, body, _ = h.do("GET", "/api/v1/businesses/"+biz+"/members", nil)
	found := map[string]bool{}
	for _, it := range body["members"].([]any) {
		m := it.(map[string]any)
		v, ok := m["twoFactorEnabled"].(bool)
		if !ok {
			t.Fatalf("twoFactorEnabled missing: %s", raw)
		}
		found[m["userId"].(string)] = v
	}
	if !found[admin] || !found[clerk2FA] || found[clerk] {
		t.Fatalf("twoFactorEnabled wrong: %v", found)
	}

	// A Clerk cannot change roles.
	h.loginAs(t, "nomsa@example.co.za")
	st, body, _ = h.do("PATCH", "/api/v1/businesses/"+biz+"/members/"+clerk2FA, map[string]string{"role": "Clerk"})
	if st == 200 {
		t.Fatalf("non-admin changed a role: %d %v", st, body)
	}
}

func TestChangeRoleAPIKeyOwnerMustBeAdmin(t *testing.T) {
	h := newHarness(t)
	biz, _ := h.readyAdmin()
	second := h.addMember(biz, "Aisha Patel", "aisha@example.co.za", "082 555 0104", "Director", "Admin", true)
	clerk := h.addMember(biz, "Sipho Dlamini", "sipho@example.co.za", "082 555 0101", "Clerk Desk", "Clerk", true)

	raw := "0123456789abcdef0123456789abcdef0123456789abcdef"
	if err := h.store.PutAPIKey(context.Background(), store.APIKey{
		ID: "k-second", BusinessID: biz, Name: "Aisha key", Prefix: raw[:8], Hash: crypto.SHA256Hex(raw),
		Role: store.RoleAdmin, UserID: second, CreatedAt: time.Now().UTC(),
	}); err != nil {
		t.Fatal(err)
	}
	// While Aisha is an Admin, her Admin key can change roles.
	st, body := h.doKey("PATCH", "/api/v1/businesses/"+biz+"/members/"+clerk, "sk_"+raw, map[string]string{"role": "Filer"})
	if st != 200 || h.memberRole(biz, clerk) != "Filer" {
		t.Fatalf("admin key of an Admin: %d %v", st, body)
	}
	// Aisha is moved to Clerk. Her old Admin key must no longer change roles.
	st2, body2, _ := h.do("PATCH", "/api/v1/businesses/"+biz+"/members/"+second, map[string]string{"role": "Clerk"})
	if st2 != 200 {
		t.Fatalf("demote second admin %d %v", st2, body2)
	}
	st, body = h.doKey("PATCH", "/api/v1/businesses/"+biz+"/members/"+clerk, "sk_"+raw, map[string]string{"role": "Clerk"})
	if st != 403 || body["error"] != "only an Admin can change roles" {
		t.Fatalf("admin key owned by a former Admin: %d %v", st, body)
	}
	if h.memberRole(biz, clerk) != "Filer" {
		t.Fatal("role changed by a key whose owner is not an Admin")
	}

	// An Admin-owned key whose own role is Clerk still cannot change roles.
	st3, body3, _ := h.do("POST", "/api/v1/businesses/"+biz+"/apikeys", map[string]any{"name": "clerk key", "role": "Clerk"})
	if st3 != 200 {
		t.Fatalf("create key %d %v", st3, body3)
	}
	clerkKey, _ := body3["secret"].(string)
	st, body = h.doKey("PATCH", "/api/v1/businesses/"+biz+"/members/"+clerk, clerkKey, map[string]string{"role": "Clerk"})
	if st != 403 {
		t.Fatalf("clerk-role key owned by Admin: %d %v", st, body)
	}
}

func TestChangeRoleSelfDemotionWithSecondAdmin(t *testing.T) {
	h := newHarness(t)
	biz, _ := h.readyAdmin()
	admin := h.memberID(biz, "thandi@example.co.za")
	h.addMember(biz, "Aisha Patel", "aisha@example.co.za", "082 555 0104", "Director", "Admin", true)
	st, body, _ := h.do("PATCH", "/api/v1/businesses/"+biz+"/members/"+admin, map[string]string{"role": "Manager"})
	if st != 200 || h.memberRole(biz, admin) != "Manager" {
		t.Fatalf("self demotion with another Admin: %d %v", st, body)
	}
}
