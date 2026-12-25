package httpapi

import (
	"context"
	"reflect"
	"strings"
	"sync"
	"testing"

	"github.com/thoughtful-za/signing/internal/crypto"
	"github.com/thoughtful-za/signing/internal/store"
)

func renamePath(biz, kid string) string {
	return "/api/v1/businesses/" + biz + "/apikeys/" + kid
}

func TestAPIKeyRename(t *testing.T) {
	h := newDynamoHarness(t)
	h.signupAndVerify("Owner One", "owner1@example.com", "0821110201", "Password123!")
	h.enable2FA()
	biz := mkBusiness(t, h, "Rename Business")
	ctx := context.Background()
	id, secret := createKey(t, h, biz, "Integration", "Clerk")
	offID, offSecret := createKey(t, h, biz, "Old link", "Manager")
	if st, _, raw := h.do("POST", renamePath(biz, offID)+"/revoke", map[string]any{}); st != 200 {
		t.Fatalf("deactivate %d %s", st, raw)
	}
	before, err := h.store.GetAPIKey(ctx, biz, id)
	if err != nil {
		t.Fatal(err)
	}
	offBefore, _ := h.store.GetAPIKey(ctx, biz, offID)

	// Rename an active key. Spaces around the name are trimmed.
	st, b, raw := h.do("PATCH", renamePath(biz, id), map[string]any{"name": "  he3 sync  "})
	if st != 200 {
		t.Fatalf("rename %d %s", st, raw)
	}
	kv, _ := b["key"].(map[string]any)
	if kv == nil || kv["name"] != "he3 sync" || kv["status"] != "active" {
		t.Fatalf("rename response %s", raw)
	}
	if strings.Contains(raw, secret) || strings.Contains(raw, before.Hash) || strings.Contains(raw, "\"hash\"") {
		t.Fatalf("rename leaked secret or hash: %s", raw)
	}
	after, _ := h.store.GetAPIKey(ctx, biz, id)
	want := before
	want.Name = "he3 sync"
	if !reflect.DeepEqual(want, after) {
		t.Fatalf("rename changed more than the name:\nbefore %+v\nafter  %+v", before, after)
	}
	if after.Hash != crypto.SHA256Hex(strings.TrimPrefix(secret, "sk_")) {
		t.Fatal("hash changed")
	}
	if st, _, _ := h.doKey("GET", "/api/v1/businesses/"+biz, secret, nil); st != 200 {
		t.Fatalf("renamed key stopped working: %d", st)
	}

	// A deactivated key can be renamed and stays deactivated.
	st, b, raw = h.do("PATCH", renamePath(biz, offID), map[string]any{"name": "Old link renamed"})
	if st != 200 {
		t.Fatalf("rename deactivated %d %s", st, raw)
	}
	if kv, _ := b["key"].(map[string]any); kv == nil || kv["status"] != "deactivated" || kv["canReactivate"] != true {
		t.Fatalf("deactivated rename response %s", raw)
	}
	offAfter, _ := h.store.GetAPIKey(ctx, biz, offID)
	wantOff := offBefore
	wantOff.Name = "Old link renamed"
	if !reflect.DeepEqual(wantOff, offAfter) {
		t.Fatalf("rename changed a deactivated key beyond its name:\nbefore %+v\nafter  %+v", offBefore, offAfter)
	}
	if st, _, _ := h.doKey("GET", "/api/v1/businesses/"+biz, offSecret, nil); st != 401 {
		t.Fatalf("renamed deactivated key works: %d", st)
	}

	// The same name again changes nothing and adds no audit entry.
	if st, _, raw := h.do("PATCH", renamePath(biz, id), map[string]any{"name": "he3 sync"}); st != 200 {
		t.Fatalf("same name %d %s", st, raw)
	}

	// Bad names are refused and the stored name stays.
	long := strings.Repeat("a", 81)
	for _, bad := range []map[string]any{
		{"name": ""}, {"name": "   "}, {"name": "two\nlines"}, {"name": "tab\there"}, {"name": long}, {},
	} {
		st, b, raw := h.do("PATCH", renamePath(biz, id), bad)
		if st != 400 {
			t.Fatalf("bad name %v: %d %s", bad, st, raw)
		}
		if msg, _ := b["error"].(string); msg == "" {
			t.Fatalf("bad name %v: no message %s", bad, raw)
		}
	}
	if st, _, raw := h.do("PATCH", renamePath(biz, id), map[string]any{"name": strings.Repeat("é", 80)}); st != 200 {
		t.Fatalf("80 characters should be allowed: %d %s", st, raw)
	}
	cur, _ := h.store.GetAPIKey(ctx, biz, id)
	if cur.Name != strings.Repeat("é", 80) {
		t.Fatalf("stored name %q", cur.Name)
	}

	// A deleted key cannot be renamed.
	if st, _, _ := h.do("DELETE", renamePath(biz, offID), nil); st != 200 {
		t.Fatal("delete")
	}
	if st, _, _ := h.do("PATCH", renamePath(biz, offID), map[string]any{"name": "Back"}); st != 404 {
		t.Fatalf("rename deleted key: %d", st)
	}
	if st, _, _ := h.do("PATCH", renamePath(biz, "nosuchkey"), map[string]any{"name": "Back"}); st != 404 {
		t.Fatalf("rename missing key: %d", st)
	}

	// Audit trail records the renames with old and new names, never the secret.
	ev, err := h.store.ListAudit(ctx, "bizkeys:"+biz)
	if err != nil {
		t.Fatal(err)
	}
	var renames []string
	for _, e := range ev {
		if e.Action == "api_key_renamed" {
			renames = append(renames, e.Detail)
		}
		if strings.Contains(e.Detail, secret) || strings.Contains(e.Detail, offSecret) {
			t.Fatal("audit leaked secret")
		}
	}
	if len(renames) != 3 || !strings.Contains(renames[0], "Integration renamed to he3 sync") || !strings.Contains(renames[1], "Old link renamed to Old link renamed") {
		t.Fatalf("rename audit %q", renames)
	}
}

