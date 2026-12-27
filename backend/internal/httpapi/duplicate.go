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

func writeDupErr(w http.ResponseWriter, err error) {
	if store.IsUnavailable(err) {
		writeStorageErr(w, err)
		return
	}
	var de *packages.DuplicateError
	if errors.As(err, &de) {
		out := map[string]any{"error": de.Msg}
		if de.Code != "" {
			out["code"] = de.Code
		}
		for k, v := range de.Extra {
			out[k] = v
		}
		writeJSON(w, de.Status, out)
		return
	}
	if writePlanLimit(w, err) {
		return
	}
	writeErr(w, 400, err.Error())
}

// loadDuplicateSource loads the package to duplicate if the caller may see it,
// including when it is in the Trash (only an Admin or Filer can see the Trash).
func (s *Server) loadDuplicateSource(w http.ResponseWriter, r *http.Request) (store.Member, store.Business, store.Package, bool) {
	_, m, b, ok := s.memberOf(w, r, r.PathValue("id"))
	if !ok {
		return store.Member{}, store.Business{}, store.Package{}, false
	}
	p, err := s.Store.GetPackage(r.Context(), m.BusinessID, r.PathValue("pid"))
	if err != nil {
		writeLookupErr(w, err, 404, "document not found")
		return store.Member{}, store.Business{}, store.Package{}, false
	}
	seen, serr := s.canSeePackage(r, m, p)
	if serr != nil {
		writeStorageErr(w, serr)
		return store.Member{}, store.Business{}, store.Package{}, false
	}
	if !seen {
		writeErr(w, 403, "you cannot view this document")
		return store.Member{}, store.Business{}, store.Package{}, false
	}
	return m, b, p, true
}

func (s *Server) handleDuplicatePreview(w http.ResponseWriter, r *http.Request) {
	m, _, p, ok := s.loadDuplicateSource(w, r)
	if !ok {
		return
	}
	prev, err := s.Packages.DuplicatePreview(r.Context(), m, p)
	if err != nil {
		writeDupErr(w, err)
		return
	}
	writeJSON(w, 200, prev)
}

func (s *Server) handleDuplicatePackage(w http.ResponseWriter, r *http.Request) {
	m, b, p, ok := s.loadDuplicateSource(w, r)
	if !ok {
		return
	}
	raw, err := io.ReadAll(io.LimitReader(r.Body, 1<<20))
	_ = r.Body.Close()
	if err != nil {
		writeErr(w, 400, "invalid request")
		return
	}
	var in packages.DuplicateInput
	if len(bytes.TrimSpace(raw)) > 0 {
		if err := json.Unmarshal(raw, &in); err != nil {
			writeErr(w, 400, "invalid request")
			return
		}
	}
	key := strings.TrimSpace(r.Header.Get("Idempotency-Key"))
	if key == "" {
		res, err := s.Packages.Duplicate(r.Context(), m, b, p, in)
		if err != nil {
			writeDupErr(w, err)
			return
		}
		writeJSON(w, 201, res)
		return
	}
	s.idempotentDuplicate(w, r, m, b, p, in, raw, key)
}

