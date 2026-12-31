package httpapi

import (
	"context"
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
	"github.com/thoughtful-za/signing/internal/templates"
)

// Template preview links: a template can be shared as a read-only preview
// that anyone can open without signing in, at https://signing.co.za/p/<token>.
// The link always shows the latest saved version of the template, and it can
// be turned off at any time. Turning it on again makes a new link.

// Preview tokens are 16 characters from a-z and 0-9 (about 82 bits of
// randomness). Links issued earlier used 32 URL-safe characters; those no
// longer open, and the template gets a new link in their place.
const (
	previewTokenLen      = 16
	previewTokenAlphabet = "abcdefghijklmnopqrstuvwxyz0123456789"
)

var previewTokenRe = regexp.MustCompile(`^[a-z0-9]{16}$`)

// IsNewPreviewToken reports whether token has the current a-z0-9 format.
func IsNewPreviewToken(token string) bool { return previewTokenRe.MatchString(token) }

func (s *Server) previewStore() (store.TemplatePreviewStore, bool) {
	ps, ok := s.Store.(store.TemplatePreviewStore)
	return ps, ok
}

// newPreviewToken draws each character from a cryptographically secure
// source. Bytes of 252 and above are thrown away, so every one of the 36
// characters is equally likely (252 is 7 times 36).
func newPreviewToken() (string, error) {
	out := make([]byte, 0, previewTokenLen)
	for len(out) < previewTokenLen {
		b, err := crypto.RandomBytes(previewTokenLen)
		if err != nil {
			return "", err
		}
		for _, c := range b {
			if c >= 252 {
				continue
			}
			out = append(out, previewTokenAlphabet[int(c)%len(previewTokenAlphabet)])
			if len(out) == previewTokenLen {
				break
			}
		}
	}
	return string(out), nil
}

// oldStylePreviewLink reports whether the template's link is on but uses the
// older format, so it must be replaced.
func oldStylePreviewLink(l store.TemplatePreviewLink, found bool) bool {
	return found && l.Active && l.Token != "" && !previewTokenRe.MatchString(l.Token)
}

// issuePreviewToken makes a new token and reserves its lookup record, trying
// again if the key is already taken.
func issuePreviewToken(ctx context.Context, ps store.TemplatePreviewStore, l store.TemplatePreviewLink) (store.TemplatePreviewLink, error) {
	for attempt := 0; attempt < 5; attempt++ {
		token, err := newPreviewToken()
		if err != nil {
			return l, err
		}
		l.Token, l.TokenHash = token, crypto.SHA256Hex(token)
		ok, err := ps.PutTemplatePreviewTokenIfAbsent(ctx, l)
		if err != nil {
			return l, err
		}
		if ok {
			return l, nil
		}
	}
	return l, errors.New("could not find a free preview token")
}

