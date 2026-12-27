package httpapi

import (
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/thoughtful-za/signing/internal/crypto"
	"github.com/thoughtful-za/signing/internal/limits"
	"github.com/thoughtful-za/signing/internal/pdf"
	"github.com/thoughtful-za/signing/internal/picture"
	"github.com/thoughtful-za/signing/internal/store"
	"github.com/thoughtful-za/signing/internal/templates"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"strconv"
)

func (s *Server) pictureRoutes() {
	s.Mux.HandleFunc("POST /v1/businesses/{id}/pictures", s.handleUploadPicture)
	s.Mux.HandleFunc("GET /v1/businesses/{id}/pictures/{pid}", s.handleGetBusinessPicture)
	s.Mux.HandleFunc("PUT /v1/businesses/{id}/logo", s.handlePutLogo)
	s.Mux.HandleFunc("POST /v1/businesses/{id}/logo", s.handlePutLogo)
	s.Mux.HandleFunc("DELETE /v1/businesses/{id}/logo", s.handleDeleteLogo)
	s.Mux.HandleFunc("GET /v1/businesses/{id}/logo", s.handleGetBusinessLogo)
	s.Mux.HandleFunc("GET /v1/sign/{code}/pictures/{pid}", s.handlePublicSignPicture)
	s.Mux.HandleFunc("GET /v1/sign/{code}/logo", s.handlePublicSignLogo)
	s.Mux.HandleFunc("GET /v1/template-previews/{token}/pictures/{pid}", s.handlePublicPreviewPicture)
	s.Mux.HandleFunc("GET /v1/template-previews/{token}/logo", s.handlePublicPreviewLogo)
	s.Mux.HandleFunc("POST /v1/businesses/{id}/limit-feedback", s.handleLimitFeedback)
}

func writeTemplateLimitErr(w http.ResponseWriter, err error) {
	if writePlanLimit(w, err) {
		return
	}
	msg := err.Error()
	low := strings.ToLower(msg)
	switch {
	case strings.Contains(low, "a4 pages") || strings.Contains(low, "too many pages"):
		writeErrCode(w, 400, "page_limit", msg)
	case strings.Contains(low, "pictures"):
		writeErrCode(w, 400, "picture_limit", msg)
	default:
		writeErr(w, 400, msg)
	}
}

func (s *Server) handlePersonLimitFeedback(w http.ResponseWriter, r *http.Request) {
	u, _, _, ok := s.requireUser(w, r, true)
	if !ok {
		return
	}
	var in struct {
		Limit  string `json:"limit"`
		Answer string `json:"answer"`
	}
	if err := readJSON(r, &in); err != nil {
		writeErr(w, 400, "invalid request")
		return
	}
	limit := strings.TrimSpace(in.Limit)
	if limit != "businesses" {
		writeErr(w, 400, "please say which limit this is about")
		return
	}
	answer := strings.TrimSpace(in.Answer)
	if answer == "" {
		writeErr(w, 400, "please write a short answer")
		return
	}
	if len([]rune(answer)) > 400 {
		writeErr(w, 400, "please keep the answer shorter")
		return
	}
	if _, err := s.Store.IncrRate(r.Context(), "limitfb:person:"+u.ID, time.Hour, 6); err != nil {
		rateLimited(w, err, "", "too many requests")
		return
	}
	bizID := "person:" + u.ID
	if list, err := s.Store.ListBusinessesForUser(r.Context(), u.ID); err == nil && len(list) > 0 {
		bizID = list[0].ID
	}
	if err := s.Store.RecordLimitAnswer(r.Context(), bizID, limit, answer, time.Now()); err != nil {
		writeStorageErr(w, err)
		return
	}
	writeJSON(w, 200, map[string]any{"ok": true, "message": "Thank you. We have saved your answer."})
}

