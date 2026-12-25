package httpapi

import (
	"context"
	"errors"
	"log"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/thoughtful-za/signing/internal/ask"
	"github.com/thoughtful-za/signing/internal/store"
)

// storeBlobs adapts the platform store's document storage (S3 in AWS, memory
// locally) for the private answers-box usage log. Only keys under ask-log/ are
// ever written or read through it.
type storeBlobs struct{ st store.Store }

func askLogKeyOK(key string) bool {
	return strings.HasPrefix(key, ask.LogPrefix) && !strings.Contains(key, "..")
}

func (b storeBlobs) PutLogObject(ctx context.Context, key string, body []byte) error {
	if !askLogKeyOK(key) {
		return errors.New("bad log key")
	}
	return b.st.PutBlob(ctx, store.Blob{Key: key, ContentType: "application/json", Bytes: body})
}

func (b storeBlobs) GetLogObject(ctx context.Context, key string) ([]byte, error) {
	if !askLogKeyOK(key) {
		return nil, errors.New("bad log key")
	}
	bl, err := b.st.GetBlob(ctx, key)
	if err != nil {
		return nil, err
	}
	return bl.Bytes, nil
}

func (s *Server) askLog() *ask.Log {
	if s.AskLog == nil {
		if dir := os.Getenv("ASK_LOG_DIR"); dir != "" && s.Cfg.LocalMode {
			// Local testing only: keep records as files.
			s.AskLog = ask.NewLog(ask.FileBlobs{Dir: dir})
		} else {
			s.AskLog = ask.NewLog(storeBlobs{s.Store})
		}
	}
	return s.AskLog
}

// saveAskRecord saves one private usage record. A failure is logged without
// any question text and never changes the visitor's answer. It returns the
// record id, or "" when nothing was saved.
func (s *Server) saveAskRecord(ctx context.Context, res ask.Result, status string, started time.Time) string {
	if res.Question == "" {
		return ""
	}
	rec := ask.LogRecord{
		Question:     res.Question,
		Answer:       res.Answer,
		Page:         res.Page,
		Language:     ask.GuessLanguage(res.Question),
		Status:       status,
		PossibleBug:  ask.PossibleBug(res.Question),
		ResponseMS:   time.Since(started).Milliseconds(),
		InputTokens:  res.InputTokens,
		OutputTokens: res.OutputTokens,
		CostUSD:      res.CostUSD,
		GuideRecipe:  guideRecipeOf(res),
	}
	id, err := s.askLog().Save(context.WithoutCancel(ctx), rec)
	if err != nil {
		log.Printf("answers box: usage record not saved")
		return ""
	}
	return id
}

type askVote struct {
	ID   string `json:"id"`
	Help string `json:"help"`
}

// POST /v1/ask/feedback saves "Did this help?" (yes or no) on a saved record.
func (s *Server) handleAskFeedback(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	var in askVote
	if err := readJSON(r, &in); err != nil {
		writeErr(w, 400, "invalid request")
		return
	}
	if in.Help != "yes" && in.Help != "no" {
		writeErr(w, 400, "help must be yes or no")
		return
	}
	// Limit repeat votes from one connection. The IP is only a rate key and is never saved.
	if _, err := s.Store.IncrRate(r.Context(), "ask-vote:"+clientIP(r), 10*time.Minute, 30); err != nil {
		if !errors.Is(err, store.ErrConflict) {
			writeStorageErr(w, err)
			return
		}
		w.Header().Set("Retry-After", "600")
		writeErr(w, 429, "too many votes, please wait a few minutes")
		return
	}
	switch err := s.askLog().Vote(r.Context(), in.ID, in.Help); {
	case errors.Is(err, ask.ErrNoRecord):
		writeErr(w, 404, "not found")
	case errors.Is(err, ask.ErrBadVote):
		writeErr(w, 400, "help must be yes or no")
	case err != nil:
		writeErr(w, 503, "could not save your vote")
	default:
		writeJSON(w, 200, map[string]bool{"saved": true})
	}
}

func guideRecipeOf(res ask.Result) string {
	if res.Guide != nil {
		return res.Guide.Recipe
	}
	return ""
}

// POST /v1/ask/guide-event records whether a guided run finished, stopped, got stuck, or was declined.
func (s *Server) handleAskGuideEvent(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	var in ask.GuideEvent
	if err := readJSON(r, &in); err != nil {
		writeErr(w, 400, "invalid request")
		return
	}
	if _, err := s.Store.IncrRate(r.Context(), "ask-guide-ev:"+clientIP(r), 10*time.Minute, 60); err != nil {
		if !errors.Is(err, store.ErrConflict) {
			writeStorageErr(w, err)
			return
		}
		w.Header().Set("Retry-After", "600")
		writeErr(w, 429, "too many updates, please wait a few minutes")
		return
	}
	switch err := s.askLog().RecordGuideEvent(r.Context(), in); {
	case errors.Is(err, ask.ErrNoRecord):
		writeErr(w, 404, "not found")
	case errors.Is(err, ask.ErrBadGuideEvent):
		writeErr(w, 400, err.Error())
	case err != nil:
		writeErr(w, 503, "could not save guide status")
	default:
		writeJSON(w, 200, map[string]bool{"saved": true})
	}
}
