package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/thoughtful-za/signing/internal/crypto"
	"github.com/thoughtful-za/signing/internal/pdf"
	"github.com/thoughtful-za/signing/internal/store"
	"github.com/thoughtful-za/signing/internal/templates"
	"github.com/thoughtful-za/signing/internal/validate"
)

const sampleWarningHTML = "<div class=\"sg-sample-warning\" style=\"background:#fff7ed;border:1px solid #fb923c;border-radius:8px;padding:12px 14px;margin:0 0 18px 0;color:#7c2d12;font-size:13px;line-height:1.5;\"><strong>Sample document.</strong> Not checked or approved by a lawyer. Check it fits your situation before use.</div>"

func (s *Server) handleStore() (store.HandleStore, bool) {
	hs, ok := s.Store.(store.HandleStore)
	return hs, ok
}

// resolveBusinessHandle follows up to 5 redirect hops for renamed business handles.
func (s *Server) resolveBusinessHandle(ctx context.Context, raw string) (rec store.BusinessHandleRecord, finalHandle string, redirected bool, err error) {
	hs, ok := s.handleStore()
	if !ok {
		return store.BusinessHandleRecord{}, "", false, store.ErrNotFound
	}
	cur := strings.ToLower(strings.TrimSpace(raw))
	for hop := 0; hop < 6; hop++ {
		r, err := hs.GetBusinessHandle(ctx, cur)
		if err != nil {
			return store.BusinessHandleRecord{}, "", false, err
		}
		if strings.TrimSpace(r.RedirectTo) == "" {
			return r, cur, hop > 0, nil
		}
		cur = strings.ToLower(strings.TrimSpace(r.RedirectTo))
	}
	return store.BusinessHandleRecord{}, "", false, store.ErrNotFound
}

func (s *Server) handleCheckBusinessHandle(w http.ResponseWriter, r *http.Request) {
	_, m, b, ok := s.memberOf(w, r, r.PathValue("id"))
	if !ok {
		return
	}
	if m.Role != store.RoleAdmin {
		writeErr(w, 403, "only an Admin can change the business handle")
		return
	}
	res, err := s.Business.CheckHandle(r.Context(), b.ID, r.URL.Query().Get("handle"))
	if err != nil {
		writeStorageErr(w, err)
		return
	}
	writeJSON(w, 200, res)
}

func (s *Server) handleUpdateTemplatePermalink(w http.ResponseWriter, r *http.Request) {
	_, m, b, ok := s.memberOf(w, r, r.PathValue("id"))
	if !ok {
		return
	}
	var in struct {
		Handle        *string `json:"handle"`
		PublicProfile *bool   `json:"publicProfile"`
	}
	if err := readJSON(r, &in); err != nil {
		writeErr(w, 400, "invalid request")
		return
	}
	t, err := s.Templates.UpdatePermalink(r.Context(), m, b, r.PathValue("tid"), in.Handle, in.PublicProfile)
	if err != nil {
		writeOpErr(w, 400, err)
		return
	}
	writeJSON(w, 200, map[string]any{"template": t})
}

type publicDocSummary struct {
	Handle     string `json:"handle"`
	PublicID   string `json:"publicId"`
	Name       string `json:"name"`
	Category   string `json:"category,omitempty"`
	Summary    string `json:"summary,omitempty"`
	SourceKind string `json:"sourceKind,omitempty"`
	SourceName string `json:"sourceName,omitempty"`
	SourceURL  string `json:"sourceUrl,omitempty"`
	License    string `json:"license,omitempty"`
	URL        string `json:"url"`
	UpdatedAt  string `json:"updatedAt"`
}

