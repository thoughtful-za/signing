package httpapi

import (
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/thoughtful-za/signing/internal/crypto"
	"github.com/thoughtful-za/signing/internal/store"
	"github.com/thoughtful-za/signing/internal/templates"
)

const (
	importUploadTTL        = 30 * time.Minute
	importUploadMaxOpen    = 3
	importUploadRateLimit  = 30
	importUploadRateWindow = time.Hour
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

func (s *Server) requireTemplateEditorUser(w http.ResponseWriter, r *http.Request) (store.User, store.Member, bool) {
	u, m, _, ok := s.memberOf(w, r, r.PathValue("id"))
	if !ok {
		return store.User{}, store.Member{}, false
	}
	if m.Role != store.RoleAdmin && m.Role != store.RoleManager {
		writeErr(w, 403, "only a Manager or Admin can edit templates")
		return store.User{}, store.Member{}, false
	}
	return u, m, true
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
		writeTemplateLimitErr(w, err)
		return
	}
	if err := s.storeImportPictures(r, r.PathValue("id"), &res); err != nil {
		writeErr(w, 500, "could not store the pictures from that file")
		return
	}
	writeJSON(w, 200, res)
}

func readUpload(r *http.Request) (string, []byte, error) {
	ct := r.Header.Get("Content-Type")
	if strings.HasPrefix(ct, "multipart/form-data") {
		if err := r.ParseMultipartForm(templates.MaxDirectUploadBytes + 1024); err != nil {
			return "", nil, directUploadErr(r.ContentLength)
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
		if len(b) > templates.MaxUploadBytes {
			return "", nil, templates.ErrImportSize
		}
		if len(b) > templates.MaxDirectUploadBytes {
			return "", nil, templates.ErrImportDirect
		}
		return hdr.Filename, b, nil
	}
	var in struct {
		FileName   string `json:"fileName"`
		FileBase64 string `json:"fileBase64"`
	}
	if err := readJSONLimit(r, &in, int64(templates.MaxDirectUploadBytes*2)); err != nil {
		return "", nil, directUploadErr(r.ContentLength)
	}
	raw, err := base64.StdEncoding.DecodeString(strings.TrimSpace(in.FileBase64))
	if err != nil {
		return "", nil, templates.ErrImportUnsafe
	}
	if len(raw) > templates.MaxUploadBytes {
		return "", nil, templates.ErrImportSize
	}
	if len(raw) > templates.MaxDirectUploadBytes {
		return "", nil, templates.ErrImportDirect
	}
	return in.FileName, raw, nil
}

func directUploadErr(contentLength int64) error {
	if contentLength > int64(templates.MaxUploadBytes) {
		return templates.ErrImportSize
	}
	return templates.ErrImportDirect
}

func readJSONLimit(r *http.Request, dest any, n int64) error {
	defer r.Body.Close()
	return jsonDecodeLimit(r, dest, n)
}

var errImportIncomplete = errors.New("that upload is not complete")

// validImportUploadID accepts only the ids this server creates: 16 random
// bytes written as 32 lowercase hex characters. Anything else is "not found".
func validImportUploadID(id string) bool {
	if len(id) != 32 {
		return false
	}
	for i := 0; i < len(id); i++ {
		c := id[i]
		if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'f') {
			return false
		}
	}
	return true
}

func importChunkKey(businessID, uploadID string, index int) string {
	return fmt.Sprintf("tmp-imports/%s/%s/%d", businessID, uploadID, index)
}

func importChunkCount(size int64, chunkSize int) int {
	if size <= 0 || chunkSize <= 0 {
		return 0
	}
	n := int((size + int64(chunkSize) - 1) / int64(chunkSize))
	return n
}

func expectedChunkLen(u store.ImportUpload, index int) int {
	if index < 0 || index >= u.ChunkCount {
		return -1
	}
	if index < u.ChunkCount-1 {
		return u.ChunkSize
	}
	remain := int(u.Size - int64(u.ChunkSize)*int64(u.ChunkCount-1))
	if remain <= 0 {
		return u.ChunkSize
	}
	return remain
}

