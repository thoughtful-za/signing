package httpapi

import (
	"strings"
	"testing"
)

func TestAPICreateTemplateStaysUsableForPackages(t *testing.T) {
	h := newHarness(t)
	biz, _ := h.readyAdmin()
	st, body, _ := h.do("POST", "/api/v1/businesses/"+biz+"/templates", map[string]any{
		"name":     "API Contract",
		"bodyHtml": "<p>Please sign.</p>",
		"fields":   []map[string]any{{"id": "sig", "type": "signature", "party": "client", "label": "Signature"}},
	})
	if st != 200 {
		t.Fatalf("create %d %v", st, body)
	}
	tmpl := body["template"].(map[string]any)
	if tmpl["publishState"] != "published" {
		t.Fatalf("API create should stay published, got %v", tmpl["publishState"])
	}
	st, body, _ = h.do("POST", "/api/v1/businesses/"+biz+"/packages", map[string]any{
		"name":        "API package",
		"templateIds": []string{tmpl["id"].(string)},
		"clientName":  "Client One",
		"clientEmail": "client@example.co.za",
		"clientPhone": "0821112233",
	})
	if st != 200 {
		t.Fatalf("package from API template %d %v", st, body)
	}
}

func TestDraftTemplateCannotMakePackageUntilPublished(t *testing.T) {
	h := newHarness(t)
	biz, _ := h.readyAdmin()
	st, body, _ := h.do("POST", "/api/v1/businesses/"+biz+"/templates", map[string]any{
		"name":        "Draft Contract",
		"bodyHtml":    "<p>Please sign.</p>",
		"autoSign":    true,
		"saveAsDraft": true,
		"fields": []map[string]any{
			{"id": "sig", "type": "signature", "party": "client", "label": "Signature"},
			{"id": "co_sig", "type": "signature", "party": "company", "label": "Business signature"},
		},
	})
	if st != 200 {
		t.Fatalf("draft save %d %v", st, body)
	}
	tmpl := body["template"].(map[string]any)
	id := tmpl["id"].(string)
	if tmpl["publishState"] != "draft" {
		t.Fatalf("expected draft, got %v", tmpl["publishState"])
	}
	st, body, _ = h.do("POST", "/api/v1/businesses/"+biz+"/packages", map[string]any{
		"name":        "Too soon",
		"templateIds": []string{id},
		"clientName":  "Client One",
		"clientEmail": "client@example.co.za",
		"clientPhone": "0821112233",
	})
	if st == 200 {
		t.Fatal("draft template should not make a package")
	}
	st, body, _ = h.do("POST", "/api/v1/businesses/"+biz+"/templates/"+id+"/publish", map[string]any{})
	if st != 200 {
		t.Fatalf("publish %d %v", st, body)
	}
	st, body, _ = h.do("POST", "/api/v1/businesses/"+biz+"/packages", map[string]any{
		"name":        "After publish",
		"templateIds": []string{id},
		"clientName":  "Client One",
		"clientEmail": "client@example.co.za",
		"clientPhone": "0821112233",
	})
	if st != 200 {
		t.Fatalf("package after publish %d %v", st, body)
	}
}

func TestPublishCheckRejectsMissingSecondClientSignature(t *testing.T) {
	h := newHarness(t)
	biz, _ := h.readyAdmin()
	st, body, _ := h.do("POST", "/api/v1/businesses/"+biz+"/templates", map[string]any{
		"name":        "Two clients",
		"bodyHtml":    "<p>Please sign.</p>",
		"autoSign":    true,
		"clientCount": 2,
		"saveAsDraft": true,
		"fields": []map[string]any{
			{"id": "sig", "type": "signature", "party": "client", "label": "Signature"},
			{"id": "co_sig", "type": "signature", "party": "company", "label": "Business signature"},
		},
	})
	if st != 200 {
		t.Fatalf("save %d %v", st, body)
	}
	id := body["template"].(map[string]any)["id"].(string)
	st, body, _ = h.do("POST", "/api/v1/businesses/"+biz+"/templates/"+id+"/publish", map[string]any{})
	if st != 400 {
		t.Fatalf("publish should fail, got %d %v", st, body)
	}
	if body["code"] != "publish_check" {
		t.Fatalf("expected publish_check, got %v", body)
	}
}

