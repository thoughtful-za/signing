package httpapi

import (
	"bytes"
	"log"
	"strings"
	"testing"

	"github.com/thoughtful-za/signing/internal/ask"
)

// A typed password is masked in the saved record, the visitor still gets the
// model's answer unchanged, and nothing about it reaches the server log.
func TestAskMasksTypedPasswordOnlyInSavedRecord(t *testing.T) {
	var logs bytes.Buffer
	prev := log.Writer()
	log.SetOutput(&logs)
	defer log.SetOutput(prev)

	answer := "You wrote examplepass1. Open your Profile to change your password."
	srv, s, mem := newAskServerWithStore(t, `{"answer":"`+answer+`","known":true}`)
	csrf, cookies := csrfFor(t, srv.URL)
	res, out := postAsk(t, srv.URL, csrf, cookies, map[string]any{"question": "my password is examplepass1, how do I change it?"})
	id, _ := out["id"].(string)
	if res.StatusCode != 200 || id == "" {
		t.Fatalf("expected answer with record id: %d %v", res.StatusCode, out)
	}
	if out["answer"] != answer {
		t.Fatalf("visitor answer changed: %q", out["answer"])
	}
	rec := savedRecords(t, mem, []string{id})[0]
	if strings.Contains(rec.Question+rec.Answer, "examplepass1") {
		t.Fatalf("saved record holds the password: %+v", rec)
	}
	if !strings.Contains(rec.Question, "[removed]") {
		t.Fatalf("question not masked: %q", rec.Question)
	}

	// Storage failure: the log line must not hold the question.
	s.AskLog = ask.NewLog(failBlobs{})
	res, out = postAsk(t, srv.URL, csrf, cookies, map[string]any{"question": "my password is otherpass2, how do I change it?"})
	if res.StatusCode != 200 {
		t.Fatalf("answer should still be returned: %d %v", res.StatusCode, out)
	}
	if strings.Contains(logs.String(), "examplepass1") || strings.Contains(logs.String(), "otherpass2") || strings.Contains(logs.String(), "how do I change") {
		t.Fatalf("server log holds the question: %s", logs.String())
	}
}
