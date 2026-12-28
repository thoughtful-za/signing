package httpapi

import (
	"context"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/thoughtful-za/signing/internal/config"
	"github.com/thoughtful-za/signing/internal/crypto"
	"github.com/thoughtful-za/signing/internal/notify"
	"github.com/thoughtful-za/signing/internal/signing"
	"github.com/thoughtful-za/signing/internal/store"
)

func newHarnessWithStore(t *testing.T, st store.Store) *harness {
	t.Helper()
	n := notify.NewMemory()
	signer, err := signing.NewLocalSigner()
	if err != nil {
		t.Fatal(err)
	}
	cfg := config.Config{
		PublicOrigin:    "http://signing.test",
		SignupCodeSalt:  "test-salt",
		SignupCodeHash:  crypto.HashSignupCode("test-salt", testCode),
		SessionSecret:   "test-session",
		OTPPepper:       "test-pepper",
		TOTPKey:         "test-totp-key",
		LocalMode:       true,
		RateSignupLimit: 20,
		RateSignLimit:   200,
		RateSealLimit:   30,
	}
	h := &harness{t: t, notify: n, client: httptest.NewServer(nil).Client()}
	h.app = New(cfg, st, n, signer)
	h.srv = httptest.NewServer(h.app.Handler())
	t.Cleanup(h.srv.Close)
	h.refreshCSRF()
	return h
}

