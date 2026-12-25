package ask

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"
)

type memBlobs struct {
	m    map[string][]byte
	fail bool
	slow bool
}

func (b *memBlobs) PutLogObject(ctx context.Context, key string, body []byte) error {
	if b.slow {
		<-ctx.Done()
		return ctx.Err()
	}
	if b.fail {
		return errors.New("storage down")
	}
	if b.m == nil {
		b.m = map[string][]byte{}
	}
	b.m[key] = append([]byte(nil), body...)
	return nil
}

func (b *memBlobs) GetLogObject(ctx context.Context, key string) ([]byte, error) {
	v, ok := b.m[key]
	if !ok {
		return nil, errors.New("missing")
	}
	return v, nil
}

func TestLogKeyAndSave(t *testing.T) {
	b := &memBlobs{}
	l := NewLog(b)
	l.Now = func() time.Time { return time.Date(2026, 12, 25, 23, 30, 0, 0, time.UTC) } // 01:30 SAST on 26 Dec
	id, err := l.Save(context.Background(), LogRecord{Question: "How do I sign?", Answer: "Open the link.", Page: "/features?x=1", Status: LogAnswered})
	if err != nil {
		t.Fatal(err)
	}
	key, err := LogKey(id)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(key, "ask-log/2026/12/26/013000-") {
		t.Fatalf("key should use the SAST day: %s", key)
	}
	var rec LogRecord
	if err := json.Unmarshal(b.m[key], &rec); err != nil {
		t.Fatal(err)
	}
	if rec.ID != id || rec.Page != "/features" || !strings.HasSuffix(rec.Time, "+02:00") {
		t.Fatalf("bad record: %+v", rec)
	}
	for _, bad := range []string{"", "../x", "20261225T150405-xyz", "businesses/abc", "20261225T150405-0123456789abcdef/../../a"} {
		if _, err := LogKey(bad); err == nil {
			t.Fatalf("accepted bad id %q", bad)
		}
	}
}

func TestSavedRecordNeverHoldsPrivateDetails(t *testing.T) {
	b := &memBlobs{}
	l := NewLog(b)
	q := "My email is jane.doe@example.com, phone +27 82 123 4567 or 082.123.4567, ID 9001015009087, " +
		"card 4111 1111 1111 1111, my code is 482913, recovery 1a2b3c4d, key sk_live_abc123XYZ, " +
		"link https://signing.co.za/s/Ab3dEf6hIj9k and preview https://signing.co.za/p/Zx9Yw8Vu7Ts6Rq and code Qw8Er7Ty6Ui5"
	id, err := l.Save(context.Background(), LogRecord{Question: q, Answer: "We sent it to jane.doe@example.com from https://signing.co.za/s/Ab3dEf6hIj9k", Page: "/s/Ab3dEf6hIj9k", Status: LogAnswered})
	if err != nil {
		t.Fatal(err)
	}
	key, _ := LogKey(id)
	saved := string(b.m[key])
	for _, secret := range []string{"jane.doe", "example.com", "123 4567", "123.4567", "9001015009087", "4111", "482913", "1a2b3c4d", "sk_live_abc123XYZ", "Ab3dEf6hIj9k", "Zx9Yw8Vu7Ts6Rq", "Qw8Er7Ty6Ui5"} {
		if strings.Contains(saved, secret) {
			t.Errorf("saved record contains %q: %s", secret, saved)
		}
	}
	// Ordinary words and numbers stay readable.
	if got := Redact("How do I sign in 2026 after 30 days?"); got != "How do I sign in 2026 after 30 days?" {
		t.Errorf("ordinary text changed: %s", got)
	}
	if CleanPage("/p/Zx9Yw8Vu7Ts6Rq") != "/p/" {
		t.Errorf("preview page not cleaned")
	}
}

func TestVoteOnceAndOnlyYesNo(t *testing.T) {
	b := &memBlobs{}
	l := NewLog(b)
	id, _ := l.Save(context.Background(), LogRecord{Question: "q", Status: LogAnswered})
	if err := l.Vote(context.Background(), id, "maybe"); !errors.Is(err, ErrBadVote) {
		t.Fatalf("expected bad vote, got %v", err)
	}
	if err := l.Vote(context.Background(), id, "no"); err != nil {
		t.Fatal(err)
	}
	if err := l.Vote(context.Background(), id, "yes"); err != nil {
		t.Fatal(err)
	}
	key, _ := LogKey(id)
	var rec LogRecord
	_ = json.Unmarshal(b.m[key], &rec)
	if rec.Help != "no" || rec.HelpTime == "" {
		t.Fatalf("first vote should stay: %+v", rec)
	}
	if err := l.Vote(context.Background(), "20261225T150405-0123456789abcdef", "yes"); !errors.Is(err, ErrNoRecord) {
		t.Fatalf("expected no record, got %v", err)
	}
}

func TestSlowStoreTimesOut(t *testing.T) {
	l := NewLog(&memBlobs{slow: true})
	l.Timeout = 50 * time.Millisecond
	start := time.Now()
	if _, err := l.Save(context.Background(), LogRecord{Question: "q"}); err == nil {
		t.Fatal("expected timeout error")
	}
	if time.Since(start) > time.Second {
		t.Fatal("save waited too long")
	}
}

func TestLanguageAndBug(t *testing.T) {
	cases := map[string]string{
		"How do I turn on 2FA?":               "en",
		"Hoe skakel ek 2FA aan?":              "af",
		"Comment puis-je signer le document?": "fr",
	}
	for q, want := range cases {
		if got := GuessLanguage(q); got != want {
			t.Errorf("%q: got %q want %q", q, got, want)
		}
	}
	if !PossibleBug("The signing page is broken and won't load") || PossibleBug("How do I send a document?") {
		t.Error("bug flag wrong")
	}
}

func TestSplitModelJSON(t *testing.T) {
	if a, k, _ := splitModelJSON(`{"answer":"Hello","known":false}`); a != "Hello" || k {
		t.Errorf("got %q %v", a, k)
	}
	if a, k, _ := splitModelJSON("Plain answer"); a != "Plain answer" || !k {
		t.Errorf("plain: got %q %v", a, k)
	}
}

func TestRedactKeepsPageNames(t *testing.T) {
	in := "Read more at [How to turn on 2FA](https://signing.co.za/help/enable-2fa)."
	if got := Redact(in); got != in {
		t.Errorf("page name redacted: %s", got)
	}
	if got := Redact("code Ab3dEf6hIj9k"); strings.Contains(got, "Ab3dEf6hIj9k") {
		t.Errorf("bare signing code kept: %s", got)
	}
}
