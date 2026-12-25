package ask

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/thoughtful-za/signing/internal/store"
)

// fakeAI is a stand-in Gemini generateContent server.
type fakeAI struct {
	mu       sync.Mutex
	calls    int
	lastBody map[string]any
	lastKey  string
	lastAuth string
	lastURL  string
	reply    string
	delay    time.Duration
	status   int
	raw      string // if set, sent as the response body instead of a normal answer
}

func (f *fakeAI) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	f.calls++
	f.lastKey = r.Header.Get("x-goog-api-key")
	f.lastAuth = r.Header.Get("Authorization")
	f.lastURL = r.URL.RequestURI()
	raw, _ := io.ReadAll(r.Body)
	_ = json.Unmarshal(raw, &f.lastBody)
	delay, status, reply := f.delay, f.status, f.reply
	f.mu.Unlock()
	if delay > 0 {
		select {
		case <-time.After(delay):
		case <-r.Context().Done():
			return
		}
	}
	if status == 0 {
		status = 200
	}
	if reply == "" {
		reply = "2FA means a second check with a 6-digit code from an app on your phone."
	}
	f.mu.Lock()
	rawResp := f.raw
	f.mu.Unlock()
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	if rawResp != "" {
		_, _ = w.Write([]byte(rawResp))
		return
	}
	_ = json.NewEncoder(w).Encode(geminiReply(reply))
}

func geminiReply(text string) map[string]any {
	return map[string]any{
		"candidates": []map[string]any{{
			"content":      map[string]any{"role": "model", "parts": []map[string]any{{"text": text}}},
			"finishReason": "STOP",
		}},
		"usageMetadata": map[string]int{"promptTokenCount": 4000, "candidatesTokenCount": 120},
	}
}

func (f *fakeAI) sent() string {
	f.mu.Lock()
	defer f.mu.Unlock()
	b, _ := json.Marshal(f.lastBody)
	return string(b)
}

func setup(t *testing.T, f *fakeAI, cfg Config) *Service {
	t.Helper()
	srv := httptest.NewServer(f)
	t.Cleanup(srv.Close)
	cfg.BaseURL = srv.URL
	if cfg.APIKey == "" {
		cfg.APIKey = "test-key-not-real"
	}
	if cfg.DailyBudgetUSD == 0 {
		cfg.DailyBudgetUSD = 1
	}
	return New(cfg, store.NewMemory())
}

func TestMissingKey(t *testing.T) {
	f := &fakeAI{}
	srv := httptest.NewServer(f)
	defer srv.Close()
	s := New(Config{BaseURL: srv.URL}, store.NewMemory())
	if got := s.Status(context.Background()); got != StatusNotConfigured {
		t.Fatalf("status = %s", got)
	}
	res, err := s.Ask(context.Background(), "1.1.1.1", Request{Question: "What is 2FA?"})
	if err != nil || res.Status != StatusNotConfigured {
		t.Fatalf("res=%+v err=%v", res, err)
	}
	if f.calls != 0 {
		t.Fatalf("model called without a key")
	}
}

func TestAnswersAndSendsOnlyAllowedData(t *testing.T) {
	f := &fakeAI{}
	s := setup(t, f, Config{})
	res, err := s.Ask(context.Background(), "1.1.1.1", Request{
		Question: "What is 2FA?",
		Page:     "/help/enable-2fa?x=1",
		History:  []Turn{{Question: "How do I sign up?", Answer: "Open the sign-up page."}},
	})
	if err != nil || res.Status != StatusOK || !strings.Contains(res.Answer, "6-digit") {
		t.Fatalf("res=%+v err=%v", res, err)
	}
	sent := f.sent()
	if !strings.Contains(sent, "Page: /help/enable-2fa\\n") || !strings.Contains(sent, "How do I sign up?") {
		t.Fatalf("unexpected payload: %s", sent)
	}
	if !strings.Contains(sent, "\"systemInstruction\"") || !strings.Contains(sent, "Answer rules for the Signing.co.za answers box") {
		t.Fatalf("rules not sent as system instruction: %s", sent[:200])
	}
	if !strings.Contains(sent, "\"role\":\"model\"") {
		t.Fatalf("history answer should use the model role: %s", sent)
	}
	if f.lastURL != "/models/gemini-3.5-flash-lite:generateContent" {
		t.Fatalf("unexpected request path %s", f.lastURL)
	}
	if f.lastKey != "test-key-not-real" {
		t.Fatalf("key not sent in x-goog-api-key")
	}
	if f.lastAuth != "" || strings.Contains(f.lastURL, "key=") {
		t.Fatalf("key must only travel in the x-goog-api-key header")
	}
}

