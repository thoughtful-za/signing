package httpapi

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/thoughtful-za/signing/internal/config"
	"github.com/thoughtful-za/signing/internal/notify"
	"github.com/thoughtful-za/signing/internal/signing"
	"github.com/thoughtful-za/signing/internal/store"
)

func TestPublicDocHandlesRedirectsCopyAndAsk(t *testing.T) {
	cfg := config.Config{LocalMode: true, PublicOrigin: "https://signing.co.za", SessionSecret: "0123456789abcdef0123456789abcdef"}
	st := store.NewMemory()
	signer, err := signing.NewLocalSigner()
	if err != nil {
		t.Fatalf("signer: %v", err)
	}
	srv := New(cfg, st, notify.NewMemory(), signer)
	handler := srv.Handler()

	// 1. Seed Thought (Pty) Ltd library in LocalMode via /v1/internal/library/seed
	seedPayload := map[string]any{
		"ownerEmail":     "library@signing.co.za",
		"ownerName":      "Thought Library",
		"businessName":   "Thought (Pty) Ltd",
		"businessHandle": "thought",
		"website":        "https://thoughtful.co.za",
		"templates": []map[string]any{
			{
				"name":       "Mutual Non-Disclosure Agreement",
				"handle":     "mutual-nda",
				"category":   "confidentiality",
				"summary":    "Two-way confidentiality agreement for South African businesses.",
				"sourceKind": "open_license",
				"sourceName": "Common Paper",
				"sourceUrl":  "https://commonpaper.com/standards/mutual-nda/",
				"license":    "CC BY 4.0",
				"bodyHtml":   "<section data-library-notice=\"1\"><p>Sample document. Not checked or approved by a lawyer. Check it fits your situation before use.</p></section><h1>Mutual NDA</h1><p>Signed by [[sig]] and [[co_sig]].</p>",
				"footerHtml": "Page X of Y",
				"fields": []map[string]any{
					{"id": "sig", "type": "signature", "label": "Client signature", "party": "client"},
					{"id": "co_sig", "type": "signature", "label": "Business signature", "party": "company"},
				},
			},
		},
	}
	rawSeed, _ := json.Marshal(seedPayload)
	req := httptest.NewRequest("POST", "/v1/internal/library/seed", bytes.NewReader(rawSeed))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != 200 {
		t.Fatalf("seed failed: %d %s", rec.Code, rec.Body.String())
	}
	var seedRes struct {
		BusinessID string `json:"businessId"`
		Handle     string `json:"handle"`
		Templates  []struct {
			ID       string `json:"id"`
			Handle   string `json:"handle"`
			PublicID string `json:"publicId"`
		} `json:"templates"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &seedRes); err != nil {
		t.Fatalf("decode seed: %v", err)
	}
	if seedRes.Handle != "thought" || len(seedRes.Templates) != 1 || seedRes.Templates[0].PublicID == "" {
		t.Fatalf("unexpected seed result: %+v", seedRes)
	}
	pubID := seedRes.Templates[0].PublicID

	// 2. Public profile /v1/public/doc/thought lists the template
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest("GET", "/v1/public/doc/thought", nil))
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), "mutual-nda") {
		t.Fatalf("public profile failed: %d %s", rec.Code, rec.Body.String())
	}

	// 3. Private link /v1/public/doc/<publicId> 301-redirects when both handles exist
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest("GET", "/v1/public/doc/"+pubID, nil))
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"/doc/thought/mutual-nda"`) {
		t.Fatalf("expected private link redirect to permalink, got %d %s", rec.Code, rec.Body.String())
	}

	// 4. Permalink /v1/public/doc/thought/mutual-nda serves the read-only template
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest("GET", "/v1/public/doc/thought/mutual-nda", nil))
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), "Mutual Non-Disclosure Agreement") {
		t.Fatalf("permalink failed: %d %s", rec.Code, rec.Body.String())
	}

	// 5. /v1/public/lib.md returns Markdown with /lib/ and /doc/thought/ links
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest("GET", "/v1/public/lib.md", nil))
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), "/lib/confidentiality/mutual-nda") {
		t.Fatalf("lib.md failed: %d %s", rec.Code, rec.Body.String())
	}

	// 6. Test business handle rename + 301 redirect and clearing handle restores private link
	biz, _ := srv.Store.GetBusiness(req.Context(), seedRes.BusinessID)
	owner, _ := srv.Store.GetUserByEmail(req.Context(), "library@signing.co.za")
	ownerMem, _ := srv.Store.GetMember(req.Context(), biz.ID, owner.ID)
	biz2, err := srv.Business.SetHandle(req.Context(), ownerMem, biz, "thought-sa")
	if err != nil {
		t.Fatalf("rename handle failed: %v", err)
	}
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest("GET", "/v1/public/doc/thought/mutual-nda", nil))
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"/doc/thought-sa/mutual-nda"`) {
		t.Fatalf("expected old handle redirect, got %d %s", rec.Code, rec.Body.String())
	}
	// Reclaim "thought" back
	if _, err := srv.Business.SetHandle(req.Context(), ownerMem, biz2, "thought"); err != nil {
		t.Fatalf("reclaim handle failed: %v", err)
	}

	// 7. Helper AI box on /lib: suggests existing NDA, and records unknown template request
	askBody := bytes.NewBufferString(`{"question":"I need a mutual NDA","page":"/lib"}`)
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest("POST", "/v1/public/lib/ask", askBody))
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), "mutual-nda") {
		t.Fatalf("lib ask suggest failed: %d %s", rec.Code, rec.Body.String())
	}

	askReqBody := bytes.NewBufferString(`{"question":"I need a domestic worker contract https://example.org/dom","page":"/lib"}`)
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest("POST", "/v1/public/lib/ask", askReqBody))
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"recorded":true`) {
		t.Fatalf("lib ask record failed: %d %s", rec.Code, rec.Body.String())
	}
	if mem, ok := srv.Store.(*store.Memory); ok {
		allReqs, _ := mem.ListFeatureRequests(req.Context())
		found := false
		for _, fr := range allReqs {
			if fr.Surface == "library-template-request" && strings.Contains(fr.Answer, "https://example.org/dom") {
				found = true
			}
		}
		if !found {
			t.Fatalf("expected library-template-request recorded in feature requests, got %+v", allReqs)
		}
	}

	// 8. Unpublished draft is never reachable on /v1/public/doc/<publicId>
	draft := store.Template{
		Name:     "Secret Draft",
		Kind:     "html",
		BodyHTML: "<p>Draft [[sig]] [[co_sig]]</p>",
		Fields: []store.Field{
			{ID: "sig", Type: "signature", Label: "Sig", Party: "client"},
			{ID: "co_sig", Type: "signature", Label: "Co Sig", Party: "company"},
		},
		SaveAsDraft: true,
	}
	bizCur, _ := srv.Store.GetBusiness(req.Context(), biz.ID)
	savedDraft, err := srv.Templates.Save(req.Context(), ownerMem, bizCur, draft)
	if err != nil {
		t.Fatalf("save draft: %v", err)
	}
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest("GET", "/v1/public/doc/"+savedDraft.PublicID, nil))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("expected 404 for unpublished draft, got %d", rec.Code)
	}
}
