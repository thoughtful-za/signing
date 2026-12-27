package httpapi

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/thoughtful-za/signing/internal/clients"
	"github.com/thoughtful-za/signing/internal/store"
)

func (s *Server) clientsService() *clients.Service {
	if s.Clients == nil {
		askCfg := askConfigFromEnv()
		aiSvc := clients.NewAIService(clients.AIConfig{
			APIKey:         askCfg.APIKey,
			Model:          askCfg.Model,
			BaseURL:        askCfg.BaseURL,
			Timeout:        askCfg.Timeout,
			DailyBudgetUSD: askCfg.DailyBudgetUSD,
			InputUSDPerM:   askCfg.InputUSDPerM,
			OutputUSDPerM:  askCfg.OutputUSDPerM,
		}, s.Store)
		s.Clients = &clients.Service{
			Store:             s.Store,
			AI:                aiSvc,
			SuppressionSecret: s.Cfg.SessionSecret,
		}
	}
	return s.Clients
}

func (s *Server) clientRoutes() {
	m := s.Mux
	m.HandleFunc("GET /v1/businesses/{id}/clients", s.handleListClients)
	m.HandleFunc("POST /v1/businesses/{id}/clients", s.handleCreateClient)
	m.HandleFunc("POST /v1/businesses/{id}/clients/sync", s.handleSyncClients)
	m.HandleFunc("GET /v1/businesses/{id}/clients/suggestions", s.handleClientSuggestions)
	m.HandleFunc("GET /v1/businesses/{id}/clients/tidy-report", s.handleClientTidyReport)
	m.HandleFunc("POST /v1/businesses/{id}/clients/tidy/undo", s.handleUndoClientTidy)
	m.HandleFunc("GET /v1/businesses/{id}/clients/ai-organize", s.handleGetClientsAIOrganize)
	m.HandleFunc("PATCH /v1/businesses/{id}/clients/ai-organize", s.handlePatchClientsAIOrganize)
	m.HandleFunc("GET /v1/businesses/{id}/clients/organize", s.handleClientsOrganize)
	m.HandleFunc("GET /v1/businesses/{id}/clients/{clientId}", s.handleGetClient)
	m.HandleFunc("PATCH /v1/businesses/{id}/clients/{clientId}", s.handleUpdateClient)
	m.HandleFunc("POST /v1/businesses/{id}/clients/{clientId}/reveal", s.handleRevealClientField)
	m.HandleFunc("POST /v1/businesses/{id}/clients/{clientId}/merge", s.handleMergeClients)
	m.HandleFunc("POST /v1/businesses/{id}/clients/{clientId}/undo-merge", s.handleUndoMergeClients)
	m.HandleFunc("GET /v1/businesses/{id}/clients/{clientId}/export", s.handleExportClient)
	m.HandleFunc("POST /v1/businesses/{id}/clients/{clientId}/hide", s.handleHideClient)
	m.HandleFunc("POST /v1/businesses/{id}/clients/{clientId}/undelete", s.handleUndeleteClient)
	m.HandleFunc("DELETE /v1/businesses/{id}/clients/{clientId}", s.handleRemoveClient)
}

func (s *Server) syncPackageToClients(ctx context.Context, p store.Package) {
	if p.BusinessID == "" || p.ID == "" {
		return
	}
	tmpls, _ := s.Store.ListTemplates(ctx, p.BusinessID)
	_, _ = s.clientsService().GatherFromPackage(ctx, p, tmpls, nil)
}

func writeClientErr(w http.ResponseWriter, err error) {
	switch {
	case store.IsUnavailable(err):
		writeStorageErr(w, err)
	case errors.Is(err, clients.ErrForbidden):
		writeErr(w, 403, err.Error())
	case errors.Is(err, clients.ErrNotFound):
		writeErr(w, 404, err.Error())
	case errors.Is(err, clients.ErrBadInput):
		writeErr(w, 400, err.Error())
	default:
		writeErr(w, 400, err.Error())
	}
}

func (s *Server) handleListClients(w http.ResponseWriter, r *http.Request) {
	_, m, _, ok := s.memberOf(w, r, r.PathValue("id"))
	if !ok {
		return
	}
	q := r.URL.Query()
	limit, _ := strconv.Atoi(q.Get("limit"))
	res, err := s.clientsService().List(r.Context(), m, clients.ListQuery{
		Q:      q.Get("q"),
		Status: q.Get("status"),
		Kind:   q.Get("kind"),
		Tag:    q.Get("tag"),
		Limit:  limit,
		Cursor: q.Get("cursor"),
		UseAI:  q.Get("ai") == "1" || strings.EqualFold(q.Get("ai"), "true"),
	})
	if err != nil {
		writeClientErr(w, err)
		return
	}
	writeJSON(w, 200, res)
}

