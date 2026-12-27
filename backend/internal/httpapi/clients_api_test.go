package httpapi

import (
	"encoding/json"
	"net/http"
	"testing"

	"github.com/thoughtful-za/signing/internal/store"
)

func TestClientsHTTPEndpointsAndPackagePicker(t *testing.T) {
	h := newHarness(t)
	bizID, _ := h.readyAdmin()

	// Create a template
	code, tmplM, rawT := h.do("POST", "/api/v1/businesses/"+bizID+"/templates", map[string]any{
		"name":     "Service Agreement",
		"bodyHtml": "<p>Hello {{clientNote}}</p>",
		"fields":   []map[string]any{{"id": "clientNote", "type": "short", "label": "Client Note", "party": "client"}},
	})
	if code != http.StatusOK {
		t.Fatalf("create template: %d %s", code, string(rawT))
	}
	tmplID := tmplM["template"].(map[string]any)["id"].(string)

	// Manual create without name -> 400
	code, _, _ = h.do("POST", "/api/v1/businesses/"+bizID+"/clients", map[string]any{
		"email": "noname@example.test",
	})
	if code != http.StatusBadRequest {
		t.Fatalf("expected 400 for nameless manual client, got %d", code)
	}

	// Create client with name + sensitive ID number
	code, _, rawC := h.do("POST", "/api/v1/businesses/"+bizID+"/clients", map[string]any{
		"kind":        "person",
		"displayName": "Kagiso Molefe",
		"email":       "kagiso@example.test",
		"phone":       "082 444 5555",
		"fields":      []map[string]any{{"label": "ID Number", "value": "8805125009081"}},
	})
	if code != http.StatusOK {
		t.Fatalf("create client: %d %s", code, string(rawC))
	}
	var cliResp struct {
		Client store.Client `json:"client"`
	}
	_ = json.Unmarshal(rawC, &cliResp)
	if cliResp.Client.ID == "" || len(cliResp.Client.Fields) != 1 || !cliResp.Client.Fields[0].Masked {
		t.Fatalf("expected masked ID number on create: %+v", cliResp.Client)
	}

	// Draft package passing clientId -> auto-fills clientName, clientEmail, clientPhone
	code, _, rawP := h.do("POST", "/api/v1/businesses/"+bizID+"/packages", map[string]any{
		"name":        "Kagiso Service Agreement",
		"templateIds": []string{tmplID},
		"clientId":    cliResp.Client.ID,
	})
	if code != http.StatusOK {
		t.Fatalf("draft package with clientId: %d %s", code, string(rawP))
	}
	var pkgResp struct {
		Package store.Package `json:"package"`
	}
	_ = json.Unmarshal(rawP, &pkgResp)
	if pkgResp.Package.ClientName != "Kagiso Molefe" || pkgResp.Package.ClientEmail != "kagiso@example.test" {
		t.Fatalf("clientId did not auto-fill client details: %+v", pkgResp.Package)
	}

	// Reveal sensitive field over HTTP
	code, revM, rawR := h.do("POST", "/api/v1/businesses/"+bizID+"/clients/"+cliResp.Client.ID+"/reveal", map[string]any{
		"fieldId": cliResp.Client.Fields[0].ID,
	})
	if code != http.StatusOK || revM["value"] != "8805125009081" {
		t.Fatalf("reveal failed: %d %s", code, string(rawR))
	}

	// Export over HTTP
	code, _, rawE := h.do("GET", "/api/v1/businesses/"+bizID+"/clients/"+cliResp.Client.ID+"/export", nil)
	if code != http.StatusOK {
		t.Fatalf("export failed: %d %s", code, string(rawE))
	}

	// Remove over HTTP -> subsequent GET is 404
	code, _, rawD := h.do("DELETE", "/api/v1/businesses/"+bizID+"/clients/"+cliResp.Client.ID, nil)
	if code != http.StatusOK {
		t.Fatalf("delete failed: %d %s", code, string(rawD))
	}
	code, _, _ = h.do("GET", "/api/v1/businesses/"+bizID+"/clients/"+cliResp.Client.ID, nil)
	if code != http.StatusNotFound {
		t.Fatalf("expected 404 after removal, got %d", code)
	}
}


