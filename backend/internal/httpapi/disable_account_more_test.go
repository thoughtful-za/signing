package httpapi

import (
	"strings"
	"sync"
	"testing"
)

func mkBusiness(t *testing.T, h *dynHarness, name string) string {
	t.Helper()
	st, b, _ := h.do("POST", "/api/v1/businesses", map[string]any{"name": name})
	if st != 200 {
		t.Fatalf("business %d %v", st, b)
	}
	return b["business"].(map[string]any)["id"].(string)
}

func inviteAndJoin(t *testing.T, admin *dynHarness, bizID, name, email, local, role string) (*dynHarness, string) {
	t.Helper()
	st, b, _ := admin.do("POST", "/api/v1/businesses/"+bizID+"/invites", map[string]string{"email": email, "name": name, "title": role, "role": role})
	if st != 200 {
		t.Fatalf("invite %d %v", st, b)
	}
	tok := b["token"].(string)
	c := admin.newClient()
	c.signupAndVerify(name, email, local, "Password123!")
	st, b, _ = c.do("POST", "/api/v1/invites/"+tok+"/accept", map[string]string{"title": role})
	if st != 200 {
		t.Fatalf("accept %d %v", st, b)
	}
	return c, b["member"].(map[string]any)["userId"].(string)
}

func TestDisableStopsOwnedAPIKeysAndTheyStayStopped(t *testing.T) {
	h := newDynamoHarness(t)
	h.signupAndVerify("Key Owner", "keys@example.com", "0821110007", "Password123!")
	sec, _ := h.enable2FA()
	twoFASecrets.Store("keys@example.com", sec)
	bizID := mkBusiness(t, h, "Key Business")
	st, b, _ := h.do("POST", "/api/v1/businesses/"+bizID+"/apikeys", map[string]any{"name": "Mine", "role": "Admin"})
	if st != 200 {
		t.Fatalf("key %d %v", st, b)
	}
	secret := b["secret"].(string)
	if st, _, _ := h.doKey("GET", "/api/v1/businesses/"+bizID, secret, nil); st != 200 {
		t.Fatal("key should work before disable")
	}
	// An API key cannot disable the account.
	if st, b, _ := h.doKey("POST", "/api/v1/auth/account/disable", secret, map[string]any{"confirm": true}); st != 403 || b["code"] != "session_required" {
		t.Fatalf("api key disable %d %v", st, b)
	}
	// Re-login after 2FA setup keeps the session usable (setup does not sign out).
	if st, b, _ := h.do("POST", "/api/v1/auth/account/disable", map[string]any{"confirm": true, "code": totpNow(t, must2FASecret(t, h, "keys@example.com"))}); st != 200 || b["apiKeysStopped"].(float64) != 1 {
		t.Fatalf("disable %d %v", st, b)
	}
	if st, _, _ := h.doKey("GET", "/api/v1/businesses/"+bizID, secret, nil); st != 401 {
		t.Fatalf("key still works while disabled: %d", st)
	}
	c := h.newClient()
	c.do("POST", "/api/v1/auth/login", map[string]string{"email": "keys@example.com", "password": "Password123!"})
	tok := lastReenableToken(t, h, "keys@example.com")
	if st, b, _ := c.do("POST", "/api/v1/auth/account/re-enable", map[string]string{"token": tok, "code": totpNow(t, must2FASecret(t, h, "keys@example.com"))}); st != 200 {
		t.Fatalf("reenable %d %v", st, b)
	}
	if st, _, _ := h.doKey("GET", "/api/v1/businesses/"+bizID, secret, nil); st != 401 {
		t.Fatalf("stopped key came back after re-enable: %d", st)
	}
}

var twoFASecrets sync.Map

func must2FASecret(t *testing.T, h *dynHarness, email string) string {
	t.Helper()
	v, ok := twoFASecrets.Load(email)
	if !ok {
		t.Fatalf("no secret for %s", email)
	}
	return v.(string)
}

