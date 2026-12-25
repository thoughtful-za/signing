package ask

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"regexp"
	"strings"
	"time"
	"unicode"
)

// Private usage records for the answers box. One small JSON object per
// question, stored under ask-log/YYYY/MM/DD/ in the private documents bucket.
// A record never holds an IP address, cookie, user, business, email, API key,
// signing code, typed password or the raw question: the question and answer
// are saved only after Redact and MaskTypedSecrets.

const LogPrefix = "ask-log/"

// Record statuses.
const (
	LogAnswered   = "answered"
	LogUnknown    = "didnt_know"
	LogDailyLimit = "daily_limit"
	LogError      = "error"
)

// SAST is South African time (UTC+2, no daylight saving). Days are SAST days.
var SAST = time.FixedZone("SAST", 2*3600)

// LogRecord is one saved question.
type LogRecord struct {
	ID           string  `json:"id"`
	Time         string  `json:"time"` // RFC 3339, SAST
	Question     string  `json:"question"`
	Answer       string  `json:"answer,omitempty"`
	Page         string  `json:"page,omitempty"`
	Language     string  `json:"language,omitempty"`
	Status       string  `json:"status"`
	PossibleBug  bool    `json:"possible_bug"`
	ResponseMS   int64   `json:"response_ms"`
	InputTokens  int     `json:"input_tokens"`
	OutputTokens int     `json:"output_tokens"`
	CostUSD      float64 `json:"cost_usd"`
	Help         string  `json:"help,omitempty"` // "yes" or "no"
	HelpTime     string  `json:"help_time,omitempty"`
	GuideRecipe  string  `json:"guide_recipe,omitempty"`
	GuideMode    string  `json:"guide_mode,omitempty"`
	GuideOutcome string  `json:"guide_outcome,omitempty"`
	GuideStep    string  `json:"guide_step,omitempty"`
	GuideTime    string  `json:"guide_time,omitempty"`
}

// BlobStore is the small part of the platform store the usage log needs.
type BlobStore interface {
	PutLogObject(ctx context.Context, key string, body []byte) error
	GetLogObject(ctx context.Context, key string) ([]byte, error)
}

// Log writes and updates usage records.
type Log struct {
	Blobs BlobStore
	Now   func() time.Time
	// Timeout bounds each save so a slow store never holds up an answer for long.
	Timeout time.Duration
}

func NewLog(b BlobStore) *Log {
	return &Log{Blobs: b, Now: time.Now, Timeout: 1500 * time.Millisecond}
}

var logID = regexp.MustCompile(`^(\d{8})T(\d{6})-([0-9a-f]{16})$`)

// NewLogID returns a random id that also names the record's place in the log.
func NewLogID(t time.Time) string {
	var b [8]byte
	_, _ = rand.Read(b[:])
	return t.In(SAST).Format("20060102T150405") + "-" + hex.EncodeToString(b[:])
}

// LogKey maps a record id to its object key. It rejects anything that is not
// an id made by NewLogID, so a vote can never point at another object.
func LogKey(id string) (string, error) {
	m := logID.FindStringSubmatch(id)
	if m == nil {
		return "", errors.New("invalid id")
	}
	d := m[1]
	return LogPrefix + d[:4] + "/" + d[4:6] + "/" + d[6:8] + "/" + m[2] + "-" + m[3] + ".json", nil
}

// Save writes a new record and returns its id.
func (l *Log) Save(ctx context.Context, rec LogRecord) (string, error) {
	now := l.Now()
	rec.ID = NewLogID(now)
	rec.Time = now.In(SAST).Format(time.RFC3339)
	// MaskTypedSecrets runs only here, on the saved copy, so the answer the
	// visitor sees is never changed.
	q0, qNames := maskTypedNames(Redact(rec.Question))
	a0, aNames := maskTypedNames(Redact(rec.Answer))
	q, qValues := maskTypedSecrets(q0)
	a, aValues := maskTypedSecrets(a0)
	qValues = append(qValues, qNames...)
	aValues = append(aValues, aNames...)
	// A value typed in the question may be repeated in the answer, and back.
	rec.Question = MaskRepeated(q, aValues)
	rec.Answer = MaskRepeated(a, qValues)
	rec.Page = CleanPage(rec.Page)
	key, err := LogKey(rec.ID)
	if err != nil {
		return "", err
	}
	body, err := json.Marshal(rec)
	if err != nil {
		return "", err
	}
	ctx, cancel := context.WithTimeout(ctx, l.Timeout)
	defer cancel()
	if err := l.Blobs.PutLogObject(ctx, key, body); err != nil {
		return "", err
	}
	return rec.ID, nil
}

var (
	ErrNoRecord = errors.New("no such record")
	ErrBadVote  = errors.New("vote must be yes or no")
)

