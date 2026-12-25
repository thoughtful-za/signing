package httpapi

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/thoughtful-za/signing/internal/crypto"
	"github.com/thoughtful-za/signing/internal/store"
)

func keysOf(t *testing.T, b map[string]any) []map[string]any {
	t.Helper()
	raw, _ := b["keys"].([]any)
	out := []map[string]any{}
	for _, k := range raw {
		out = append(out, k.(map[string]any))
	}
	return out
}

func findKey(list []map[string]any, id string) map[string]any {
	for _, k := range list {
		if k["id"] == id {
			return k
		}
	}
	return nil
}

func createKey(t *testing.T, h *dynHarness, biz, name, role string) (string, string) {
	t.Helper()
	st, b, _ := h.do("POST", "/api/v1/businesses/"+biz+"/apikeys", map[string]any{"name": name, "role": role})
	if st != 200 {
		t.Fatalf("create key %d %v", st, b)
	}
	return b["key"].(map[string]any)["id"].(string), b["secret"].(string)
}

func TestAPIKeyListManageOldKeys(t *testing.T) {
	h := newDynamoHarness(t)
	h.signupAndVerify("Owner One", "owner1@example.com", "0821110101", "Password123!")
	h.enable2FA()
	biz := mkBusiness(t, h, "Keys Business")
	ctx := context.Background()
	owner, _ := h.store.GetUserByEmail(ctx, "owner1@example.com")

	// An old key stored before this change: no new fields, written the old way.
	oldRaw := "0123456789abcdef0123456789abcdef0123456789abcdef"
	old := store.APIKey{ID: "oldkey01", BusinessID: biz, Name: "Old integration", Prefix: oldRaw[:8], Hash: crypto.SHA256Hex(oldRaw), Role: "Clerk", UserID: owner.ID, CreatedAt: time.Now().UTC().Add(-72 * time.Hour)}
	if err := h.store.PutAPIKey(ctx, old); err != nil {
		t.Fatal(err)
	}
	newID, newSecret := createKey(t, h, biz, "New integration", "Clerk")

	st, b, raw := h.do("GET", "/api/v1/businesses/"+biz+"/apikeys", nil)
	if st != 200 {
		t.Fatalf("list %d %s", st, raw)
	}
	list := keysOf(t, b)
	if len(list) != 2 || list[0]["id"] != newID || list[1]["id"] != "oldkey01" {
		t.Fatalf("want newest first with old key, got %s", raw)
	}
	if findKey(list, "oldkey01")["status"] != "active" {
		t.Fatalf("old key status %s", raw)
	}
	if strings.Contains(raw, oldRaw) || strings.Contains(raw, old.Hash) || strings.Contains(raw, crypto.SHA256Hex(strings.TrimPrefix(newSecret, "sk_"))) || strings.Contains(raw, "\"hash\"") || strings.Contains(raw, "\"secret\"") {
		t.Fatalf("list leaked secret or hash: %s", raw)
	}
	if st, _, _ := h.doKey("GET", "/api/v1/businesses/"+biz, "sk_"+oldRaw, nil); st != 200 {
		t.Fatalf("old key should work: %d", st)
	}

	// Deactivate the old key: stops at once, stays listed.
	st, b, raw = h.do("POST", "/api/v1/businesses/"+biz+"/apikeys/oldkey01/revoke", map[string]any{})
	if st != 200 {
		t.Fatalf("deactivate %d %s", st, raw)
	}
	if st, _, _ := h.doKey("GET", "/api/v1/businesses/"+biz, "sk_"+oldRaw, nil); st != 401 {
		t.Fatalf("deactivated key still works: %d", st)
	}
	_, b, raw = h.do("GET", "/api/v1/businesses/"+biz+"/apikeys", nil)
	k := findKey(keysOf(t, b), "oldkey01")
	if k == nil || k["status"] != "deactivated" || k["canReactivate"] != true {
		t.Fatalf("deactivated key listing %s", raw)
	}

	// Reactivate.
	st, _, raw = h.do("POST", "/api/v1/businesses/"+biz+"/apikeys/oldkey01/reactivate", map[string]any{})
	if st != 200 {
		t.Fatalf("reactivate %d %s", st, raw)
	}
	if st, _, _ := h.doKey("GET", "/api/v1/businesses/"+biz, "sk_"+oldRaw, nil); st != 200 {
		t.Fatalf("reactivated key does not work: %d", st)
	}

	// Delete: gone from list, never works again, cannot be reactivated.
	st, _, raw = h.do("DELETE", "/api/v1/businesses/"+biz+"/apikeys/oldkey01", nil)
	if st != 200 {
		t.Fatalf("delete %d %s", st, raw)
	}
	if st, _, _ := h.doKey("GET", "/api/v1/businesses/"+biz, "sk_"+oldRaw, nil); st != 401 {
		t.Fatalf("deleted key still works: %d", st)
	}
	_, b, raw = h.do("GET", "/api/v1/businesses/"+biz+"/apikeys", nil)
	if findKey(keysOf(t, b), "oldkey01") != nil {
		t.Fatalf("deleted key still listed %s", raw)
	}
	for _, p := range []string{"reactivate", "revoke"} {
		if st, _, _ := h.do("POST", "/api/v1/businesses/"+biz+"/apikeys/oldkey01/"+p, map[string]any{}); st != 404 {
			t.Fatalf("%s deleted key: %d", p, st)
		}
	}
	if st, _, _ := h.do("DELETE", "/api/v1/businesses/"+biz+"/apikeys/oldkey01", nil); st != 404 {
		t.Fatalf("delete twice: %d", st)
	}
	if st, _, _ := h.doKey("GET", "/api/v1/businesses/"+biz, "sk_"+oldRaw, nil); st != 401 {
		t.Fatalf("deleted key revived: %d", st)
	}

	// Audit trail recorded create, deactivate, reactivate, delete.
	ev, err := h.store.ListAudit(ctx, "bizkeys:"+biz)
	if err != nil {
		t.Fatal(err)
	}
	var actions []string
	for _, e := range ev {
		actions = append(actions, e.Action)
		if strings.Contains(e.Detail, oldRaw) || strings.Contains(e.Detail, newSecret) {
			t.Fatalf("audit leaked secret")
		}
	}
	got := strings.Join(actions, ",")
	if got != "api_key_created,api_key_deactivated,api_key_reactivated,api_key_deleted" {
		t.Fatalf("audit actions %s", got)
	}

	// Deleting an active key also stops it.
	if st, _, _ := h.do("DELETE", "/api/v1/businesses/"+biz+"/apikeys/"+newID, nil); st != 200 {
		t.Fatal("delete active")
	}
	if st, _, _ := h.doKey("GET", "/api/v1/businesses/"+biz, newSecret, nil); st != 401 {
		t.Fatalf("deleted active key works: %d", st)
	}
	_, b, raw = h.do("GET", "/api/v1/businesses/"+biz+"/apikeys", nil)
	if b["keys"] == nil {
		t.Fatalf("empty list must be [] not null: %s", raw)
	}
}

