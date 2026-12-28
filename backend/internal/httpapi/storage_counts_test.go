package httpapi

import (
	"strings"
	"encoding/json"
	"net/http"
	"fmt"
	"testing"

	"github.com/thoughtful-za/signing/internal/store"
)

func fakeClient(t *testing.T, st store.Store) *store.FakeDynamoClient {
	t.Helper()
	d, ok := st.(*store.Dynamo)
	if !ok {
		t.Fatalf("not dynamo")
	}
	c, ok := d.UnwrapClient().(*store.FakeDynamoClient)
	if !ok {
		t.Fatalf("not fake client %T", d.UnwrapClient())
	}
	return c
}

// TestStorageCountsPerRequest prints DynamoDB reads and writes for the main paths.
func TestStorageCountsPerRequest(t *testing.T) {
	st := store.NewFakeDynamo()
	fc := fakeClient(t, st)
	h := newHarnessWithStore(t, st)
	bizID, _ := h.readyAdmin()
	admin, err := st.GetUserByEmail(t.Context(), "thandi@example.co.za")
	if err != nil {
		t.Fatal(err)
	}
	if s, b, _ := h.do("POST", "/api/v1/businesses/"+bizID+"/members/"+admin.ID+"/specimen/enable", map[string]any{}); s != 200 {
		t.Fatalf("enable specimen %d %v", s, b)
	}
	if s, b, _ := h.do("POST", "/api/v1/businesses/"+bizID+"/specimen", map[string]any{
		"method": "draw", "part": "signature", "signaturePng": markPNG(t, 120, 40, 1),
	}); s != 200 {
		t.Fatalf("specimen sig %d %v", s, b)
	}
	if s, b, _ := h.do("POST", "/api/v1/businesses/"+bizID+"/specimen", map[string]any{
		"method": "draw", "part": "initials", "initialsPng": markPNG(t, 50, 36, 2),
	}); s != 200 {
		t.Fatalf("specimen ini %d %v", s, b)
	}
	s, b, _ := h.do("POST", "/api/v1/businesses/"+bizID+"/templates", map[string]any{
		"name": "Count Agreement", "kind": "html",
		"bodyHtml":                 "<p>Client {{signer_name}} {{client_sig}} {{client_ini}}</p>",
		"requireInitialsEveryPage": true,
		"signingTitles":            []string{"Administrator"},
		"fields": []map[string]any{
			{"id": "signer_name", "type": "fullname", "party": "client", "label": "Full name", "required": true},
			{"id": "client_sig", "type": "signature", "party": "client", "label": "Client signature"},
			{"id": "client_ini", "type": "initials", "party": "client", "label": "Client initials"},
			{"id": "company_sig", "type": "signature", "party": "company", "label": "Business signature"},
		},
	})
	if s != 200 {
		t.Fatalf("template %d %v", s, b)
	}
	tmplID := b["template"].(map[string]any)["id"].(string)
	s, b, _ = h.do("POST", "/api/v1/businesses/"+bizID+"/packages", map[string]any{
		"name": "Count Pkg", "templateIds": []string{tmplID}, "clientName": "Lerato Nkosi",
	})
	if s != 200 {
		t.Fatalf("draft %d %v", s, b)
	}
	pkgID := b["package"].(map[string]any)["id"].(string)
	s, b, _ = h.do("POST", "/api/v1/businesses/"+bizID+"/packages/"+pkgID+"/send", map[string]any{})
	if s != 200 {
		t.Fatalf("send %d %v", s, b)
	}
	code := b["package"].(map[string]any)["shortCode"].(string)
	s, b, _ = h.do("POST", "/api/v1/businesses/"+bizID+"/apikeys", map[string]any{
		"name": "count key", "role": "Admin", "title": "Administrator",
	})
	if s != 200 {
		t.Fatalf("key %d %v", s, b)
	}
	secret := b["secret"].(string)

	measure := func(name string, want int, call func() int) {
		fc.ResetCounts()
		got := call()
		reads, writes := fc.Counts()
		for _, tr := range fc.Trace {
			fmt.Println("   ", tr)
		}
		fc.Trace = nil
		fmt.Printf("COUNT %-16s status=%d reads=%d writes=%d gets=%d consistent=%d queries=%d puts=%d deletes=%d\n",
			name, got, reads, writes, fc.GetCalls, fc.ConsistentGets, fc.QueryCalls, fc.PutCalls, fc.DeleteCalls)
		if got != want {
			t.Errorf("%s: status %d, want %d", name, got, want)
		}
	}

	// Warm activity writes so later counts are the request itself.
	h.doKey("GET", "/api/v1/businesses/"+bizID+"/packages/"+pkgID, secret, nil)
	h.do("GET", "/api/v1/businesses/"+bizID+"/packages/"+pkgID, nil)

	measure("key package read", 200, func() int {
		st, _ := h.doKey("GET", "/api/v1/businesses/"+bizID+"/packages/"+pkgID, secret, nil)
		return st
	})
	measure("key package list", 200, func() int {
		st, _ := h.doKey("GET", "/api/v1/businesses/"+bizID+"/packages", secret, nil)
		return st
	})
	measure("client open", 200, func() int {
		return publicDo(t, h, "GET", "/api/v1/sign/"+code, nil)
	})
	if s, b, _ := h.do("POST", "/api/v1/sign/"+code+"/consent", map[string]any{}); s != 200 {
		t.Fatalf("consent %d %v", s, b)
	}
	measure("field save", 200, func() int {
		return publicDo(t, h, "POST", "/api/v1/sign/"+code+"/fields", map[string]any{"fieldId": "signer_name", "value": "Lerato Nkosi"})
	})
	for _, m := range []map[string]any{
		{"fieldId": "client_sig", "kind": "signature", "method": "draw", "imagePng": markPNG(t, 120, 40, 3)},
		{"fieldId": "client_ini", "kind": "initials", "method": "draw", "imagePng": markPNG(t, 50, 36, 4)},
		{"fieldId": "page-initials", "kind": "initials", "method": "draw", "imagePng": markPNG(t, 50, 36, 5)},
	} {
		if s, b, _ := h.do("POST", "/api/v1/sign/"+code+"/marks", m); s != 200 {
			t.Fatalf("mark %v: %d %v", m["fieldId"], s, b)
		}
	}
	measure("submit", 200, func() int {
		return publicDo(t, h, "POST", "/api/v1/sign/"+code+"/complete", map[string]any{})
	})
	measure("countersign", 200, func() int {
		st, _, _ := h.do("POST", "/api/v1/businesses/"+bizID+"/packages/"+pkgID+"/countersign", map[string]any{})
		return st
	})
}

func publicDo(t *testing.T, h *harness, method, path string, body any) int {
	t.Helper()
	var rd *strings.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rd = strings.NewReader(string(b))
	} else {
		rd = strings.NewReader("")
	}
	req, err := http.NewRequest(method, h.srv.URL+path, rd)
	if err != nil {
		t.Fatal(err)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	return res.StatusCode
}
