package httpapi

import (
	"encoding/base64"
	"errors"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/thoughtful-za/signing/internal/audit"
	"github.com/thoughtful-za/signing/internal/business"
	"github.com/thoughtful-za/signing/internal/crypto"
	"github.com/thoughtful-za/signing/internal/pdf"
	"github.com/thoughtful-za/signing/internal/store"
)

// Template preview links: a template can be shared as a read-only preview
// that anyone can open without signing in, at https://signing.co.za/p/<token>.
// The link always shows the latest saved version of the template, and it can
// be turned off at any time. Turning it on again makes a new link.

// previewTokenBytes is 24 random bytes (192 bits), well above the 128-bit floor.
const previewTokenBytes = 24

var previewTokenRe = regexp.MustCompile(`^[A-Za-z0-9_-]{32}$`)

func (s *Server) previewStore() (store.TemplatePreviewStore, bool) {
	ps, ok := s.Store.(store.TemplatePreviewStore)
	return ps, ok
}

func newPreviewToken() (string, error) {
	b, err := crypto.RandomBytes(previewTokenBytes)
	if err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

func (s *Server) previewURL(token string) string {
	origin := strings.TrimRight(s.Cfg.PublicOrigin, "/")
	if origin == "" {
		origin = "https://signing.co.za"
	}
	return origin + "/p/" + token
}

// canShareTemplatePreview follows the template permission rules: Admin and
// Manager can use every template, a Filer can use every template that is not
// archived, and a Clerk can use a template only when their job title is in
// its "viewable by" titles. Admin and Manager may also turn off the link of
// an archived template.
func canShareTemplatePreview(m store.Member, t store.Template) bool {
	if m.Role == store.RoleAdmin || m.Role == store.RoleManager {
		return true
	}
	return business.CanUseTemplate(m, t)
}

// previewTemplateFor loads the template in the caller's business and checks
// permission. It writes the error response itself.
func (s *Server) previewTemplateFor(w http.ResponseWriter, r *http.Request) (store.User, store.Member, store.Template, store.TemplatePreviewStore, bool) {
	u, m, _, ok := s.memberOf(w, r, r.PathValue("id"))
	if !ok {
		return u, m, store.Template{}, nil, false
	}
	ps, ok := s.previewStore()
	if !ok {
		writeErr(w, 500, "preview links are not available")
		return u, m, store.Template{}, nil, false
	}
	t, err := s.Store.GetTemplate(r.Context(), m.BusinessID, r.PathValue("tid"))
	if err != nil {
		writeLookupErr(w, err, 404, "template not found")
		return u, m, t, ps, false
	}
	if !canShareTemplatePreview(m, t) {
		writeErr(w, 403, "you cannot share a preview of this template")
		return u, m, t, ps, false
	}
	w.Header().Set("Cache-Control", "no-store")
	return u, m, t, ps, true
}

func previewLinkView(s *Server, t store.Template, l store.TemplatePreviewLink, found bool) map[string]any {
	out := map[string]any{
		"templateId": t.ID,
		"enabled":    false,
		"archived":   t.Archived,
	}
	if found && l.Active && l.Token != "" {
		out["enabled"] = true
		out["token"] = l.Token
		out["url"] = s.previewURL(l.Token)
		out["createdAt"] = l.CreatedAt
	}
	return out
}

func (s *Server) handleGetTemplatePreviewLink(w http.ResponseWriter, r *http.Request) {
	_, _, t, ps, ok := s.previewTemplateFor(w, r)
	if !ok {
		return
	}
	l, err := ps.GetTemplatePreview(r.Context(), t.BusinessID, t.ID)
	if err != nil && !errors.Is(err, store.ErrNotFound) {
		writeErr(w, 500, "could not load the preview link")
		return
	}
	writeJSON(w, 200, map[string]any{"previewLink": previewLinkView(s, t, l, err == nil)})
}

func (s *Server) handleCreateTemplatePreviewLink(w http.ResponseWriter, r *http.Request) {
	u, m, t, ps, ok := s.previewTemplateFor(w, r)
	if !ok {
		return
	}
	if t.Archived {
		writeErr(w, 400, "this template is archived, so it cannot be shared for preview")
		return
	}
	l, err := ps.GetTemplatePreview(r.Context(), t.BusinessID, t.ID)
	if err != nil && !errors.Is(err, store.ErrNotFound) {
		writeErr(w, 500, "could not load the preview link")
		return
	}
	if err == nil && l.Active && l.Token != "" {
		// Already on: return the same link.
		writeJSON(w, 200, map[string]any{"previewLink": previewLinkView(s, t, l, true)})
		return
	}
	token, err := newPreviewToken()
	if err != nil {
		writeErr(w, 500, "could not create the preview link")
		return
	}
	now := time.Now().UTC()
	next := store.TemplatePreviewLink{
		BusinessID: t.BusinessID, TemplateID: t.ID, Token: token, TokenHash: crypto.SHA256Hex(token),
		Active: true, CreatedBy: u.ID, CreatedAt: now, UpdatedAt: now,
	}
	if err := ps.PutTemplatePreview(r.Context(), next); err != nil {
		writeErr(w, 500, "could not create the preview link")
		return
	}
	s.auditPreviewLink(r, u, m, t, "template_preview_link_created")
	writeJSON(w, 200, map[string]any{"previewLink": previewLinkView(s, t, next, true)})
}

func (s *Server) handleTurnOffTemplatePreviewLink(w http.ResponseWriter, r *http.Request) {
	u, m, t, ps, ok := s.previewTemplateFor(w, r)
	if !ok {
		return
	}
	l, err := ps.GetTemplatePreview(r.Context(), t.BusinessID, t.ID)
	if err != nil && !errors.Is(err, store.ErrNotFound) {
		writeErr(w, 500, "could not load the preview link")
		return
	}
	if err == nil && l.Active {
		l.Active = false
		l.UpdatedAt = time.Now().UTC()
		if err := ps.PutTemplatePreview(r.Context(), l); err != nil {
			writeErr(w, 500, "could not turn off the preview link")
			return
		}
		s.auditPreviewLink(r, u, m, t, "template_preview_link_turned_off")
	}
	l.Active = false
	writeJSON(w, 200, map[string]any{"previewLink": previewLinkView(s, t, l, true)})
}

func (s *Server) auditPreviewLink(r *http.Request, u store.User, m store.Member, t store.Template, action string) {
	if s.Audit == nil {
		return
	}
	actor := "member"
	if strings.HasPrefix(r.Header.Get("Authorization"), "Bearer ") {
		actor = "api_key"
	}
	_, _ = s.Audit.Append(r.Context(), audit.Entry{
		PackageID: "biztemplates:" + t.BusinessID, BusinessID: t.BusinessID, Action: action, State: "recorded",
		ActorType: actor, UserID: u.ID, Name: m.Name, Title: m.Title, Role: m.Role,
		IP: clientIP(r), UserAgent: r.UserAgent(),
		Detail: "Template " + t.Name + ", id " + t.ID,
	})
}

type previewFieldView struct {
	ID       string   `json:"id"`
	Type     string   `json:"type"`
	Label    string   `json:"label"`
	Party    string   `json:"party"`
	Options  []string `json:"options,omitempty"`
	Required bool     `json:"required"`
}

func previewUnavailable(w http.ResponseWriter) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Robots-Tag", "noindex, nofollow")
	writeJSON(w, 404, map[string]any{"available": false, "error": "this preview is no longer available"})
}