func TestAPIKeyManageAccessControl(t *testing.T) {
	h := newDynamoHarness(t)
	h.signupAndVerify("Owner A", "ownera@example.com", "0821110102", "Password123!")
	h.enable2FA()
	bizA := mkBusiness(t, h, "Business A")
	idA, secretA := createKey(t, h, bizA, "A key", "Admin")

	other := h.newClient()
	other.signupAndVerify("Owner B", "ownerb@example.com", "0821110103", "Password123!")
	other.enable2FA()
	bizB := mkBusiness(t, other, "Business B")

	// Another owner cannot list or change A's keys, through A's business or their own.
	if st, _, _ := other.do("GET", "/api/v1/businesses/"+bizA+"/apikeys", nil); st != 403 {
		t.Fatalf("other owner list: %d", st)
	}
	for _, req := range [][2]string{{"POST", "/revoke"}, {"POST", "/reactivate"}, {"DELETE", ""}} {
		for _, base := range []string{bizA, bizB} {
			var body any
			if req[0] == "POST" {
				body = map[string]any{}
			}
			st, _, _ := other.do(req[0], "/api/v1/businesses/"+base+"/apikeys/"+idA+req[1], body)
			if base == bizA && st != 403 {
				t.Fatalf("other owner %s via A: %d", req[0]+req[1], st)
			}
			if base == bizB && st != 404 {
				t.Fatalf("other owner %s via B: %d", req[0]+req[1], st)
			}
		}
	}
	if st, _, _ := h.doKey("GET", "/api/v1/businesses/"+bizA, secretA, nil); st != 200 {
		t.Fatal("A key must still work")
	}

	// A non-admin member cannot manage keys.
	clerk, _ := inviteAndJoin(t, h, bizA, "Clerk A", "clerka@example.com", "0821110104", "Clerk")
	if st, _, _ := clerk.do("GET", "/api/v1/businesses/"+bizA+"/apikeys", nil); st != 403 {
		t.Fatalf("clerk list: %d", st)
	}
	if st, _, _ := clerk.do("DELETE", "/api/v1/businesses/"+bizA+"/apikeys/"+idA, nil); st != 403 {
		t.Fatalf("clerk delete: %d", st)
	}

	// Signed out.
	anon := h.newClient()
	if st, _, _ := anon.do("GET", "/api/v1/businesses/"+bizA+"/apikeys", nil); st != 401 {
		t.Fatalf("anon list: %d", st)
	}

	// Record what an Admin API key could do before, and keep the same rule.
	stList, _, _ := h.doKey("GET", "/api/v1/businesses/"+bizA+"/apikeys", secretA, nil)
	t.Logf("admin API key listing keys: %d", stList)
	clerkKeyID, clerkSecret := createKey(t, h, bizA, "Clerk key", "Clerk")
	_ = clerkKeyID
	if st, _, _ := h.doKey("GET", "/api/v1/businesses/"+bizA+"/apikeys", clerkSecret, nil); st != 403 {
		t.Fatalf("clerk API key list: %d", st)
	}
	if st, _, _ := h.doKey("DELETE", "/api/v1/businesses/"+bizA+"/apikeys/"+idA, clerkSecret, nil); st != 403 {
		t.Fatalf("clerk API key delete: %d", st)
	}
}

