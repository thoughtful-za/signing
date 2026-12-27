package httpapi

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/thoughtful-za/signing/internal/templates"
)

func paddedDocx(t *testing.T, pad int) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	w, err := zw.Create("word/document.xml")
	if err != nil {
		t.Fatal(err)
	}
	_, _ = w.Write([]byte(`<?xml version="1.0"?><w:document xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main"><w:body><w:p><w:r><w:t>Near twenty megabyte lease</w:t></w:r></w:p></w:body></w:document>`))
	hw, err := zw.CreateHeader(&zip.FileHeader{Name: "word/media/pad.bin", Method: zip.Store})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := hw.Write(bytes.Repeat([]byte("P"), pad)); err != nil {
		t.Fatal(err)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func (h *harness) putBytes(path string, body []byte) (int, map[string]any, []byte) {
	h.t.Helper()
	req, err := http.NewRequest(http.MethodPut, h.srv.URL+path, bytes.NewReader(body))
	if err != nil {
		h.t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/octet-stream")
	req.Header.Set("X-CSRF-Token", h.csrf)
	for _, c := range h.cookie {
		req.AddCookie(c)
	}
	res, err := h.client.Do(req)
	if err != nil {
		h.t.Fatal(err)
	}
	defer res.Body.Close()
	h.capture(res)
	raw, _ := io.ReadAll(res.Body)
	var parsed map[string]any
	_ = json.Unmarshal(raw, &parsed)
	return res.StatusCode, parsed, raw
}

func (h *harness) uploadChunks(biz, uploadID string, data []byte, chunkBytes int) {
	h.t.Helper()
	for i, off := 0, 0; off < len(data); i, off = i+1, off+chunkBytes {
		end := off + chunkBytes
		if end > len(data) {
			end = len(data)
		}
		st, body, raw := h.putBytes("/api/v1/businesses/"+biz+"/templates/import/uploads/"+uploadID+"/chunks/"+chunkIndex(i), data[off:end])
		if st != 200 {
			h.t.Fatalf("chunk %d: %d %s %v", i, st, raw, body)
		}
	}
}

func chunkIndex(n int) string {
	if n == 0 {
		return "0"
	}
	var b [12]byte
	i := len(b)
	for n > 0 {
		i--
		b[i] = byte('0' + n%10)
		n /= 10
	}
	return string(b[i:])
}

func TestChunkedImportNear20MB(t *testing.T) {
	h := newHarness(t)
	biz, _ := h.readyAdmin()
	data := paddedDocx(t, 19<<20)
	if len(data) <= 18<<20 || len(data) > templates.MaxUploadBytes {
		t.Fatalf("fixture size %d", len(data))
	}

	st, started, raw := h.do("POST", "/api/v1/businesses/"+biz+"/templates/import/uploads", map[string]any{
		"fileName": "lease.docx", "size": len(data),
	})
	if st != 200 {
		t.Fatalf("start: %d %s", st, raw)
	}
	uploadID, _ := started["uploadId"].(string)
	chunkBytes := int(started["chunkBytes"].(float64))
	h.uploadChunks(biz, uploadID, data, chunkBytes)

	st, done, raw := h.do("POST", "/api/v1/businesses/"+biz+"/templates/import/uploads/"+uploadID+"/complete", map[string]any{})
	if st != 200 {
		t.Fatalf("complete: %d %s", st, raw)
	}
	html, _ := done["html"].(string)
	if !strings.Contains(html, "Near twenty megabyte lease") {
		t.Fatalf("html: %s", html)
	}
	if _, err := h.store.GetImportUpload(t.Context(), biz, uploadID); err == nil {
		t.Fatal("upload record should be cleaned up after import")
	}
	if _, err := h.store.GetBlob(t.Context(), "tmp-imports/"+biz+"/"+uploadID+"/0"); err == nil {
		t.Fatal("chunk blob should be cleaned up after import")
	}
}

func TestChunkedImportRejectsOver20MB(t *testing.T) {
	h := newHarness(t)
	biz, _ := h.readyAdmin()
	st, body, raw := h.do("POST", "/api/v1/businesses/"+biz+"/templates/import/uploads", map[string]any{
		"fileName": "huge.docx", "size": templates.MaxUploadBytes + 1,
	})
	if st != 400 {
		t.Fatalf("over limit: %d %s", st, raw)
	}
	msg, _ := body["error"].(string)
	if !strings.Contains(msg, "20 MB") {
		t.Fatalf("error should name 20 MB: %s", raw)
	}

	big := bytes.Repeat([]byte("A"), templates.MaxUploadBytes+1)
	_, err := templates.ConvertUpload("huge.txt", big)
	if err != templates.ErrImportSize {
		t.Fatalf("convert over limit: %v", err)
	}
}

func TestChunkedImportRefusesCrossBusinessAndCleansAbandoned(t *testing.T) {
	h := newHarness(t)
	biz, _ := h.readyAdmin()
	st, created, raw := h.do("POST", "/api/v1/businesses", map[string]any{"name": "Other Co", "title": "Administrator"})
	if st != 200 {
		t.Fatalf("second business: %d %s", st, raw)
	}
	other := created["business"].(map[string]any)["id"].(string)

	payload := []byte("Lease agreement\n\nPay rent monthly.")
	st, started, raw := h.do("POST", "/api/v1/businesses/"+biz+"/templates/import/uploads", map[string]any{
		"fileName": "lease.txt", "size": len(payload),
	})
	if st != 200 {
		t.Fatalf("start: %d %s", st, raw)
	}
	uploadID := started["uploadId"].(string)
	chunkBytes := int(started["chunkBytes"].(float64))
	h.uploadChunks(biz, uploadID, payload, chunkBytes)

	st, _, raw = h.putBytes("/api/v1/businesses/"+other+"/templates/import/uploads/"+uploadID+"/chunks/0", payload)
	if st != 404 {
		t.Fatalf("cross-business chunk: %d %s", st, raw)
	}
	st, _, raw = h.do("POST", "/api/v1/businesses/"+other+"/templates/import/uploads/"+uploadID+"/complete", map[string]any{})
	if st != 404 {
		t.Fatalf("cross-business complete: %d %s", st, raw)
	}

	st, done, raw := h.do("POST", "/api/v1/businesses/"+biz+"/templates/import/uploads/"+uploadID+"/complete", map[string]any{})
	if st != 200 {
		t.Fatalf("owner complete: %d %s", st, raw)
	}
	if !strings.Contains(done["html"].(string), "Lease agreement") {
		t.Fatalf("html: %v", done)
	}

	st, started, raw = h.do("POST", "/api/v1/businesses/"+biz+"/templates/import/uploads", map[string]any{
		"fileName": "lease.txt", "size": len(payload),
	})
	if st != 200 {
		t.Fatalf("start abandoned: %d %s", st, raw)
	}
	abandoned := started["uploadId"].(string)
	h.uploadChunks(biz, abandoned, payload, int(started["chunkBytes"].(float64)))
	up, err := h.store.GetImportUpload(t.Context(), biz, abandoned)
	if err != nil {
		t.Fatal(err)
	}
	up.ExpiresAt = time.Now().Add(-time.Minute)
	if err := h.store.PutImportUpload(t.Context(), up); err != nil {
		t.Fatal(err)
	}
	st, _, raw = h.do("POST", "/api/v1/businesses/"+biz+"/templates/import/uploads", map[string]any{
		"fileName": "next.txt", "size": 12,
	})
	if st != 200 {
		t.Fatalf("cleanup trigger: %d %s", st, raw)
	}
	if _, err := h.store.GetImportUpload(t.Context(), biz, abandoned); err == nil {
		t.Fatal("abandoned upload record should be cleaned up")
	}
	if _, err := h.store.GetBlob(t.Context(), "tmp-imports/"+biz+"/"+abandoned+"/0"); err == nil {
		t.Fatal("abandoned chunk should be cleaned up")
	}
}

func TestDirectImportStillWorksForSmallFiles(t *testing.T) {
	h := newHarness(t)
	biz, _ := h.readyAdmin()
	st, body, raw := h.do("POST", "/api/v1/businesses/"+biz+"/templates/import", map[string]any{
		"fileName": "lease.txt", "fileBase64": "TGVhc2UgYWdyZWVtZW50CgpQYXkgcmVudCBtb250aGx5Lg==",
	})
	if st != 200 {
		t.Fatalf("direct import: %d %s", st, raw)
	}
	if !strings.Contains(body["html"].(string), "Lease agreement") {
		t.Fatalf("html: %v", body)
	}
}

func TestChunkedImportClerkForbidden(t *testing.T) {
	h := newHarness(t)
	biz, _ := h.readyAdmin()
	_ = h.addMember(biz, "Sipho Dlamini", "sipho-chunk@example.co.za", "082 555 0199", "Clerk Desk", "Clerk", true)
	h.loginAs(t, "sipho-chunk@example.co.za")
	st, _, raw := h.do("POST", "/api/v1/businesses/"+biz+"/templates/import/uploads", map[string]any{
		"fileName": "lease.txt", "size": 12,
	})
	if st != 403 {
		t.Fatalf("clerk start: %d %s", st, raw)
	}
}