func TestLastAdminCannotDisableAndSoleMemberCan(t *testing.T) {
	h := newDynamoHarness(t)
	h.signupAndVerify("Solo Admin", "solo@example.com", "0821110008", "Password123!")
	soloSec, _ := h.enable2FA()
	mkBusiness(t, h, "Solo Business")
	// Only member: allowed.
	if st, b, _ := h.do("GET", "/api/v1/auth/account/disable", nil); st != 200 || b["canDisable"] != true {
		t.Fatalf("sole member status %d %v", st, b)
	}
	if st, b, _ := h.do("POST", "/api/v1/auth/account/disable", map[string]any{"confirm": true, "code": totpNow(t, soloSec)}); st != 200 {
		t.Fatalf("sole member disable %d %v", st, b)
	}

	h2 := newDynamoHarness(t)
	h2.signupAndVerify("Boss Admin", "boss@example.com", "0821110009", "Password123!")
	bossSec, _ := h2.enable2FA()
	biz2 := mkBusiness(t, h2, "Team Business")
	clerk, clerkUID := inviteAndJoin(t, h2, biz2, "Team Clerk", "teamclerk@example.com", "0821110010", "Clerk")
	_ = clerkUID
	st, b, _ := h2.do("GET", "/api/v1/auth/account/disable", nil)
	if st != 200 || b["canDisable"] != false {
		t.Fatalf("last admin status %d %v", st, b)
	}
	st, b, raw := h2.do("POST", "/api/v1/auth/account/disable", map[string]any{"confirm": true, "code": totpNow(t, bossSec)})
	if st != 409 || b["code"] != "last_admin" || !strings.Contains(raw, "Make someone else an Admin") || !strings.Contains(raw, "Team Business") {
		t.Fatalf("last admin disable %d %s", st, raw)
	}
	if st, _, _ := h2.do("GET", "/api/v1/auth/me", nil); st != 200 {
		t.Fatal("refused disable must leave the account on")
	}
	// A Clerk can always disable their own account.
	if st, b, _ := clerk.do("POST", "/api/v1/auth/account/disable", map[string]any{"confirm": true, "currentPassword": "Password123!"}); st != 200 {
		t.Fatalf("clerk disable %d %v", st, b)
	}
}

func TestTwoAdminsDisablingAtOnceKeepsOneAdmin(t *testing.T) {
	for round := 0; round < 15; round++ {
		h := newDynamoHarness(t)
		h.signupAndVerify("Admin A", "admina@example.com", "0821110011", "Password123!")
		secA, _ := h.enable2FA()
		secretCache.Store("admina@example.com", secA)
		bizID := mkBusiness(t, h, "Race Business")
		second, secondUID := inviteAndJoin(t, h, bizID, "Admin B", "adminb@example.com", "0821110012", "Clerk")
		secB, _ := second.enable2FA()
		secretCache.Store("adminb@example.com", secB)
		if st, b, _ := h.do("PATCH", "/api/v1/businesses/"+bizID+"/members/"+secondUID, map[string]string{"role": "Admin"}); st != 200 {
			t.Fatalf("promote %d %v", st, b)
		}
		inviteAndJoin(t, h, bizID, "Member C", "memberc@example.com", "0821110013", "Clerk")

		var wg sync.WaitGroup
		results := make([]int, 2)
		codes := make([]any, 2)
		wg.Add(2)
		go func() {
			defer wg.Done()
			st, b, _ := h.do("POST", "/api/v1/auth/account/disable", map[string]any{"confirm": true, "code": totpNow(t, secretOf(t, h, "admina@example.com"))})
			results[0], codes[0] = st, b["code"]
		}()
		go func() {
			defer wg.Done()
			st, b, _ := second.do("POST", "/api/v1/auth/account/disable", map[string]any{"confirm": true, "code": totpNow(t, secretOf(t, second, "adminb@example.com"))})
			results[1], codes[1] = st, b["code"]
		}()
		wg.Wait()
		okCount := 0
		for _, r := range results {
			if r == 200 {
				okCount++
			}
		}
		if okCount != 1 {
			t.Fatalf("round %d: expected exactly one disable to succeed, got %v %v", round, results, codes)
		}
	}
}