func (s *Server) cleanupImportUploads(r *http.Request, businessID string) {
	list, err := s.Store.ListImportUploads(r.Context(), businessID)
	if err != nil {
		return
	}
	now := time.Now()
	for _, u := range list {
		if now.After(u.ExpiresAt) {
			s.dropImportUpload(r, u)
		}
	}
}

func (s *Server) dropImportUpload(r *http.Request, u store.ImportUpload) {
	for i := 0; i < u.ChunkCount; i++ {
		_ = s.Store.DeleteBlob(r.Context(), importChunkKey(u.BusinessID, u.ID, i))
	}
	_ = s.Store.DeleteImportUpload(r.Context(), u.BusinessID, u.ID)
}

func (s *Server) loadOwnedUpload(w http.ResponseWriter, r *http.Request, userID string) (store.ImportUpload, bool) {
	biz := r.PathValue("id")
	id := r.PathValue("uploadId")
	if !validImportUploadID(id) {
		writeErr(w, 404, "that upload was not found")
		return store.ImportUpload{}, false
	}
	u, err := s.Store.GetImportUpload(r.Context(), biz, id)
	if err != nil {
		writeLookupErr(w, err, 404, "that upload was not found")
		return store.ImportUpload{}, false
	}
	if u.UserID != userID || u.BusinessID != biz {
		writeErr(w, 404, "that upload was not found")
		return store.ImportUpload{}, false
	}
	if time.Now().After(u.ExpiresAt) {
		s.dropImportUpload(r, u)
		writeErr(w, 404, "that upload was not found")
		return store.ImportUpload{}, false
	}
	return u, true
}

// POST /v1/businesses/{id}/templates/import/uploads
func (s *Server) handleStartImportUpload(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	user, _, ok := s.requireTemplateEditorUser(w, r)
	if !ok {
		return
	}
	biz := r.PathValue("id")
	s.cleanupImportUploads(r, biz)
	var in struct {
		FileName string `json:"fileName"`
		Size     int64  `json:"size"`
	}
	if err := readJSON(r, &in); err != nil {
		writeErr(w, 400, "invalid request")
		return
	}
	name := strings.TrimSpace(in.FileName)
	if name == "" {
		writeErr(w, 400, templates.ErrImportType.Error())
		return
	}
	if in.Size <= 0 {
		writeErr(w, 400, templates.ErrImportEmpty.Error())
		return
	}
	if in.Size > int64(templates.MaxUploadBytes) {
		writeErr(w, 400, templates.ErrImportSize.Error())
		return
	}
	if _, err := s.Store.IncrRate(r.Context(), "import-upload:"+biz+":"+user.ID, importUploadRateWindow, importUploadRateLimit); err != nil {
		rateLimited(w, err, "3600", "too many uploads, please wait a few minutes")
		return
	}
	list, err := s.Store.ListImportUploads(r.Context(), biz)
	if err != nil {
		writeStorageErr(w, err)
		return
	}
	open := 0
	now := time.Now()
	for _, u := range list {
		if u.UserID == user.ID && now.Before(u.ExpiresAt) {
			open++
		}
	}
	if open >= importUploadMaxOpen {
		writeErr(w, 429, "too many uploads in progress. Finish or wait for an earlier upload to expire")
		return
	}
	id, err := crypto.RandomHex(16)
	if err != nil {
		writeErr(w, 500, "could not start the upload")
		return
	}
	chunkCount := importChunkCount(in.Size, templates.ImportChunkBytes)
	if chunkCount <= 0 || chunkCount > 32 {
		writeErr(w, 400, templates.ErrImportSize.Error())
		return
	}
	up := store.ImportUpload{
		ID:         id,
		BusinessID: biz,
		UserID:     user.ID,
		FileName:   name,
		Size:       in.Size,
		ChunkSize:  templates.ImportChunkBytes,
		ChunkCount: chunkCount,
		Status:     "open",
		CreatedAt:  now.UTC(),
		ExpiresAt:  now.UTC().Add(importUploadTTL),
	}
	if err := s.Store.PutImportUpload(r.Context(), up); err != nil {
		writeStorageErr(w, err)
		return
	}
	writeJSON(w, 200, map[string]any{
		"uploadId":   up.ID,
		"chunkBytes": up.ChunkSize,
		"chunkCount": up.ChunkCount,
		"expiresAt":  up.ExpiresAt.Format(time.RFC3339),
	})
}

