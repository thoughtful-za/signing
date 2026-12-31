package httpapi

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/thoughtful-za/signing/internal/crypto"
	"github.com/thoughtful-za/signing/internal/pdf"
	"github.com/thoughtful-za/signing/internal/store"
	"github.com/thoughtful-za/signing/internal/templates"
)

func (s *Server) enrichTemplateMeta(ctx context.Context, t *store.Template) {
	serial, maj, min, lbl := templates.EffectiveVersionInfo(*t)
	t.CurrentVersion = serial
	t.CurrentVersionMajor = maj
	t.CurrentVersionMinor = min
	t.CurrentVersionLabel = lbl
	if _, openCount, err := s.Templates.ListComments(ctx, *t); err == nil {
		t.OpenCommentCount = openCount
	}
}

func (s *Server) rewriteVersionPictures(businessID string, v *store.TemplateVersion) {
	picPrefix := "/api/v1/businesses/" + businessID + "/pictures/"
	v.HeaderHTML = pdf.RewritePictureSrc(v.HeaderHTML, picPrefix)
	v.BodyHTML = pdf.RewritePictureSrc(v.BodyHTML, picPrefix)
	v.FooterHTML = pdf.RewritePictureSrc(v.FooterHTML, picPrefix)
}

func (s *Server) handleListTemplateVersions(w http.ResponseWriter, r *http.Request) {
	_, m, _, ok := s.memberOf(w, r, r.PathValue("id"))
	if !ok {
		return
	}
	t, err := s.Store.GetTemplate(r.Context(), m.BusinessID, r.PathValue("tid"))
	if err != nil {
		writeLookupErr(w, err, 404, "template not found")
		return
	}
	versions, err := s.Templates.ListVersions(r.Context(), m.BusinessID, t.ID)
	if err != nil {
		writeOpErr(w, 400, err)
		return
	}
	for i := range versions {
		s.rewriteVersionPictures(m.BusinessID, &versions[i])
	}
	serial, maj, min, lbl := templates.EffectiveVersionInfo(t)
	writeJSON(w, 200, map[string]any{
		"versions":              versions,
		"currentVersion":        serial,
		"currentVersionMajor":   maj,
		"currentVersionMinor":   min,
		"currentVersionLabel":   lbl,
		"publishedVersion":      t.PublishedVersion,
		"publishedVersionLabel": t.PublishedVersionLabel,
	})
}

func (s *Server) handleGetTemplateVersion(w http.ResponseWriter, r *http.Request) {
	_, m, _, ok := s.memberOf(w, r, r.PathValue("id"))
	if !ok {
		return
	}
	verNum, err := strconv.Atoi(strings.TrimSpace(r.PathValue("ver")))
	if err != nil || verNum < 1 {
		writeErr(w, 400, "invalid version number")
		return
	}
	v, err := s.Templates.GetVersion(r.Context(), m.BusinessID, r.PathValue("tid"), verNum)
	if err != nil {
		writeLookupErr(w, err, 404, "version not found")
		return
	}
	s.rewriteVersionPictures(m.BusinessID, &v)
	writeJSON(w, 200, map[string]any{"version": v})
}

func (s *Server) handleSaveTemplateVersion(w http.ResponseWriter, r *http.Request) {
	_, m, b, ok := s.memberOf(w, r, r.PathValue("id"))
	if !ok {
		return
	}
	var in templates.SaveVersionInput
	if err := readJSONLimit(r, &in, 5<<20); err != nil {
		writeErr(w, 400, "invalid request")
		return
	}
	saved, ver, err := s.Templates.SaveNewVersion(r.Context(), m, b, r.PathValue("tid"), in)
	if err != nil {
		writeTemplateLimitErr(w, err)
		return
	}
	s.enrichTemplateMeta(r.Context(), &saved)
	picPrefix := "/api/v1/businesses/" + m.BusinessID + "/pictures/"
	saved.HeaderHTML = pdf.RewritePictureSrc(saved.HeaderHTML, picPrefix)
	saved.BodyHTML = pdf.RewritePictureSrc(saved.BodyHTML, picPrefix)
	saved.FooterHTML = pdf.RewritePictureSrc(saved.FooterHTML, picPrefix)
	s.rewriteVersionPictures(m.BusinessID, &ver)
	writeJSON(w, 200, map[string]any{"template": saved, "version": ver})
}