// ReplaceOldPreviewLink gives a template whose link is on but in the older
// format a new a-z0-9 link, and deletes the old token's lookup record. It
// changes nothing else. replaced is false when the link was not old-style
// or another write changed it first; in that case the caller reloads.
func ReplaceOldPreviewLink(ctx context.Context, ps store.TemplatePreviewStore, l store.TemplatePreviewLink) (next store.TemplatePreviewLink, replaced bool, err error) {
	if !oldStylePreviewLink(l, true) {
		return l, false, nil
	}
	next = l
	next.UpdatedAt = time.Now().UTC()
	next, err = issuePreviewToken(ctx, ps, next)
	if err != nil {
		return l, false, err
	}
	ok, err := ps.ReplaceTemplatePreview(ctx, next, l.TokenHash)
	if err != nil || !ok {
		// Not moved: drop the reserved new token again.
		_ = ps.DeleteTemplatePreviewToken(ctx, next.TokenHash)
		return l, false, err
	}
	if l.TokenHash != "" && l.TokenHash != next.TokenHash {
		if err := ps.DeleteTemplatePreviewToken(ctx, l.TokenHash); err != nil {
			return next, true, err
		}
	}
	return next, true, nil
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
	found := err == nil
	if oldStylePreviewLink(l, found) {
		// An older-format link no longer opens, so it is shown as off and
		// the next Share preview or POST makes a new one. GET writes nothing.
		l.Active = false
	}
	writeJSON(w, 200, map[string]any{"previewLink": previewLinkView(s, t, l, found)})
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
	if err == nil && l.Active && l.Token != "" && !oldStylePreviewLink(l, true) {
		// Already on: return the same link.
		writeJSON(w, 200, map[string]any{"previewLink": previewLinkView(s, t, l, true)})
		return
	}
	if oldStylePreviewLink(l, err == nil) {
		// Older-format link still on: give it a new link and delete the old one.
		next, replaced, rerr := ReplaceOldPreviewLink(r.Context(), ps, l)
		if rerr != nil {
			writeErr(w, 500, "could not create the preview link")
			return
		}
		if !replaced {
			next, rerr = ps.GetTemplatePreview(r.Context(), t.BusinessID, t.ID)
			if rerr != nil || !next.Active || !previewTokenRe.MatchString(next.Token) {
				writeErr(w, 409, "the preview link changed just now, please try again")
				return
			}
		} else {
			s.auditPreviewLink(r, u, m, t, "template_preview_link_created")
		}
		writeJSON(w, 200, map[string]any{"previewLink": previewLinkView(s, t, next, true)})
		return
	}
	now := time.Now().UTC()
	next := store.TemplatePreviewLink{
		BusinessID: t.BusinessID, TemplateID: t.ID,
		Active: true, CreatedBy: u.ID, CreatedAt: now, UpdatedAt: now,
	}
	next, err = issuePreviewToken(r.Context(), ps, next)
	if err != nil {
		writeErr(w, 500, "could not create the preview link")
		return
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
		party, err := store.NormalizeParty(f.Party)
		if err != nil {
			party = "client"
		}
		fields = append(fields, previewFieldView{ID: f.ID, Type: f.Type, Label: f.Label, Party: party, Options: f.Options, Required: f.Required})
	}
	picPrefix := "/api/v1/template-previews/" + token + "/pictures/"
	preview := map[string]any{
			"businessName":              biz.Name,
			"templateName":              t.Name,
			"hasLogo":                   strings.TrimSpace(biz.LogoKey) != "",
			"headerHtml":                pdf.RewritePictureSrc(pdf.SanitizeHTML(t.HeaderHTML), picPrefix),
			"bodyHtml":                  pdf.RewritePictureSrc(pdf.SanitizeHTML(t.BodyHTML), picPrefix),
			"footerHtml":                pdf.RewritePictureSrc(pdf.SanitizeHTML(t.FooterHTML), picPrefix),
			"fields":                    fields,
			"clientCount":               t.EffectiveClientCount(),
			"clientRoles":               t.ClientRoles,
			"requireInitialsEveryPage":  t.RequireInitialsEveryPage,
			"initialsCorner":            t.InitialsCorner,
			"excludeFinalSignaturePage": t.ExcludeFinalSignaturePage,
			"updatedAt":                 t.UpdatedAt,
			"allowComments":             t.AllowComments,
	}
	verNum, _, _, verLabel := templates.EffectiveVersionInfo(t)
	if t.IsPublished() && t.PublishedVersion > 0 {
		verNum = t.PublishedVersion
		if strings.TrimSpace(t.PublishedVersionLabel) != "" {
			verLabel = t.PublishedVersionLabel
		}
	}
	preview["versionNumber"] = verNum
	preview["versionLabel"] = verLabel
	// Pages: the layout of the template PDF, read back from the PDF itself, so
	// the preview can show the same pages with the same breaks and numbers.
	// If the layout cannot be read, the preview is sent without pages and the
	// page shows the document as one sheet, as before.
	if layout, err := pdf.RenderTemplatePreviewLayout(pdf.RenderInput{
		Title:                     t.Name,
		HeaderHTML:                t.HeaderHTML,
		BodyHTML:                  t.BodyHTML,
		FooterHTML:                t.FooterHTML,
		Fields:                    t.Fields,
		RequireInitialsEveryPage:  t.RequireInitialsEveryPage,
		InitialsCorner:            t.InitialsCorner,
		ExcludeFinalSignaturePage: t.ExcludeFinalSignaturePage,
		Pictures:                  templates.LoadTemplatePictures(r.Context(), s.Store, t),
	}); err == nil && layout != nil {
		preview["layout"] = layout
	}
	writeJSON(w, 200, map[string]any{
		"available": true,
		"preview":   preview,
	})
}
