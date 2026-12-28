package httpapi

import (
	"bytes"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/thoughtful-za/signing/internal/audit"
	"github.com/thoughtful-za/signing/internal/pdf"
	"github.com/thoughtful-za/signing/internal/store"
)

func TestAuditWordingAPIKeyAndReopenedMarks(t *testing.T) {
	for _, tc := range []struct {
		name string
		mk   func() store.Store
	}{
		{name: "memory", mk: func() store.Store { return store.NewMemory() }},
		{name: "dynamo", mk: func() store.Store { return store.NewFakeDynamo() }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			st := tc.mk()
			h := newHarnessWithStore(t, st)
			bizID, _ := h.readyAdmin()
			admin, err := st.GetUserByEmail(t.Context(), "thandi@example.co.za")
			if err != nil {
				t.Fatalf("admin: %v", err)
			}

			// Enable and save Specimen
			if s, b, _ := h.do("POST", "/api/v1/businesses/"+bizID+"/members/"+admin.ID+"/specimen/enable", map[string]any{}); s != 200 {
				t.Fatalf("enable specimen %d %v", s, b)
			}
			if s, b, _ := h.do("POST", "/api/v1/businesses/"+bizID+"/specimen", map[string]any{"method": "draw", "part": "signature", "signaturePng": markPNG(t, 120, 40, 1)}); s != 200 {
				t.Fatalf("specimen sig %d %v", s, b)
			}
			if s, b, _ := h.do("POST", "/api/v1/businesses/"+bizID+"/specimen", map[string]any{"method": "draw", "part": "initials", "initialsPng": markPNG(t, 50, 36, 2)}); s != 200 {
				t.Fatalf("specimen ini %d %v", s, b)
			}

			// Create Admin API key
			s, kb, _ := h.do("POST", "/api/v1/businesses/"+bizID+"/apikeys", map[string]any{"name": "bot key", "role": "Admin", "title": "Administrator"})
			if s != 200 {
				t.Fatalf("create api key %d %v", s, kb)
			}
			apiKey := kb["secret"].(string)

			// Create template
			s, tb, _ := h.do("POST", "/api/v1/businesses/"+bizID+"/templates", map[string]any{
				"name": "Audit & Mark Test", "kind": "html",
				"bodyHtml":      "<p>Client {{client_sig}} {{client_ini}}</p>",
				"signingTitles": []string{"Administrator"},
				"autoSign":      false,
				"fields": []map[string]any{
					{"id": "client_sig", "type": "signature", "party": "client", "label": "Client signature"},
					{"id": "client_ini", "type": "initials", "party": "client", "label": "Client initials"},
					{"id": "company_sig", "type": "signature", "party": "company", "label": "Business signature"},
				},
			})
			if s != 200 {
				t.Fatalf("template %d %v", s, tb)
			}
			tmplID := tb["template"].(map[string]any)["id"].(string)

			// Draft and send via API key (with PIN protection)
			s, pb := h.doKey("POST", "/api/v1/businesses/"+bizID+"/packages", apiKey, map[string]any{
				"name": "API Pkg", "templateIds": []string{tmplID}, "clientName": "Lerato Nkosi", "pin": "4321",
			})
			if s != 200 {
				t.Fatalf("api draft %d %v", s, pb)
			}
			pkgID := pb["package"].(map[string]any)["id"].(string)
			s, sb := h.doKey("POST", "/api/v1/businesses/"+bizID+"/packages/"+pkgID+"/send", apiKey, map[string]any{})
			if s != 200 {
				t.Fatalf("api send %d %v", s, sb)
			}
			code := sb["package"].(map[string]any)["shortCode"].(string)

			// API key reads must NOT create any view audit entry
			if s, _ := h.doKey("GET", "/api/v1/businesses/"+bizID+"/packages/"+pkgID, apiKey, nil); s != 200 {
				t.Fatalf("api get pkg %d", s)
			}
			if s, _ := h.doKey("GET", "/api/v1/businesses/"+bizID+"/packages/"+pkgID+"/review", apiKey, nil); s != 200 {
				t.Fatalf("api review pkg %d", s)
			}
			events, err := st.ListAudit(t.Context(), pkgID)
			if err != nil {
				t.Fatalf("list audit: %v", err)
			}
			for _, ev := range events {
				if ev.Action == "viewed" || ev.Action == "viewed_dashboard" {
					t.Fatalf("API key read should not log view event, got %+v", ev)
				}
				if ev.Action == "drafted" || ev.Action == "sent" {
					if !ev.ViaAPI {
						t.Fatalf("expected ViaAPI=true on %s, got %+v", ev.Action, ev)
					}
					if ev.Name != "Thandi Mokoena" {
						t.Fatalf("expected key owner name on %s, got %q", ev.Action, ev.Name)
					}
				}
			}

			// Dashboard browser read MUST log viewed_dashboard (and ViaAPI=false)
			if s, b, _ := h.do("GET", "/api/v1/businesses/"+bizID+"/packages/"+pkgID, nil); s != 200 {
				t.Fatalf("dashboard get pkg %d %v", s, b)
			}
			events, _ = st.ListAudit(t.Context(), pkgID)
			foundDash := false
			for _, ev := range events {
				if ev.Action == "viewed_dashboard" && ev.ActorType == "member" && !ev.ViaAPI {
					foundDash = true
				}
			}
			if !foundDash {
				t.Fatalf("expected viewed_dashboard event for browser member, got %+v", events)
			}

			// Client opens link with PIN, saves signature + initials, then reopens
			if s, _, _ := h.do("GET", "/api/v1/sign/"+code, nil); s == 200 {
				t.Fatalf("PIN-protected link must refuse without PIN")
			}
			if s, b, _ := h.doWithHeader("GET", "/api/v1/sign/"+code, nil, "X-Signing-Pin", "4321"); s != 200 {
				t.Fatalf("open with PIN %d %v", s, b)
			}
			if s, b, _ := h.doWithHeader("POST", "/api/v1/sign/"+code+"/marks", map[string]any{
				"fieldId": "client_sig", "kind": "signature", "method": "draw", "imagePng": markPNG(t, 120, 40, 3),
			}, "X-Signing-Pin", "4321"); s != 200 {
				t.Fatalf("apply sig %d %v", s, b)
			}
			if s, b, _ := h.doWithHeader("POST", "/api/v1/sign/"+code+"/marks", map[string]any{
				"fieldId": "client_ini", "kind": "initials", "method": "draw", "imagePng": markPNG(t, 50, 36, 4),
			}, "X-Signing-Pin", "4321"); s != 200 {
				t.Fatalf("apply ini %d %v", s, b)
			}

			// Reopening without PIN must still refuse and not leak imagePng
			if s, _, raw := h.do("GET", "/api/v1/sign/"+code, nil); s == 200 || strings.Contains(string(raw), "data:image/png;base64,") {
				t.Fatalf("reopen without PIN leaked data: status=%d", s)
			}

			// Reopening WITH PIN must return imagePng for both saved marks
			s, reopen, _ := h.doWithHeader("GET", "/api/v1/sign/"+code, nil, "X-Signing-Pin", "4321")
			if s != 200 {
				t.Fatalf("reopen with PIN %d %v", s, reopen)
			}
			marks, ok := reopen["marks"].([]any)
			if !ok || len(marks) != 2 {
				t.Fatalf("expected 2 marks on reopen, got %v", reopen["marks"])
			}
			for _, rawM := range marks {
				mm := rawM.(map[string]any)
				img, _ := mm["imagePng"].(string)
				if !strings.HasPrefix(img, "data:image/png;base64,") {
					t.Fatalf("mark %v missing imagePng on reopen", mm["fieldId"])
				}
			}

			// Client consents and completes; company countersigns via API key
			if s, b, _ := h.doWithHeader("POST", "/api/v1/sign/"+code+"/consent", map[string]any{}, "X-Signing-Pin", "4321"); s != 200 {
				t.Fatalf("consent %d %v", s, b)
			}
			if s, b, _ := h.doWithHeader("POST", "/api/v1/sign/"+code+"/complete", map[string]any{}, "X-Signing-Pin", "4321"); s != 200 {
				t.Fatalf("complete %d %v", s, b)
			}
			if s, b := h.doKey("POST", "/api/v1/businesses/"+bizID+"/packages/"+pkgID+"/countersign", apiKey, map[string]any{}); s != 200 {
				t.Fatalf("api countersign %d %v", s, b)
			}

			// Check generated PDF text:
			// - "Opened signing link" for client
			// - "Opened in the dashboard" for member
			// - "Thandi Mokoena (Administrator) via API" for API actions
			p, _ := st.GetPackage(t.Context(), bizID, pkgID)
			blob, err := st.GetBlob(t.Context(), p.SignedPDFKey)
			if err != nil {
				t.Fatalf("get signed pdf: %v", err)
			}
			cmd := exec.Command("pdftotext", "-", "-")
			cmd.Stdin = bytes.NewReader(blob.Bytes)
			out, err := cmd.Output()
			if err != nil {
				t.Fatalf("pdftotext: %v", err)
			}
			pdfText := string(out)
			for _, want := range []string{"Opened signing link", "Opened in the dashboard", "via API"} {
				if !strings.Contains(pdfText, want) {
					t.Fatalf("signed PDF missing %q; text:\n%s", want, pdfText)
				}
			}

			// Verify legacy "viewed" record with ActorType="member" displays as "Opened in the dashboard"
			// in newly rendered PDFs without rewriting the stored record.
			now := time.Now().UTC()
			legacyPDF, _, err := pdf.RenderPackage(pdf.PackageRenderInput{
				Title: "Legacy Audit", BusinessName: "Test Co", ClientName: "Client",
				Documents: []pdf.DocumentInput{{Title: "Doc", BodyHTML: "<p>Hello</p>"}},
				IncludeRecord: &pdf.LastPageInput{
					BusinessName: "Test Co", PackageName: "Legacy Audit", PackageID: "p-legacy",
					PDFHash: strings.Repeat("a", 64), SignedAt: now,
					Events: []store.AuditEvent{
						{Action: "viewed", ActorType: "member", Name: "Thandi Mokoena", Title: "Administrator", State: "sent", CreatedAt: now},
						{Action: "viewed", ActorType: "client", Name: "Lerato Nkosi", State: "sent", CreatedAt: now},
					},
				},
			})
			if err != nil {
				t.Fatalf("legacy render: %v", err)
			}
			cmd2 := exec.Command("pdftotext", "-", "-")
			cmd2.Stdin = bytes.NewReader(legacyPDF)
			out2, err := cmd2.Output()
			if err != nil {
				t.Fatalf("pdftotext legacy: %v", err)
			}
			lt := string(out2)
			if !strings.Contains(lt, "Opened in the dashboard") || !strings.Contains(lt, "Opened signing link") {
				t.Fatalf("legacy PDF wording wrong:\n%s", lt)
			}
			_ = audit.VerifyChain(events)
		})
	}
}