func (s *Server) buildPublicTemplatePayload(ctx context.Context, b store.Business, t store.Template) map[string]any {
	pics := templates.LoadTemplatePictures(ctx, s.Store, t)
	fields := make([]previewFieldView, 0, len(t.Fields))
	for _, f := range t.Fields {
		party, err := store.NormalizeParty(f.Party)
		if err != nil {
			party = "client"
		}
		fields = append(fields, previewFieldView{ID: f.ID, Type: f.Type, Label: f.Label, Party: party, Options: f.Options, Required: f.Required})
	}
	doc := map[string]any{
		"businessName":              b.Name,
		"templateName":              t.Name,
		"hasLogo":                   strings.TrimSpace(b.LogoKey) != "",
		"headerHtml":                pdf.SanitizeHTML(t.HeaderHTML),
		"bodyHtml":                  pdf.SanitizeHTML(t.BodyHTML),
		"footerHtml":                pdf.SanitizeHTML(t.FooterHTML),
		"fields":                    fields,
		"clientCount":               t.EffectiveClientCount(),
		"clientRoles":               t.ClientRoles,
		"requireInitialsEveryPage":  t.RequireInitialsEveryPage,
		"initialsCorner":            t.InitialsCorner,
		"excludeFinalSignaturePage": t.ExcludeFinalSignaturePage,
		"allowComments":             t.AllowComments,
	}
	verNum, _, _, verLabel := templates.EffectiveVersionInfo(t)
	if t.IsPublished() && t.PublishedVersion > 0 {
		verNum = t.PublishedVersion
		if strings.TrimSpace(t.PublishedVersionLabel) != "" {
			verLabel = t.PublishedVersionLabel
		}
	}
	doc["versionNumber"] = verNum
	doc["versionLabel"] = verLabel
	if layout, err := pdf.RenderTemplatePreviewLayout(pdf.RenderInput{
		Title:                     t.Name,
		HeaderHTML:                t.HeaderHTML,
		BodyHTML:                  t.BodyHTML,
		FooterHTML:                t.FooterHTML,
		Fields:                    t.Fields,
		RequireInitialsEveryPage:  t.RequireInitialsEveryPage,
		InitialsCorner:            t.InitialsCorner,
		ExcludeFinalSignaturePage: t.ExcludeFinalSignaturePage,
		Pictures:                  pics,
	}); err == nil && layout != nil {
		doc["layout"] = layout
	}

	canonical := "/doc/" + t.PublicID
	if b.Handle != "" && t.Handle != "" {
		canonical = "/doc/" + b.Handle + "/" + t.Handle
	}
	listed := t.PublicProfile && b.Handle != "" && t.Handle != ""

	return map[string]any{
		"kind":          "template",
		"listed":        listed,
		"canonicalPath": canonical,
		"business": map[string]any{
			"name":    b.Name,
			"handle":  b.Handle,
			"hasLogo": strings.TrimSpace(b.LogoKey) != "",
			"website": b.Website,
		},
		"meta": map[string]any{
			"publicId":        t.PublicID,
			"handle":          t.Handle,
			"name":            t.Name,
			"category":        t.Category,
			"summary":         t.Summary,
			"sourceKind":      t.SourceKind,
			"sourceName":      t.SourceName,
			"sourceUrl":       t.SourceURL,
			"license":         t.License,
			"sourcePlainText": t.SourcePlainText,
			"aiNote":          t.AiNote,
			"updatedAt":       t.UpdatedAt.UTC().Format(time.RFC3339),
		},
		"doc": doc,
	}
}

