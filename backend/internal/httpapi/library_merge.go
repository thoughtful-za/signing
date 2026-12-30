package httpapi

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"reflect"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/thoughtful-za/signing/internal/store"
)

const (
	libraryDuplicateID = "e5a9fad36cb00d46"
	libraryTargetID    = "0fd12fd140431213daa5"
)

var libraryMergeMu sync.Mutex

func (s *Server) libraryInternalBody(w http.ResponseWriter, r *http.Request, dest any) bool {
	raw, err := io.ReadAll(io.LimitReader(r.Body, 1<<20))
	if err != nil {
		writeErr(w, 400, "could not read body")
		return false
	}
	if !s.Cfg.LocalMode {
		sig := strings.Join(r.Header[http.CanonicalHeaderKey("X-Res-Signature")], ",")
		if !checkTimedSignature(sig, forwardSecret(), func(ts string) []byte {
			return append([]byte(ts+"."), raw...)
		}) {
			writeErr(w, 401, "invalid signature")
			return false
		}
	}
	if err := json.Unmarshal(raw, dest); err != nil {
		writeErr(w, 400, "invalid json")
		return false
	}
	return true
}

func mergeRecordJSON(r store.MergeRecord) []byte {
	if r.Plain != "" {
		return []byte(r.Plain)
	}
	return []byte(r.Data)
}

func mergeHash(v any) string {
	b, _ := json.Marshal(v)
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:])
}

func mergeDecode(b []byte) (map[string]any, error) {
	d := json.NewDecoder(bytes.NewReader(b))
	d.UseNumber()
	var m map[string]any
	err := d.Decode(&m)
	return m, err
}

type mergeState struct {
	source, target store.Business
	srcRecords     []store.MergeRecord
	srcTemplates   []store.Template
	srcRaw         map[string][]byte
}

func (s *Server) loadMerge(ctx context.Context, ms store.LibraryMergeStore) (*mergeState, error) {
	st := &mergeState{srcRaw: map[string][]byte{}}
	srcID, dstID := libraryDuplicateID, libraryTargetID
	var err error
	if st.source, err = s.Store.GetBusiness(ctx, srcID); err != nil {
		return nil, fmt.Errorf("source business: %w", err)
	}
	if st.target, err = s.Store.GetBusiness(ctx, dstID); err != nil {
		return nil, fmt.Errorf("target business: %w", err)
	}
	if st.source.Name != "Thought (Pty) Ltd" || st.target.Name != "Thought (Pty) Ltd" {
		return nil, errors.New("business name does not match Thought (Pty) Ltd")
	}
	eric, err := s.Store.GetUserByEmail(ctx, "eric@am.co.za")
	if err != nil {
		return nil, err
	}
	em, err := s.Store.GetMember(ctx, dstID, eric.ID)
	if err != nil || em.Status != store.MemberActive || em.Role != store.RoleAdmin {
		return nil, errors.New("Eric is not an active Admin of the target business")
	}
	if st.target.Handle != "" && st.target.Handle != "thought" {
		return nil, errors.New("target business already has a different handle")
	}
	if st.srcRecords, err = ms.MergeRecords(ctx, srcID); err != nil {
		return nil, err
	}
	for _, r := range st.srcRecords {
		if r.PK == "BIZ#"+srcID && strings.HasPrefix(r.SK, "TEMPLATE#") {
			var t store.Template
			raw := mergeRecordJSON(r)
			if err := json.Unmarshal(raw, &t); err != nil {
				return nil, err
			}
			st.srcTemplates = append(st.srcTemplates, t)
			st.srcRaw[t.ID] = raw
		}
	}
	if len(st.srcTemplates) != 28 {
		return nil, fmt.Errorf("expected 28 source templates, found %d", len(st.srcTemplates))
	}
	sort.Slice(st.srcTemplates, func(i, j int) bool { return st.srcTemplates[i].ID < st.srcTemplates[j].ID })
	return st, nil
}

