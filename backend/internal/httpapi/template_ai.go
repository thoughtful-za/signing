package httpapi

import (
	"context"
	"errors"
	"log"
	"net/http"
	"time"

	"encoding/base64"
	"strings"

	"github.com/thoughtful-za/signing/internal/store"
	"github.com/thoughtful-za/signing/internal/templates"
)

func (s *Server) templateAI() *templates.AIService {
	if s.TemplateAI == nil {
		askCfg := askConfigFromEnv()
		s.TemplateAI = templates.NewAIService(templates.AIConfig{
			APIKey:         askCfg.APIKey,
			Model:          askCfg.Model,
			BaseURL:        askCfg.BaseURL,
			Timeout:        askCfg.Timeout,
			DailyBudgetUSD: askCfg.DailyBudgetUSD,
			InputUSDPerM:   askCfg.InputUSDPerM,
			OutputUSDPerM:  askCfg.OutputUSDPerM,
		}, s.Store)
	}
	return s.TemplateAI
}

// POST /v1/businesses/{id}/templates/helper
// Chat with the Helper about the open template. Does not save the template.
func (s *Server) handleTemplateHelper(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	u, m, b, ok := s.memberOf(w, r, r.PathValue("id"))
	if !ok {
		return
	}
	if m.Role != store.RoleAdmin && m.Role != store.RoleManager {
		writeErr(w, 403, "only a Manager or Admin can edit templates")
		return
	}
	var in templates.ChatRequest
	if err := readJSONLimit(r, &in, 6<<20); err != nil {
		writeErr(w, 400, "invalid request")
		return
	}
	if tid := strings.TrimSpace(in.TemplateID); tid != "" {
		t, err := s.Store.GetTemplate(r.Context(), m.BusinessID, tid)
		if err != nil {
			writeLookupErr(w, err, 404, "template not found")
			return
		}
		if t.IsPublished() {
			writeErr(w, 400, store.PublishedEditError)
			return
		}
	}
	if strings.TrimSpace(in.UploadID) != "" && !validImportUploadID(strings.TrimSpace(in.UploadID)) {
		writeErr(w, 400, "that attached file could not be read")
		return
	}
	if strings.TrimSpace(in.UploadID) != "" {
		up, err := s.Store.GetImportUpload(r.Context(), r.PathValue("id"), strings.TrimSpace(in.UploadID))
		if err != nil || up.UserID != u.ID || up.BusinessID != r.PathValue("id") {
			writeErr(w, 400, "that attached file could not be read")
			return
		}
		if time.Now().After(up.ExpiresAt) {
			s.dropImportUpload(r, up)
			writeErr(w, 400, "that attached file could not be read")
			return
		}
		_, conv, convErr := s.convertImportUpload(r, up)
		s.dropImportUpload(r, up)
		if convErr != nil {
			in.AttachNote = convErr.Error()
		} else {
			in.AttachHTML = conv.HTML
			if in.FileName == "" {
				in.FileName = up.FileName
			}
			if len(conv.Warnings) > 0 {
				in.AttachNote = strings.Join(conv.Warnings, " ")
			}
		}
		in.UploadID = ""
		in.FileBase64 = ""
	} else if strings.TrimSpace(in.FileBase64) != "" {
		raw, decErr := base64.StdEncoding.DecodeString(strings.TrimSpace(in.FileBase64))
		if decErr != nil {
			writeErr(w, 400, "that attached file could not be read")
			return
		}
		if len(raw) > templates.MaxDirectUploadBytes {
			if len(raw) > templates.MaxUploadBytes {
				writeErr(w, 400, templates.ErrImportSize.Error())
			} else {
				writeErr(w, 400, templates.ErrImportDirect.Error())
			}
			return
		}
		conv, convErr := templates.ConvertUpload(in.FileName, raw)
		if convErr != nil {
			in.AttachNote = convErr.Error()
		} else {
			in.AttachHTML = conv.HTML
			if len(conv.Warnings) > 0 {
				in.AttachNote = strings.Join(conv.Warnings, " ")
			}
		}
		in.FileBase64 = ""
	}
	in.Business = b
	ctx, cancel := context.WithTimeout(r.Context(), 27*time.Second)
	defer cancel()
	res, err := s.templateAI().Chat(ctx, in)
	if err == nil && res.Unmet && res.UnmetSummary != "" {
		_ = s.Store.RecordFeatureRequest(r.Context(), "template-helper", res.UnmetSummary, time.Now())
	}
	switch {
	case errors.Is(err, templates.ErrBadChat), errors.Is(err, templates.ErrDocTooLarge):
		writeErr(w, 400, err.Error())
		return
	}
	if writePlanLimit(w, err) {
		return
	}
	if store.IsUnavailable(err) {
		writeStorageErr(w, err)
		return
	}
	if err != nil {
		log.Printf("template helper: request failed")
		if res.Status == "" {
			res.Status = "error"
			res.Message = "The Helper is temporarily unavailable. Please try again."
		}
		writeJSON(w, 502, res)
		return
	}
	writeJSON(w, 200, res)
}