func (s *Server) handleRestoreTemplateVersion(w http.ResponseWriter, r *http.Request) {
	_, m, b, ok := s.memberOf(w, r, r.PathValue("id"))
	if !ok {
		return
	}
	verNum, err := strconv.Atoi(strings.TrimSpace(r.PathValue("ver")))
	if err != nil || verNum < 1 {
		writeErr(w, 400, "invalid version number")
		return
	}
	var in struct {
		Label string `json:"label"`
		Note  string `json:"note"`
	}
	if r.Body != nil {
		_ = readJSON(r, &in)
	}
	saved, ver, err := s.Templates.RestoreVersion(r.Context(), m, b, r.PathValue("tid"), verNum, in.Label, in.Note)
	if err != nil {
		writeTemplateLimitErr(w, err)
		return
	}
	s.enrichTemplateMeta(r.Context(), &saved)
	picPrefix := "/api/v1/businesses/" + m.BusinessID + "/pictures/"
	saved.HeaderHTML = pdf.RewritePictureSrc(saved.HeaderHTML, picPrefix)
	saved.BodyHTML = pdf.RewritePictureSrc(saved.BodyHTML, picPrefix)
	saved.FooterHTML = pdf.RewritePictureSrc(saved.FooterHTML, picPrefix)
	s.rewriteVersionPictures(m.BusinessID, &ver)
	writeJSON(w, 200, map[string]any{"template": saved, "version": ver})
}

func (s *Server) handleListTemplateComments(w http.ResponseWriter, r *http.Request) {
	_, m, _, ok := s.memberOf(w, r, r.PathValue("id"))
	if !ok {
		return
	}
	t, err := s.Store.GetTemplate(r.Context(), m.BusinessID, r.PathValue("tid"))
	if err != nil {
		writeLookupErr(w, err, 404, "template not found")
		return
	}
	comments, openCount, err := s.Templates.ListComments(r.Context(), t)
	if err != nil {
		writeOpErr(w, 400, err)
		return
	}
	serial, _, _, lbl := templates.EffectiveVersionInfo(t)
	writeJSON(w, 200, map[string]any{
		"comments":       comments,
		"openCount":      openCount,
		"allowComments":  t.AllowComments,
		"versionNumber":  serial,
		"versionLabel":   lbl,
	})
}

func (s *Server) handleCreateTemplateComment(w http.ResponseWriter, r *http.Request) {
	u, m, _, ok := s.memberOf(w, r, r.PathValue("id"))
	if !ok {
		return
	}
	t, err := s.Store.GetTemplate(r.Context(), m.BusinessID, r.PathValue("tid"))
	if err != nil {
		writeLookupErr(w, err, 404, "template not found")
		return
	}
	var in templates.CreateCommentInput
	if err := readJSON(r, &in); err != nil {
		writeErr(w, 400, "invalid request")
		return
	}
	c, err := s.Templates.AddComment(r.Context(), u, t, in)
	if err != nil {
		writeOpErr(w, 400, err)
		return
	}
	writeJSON(w, 201, map[string]any{"comment": c})
}

func (s *Server) handleReplyTemplateComment(w http.ResponseWriter, r *http.Request) {
	u, m, _, ok := s.memberOf(w, r, r.PathValue("id"))
	if !ok {
		return
	}
	t, err := s.Store.GetTemplate(r.Context(), m.BusinessID, r.PathValue("tid"))
	if err != nil {
		writeLookupErr(w, err, 404, "template not found")
		return
	}
	var in struct {
		Body string `json:"body"`
	}
	if err := readJSON(r, &in); err != nil {
		writeErr(w, 400, "invalid request")
		return
	}
	c, err := s.Templates.AddCommentReply(r.Context(), u, t, r.PathValue("cid"), in.Body)
	if err != nil {
		writeLookupErr(w, err, 400, err.Error())
		return
	}
	writeJSON(w, 200, map[string]any{"comment": c})
}