func TestSignerFieldSaveAndCAS(t *testing.T) {
	stores := []struct {
		name string
		mk   func() store.Store
	}{
		{name: "memory", mk: func() store.Store { return store.NewMemory() }},
		{name: "dynamo", mk: func() store.Store { return store.NewFakeDynamo() }},
	}

	for _, tc := range stores {
		t.Run(tc.name, func(t *testing.T) {
			st := tc.mk()
			h := newHarnessWithStore(t, st)
			bizID, _ := h.readyAdmin()
			admin, err := st.GetUserByEmail(t.Context(), "thandi@example.co.za")
			if err != nil {
				t.Fatalf("admin user: %v", err)
			}

			// Enable and save business Specimen so both manual countersign and auto-sign can run.
			if s, b, _ := h.do("POST", "/api/v1/businesses/"+bizID+"/members/"+admin.ID+"/specimen/enable", map[string]any{}); s != 200 {
				t.Fatalf("enable specimen %d %v", s, b)
			}
			if s, b, _ := h.do("POST", "/api/v1/businesses/"+bizID+"/specimen", map[string]any{
				"method": "draw", "part": "signature", "signaturePng": markPNG(t, 120, 40, 1),
			}); s != 200 {
				t.Fatalf("save specimen sig %d %v", s, b)
			}
			if s, b, _ := h.do("POST", "/api/v1/businesses/"+bizID+"/specimen", map[string]any{
				"method": "draw", "part": "initials", "initialsPng": markPNG(t, 50, 36, 2),
			}); s != 200 {
				t.Fatalf("save specimen ini %d %v", s, b)
			}

			makeTemplate := func(name string, autoSign bool) string {
				s, b, _ := h.do("POST", "/api/v1/businesses/"+bizID+"/templates", map[string]any{
					"name": name, "kind": "html",
					"bodyHtml":                 "<p>Client {{signer_name}} on {{sign_date}} ({{auto_date}}) {{client_sig}} {{client_ini}}</p>",
					"requireInitialsEveryPage": true,
					"signingTitles":            []string{"Administrator"},
					"autoSign":                 autoSign,
					"fields": []map[string]any{
						{"id": "signer_name", "type": "fullname", "party": "client", "label": "Full name", "required": true, "safeForAutoSign": true},
						{"id": "sign_date", "type": "date", "party": "client", "label": "Signing date", "required": true, "autoFillSigningDate": true, "safeForAutoSign": true},
						{"id": "auto_date", "type": "date", "party": "client", "label": "Auto date", "required": true, "autoFillSigningDate": true, "safeForAutoSign": true},
						{"id": "client_sig", "type": "signature", "party": "client", "label": "Client signature"},
						{"id": "client_ini", "type": "initials", "party": "client", "label": "Client initials"},
						{"id": "company_sig", "type": "signature", "party": "company", "label": "Business signature"},
					},
				})
				if s != 200 {
					t.Fatalf("create template %s: %d %v", name, s, b)
				}
				return b["template"].(map[string]any)["id"].(string)
			}

			sendPkg := func(tmplID, name string) (string, string) {
				s, b, _ := h.do("POST", "/api/v1/businesses/"+bizID+"/packages", map[string]any{
					"name": name, "templateIds": []string{tmplID}, "clientName": "Lerato Nkosi",
				})
				if s != 200 {
					t.Fatalf("draft %s: %d %v", name, s, b)
				}
				id := b["package"].(map[string]any)["id"].(string)
				s, b, _ = h.do("POST", "/api/v1/businesses/"+bizID+"/packages/"+id+"/send", map[string]any{})
				if s != 200 {
					t.Fatalf("send %s: %d %v", name, s, b)
				}
				return id, b["package"].(map[string]any)["shortCode"].(string)
			}

			// 1. Manual company sign flow: fill field, update field twice, replace sig, replace initials,
			//    apply & replace page initials, save auto-filled date before submit, submit, countersign.
			manualTmpl := makeTemplate("Manual Agreement", false)
			pkgID, code := sendPkg(manualTmpl, "Manual Pkg")

			if s, b, _ := h.do("POST", "/api/v1/sign/"+code+"/consent", map[string]any{}); s != 200 {
				t.Fatalf("consent: %d %v", s, b)
			}
			// Fill signer_name first time
			if s, b, _ := h.do("POST", "/api/v1/sign/"+code+"/fields", map[string]any{
				"fieldId": "signer_name", "value": "Lerato",
			}); s != 200 {
				t.Fatalf("fill signer_name #1: %d %v", s, b)
			}
			// Change signer_name second time
			if s, b, _ := h.do("POST", "/api/v1/sign/"+code+"/fields", map[string]any{
				"fieldId": "signer_name", "value": "Lerato Nkosi",
			}); s != 200 {
				t.Fatalf("fill signer_name #2: %d %v", s, b)
			}
			// Save auto-filled date before submit (matches what the signing page does)
			if s, b, _ := h.do("POST", "/api/v1/sign/"+code+"/fields", map[string]any{
				"fieldId": "sign_date", "value": "2026-12-25",
			}); s != 200 {
				t.Fatalf("fill sign_date: %d %v", s, b)
			}
			// Apply signature, then replace signature
			if s, b, _ := h.do("POST", "/api/v1/sign/"+code+"/marks", map[string]any{
				"fieldId": "client_sig", "kind": "signature", "method": "draw", "imagePng": markPNG(t, 120, 40, 3),
			}); s != 200 {
				t.Fatalf("apply sig #1: %d %v", s, b)
			}
			if s, b, _ := h.do("POST", "/api/v1/sign/"+code+"/marks", map[string]any{
				"fieldId": "client_sig", "kind": "signature", "method": "draw", "imagePng": markPNG(t, 120, 40, 4),
			}); s != 200 {
				t.Fatalf("replace sig #2: %d %v", s, b)
			}
			// Apply initials, then replace initials
			if s, b, _ := h.do("POST", "/api/v1/sign/"+code+"/marks", map[string]any{
				"fieldId": "client_ini", "kind": "initials", "method": "draw", "imagePng": markPNG(t, 50, 36, 5),
			}); s != 200 {
				t.Fatalf("apply ini #1: %d %v", s, b)
			}
			if s, b, _ := h.do("POST", "/api/v1/sign/"+code+"/marks", map[string]any{
				"fieldId": "client_ini", "kind": "initials", "method": "draw", "imagePng": markPNG(t, 50, 36, 6),
			}); s != 200 {
				t.Fatalf("replace ini #2: %d %v", s, b)
			}
			// Apply page initials, then replace page initials
			if s, b, _ := h.do("POST", "/api/v1/sign/"+code+"/marks", map[string]any{
				"fieldId": "page-initials", "kind": "initials", "method": "draw", "imagePng": markPNG(t, 50, 36, 7),
			}); s != 200 {
				t.Fatalf("apply page-initials #1: %d %v", s, b)
			}
			if s, b, _ := h.do("POST", "/api/v1/sign/"+code+"/marks", map[string]any{
				"fieldId": "page-initials", "kind": "initials", "method": "draw", "imagePng": markPNG(t, 50, 36, 8),
			}); s != 200 {
				t.Fatalf("replace page-initials #2: %d %v", s, b)
			}
			// Submit (auto_date is left blank so CompleteClient auto-fills it)
			if s, b, _ := h.do("POST", "/api/v1/sign/"+code+"/complete", map[string]any{}); s != 200 {
				t.Fatalf("complete client: %d %v", s, b)
			}
			p, err := st.GetPackage(t.Context(), bizID, pkgID)
			if err != nil {
				t.Fatalf("get pkg: %v", err)
			}
			if p.Status != store.PkgPendingReview {
				t.Fatalf("expected pending_review, got %s", p.Status)
			}
			if p.Fields["signer_name"].Value != "Lerato Nkosi" {
				t.Fatalf("signer_name=%q", p.Fields["signer_name"].Value)
			}
			// Signing-day date blocks take the day that party signs, in South African time.
			wantDay := time.Now().In(time.FixedZone("SAST", 2*60*60)).Format("2006-01-02")
			if p.Fields["sign_date"].Value != wantDay {
				t.Fatalf("sign_date=%q want %s", p.Fields["sign_date"].Value, wantDay)
			}
			if p.Fields["auto_date"].Value == "" {
				t.Fatalf("auto_date was not auto-filled on submit")
			}

			// Company countersign
			if s, b, _ := h.do("POST", "/api/v1/businesses/"+bizID+"/packages/"+pkgID+"/countersign", map[string]any{}); s != 200 {
				t.Fatalf("countersign: %d %v", s, b)
			}
			p, _ = st.GetPackage(t.Context(), bizID, pkgID)
			if p.Status != store.PkgSigned || p.SignedPDFKey == "" {
				t.Fatalf("expected signed with PDF, got status=%s key=%q", p.Status, p.SignedPDFKey)
			}

			// 2. Auto-sign flow
			autoTmpl := makeTemplate("Auto Agreement", true)
			autoPkgID, autoCode := sendPkg(autoTmpl, "Auto Pkg")
			if s, b, _ := h.do("POST", "/api/v1/sign/"+autoCode+"/consent", map[string]any{}); s != 200 {
				t.Fatalf("auto consent: %d %v", s, b)
			}
			if s, b, _ := h.do("POST", "/api/v1/sign/"+autoCode+"/fields", map[string]any{"fieldId": "signer_name", "value": "Sipho Dlamini"}); s != 200 {
				t.Fatalf("auto fill: %d %v", s, b)
			}
			if s, b, _ := h.do("POST", "/api/v1/sign/"+autoCode+"/marks", map[string]any{"fieldId": "client_sig", "kind": "signature", "method": "draw", "imagePng": markPNG(t, 120, 40, 9)}); s != 200 {
				t.Fatalf("auto sig: %d %v", s, b)
			}
			if s, b, _ := h.do("POST", "/api/v1/sign/"+autoCode+"/marks", map[string]any{"fieldId": "client_ini", "kind": "initials", "method": "draw", "imagePng": markPNG(t, 50, 36, 10)}); s != 200 {
				t.Fatalf("auto ini: %d %v", s, b)
			}
			if s, b, _ := h.do("POST", "/api/v1/sign/"+autoCode+"/complete", map[string]any{}); s != 200 {
				t.Fatalf("auto complete: %d %v", s, b)
			}
			ap, _ := st.GetPackage(t.Context(), bizID, autoPkgID)
			if ap.Status != store.PkgSigned || ap.SignedPDFKey == "" {
				t.Fatalf("auto expected signed, got status=%s key=%q", ap.Status, ap.SignedPDFKey)
			}

			// 3. Decline during client edits
			decPkgID, decCode := sendPkg(manualTmpl, "Declined Pkg")
			if s, b, _ := h.do("POST", "/api/v1/sign/"+decCode+"/fields", map[string]any{"fieldId": "signer_name", "value": "Before Decline"}); s != 200 {
				t.Fatalf("pre-decline field: %d %v", s, b)
			}
			if s, b, _ := h.do("POST", "/api/v1/businesses/"+bizID+"/packages/"+decPkgID+"/decline", map[string]any{"reason": "No longer needed"}); s != 200 {
				t.Fatalf("decline: %d %v", s, b)
			}
			if s, b, _ := h.do("POST", "/api/v1/sign/"+decCode+"/fields", map[string]any{"fieldId": "sign_date", "value": "2026-12-25"}); s != 400 {
				t.Fatalf("post-decline field should fail 400, got %d %v", s, b)
			}
			dp, _ := st.GetPackage(t.Context(), bizID, decPkgID)
			if dp.Status != store.PkgDeclined {
				t.Fatalf("expected declined, got %s", dp.Status)
			}

			// 4. Two real simultaneous edits: prove CAS detects conflict, retries, and preserves both fields.
			racePkgID, raceCode := sendPkg(manualTmpl, "Race Pkg")
			var wg sync.WaitGroup
			errs := make(chan string, 2)
			wg.Add(2)
			go func() {
				defer wg.Done()
				if s, b, _ := h.do("POST", "/api/v1/sign/"+raceCode+"/fields", map[string]any{"fieldId": "signer_name", "value": "Concurrent Name"}); s != 200 {
					errs <- "signer_name failed: " + b["error"].(string)
				}
			}()
			go func() {
				defer wg.Done()
				if s, b, _ := h.do("POST", "/api/v1/sign/"+raceCode+"/fields", map[string]any{"fieldId": "sign_date", "value": "2026-12-25"}); s != 200 {
					errs <- "sign_date failed: " + b["error"].(string)
				}
			}()
			wg.Wait()
			close(errs)
			for msg := range errs {
				t.Fatalf("concurrent edit failed: %s", msg)
			}
			rp, _ := st.GetPackage(t.Context(), bizID, racePkgID)
			if rp.Fields["signer_name"].Value != "Concurrent Name" || rp.Fields["sign_date"].Value != "2026-12-25" {
				t.Fatalf("concurrent edits lost a field: %+v", rp.Fields)
			}

			// 5. Direct CAS check: mutating a copy of prev's Fields map must NOT fool CompareAndSwapPackage.
			cas := st.(store.PackageCAS)
			cur, _ := st.GetPackage(t.Context(), bizID, racePkgID)
			stalePrev := cur
			next := cur
			if next.Fields == nil {
				next.Fields = map[string]store.FieldValue{}
			}
			// Simulate a stale write where another request already changed the stored package.
			other, _ := st.GetPackage(t.Context(), bizID, racePkgID)
			other.Message = "intervening write"
			if ok, err := cas.CompareAndSwapPackage(context.Background(), cur, other); err != nil || !ok {
				t.Fatalf("intervening CAS should succeed: ok=%v err=%v", ok, err)
			}
			next.Message = "stale write"
			if ok, err := cas.CompareAndSwapPackage(context.Background(), stalePrev, next); err != nil || ok {
				t.Fatalf("stale CAS must be rejected: ok=%v err=%v", ok, err)
			}
		})
	}
}

