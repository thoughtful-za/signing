//go:build e2elocal

package httpapi

import (
	"encoding/json"
	"net/http"
	"os"
	"testing"
	"time"

	"github.com/thoughtful-za/signing/internal/config"
	"github.com/thoughtful-za/signing/internal/crypto"
	"github.com/thoughtful-za/signing/internal/notify"
	"github.com/thoughtful-za/signing/internal/signing"
	"github.com/thoughtful-za/signing/internal/store"
)

func TestLocalE2EServer(t *testing.T) {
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
	mux.HandleFunc("POST /__dev/expire", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Code string `json:"code"`
		}
		_ = json.NewDecoder(r.Body).Decode(&in)
		p, err := st.GetPackageByCode(r.Context(), in.Code)
		if err != nil {
			http.Error(w, err.Error(), 404)
			return
		}
		p.ExpiresAt = time.Now().UTC().Add(-1 * time.Hour)
		_ = st.PutPackage(r.Context(), p)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"ok":true}`))
	})
	mux.HandleFunc("POST /__dev/seed-legacy", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			BusinessID string `json:"businessId"`
			Code       string `json:"code"`
		}
		_ = json.NewDecoder(r.Body).Decode(&in)
		p := store.Package{
			ID:         "legacy-" + in.Code,
			BusinessID: in.BusinessID,
			Name:       "Legacy Pre-Release Agreement",
			Status:     store.PkgSent,
			ShortCode:  in.Code,
			PDFKey:     "packages/" + in.BusinessID + "/legacy/frozen.pdf",
		}
		_ = st.PutPackage(r.Context(), p)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"ok":true}`))
	})
	mux.HandleFunc("POST /__dev/seed-old-preview", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			BusinessID string `json:"businessId"`
			TemplateID string `json:"templateId"`
			Token      string `json:"token"`
		}
		_ = json.NewDecoder(r.Body).Decode(&in)
		now := time.Now().UTC()
		_ = st.PutTemplatePreview(r.Context(), store.TemplatePreviewLink{
			BusinessID: in.BusinessID, TemplateID: in.TemplateID, Token: in.Token, TokenHash: crypto.SHA256Hex(in.Token),
			Active: true, CreatedBy: "seed", CreatedAt: now, UpdatedAt: now,
		})
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"ok":true}`))
	})
	mux.Handle("/", h)
	addr := os.Getenv("LISTEN_ADDR")
	if addr == "" {
		addr = "127.0.0.1:18195"
	}
	t.Log(http.ListenAndServe(addr, mux))
}