// PUT /v1/businesses/{id}/templates/import/uploads/{uploadId}/chunks/{index}
func (s *Server) handlePutImportChunk(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	user, _, ok := s.requireTemplateEditorUser(w, r)
	if !ok {
		return
	}
	up, ok := s.loadOwnedUpload(w, r, user.ID)
	if !ok {
		return
	}
	if up.Status != "open" {
		writeErr(w, 400, "that upload is already complete")
		return
	}
	index, err := strconv.Atoi(r.PathValue("index"))
	if err != nil {
		writeErr(w, 400, "invalid chunk")
		return
	}
	want := expectedChunkLen(up, index)
	if want < 0 {
		writeErr(w, 400, "invalid chunk")
		return
	}
	data, err := readChunkBody(r, want)
	if err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	if len(data) != want {
		writeErr(w, 400, "that chunk is the wrong size")
		return
	}
	key := importChunkKey(up.BusinessID, up.ID, index)
	if err := s.Store.PutBlob(r.Context(), store.Blob{
		Key: key, ContentType: "application/octet-stream", Bytes: data,
	}); err != nil {
		writeStorageErr(w, err)
		return
	}
	// The chunk is stored before the record is checked again. If the upload was
	// completed, cancelled or expired while this chunk was being written, remove
	// the chunk so it is not left behind, and do not write the old record back.
	fresh, err := s.Store.GetImportUpload(r.Context(), up.BusinessID, up.ID)
	if err != nil || fresh.Status != "open" || time.Now().After(fresh.ExpiresAt) {
		_ = s.Store.DeleteBlob(r.Context(), key)
		if err != nil && !errors.Is(err, store.ErrNotFound) {
			writeStorageErr(w, err)
			return
		}
		if err == nil && fresh.Status == "open" {
			writeErr(w, 404, "that upload was not found")
			return
		}
		if err == nil {
			writeErr(w, 400, "that upload is already complete")
			return
		}
		writeErr(w, 404, "that upload was not found")
		return
	}
	// Completion checks which chunk objects exist, so chunks sent at the same
	// time cannot lose each other. The mask is kept only as a hint.
	fresh.ReceivedMask |= 1 << uint(index)
	if err := s.Store.PutImportUpload(r.Context(), fresh); err != nil {
		writeStorageErr(w, err)
		return
	}
	writeJSON(w, 200, map[string]any{"ok": true, "index": index})
}

func readChunkBody(r *http.Request, want int) ([]byte, error) {
	defer r.Body.Close()
	ct := r.Header.Get("Content-Type")
	limit := int64(want) + 1
	if strings.HasPrefix(ct, "application/json") {
		var in struct {
			DataBase64 string `json:"dataBase64"`
		}
		if err := jsonDecodeLimit(r, &in, int64(templates.ImportChunkBytes*2)); err != nil {
			return nil, errors.New("that chunk could not be read")
		}
		raw, err := base64.StdEncoding.DecodeString(strings.TrimSpace(in.DataBase64))
		if err != nil {
			return nil, templates.ErrImportUnsafe
		}
		return raw, nil
	}
	b, err := io.ReadAll(io.LimitReader(r.Body, limit))
	if err != nil {
		return nil, errors.New("that chunk could not be read")
	}
	return b, nil
}

func allChunksReceived(u store.ImportUpload) bool {
	if u.ChunkCount <= 0 || u.ChunkCount > 32 {
		return false
	}
	var want uint32
	for i := 0; i < u.ChunkCount; i++ {
		want |= 1 << uint(i)
	}
	return u.ReceivedMask&want == want
}