func TestAPIKeyRenameAccessControl(t *testing.T) {
	h := newDynamoHarness(t)
	h.signupAndVerify("Owner A", "ownera@example.com", "0821110202", "Password123!")
	h.enable2FA()
	bizA := mkBusiness(t, h, "Business A")
	idA, secretA := createKey(t, h, bizA, "A key", "Admin")

	other := h.newClient()
	other.signupAndVerify("Owner B", "ownerb@example.com", "0821110203", "Password123!")
	other.enable2FA()
	bizB := mkBusiness(t, other, "Business B")

	if st, _, _ := other.do("PATCH", renamePath(bizA, idA), map[string]any{"name": "Taken"}); st != 403 {
		t.Fatalf("other owner rename via A: %d", st)
	}
	if st, _, _ := other.do("PATCH", renamePath(bizB, idA), map[string]any{"name": "Taken"}); st != 404 {
		t.Fatalf("other owner rename via B: %d", st)
	}

	for _, role := range []string{"Clerk"} {
		m, _ := inviteAndJoin(t, h, bizA, role+" A", strings.ToLower(role)+"a@example.com", "0821110210", role)
		if st, _, _ := m.do("PATCH", renamePath(bizA, idA), map[string]any{"name": "Taken"}); st != 403 {
			t.Fatalf("%s rename: %d", role, st)
		}
	}

	// An API key, even an Admin key, cannot rename keys.
	if st, b, _ := h.doKey("PATCH", renamePath(bizA, idA), secretA, map[string]any{"name": "By key"}); st != 403 || b["code"] != "session_required" {
		t.Fatalf("api key rename: want 403 session_required, got %d %v", st, b)
	}

	anon := h.newClient()
	if st, _, _ := anon.do("PATCH", renamePath(bizA, idA), map[string]any{"name": "Anon"}); st != 401 {
		t.Fatalf("anon rename: %d", st)
	}

	cur, _ := h.store.GetAPIKey(context.Background(), bizA, idA)
	if cur.Name != "A key" {
		t.Fatalf("name changed by a refused request: %q", cur.Name)
	}

	// A second Admin of the business can rename.
	adm := h.newClient()
	adm.signupAndVerify("Admin Two", "admin2@example.com", "0821110209", "Password123!")
	adm.enable2FA()
	st, b, _ := h.do("POST", "/api/v1/businesses/"+bizA+"/invites", map[string]string{"email": "admin2@example.com", "name": "Admin Two", "title": "Admin", "role": "Admin"})
	if st != 200 {
		t.Fatalf("invite admin %d %v", st, b)
	}
	if st, b, _ := adm.do("POST", "/api/v1/invites/"+b["token"].(string)+"/accept", map[string]string{"title": "Admin"}); st != 200 {
		t.Fatalf("accept admin %d %v", st, b)
	}
	if st, _, raw := adm.do("PATCH", renamePath(bizA, idA), map[string]any{"name": "By second admin"}); st != 200 {
		t.Fatalf("second admin rename: %d %s", st, raw)
	}
}

