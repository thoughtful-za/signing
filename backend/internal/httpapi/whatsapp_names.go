package httpapi

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"time"

	"github.com/thoughtful-za/signing/internal/store"
)

// handleWhatsAppContactNames returns names Signing.co.za holds for the given
// phones. It uses the same private authentication as the WhatsApp inbox and
// is used by the operator's backfill script.
func (s *Server) handleWhatsAppContactNames(w http.ResponseWriter, r *http.Request) {
	raw, err := io.ReadAll(io.LimitReader(r.Body, (64<<10)+1))
	if err != nil || len(raw) > 64<<10 {
		writeErr(w, 400, "invalid request")
		return
	}
	if !s.authenticateWhatsAppInbox(w, r, raw) {
		return
	}
	var in struct {
		Phones []string `json:"phones"`
	}
	if json.Unmarshal(raw, &in) != nil || len(in.Phones) > 200 {
		writeErr(w, 400, "invalid request")
		return
	}
	st, ok := s.Store.(store.ContactNameStore)
	if !ok {
		writeErr(w, 503, "contact names unavailable")
		return
	}
	names, err := st.ContactNames(r.Context(), in.Phones)
	if err != nil {
		writeStorageErr(w, err)
		return
	}
	writeJSON(w, 200, map[string]any{"names": names})
}

// syncWhatsAppContactName fills in a generic Respond.io name after the user
// saves or verifies their name. Only an existing contact is changed.
func (s *Server) syncWhatsAppContactName(ctx context.Context, phone string) {
	if phone == "" {
		return
	}
	if syncer, ok := s.Notify.(interface {
		SyncRespondContactName(context.Context, string)
	}); ok {
		c, cancel := context.WithTimeout(context.WithoutCancel(ctx), 4*time.Second)
		defer cancel()
		syncer.SyncRespondContactName(c, phone)
	}
}