func (s *Server) handleResolveTemplateComment(w http.ResponseWriter, r *http.Request) {
	_, m, _, ok := s.memberOf(w, r, r.PathValue("id"))
	if !ok {
		return
	}
	t, err := s.Store.GetTemplate(r.Context(), m.BusinessID, r.PathValue("tid"))
	if err != nil {
		writeLookupErr(w, err, 404, "template not found")
		return
	}
	var in struct {
		Resolved *bool `json:"resolved"`
	}
	if err := readJSON(r, &in); err != nil {
		writeErr(w, 400, "invalid request")
		return
	}
	resolved := true
	if in.Resolved != nil {
		resolved = *in.Resolved
	}
	c, err := s.Templates.ResolveComment(r.Context(), m, t, r.PathValue("cid"), resolved)
	if err != nil {
		writeOpErr(w, 400, err)
		return
	}
	writeJSON(w, 200, map[string]any{"comment": c})
}

func (s *Server) handleDecideTemplateSuggestion(w http.ResponseWriter, r *http.Request) {
	_, m, _, ok := s.memberOf(w, r, r.PathValue("id"))
	if !ok {
		return
	}
	t, err := s.Store.GetTemplate(r.Context(), m.BusinessID, r.PathValue("tid"))
	if err != nil {
		writeLookupErr(w, err, 404, "template not found")
		return
	}
	var in struct {
		Decision    string `json:"decision"`
		AppliedText string `json:"appliedText"`
		Note        string `json:"note"`
	}
	if err := readJSON(r, &in); err != nil {
		writeErr(w, 400, "invalid request")
		return
	}
	c, err := s.Templates.DecideSuggestion(r.Context(), m, t, r.PathValue("cid"), in.Decision, in.AppliedText, in.Note)
	if err != nil {
		writeOpErr(w, 400, err)
		return
	}
	writeJSON(w, 200, map[string]any{"comment": c})
}

func (s *Server) handleListTemplateAudit(w http.ResponseWriter, r *http.Request) {
	_, m, _, ok := s.memberOf(w, r, r.PathValue("id"))
	if !ok {
		return
	}
	if _, err := s.Store.GetTemplate(r.Context(), m.BusinessID, r.PathValue("tid")); err != nil {
		writeLookupErr(w, err, 404, "template not found")
		return
	}
	events, err := s.Templates.ListTemplateAudit(r.Context(), m.BusinessID, r.PathValue("tid"))
	if err != nil {
		writeOpErr(w, 400, err)
		return
	}
	writeJSON(w, 200, map[string]any{"events": events})
}

// --- Shared-link comment resolution (direct /p/<token> and permalink /doc/...) ---

func (s *Server) optionalSignedInUser(r *http.Request) (store.User, bool) {
	u, sess, key, err := s.current(r)
	if err != nil {
		return store.User{}, false
	}
	if key == nil && sess.Pending2FA {
		return store.User{}, false
	}
	return u, true
}

func (s *Server) requireSignedInCommenter(w http.ResponseWriter, r *http.Request) (store.User, bool) {
	u, sess, key, err := s.current(r)
	if err != nil {
		writeErr(w, 401, "Sign in to comment")
		return store.User{}, false
	}
	if key == nil {
		var ok bool
		u, _, _, ok = s.checkSessionGates(w, u, sess, nil, true)
		if !ok {
			return store.User{}, false
		}
	}
	return u, true
}

func (s *Server) resolvePreviewTokenTemplate(w http.ResponseWriter, r *http.Request) (store.Template, bool) {
	token := r.PathValue("token")
	ps, ok := s.previewStore()
	if !ok || !previewTokenRe.MatchString(token) {
		previewUnavailable(w)
		return store.Template{}, false
	}
	l, err := ps.GetTemplatePreviewByTokenHash(r.Context(), crypto.SHA256Hex(token))
	if err != nil && !errors.Is(err, store.ErrNotFound) {
		writeStorageErr(w, err)
		return store.Template{}, false
	}
	if err != nil || !l.Active || l.Token != token {
		previewUnavailable(w)
		return store.Template{}, false
	}
	cur, err := ps.GetTemplatePreview(r.Context(), l.BusinessID, l.TemplateID)
	if err != nil && !errors.Is(err, store.ErrNotFound) {
		writeStorageErr(w, err)
		return store.Template{}, false
	}
	if err != nil || !cur.Active || cur.TokenHash != l.TokenHash {
		previewUnavailable(w)
		return store.Template{}, false
	}
	t, err := s.Store.GetTemplate(r.Context(), l.BusinessID, l.TemplateID)
	if err != nil || t.Archived {
		previewUnavailable(w)
		return store.Template{}, false
	}
	return t, true
}