// handlePublicDocOne serves /v1/public/doc/{segment}:
//   - If {segment} is an old business handle -> redirect to /doc/<newHandle>
//   - If {segment} is an active business handle -> list of that business's public templates
//   - If {segment} is a template's private publicId -> 301 redirect to /doc/<biz>/<tpl>
//     if both handles exist, otherwise serves the published template read-only.
func (s *Server) handlePublicDocOne(w http.ResponseWriter, r *http.Request) {
	seg := strings.ToLower(strings.TrimSpace(r.PathValue("segment")))
	if seg == "" {
		writeErr(w, 404, "not found")
		return
	}

	// 1. Business handle lookup (including rename redirects).
	rec, finalHandle, redirected, err := s.resolveBusinessHandle(r.Context(), seg)
	if err == nil {
		if redirected {
			w.Header().Set("X-Redirect-To", "/doc/"+finalHandle)
			writeJSON(w, 200, map[string]any{
				"kind":       "redirect",
				"status":     301,
				"redirectTo": "/doc/" + finalHandle,
			})
			return
		}
		b, err := s.Store.GetBusiness(r.Context(), rec.BusinessID)
		if err != nil {
			writeLookupErr(w, err, 404, "not found")
			return
		}
		if !strings.EqualFold(b.Handle, finalHandle) {
			writeErr(w, 404, "not found")
			return
		}
		all, err := s.Store.ListTemplates(r.Context(), b.ID)
		if err != nil {
			writeStorageErr(w, err)
			return
		}
		items := make([]publicDocSummary, 0, len(all))
		for _, t := range all {
			if t.Archived || !t.IsPublished() || !t.PublicProfile || t.Handle == "" {
				continue
			}
			items = append(items, publicDocSummary{
				Handle:     t.Handle,
				PublicID:   t.PublicID,
				Name:       t.Name,
				Category:   t.Category,
				Summary:    t.Summary,
				SourceKind: t.SourceKind,
				SourceName: t.SourceName,
				SourceURL:  t.SourceURL,
				License:    t.License,
				URL:        "/doc/" + b.Handle + "/" + t.Handle,
				UpdatedAt:  t.UpdatedAt.UTC().Format(time.RFC3339),
			})
		}
		sort.Slice(items, func(i, j int) bool {
			if items[i].Category != items[j].Category {
				return items[i].Category < items[j].Category
			}
			return items[i].Name < items[j].Name
		})
		writeJSON(w, 200, map[string]any{
			"kind": "business",
			"business": map[string]any{
				"name":    b.Name,
				"handle":  b.Handle,
				"hasLogo": b.LogoKey != "",
				"website": b.Website,
			},
			"templates": items,
		})
		return
	} else if !errors.Is(err, store.ErrNotFound) {
		writeStorageErr(w, err)
		return
	}

	// 2. Private template link lookup (/doc/<publicId>).
	hs, ok := s.handleStore()
	if !ok {
		writeErr(w, 404, "not found")
		return
	}
	pidRec, err := hs.GetTemplatePublicID(r.Context(), seg)
	if err != nil {
		writeLookupErr(w, err, 404, "not found")
		return
	}
	b, err := s.Store.GetBusiness(r.Context(), pidRec.BusinessID)
	if err != nil {
		writeLookupErr(w, err, 404, "not found")
		return
	}
	t, err := s.Store.GetTemplate(r.Context(), pidRec.BusinessID, pidRec.TemplateID)
	if err != nil {
		writeLookupErr(w, err, 404, "not found")
		return
	}
	if t.Archived || !t.IsPublished() {
		writeErr(w, 404, "not found")
		return
	}
	// If both handles exist, 301-redirect the private link to the permalink.
	if b.Handle != "" && t.Handle != "" {
		target := "/doc/" + b.Handle + "/" + t.Handle
		w.Header().Set("X-Redirect-To", target)
		writeJSON(w, 200, map[string]any{
			"kind":       "redirect",
			"status":     301,
			"redirectTo": target,
		})
		return
	}
	writeJSON(w, 200, s.buildPublicTemplatePayload(r.Context(), b, t))
}

// handlePublicDocTwo serves /v1/public/doc/{businessHandle}/{templateHandle}.
func (s *Server) handlePublicDocTwo(w http.ResponseWriter, r *http.Request) {
	bh := strings.ToLower(strings.TrimSpace(r.PathValue("business")))
	th := strings.ToLower(strings.TrimSpace(r.PathValue("template")))
	if bh == "" || th == "" {
		writeErr(w, 404, "not found")
		return
	}
	rec, finalHandle, redirected, err := s.resolveBusinessHandle(r.Context(), bh)
	if err != nil {
		writeLookupErr(w, err, 404, "not found")
		return
	}
	if redirected {
		target := "/doc/" + finalHandle + "/" + th
		if cs, ok := s.Store.(store.TemplateClaimStore); ok {
			if claim, err := cs.GetTemplateHandleClaim(r.Context(), rec.BusinessID, th); err == nil {
				if t, err := s.Store.GetTemplate(r.Context(), rec.BusinessID, claim.TemplateID); err == nil && t.Handle != "" && !t.Archived && t.IsPublished() {
					target = "/doc/" + finalHandle + "/" + t.Handle
				}
			}
		}
		w.Header().Set("X-Redirect-To", target)
		writeJSON(w, 200, map[string]any{
			"kind":       "redirect",
			"status":     301,
			"redirectTo": target,
		})
		return
	}
	b, err := s.Store.GetBusiness(r.Context(), rec.BusinessID)
	if err != nil {
		writeLookupErr(w, err, 404, "not found")
		return
	}
	if !strings.EqualFold(b.Handle, finalHandle) {
		writeErr(w, 404, "not found")
		return
	}
	list, err := s.Store.ListTemplates(r.Context(), b.ID)
	if err != nil {
		writeStorageErr(w, err)
		return
	}
	for _, t := range list {
		if t.Archived || !t.IsPublished() {
			continue
		}
		if strings.EqualFold(t.Handle, th) {
			writeJSON(w, 200, s.buildPublicTemplatePayload(r.Context(), b, t))
			return
		}
	}
	if cs, ok := s.Store.(store.TemplateClaimStore); ok {
		claim, err := cs.GetTemplateHandleClaim(r.Context(), b.ID, th)
		if err == nil {
			t, err := s.Store.GetTemplate(r.Context(), b.ID, claim.TemplateID)
			if err == nil && !t.Archived && t.IsPublished() && t.Handle != "" {
				target := "/doc/" + b.Handle + "/" + t.Handle
				w.Header().Set("X-Redirect-To", target)
				writeJSON(w, 200, map[string]any{"kind": "redirect", "status": 301, "redirectTo": target})
				return
			}
		} else if !errors.Is(err, store.ErrNotFound) {
			writeStorageErr(w, err)
			return
		}
	}
	writeErr(w, 404, "not found")
}