// idempotentDuplicate gives POST .../duplicate the same Idempotency-Key
// and a repeat returns the duplicate made the first time.
func (s *Server) idempotentDuplicate(w http.ResponseWriter, r *http.Request, m store.Member, b store.Business, src store.Package, in packages.DuplicateInput, raw []byte, key string) {
	ids, ok := s.Store.(store.IdempotencyStore)
	if !ok {
		writeErr(w, 400, "Idempotency-Key is not supported on this server")
		return
	}
	if len(key) > maxIdempotencyKeyLen {
		writeErr(w, 400, "Idempotency-Key must be 1 to 200 characters")
		return
	}
	for _, c := range key {
		if c < 0x21 || c > 0x7e {
			writeErr(w, 400, "Idempotency-Key may only contain letters, numbers and punctuation")
			return
		}
	}
	var generic any
	_ = json.Unmarshal(raw, &generic)
	canon, _ := json.Marshal(generic)
	reqHash := crypto.SHA256Hex("duplicate:" + src.ID + ":" + string(canon))
	caller := "user:" + m.UserID
	if _, _, k, cerr := s.current(r); cerr == nil && k != nil {
		caller = "key:" + k.ID
	}
	reply := func(np store.Package, replay bool) {
		prev, err := s.Packages.DuplicatePreview(r.Context(), m, src)
		if err != nil {
			writeDupErr(w, err)
			return
		}
		view, err := s.Packages.DuplicateCheck(r.Context(), m, np)
		res := map[string]any{
			"package": np, "duplicatedFrom": src.ID, "wordingUsed": np.DuplicateWording,
			"wording": prev.Wording, "needsCheck": np.DuplicateNeedsCheck, "pinNeeded": np.DuplicatePINNeeded,
		}
		if err == nil {
			res["teamValues"] = view.TeamValues
			res["nameMentionsOldClient"] = view.NameMentionsOldClient
			res["messageMentionsOldClient"] = view.MessageMentionsOldClient
		}
		if replay {
			w.Header().Set("Idempotent-Replayed", "true")
			res["idempotentReplay"] = true
			writeJSON(w, 200, res)
			return
		}
		writeJSON(w, 201, res)
	}
	create := func(rec store.IdempotencyRecord) {
		in.PresetID = rec.PackageID
		res, err := s.Packages.Duplicate(r.Context(), m, b, src, in)
		if err != nil {
			failed := rec
			failed.PackageID = ""
			failed.Done = true
			_, _ = ids.ReplaceIdempotency(r.Context(), rec, failed)
			writeDupErr(w, err)
			return
		}
		done := rec
		done.Done = true
		_, _ = ids.ReplaceIdempotency(r.Context(), rec, done)
		writeJSON(w, 201, res)
	}
	pkgID, err := crypto.RandomHex(10)
	if err != nil {
		writeErr(w, 500, "could not duplicate the package")
		return
	}
	rec := store.IdempotencyRecord{BusinessID: m.BusinessID, Caller: caller, Key: key, RequestHash: reqHash, PackageID: pkgID, CreatedAt: time.Now().UTC()}
	created, err := ids.PutIdempotencyIfAbsent(r.Context(), rec)
	if err != nil {
		writeErr(w, 500, "could not duplicate the package")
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
			nextID, err := crypto.RandomHex(10)
			if err != nil {
				writeErr(w, 500, "could not duplicate the package")
				return
			}
			next := store.IdempotencyRecord{BusinessID: m.BusinessID, Caller: caller, Key: key, RequestHash: reqHash, PackageID: nextID, CreatedAt: time.Now().UTC()}
			ok, err := ids.ReplaceIdempotency(r.Context(), prev, next)
			if err != nil {
				writeErr(w, 500, "could not duplicate the package")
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
		np, err := s.Store.GetPackage(r.Context(), m.BusinessID, prev.PackageID)
		if err == nil {
			reply(np, true)
			return
		}
		if !errors.Is(err, store.ErrNotFound) {
			writeErr(w, 500, "could not load the package")
			return
		}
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

func (s *Server) loadOwnDuplicate(w http.ResponseWriter, r *http.Request) (store.Member, store.Package, bool) {
	_, m, _, ok := s.memberOf(w, r, r.PathValue("id"))
	if !ok {
		return store.Member{}, store.Package{}, false
	}
	p, err := s.Store.GetPackage(r.Context(), m.BusinessID, r.PathValue("pid"))
	if err != nil {
		writeLookupErr(w, err, 404, "document not found")
		return store.Member{}, store.Package{}, false
	}
	seen, serr := s.canSeePackage(r, m, p)
	if serr != nil {
		writeStorageErr(w, serr)
		return store.Member{}, store.Package{}, false
	}
	if !seen {
		writeErr(w, 403, "you cannot view this document")
		return store.Member{}, store.Package{}, false
	}
	return m, p, true
}

func (s *Server) handleGetDuplicateCheck(w http.ResponseWriter, r *http.Request) {
	m, p, ok := s.loadOwnDuplicate(w, r)
	if !ok {
		return
	}
	v, err := s.Packages.DuplicateCheck(r.Context(), m, p)
	if err != nil {
		writeDupErr(w, err)
		return
	}
	writeJSON(w, 200, v)
}

func (s *Server) handleConfirmDuplicateCheck(w http.ResponseWriter, r *http.Request) {
	m, p, ok := s.loadOwnDuplicate(w, r)
	if !ok {
		return
	}
	var in packages.DuplicateCheckInput
	if err := readJSON(r, &in); err != nil {
		writeErr(w, 400, "invalid request")
		return
	}
	v, np, err := s.Packages.ConfirmDuplicateCheck(r.Context(), m, p, in)
	if err != nil {
		writeDupErr(w, err)
		return
	}
	writeJSON(w, 200, map[string]any{"check": v, "package": np})
}
