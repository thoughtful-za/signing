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