// Vote saves "yes" or "no" on a record. The first vote stays; later votes on
// the same record are ignored, which limits repeat votes.
func (l *Log) Vote(ctx context.Context, id, vote string) error {
	if vote != "yes" && vote != "no" {
		return ErrBadVote
	}
	key, err := LogKey(id)
	if err != nil {
		return ErrNoRecord
	}
	ctx, cancel := context.WithTimeout(ctx, 2*l.Timeout)
	defer cancel()
	body, err := l.Blobs.GetLogObject(ctx, key)
	if err != nil {
		return ErrNoRecord
	}
	var rec LogRecord
	if err := json.Unmarshal(body, &rec); err != nil {
		return ErrNoRecord
	}
	if rec.Help != "" {
		return nil
	}
	rec.Help = vote
	rec.HelpTime = l.Now().In(SAST).Format(time.RFC3339)
	out, err := json.Marshal(rec)
	if err != nil {
		return err
	}
	return l.Blobs.PutLogObject(ctx, key, out)
}

var bugWords = regexp.MustCompile(`(?i)\b(broken|bug|bugs|error|errors|crash|crashed|crashes|fail|fails|failed|failing|failure|stuck|freeze|freezes|frozen|glitch|not working|doesn'?t work|does not work|won'?t work|will not work|can'?t (sign|log ?in|open|upload|save|send|submit|download)|cannot (sign|log ?in|open|upload|save|send|submit|download)|not loading|won'?t load|will not load|blank (page|screen)|wrong|missing|disappearw*|stukkend|werk nie|ayisebenzi|ne fonctionne pas)\b`)

// PossibleBug reports whether the visitor seems to describe something broken.
func PossibleBug(question string) bool { return bugWords.MatchString(question) }

var langWords = map[string][]string{
	"af": {"hoe", "ek", "die", "het", "nie", "wat", "kan", "my", "vir", "om", "teken", "is", "dit", "waar", "asseblief", "julle", "moet", "word"},
	"zu": {"ngi", "kanjani", "yini", "ngabe", "ukuthi", "ngicela", "isayina", "kusayina", "ngoba", "lolu", "lolu", "ngabe", "ngabe", "uma", "ngi", "siza", "ngicela", "yini"},
	"xh": {"njani", "yintoni", "ndicela", "ukuba", "kwaye", "ndinga", "ukusayina", "xa"},
	"fr": {"comment", "je", "le", "la", "les", "est", "pour", "vous", "une", "des", "que", "signer", "puis", "quoi", "bonjour", "merci", "avec", "mon"},
	"en": {"how", "the", "what", "can", "is", "do", "does", "my", "to", "sign", "where", "why", "please", "you", "are", "a", "i", "in", "of", "and"},
}

// GuessLanguage makes a cheap guess from common words. It returns "en", "af",
// "zu", "xh", "fr" or "" when it cannot tell.
func GuessLanguage(q string) string {
	words := strings.FieldsFunc(strings.ToLower(q), func(r rune) bool { return !unicode.IsLetter(r) })
	if len(words) == 0 {
		return ""
	}
	best, bestN := "", 0
	tie := false
	for _, lang := range []string{"en", "af", "zu", "xh", "fr"} {
		n := 0
		for _, w := range words {
			for _, k := range langWords[lang] {
				if w == k {
					n++
					break
				}
			}
		}
		if n > bestN {
			best, bestN, tie = lang, n, false
		} else if n == bestN && n > 0 {
			tie = true
		}
	}
	if tie {
		return ""
	}
	return best
}

// GuideEvent records how a guided run ended on an existing ask-log record.
type GuideEvent struct {
	ID      string `json:"id"`
	Recipe  string `json:"recipe,omitempty"`
	Mode    string `json:"mode,omitempty"`
	Outcome string `json:"outcome"` // finished, stopped, stuck, declined
	Step    string `json:"step,omitempty"`
}

var ErrBadGuideEvent = errors.New("invalid guide outcome")

var reGuideStep = regexp.MustCompile(`^[A-Za-z0-9._:/ -]{0,80}$`)

// RecordGuideEvent saves the outcome of a guided run on an existing record.
func (l *Log) RecordGuideEvent(ctx context.Context, ev GuideEvent) error {
	switch ev.Outcome {
	case "finished", "stopped", "stuck", "declined":
	default:
		return ErrBadGuideEvent
	}
	key, err := LogKey(ev.ID)
	if err != nil {
		return ErrNoRecord
	}
	ctx, cancel := context.WithTimeout(ctx, 2*l.Timeout)
	defer cancel()
	body, err := l.Blobs.GetLogObject(ctx, key)
	if err != nil {
		return ErrNoRecord
	}
	var rec LogRecord
	if err := json.Unmarshal(body, &rec); err != nil {
		return ErrNoRecord
	}
	if ev.Recipe != "" && len(ev.Recipe) <= 50 {
		rec.GuideRecipe = ev.Recipe
	}
	switch ev.Mode {
	case ModeShow, ModeDo, "switched":
		rec.GuideMode = ev.Mode
	}
	rec.GuideOutcome = ev.Outcome
	if reGuideStep.MatchString(ev.Step) {
		rec.GuideStep = ev.Step
	}
	rec.GuideTime = l.Now().In(SAST).Format(time.RFC3339)
	out, err := json.Marshal(rec)
	if err != nil {
		return err
	}
	return l.Blobs.PutLogObject(ctx, key, out)
}