func (s *Server) handleLimitFeedback(w http.ResponseWriter, r *http.Request) {
	_, m, _, ok := s.memberOf(w, r, r.PathValue("id"))
	if !ok {
		return
	}
	var in struct {
		Limit  string `json:"limit"`
		Answer string `json:"answer"`
	}
	if err := readJSON(r, &in); err != nil {
		writeErr(w, 400, "invalid request")
		return
	}
	limit := strings.TrimSpace(in.Limit)
	if !limits.KnownFeedbackLimit(limit) {
		writeErr(w, 400, "please say which limit this is about")
		return
	}
	if (limit == "pages" || limit == "pictures" || limit == "templates" || limit == "ai") && m.Role != store.RoleAdmin && m.Role != store.RoleManager {
		writeErr(w, 403, "only a Manager or Admin can edit templates")
		return
	}
	if (limit == "members" || limit == "api_keys") && m.Role != store.RoleAdmin {
		writeErr(w, 403, "only an Admin can change this")
		return
	}
	answer := strings.TrimSpace(in.Answer)
	if answer == "" {
		writeErr(w, 400, "please write a short answer")
		return
	}
	if len([]rune(answer)) > 400 {
		writeErr(w, 400, "please keep the answer shorter")
		return
	}
	n, err := s.Store.IncrRate(r.Context(), "limitfb:"+m.BusinessID+":"+m.UserID, time.Hour, 6)
	if err != nil {
		rateLimited(w, err, "", "too many requests")
		return
	}
	_ = n
	if err := s.Store.RecordLimitAnswer(r.Context(), m.BusinessID, limit, answer, time.Now()); err != nil {
		writeStorageErr(w, err)
		return
	}
	writeJSON(w, 200, map[string]any{"ok": true, "message": "Thank you. We have saved your answer."})
}

func (s *Server) storeImportPictures(r *http.Request, businessID string, res *templates.ImportResult) error {
	for i := range res.Pictures {
		p := &res.Pictures[i]
		if len(p.Bytes) == 0 {
			continue
		}
		key := "pic-pending/" + businessID + "/" + p.ID
		if err := s.Store.PutBlob(r.Context(), store.Blob{Key: key, ContentType: p.ContentType, Bytes: p.Bytes}); err != nil {
			return err
		}
		p.Bytes = nil
	}
	return nil
}

func (s *Server) importPicturesFromHTML(r *http.Request, businessID, html string) []templates.ImportPicture {
	var out []templates.ImportPicture
	for _, id := range pdf.CollectPictureIDs(html) {
		b, err := s.Store.GetBlob(r.Context(), "pic-pending/"+businessID+"/"+id)
		if err != nil {
			continue
		}
		out = append(out, templates.ImportPicture{ID: id, ContentType: b.ContentType})
	}
	return out
}

func (s *Server) handleUploadPicture(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if _, ok := s.requireTemplateEditor(w, r); !ok {
		return
	}
	raw, err := readPictureUpload(r, limits.PictureUploadMaxBytes)
	if err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	pic, err := templates.StorePendingPicture(r.Context(), s.Store, r.PathValue("id"), raw)
	if err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	writeJSON(w, 200, map[string]any{"picture": pic})
}

func (s *Server) handleGetBusinessPicture(w http.ResponseWriter, r *http.Request) {
	_, m, _, ok := s.memberOf(w, r, r.PathValue("id"))
	if !ok {
		return
	}
	pid := r.PathValue("pid")
	if !pdf.SafePictureID(pid) {
		writeErr(w, 404, "picture not found")
		return
	}
	if b, err := s.Store.GetBlob(r.Context(), "pic-pending/"+m.BusinessID+"/"+pid); err == nil {
		writePicture(w, b)
		return
	}
	tmpls, err := s.Store.ListTemplates(r.Context(), m.BusinessID)
	if err != nil {
		writeStorageErr(w, err)
		return
	}
	for _, t := range tmpls {
		for _, p := range t.Pictures {
			if p.ID == pid {
				b, err := s.Store.GetBlob(r.Context(), p.Key)
				if err != nil {
					writeErr(w, 404, "picture not found")
					return
				}
				writePicture(w, b)
				return
			}
		}
		if b, err := s.Store.GetBlob(r.Context(), "pic/"+m.BusinessID+"/"+t.ID+"/"+pid); err == nil {
			writePicture(w, b)
			return
		}
	}
	writeErr(w, 404, "picture not found")
}

func (s *Server) handlePutLogo(w http.ResponseWriter, r *http.Request) {
	_, m, b, ok := s.memberOf(w, r, r.PathValue("id"))
	if !ok {
		return
	}
	if m.Role != store.RoleAdmin {
		writeErr(w, 403, "only an Admin can change business settings")
		return
	}
	raw, err := readPictureUpload(r, limits.LogoUploadMaxBytes)
	if err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	proc, err := picture.ProcessLogo(raw)
	if err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	key := "logo/" + b.ID
	if err := s.Store.PutBlob(r.Context(), store.Blob{Key: key, ContentType: proc.ContentType, Bytes: proc.Bytes}); err != nil {
		writeStorageErr(w, err)
		return
	}
	b.LogoKey = key
	if err := s.Store.PutBusiness(r.Context(), b); err != nil {
		writeStorageErr(w, err)
		return
	}
	writeJSON(w, 200, map[string]any{"business": b})
}

