package httpapi

import (
	"github.com/thoughtful-za/signing/internal/store"
	"errors"
	"net/http"
	"os"
	"strconv"
	"time"

	"github.com/thoughtful-za/signing/internal/ask"
)

// The answers box ("Get the answers now"). Settings come from the environment:
//
//	SIGNING_GEMINI_API_KEY   Gemini API key. When empty, the box is hidden.
//	ASK_MODEL                Gemini model name. Default gemini-3.5-flash-lite.
//	ASK_GEMINI_BASE_URL      API base. Default https://generativelanguage.googleapis.com/v1beta
//	ASK_TIMEOUT_MS           Model call timeout. Default 15000.
//	ASK_IP_LIMIT             Questions per IP per window. Default 10.
//	ASK_IP_WINDOW_MINUTES    Window length. Default 10.
//	ASK_DAILY_BUDGET_USD     Hard daily spending ceiling in US dollars. Default 2.00. 0 switches the box to the fallback.
//	ASK_INPUT_USD_PER_MTOK   Model input price per million tokens. Default 0.30.
//	ASK_OUTPUT_USD_PER_MTOK  Model output price per million tokens. Default 2.50.
func askConfigFromEnv() ask.Config {
	return ask.Config{
		APIKey:         os.Getenv("SIGNING_GEMINI_API_KEY"),
		Model:          os.Getenv("ASK_MODEL"),
		BaseURL:        os.Getenv("ASK_GEMINI_BASE_URL"),
		Timeout:        time.Duration(envInt("ASK_TIMEOUT_MS", 15000)) * time.Millisecond,
		IPLimit:        envInt("ASK_IP_LIMIT", 10),
		IPWindow:       time.Duration(envInt("ASK_IP_WINDOW_MINUTES", 10)) * time.Minute,
		DailyBudgetUSD: envFloat("ASK_DAILY_BUDGET_USD", 2.00),
		InputUSDPerM:   envFloat("ASK_INPUT_USD_PER_MTOK", ask.DefaultInputUSDPerM),
		OutputUSDPerM:  envFloat("ASK_OUTPUT_USD_PER_MTOK", ask.DefaultOutputUSDPerM),
	}
}

func envInt(k string, def int) int {
	if v := os.Getenv(k); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			return n
		}
	}
	return def
}

func envFloat(k string, def float64) float64 {
	if v := os.Getenv(k); v != "" {
		if n, err := strconv.ParseFloat(v, 64); err == nil && n >= 0 {
			return n
		}
	}
	return def
}

func (s *Server) askService() *ask.Service {
	if s.Ask == nil {
		s.Ask = ask.New(askConfigFromEnv(), s.Store)
	}
	return s.Ask
}

// GET /v1/ask tells the browser whether the box can answer.
func (s *Server) handleAskStatus(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, 200, map[string]any{
		"status":  s.askService().Status(r.Context()),
		"contact": "sterling@thoughtful.co.za",
	})
}

// POST /v1/ask answers one question. Works signed out and signed in.
func (s *Server) handleAsk(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	svc := s.askService()
	if !svc.Configured() {
		writeJSON(w, 503, map[string]string{"error": "answers are not available right now", "status": ask.StatusNotConfigured, "contact": "sterling@thoughtful.co.za"})
		return
	}
	var in ask.Request
	if err := readJSON(r, &in); err != nil {
		writeErr(w, 400, "invalid request")
		return
	}
	started := time.Now()
	res, err := svc.Ask(r.Context(), clientIP(r), in)
	switch {
	case errors.Is(err, ask.ErrBadQuestion):
		writeErr(w, 400, err.Error())
		return
	case store.IsUnavailable(err):
		s.saveAskRecord(r.Context(), res, ask.LogError, started)
		writeStorageErr(w, err)
		return
	case errors.Is(err, ask.ErrRateLimited):
		s.saveAskRecord(r.Context(), res, ask.LogError, started)
		w.Header().Set("Retry-After", "600")
		writeErr(w, 429, err.Error())
		return
	}
	if err != nil {
		s.saveAskRecord(r.Context(), res, ask.LogError, started)
		writeErr(w, 502, ask.ErrUpstream.Error())
		return
	}
	if res.Status == ask.StatusDailyLimit {
		s.saveAskRecord(r.Context(), res, ask.LogDailyLimit, started)
		writeJSON(w, 200, map[string]string{"status": ask.StatusDailyLimit, "contact": "sterling@thoughtful.co.za"})
		return
	}
	status := ask.LogAnswered
	if res.Unknown {
		status = ask.LogUnknown
	}
	res.ID = s.saveAskRecord(r.Context(), res, status, started)
	if res.Unmet && res.UnmetSummary != "" {
		_ = s.Store.RecordFeatureRequest(r.Context(), "public-answers", res.UnmetSummary, time.Now())
	}
	writeJSON(w, 200, res)
}