func (s *Server) handleCreateClient(w http.ResponseWriter, r *http.Request) {
	_, m, _, ok := s.memberOf(w, r, r.PathValue("id"))
	if !ok {
		return
	}
	var in clients.CreateInput
	if err := readJSON(r, &in); err != nil {
		writeErr(w, 400, "invalid request")
		return
	}
	c, err := s.clientsService().Create(r.Context(), m, in)
	if err != nil {
		writeClientErr(w, err)
		return
	}
	writeJSON(w, 200, map[string]any{"client": c})
}

func (s *Server) handleSyncClients(w http.ResponseWriter, r *http.Request) {
	_, m, _, ok := s.memberOf(w, r, r.PathValue("id"))
	if !ok {
		return
	}
	var in struct {
		Offset int `json:"offset"`
		Limit  int `json:"limit"`
	}
	_ = readJSON(r, &in)
	res, err := s.clientsService().SyncPackagesBatch(r.Context(), m.BusinessID, in.Offset, in.Limit)
	if err != nil {
		writeClientErr(w, err)
		return
	}
	writeJSON(w, 200, res)
}

func (s *Server) handleClientSuggestions(w http.ResponseWriter, r *http.Request) {
	_, m, _, ok := s.memberOf(w, r, r.PathValue("id"))
	if !ok {
		return
	}
	useAI := r.URL.Query().Get("ai") == "1" || strings.EqualFold(r.URL.Query().Get("ai"), "true")
	res, err := s.clientsService().Suggestions(r.Context(), m, useAI)
	if err != nil {
		writeClientErr(w, err)
		return
	}
	writeJSON(w, 200, res)
}

func (s *Server) handleGetClient(w http.ResponseWriter, r *http.Request) {
	_, m, _, ok := s.memberOf(w, r, r.PathValue("id"))
	if !ok {
		return
	}
	res, err := s.clientsService().Get(r.Context(), m, r.PathValue("clientId"))
	if err != nil {
		writeClientErr(w, err)
		return
	}
	writeJSON(w, 200, res)
}

func (s *Server) handleUpdateClient(w http.ResponseWriter, r *http.Request) {
	_, m, _, ok := s.memberOf(w, r, r.PathValue("id"))
	if !ok {
		return
	}
	var in clients.UpdateInput
	if err := readJSON(r, &in); err != nil {
		writeErr(w, 400, "invalid request")
		return
	}
	c, err := s.clientsService().Update(r.Context(), m, r.PathValue("clientId"), in)
	if err != nil {
		writeClientErr(w, err)
		return
	}
	writeJSON(w, 200, map[string]any{"client": c})
}

