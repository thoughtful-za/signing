package httpapi

import (
	"strings"
	"testing"
)

func TestRawCodes_TemplateSaveWarnsAndSendRefuses(t *testing.T) {
	h := newHarness(t)
	e := newSREnv(t, h)
	base := "/api/v1/businesses/" + e.biz + "/templates"

	st, body, _ := h.do("POST", base, map[string]any{
		"name": "Employment Agreement", "kind": "html",
		"headerHtml": "<p>{{emp_no}}</p>", "bodyHtml": "<p>Hello {{emp_name}} and {{emp_name2}}</p>", "footerHtml": "<p>Page X of Y</p>",
		"fields": []map[string]any{{"id": "emp_name2", "type": "short", "label": "Name"}},
	})
	if st != 200 {
		t.Fatalf("saving a template with a missing block must still work: %d %v", st, body)
	}
	if _, ok := body["template"].(map[string]any); !ok {
		t.Fatalf("response must keep the template field: %v", body)
	}
	ws, ok := body["warnings"].([]any)
	if !ok || len(ws) != 2 {
		t.Fatalf("expected 2 warnings, got %v", body["warnings"])
	}
	all := ws[0].(string) + " " + ws[1].(string)
	for _, want := range []string{"{{emp_no}}", "{{emp_name}}", "no block with that name", "Add the block or remove the code."} {
		if !strings.Contains(all, want) {
			t.Errorf("warnings %q missing %q", all, want)
		}
	}
	if strings.Contains(all, "\u2014") {
		t.Errorf("warning contains an em dash")
	}
	tid := body["template"].(map[string]any)["id"].(string)

	st, body, _ = h.do("GET", base+"/"+tid, nil)
	if st != 200 || len(body["warnings"].([]any)) != 2 {
		t.Fatalf("get template warnings: %d %v", st, body)
	}

	h.unpublishTemplate(e.biz, tid)
	st, body, _ = h.do("PUT", base+"/"+tid, map[string]any{
		"name": "Employment Agreement", "kind": "html", "bodyHtml": "<p>Hello {{emp_name2}}</p>",
		"fields": []map[string]any{{"id": "emp_name2", "type": "short", "label": "Name"}},
	})
	if st != 200 {
		t.Fatalf("update %d %v", st, body)
	}
	if ws, ok := body["warnings"].([]any); !ok || len(ws) != 0 {
		t.Fatalf("clean template should have an empty warnings list, got %v", body["warnings"])
	}

	// Put the missing code back and try to send a package with it.
	st, _, _ = h.do("PUT", base+"/"+tid, map[string]any{
		"name": "Employment Agreement", "kind": "html", "bodyHtml": "<p>Hello {{emp_name}}</p>",
		"fields": []map[string]any{{"id": "emp_name2", "type": "short", "label": "Name"}},
	})
	if st != 200 {
		t.Fatalf("update %d", st)
	}
	h.forcePublished(e.biz, tid)
	_, body, _ = h.do("POST", "/api/v1/businesses/"+e.biz+"/packages", map[string]any{"name": "Raw", "templateIds": []string{tid}, "clientName": "Test Client", "clientEmail": "c@example.co.za"})
	pid := body["package"].(map[string]any)["id"].(string)
	st, body = e.send(t, pid)
	if st != 400 || body["error"] != "Employment Agreement uses {{emp_name}}, but it has no block with that name. Add the block or remove the code." {
		t.Fatalf("send should be refused with a plain message: %d %v", st, body)
	}

	// Fix the template, send, then send again: the same link comes back.
	h.unpublishTemplate(e.biz, tid)
	_, _, _ = h.do("PUT", base+"/"+tid, map[string]any{
		"name": "Employment Agreement", "kind": "html", "bodyHtml": "<p>Hello {{emp_name2}}</p>",
		"fields": []map[string]any{{"id": "emp_name2", "type": "short", "label": "Name"}},
	})
	h.forcePublished(e.biz, tid)
	st, body = e.send(t, pid)
	if st != 200 {
		t.Fatalf("send after fix: %d %v", st, body)
	}
	code := body["package"].(map[string]any)["shortCode"].(string)
	st, body = e.send(t, pid)
	if st != 200 || body["package"].(map[string]any)["shortCode"].(string) != code {
		t.Fatalf("replayed send: %d %v", st, body)
	}
	st, body, _ = h.do("GET", "/api/v1/sign/"+code, nil)
	if st != 200 || body["packageBlockLookup"] != true {
		t.Fatalf("public sign payload should say package block lookup is on: %d %v", st, body["packageBlockLookup"])
	}
}