func TestClientsHTTPPermissionsAndAPIKeys(t *testing.T) {
	h := newHarness(t)
	bizID, _ := h.readyAdmin()

	// Create a template so Clerk can pick another user's client for a new package
	code, tmplM, rawT := h.do("POST", "/api/v1/businesses/"+bizID+"/templates", map[string]any{
		"name":          "Standard Mandate",
		"bodyHtml":      "<p>Mandate {{note}}</p>",
		"viewableByTitles": []string{"Sales"},
		"fields":   []map[string]any{{"id": "note", "type": "short", "label": "Note", "party": "client"}},
	})
	if code != http.StatusOK {
		t.Fatalf("create template: %d %s", code, string(rawT))
	}
	tmplID := tmplM["template"].(map[string]any)["id"].(string)

	// Admin creates a client
	code, _, rawC := h.do("POST", "/api/v1/businesses/"+bizID+"/clients", map[string]any{
		"displayName": "Admin Owned Client",
		"email":       "owned@example.test",
		"phone":       "082 333 4444",
	})
	if code != http.StatusOK {
		t.Fatalf("admin create client: %d %s", code, string(rawC))
	}
	var adminCli struct {
		Client store.Client `json:"client"`
	}
	_ = json.Unmarshal(rawC, &adminCli)

	// Issue API keys for Filer and Manager roles
	makeKey := func(role, label string) string {
		code, m, raw := h.do("POST", "/api/v1/businesses/"+bizID+"/apikeys", map[string]any{
			"name": label,
			"role": role,
		})
		if code != http.StatusOK {
			t.Fatalf("create %s api key: %d %s", role, code, string(raw))
		}
		return m["secret"].(string)
	}
	filerKey := makeKey(store.RoleFiler, "Filer key")
	mgrKey := makeKey(store.RoleManager, "Manager key")

	// Filer API key: can search/view, cannot create/edit/hide/merge
	if c, _ := h.doKey("GET", "/api/v1/businesses/"+bizID+"/clients?q=Admin", filerKey, nil); c != http.StatusOK {
		t.Fatalf("filer key list expected 200, got %d", c)
	}
	if c, _ := h.doKey("POST", "/api/v1/businesses/"+bizID+"/clients", filerKey, map[string]any{"displayName": "No"}); c != http.StatusForbidden {
		t.Fatalf("filer key create expected 403, got %d", c)
	}
	if c, _ := h.doKey("PATCH", "/api/v1/businesses/"+bizID+"/clients/"+adminCli.Client.ID, filerKey, map[string]any{"displayName": "No"}); c != http.StatusForbidden {
		t.Fatalf("filer key edit expected 403, got %d", c)
	}
	if c, _ := h.doKey("POST", "/api/v1/businesses/"+bizID+"/clients/"+adminCli.Client.ID+"/hide", filerKey, nil); c != http.StatusForbidden {
		t.Fatalf("filer key hide expected 403, got %d", c)
	}

	// Manager API key: can hide (soft-delete), cannot undelete
	if c, m := h.doKey("POST", "/api/v1/businesses/"+bizID+"/clients/"+adminCli.Client.ID+"/hide", mgrKey, nil); c != http.StatusOK {
		t.Fatalf("manager key hide expected 200, got %d %v", c, m)
	}
	if c, _ := h.doKey("POST", "/api/v1/businesses/"+bizID+"/clients/"+adminCli.Client.ID+"/undelete", mgrKey, nil); c != http.StatusForbidden {
		t.Fatalf("manager key undelete expected 403, got %d", c)
	}

	// Admin session: can list hidden and undelete
	if c, _, raw := h.do("GET", "/api/v1/businesses/"+bizID+"/clients?status=hidden", nil); c != http.StatusOK {
		t.Fatalf("admin list hidden expected 200, got %d %s", c, string(raw))
	}
	if c, _, raw := h.do("POST", "/api/v1/businesses/"+bizID+"/clients/"+adminCli.Client.ID+"/undelete", nil); c != http.StatusOK {
		t.Fatalf("admin undelete expected 200, got %d %s", c, string(raw))
	}

	// Invite a separate Clerk user to verify Clerk ownership vs search/package-pick
	clerkEmail := "clerk.clients@example.test"
	code, invM, rawInv := h.do("POST", "/api/v1/businesses/"+bizID+"/invites", map[string]any{
		"email": clerkEmail,
		"role":  store.RoleClerk,
		"title": "Sales",
	})
	if code != http.StatusOK {
		t.Fatalf("invite clerk: %d %s", code, string(rawInv))
	}
	invToken := invM["token"].(string)
	savedCookie := h.cookie
	savedCSRF := h.csrf
	h.cookie = nil
	h.csrf = ""
	h.refreshCSRF()
	h.signup("Cleo Clerk", clerkEmail, "0820001122")
	h.verifyBoth(clerkEmail, "+27820001122")
	if c, _, raw := h.do("POST", "/api/v1/invites/"+invToken+"/accept", nil); c != http.StatusOK {
		t.Fatalf("accept clerk invite: %d %s", c, string(raw))
	}

	// Clerk can search/view Admin's client and pick it for a new package
	if c, _, raw := h.do("GET", "/api/v1/businesses/"+bizID+"/clients/"+adminCli.Client.ID, nil); c != http.StatusOK {
		t.Fatalf("clerk view admin client expected 200, got %d %s", c, string(raw))
	}
	if c, _, raw := h.do("POST", "/api/v1/businesses/"+bizID+"/packages", map[string]any{
		"name":        "Clerk Package For Admin Client",
		"templateIds": []string{tmplID},
		"clientId":    adminCli.Client.ID,
	}); c != http.StatusOK {
		t.Fatalf("clerk draft package with admin client expected 200, got %d %s", c, string(raw))
	}
	// Clerk cannot edit or hide Admin's client
	if c, _, _ := h.do("PATCH", "/api/v1/businesses/"+bizID+"/clients/"+adminCli.Client.ID, map[string]any{"displayName": "Nope"}); c != http.StatusForbidden {
		t.Fatalf("clerk edit admin client expected 403, got %d", c)
	}
	if c, _, _ := h.do("POST", "/api/v1/businesses/"+bizID+"/clients/"+adminCli.Client.ID+"/hide", nil); c != http.StatusForbidden {
		t.Fatalf("clerk hide admin client expected 403, got %d", c)
	}
	// Clerk creates own client, edits it, hides it, cannot undelete it
	c, _, rawCC := h.do("POST", "/api/v1/businesses/"+bizID+"/clients", map[string]any{"displayName": "Clerk Own"})
	if c != http.StatusOK {
		t.Fatalf("clerk create own client expected 200, got %d %s", c, string(rawCC))
	}
	var clerkCli struct {
		Client store.Client `json:"client"`
	}
	_ = json.Unmarshal(rawCC, &clerkCli)
	if c, _, raw := h.do("PATCH", "/api/v1/businesses/"+bizID+"/clients/"+clerkCli.Client.ID, map[string]any{"displayName": "Clerk Own Edited"}); c != http.StatusOK {
		t.Fatalf("clerk edit own expected 200, got %d %s", c, string(raw))
	}
	if c, _, raw := h.do("POST", "/api/v1/businesses/"+bizID+"/clients/"+clerkCli.Client.ID+"/hide", nil); c != http.StatusOK {
		t.Fatalf("clerk hide own expected 200, got %d %s", c, string(raw))
	}
	if c, _, _ := h.do("POST", "/api/v1/businesses/"+bizID+"/clients/"+clerkCli.Client.ID+"/undelete", nil); c != http.StatusForbidden {
		t.Fatalf("clerk undelete expected 403, got %d", c)
	}
	// Weekly tidy report endpoint works for Clerk
	if c, _, raw := h.do("GET", "/api/v1/businesses/"+bizID+"/clients/tidy-report", nil); c != http.StatusOK {
		t.Fatalf("clerk tidy-report expected 200, got %d %s", c, string(raw))
	}
	h.cookie = savedCookie
	h.csrf = savedCSRF
}