// handleCopyPublicDoc copies a published template (never a package) into the
// signed-in user's chosen business as an unpublished draft, enforcing the
// business's existing active-template usage limit (100).
func (s *Server) handleCopyPublicDoc(w http.ResponseWriter, r *http.Request) {
	u, _, _, ok := s.requireUser(w, r, true)
	if !ok {
		return
	}
	var in struct {
		BusinessID           string `json:"businessId"`
		SourceBusinessHandle string `json:"sourceBusinessHandle"`
		SourceTemplateHandle string `json:"sourceTemplateHandle"`
		SourcePublicID       string `json:"sourcePublicId"`
	}
	if err := readJSON(r, &in); err != nil {
		writeErr(w, 400, "invalid request")
		return
	}

	// Pick target business: explicit businessId, or first active Admin/Manager business.
	targetBizID := strings.TrimSpace(in.BusinessID)
	if targetBizID == "" {
		mems, err := s.Store.ListMemberships(r.Context(), u.ID)
		if err != nil {
			writeStorageErr(w, err)
			return
		}
		for _, m := range mems {
			if m.Status == store.MemberActive && (m.Role == store.RoleAdmin || m.Role == store.RoleManager) {
				targetBizID = m.BusinessID
				break
			}
		}
		if targetBizID == "" {
			writeErr(w, 400, "create a business first before copying a template")
			return
		}
	}

	actor, err := s.Store.GetMember(r.Context(), targetBizID, u.ID)
	if err != nil || actor.Status != store.MemberActive {
		writeErr(w, 403, "not a member of that business")
		return
	}
	if actor.Role != store.RoleAdmin && actor.Role != store.RoleManager {
		writeErr(w, 403, "only a Manager or Admin can copy templates into this business")
		return
	}
	targetBiz, err := s.Store.GetBusiness(r.Context(), targetBizID)
	if err != nil {
		writeLookupErr(w, err, 404, "business not found")
		return
	}

	// Resolve source template ONLY from published store.Template (never packages).
	var src store.Template
	if pid := strings.ToLower(strings.TrimSpace(in.SourcePublicID)); pid != "" {
		hs, ok := s.handleStore()
		if !ok {
			writeErr(w, 404, "template not found")
			return
		}
		pidRec, err := hs.GetTemplatePublicID(r.Context(), pid)
		if err != nil {
			writeLookupErr(w, err, 404, "template not found")
			return
		}
		t, err := s.Store.GetTemplate(r.Context(), pidRec.BusinessID, pidRec.TemplateID)
		if err != nil || t.Archived || !t.IsPublished() {
			writeErr(w, 404, "template not found")
			return
		}
		src = t
	} else {
		bh := strings.ToLower(strings.TrimSpace(in.SourceBusinessHandle))
		th := strings.ToLower(strings.TrimSpace(in.SourceTemplateHandle))
		if bh == "" || th == "" {
			writeErr(w, 400, "source template is required")
			return
		}
		rec, _, _, err := s.resolveBusinessHandle(r.Context(), bh)
		if err != nil {
			writeLookupErr(w, err, 404, "template not found")
			return
		}
		list, err := s.Store.ListTemplates(r.Context(), rec.BusinessID)
		if err != nil {
			writeStorageErr(w, err)
			return
		}
		found := false
		for _, t := range list {
			if !t.Archived && t.IsPublished() && strings.EqualFold(t.Handle, th) {
				src = t
				found = true
				break
			}
		}
		if !found {
			if cs, ok := s.Store.(store.TemplateClaimStore); ok {
				if c, err := cs.GetTemplateHandleClaim(r.Context(), rec.BusinessID, th); err == nil {
					t, err := s.Store.GetTemplate(r.Context(), rec.BusinessID, c.TemplateID)
					if err == nil && !t.Archived && t.IsPublished() {
						src = t
						found = true
					}
				}
			}
		}
		if !found {
			writeErr(w, 404, "template not found")
			return
		}
	}

	bodyHTML := src.BodyHTML
	if src.SourceKind != "official" && !strings.Contains(bodyHTML, "data-library-notice") && !strings.Contains(bodyHTML, "Not checked or approved by a lawyer") {
		bodyHTML = sampleWarningHTML + bodyHTML
	}

	fields := make([]store.Field, len(src.Fields))
	copy(fields, src.Fields)
	clientRoles := make([]string, len(src.ClientRoles))
	copy(clientRoles, src.ClientRoles)

	draft := store.Template{
		Name:                      src.Name,
		Kind:                      "html",
		HeaderHTML:                src.HeaderHTML,
		BodyHTML:                  bodyHTML,
		FooterHTML:                src.FooterHTML,
		Fields:                    fields,
		ClientCount:               src.ClientCount,
		ClientRoles:               clientRoles,
		AutoSign:                  src.AutoSign,
		RequireInitialsEveryPage:  src.RequireInitialsEveryPage,
		InitialsCorner:            src.InitialsCorner,
		ExcludeFinalSignaturePage: src.ExcludeFinalSignaturePage,
		ExpiryDays:                src.ExpiryDays,
		SaveAsDraft:               true,
		PublicProfile:             false,
		Handle:                    "",
	}
	saved, err := s.Templates.Save(r.Context(), actor, targetBiz, draft)
	if err != nil {
		writeOpErr(w, 400, err)
		return
	}
	writeJSON(w, 200, map[string]any{
		"template":   saved,
		"businessId": targetBiz.ID,
	})
}