func TestPublishedTemplateRejectsUpdatesUntilUnpublished(t *testing.T) {
	h := newHarness(t)
	biz, _ := h.readyAdmin()
	st, body, _ := h.do("POST", "/api/v1/businesses/"+biz+"/templates", map[string]any{
		"name":     "Live Contract",
		"bodyHtml": "<p>Published wording.</p>",
		"autoSign": true,
		"fields":   []map[string]any{{"id": "sig", "type": "signature", "party": "client", "label": "Signature"}},
	})
	if st != 200 {
		t.Fatalf("create %d %v", st, body)
	}
	id := body["template"].(map[string]any)["id"].(string)
	st, body, _ = h.do("PUT", "/api/v1/businesses/"+biz+"/templates/"+id, map[string]any{
		"name":     "Live Contract",
		"bodyHtml": "<p>Changed wording.</p>",
		"autoSign": true,
		"fields":   []map[string]any{{"id": "sig", "type": "signature", "party": "client", "label": "Signature"}},
	})
	if st == 200 {
		t.Fatal("published template update should be refused")
	}
	if body["error"] != "this template is published. Unpublish it before making changes" {
		t.Fatalf("expected unpublish message, got %v", body)
	}
	st, body, _ = h.do("POST", "/api/v1/businesses/"+biz+"/templates/"+id+"/unpublish", map[string]any{})
	if st != 200 {
		t.Fatalf("unpublish %d %v", st, body)
	}
	st, body, _ = h.do("PUT", "/api/v1/businesses/"+biz+"/templates/"+id, map[string]any{
		"name":        "Live Contract",
		"bodyHtml":    "<p>Changed wording.</p>",
		"autoSign":    true,
		"saveAsDraft": true,
		"fields":      []map[string]any{{"id": "sig", "type": "signature", "party": "client", "label": "Signature"}},
	})
	if st != 200 {
		t.Fatalf("draft update %d %v", st, body)
	}
	st, body, _ = h.do("POST", "/api/v1/businesses/"+biz+"/packages", map[string]any{
		"name":        "Too soon",
		"templateIds": []string{id},
		"clientName":  "Client One",
		"clientEmail": "client@example.co.za",
		"clientPhone": "0821112233",
	})
	if st == 200 {
		t.Fatal("unpublished template should not make a new package")
	}
}

func TestPublishRequiresBusinessSignatureEvenWithAutoSign(t *testing.T) {
	h := newHarness(t)
	biz, _ := h.readyAdmin()
	st, body, _ := h.do("POST", "/api/v1/businesses/"+biz+"/templates", map[string]any{
		"name":        "Auto only",
		"bodyHtml":    "<p>Please sign.</p>",
		"autoSign":    true,
		"saveAsDraft": true,
		"fields":      []map[string]any{{"id": "sig", "type": "signature", "party": "client", "label": "Signature"}},
	})
	if st != 200 {
		t.Fatalf("save %d %v", st, body)
	}
	id := body["template"].(map[string]any)["id"].(string)
	st, body, _ = h.do("POST", "/api/v1/businesses/"+biz+"/templates/"+id+"/publish", map[string]any{})
	if st != 400 || body["code"] != "publish_check" {
		t.Fatalf("publish without business signature should fail, got %d %v", st, body)
	}
}