func (s *Server) resolvePublicDocTemplate(w http.ResponseWriter, r *http.Request, a, b string) (store.Template, bool) {
	ctx := r.Context()
	hs, ok := s.handleStore()
	if !ok {
		writeErr(w, 404, "document not found")
		return store.Template{}, false
	}
	a = strings.TrimSpace(a)
	b = strings.TrimSpace(b)
	if b == "" {
		// /doc/{publicId}
		rec, err := hs.GetTemplatePublicID(ctx, a)
		if err != nil {
			writeErr(w, 404, "document not found")
			return store.Template{}, false
		}
		t, err := s.Store.GetTemplate(ctx, rec.BusinessID, rec.TemplateID)
		if err != nil || t.Archived {
			writeErr(w, 404, "document not found")
			return store.Template{}, false
		}
		return t, true
	}
	// /doc/{bizHandle}/{tplHandle}
	brec, _, _, err := s.resolveBusinessHandle(ctx, a)
	if err != nil {
		writeErr(w, 404, "document not found")
		return store.Template{}, false
	}
	all, err := s.Store.ListTemplates(ctx, brec.BusinessID)
	if err != nil {
		writeStorageErr(w, err)
		return store.Template{}, false
	}
	want := strings.ToLower(b)
	for _, t := range all {
		if !t.Archived && strings.EqualFold(strings.TrimSpace(t.Handle), want) {
			return t, true
		}
	}
	if cs, ok := s.Store.(store.TemplateClaimStore); ok {
		if claim, err := cs.GetTemplateHandleClaim(ctx, brec.BusinessID, want); err == nil {
			if t, err := s.Store.GetTemplate(ctx, brec.BusinessID, claim.TemplateID); err == nil && !t.Archived {
				return t, true
			}
		}
	}
	writeErr(w, 404, "document not found")
	return store.Template{}, false
}

func (s *Server) serveSharedComments(w http.ResponseWriter, r *http.Request, t store.Template) {
	w.Header().Set("Cache-Control", "no-store")
	u, signedIn := s.optionalSignedInUser(r)
	serial, _, _, lbl := templates.EffectiveVersionInfo(t)
	if t.IsPublished() && t.PublishedVersion > 0 {
		serial = t.PublishedVersion
		if strings.TrimSpace(t.PublishedVersionLabel) != "" {
			lbl = t.PublishedVersionLabel
		}
	}
	if !t.AllowComments {
		writeJSON(w, 200, map[string]any{
			"allowComments": false,
			"signedIn":      signedIn,
			"comments":      []store.TemplateComment{},
			"versionNumber": serial,
			"versionLabel":  lbl,
		})
		return
	}
	comments, openCount, err := s.Templates.ListComments(r.Context(), t)
	if err != nil {
		writeOpErr(w, 400, err)
		return
	}
	viewerName := ""
	if signedIn {
		viewerName = strings.TrimSpace(u.FullName)
		if viewerName == "" {
			viewerName = u.Email
		}
	}
	writeJSON(w, 200, map[string]any{
		"allowComments": true,
		"signedIn":      signedIn,
		"viewerName":    viewerName,
		"comments":      comments,
		"openCount":     openCount,
		"versionNumber": serial,
		"versionLabel":  lbl,
	})
}