func checkMergeCopy(st *mergeState, t store.Template, dst map[string]store.MergeRecord) (bool, error) {
	r, ok := dst[t.ID]
	if !ok {
		return false, nil
	}
	a, err := mergeDecode(st.srcRaw[t.ID])
	if err != nil {
		return false, err
	}
	b, err := mergeDecode(mergeRecordJSON(r))
	if err != nil {
		return false, err
	}
	a["businessId"] = st.target.ID
	if !reflect.DeepEqual(a, b) {
		return false, fmt.Errorf("target template %s already exists with different content", t.ID)
	}
	return true, nil
}

func mergeTemplateRecords(ctx context.Context, ms store.LibraryMergeStore, bid string) (map[string]store.MergeRecord, error) {
	rs, err := ms.MergeRecords(ctx, bid)
	if err != nil {
		return nil, err
	}
	out := map[string]store.MergeRecord{}
	for _, r := range rs {
		if r.PK == "BIZ#"+bid && strings.HasPrefix(r.SK, "TEMPLATE#") {
			out[strings.TrimPrefix(r.SK, "TEMPLATE#")] = r
		}
	}
	return out, nil
}

func verifyMergeCopies(ctx context.Context, ms store.LibraryMergeStore, st *mergeState) error {
	dst, err := mergeTemplateRecords(ctx, ms, st.target.ID)
	if err != nil {
		return err
	}
	for _, t := range st.srcTemplates {
		ok, err := checkMergeCopy(st, t, dst)
		if err != nil {
			return err
		}
		if !ok {
			return fmt.Errorf("template %s has not been copied", t.ID)
		}
	}
	return nil
}