func TestAPIKeyStoppedByDisableStaysOff(t *testing.T) {
	h := newDynamoHarness(t)
	h.signupAndVerify("Key Owner", "kowner@example.com", "0821110105", "Password123!")
	sec, _ := h.enable2FA()
	biz := mkBusiness(t, h, "Disable Keys")
	id, secret := createKey(t, h, biz, "Mine", "Admin")
	if st, b, _ := h.do("POST", "/api/v1/auth/account/disable", map[string]any{"confirm": true, "code": totpNow(t, sec)}); st != 200 || b["apiKeysStopped"].(float64) != 1 {
		t.Fatalf("disable %d %v", st, b)
	}
	c := h.newClient()
	c.do("POST", "/api/v1/auth/login", map[string]string{"email": "kowner@example.com", "password": "Password123!"})
	tok := lastReenableToken(t, h, "kowner@example.com")
	if st, b, _ := c.do("POST", "/api/v1/auth/account/re-enable", map[string]string{"token": tok, "code": totpNow(t, sec)}); st != 200 {
		t.Fatalf("reenable %d %v", st, b)
	}
	if st, _, _ := h.doKey("GET", "/api/v1/businesses/"+biz, secret, nil); st != 401 {
		t.Fatalf("stopped key came back: %d", st)
	}
	_, b, raw := c.do("GET", "/api/v1/businesses/"+biz+"/apikeys", nil)
	k := findKey(keysOf(t, b), id)
	if k == nil || k["status"] != "deactivated" || k["canReactivate"] != false {
		t.Fatalf("stopped key listing %s", raw)
	}
	if st, b, _ := c.do("POST", "/api/v1/businesses/"+biz+"/apikeys/"+id+"/reactivate", map[string]any{}); st != 409 {
		t.Fatalf("reactivate stopped key %d %v", st, b)
	}
	if st, _, _ := h.doKey("GET", "/api/v1/businesses/"+biz, secret, nil); st != 401 {
		t.Fatalf("stopped key revived by reactivate: %d", st)
	}

	// A legacy key revoked before flags existed, whose owner disabled the account: stays off.
	legacyRaw := "aaaabbbbccccddddaaaabbbbccccddddaaaabbbbccccdddd"
	u, _ := h.store.GetUserByEmail(context.Background(), "kowner@example.com")
	legacy := store.APIKey{ID: "legacy01", BusinessID: biz, Name: "Legacy", Prefix: legacyRaw[:8], Hash: crypto.SHA256Hex(legacyRaw), Role: "Clerk", UserID: u.ID, Revoked: true, CreatedAt: time.Now().UTC()}
	_ = h.store.PutAPIKey(context.Background(), legacy)
	if st, _, _ := c.do("POST", "/api/v1/businesses/"+biz+"/apikeys/legacy01/reactivate", map[string]any{}); st != 409 {
		t.Fatalf("legacy reactivate %d", st)
	}
}