// TestCASDetectsInterveningDecline uses a deterministic hook to inject a Decline
// between GetPackage and CompareAndSwapPackage during a client FillField.
type hookStore struct {
	store.Store
	store.AccountStateStore
	cas         store.PackageCAS
	mu          sync.Mutex
	onBeforeCAS func()
}

func (h *hookStore) CompareAndSwapPackage(ctx context.Context, prev, next store.Package) (bool, error) {
	h.mu.Lock()
	fn := h.onBeforeCAS
	h.onBeforeCAS = nil
	h.mu.Unlock()
	if fn != nil {
		fn()
	}
	return h.cas.CompareAndSwapPackage(ctx, prev, next)
}

func TestCASDeclineDuringClientEdit(t *testing.T) {
	for _, tc := range []struct {
		name string
		mk   func() store.Store
	}{
		{name: "memory", mk: func() store.Store { return store.NewMemory() }},
		{name: "dynamo", mk: func() store.Store { return store.NewFakeDynamo() }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			base := tc.mk()
			hs := &hookStore{Store: base, AccountStateStore: base.(store.AccountStateStore), cas: base.(store.PackageCAS)}
			h := newHarnessWithStore(t, hs)
			bizID, _ := h.readyAdmin()
			s, b, _ := h.do("POST", "/api/v1/businesses/"+bizID+"/templates", map[string]any{
				"name": "T", "kind": "html", "bodyHtml": "<p>{{signer_name}} {{client_sig}}</p>",
				"fields": []map[string]any{
					{"id": "signer_name", "type": "fullname", "party": "client", "label": "Full name", "required": true},
					{"id": "client_sig", "type": "signature", "party": "client", "label": "Signature"},
				},
			})
			if s != 200 {
				t.Fatalf("tmpl %d %v", s, b)
			}
			tmplID := b["template"].(map[string]any)["id"].(string)
			s, b, _ = h.do("POST", "/api/v1/businesses/"+bizID+"/packages", map[string]any{"name": "P", "templateIds": []string{tmplID}, "clientName": "Test Client"})
			pkgID := b["package"].(map[string]any)["id"].(string)
			s, b, _ = h.do("POST", "/api/v1/businesses/"+bizID+"/packages/"+pkgID+"/send", map[string]any{})
			code := b["package"].(map[string]any)["shortCode"].(string)

			// Right before FillField's CAS runs, decline the package in the underlying store.
			hs.onBeforeCAS = func() {
				p, _ := base.GetPackage(context.Background(), bizID, pkgID)
				p.Status = store.PkgDeclined
				_ = base.PutPackage(context.Background(), p)
			}

			s, b, _ = h.do("POST", "/api/v1/sign/"+code+"/fields", map[string]any{"fieldId": "signer_name", "value": "Late Edit"})
			if s != 400 || !strings.Contains(b["error"].(string), "declined") {
				t.Fatalf("expected declined error, got %d %v", s, b)
			}
			p, _ := base.GetPackage(context.Background(), bizID, pkgID)
			if p.Status != store.PkgDeclined {
				t.Fatalf("decline was overwritten: status=%s", p.Status)
			}
			if _, ok := p.Fields["signer_name"]; ok {
				t.Fatalf("late client field landed after decline: %+v", p.Fields)
			}
		})
	}
}
