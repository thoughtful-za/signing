package httpapi

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"strings"

	"github.com/thoughtful-za/signing/internal/security"
	"github.com/thoughtful-za/signing/internal/store"
)

func (s *Server) securityService() *security.Service {
	if s.Security == nil {
		askCfg := askConfigFromEnv()
		s.Security = &security.Service{
			Store:         s.Store,
			Audit:         s.Audit,
			Notify:        s.Notify,
			Business:      s.Business,
			Origin:        s.Cfg.PublicOrigin,
			Secret:        s.Cfg.SessionSecret,
			WhatsAppOn:    s.Cfg.SecurityWhatsApp,
			FallbackImage: s.Cfg.SecurityImageURL,
			AI: security.NewAIService(security.AIConfig{
				APIKey:         askCfg.APIKey,
				Model:          askCfg.Model,
				BaseURL:        askCfg.BaseURL,
				Timeout:        askCfg.Timeout,
				DailyBudgetUSD: askCfg.DailyBudgetUSD,
				InputUSDPerM:   askCfg.InputUSDPerM,
				OutputUSDPerM:  askCfg.OutputUSDPerM,
			}, s.Store),
		}
		if s.Cfg.SecurityQueueURL != "" {
			s.Security.Enqueue = s.enqueueSecurityCheck
		}
	}
	return s.Security
}

func (s *Server) securityRoutes() {
	m := s.Mux
	m.HandleFunc("GET /v1/businesses/{id}/security", s.handleGetSecurity)
	m.HandleFunc("PATCH /v1/businesses/{id}/security", s.handlePatchSecurity)
	m.HandleFunc("GET /v1/businesses/{id}/security/checks", s.handleListSecurityChecks)
	m.HandleFunc("POST /v1/businesses/{id}/security/checks", s.handleSaveSecurityCheck)
	m.HandleFunc("PUT /v1/businesses/{id}/security/checks/{cid}", s.handleSaveSecurityCheck)
	m.HandleFunc("DELETE /v1/businesses/{id}/security/checks/{cid}", s.handleDeleteSecurityCheck)
	m.HandleFunc("GET /v1/businesses/{id}/security/alerts", s.handleListSecurityAlerts)
	m.HandleFunc("GET /v1/alerts/{aid}", s.handleGetSecurityAlert)
	m.HandleFunc("POST /v1/alerts/{aid}/clear", s.handleClearSecurityAlert)
	m.HandleFunc("GET /v1/security/snippets/{token}", s.handleSecuritySnippet)
	m.HandleFunc("POST /v1/hooks/respond", s.handleRespondWebhook)
}

func (s *Server) requireSecurityManager(w http.ResponseWriter, r *http.Request) (store.User, store.Member, store.Business, bool) {
	_, m, b, ok := s.memberOf(w, r, r.PathValue("id"))
	if !ok {
		return store.User{}, store.Member{}, store.Business{}, false
	}
	if strings.HasPrefix(r.Header.Get("Authorization"), "Bearer ") {
		writeErrCode(w, 403, "session_required", "this needs a signed-in session on the Signing.co.za website, not an API key")
		return store.User{}, store.Member{}, store.Business{}, false
	}
	if m.Role != store.RoleAdmin && m.Role != store.RoleManager {
		writeErr(w, 403, "only an Admin or Manager can use Security")
		return store.User{}, store.Member{}, store.Business{}, false
	}
	return store.User{}, m, b, true
}

func (s *Server) handleGetSecurity(w http.ResponseWriter, r *http.Request) {
	_, _, b, ok := s.requireSecurityManager(w, r)
	if !ok {
		return
	}
	st, err := s.securityService().Settings(r.Context(), b.ID)
	if err != nil {
		writeStorageErr(w, err)
		return
	}
	checks, err := s.Store.ListSecurityChecks(r.Context(), b.ID)
	if err != nil {
		writeStorageErr(w, err)
		return
	}
	if checks == nil {
		checks = []store.SecurityCheck{}
	}
	writeJSON(w, 200, map[string]any{"enabled": st.Enabled, "checks": checks, "dailyCap": security.MaxChecksPerDay})
}