// handlePublicLibraryMarkdown serves a live AI-readable Markdown catalogue of
// the free agreement library at /v1/public/library.md.
// handlePublicLibraryMarkdown serves a live AI-readable Markdown catalogue of
// the free agreement library at /v1/public/lib.md (and /v1/public/library.md).
func (s *Server) handlePublicLibraryMarkdown(w http.ResponseWriter, r *http.Request) {
	rec, finalHandle, _, err := s.resolveBusinessHandle(r.Context(), "thought")
	if err != nil {
		writeErr(w, 404, "library not seeded yet")
		return
	}
	b, err := s.Store.GetBusiness(r.Context(), rec.BusinessID)
	if err != nil {
		writeLookupErr(w, err, 404, "library not found")
		return
	}
	all, err := s.Store.ListTemplates(r.Context(), b.ID)
	if err != nil {
		writeStorageErr(w, err)
		return
	}
	var items []store.Template
	for _, t := range all {
		if !t.Archived && t.IsPublished() && t.PublicProfile && t.Handle != "" {
			items = append(items, t)
		}
	}
	sort.Slice(items, func(i, j int) bool {
		if items[i].Category != items[j].Category {
			return items[i].Category < items[j].Category
		}
		return items[i].Name < items[j].Name
	})

	var sb strings.Builder
	sb.WriteString("# Signing.co.za Free South African Agreement Library\n\n")
	sb.WriteString("Curated by " + b.Name + ". Browse online at https://signing.co.za/lib or https://signing.co.za/doc/" + finalHandle + ".\n\n")
	sb.WriteString("Anyone can read any template and copy it into their own Signing.co.za business as an editable draft.\n\n")
	sb.WriteString("Official South African government forms are marked as official templates with their source link. All other documents are sample documents not checked or approved by a lawyer.\n\n")

	lastCat := ""
	for _, t := range items {
		cat := t.Category
		if cat == "" {
			cat = "general"
		}
		if cat != lastCat {
			sb.WriteString("## " + cat + "\n\n")
			lastCat = cat
		}
		articleURL := "https://signing.co.za/lib/" + cat + "/" + t.Handle
		docURL := "https://signing.co.za/doc/" + finalHandle + "/" + t.Handle
		sb.WriteString("- [" + t.Name + "](" + articleURL + ") ([open template](" + docURL + "))")
		if t.Summary != "" {
			sb.WriteString(": " + t.Summary)
		}
		if t.SourceKind == "official" && t.SourceName != "" {
			sb.WriteString(" (Official template from " + t.SourceName + ")")
		} else if t.License != "" && t.SourceName != "" {
			sb.WriteString(" (" + t.License + ", adapted from " + t.SourceName + ")")
		}
		sb.WriteString("\n")
	}

	w.Header().Set("Content-Type", "text/markdown; charset=utf-8")
	w.Header().Set("Cache-Control", "public, max-age=300")
	w.WriteHeader(200)
	_, _ = w.Write([]byte(sb.String()))
}