// handlePublicTemplatePreview serves a shared template preview. It needs no
// login and returns only what the preview page shows.
func (s *Server) handlePublicTemplatePreview(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Robots-Tag", "noindex, nofollow")
	limit := s.Cfg.RateSignLimit
	if limit <= 0 {
		limit = 60
	}
	if _, err := s.Store.IncrRate(r.Context(), "tplpreview:"+clientIP(r), time.Minute, limit); err != nil {
		rateLimited(w, err, "", "too many requests")
		return
	}
	token := r.PathValue("token")
	ps, ok := s.previewStore()
	if !ok || !previewTokenRe.MatchString(token) {
		previewUnavailable(w)
		return
	}
	l, err := ps.GetTemplatePreviewByTokenHash(r.Context(), crypto.SHA256Hex(token))
	if err != nil && !errors.Is(err, store.ErrNotFound) {
		writeStorageErr(w, err)
		return
	}
	if err != nil || !l.Active || l.Token != token {
		previewUnavailable(w)
		return
	}
	// The template's current link must still be this token.
	cur, err := ps.GetTemplatePreview(r.Context(), l.BusinessID, l.TemplateID)
	if err != nil && !errors.Is(err, store.ErrNotFound) {
		writeStorageErr(w, err)
		return
	}
	if err != nil || !cur.Active || cur.TokenHash != l.TokenHash {
		previewUnavailable(w)
		return
	}
	t, err := s.Store.GetTemplate(r.Context(), l.BusinessID, l.TemplateID)
	if err != nil && !errors.Is(err, store.ErrNotFound) {
		writeStorageErr(w, err)
		return
	}
	if err != nil || t.Archived {
		previewUnavailable(w)
		return
	}
	biz, err := s.Store.GetBusiness(r.Context(), l.BusinessID)
	if err != nil && !errors.Is(err, store.ErrNotFound) {
		writeStorageErr(w, err)
		return
	}
	if err != nil {
		previewUnavailable(w)
		return
	}
	fields := make([]previewFieldView, 0, len(t.Fields))
	for _, f := range t.Fields {
		party := "client"
		if strings.EqualFold(strings.TrimSpace(f.Party), "company") {
			party = "company"
		}
		fields = append(fields, previewFieldView{ID: f.ID, Type: f.Type, Label: f.Label, Party: party, Options: f.Options, Required: f.Required})
	}
	writeJSON(w, 200, map[string]any{
		"available": true,
		"preview": map[string]any{
			"businessName":              biz.Name,
			"templateName":              t.Name,
			"headerHtml":                pdf.SanitizeHTML(t.HeaderHTML),
			"bodyHtml":                  pdf.SanitizeHTML(t.BodyHTML),
			"footerHtml":                pdf.SanitizeHTML(t.FooterHTML),
			"fields":                    fields,
			"requireInitialsEveryPage":  t.RequireInitialsEveryPage,
			"initialsCorner":            t.InitialsCorner,
			"excludeFinalSignaturePage": t.ExcludeFinalSignaturePage,
			"updatedAt":                 t.UpdatedAt,
		},
	})
}