func (s *Server) handleDeleteLogo(w http.ResponseWriter, r *http.Request) {
	_, m, b, ok := s.memberOf(w, r, r.PathValue("id"))
	if !ok {
		return
	}
	if m.Role != store.RoleAdmin {
		writeErr(w, 403, "only an Admin can change business settings")
		return
	}
	if b.LogoKey != "" {
		_ = s.Store.DeleteBlob(r.Context(), b.LogoKey)
	}
	b.LogoKey = ""
	if err := s.Store.PutBusiness(r.Context(), b); err != nil {
		writeStorageErr(w, err)
		return
	}
	writeJSON(w, 200, map[string]any{"business": b})
}

func (s *Server) handleGetBusinessLogo(w http.ResponseWriter, r *http.Request) {
	_, _, b, ok := s.memberOf(w, r, r.PathValue("id"))
	if !ok {
		return
	}
	s.writeLogo(w, r, b)
}

const signingPINCookieName = "signing_pin_ok"

func (s *Server) signPINCookieToken(code string, expUnix int64) string {
	mac := hmac.New(sha256.New, []byte(s.Cfg.SessionSecret+"|signing-pin-asset"))
	_, _ = mac.Write([]byte(code + "|" + strconv.FormatInt(expUnix, 10)))
	return strconv.FormatInt(expUnix, 10) + "." + hex.EncodeToString(mac.Sum(nil))
}

func (s *Server) setSigningPINCookie(w http.ResponseWriter, code string) {
	exp := time.Now().UTC().Add(2 * time.Hour).Unix()
	http.SetCookie(w, &http.Cookie{
		Name:     cookieName(signingPINCookieName, s.Cfg.CookieSecure),
		Value:    s.signPINCookieToken(code, exp),
		Path:     "/",
		MaxAge:   7200,
		HttpOnly: true,
		Secure:   s.Cfg.CookieSecure,
		SameSite: http.SameSiteLaxMode,
	})
}

func (s *Server) hasValidSigningPINCookie(r *http.Request, code string) bool {
	c, err := r.Cookie(cookieName(signingPINCookieName, s.Cfg.CookieSecure))
	if err != nil || c.Value == "" {
		return false
	}
	parts := strings.SplitN(c.Value, ".", 2)
	if len(parts) != 2 {
		return false
	}
	exp, err := strconv.ParseInt(parts[0], 10, 64)
	if err != nil || time.Now().UTC().Unix() > exp {
		return false
	}
	want := s.signPINCookieToken(code, exp)
	return hmac.Equal([]byte(c.Value), []byte(want))
}

func (s *Server) handlePublicSignPicture(w http.ResponseWriter, r *http.Request) {
	_, snap, currentIdx, ok := s.publicPackageReadOnly(w, r)
	if !ok {
		return
	}
	pid := r.PathValue("pid")
	for _, d := range snap.Documents {
		if !d.IncludesClient(currentIdx) {
			continue
		}
		for _, pic := range d.Pictures {
			if pic.ID == pid {
				b, err := s.Store.GetBlob(r.Context(), pic.Key)
				if err != nil {
					writeErr(w, 404, "picture not found")
					return
				}
				writePicture(w, b)
				return
			}
		}
	}
	writeErr(w, 404, "picture not found")
}

func (s *Server) handlePublicSignLogo(w http.ResponseWriter, r *http.Request) {
	p, _, _, ok := s.publicPackageReadOnly(w, r)
	if !ok {
		return
	}
	biz, err := s.Store.GetBusiness(r.Context(), p.BusinessID)
	if err != nil {
		writeErr(w, 404, "logo not found")
		return
	}
	s.writeLogo(w, r, biz)
}