func (s *Server) handlePatchSecurity(w http.ResponseWriter, r *http.Request) {
	_, m, _, ok := s.requireSecurityManager(w, r)
	if !ok {
		return
	}
	var in struct {
		Enabled bool `json:"enabled"`
	}
	if err := readJSON(r, &in); err != nil {
		writeErr(w, 400, "invalid request")
		return
	}
	st, err := s.securityService().SetEnabled(r.Context(), m, in.Enabled)
	if err != nil {
		writeOpErr(w, 400, err)
		return
	}
	writeJSON(w, 200, map[string]any{"enabled": st.Enabled})
}

func (s *Server) handleListSecurityChecks(w http.ResponseWriter, r *http.Request) {
	s.handleGetSecurity(w, r)
}

func (s *Server) handleSaveSecurityCheck(w http.ResponseWriter, r *http.Request) {
	_, m, _, ok := s.requireSecurityManager(w, r)
	if !ok {
		return
	}
	var in store.SecurityCheck
	if err := readJSON(r, &in); err != nil {
		writeErr(w, 400, "invalid request")
		return
	}
	if cid := r.PathValue("cid"); cid != "" {
		in.ID = cid
	}
	saved, err := s.securityService().SaveCheck(r.Context(), m, in)
	if err != nil {
		writeOpErr(w, 400, err)
		return
	}
	writeJSON(w, 200, map[string]any{"check": saved})
}

func (s *Server) handleDeleteSecurityCheck(w http.ResponseWriter, r *http.Request) {
	_, m, _, ok := s.requireSecurityManager(w, r)
	if !ok {
		return
	}
	if err := s.securityService().DeleteCheck(r.Context(), m, r.PathValue("cid")); err != nil {
		writeOpErr(w, 400, err)
		return
	}
	writeJSON(w, 200, map[string]any{"ok": true})
}

func (s *Server) handleListSecurityAlerts(w http.ResponseWriter, r *http.Request) {
	_, _, b, ok := s.requireSecurityManager(w, r)
	if !ok {
		return
	}
	list, err := s.Store.ListSecurityAlerts(r.Context(), b.ID)
	if err != nil {
		writeStorageErr(w, err)
		return
	}
	openOnly := r.URL.Query().Get("open") == "1"
	out := []store.SecurityAlert{}
	for _, a := range list {
		if openOnly && a.Status != store.SecurityAlertOpen {
			continue
		}
		out = append(out, a)
	}
	writeJSON(w, 200, map[string]any{"alerts": out})
}

// securityAlertForViewer loads an alert for a signed-in Admin or Manager of
// that alert's business. API keys and sessions still waiting for a 2FA code
// are refused, the same as the other business pages.
func (s *Server) securityAlertForViewer(w http.ResponseWriter, r *http.Request) (store.User, store.Member, store.SecurityAlert, bool) {
	u, sess, key, ok := s.requireUserAllowPending2FA(w, r)
	if !ok {
		return store.User{}, store.Member{}, store.SecurityAlert{}, false
	}
	u, sess, key, ok = s.checkSessionGates(w, u, sess, key, true)
	if !ok {
		return store.User{}, store.Member{}, store.SecurityAlert{}, false
	}
	a, err := s.Store.GetSecurityAlert(r.Context(), r.PathValue("aid"))
	if err != nil {
		writeLookupErr(w, err, 404, "alert not found")
		return store.User{}, store.Member{}, store.SecurityAlert{}, false
	}
	m, _, err := s.Business.Accessible(r.Context(), u, a.BusinessID)
	if err != nil {
		writeErr(w, 403, "only an Admin or Manager of this business can open this alert")
		return store.User{}, store.Member{}, store.SecurityAlert{}, false
	}
	if m.Role != store.RoleAdmin && m.Role != store.RoleManager {
		writeErr(w, 403, "only an Admin or Manager can open this alert")
		return store.User{}, store.Member{}, store.SecurityAlert{}, false
	}
	return u, m, a, true
}

