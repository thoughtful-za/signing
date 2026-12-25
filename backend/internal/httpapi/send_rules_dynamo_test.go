package httpapi

import (
	"fmt"
	"net/http/httptest"
	"testing"

	"github.com/thoughtful-za/signing/internal/config"
	"github.com/thoughtful-za/signing/internal/crypto"
	"github.com/thoughtful-za/signing/internal/notify"
	"github.com/thoughtful-za/signing/internal/signing"
	"github.com/thoughtful-za/signing/internal/store"
)

func TestReproOldLinkOnDynamo(t *testing.T) {
	st := store.NewFakeDynamo()
	n := notify.NewMemory()
	signer, err := signing.NewLocalSigner()
	if err != nil {
		t.Fatal(err)
	}
	cfg := config.Config{
		PublicOrigin: "http://signing.test", SignupCodeSalt: "test-salt",
		SignupCodeHash: crypto.HashSignupCode("test-salt", testCode),
		SessionSecret:  "test-session", OTPPepper: "test-pepper", TOTPKey: "test-totp-key",
		LocalMode: true, RateSignupLimit: 20, RateSignLimit: 100, RateSealLimit: 30,
	}
	h := &harness{t: t, notify: n, client: httptest.NewServer(nil).Client()}
	h.app = New(cfg, st, n, signer)
	h.srv = httptest.NewServer(h.app.Handler())
	t.Cleanup(h.srv.Close)
	h.refreshCSRF()
	bizID, _ := h.readyAdmin()
	_, body, _ := h.do("POST", "/api/v1/businesses/"+bizID+"/templates", map[string]any{
		"name": "Service Agreement", "kind": "html", "bodyHtml": "<p>Body</p>", "expiryDays": 20,
		"fields": []map[string]any{{"id": "sig", "type": "signature", "party": "client", "label": "Signature"}},
	})
	tmplID := body["template"].(map[string]any)["id"].(string)
	_, body, _ = h.do("POST", "/api/v1/businesses/"+bizID+"/packages", map[string]any{"name": "D", "templateIds": []string{tmplID}, "clientName": "Test Client"})
	pkgID := body["package"].(map[string]any)["id"].(string)
	base := "/api/v1/businesses/" + bizID + "/packages/" + pkgID
	_, body, _ = h.do("POST", base+"/send", map[string]any{})
	code1 := body["package"].(map[string]any)["shortCode"].(string)
	_, body, _ = h.do("POST", base+"/send", map[string]any{})
	code2 := body["package"].(map[string]any)["shortCode"].(string)
	s1, b1, _ := h.do("GET", "/api/v1/sign/"+code1, nil)
	s2, _, _ := h.do("GET", "/api/v1/sign/"+code2, nil)
	fmt.Printf("ITEM3 dynamo: code1=%s code2=%s oldLink=%d %v newLink=%d\n", code1, code2, s1, b1["error"], s2)
}

func TestDynamoResendAndOldLinksAndCAS(t *testing.T) {
	st := store.NewFakeDynamo()
	n := notify.NewMemory()
	signer, err := signing.NewLocalSigner()
	if err != nil {
		t.Fatal(err)
	}
	cfg := config.Config{
		PublicOrigin: "http://signing.test", SignupCodeSalt: "test-salt",
		SignupCodeHash: crypto.HashSignupCode("test-salt", testCode),
		SessionSecret:  "test-session", OTPPepper: "test-pepper", TOTPKey: "test-totp-key",
		LocalMode: true, RateSignupLimit: 20, RateSignLimit: 100, RateSealLimit: 30,
	}
	h := &harness{t: t, notify: n, client: httptest.NewServer(nil).Client()}
	h.app = New(cfg, st, n, signer)
	h.srv = httptest.NewServer(h.app.Handler())
	t.Cleanup(h.srv.Close)
	h.refreshCSRF()
	e := newSREnv(t, h)

	// Simulate links made by the old resend behaviour: an earlier code record
	// that still points at the package. It must keep opening.
	id, code := e.sent(t, "Old links")
	p := e.pkg(t, id)
	old := p
	old.ShortCode = "OlderLink123"
	// PutPackage on Dynamo writes a CODE record for the code it is given and
	// leaves other code records alone, as the live store does.
	if err := st.PutPackage(t.Context(), old); err != nil {
		t.Fatal(err)
	}
	if err := st.PutPackage(t.Context(), p); err != nil {
		t.Fatal(err)
	}
	if s, b, _ := h.do("GET", "/api/v1/sign/OlderLink123", nil); s != 200 {
		t.Fatalf("older link should keep opening, got %d %v", s, b)
	}

	if s, body := e.send(t, id); s != 200 || body["package"].(map[string]any)["shortCode"] != code {
		t.Fatalf("dynamo resend %d %v", s, body)
	}
	if s, _, _ := h.do("GET", "/api/v1/sign/OlderLink123", nil); s != 200 {
		t.Fatalf("older link after resend %d", s)
	}

	// Compare-and-swap on Dynamo.
	cas := st
	cur := e.pkg(t, id)
	next := cur
	next.Message = "changed"
	ok, err := cas.CompareAndSwapPackage(t.Context(), cur, next)
	if err != nil || !ok {
		t.Fatalf("cas should succeed: %v %v", ok, err)
	}
	stale := next
	stale.Message = "stale write"
	ok, err = cas.CompareAndSwapPackage(t.Context(), cur, stale)
	if err != nil || ok {
		t.Fatalf("stale cas should fail: %v %v", ok, err)
	}
	if e.pkg(t, id).Message != "changed" {
		t.Fatal("stale write landed")
	}

	// Signed package on Dynamo: resend and decline refused.
	id, code = e.sent(t, "Dynamo signed")
	signAsClient(t, h, code, "")
	if s, body := e.send(t, id); s != 400 {
		t.Fatalf("dynamo resend signed %d %v", s, body)
	}
	if s, b, _ := h.do("POST", e.path(id)+"/decline", map[string]any{}); s != 400 || e.pkg(t, id).Status != store.PkgSigned {
		t.Fatalf("dynamo decline signed %d %v", s, b)
	}

	// Idempotency on Dynamo.
	path := "/api/v1/businesses/" + e.biz + "/packages"
	body := map[string]any{"name": "Idem D", "templateIds": []string{e.tmpl}}
	_, b1, _ := h.doKeyHeader("POST", path, "", "Idempotency-Key", "d-1", body)
	_, b2, _ := h.doKeyHeader("POST", path, "", "Idempotency-Key", "d-1", body)
	if b1["package"] == nil || b2["package"] == nil || b1["package"].(map[string]any)["id"] != b2["package"].(map[string]any)["id"] {
		t.Fatalf("dynamo idempotent replay failed: %v %v", b1, b2)
	}
}
