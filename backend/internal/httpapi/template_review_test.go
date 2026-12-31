package httpapi

import (
	"encoding/json"
	"net/http"
	"testing"

	"github.com/thoughtful-za/signing/internal/store"
)

func TestTemplateVersioningAndComments(t *testing.T) {
	stores := []struct {
		name string
		mk   func() store.Store
	}{
		{name: "memory", mk: func() store.Store { return store.NewMemory() }},
		{name: "dynamo", mk: func() store.Store { return store.NewFakeDynamo() }},
	}
	for _, tc := range stores {
		t.Run(tc.name, func(t *testing.T) {
			h := newHarnessWithStore(t, tc.mk())
			bizID, _ := h.readyAdmin()

			// Create draft template (allowComments off by default)
			code, body, raw := h.do("POST", "/api/v1/businesses/"+bizID+"/templates", map[string]any{
				"name":        "Service Agreement",
				"kind":        "html",
				"bodyHtml":    "<p>The Client agrees to pay within 30 days of invoice.</p><p>Signature: {{sig1}}</p>",
				"fields":      []map[string]any{{"id": "sig1", "type": "signature", "label": "Client Signature", "party": "client", "required": true}, {"id": "sig2", "type": "signature", "label": "Business Signature", "party": "company", "required": true}},
				"saveAsDraft": true,
			})
			if code != 200 {
				t.Fatalf("create template: %d %s", code, string(raw))
			}
			var tplResp struct {
				Template store.Template `json:"template"`
			}
			_ = json.Unmarshal(raw, &tplResp)
			tpl := tplResp.Template
			if tpl.AllowComments {
				t.Fatalf("expected allowComments default false")
			}
			if tpl.CurrentVersion != 1 || tpl.CurrentVersionLabel != "v1.0" {
				t.Fatalf("expected initial v1.0, got %d %q", tpl.CurrentVersion, tpl.CurrentVersionLabel)
			}

			// Create preview link
			code, body, raw = h.do("POST", "/api/v1/businesses/"+bizID+"/templates/"+tpl.ID+"/preview-link", map[string]any{})
			if code != 200 {
				t.Fatalf("create preview link: %d %s", code, string(raw))
			}
			token := linkOf(t, body)["token"].(string)

			// Save admin cookies, then sign up a second user who is NOT a member of bizID
			adminCookie := append([]*http.Cookie(nil), h.cookie...)
			adminCSRF := h.csrf
			h.cookie = nil
			h.refreshCSRF()

			// Signed-out visitor gets 401 "Sign in to comment"
			code, _, raw = h.do("POST", "/api/v1/template-previews/"+token+"/comments", map[string]any{
				"kind": "comment", "body": "Anon", "anchor": map[string]any{"type": "document"},
			})
			if code != 401 {
				t.Fatalf("expected 401 for signed-out visitor, got %d %s", code, string(raw))
			}

			h.signup("Adv. Sarah Pillay", "lawyer@outside.test", "0825559999")
			h.verifyBoth("lawyer@outside.test", "+27825559999")
			outsiderCookie := append([]*http.Cookie(nil), h.cookie...)
			outsiderCSRF := h.csrf

			// With allowComments off, outsider gets 403
			code, _, raw = h.do("POST", "/api/v1/template-previews/"+token+"/comments", map[string]any{
				"kind": "comment", "body": "Should fail while off", "anchor": map[string]any{"type": "document"},
			})
			if code != 403 {
				t.Fatalf("expected 403 when allowComments is false, got %d %s", code, string(raw))
			}

			// Switch back to admin and turn allowComments ON
			h.cookie = adminCookie
			h.csrf = adminCSRF
			tpl.AllowComments = true
			code, _, raw = h.do("PUT", "/api/v1/businesses/"+bizID+"/templates/"+tpl.ID, tpl)
			if code != 200 {
				t.Fatalf("enable allowComments: %d %s", code, string(raw))
			}

			// Switch to outsider: post a suggestion anchored to selected words via /p/{token}
			h.cookie = outsiderCookie
			h.csrf = outsiderCSRF
			code, _, raw = h.do("POST", "/api/v1/template-previews/"+token+"/comments", map[string]any{
				"kind":           "suggestion",
				"body":           "Tighten payment terms",
				"suggestionText": "within 14 days of invoice",
				"anchor": map[string]any{
					"type":  "selection",
					"part":  "bodyHtml",
					"quote": "within 30 days of invoice",
				},
			})
			if code != 201 {
				t.Fatalf("outsider suggestion via preview link: %d %s", code, string(raw))
			}
			var cmtResp struct {
				Comment store.TemplateComment `json:"comment"`
			}
			_ = json.Unmarshal(raw, &cmtResp)
			cid := cmtResp.Comment.ID
			if cmtResp.Comment.AuthorName != "Adv. Sarah Pillay" || cmtResp.Comment.VersionLabel != "v1.0" {
				t.Fatalf("unexpected comment metadata: %+v", cmtResp.Comment)
			}

			// Outsider can also comment via permalink /doc/{publicId}
			code, _, raw = h.do("POST", "/api/v1/public/doc/"+tpl.PublicID+"/comments", map[string]any{
				"kind":   "comment",
				"body":   "Overall clause order looks solid.",
				"anchor": map[string]any{"type": "document"},
			})
			if code != 201 {
				t.Fatalf("outsider comment via permalink: %d %s", code, string(raw))
			}

			// Outsider replies to their own suggestion
			code, _, raw = h.do("POST", "/api/v1/template-previews/"+token+"/comments/"+cid+"/replies", map[string]any{
				"body": "14 days is standard for SA SMEs.",
			})
			if code != 200 {
				t.Fatalf("reply via preview link: %d %s", code, string(raw))
			}

			// Switch back to admin: reword and apply suggestion
			h.cookie = adminCookie
			h.csrf = adminCSRF
			code, _, raw = h.do("POST", "/api/v1/businesses/"+bizID+"/templates/"+tpl.ID+"/comments/"+cid+"/decision", map[string]any{
				"decision":    "reword",
				"appliedText": "within 15 business days of invoice",
				"note":        "Compromise wording",
			})
			if code != 200 {
				t.Fatalf("reword suggestion: %d %s", code, string(raw))
			}

			// Save as new minor version (v1.1) with updated text -> original anchor becomes outdated
			tpl.BodyHTML = "<p>The Client agrees to pay within 15 business days of invoice.</p><p>Signature: {{sig1}}</p>"
			code, _, raw = h.do("POST", "/api/v1/businesses/"+bizID+"/templates/"+tpl.ID+"/versions", map[string]any{
				"changeKind": "minor",
				"label":      "v1.1",
				"note":       "Updated payment terms after legal review",
				"template":   tpl,
			})
			if code != 200 {
				t.Fatalf("save v1.1: %d %s", code, string(raw))
			}

			// Duplicate label must fail with 400
			code, _, raw = h.do("POST", "/api/v1/businesses/"+bizID+"/templates/"+tpl.ID+"/versions", map[string]any{
				"changeKind": "minor",
				"label":      "v1.1",
			})
			if code != 400 {
				t.Fatalf("expected 400 for duplicate label, got %d %s", code, string(raw))
			}

			// Custom label works (serial 3)
			code, _, raw = h.do("POST", "/api/v1/businesses/"+bizID+"/templates/"+tpl.ID+"/versions", map[string]any{
				"changeKind": "major",
				"label":      "Lawyer reviewed",
				"note":       "Final legal sign-off",
			})
			if code != 200 {
				t.Fatalf("save custom label version: %d %s", code, string(raw))
			}

			// Check outdated flag on original comment
			code, _, raw = h.do("GET", "/api/v1/businesses/"+bizID+"/templates/"+tpl.ID+"/comments", nil)
			var listCmt struct {
				Comments []store.TemplateComment `json:"comments"`
			}
			_ = json.Unmarshal(raw, &listCmt)
			foundOutdated := false
			for _, c := range listCmt.Comments {
				if c.ID == cid {
					foundOutdated = c.Outdated
				}
			}
			if !foundOutdated {
				t.Fatalf("expected anchor to be marked outdated after text changed")
			}

			// Restore v1.0 as a new version (serial 4)
			code, _, raw = h.do("POST", "/api/v1/businesses/"+bizID+"/templates/"+tpl.ID+"/versions/1/restore", map[string]any{})
			if code != 200 {
				t.Fatalf("restore v1.0: %d %s", code, string(raw))
			}
			var restResp struct {
				Version store.TemplateVersion `json:"version"`
			}
			_ = json.Unmarshal(raw, &restResp)
			if restResp.Version.VersionNumber != 4 || restResp.Version.RestoredFrom != 1 {
				t.Fatalf("unexpected restored version: %+v", restResp.Version)
			}

			// Publish pins current version (serial 4)
			code, _, raw = h.do("POST", "/api/v1/businesses/"+bizID+"/templates/"+tpl.ID+"/publish", map[string]any{})
			if code != 200 {
				t.Fatalf("publish: %d %s", code, string(raw))
			}
			var pubResp struct {
				Template store.Template `json:"template"`
			}
			_ = json.Unmarshal(raw, &pubResp)
			if pubResp.Template.PublishedVersion != 4 {
				t.Fatalf("expected publishedVersion=4, got %d", pubResp.Template.PublishedVersion)
			}

			// Immutable audit trail contains all events
			code, _, raw = h.do("GET", "/api/v1/businesses/"+bizID+"/templates/"+tpl.ID+"/audit", nil)
			if code != 200 {
				t.Fatalf("list audit: %d %s", code, string(raw))
			}
			var audResp struct {
				Events []store.TemplateAuditEvent `json:"events"`
			}
			_ = json.Unmarshal(raw, &audResp)
			if len(audResp.Events) < 8 {
				t.Fatalf("expected at least 8 audit events, got %d", len(audResp.Events))
			}
		})
	}
}