// handleInternalLibrarySeed is an HMAC-protected endpoint (verified with
// X-Res-Signature using RES_FORWARD_SECRET, or allowed in LocalMode without a
// secret) used to create/update the Thought (Pty) Ltd library business and its
// published templates without sending any emails or WhatsApp messages.
func (s *Server) handleInternalLibrarySeed(w http.ResponseWriter, r *http.Request) {
	raw, err := io.ReadAll(io.LimitReader(r.Body, 8<<20))
	if err != nil {
		writeErr(w, 400, "could not read body")
		return
	}
	if !s.Cfg.LocalMode {
		sigVals := r.Header[http.CanonicalHeaderKey("X-Res-Signature")]
		ok := checkTimedSignature(strings.Join(sigVals, ","), forwardSecret(), func(ts string) []byte {
			return append([]byte(ts+"."), raw...)
		})
		if !ok {
			writeErr(w, 401, "invalid signature")
			return
		}
	}

	var in struct {
		OwnerEmail     string           `json:"ownerEmail"`
		OwnerName      string           `json:"ownerName"`
		BusinessName   string           `json:"businessName"`
		BusinessHandle string           `json:"businessHandle"`
		Website        string           `json:"website"`
		AdminEmails    []string         `json:"adminEmails"`
		Templates      []store.Template `json:"templates"`
	}
	if err := json.Unmarshal(raw, &in); err != nil {
		writeErr(w, 400, "invalid json: "+err.Error())
		return
	}
	if in.OwnerEmail == "" {
		in.OwnerEmail = "library@signing.co.za"
	}
	if in.OwnerName == "" {
		in.OwnerName = "Thought Library"
	}
	if in.BusinessName == "" {
		in.BusinessName = "Thought (Pty) Ltd"
	}
	if in.BusinessHandle == "" {
		in.BusinessHandle = "thought"
	}
	normHandle, err := validate.BusinessHandleFor(in.BusinessHandle, in.BusinessName, "")
	if err != nil {
		writeErr(w, 400, err.Error())
		return
	}

	ctx := r.Context()
	now := time.Now().UTC()

	ownerEmail := strings.ToLower(strings.TrimSpace(in.OwnerEmail))
	// After the merge, seed only the library templates in Eric's existing
	// business. Don't create or add the library account or change that business.
	var owner store.User
	existingHandle, _, _, handleErr := s.resolveBusinessHandle(ctx, normHandle)
	preserveBusiness := handleErr == nil && existingHandle.BusinessID == libraryTargetID
	if preserveBusiness {
		owner, err = s.Store.GetUserByEmail(ctx, "eric@am.co.za")
		if err != nil {
			writeStorageErr(w, err)
			return
		}
		if normHandle == "thought" {
			if _, err := validate.BusinessHandleFor(normHandle, "Thought (Pty) Ltd", libraryTargetID); err != nil {
				writeErr(w, 400, err.Error())
				return
			}
		}
	} else {
		// 1. Ensure service owner user exists (no email/WhatsApp sent).
		owner, err = s.Store.GetUserByEmail(ctx, ownerEmail)
		if errors.Is(err, store.ErrNotFound) {
			uid, err := crypto.RandomHex(8)
			if err != nil {
				writeErr(w, 500, "id error")
				return
			}
			pwRand, _ := crypto.RandomHex(24)
			pwHash, _ := crypto.HashPassword(pwRand)
			owner = store.User{
				ID:            uid,
				FullName:      in.OwnerName,
				Email:         ownerEmail,
				EmailVerified: true,
				PhoneVerified: true,
				PasswordHash:  pwHash,
				CreatedAt:     now,
				UpdatedAt:     now,
			}
			if err := s.Store.PutUser(ctx, owner); err != nil {
				writeStorageErr(w, err)
				return
			}
		} else if err != nil {
			writeStorageErr(w, err)
			return
		}
	}

	// 2. Ensure Thought (Pty) Ltd business exists with the target handle.
	var biz store.Business
	rec, _, _, err := s.resolveBusinessHandle(ctx, normHandle)
	if err == nil {
		biz, err = s.Store.GetBusiness(ctx, rec.BusinessID)
		if err != nil {
			writeStorageErr(w, err)
			return
		}
		if !preserveBusiness {
			if in.BusinessName != "" {
				biz.Name = in.BusinessName
			}
			if in.Website != "" {
				biz.Website = in.Website
			}
			biz.UpdatedAt = now
			if err := s.Store.PutBusiness(ctx, biz); err != nil {
				writeStorageErr(w, err)
				return
			}
		}
	} else if errors.Is(err, store.ErrNotFound) {
		if normHandle == "thought" {
			if _, targetErr := s.Store.GetBusiness(ctx, libraryTargetID); targetErr == nil {
				writeErr(w, 409, "the library handle is missing; move it to the existing Thought (Pty) Ltd business instead of creating another one")
				return
			} else if !errors.Is(targetErr, store.ErrNotFound) {
				writeStorageErr(w, targetErr)
				return
			}
		}
		bid, err := crypto.RandomHex(8)
		if err != nil {
			writeErr(w, 500, "id error")
			return
		}
		biz = store.Business{
			ID:                bid,
			Name:              in.BusinessName,
			Handle:            normHandle,
			Website:           in.Website,
			BrandColor:        "#143554",
			DefaultExpiryDays: 30,
			Timezone:          "Africa/Johannesburg",
			ReminderDays:      3,
			RetentionMonths:   12,
			CreatedAt:         now,
			UpdatedAt:         now,
		}
		if err := s.Store.PutBusiness(ctx, biz); err != nil {
			writeStorageErr(w, err)
			return
		}
		hs, _ := s.handleStore()
		if hs != nil {
			claimed, err := hs.PutBusinessHandleIfAbsent(ctx, store.BusinessHandleRecord{
				Handle:     normHandle,
				BusinessID: biz.ID,
				UpdatedAt:  now,
			})
			if err != nil {
				writeStorageErr(w, err)
				return
			}
			if !claimed {
				writeErr(w, 409, "That handle is already taken. Choose a different one.")
				return
			}
		}
	} else {
		writeStorageErr(w, err)
		return
	}

	// Ensure owner is active Admin.
	ownerMem := store.Member{
		BusinessID: biz.ID,
		UserID:     owner.ID,
		Name:       owner.FullName,
		Title:      "Library Maintainer",
		Role:       store.RoleAdmin,
		Status:     store.MemberActive,
		JoinedAt:   now,
		UpdatedAt:  now,
	}
	if _, err := s.Store.GetMember(ctx, biz.ID, owner.ID); !preserveBusiness && errors.Is(err, store.ErrNotFound) {
		if err := s.Store.PutMember(ctx, ownerMem); err != nil {
			writeStorageErr(w, err)
			return
		}
	}

	// 3. Optionally add existing users as Admin directly (NO email or WhatsApp sent).
	var addedAdmins, skippedAdmins []string
	for _, em := range in.AdminEmails {
		if preserveBusiness {
			// Seeding must not change members of the existing business.
			skippedAdmins = append(skippedAdmins, em)
			continue
		}
		em = strings.ToLower(strings.TrimSpace(em))
		if em == "" {
			continue
		}
		u, err := s.Store.GetUserByEmail(ctx, em)
		if err != nil {
			skippedAdmins = append(skippedAdmins, em)
			continue
		}
		if existingMem, err := s.Store.GetMember(ctx, biz.ID, u.ID); err == nil && existingMem.Status == store.MemberActive {
			addedAdmins = append(addedAdmins, em)
			continue
		}
		m := store.Member{
			BusinessID: biz.ID,
			UserID:     u.ID,
			Name:       u.FullName,
			Title:      "Director",
			Role:       store.RoleAdmin,
			Status:     store.MemberActive,
			JoinedAt:   now,
			UpdatedAt:  now,
		}
		if err := s.Store.PutMember(ctx, m); err != nil {
			writeStorageErr(w, err)
			return
		}
		addedAdmins = append(addedAdmins, em)
	}

	// 4. Upsert and publish each template by handle.
	existingList, err := s.Store.ListTemplates(ctx, biz.ID)
	if err != nil {
		writeStorageErr(w, err)
		return
	}
	byHandle := map[string]store.Template{}
	for _, ex := range existingList {
		if ex.Handle != "" {
			byHandle[strings.ToLower(ex.Handle)] = ex
		}
	}

	seeded := make([]map[string]string, 0, len(in.Templates))
	for _, tpl := range in.Templates {
		existingSeed := byHandle[strings.ToLower(strings.TrimSpace(tpl.Handle))]
		th, err := validate.TemplateHandleFor(tpl.Handle, tpl.Name, biz.ID, existingSeed.ID)
		if err != nil {
			writeErr(w, 400, fmt.Sprintf("template %q invalid handle %q: %v", tpl.Name, tpl.Handle, err))
			return
		}
		tpl.Handle = th
		tpl.BusinessID = biz.ID
		tpl.Kind = "html"
		if tpl.ClientCount < 1 {
			tpl.ClientCount = 1
		}
		if tpl.InitialsCorner == "" {
			tpl.InitialsCorner = "bottom-right"
		}
		if ex, ok := byHandle[th]; ok {
			tpl.ID = ex.ID
			tpl.PublicID = ex.PublicID
			tpl.CreatedAt = ex.CreatedAt
			tpl.CreatedBy = ex.CreatedBy
		} else {
			tid, err := crypto.RandomHex(8)
			if err != nil {
				writeErr(w, 500, "id error")
				return
			}
			tpl.ID = tid
			tpl.CreatedAt = now
			tpl.CreatedBy = owner.ID
		}
		tpl.UpdatedAt = now
		tpl.Archived = false
		tpl.PublishState = "published"
		tpl.PublicProfile = true

		if err := pdf.ValidateTemplateHTML(tpl.Name, tpl.HeaderHTML, tpl.BodyHTML, tpl.FooterHTML); err != nil {
			writeErr(w, 400, fmt.Sprintf("template %q html invalid: %v", tpl.Name, err))
			return
		}
		if problems := templates.PublishProblems(tpl); len(problems) > 0 {
			writeErr(w, 400, fmt.Sprintf("template %q failed publish checks: %s", tpl.Name, strings.Join(problems, "; ")))
			return
		}
		if err := store.ReserveTemplateHandle(ctx, s.Store, biz.ID, tpl.ID, tpl.Handle); err != nil {
			writeErr(w, 409, err.Error())
			return
		}
		if err := templates.EnsurePublicID(ctx, s.Store, &tpl); err != nil {
			writeStorageErr(w, err)
			return
		}
		if err := s.Store.PutTemplate(ctx, tpl); err != nil {
			writeStorageErr(w, err)
			return
		}
		seeded = append(seeded, map[string]string{
			"id":       tpl.ID,
			"handle":   tpl.Handle,
			"publicId": tpl.PublicID,
			"name":     tpl.Name,
			"url":      "/doc/" + biz.Handle + "/" + tpl.Handle,
		})
	}

	writeJSON(w, 200, map[string]any{
		"businessId":    biz.ID,
		"businessName":  biz.Name,
		"handle":        biz.Handle,
		"ownerEmail":    owner.Email,
		"addedAdmins":   addedAdmins,
		"skippedAdmins": skippedAdmins,
		"seededCount":   len(seeded),
		"templates":     seeded,
	})
}
