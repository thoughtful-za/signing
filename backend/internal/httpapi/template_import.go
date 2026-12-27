package httpapi

import (
	"encoding/base64"
	"io"
	"net/http"
	"strings"

	"github.com/thoughtful-za/signing/internal/store"
	"github.com/thoughtful-za/signing/internal/templates"
)

func (s *Server) requireTemplateEditor(w http.ResponseWriter, r *http.Request) (store.Member, bool) {
	_, m, _, ok := s.memberOf(w, r, r.PathValue("id"))
	if !ok {
		return store.Member{}, false
	}
	if m.Role != store.RoleAdmin && m.Role != store.RoleManager {
		writeErr(w, 403, "only a Manager or Admin can edit templates")
		return store.Member{}, false
	}
	return m, true
}

// POST /v1/businesses/{id}/templates/import
// Convert an uploaded file to HTML. Does not save a template.
func (s *Server) handleTemplateImport(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if _, ok := s.requireTemplateEditor(w, r); !ok {
		return
	}
	name, data, err := readUpload(r)
	if err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	res, err := templates.ConvertUpload(name, data)
	if err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	writeJSON(w, 200, res)
}

func readUpload(r *http.Request) (string, []byte, error) {
	ct := r.Header.Get("Content-Type")
	if strings.HasPrefix(ct, "multipart/form-data") {
		if err := r.ParseMultipartForm(templates.MaxUploadBytes + 1024); err != nil {
			return "", nil, templates.ErrImportSize
		}
		f, hdr, err := r.FormFile("file")
		if err != nil {
			return "", nil, templates.ErrImportType
		}
		defer f.Close()
		b, err := io.ReadAll(io.LimitReader(f, templates.MaxUploadBytes+1))
		if err != nil {
			return "", nil, err
		}
		return hdr.Filename, b, nil
	}
	var in struct {
		FileName   string `json:"fileName"`
		FileBase64 string `json:"fileBase64"`
	}
	if err := readJSONLimit(r, &in, templates.MaxUploadBytes*2); err != nil {
		return "", nil, err
	}
	raw, err := base64.StdEncoding.DecodeString(strings.TrimSpace(in.FileBase64))
	if err != nil {
		return "", nil, templates.ErrImportUnsafe
	}
	return in.FileName, raw, nil
}

func readJSONLimit(r *http.Request, dest any, n int64) error {
	defer r.Body.Close()
	return jsonDecodeLimit(r, dest, n)
}
