package httpapi

import (
	"bytes"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/pquerna/otp/totp"
	"github.com/thoughtful-za/signing/internal/templates"
)

func TestChunkedImportParallelChunksAndBadIDs(t *testing.T) {
	h := newHarness(t)
	biz, _ := h.readyAdmin()
	data := paddedDocx(t, 9<<20)
	st, started, raw := h.do("POST", "/api/v1/businesses/"+biz+"/templates/import/uploads", map[string]any{
		"fileName": "lease.docx", "size": len(data),
	})
	if st != 200 {
		t.Fatalf("start: %d %s", st, raw)
	}
	id := started["uploadId"].(string)
	cb := int(started["chunkBytes"].(float64))
	n := int(started["chunkCount"].(float64))

	for _, bad := range []string{"..", "%2e%2e", "ABCDEF", id + "0", "zzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzz"} {
		st, _, raw := h.putBytes("/api/v1/businesses/"+biz+"/templates/import/uploads/"+bad+"/chunks/0", data[:cb])
		if st != 404 && st != 400 && st != 405 {
			t.Fatalf("bad id %q chunk: %d %s", bad, st, raw)
		}
		st, _, raw = h.do("DELETE", "/api/v1/businesses/"+biz+"/templates/import/uploads/"+bad, nil)
		if st != 404 && st != 400 && st != 405 {
			t.Fatalf("bad id %q delete: %d %s", bad, st, raw)
		}
	}

	// Oversized chunk is refused.
	st, _, raw = h.putBytes("/api/v1/businesses/"+biz+"/templates/import/uploads/"+id+"/chunks/0", append(append([]byte{}, data[:cb]...), 1))
	if st != 400 {
		t.Fatalf("oversized chunk: %d %s", st, raw)
	}
	// Out of range index is refused.
	st, _, raw = h.putBytes(fmt.Sprintf("/api/v1/businesses/%s/templates/import/uploads/%s/chunks/%d", biz, id, n), data[:1])
	if st != 400 {
		t.Fatalf("index out of range: %d %s", st, raw)
	}
	// Complete before all chunks: refused, upload kept for retry.
	st, _, raw = h.do("POST", "/api/v1/businesses/"+biz+"/templates/import/uploads/"+id+"/complete", map[string]any{})
	if st != 400 {
		t.Fatalf("early complete: %d %s", st, raw)
	}
	if _, err := h.store.GetImportUpload(t.Context(), biz, id); err != nil {
		t.Fatal("incomplete upload should stay open for retry")
	}

	var wg sync.WaitGroup
	codes := make([]int, n)
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			end := (i + 1) * cb
			if end > len(data) {
				end = len(data)
			}
			codes[i], _, _ = h.putBytes(fmt.Sprintf("/api/v1/businesses/%s/templates/import/uploads/%s/chunks/%d", biz, id, i), data[i*cb:end])
		}(i)
	}
	wg.Wait()
	for i, c := range codes {
		if c != 200 {
			t.Fatalf("parallel chunk %d: %d", i, c)
		}
	}
	st, done, raw := h.do("POST", "/api/v1/businesses/"+biz+"/templates/import/uploads/"+id+"/complete", map[string]any{})
	if st != 200 {
		t.Fatalf("complete after parallel chunks: %d %s", st, raw)
	}
	if !bytes.Contains([]byte(done["html"].(string)), []byte("Near twenty megabyte lease")) {
		t.Fatalf("html: %v", done)
	}
	for i := 0; i < n; i++ {
		if _, err := h.store.GetBlob(t.Context(), fmt.Sprintf("tmp-imports/%s/%s/%d", biz, id, i)); err == nil {
			t.Fatalf("chunk %d left after complete", i)
		}
	}
}