func (s *Server) handleRevealClientField(w http.ResponseWriter, r *http.Request) {
	_, m, _, ok := s.memberOf(w, r, r.PathValue("id"))
	if !ok {
		return
	}
	var in struct {
		FieldID string `json:"fieldId"`
	}
	if err := readJSON(r, &in); err != nil || strings.TrimSpace(in.FieldID) == "" {
		writeErr(w, 400, "fieldId is required")
		return
	}
	label, val, err := s.clientsService().RevealField(r.Context(), m, r.PathValue("clientId"), in.FieldID)
	if err != nil {
		writeClientErr(w, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, 200, map[string]string{"fieldId": in.FieldID, "label": label, "value": val})
}

func (s *Server) handleMergeClients(w http.ResponseWriter, r *http.Request) {
	_, m, _, ok := s.memberOf(w, r, r.PathValue("id"))
	if !ok {
		return
	}
	var in struct {
		SourceClientID string `json:"sourceClientId"`
	}
	if err := readJSON(r, &in); err != nil || strings.TrimSpace(in.SourceClientID) == "" {
		writeErr(w, 400, "sourceClientId is required")
		return
	}
	merged, snap, err := s.clientsService().Merge(r.Context(), m, r.PathValue("clientId"), in.SourceClientID)
	if err != nil {
		writeClientErr(w, err)
		return
	}
	writeJSON(w, 200, map[string]any{"client": merged, "mergeId": snap.ID})
}

func (s *Server) handleUndoMergeClients(w http.ResponseWriter, r *http.Request) {
	_, m, _, ok := s.memberOf(w, r, r.PathValue("id"))
	if !ok {
		return
	}
	var in struct {
		MergeID string `json:"mergeId"`
	}
	if err := readJSON(r, &in); err != nil || strings.TrimSpace(in.MergeID) == "" {
		writeErr(w, 400, "mergeId is required")
		return
	}
	target, source, err := s.clientsService().UndoMerge(r.Context(), m, r.PathValue("clientId"), in.MergeID)
	if err != nil {
		writeClientErr(w, err)
		return
	}
	writeJSON(w, 200, map[string]any{"client": target, "restoredClient": source})
}

func (s *Server) handleExportClient(w http.ResponseWriter, r *http.Request) {
	_, m, _, ok := s.memberOf(w, r, r.PathValue("id"))
	if !ok {
		return
	}
	payload, err := s.clientsService().Export(r.Context(), m, r.PathValue("clientId"))
	if err != nil {
		writeClientErr(w, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Disposition", `attachment; filename="client-`+r.PathValue("clientId")+`-export.json"`)
	writeJSON(w, 200, payload)
}

func (s *Server) handleRemoveClient(w http.ResponseWriter, r *http.Request) {
	_, m, _, ok := s.memberOf(w, r, r.PathValue("id"))
	if !ok {
		return
	}
	if err := s.clientsService().Remove(r.Context(), m, r.PathValue("clientId")); err != nil {
		writeClientErr(w, err)
		return
	}
	writeJSON(w, 200, map[string]bool{"ok": true})
}

func (s *Server) handleHideClient(w http.ResponseWriter, r *http.Request) {
	_, m, _, ok := s.memberOf(w, r, r.PathValue("id"))
	if !ok {
		return
	}
	c, err := s.clientsService().Hide(r.Context(), m, r.PathValue("clientId"))
	if err != nil {
		writeClientErr(w, err)
		return
	}
	writeJSON(w, 200, map[string]any{"client": c})
}

func (s *Server) handleUndeleteClient(w http.ResponseWriter, r *http.Request) {
	_, m, _, ok := s.memberOf(w, r, r.PathValue("id"))
	if !ok {
		return
	}
	c, err := s.clientsService().Undelete(r.Context(), m, r.PathValue("clientId"))
	if err != nil {
		writeClientErr(w, err)
		return
	}
	writeJSON(w, 200, map[string]any{"client": c})
}

func (s *Server) handleClientTidyReport(w http.ResponseWriter, r *http.Request) {
	_, m, _, ok := s.memberOf(w, r, r.PathValue("id"))
	if !ok {
		return
	}
	rep, err := s.clientsService().GetWeeklyTidyReport(r.Context(), m)
	if err != nil {
		writeClientErr(w, err)
		return
	}
	writeJSON(w, 200, map[string]any{"report": rep})
}

func (s *Server) handleGetClientsAIOrganize(w http.ResponseWriter, r *http.Request) {
	_, m, _, ok := s.memberOf(w, r, r.PathValue("id"))
	if !ok {
		return
	}
	view, err := s.clientsService().GetClientsAIConsent(r.Context(), m)
	if err != nil {
		writeClientErr(w, err)
		return
	}
	writeJSON(w, 200, view)
}

func (s *Server) handlePatchClientsAIOrganize(w http.ResponseWriter, r *http.Request) {
	u, _, _, ok := s.requireUser(w, r, true)
	if !ok {
		return
	}
	bizID := r.PathValue("id")
	m, _, err := s.Business.Accessible(r.Context(), u, bizID)
	if err != nil {
		writeBizErr(w, 403, err)
		return
	}
	var in struct {
		Enabled             bool `json:"enabled"`
		ConfirmedPermission bool `json:"confirmedPermission"`
	}
	if err := readJSON(r, &in); err != nil {
		writeErr(w, 400, "invalid request")
		return
	}
	view, err := s.clientsService().SetClientsAIConsent(r.Context(), m, in.Enabled, in.ConfirmedPermission)
	if err != nil {
		writeClientErr(w, err)
		return
	}
	writeJSON(w, 200, view)
}

func (s *Server) handleClientsOrganize(w http.ResponseWriter, r *http.Request) {
	_, m, _, ok := s.memberOf(w, r, r.PathValue("id"))
	if !ok {
		return
	}
	res, err := s.clientsService().Organize(r.Context(), m)
	if err != nil {
		writeClientErr(w, err)
		return
	}
	writeJSON(w, 200, res)
}

func (s *Server) handleUndoClientTidy(w http.ResponseWriter, r *http.Request) {
	_, m, _, ok := s.memberOf(w, r, r.PathValue("id"))
	if !ok {
		return
	}
	var in struct {
		ChangeID string `json:"changeId"`
	}
	if err := readJSON(r, &in); err != nil || strings.TrimSpace(in.ChangeID) == "" {
		writeErr(w, 400, "changeId is required")
		return
	}
	c, err := s.clientsService().UndoTidyChange(r.Context(), m, in.ChangeID)
	if err != nil {
		writeClientErr(w, err)
		return
	}
	writeJSON(w, 200, map[string]any{"client": c})
}
