package httpapi

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/thoughtful-za/signing/internal/crypto"
	"github.com/thoughtful-za/signing/internal/packages"
	"github.com/thoughtful-za/signing/internal/store"
)

const maxIdempotencyKeyLen = 200

// idempotentDraft handles POST /packages when the caller sends an
// Idempotency-Key header. The key is scoped to the business and the caller
// (the signed-in user, or the API key used). Repeating the same request with
// the same key returns the package created the first time instead of making a
// second draft.
func (s *Server) idempotentDraft(w http.ResponseWriter, r *http.Request, m store.Member, b store.Business, key string) {
	ids, ok := s.Store.(store.IdempotencyStore)
	if !ok {
		writeErr(w, 400, "Idempotency-Key is not supported on this server")
		return
	}
	key = strings.TrimSpace(key)
	if key == "" || len(key) > maxIdempotencyKeyLen {
		writeErr(w, 400, "Idempotency-Key must be 1 to 200 characters")
		return
	}
	for _, c := range key {
		if c < 0x21 || c > 0x7e {
			writeErr(w, 400, "Idempotency-Key may only contain letters, numbers and punctuation")
			return
		}
	}
	raw, err := io.ReadAll(io.LimitReader(r.Body, 1<<20))
	_ = r.Body.Close()
	if err != nil {
		writeErr(w, 400, "invalid request")
		return
	}
	var in packages.DraftInput
	if len(bytes.TrimSpace(raw)) > 0 {
		if err := json.Unmarshal(raw, &in); err != nil {
			writeErr(w, 400, "invalid request")
			return
		}
	}
	// Hash the parsed body with sorted keys, so the same request written with
	// different spacing or key order still counts as the same request.
	var generic any
	_ = json.Unmarshal(raw, &generic)
	canon, _ := json.Marshal(generic)
	reqHash := crypto.SHA256Hex(string(canon))

	caller := "user:" + m.UserID
	if _, _, k, cerr := s.current(r); cerr == nil && k != nil {
		caller = "key:" + k.ID
	}

	create := func(rec store.IdempotencyRecord) {
		in.PresetID = rec.PackageID
		p, auto, err := s.Packages.Draft(r.Context(), m, b, in)
		if err != nil {
			// Nothing was created, so free the key for a corrected retry.
			failed := rec
			failed.PackageID = ""
			failed.Done = true
			_, _ = ids.ReplaceIdempotency(r.Context(), rec, failed)
			writeErr(w, 400, err.Error())
			return
		}
		s.syncPackageToClients(r.Context(), p)
		done := rec
		done.Done = true
		_, _ = ids.ReplaceIdempotency(r.Context(), rec, done)
		writeJSON(w, 200, map[string]any{"package": p, "autoSign": auto})
	}

	pkgID, err := crypto.RandomHex(10)
	if err != nil {
		writeErr(w, 500, "could not create the package")
		return
	}
	rec := store.IdempotencyRecord{
		BusinessID: m.BusinessID, Caller: caller, Key: key, RequestHash: reqHash,
		PackageID: pkgID, CreatedAt: time.Now().UTC(),
	}
	created, err := ids.PutIdempotencyIfAbsent(r.Context(), rec)
	if err != nil {
		writeErr(w, 500, "could not create the package")
		return
	}
	if created {
		create(rec)
		return
	}

	for attempt := 0; attempt < 20; attempt++ {
		prev, err := ids.GetIdempotency(r.Context(), m.BusinessID, caller, key)
		if err != nil {
			writeErr(w, 500, "could not check the Idempotency-Key")
			return
		}
		if prev.Done && prev.PackageID == "" {
			// The first try failed before creating anything. Take the key over.
			nextID, err := crypto.RandomHex(10)
			if err != nil {
				writeErr(w, 500, "could not create the package")
				return
			}
			next := store.IdempotencyRecord{BusinessID: m.BusinessID, Caller: caller, Key: key, RequestHash: reqHash, PackageID: nextID, CreatedAt: time.Now().UTC()}
			ok, err := ids.ReplaceIdempotency(r.Context(), prev, next)
			if err != nil {
				writeErr(w, 500, "could not create the package")
				return
			}
			if !ok {
				continue
			}
			create(next)
			return
		}
		if prev.RequestHash != reqHash {
			writeErr(w, 409, "this Idempotency-Key was already used with a different request; use a new key")
			return
		}
		p, err := s.Store.GetPackage(r.Context(), m.BusinessID, prev.PackageID)
		if err == nil {
			var tmpls []store.Template
			for _, id := range p.TemplateIDs {
				if t, err := s.Store.GetTemplate(r.Context(), m.BusinessID, id); err == nil {
					tmpls = append(tmpls, t)
				}
			}
			w.Header().Set("Idempotent-Replayed", "true")
			writeJSON(w, 200, map[string]any{"package": p, "autoSign": packages.EvaluateAutoSign(tmpls, p.Fields), "idempotentReplay": true})
			return
		}
		if !errors.Is(err, store.ErrNotFound) {
			writeErr(w, 500, "could not load the package")
			return
		}
		// The first request is still creating the package, or it stopped before
		// saving it. Wait a moment; if it never appears, finish it with the same id.
		if attempt < 10 {
			time.Sleep(100 * time.Millisecond)
			continue
		}
		if time.Since(prev.CreatedAt) < time.Minute {
			writeErr(w, 409, "a request with this Idempotency-Key is still being processed; try again in a moment")
			return
		}
		create(prev)
		return
	}
	writeErr(w, 409, "a request with this Idempotency-Key is still being processed; try again in a moment")
}