func TestRedactionBeforeSending(t *testing.T) {
	f := &fakeAI{}
	s := setup(t, f, Config{})
	_, err := s.Ask(context.Background(), "1.1.1.1", Request{
		Question: "My email is thandi@example.com, phone +27 71 777 2233, ID 9001015009087, card 4111 1111 1111 1111, my code is 123456 and key sk_abc123xyz",
		History:  []Turn{{Question: "call me on 0821234567", Answer: "ok"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	sent := f.sent()
	for _, bad := range []string{"thandi@example.com", "777 2233", "9001015009087", "4111", "123456", "sk_abc123xyz", "0821234567"} {
		if strings.Contains(sent, bad) {
			t.Errorf("private detail %q was sent: %s", bad, sent)
		}
	}
}

func TestRedactKeepsOrdinaryNumbers(t *testing.T) {
	in := "Does a link last 30 days or 90 days in 2026?"
	if got := Redact(in); got != in {
		t.Fatalf("ordinary numbers changed: %s", got)
	}
	if got := CleanPage("/s/AbCdEf123456?pin=1"); got != "/s/" {
		t.Fatalf("signing code not removed: %s", got)
	}
	if got := CleanPage("https://evil.example/"); got != "" {
		t.Fatalf("bad page kept: %s", got)
	}
}

func TestQuestionLengthLimits(t *testing.T) {
	f := &fakeAI{}
	s := setup(t, f, Config{})
	if _, err := s.Ask(context.Background(), "1.1.1.1", Request{Question: "   "}); !errors.Is(err, ErrBadQuestion) {
		t.Fatalf("empty question accepted: %v", err)
	}
	if _, err := s.Ask(context.Background(), "1.1.1.1", Request{Question: strings.Repeat("a", 501)}); !errors.Is(err, ErrBadQuestion) {
		t.Fatalf("long question accepted: %v", err)
	}
	if f.calls != 0 {
		t.Fatalf("model called for invalid question")
	}
}

func TestAnswerLengthLimitAndEmDash(t *testing.T) {
	f := &fakeAI{reply: strings.Repeat("This is a sentence. ", 200) + "end—dash"}
	s := setup(t, f, Config{})
	res, err := s.Ask(context.Background(), "1.1.1.1", Request{Question: "Tell me everything"})
	if err != nil {
		t.Fatal(err)
	}
	if n := len([]rune(res.Answer)); n > 1500 {
		t.Fatalf("answer too long: %d", n)
	}
	if strings.Contains(res.Answer, "—") {
		t.Fatalf("em dash left in answer")
	}
}

func TestPerIPLimit(t *testing.T) {
	f := &fakeAI{}
	s := setup(t, f, Config{IPLimit: 3})
	for i := 0; i < 3; i++ {
		if _, err := s.Ask(context.Background(), "9.9.9.9", Request{Question: "What is 2FA?"}); err != nil {
			t.Fatalf("request %d: %v", i, err)
		}
	}
	if _, err := s.Ask(context.Background(), "9.9.9.9", Request{Question: "What is 2FA?"}); !errors.Is(err, ErrRateLimited) {
		t.Fatalf("limit not enforced: %v", err)
	}
	if _, err := s.Ask(context.Background(), "8.8.8.8", Request{Question: "What is 2FA?"}); err != nil {
		t.Fatalf("other IP blocked: %v", err)
	}
}

func TestTimeout(t *testing.T) {
	f := &fakeAI{delay: 2 * time.Second}
	s := setup(t, f, Config{Timeout: 200 * time.Millisecond})
	start := time.Now()
	_, err := s.Ask(context.Background(), "1.1.1.1", Request{Question: "What is 2FA?"})
	if !errors.Is(err, ErrUpstream) {
		t.Fatalf("expected upstream error, got %v", err)
	}
	if time.Since(start) > time.Second {
		t.Fatalf("timeout took too long: %s", time.Since(start))
	}
}

func TestModelFromConfig(t *testing.T) {
	f := &fakeAI{}
	s := setup(t, f, Config{Model: "gemini-3.1-flash-lite"})
	if _, err := s.Ask(context.Background(), "1.1.1.1", Request{Question: "What is 2FA?"}); err != nil {
		t.Fatal(err)
	}
	if f.lastURL != "/models/gemini-3.1-flash-lite:generateContent" {
		t.Fatalf("model not taken from config: %s", f.lastURL)
	}
	f2 := &fakeAI{}
	s2 := setup(t, f2, Config{Model: "../bad?key=x"})
	if _, err := s2.Ask(context.Background(), "1.1.1.1", Request{Question: "What is 2FA?"}); !errors.Is(err, ErrUpstream) || f2.calls != 0 {
		t.Fatalf("bad model name accepted: %v calls=%d", err, f2.calls)
	}
}

func TestBlockedEmptyAndRateErrors(t *testing.T) {
	type fakeCase struct {
		status int
		raw    string
	}
	cases := map[string]fakeCase{
		"prompt blocked": {raw: `{"promptFeedback":{"blockReason":"SAFETY"}}`},
		"no candidates":  {raw: `{"candidates":[]}`},
		"safety stop":    {raw: `{"candidates":[{"content":{"parts":[{"text":"partial"}]},"finishReason":"SAFETY"}]}`},
		"empty text":     {raw: `{"candidates":[{"content":{"parts":[]},"finishReason":"MAX_TOKENS"}]}`},
		"thought only":   {raw: `{"candidates":[{"content":{"parts":[{"text":"thinking","thought":true}]},"finishReason":"STOP"}]}`},
		"rate limited":   {status: 429, raw: `{"error":{"code":429,"status":"RESOURCE_EXHAUSTED"}}`},
		"bad key":        {status: 400, raw: `{"error":{"code":400}}`},
		"not json":       {raw: `<html>`},
	}
	for name, c := range cases {
		f := &fakeAI{status: c.status, raw: c.raw}
		s := setup(t, f, Config{})
		res, err := s.Ask(context.Background(), "1.1.1.1", Request{Question: "What is 2FA?"})
		if !errors.Is(err, ErrUpstream) || res.Answer != "" {
			t.Errorf("%s: res=%+v err=%v", name, res, err)
		}
	}
	if !strings.Contains(ErrUpstream.Error(), "sterling@thoughtful.co.za") {
		t.Fatalf("error message should point to the contact email")
	}
}

func TestUpstreamError(t *testing.T) {
	f := &fakeAI{status: 500}
	s := setup(t, f, Config{})
	if _, err := s.Ask(context.Background(), "1.1.1.1", Request{Question: "What is 2FA?"}); !errors.Is(err, ErrUpstream) {
		t.Fatalf("expected upstream error, got %v", err)
	}
}

func TestDailySpendingCeiling(t *testing.T) {
	f := &fakeAI{}
	s := setup(t, f, Config{DailyBudgetUSD: 1, IPLimit: 100000})
	worst := s.worstCaseUnits()
	allowed := s.budgetUnits() / worst
	ok := 0
	for i := 0; i < allowed+3; i++ {
		res, err := s.Ask(context.Background(), "1.1.1.1", Request{Question: "What is 2FA?"})
		if err != nil {
			t.Fatal(err)
		}
		if res.Status == StatusOK {
			ok++
		} else if res.Status != StatusDailyLimit {
			t.Fatalf("unexpected status %s", res.Status)
		}
	}
	if ok != allowed {
		t.Fatalf("allowed %d answers, expected %d", ok, allowed)
	}
	if f.calls != allowed {
		t.Fatalf("model called %d times, expected %d", f.calls, allowed)
	}
	if got := s.Status(context.Background()); got != StatusDailyLimit {
		t.Fatalf("status after ceiling = %s", got)
	}
}

func TestZeroBudgetSwitchesOff(t *testing.T) {
	f := &fakeAI{}
	srv := httptest.NewServer(f)
	defer srv.Close()
	s := New(Config{APIKey: "x", BaseURL: srv.URL}, store.NewMemory())
	s.Cfg.DailyBudgetUSD = 0
	res, err := s.Ask(context.Background(), "1.1.1.1", Request{Question: "What is 2FA?"})
	if err != nil || res.Status != StatusDailyLimit || f.calls != 0 {
		t.Fatalf("res=%+v err=%v calls=%d", res, err, f.calls)
	}
	if got := s.Status(context.Background()); got != StatusDailyLimit {
		t.Fatalf("status = %s", got)
	}
}

func TestFixLinkLabels(t *testing.T) {
	cases := map[string]string{
		"See [Specimen](https://signing.co.za/features).":             "See [Features](https://signing.co.za/features).",
		"[API documentation](https://signing.co.za/features)":         "[Features](https://signing.co.za/features)",
		"[How to turn on 2FA](https://signing.co.za/help/enable-2fa)": "[How to turn on 2FA](https://signing.co.za/help/enable-2fa)",
		"[Roles explained](/help/roles)":                              "[Roles explained](/help/roles)",
		"[Sign Up](https://signing.co.za/signup)":                     "[Sign Up](https://signing.co.za/signup)",
		"[Inscription](https://signing.co.za/signup)":                 "[Inscription](https://signing.co.za/signup)",
		"Open [your link](https://signing.co.za/s/abc).":              "Open your link.",
	}
	for in, want := range cases {
		if got := FixLinkLabels(in); got != want {
			t.Errorf("FixLinkLabels(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestDropRepeatedBrackets(t *testing.T) {
	cases := map[string]string{
		"Two-factor authentication (two-factor authentication) means": "Two-factor authentication means",
		"2FA (two-factor authentication) means":                       "2FA (two-factor authentication) means",
		"Initials (the first letters) stay":                           "Initials (the first letters) stay",
	}
	for in, want := range cases {
		if got := DropRepeatedBrackets(in); got != want {
			t.Errorf("DropRepeatedBrackets(%q) = %q, want %q", in, got, want)
		}
	}
}
