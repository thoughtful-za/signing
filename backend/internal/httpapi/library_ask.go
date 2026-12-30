package httpapi

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"regexp"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/thoughtful-za/signing/internal/ask"
	"github.com/thoughtful-za/signing/internal/store"
)

var (
	libURLRE   = regexp.MustCompile(`https?://[^s<>"]+`)
	libEmailRE = regexp.MustCompile(`(?i)[a-z0-9._%+-]+@[a-z0-9.-]+.[a-z]{2,}`)
)

type libSuggestion struct {
	Name       string `json:"name"`
	Category   string `json:"category"`
	Handle     string `json:"handle"`
	ArticleURL string `json:"articleUrl"`
	DocURL     string `json:"docUrl"`
	Summary    string `json:"summary,omitempty"`
}

func scoreTemplateMatch(query string, t store.Template) int {
	q := strings.ToLower(strings.TrimSpace(query))
	if q == "" {
		return 0
	}
	words := strings.FieldsFunc(q, func(r rune) bool {
		return !((r >= 'a' && r <= 'z') || (r >= '0' && r <= '9'))
	})
	hay := strings.ToLower(t.Name + " " + t.Category + " " + t.Handle + " " + t.Summary)
	score := 0
	if strings.Contains(strings.ToLower(t.Name), q) {
		score += 10
	}
	stop := map[string]bool{
		"a": true, "an": true, "the": true, "for": true, "of": true, "to": true,
		"and": true, "or": true, "in": true, "on": true, "with": true, "i": true,
		"need": true, "want": true, "please": true, "template": true, "agreement": true,
		"contract": true, "form": true, "south": true, "africa": true, "african": true,
	}
	for _, w := range words {
		if len(w) < 3 || stop[w] {
			continue
		}
		if strings.Contains(strings.ToLower(t.Name), w) {
			score += 5
		} else if strings.Contains(hay, w) {
			score += 2
		}
	}
	return score
}

// handlePublicLibAsk powers the Helper AI box on /lib ("Get the answers now").
// It applies IP rate limits and the Gemini daily cap, suggests the closest
// existing templates first, and records new template requests (text, URL,
// optional email, page, time, hashed IP) alongside feature requests.
// It NEVER auto-publishes anything and NEVER fetches a visitor's URL.
func (s *Server) handlePublicLibAsk(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Question string `json:"question"`
		Page     string `json:"page"`
		Email    string `json:"email"`
		Previous string `json:"previous"`
	}
	if err := readJSON(r, &in); err != nil {
		writeErr(w, 400, "invalid request")
		return
	}
	q := strings.TrimSpace(in.Question)
	if q == "" {
		writeErr(w, 400, "Please type what template you are looking for.")
		return
	}
	if utf8.RuneCountInString(q) > 500 {
		q = string([]rune(q)[:500])
	}

	// Reuse existing IP rate limit pattern (10 per 10 minutes per IP).
	ip := clientIP(r)
	if _, err := s.Store.IncrRate(r.Context(), "lib-ask:"+ip, 10*time.Minute, 10); err != nil {
		writeErr(w, 429, "Too many questions right now. Please try again in a few minutes.")
		return
	}

	// Load current published public library templates from Thought (Pty) Ltd.
	var catalog []store.Template
	if rec, _, _, err := s.resolveBusinessHandle(r.Context(), "thought"); err == nil {
		if all, err := s.Store.ListTemplates(r.Context(), rec.BusinessID); err == nil {
			for _, t := range all {
				if !t.Archived && t.IsPublished() && t.PublicProfile && t.Handle != "" {
					catalog = append(catalog, t)
				}
			}
		}
	}

	type scored struct {
		t store.Template
		s int
	}
	var ranked []scored
	for _, t := range catalog {
		if sc := scoreTemplateMatch(q, t); sc >= 4 {
			ranked = append(ranked, scored{t: t, s: sc})
		}
	}
	sort.Slice(ranked, func(i, j int) bool {
		if ranked[i].s != ranked[j].s {
			return ranked[i].s > ranked[j].s
		}
		return ranked[i].t.Name < ranked[j].t.Name
	})
	if len(ranked) > 3 {
		ranked = ranked[:3]
	}

	suggestions := make([]libSuggestion, 0, len(ranked))
	for _, rnk := range ranked {
		cat := rnk.t.Category
		if cat == "" {
			cat = "business"
		}
		suggestions = append(suggestions, libSuggestion{
			Name:       rnk.t.Name,
			Category:   cat,
			Handle:     rnk.t.Handle,
			ArticleURL: "/lib/" + cat + "/" + rnk.t.Handle,
			DocURL:     "/doc/thought/" + rnk.t.Handle,
			Summary:    rnk.t.Summary,
		})
	}

	foundURL := libURLRE.FindString(q)
	foundEmail := strings.TrimSpace(in.Email)
	if foundEmail == "" {
		foundEmail = libEmailRE.FindString(q)
	}
	ipHashBytes := sha256.Sum256([]byte("lib-req:" + ip))
	ipHash := hex.EncodeToString(ipHashBytes[:8])
	page := strings.TrimSpace(in.Page)
	if page == "" {
		page = "/lib"
	}

	// If the visitor just replied with an email after a previous request, record it with the previous request.
	isEmailFollowup := foundEmail != "" && strings.TrimSpace(in.Previous) != "" && len(strings.Fields(q)) <= 4
	recorded := false

	// Record as a template request when nothing closely fits, or when visitor pasted a source URL, or when giving notify email.
	if len(suggestions) == 0 || foundURL != "" || isEmailFollowup {
		reqText := q
		if isEmailFollowup {
			reqText = strings.TrimSpace(in.Previous)
		}
		// Build a concise summary for feature-requests snapshot.
		summary := reqText
		if foundURL != "" && !strings.Contains(summary, foundURL) {
			summary += " | url: " + foundURL
		}
		if frs, ok := s.Store.(store.TemplateRequestStore); ok {
			// Record structured detail in Answer field (URL, optional email, page, hashed IP)
			// while keeping Summary clean for grouping.
			detailParts := []string{"page=" + page, "ip=" + ipHash}
			if foundURL != "" {
				detailParts = append(detailParts, "url="+foundURL)
			}
			if foundEmail != "" {
				detailParts = append(detailParts, "notify="+foundEmail)
			}
			_ = frs.RecordFeatureRequestWithNote(r.Context(), "library-template-request", summary, strings.Join(detailParts, " | "), time.Now().UTC())
			recorded = true
		}
	}

	// Build a helpful, concise, honest answer. Use Gemini if configured and within daily cap,
	// otherwise fall back to a crisp deterministic reply.
	answer := s.buildLibAskAnswer(r.Context(), q, suggestions, recorded, isEmailFollowup, foundURL, foundEmail)

	writeJSON(w, 200, map[string]any{
		"answer":      answer,
		"suggestions": suggestions,
		"recorded":    recorded,
		"needsEmail":  recorded && foundEmail == "",
	})
}

