package httpapi

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/thoughtful-za/signing/internal/ask"
	"github.com/thoughtful-za/signing/internal/config"
	"github.com/thoughtful-za/signing/internal/crypto"
	"github.com/thoughtful-za/signing/internal/notify"
	"github.com/thoughtful-za/signing/internal/signing"
	"github.com/thoughtful-za/signing/internal/store"
)

func newAskServer(t *testing.T) *httptest.Server {
	t.Helper()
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
		CookieSecure:    false,
		LocalMode:       true,
		RateSignupLimit: 20,
		RateSignLimit:   100,
		RateSealLimit:   30,
	}
	srv := httptest.NewServer(New(cfg, store.NewMemory(), notify.NewMemory(), signer).Handler())
	t.Cleanup(srv.Close)
	return srv
}

func csrfFor(t *testing.T, base string) (string, []*http.Cookie) {
	t.Helper()
	res, err := http.Get(base + "/api/v1/auth/csrf")
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	var body struct {
		CSRF string `json:"csrf"`
	}
	_ = json.NewDecoder(res.Body).Decode(&body)
	return body.CSRF, res.Cookies()
}

func postAsk(t *testing.T, base, csrf string, cookies []*http.Cookie, payload any) (*http.Response, map[string]any) {
	t.Helper()
	b, _ := json.Marshal(payload)
	req, _ := http.NewRequest(http.MethodPost, base+"/api/v1/ask", bytes.NewReader(b))
	req.Header.Set("Content-Type", "application/json")
	if csrf != "" {
		req.Header.Set("X-CSRF-Token", csrf)
	}
	for _, c := range cookies {
		req.AddCookie(c)
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	var out map[string]any
	_ = json.NewDecoder(res.Body).Decode(&out)
	return res, out
}

func TestAskEndpointWithoutKey(t *testing.T) {
	t.Setenv("SIGNING_GEMINI_API_KEY", "")
	srv := newAskServer(t)
	res, err := http.Get(srv.URL + "/api/v1/ask")
	if err != nil {
		t.Fatal(err)
	}
	var st map[string]any
	_ = json.NewDecoder(res.Body).Decode(&st)
	res.Body.Close()
	if res.StatusCode != 200 || st["status"] != ask.StatusNotConfigured {
		t.Fatalf("status endpoint: %d %v", res.StatusCode, st)
	}
	csrf, cookies := csrfFor(t, srv.URL)
	res2, out := postAsk(t, srv.URL, csrf, cookies, map[string]string{"question": "What is 2FA?"})
	if res2.StatusCode != 503 || out["status"] != ask.StatusNotConfigured {
		t.Fatalf("post without key: %d %v", res2.StatusCode, out)
	}
}

func TestAskEndpointCSRFAndAnswer(t *testing.T) {
	fake := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"candidates": []map[string]any{{"content": map[string]any{"role": "model", "parts": []map[string]any{{"text": "Open the link, read the document, then sign."}}}, "finishReason": "STOP"}},
			"usageMetadata": map[string]int{"promptTokenCount": 3000, "candidatesTokenCount": 50},
		})
	}))
	defer fake.Close()
	t.Setenv("SIGNING_GEMINI_API_KEY", "test-key-not-real")
	t.Setenv("ASK_GEMINI_BASE_URL", fake.URL)
	srv := newAskServer(t)

	res, err := http.Get(srv.URL + "/api/v1/ask")
	if err != nil {
		t.Fatal(err)
	}
	var st map[string]any
	_ = json.NewDecoder(res.Body).Decode(&st)
	res.Body.Close()
	if st["status"] != ask.StatusOK {
		t.Fatalf("expected ok status, got %v", st)
	}

	// Without CSRF the existing middleware rejects the POST.
	res2, _ := postAsk(t, srv.URL, "", nil, map[string]string{"question": "How do I sign?"})
	if res2.StatusCode != 403 {
		t.Fatalf("expected 403 without CSRF, got %d", res2.StatusCode)
	}
	csrf, cookies := csrfFor(t, srv.URL)
	res3, out := postAsk(t, srv.URL, csrf, cookies, map[string]any{"question": "How do I sign?", "page": "/features"})
	if res3.StatusCode != 200 || out["status"] != "ok" || out["answer"] == "" {
		t.Fatalf("answer: %d %v", res3.StatusCode, out)
	}
	res4, _ := postAsk(t, srv.URL, csrf, cookies, map[string]any{"question": ""})
	if res4.StatusCode != 400 {
		t.Fatalf("empty question: %d", res4.StatusCode)
	}
}