func (s *Server) assembleImportUpload(r *http.Request, u store.ImportUpload) ([]byte, error) {
	if u.Status == "ready" {
		return nil, nil
	}
	if u.ChunkCount <= 0 || u.ChunkCount > 32 {
		return nil, errImportIncomplete
	}
	buf := make([]byte, 0, u.Size)
	for i := 0; i < u.ChunkCount; i++ {
		b, err := s.Store.GetBlob(r.Context(), importChunkKey(u.BusinessID, u.ID, i))
		if errors.Is(err, store.ErrNotFound) {
			return nil, errImportIncomplete
		}
		if err != nil {
			return nil, err
		}
		if len(b.Bytes) != expectedChunkLen(u, i) {
			return nil, errImportIncomplete
		}
		buf = append(buf, b.Bytes...)
	}
	if int64(len(buf)) != u.Size {
		return nil, templates.ErrImportUnsafe
	}
	if len(buf) > templates.MaxUploadBytes {
		return nil, templates.ErrImportSize
	}
	return buf, nil
}

func (s *Server) convertImportUpload(r *http.Request, u store.ImportUpload) (store.ImportUpload, templates.ImportResult, error) {
	if u.Status == "ready" {
		res := templates.ImportResult{HTML: u.ResultHTML, Name: u.ResultName, Format: u.ResultFormat, Warnings: u.ResultWarnings}
		res.Pictures = s.importPicturesFromHTML(r, u.BusinessID, res.HTML)
		return u, res, nil
	}
	data, err := s.assembleImportUpload(r, u)
	if err != nil {
		return u, templates.ImportResult{}, err
	}
	res, err := templates.ConvertUpload(u.FileName, data)
	if err != nil {
		// The file cannot be converted, so do not keep the uploaded contents.
		s.dropImportUpload(r, u)
		return u, templates.ImportResult{}, err
	}
	if err := s.storeImportPictures(r, u.BusinessID, &res); err != nil {
		s.dropImportUpload(r, u)
		return u, templates.ImportResult{}, err
	}
	for i := 0; i < u.ChunkCount; i++ {
		_ = s.Store.DeleteBlob(r.Context(), importChunkKey(u.BusinessID, u.ID, i))
	}
	u.Status = "ready"
	u.ResultHTML = res.HTML
	u.ResultName = res.Name
	u.ResultFormat = res.Format
	u.ResultWarnings = res.Warnings
	u.ReceivedMask = 0
	if err := s.Store.PutImportUpload(r.Context(), u); err != nil {
		return u, templates.ImportResult{}, err
	}
	return u, res, nil
}

// POST /v1/businesses/{id}/templates/import/uploads/{uploadId}/complete
func (s *Server) handleCompleteImportUpload(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	user, _, ok := s.requireTemplateEditorUser(w, r)
	if !ok {
		return
	}
	s.cleanupImportUploads(r, r.PathValue("id"))
	up, ok := s.loadOwnedUpload(w, r, user.ID)
	if !ok {
		return
	}
	var in struct {
		Keep bool `json:"keep"`
	}
	if r.Body != nil && r.ContentLength != 0 {
		_ = readJSONLimit(r, &in, 1024)
	}
	_, res, err := s.convertImportUpload(r, up)
	if err != nil {
		if store.IsUnavailable(err) {
			writeStorageErr(w, err)
			return
		}
		writeTemplateLimitErr(w, err)
		return
	}
	if !in.Keep {
		fresh, getErr := s.Store.GetImportUpload(r.Context(), up.BusinessID, up.ID)
		if getErr == nil {
			s.dropImportUpload(r, fresh)
		}
	}
	writeJSON(w, 200, res)
}

// DELETE /v1/businesses/{id}/templates/import/uploads/{uploadId}
func (s *Server) handleDeleteImportUpload(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	user, _, ok := s.requireTemplateEditorUser(w, r)
	if !ok {
		return
	}
	if !validImportUploadID(r.PathValue("uploadId")) {
		writeErr(w, 404, "that upload was not found")
		return
	}
	up, err := s.Store.GetImportUpload(r.Context(), r.PathValue("id"), r.PathValue("uploadId"))
	if err != nil {
		writeLookupErr(w, err, 404, "that upload was not found")
		return
	}
	if up.UserID != user.ID {
		writeErr(w, 404, "that upload was not found")
		return
	}
	s.dropImportUpload(r, up)
	writeJSON(w, 200, map[string]any{"ok": true})
}
