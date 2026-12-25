package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/thoughtful-za/signing/internal/ask"
	"github.com/thoughtful-za/signing/internal/config"
	"github.com/thoughtful-za/signing/internal/crypto"
	"github.com/thoughtful-za/signing/internal/notify"
	"github.com/thoughtful-za/signing/internal/signing"
	"github.com/thoughtful-za/signing/internal/store"
)

type failBlobs struct{}

func (failBlobs) PutLogObject(context.Context, string, []byte) error {
	return errors.New("storage down")
}
func (failBlobs) GetLogObject(context.Context, string) ([]byte, error) {
	return nil, errors.New("storage down")
}

func newAskServerWithStore(t *testing.T, modelText string) (*httptest.Server, *Server, *store.Memory) {
	t.Helper()
	fake := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"candidates":    []map[string]any{{"content": map[string]any{"role": "model", "parts": []map[string]any{{"text": modelText}}}, "finishReason": "STOP"}},
			"usageMetadata": map[string]int{"promptTokenCount": 3000, "candidatesTokenCount": 50},
		})
	}))
	t.Cleanup(fake.Close)
	t.Setenv("SIGNING_GEMINI_API_KEY", "test-key-not-real")
	t.Setenv("ASK_GEMINI_BASE_URL", fake.URL)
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
	mem := store.NewMemory()
	s := New(cfg, mem, notify.NewMemory(), signer)
	srv := httptest.NewServer(s.Handler())
	t.Cleanup(srv.Close)
	return srv, s, mem
}

func postFeedback(t *testing.T, base, csrf string, cookies []*http.Cookie, payload any) (*http.Response, map[string]any) {
	t.Helper()
	b, _ := json.Marshal(payload)
	req, _ := http.NewRequest(http.MethodPost, base+"/api/v1/ask/feedback", bytes.NewReader(b))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-CSRF-Token", csrf)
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

func savedRecords(t *testing.T, mem *store.Memory, ids []string) []ask.LogRecord {
	t.Helper()
	var out []ask.LogRecord
	for _, id := range ids {
		key, err := ask.LogKey(id)
		if err != nil {
			t.Fatal(err)
		}
		b, err := mem.GetBlob(context.Background(), key)
		if err != nil {
			t.Fatal(err)
		}
		var rec ask.LogRecord
		if err := json.Unmarshal(b.Bytes, &rec); err != nil {
			t.Fatal(err)
		}
		out = append(out, rec)
	}
	return out
}

func TestAskSavesPrivateRecordAndVote(t *testing.T) {
	srv, _, mem := newAskServerWithStore(t, `{"answer":"Open the link, read the document, then sign.","known":true}`)
	csrf, cookies := csrfFor(t, srv.URL)
	q := "The signing page is broken. My email jane@example.com, phone 082 123 4567, link https://signing.co.za/s/Ab3dEf6hIj9k"
	res, out := postAsk(t, srv.URL, csrf, cookies, map[string]any{"question": q, "page": "/s/Ab3dEf6hIj9k"})
	id, _ := out["id"].(string)
	if res.StatusCode != 200 || id == "" {
		t.Fatalf("expected answer with record id: %d %v", res.StatusCode, out)
	}
	if _, leaked := out["question"]; leaked {
		t.Fatal("response leaked record details")
	}
	rec := savedRecords(t, mem, []string{id})[0]
	if rec.Status != ask.LogAnswered || !rec.PossibleBug || rec.Page != "/s/" || rec.InputTokens != 3000 || rec.OutputTokens != 50 || rec.CostUSD <= 0 {
		t.Fatalf("bad record: %+v", rec)
	}
	key, _ := ask.LogKey(id)
	b, _ := mem.GetBlob(context.Background(), key)
	for _, secret := range []string{"jane@example.com", "123 4567", "Ab3dEf6hIj9k"} {
		if strings.Contains(string(b.Bytes), secret) {
			t.Errorf("record contains %q: %s", secret, b.Bytes)
		}
	}

	// Votes: only yes or no, first vote stays.
	if r, _ := postFeedback(t, srv.URL, csrf, cookies, map[string]any{"id": id, "help": "maybe, and here is text"}); r.StatusCode != 400 {
		t.Fatalf("free text vote accepted: %d", r.StatusCode)
	}
	if r, _ := postFeedback(t, srv.URL, csrf, cookies, map[string]any{"id": "../../businesses/x", "help": "yes"}); r.StatusCode != 404 {
		t.Fatalf("bad id accepted: %d", r.StatusCode)
	}
	if r, _ := postFeedback(t, srv.URL, csrf, cookies, map[string]any{"id": id, "help": "no"}); r.StatusCode != 200 {
		t.Fatalf("vote failed: %d", r.StatusCode)
	}
	postFeedback(t, srv.URL, csrf, cookies, map[string]any{"id": id, "help": "yes"})
	if got := savedRecords(t, mem, []string{id})[0].Help; got != "no" {
		t.Fatalf("first vote should stay, got %q", got)
	}
	// Without CSRF the vote is rejected.
	req, _ := http.NewRequest(http.MethodPost, srv.URL+"/api/v1/ask/feedback", strings.NewReader(`{"id":"x","help":"yes"}`))
	r2, _ := http.DefaultClient.Do(req)
	if r2.StatusCode != 403 {
		t.Fatalf("expected 403 without CSRF, got %d", r2.StatusCode)
	}
}

func TestAskUnknownStatusSaved(t *testing.T) {
	srv, _, mem := newAskServerWithStore(t, `{"answer":"I do not have that information. Email sterling@thoughtful.co.za","known":false}`)
	csrf, cookies := csrfFor(t, srv.URL)
	_, out := postAsk(t, srv.URL, csrf, cookies, map[string]any{"question": "Can it fly a drone?"})
	id, _ := out["id"].(string)
	if id == "" {
		t.Fatalf("no id: %v", out)
	}
	if rec := savedRecords(t, mem, []string{id})[0]; rec.Status != ask.LogUnknown {
		t.Fatalf("expected didnt_know, got %+v", rec)
	}
}

func TestAskStorageFailureStillAnswers(t *testing.T) {
	srv, s, _ := newAskServerWithStore(t, "Open the link and sign.")
	s.AskLog = ask.NewLog(failBlobs{})
	csrf, cookies := csrfFor(t, srv.URL)
	res, out := postAsk(t, srv.URL, csrf, cookies, map[string]any{"question": "How do I sign?"})
	if res.StatusCode != 200 || out["answer"] == "" {
		t.Fatalf("answer should still be returned: %d %v", res.StatusCode, out)
	}
	if _, has := out["id"]; has {
		t.Fatalf("no id when nothing was saved: %v", out)
	}
}