func TestAPIKeyRenameDoesNotUndoDeactivateOrDelete(t *testing.T) {
	ctx := context.Background()
	for _, st := range []*store.Dynamo{store.NewFakeDynamo()} {
		k := store.APIKey{ID: "k1", BusinessID: "b1", Name: "Integration", Prefix: "abcd1234", Hash: "h1", Role: "Clerk", UserID: "u1"}
		if err := st.PutAPIKey(ctx, k); err != nil {
			t.Fatal(err)
		}
		var wg sync.WaitGroup
		for i := 0; i < 20; i++ {
			wg.Add(2)
			go func() {
				defer wg.Done()
				_, _ = st.MutateAPIKey(ctx, "b1", "k1", func(cur store.APIKey) (store.APIKey, bool, error) {
					cur.Name = "Renamed"
					return cur, true, nil
				})
			}()
			go func() {
				defer wg.Done()
				_, _ = st.MutateAPIKey(ctx, "b1", "k1", func(cur store.APIKey) (store.APIKey, bool, error) {
					if cur.Revoked {
						return cur, false, nil
					}
					cur.Revoked = true
					cur.DeactivatedByAdmin = true
					return cur, true, nil
				})
			}()
		}
		wg.Wait()
		cur, err := st.GetAPIKey(ctx, "b1", "k1")
		if err != nil {
			t.Fatal(err)
		}
		if !cur.Revoked || !cur.DeactivatedByAdmin {
			t.Fatalf("rename undid deactivate: %+v", cur)
		}
		// Delete while renaming: the key stays deleted.
		wg.Add(2)
		go func() {
			defer wg.Done()
			_, _ = st.MutateAPIKey(ctx, "b1", "k1", func(cur store.APIKey) (store.APIKey, bool, error) {
				cur.Name = "Again"
				return cur, true, nil
			})
		}()
		go func() {
			defer wg.Done()
			_, _ = st.MutateAPIKey(ctx, "b1", "k1", func(cur store.APIKey) (store.APIKey, bool, error) {
				cur.Deleted = true
				cur.Revoked = true
				return cur, true, nil
			})
		}()
		wg.Wait()
		cur, _ = st.GetAPIKey(ctx, "b1", "k1")
		if !cur.Deleted || !cur.Revoked {
			t.Fatalf("rename undid delete: %+v", cur)
		}
	}

	mem := store.NewMemory()
	k := store.APIKey{ID: "k2", BusinessID: "b1", Name: "Integration", Hash: "h2", Role: "Clerk"}
	if err := mem.PutAPIKey(ctx, k); err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	for i := 0; i < 50; i++ {
		wg.Add(2)
		go func() {
			defer wg.Done()
			_, _ = mem.MutateAPIKey(ctx, "b1", "k2", func(cur store.APIKey) (store.APIKey, bool, error) {
				cur.Name = "Renamed"
				return cur, true, nil
			})
		}()
		go func() {
			defer wg.Done()
			_, _ = mem.MutateAPIKey(ctx, "b1", "k2", func(cur store.APIKey) (store.APIKey, bool, error) {
				cur.Revoked = true
				return cur, true, nil
			})
		}()
	}
	wg.Wait()
	cur, _ := mem.GetAPIKey(ctx, "b1", "k2")
	if !cur.Revoked {
		t.Fatalf("memory: rename undid deactivate: %+v", cur)
	}
}

func TestCleanAPIKeyName(t *testing.T) {
	if n, p := cleanAPIKeyName("  Integration "); n != "Integration" || p != "" {
		t.Fatalf("trim: %q %q", n, p)
	}
	for _, bad := range []string{"", " \t ", "a\u0000b", "a\u0085b", strings.Repeat("x", 81)} {
		if _, p := cleanAPIKeyName(bad); p == "" {
			t.Fatalf("accepted %q", bad)
		}
	}
}
