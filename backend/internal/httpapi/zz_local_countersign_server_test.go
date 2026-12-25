//go:build e2elocal

package httpapi

import (
	"encoding/json"
	"net/http"
	"os"
	"testing"

	"github.com/thoughtful-za/signing/internal/config"
	"github.com/thoughtful-za/signing/internal/notify"
	"github.com/thoughtful-za/signing/internal/signing"
	"github.com/thoughtful-za/signing/internal/store"
)

// Local-only server for end-to-end checks with made-up data. Never deployed.
func TestLocalCountersignServer(t *testing.T) {
	cfg, err := config.Load()
	if err != nil {
		t.Fatal(err)
	}
	st := store.NewMemory()
	n := notify.NewMemory()
	signer, err := signing.NewLocalSigner()
	if err != nil {
		t.Fatal(err)
	}
	h := New(cfg, st, n, signer).Handler()
	mux := http.NewServeMux()
	mux.HandleFunc("GET /__dev/messages", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(n.Messages)
	})
	// Makes the next seal fail by dropping the frozen PDF, to test the retry.
	mux.HandleFunc("POST /__dev/break-frozen", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			BusinessID string `json:"businessId"`
			PackageID  string `json:"packageId"`
		}
		_ = json.NewDecoder(r.Body).Decode(&in)
		p, err := st.GetPackage(r.Context(), in.BusinessID, in.PackageID)
		if err != nil {
			http.Error(w, err.Error(), 404)
			return
		}
		if r.URL.Query().Get("restore") == "1" {
			if b, err := os.ReadFile("/tmp/cs-frozen-" + p.ID); err == nil {
				_ = st.PutBlob(r.Context(), store.Blob{Key: p.PDFKey, ContentType: "application/pdf", Bytes: b})
			}
		} else {
			if b, err := st.GetBlob(r.Context(), p.PDFKey); err == nil {
				_ = os.WriteFile("/tmp/cs-frozen-"+p.ID, b.Bytes, 0o600)
			}
			_ = st.PutBlob(r.Context(), store.Blob{Key: p.PDFKey, ContentType: "application/pdf", Bytes: []byte("broken")})
		}
		_, _ = w.Write([]byte(`{"ok":true}`))
	})
	mux.Handle("/", h)
	addr := os.Getenv("LISTEN_ADDR")
	if addr == "" {
		addr = "127.0.0.1:18437"
	}
	t.Log(http.ListenAndServe(addr, mux))
}