// handleInternalLibraryMerge moves the library in separate steps.
// It sends no email or WhatsApp messages.
func (s *Server) handleInternalLibraryMerge(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Action     string `json:"action"`
		BackupHash string `json:"backupHash"`
		Confirm    string `json:"confirm"`
	}
	if !s.libraryInternalBody(w, r, &in) {
		return
	}
	ms, ok := s.Store.(store.LibraryMergeStore)
	if !ok {
		writeErr(w, 500, "merge storage is unavailable")
		return
	}
	hs, ok := s.handleStore()
	if !ok {
		writeErr(w, 500, "handle storage is unavailable")
		return
	}
	libraryMergeMu.Lock()
	defer libraryMergeMu.Unlock()
	ctx := store.WithoutRequestCache(r.Context())
	srcID, dstID := libraryDuplicateID, libraryTargetID
	fail := func(err error) { writeErr(w, 409, err.Error()) }

	if in.Action == "backup" || in.Action == "inspect" {
		bs, _ := s.Store.GetBusiness(ctx, srcID)
		bt, err := s.Store.GetBusiness(ctx, dstID)
		if err != nil {
			fail(err)
			return
		}
		rs, err := ms.MergeRecords(ctx, srcID)
		if err != nil {
			fail(err)
			return
		}
		tr, err := ms.MergeRecords(ctx, dstID)
		if err != nil {
			fail(err)
			return
		}
		h, _ := hs.GetBusinessHandle(ctx, "thought")
		w.Header().Set("Cache-Control", "no-store")
		if in.Action == "inspect" {
			describe := func(xs []store.MergeRecord, bid string) map[string]int {
				m := map[string]int{}
				for _, x := range xs {
					k := "related:" + x.Type
					if x.PK == "BIZ#"+bid {
						k = "partition:" + x.Type
					}
					m[k]++
				}
				return m
			}
			writeJSON(w, 200, map[string]any{
				"source": map[string]any{"id": bs.ID, "name": bs.Name, "handle": bs.Handle, "records": describe(rs, srcID)},
				"target": map[string]any{"id": bt.ID, "name": bt.Name, "handle": bt.Handle, "records": describe(tr, dstID)},
				"handle": h,
			})
			return
		}
		writeJSON(w, 200, map[string]any{"sourceRecords": rs, "targetRecords": tr, "handle": h, "sourceHash": mergeHash(rs)})
		return
	}
	if strings.HasPrefix(in.Action, "handles-") {
		s.handleFixExistingHandles(w, ctx, ms, hs, in.Action, in.BackupHash)
		return
	}

	st, err := s.loadMerge(ctx, ms)
	if err != nil {
		fail(err)
		return
	}
	now := time.Now().UTC()
	h, herr := hs.GetBusinessHandle(ctx, "thought")
	if herr != nil || (h.BusinessID != srcID && h.BusinessID != dstID) {
		writeErr(w, 409, "unexpected owner of the thought handle")
		return
	}

	switch in.Action {
	case "copy":
		dstRecords, err := mergeTemplateRecords(ctx, ms, dstID)
		if err != nil {
			fail(err)
			return
		}
		dstTemplates, err := s.Store.ListTemplates(ctx, dstID)
		if err != nil {
			fail(err)
			return
		}
		for _, t := range st.srcTemplates {
			if t.ID == "" || t.PublicID == "" || t.Handle == "" {
				writeErr(w, 409, "source template is missing an id or handle")
				return
			}
			if len(t.Pictures) > 0 || t.PDFKey != "" || strings.Contains(t.HeaderHTML+t.BodyHTML+t.FooterHTML, "<img") {
				writeErr(w, 409, "source template has attached files; migration stopped")
				return
			}
			if _, err := checkMergeCopy(st, t, dstRecords); err != nil {
				fail(err)
				return
			}
			for _, other := range dstTemplates {
				if other.ID != t.ID && other.Handle != "" && strings.EqualFold(other.Handle, t.Handle) {
					writeErr(w, 409, "target already uses template handle "+t.Handle)
					return
				}
			}
			pub, err := hs.GetTemplatePublicID(ctx, t.PublicID)
			if err != nil || pub.TemplateID != t.ID || (pub.BusinessID != srcID && pub.BusinessID != dstID) {
				writeErr(w, 409, "unexpected public link for template "+t.ID)
				return
			}
		}
		for _, t := range st.srcTemplates {
			if err := store.ReserveTemplateHandle(ctx, s.Store, dstID, t.ID, t.Handle); err != nil {
				fail(err)
				return
			}
		}
		copied := 0
		for _, t := range st.srcTemplates {
			if _, exists := dstRecords[t.ID]; exists {
				continue
			}
			raw, err := mergeDecode(st.srcRaw[t.ID])
			if err != nil {
				fail(err)
				return
			}
			raw["businessId"] = dstID
			b, err := json.Marshal(raw)
			if err != nil {
				fail(err)
				return
			}
			cp := t
			cp.BusinessID = dstID
			if err := ms.MergeCreateRawTemplate(ctx, cp, string(b)); err != nil {
				fail(err)
				return
			}
			copied++
		}
		if err := verifyMergeCopies(ctx, ms, st); err != nil {
			fail(err)
			return
		}
		writeJSON(w, 200, map[string]any{"copied": copied, "verified": len(st.srcTemplates), "target": dstID})

	case "switch":
		if err := verifyMergeCopies(ctx, ms, st); err != nil {
			fail(err)
			return
		}
		for _, t := range st.srcTemplates {
			pub, err := hs.GetTemplatePublicID(ctx, t.PublicID)
			if err != nil {
				fail(err)
				return
			}
			if pub.TemplateID != t.ID || (pub.BusinessID != srcID && pub.BusinessID != dstID) {
				writeErr(w, 409, "unexpected public link for template "+t.ID)
				return
			}
		}
		for _, t := range st.srcTemplates {
			pub, _ := hs.GetTemplatePublicID(ctx, t.PublicID)
			pub.BusinessID = dstID
			if err := ms.MergePutPublicID(ctx, pub); err != nil {
				fail(err)
				return
			}
		}
		alias := store.BusinessHandleRecord{Handle: srcID, BusinessID: dstID, RedirectTo: "thought", UpdatedAt: now}
		created, err := hs.PutBusinessHandleIfAbsent(ctx, alias)
		if err != nil {
			fail(err)
			return
		}
		if !created {
			ex, err := hs.GetBusinessHandle(ctx, srcID)
			if err != nil || ex.BusinessID != dstID {
				writeErr(w, 409, "could not create redirect for the old business id")
				return
			}
		}
		for _, rec := range st.srcRecords {
			if rec.Type == "business-handle" && rec.PK != "BIZHANDLE#thought" {
				var old store.BusinessHandleRecord
				if err := json.Unmarshal(mergeRecordJSON(rec), &old); err != nil {
					fail(err)
					return
				}
				if old.BusinessID == srcID {
					old.BusinessID = dstID
					old.RedirectTo = "thought"
					old.UpdatedAt = now
					if err := hs.PutBusinessHandle(ctx, old); err != nil {
						fail(err)
						return
					}
				}
			}
		}
		target := st.target
		target.Handle = "thought"
		if err := s.Store.PutBusiness(ctx, target); err != nil {
			fail(err)
			return
		}
		h.BusinessID = dstID
		h.RedirectTo = ""
		h.UpdatedAt = now
		if err := hs.PutBusinessHandle(ctx, h); err != nil {
			fail(err)
			return
		}
		source := st.source
		source.Handle = ""
		if err := s.Store.PutBusiness(ctx, source); err != nil {
			fail(err)
			return
		}
		writeJSON(w, 200, map[string]any{"switched": true, "target": dstID, "handle": "thought"})

	case "delete":
		if in.Confirm != "delete-"+srcID {
			writeErr(w, 400, "deletion confirmation is missing")
			return
		}
		if in.BackupHash == "" || in.BackupHash != mergeHash(st.srcRecords) {
			writeErr(w, 409, "backup does not match the current duplicate business records")
			return
		}
		if err := verifyMergeCopies(ctx, ms, st); err != nil {
			fail(err)
			return
		}
		if h.BusinessID != dstID || st.target.Handle != "thought" {
			writeErr(w, 409, "the thought handle has not moved to the target")
			return
		}
		for _, t := range st.srcTemplates {
			pub, err := hs.GetTemplatePublicID(ctx, t.PublicID)
			if err != nil || pub.BusinessID != dstID || pub.TemplateID != t.ID {
				writeErr(w, 409, "public link has not moved for template "+t.ID)
				return
			}
		}
		var remove []store.MergeRecord
		var meta *store.MergeRecord
		for i := range st.srcRecords {
			rec := st.srcRecords[i]
			// Keep the old business id only as a redirect to the new permalinks.
			if rec.PK == "BIZHANDLE#"+srcID && rec.SK == "HANDLE" {
				var alias store.BusinessHandleRecord
				if err := json.Unmarshal(mergeRecordJSON(rec), &alias); err != nil || alias.BusinessID != dstID || alias.RedirectTo != "thought" {
					writeErr(w, 409, "old business redirect is not correct; nothing was deleted")
					return
				}
				continue
			}
			if rec.PK == "TPLHANDLE#"+srcID && rec.Type == "template-handle" {
				remove = append(remove, rec)
				continue
			}
			if rec.PK == "BIZ#"+srcID {
				switch {
				case rec.SK == "META":
					meta = &rec
					continue
				case strings.HasPrefix(rec.SK, "TEMPLATE#"), strings.HasPrefix(rec.SK, "MEMBER#"):
					remove = append(remove, rec)
					continue
				}
				switch rec.Type {
				case "admin-guard", "alertstate", "alert":
					remove = append(remove, rec)
					continue
				}
			}
			writeErr(w, 409, "duplicate business has an unexpected record of type "+rec.Type+"; nothing was deleted")
			return
		}
		deleted := 0
		for _, rec := range remove {
			if err := ms.MergeDeleteRecord(ctx, rec); err != nil {
				fail(err)
				return
			}
			deleted++
		}
		if meta != nil {
			if err := ms.MergeDeleteRecord(ctx, *meta); err != nil {
				fail(err)
				return
			}
			deleted++
		}
		writeJSON(w, 200, map[string]any{"deleted": deleted, "source": srcID, "target": dstID})
	default:
		writeErr(w, 400, "unknown merge action")
	}
}