func (s *Server) handlePublicPreviewPicture(w http.ResponseWriter, r *http.Request) {
	t, _, ok := s.publicPreviewTemplate(w, r)
	if !ok {
		return
	}
	pid := r.PathValue("pid")
	for _, p := range t.Pictures {
		if p.ID == pid {
			b, err := s.Store.GetBlob(r.Context(), p.Key)
			if err != nil {
				writeErr(w, 404, "picture not found")
				return
			}
			writePicture(w, b)
			return
		}
	}
	writeErr(w, 404, "picture not found")
}

func (s *Server) handlePublicPreviewLogo(w http.ResponseWriter, r *http.Request) {
	_, biz, ok := s.publicPreviewTemplate(w, r)
	if !ok {
		return
	}
	s.writeLogo(w, r, biz)
}

func (s *Server) publicPackageReadOnly(w http.ResponseWriter, r *http.Request) (store.Package, store.PackageSnapshot, int, bool) {
	code := r.PathValue("code")
	pin := signingPIN(r, "")
	pinOK := pin == "" && s.hasValidSigningPINCookie(r, code)
	p, snap, idx, err := s.Packages.OpenPublicReadOnly(r.Context(), code, pin, pinOK)
	if err != nil {
		writePublicSignErr(w, err)
		return store.Package{}, store.PackageSnapshot{}, 0, false
	}
	if idx <= 0 {
		idx = 1
	}
	return p, snap, idx, true
}

func (s *Server) publicPreviewTemplate(w http.ResponseWriter, r *http.Request) (store.Template, store.Business, bool) {
	w.Header().Set("Cache-Control", "no-store")
	token := r.PathValue("token")
	ps, ok := s.previewStore()
	if !ok || !previewTokenRe.MatchString(token) {
		previewUnavailable(w)
		return store.Template{}, store.Business{}, false
	}
	l, err := ps.GetTemplatePreviewByTokenHash(r.Context(), crypto.SHA256Hex(token))
	if err != nil || !l.Active || l.Token != token {
		previewUnavailable(w)
		return store.Template{}, store.Business{}, false
	}
	t, err := s.Store.GetTemplate(r.Context(), l.BusinessID, l.TemplateID)
	if err != nil || t.Archived {
		previewUnavailable(w)
		return store.Template{}, store.Business{}, false
	}
	biz, err := s.Store.GetBusiness(r.Context(), l.BusinessID)
	if err != nil {
		previewUnavailable(w)
		return store.Template{}, store.Business{}, false
	}
	return t, biz, true
}

func (s *Server) writeLogo(w http.ResponseWriter, r *http.Request, b store.Business) {
	if strings.TrimSpace(b.LogoKey) == "" {
		writeErr(w, 404, "logo not found")
		return
	}
	blob, err := s.Store.GetBlob(r.Context(), b.LogoKey)
	if err != nil {
		writeErr(w, 404, "logo not found")
		return
	}
	w.Header().Set("Cache-Control", "private, no-cache")
	writePictureWithCache(w, blob, false)
}

func writePicture(w http.ResponseWriter, b store.Blob) {
	writePictureWithCache(w, b, true)
}

func writePictureWithCache(w http.ResponseWriter, b store.Blob, cacheable bool) {
	ct := picture.SafeContentType(b.ContentType)
	if ct == "" {
		ct = "image/jpeg"
	}
	w.Header().Set("Content-Type", ct)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	if cacheable {
		w.Header().Set("Cache-Control", "private, max-age=300")
	}
	w.WriteHeader(200)
	_, _ = w.Write(b.Bytes)
}

func readPictureUpload(r *http.Request, max int) ([]byte, error) {
	ct := r.Header.Get("Content-Type")
	if strings.HasPrefix(ct, "multipart/form-data") {
		if err := r.ParseMultipartForm(int64(max) + 1024); err != nil {
			return nil, errString("that picture could not be read")
		}
		f, _, err := r.FormFile("file")
		if err != nil {
			return nil, errString("please choose a picture file")
		}
		defer f.Close()
		b, err := io.ReadAll(io.LimitReader(f, int64(max)+1))
		if err != nil {
			return nil, err
		}
		if len(b) > max {
			return nil, errString("that picture is too large")
		}
		return b, nil
	}
	b, err := io.ReadAll(io.LimitReader(r.Body, int64(max)+1))
	if err != nil {
		return nil, err
	}
	if len(b) == 0 {
		return nil, errString("please choose a picture file")
	}
	if len(b) > max {
		return nil, errString("that picture is too large")
	}
	return b, nil
}