func (s *Server) handleGetSecurityAlert(w http.ResponseWriter, r *http.Request) {
	_, _, a, ok := s.securityAlertForViewer(w, r)
	if !ok {
		return
	}
	svc := s.securityService()
	snippet := ""
	if a.SnippetKey != "" {
		snippet = svc.IssueSnippetURL(r.Context(), a)
	}
	writeJSON(w, 200, map[string]any{"alert": a, "snippetUrl": snippet})
}

func (s *Server) handleClearSecurityAlert(w http.ResponseWriter, r *http.Request) {
	_, m, a, ok := s.securityAlertForViewer(w, r)
	if !ok {
		return
	}
	cleared, err := s.securityService().Clear(r.Context(), m, a.ID)
	if err != nil {
		writeOpErr(w, 400, err)
		return
	}
	writeJSON(w, 200, map[string]any{"alert": cleared})
}

func (s *Server) handleSecuritySnippet(w http.ResponseWriter, r *http.Request) {
	blob, err := s.securityService().OpenSnippet(r.Context(), r.PathValue("token"))
	if err != nil {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "image/jpeg")
	w.Header().Set("Cache-Control", "private, max-age=60")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	_, _ = w.Write(blob.Bytes)
}

func (s *Server) handleRespondWebhook(w http.ResponseWriter, r *http.Request) {
	raw, err := io.ReadAll(io.LimitReader(r.Body, 1<<20))
	if err != nil {
		writeErr(w, 400, "invalid request")
		return
	}
	if !s.verifyRespondSignature(raw, r.Header.Get("X-Webhook-Signature")) {
		writeErr(w, 401, "invalid signature")
		return
	}
	var payload struct {
		EventType string `json:"event_type"`
		Contact   struct {
			Phone string `json:"phone"`
		} `json:"contact"`
		Message struct {
			ChannelID int `json:"channelId"`
			Message   struct {
				Type string `json:"type"`
				Text string `json:"text"`
			} `json:"message"`
		} `json:"message"`
		Channel struct {
			ID int `json:"id"`
		} `json:"channel"`
	}
	if err := json.Unmarshal(raw, &payload); err != nil {
		writeJSON(w, 200, map[string]string{"ok": "ignored"})
		return
	}
	channel := payload.Channel.ID
	if channel == 0 {
		channel = payload.Message.ChannelID
	}
	if channel != 590854 {
		writeJSON(w, 200, map[string]string{"ok": "ignored"})
		return
	}
	if payload.EventType != "" && payload.EventType != "message.received" {
		writeJSON(w, 200, map[string]string{"ok": "ignored"})
		return
	}
	_ = s.securityService().HandleIncomingWhatsApp(r.Context(), payload.Contact.Phone, payload.Message.Message.Text)
	writeJSON(w, 200, map[string]string{"ok": "true"})
}

func (s *Server) verifyRespondSignature(raw []byte, got string) bool {
	secret := s.Cfg.RespondWebhookKey
	if secret == "" || got == "" {
		return false
	}
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write(raw)
	want := base64.StdEncoding.EncodeToString(mac.Sum(nil))
	if hmac.Equal([]byte(want), []byte(got)) {
		return true
	}
	// Respond.io signs JSON.stringify(parsed body). Accept that form too.
	var parsed any
	if json.Unmarshal(raw, &parsed) == nil {
		compact, err := json.Marshal(parsed)
		if err == nil {
			mac = hmac.New(sha256.New, []byte(secret))
			mac.Write(compact)
			want = base64.StdEncoding.EncodeToString(mac.Sum(nil))
			return hmac.Equal([]byte(want), []byte(got))
		}
	}
	return false
}

func (s *Server) enqueueSecurityCheck(ctx context.Context, businessID, packageID, actorID string) error {
	if s.SecurityQueue == nil {
		return errString("no queue")
	}
	return s.SecurityQueue(ctx, businessID, packageID, actorID)
}

// RunSecurityCheck is used by the SQS worker.
func (s *Server) RunSecurityCheck(ctx context.Context, businessID, packageID, actorID string) error {
	return s.securityService().RunCheck(ctx, businessID, packageID, actorID)
}