func (s *Server) createSharedComment(w http.ResponseWriter, r *http.Request, t store.Template) {
	if _, err := s.Store.IncrRate(r.Context(), "tplcmt:"+clientIP(r), time.Minute, 30); err != nil {
		rateLimited(w, err, "", "too many comments; please wait a moment")
		return
	}
	u, ok := s.requireSignedInCommenter(w, r)
	if !ok {
		return
	}
	if !t.AllowComments {
		writeErr(w, 403, "comments are turned off for this template")
		return
	}
	var in templates.CreateCommentInput
	if err := readJSON(r, &in); err != nil {
		writeErr(w, 400, "invalid request")
		return
	}
	c, err := s.Templates.AddComment(r.Context(), u, t, in)
	if err != nil {
		writeOpErr(w, 400, err)
		return
	}
	writeJSON(w, 201, map[string]any{"comment": c})
}

func (s *Server) replySharedComment(w http.ResponseWriter, r *http.Request, t store.Template) {
	if _, err := s.Store.IncrRate(r.Context(), "tplcmt:"+clientIP(r), time.Minute, 30); err != nil {
		rateLimited(w, err, "", "too many replies; please wait a moment")
		return
	}
	u, ok := s.requireSignedInCommenter(w, r)
	if !ok {
		return
	}
	if !t.AllowComments {
		writeErr(w, 403, "comments are turned off for this template")
		return
	}
	var in struct {
		Body string `json:"body"`
	}
	if err := readJSON(r, &in); err != nil {
		writeErr(w, 400, "invalid request")
		return
	}
	c, err := s.Templates.AddCommentReply(r.Context(), u, t, r.PathValue("cid"), in.Body)
	if err != nil {
		writeLookupErr(w, err, 400, err.Error())
		return
	}
	writeJSON(w, 200, map[string]any{"comment": c})
}

func (s *Server) handlePreviewListComments(w http.ResponseWriter, r *http.Request) {
	t, ok := s.resolvePreviewTokenTemplate(w, r)
	if !ok {
		return
	}
	s.serveSharedComments(w, r, t)
}

func (s *Server) handlePreviewCreateComment(w http.ResponseWriter, r *http.Request) {
	t, ok := s.resolvePreviewTokenTemplate(w, r)
	if !ok {
		return
	}
	s.createSharedComment(w, r, t)
}

func (s *Server) handlePreviewReplyComment(w http.ResponseWriter, r *http.Request) {
	t, ok := s.resolvePreviewTokenTemplate(w, r)
	if !ok {
		return
	}
	s.replySharedComment(w, r, t)
}

func (s *Server) handlePublicDocOneListComments(w http.ResponseWriter, r *http.Request) {
	t, ok := s.resolvePublicDocTemplate(w, r, r.PathValue("segment"), "")
	if !ok {
		return
	}
	s.serveSharedComments(w, r, t)
}

func (s *Server) handlePublicDocOneCreateComment(w http.ResponseWriter, r *http.Request) {
	t, ok := s.resolvePublicDocTemplate(w, r, r.PathValue("segment"), "")
	if !ok {
		return
	}
	s.createSharedComment(w, r, t)
}

func (s *Server) handlePublicDocOneReplyComment(w http.ResponseWriter, r *http.Request) {
	t, ok := s.resolvePublicDocTemplate(w, r, r.PathValue("segment"), "")
	if !ok {
		return
	}
	s.replySharedComment(w, r, t)
}

func (s *Server) handlePublicDocTwoListComments(w http.ResponseWriter, r *http.Request) {
	t, ok := s.resolvePublicDocTemplate(w, r, r.PathValue("business"), r.PathValue("template"))
	if !ok {
		return
	}
	s.serveSharedComments(w, r, t)
}

func (s *Server) handlePublicDocTwoCreateComment(w http.ResponseWriter, r *http.Request) {
	t, ok := s.resolvePublicDocTemplate(w, r, r.PathValue("business"), r.PathValue("template"))
	if !ok {
		return
	}
	s.createSharedComment(w, r, t)
}

func (s *Server) handlePublicDocTwoReplyComment(w http.ResponseWriter, r *http.Request) {
	t, ok := s.resolvePublicDocTemplate(w, r, r.PathValue("business"), r.PathValue("template"))
	if !ok {
		return
	}
	s.replySharedComment(w, r, t)
}