func TestRestoreArchivedPublishedTemplateKeepsPublishedAndContent(t *testing.T) {
	h := newHarness(t)
	biz, _ := h.readyAdmin()
	st, body, _ := h.do("POST", "/api/v1/businesses/"+biz+"/templates", map[string]any{
		"name":     "Archive me",
		"bodyHtml": "<p>Keep this wording.</p>",
		"autoSign": true,
		"fields": []map[string]any{
			{"id": "sig", "type": "signature", "party": "client", "label": "Signature"},
			{"id": "co_sig", "type": "signature", "party": "company", "label": "Business signature"},
		},
	})
	if st != 200 {
		t.Fatalf("create %d %v", st, body)
	}
	id := body["template"].(map[string]any)["id"].(string)
	st, _, _ = h.do("POST", "/api/v1/businesses/"+biz+"/templates/"+id+"/archive", map[string]any{})
	if st != 200 {
		t.Fatalf("archive %d", st)
	}
	st, body, _ = h.do("PUT", "/api/v1/businesses/"+biz+"/templates/"+id, map[string]any{
		"name":     "Changed name",
		"bodyHtml": "<p>Changed wording.</p>",
		"archived": false,
		"fields":   []map[string]any{{"id": "sig", "type": "signature", "party": "client", "label": "Signature"}},
	})
	if st != 200 {
		t.Fatalf("restore published archived template %d %v", st, body)
	}
	tmpl := body["template"].(map[string]any)
	if tmpl["archived"] == true {
		t.Fatal("restore should clear archived")
	}
	if tmpl["publishState"] != "published" {
		t.Fatalf("restore should keep published, got %v", tmpl["publishState"])
	}
	if tmpl["name"] != "Archive me" || tmpl["bodyHtml"] != "<p>Keep this wording.</p>" {
		t.Fatalf("restore changed content: %v", tmpl)
	}
}

func TestUnpublishRewritesPictureSrc(t *testing.T) {
	h := newHarness(t)
	biz, _ := h.readyAdmin()
	st, up, raw := h.doRaw("POST", "/api/v1/businesses/"+biz+"/pictures", testPNG(t, 40, 20), "image/png")
	if st != 200 {
		t.Fatalf("upload %d %s", st, raw)
	}
	picID := up["picture"].(map[string]any)["id"].(string)
	html := `<p>Logo</p><img data-pic="` + picID + `" alt="Logo" width="40" />`
	st, body, _ := h.do("POST", "/api/v1/businesses/"+biz+"/templates", map[string]any{
		"name":     "With logo",
		"bodyHtml": html,
		"fields": []map[string]any{
			{"id": "sig", "type": "signature", "party": "client", "label": "Signature"},
			{"id": "co_sig", "type": "signature", "party": "company", "label": "Business signature"},
		},
	})
	if st != 200 {
		t.Fatalf("create %d %v", st, body)
	}
	id := body["template"].(map[string]any)["id"].(string)
	st, body, _ = h.do("POST", "/api/v1/businesses/"+biz+"/templates/"+id+"/unpublish", map[string]any{})
	if st != 200 {
		t.Fatalf("unpublish %d %v", st, body)
	}
	got := body["template"].(map[string]any)["bodyHtml"].(string)
	want := "/api/v1/businesses/" + biz + "/pictures/" + picID
	if !strings.Contains(got, want) {
		t.Fatalf("unpublish should rewrite picture src, got %s", got)
	}
}

func TestTitleMatcherCanRepairPublishedTemplate(t *testing.T) {
	h := newHarness(t)
	biz, _ := h.readyAdmin()
	st, body, _ := h.do("POST", "/api/v1/businesses/"+biz+"/templates", map[string]any{
		"name":          "Title repair",
		"bodyHtml":      "<p>Please sign.</p>",
		"signingTitles": []string{"Old Title"},
		"fields": []map[string]any{
			{"id": "sig", "type": "signature", "party": "client", "label": "Signature"},
			{"id": "co_sig", "type": "signature", "party": "company", "label": "Business signature"},
		},
	})
	if st != 200 {
		t.Fatalf("create %d %v", st, body)
	}
	id := body["template"].(map[string]any)["id"].(string)
	st, body, _ = h.do("POST", "/api/v1/businesses/"+biz+"/title-matcher/resolve", map[string]any{
		"templateId": id, "templateTitle": "Administrator", "kind": "signer",
	})
	if st != 200 {
		t.Fatalf("resolve published template %d %v", st, body)
	}
	st, body, _ = h.do("GET", "/api/v1/businesses/"+biz+"/templates/"+id, nil)
	if st != 200 {
		t.Fatalf("get %d %v", st, body)
	}
	titles := body["template"].(map[string]any)["signingTitles"].([]any)
	if len(titles) == 0 || titles[0] != "Administrator" {
		t.Fatalf("published template title was not repaired: %v", titles)
	}
	if body["template"].(map[string]any)["publishState"] != "published" {
		t.Fatal("title repair should leave the template published")
	}
}