var secretCache sync.Map

func secretOf(t *testing.T, h *dynHarness, email string) string {
	u, err := h.store.GetUserByEmail(t.Context(), email)
	if err != nil {
		t.Fatal(err)
	}
	_ = u
	v, ok := secretCache.Load(email)
	if !ok {
		t.Fatalf("missing secret %s", email)
	}
	return v.(string)
}

func TestDisableKeepsDocumentsAndSigningLinksWorking(t *testing.T) {
	h := newDynamoHarness(t)
	h.signupAndVerify("Doc Owner", "docs@example.com", "0821110014", "Password123!")
	docSec, _ := h.enable2FA()
	bizID := mkBusiness(t, h, "Docs Business")
	st, b, _ := h.do("POST", "/api/v1/businesses/"+bizID+"/templates", map[string]any{
		"name": "Letter", "kind": "html", "headerHtml": "<p>H</p>", "bodyHtml": "<p>B</p>", "footerHtml": "F",
		"fields": []map[string]any{{"id": "sig", "type": "signature", "party": "client", "label": "Signature"}},
	})
	if st != 200 {
		t.Fatalf("template %d %v", st, b)
	}
	tmplID := b["template"].(map[string]any)["id"].(string)
	st, b, _ = h.do("POST", "/api/v1/businesses/"+bizID+"/packages", map[string]any{"name": "Letter 1", "templateIds": []string{tmplID}, "clientName": "Client"})
	if st != 200 {
		t.Fatalf("draft %d %v", st, b)
	}
	pkgID := b["package"].(map[string]any)["id"].(string)
	st, b, _ = h.do("POST", "/api/v1/businesses/"+bizID+"/packages/"+pkgID+"/send", map[string]any{})
	if st != 200 {
		t.Fatalf("send %d %v", st, b)
	}
	code := b["package"].(map[string]any)["shortCode"].(string)
	_, _, auditBefore := h.do("GET", "/api/v1/businesses/"+bizID+"/packages/"+pkgID+"/audit", nil)

	if st, _, _ := h.do("POST", "/api/v1/auth/account/disable", map[string]any{"confirm": true, "code": totpNow(t, docSec)}); st != 200 {
		t.Fatal("disable")
	}
	client := h.newClient()
	if st, _, _ := client.do("GET", "/api/v1/sign/"+code, nil); st != 200 {
		t.Fatalf("signing link broken after sender disabled: %d", st)
	}
	if st, b, _ := client.do("POST", "/api/v1/sign/"+code+"/consent", map[string]any{}); st != 200 {
		t.Fatalf("consent %d %v", st, b)
	}

	c := h.newClient()
	c.do("POST", "/api/v1/auth/login", map[string]string{"email": "docs@example.com", "password": "Password123!"})
	tok := lastReenableToken(t, h, "docs@example.com")
	if st, _, _ := c.do("POST", "/api/v1/auth/account/re-enable", map[string]string{"token": tok, "code": totpNow(t, docSec)}); st != 200 {
		t.Fatal("reenable")
	}
	st, b, _ = c.do("GET", "/api/v1/businesses/"+bizID+"/packages/"+pkgID, nil)
	if st != 200 {
		t.Fatalf("package missing after re-enable %d %v", st, b)
	}
	_, _, auditAfter := c.do("GET", "/api/v1/businesses/"+bizID+"/packages/"+pkgID+"/audit", nil)
	if !strings.Contains(auditAfter, "created") && auditBefore == "" {
		t.Fatalf("audit missing")
	}
	if len(auditAfter) < len(auditBefore) {
		t.Fatalf("audit trail shrank")
	}
}