func (s *Server) buildLibAskAnswer(ctx context.Context, q string, suggestions []libSuggestion, recorded, isEmailFollowup bool, foundURL, foundEmail string) string {
	if isEmailFollowup {
		return "Thanks, I have added " + foundEmail + " to your template request so we can let you know if we add it to the library."
	}
	if len(suggestions) > 0 && foundURL == "" {
		var names []string
		for _, sg := range suggestions {
			names = append(names, sg.Name)
		}
		return "Here are the closest templates already in the library: " + strings.Join(names, ", ") + ". Open any of them below to preview and copy into your business. If none of these fit, tell me what is missing and I will add it as a template request."
	}
	// Try Gemini within daily cap for a friendly plain-English reply (never fetching URLs).
	if reply := s.tryGeminiLibReply(ctx, q, suggestions, foundURL, foundEmail); reply != "" {
		return reply
	}
	if foundEmail != "" {
		return "I have added your template request to our team list, along with " + foundEmail + " so we can notify you when it is ready."
	}
	if foundURL != "" {
		return "Thanks for sharing that link. I have added it to our template request list for our team to review and check the licence before converting it. If you would like an email when we add it, just reply here with your email address (optional)."
	}
	return "We do not have an exact match for that yet, so I have added it as a template request for our team. If you would like us to notify you when it is added, just type your email address here (optional)."
}

func (s *Server) tryGeminiLibReply(ctx context.Context, q string, suggestions []libSuggestion, foundURL, foundEmail string) string {
	apiKey := strings.TrimSpace(os.Getenv("ASK_GEMINI_API_KEY"))
	if apiKey == "" {
		apiKey = strings.TrimSpace(os.Getenv("GEMINI_API_KEY"))
	}
	if apiKey == "" {
		return ""
	}
	// Respect daily Gemini call cap per day using IncrRate.
	dayKey := "lib-ask-gemini:" + time.Now().UTC().Format("2006-01-02")
	if _, err := s.Store.IncrRate(ctx, dayKey, 24*time.Hour, 250); err != nil {
		return ""
	}
	prompt := "You are the Signing.co.za Agreement Library Helper. Answer in 2 short sentences of plain South African English. Never use em dashes. Never promise to auto-publish or fetch a URL. " +
		"The visitor asked: " + q + ". "
	if len(suggestions) > 0 {
		prompt += "Closest existing templates: " + suggestions[0].Name + ". "
	}
	if foundURL != "" {
		prompt += "Their link was logged as a template request for our team to check the licence and review. "
	} else {
		prompt += "Their request was logged as a template request for our team. "
	}
	if foundEmail == "" {
		prompt += "Ask in plain words for an optional email address if they want to be notified when it is added."
	} else {
		prompt += "Confirm their email was saved for notification."
	}

	reqBody, _ := json.Marshal(map[string]any{
		"contents": []map[string]any{
			{"parts": []map[string]string{{"text": prompt}}},
		},
		"generationConfig": map[string]any{
			"maxOutputTokens": 120,
			"temperature":     0.3,
		},
	})
	url := ask.DefaultBaseURL + "/models/" + ask.DefaultModel + ":generateContent?key=" + apiKey
	ctx2, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx2, "POST", url, bytes.NewReader(reqBody))
	if err != nil {
		return ""
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil || resp.StatusCode != 200 {
		if resp != nil {
			_ = resp.Body.Close()
		}
		return ""
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 32<<10))
	var out struct {
		Candidates []struct {
			Content struct {
				Parts []struct {
					Text string `json:"text"`
				} `json:"parts"`
			} `json:"content"`
		} `json:"candidates"`
	}
	if json.Unmarshal(body, &out) == nil && len(out.Candidates) > 0 && len(out.Candidates[0].Content.Parts) > 0 {
		txt := strings.TrimSpace(out.Candidates[0].Content.Parts[0].Text)
		txt = strings.ReplaceAll(txt, "—", " - ")
		return txt
	}
	return ""
}