func TestChunkedImportConversionFailureCleansUp(t *testing.T) {
	h := newHarness(t)
	biz, _ := h.readyAdmin()
	data := bytes.Repeat([]byte{0x00, 0x01, 0x02, 0x03}, (5<<20)/4)
	st, started, raw := h.do("POST", "/api/v1/businesses/"+biz+"/templates/import/uploads", map[string]any{
		"fileName": "broken.docx", "size": len(data),
	})
	if st != 200 {
		t.Fatalf("start: %d %s", st, raw)
	}
	id := started["uploadId"].(string)
	h.uploadChunks(biz, id, data, int(started["chunkBytes"].(float64)))
	st, _, raw = h.do("POST", "/api/v1/businesses/"+biz+"/templates/import/uploads/"+id+"/complete", map[string]any{"keep": true})
	if st != 400 {
		t.Fatalf("broken file complete: %d %s", st, raw)
	}
	if _, err := h.store.GetImportUpload(t.Context(), biz, id); err == nil {
		t.Fatal("record left after conversion failure")
	}
	for i := 0; i < 3; i++ {
		if _, err := h.store.GetBlob(t.Context(), fmt.Sprintf("tmp-imports/%s/%s/%d", biz, id, i)); err == nil {
			t.Fatalf("chunk %d left after conversion failure", i)
		}
	}
}

func TestChunkedImportCrossUserAndExpiry(t *testing.T) {
	h := newHarness(t)
	biz, _ := h.readyAdmin()
	adminCookies := h.cookie
	secret := h.addMemberSecret(biz, "Lerato Mokoena", "lerato-chunk@example.co.za", "082 555 0198", "Operations Manager", "Manager")
	payload := []byte("Lease agreement\n\nPay rent monthly.")
	h.cookie = adminCookies
	st, started, raw := h.do("POST", "/api/v1/businesses/"+biz+"/templates/import/uploads", map[string]any{
		"fileName": "lease.txt", "size": len(payload),
	})
	if st != 200 {
		t.Fatalf("start: %d %s", st, raw)
	}
	id := started["uploadId"].(string)
	h.uploadChunks(biz, id, payload, int(started["chunkBytes"].(float64)))

	h.loginAs(t, "lerato-chunk@example.co.za")
	code, _ := totp.GenerateCode(secret, time.Now())
	if st, b, _ := h.do("POST", "/api/v1/auth/2fa/login", map[string]any{"code": code}); st != 200 {
		t.Fatalf("2fa login %d %v", st, b)
	}
	st, _, raw = h.putBytes("/api/v1/businesses/"+biz+"/templates/import/uploads/"+id+"/chunks/0", payload)
	if st != 404 {
		t.Fatalf("other user chunk: %d %s", st, raw)
	}
	st, _, raw = h.do("POST", "/api/v1/businesses/"+biz+"/templates/import/uploads/"+id+"/complete", map[string]any{})
	if st != 404 {
		t.Fatalf("other user complete: %d %s", st, raw)
	}
	st, _, raw = h.do("DELETE", "/api/v1/businesses/"+biz+"/templates/import/uploads/"+id, nil)
	if st != 404 {
		t.Fatalf("other user delete: %d %s", st, raw)
	}
	st, _, raw = h.do("POST", "/api/v1/businesses/"+biz+"/templates/helper", map[string]any{"message": "use this file", "uploadId": id})
	if st != 400 {
		t.Fatalf("other user helper uploadId: %d %s", st, raw)
	}

	h.cookie = adminCookies
	for _, c := range csrfOnly(adminCookies) {
		h.csrf = c.Value
	}
	up, err := h.store.GetImportUpload(t.Context(), biz, id)
	if err != nil {
		t.Fatal("owner upload should survive other user's attempts")
	}
	up.ExpiresAt = time.Now().Add(-time.Second)
	if err := h.store.PutImportUpload(t.Context(), up); err != nil {
		t.Fatal(err)
	}
	st, _, raw = h.do("POST", "/api/v1/businesses/"+biz+"/templates/import/uploads/"+id+"/complete", map[string]any{})
	if st != 404 {
		t.Fatalf("expired complete: %d %s", st, raw)
	}
	if _, err := h.store.GetBlob(t.Context(), "tmp-imports/"+biz+"/"+id+"/0"); err == nil {
		t.Fatal("expired chunk should be removed when touched")
	}
	_ = templates.MaxUploadBytes
}
