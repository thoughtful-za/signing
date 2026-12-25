package httpapi

import (
	"context"
	"errors"
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/thoughtful-za/signing/internal/business"
	"github.com/thoughtful-za/signing/internal/pdf"
	"github.com/thoughtful-za/signing/internal/store"
)

// Copying a Specimen from another business.
//
// A person can copy their own saved signature or initials from one of their
// other businesses into the business they are looking at, so they do not have
// to draw it again. The copy is saved exactly like a normal save of that part:
// it adds a new version and keeps the other image as it is. It never enables
// the Specimen.
//
// Rules:
//   - Browser sessions only. An API key stays inside its own business, so both
//     routes refuse it with 403.
//   - Only the signed-in person's own Specimens, and only from businesses where
//     they are an active member and which they could open under the usual 2FA
//     rule. A source business that no longer exists is not offered.
//   - Older Specimens saved one drawing as both images. Such initials are a
//     copy of the signature and are never offered as real initials.
//   - The image bytes are written to a new key inside the target business.
//     The two businesses never share a storage key.
//   - The version history records the copy without naming the source business,
//     so nobody in the target business can learn which other businesses the
//     person belongs to.

type specimenCopySource struct {
	BusinessID   string    `json:"businessId"`
	BusinessName string    `json:"businessName"`
	PNG          string    `json:"png"`
	SavedAt      time.Time `json:"savedAt"`
}

func copyPartName(part string) string {
	if part == business.SpecimenPartInitials {
		return "initials"
	}
	return "signature"
}

// specimenSessionMember checks a browser session and the caller's active
// membership of the target business, and refuses API keys.
func (s *Server) specimenSessionMember(w http.ResponseWriter, r *http.Request, businessID string) (store.User, store.Member, bool) {
	u, sess, key, ok := s.requireUserOrKey(w, r)
	if !ok {
		return store.User{}, store.Member{}, false
	}
	if key != nil {
		writeErrCode(w, 403, "session_required", "copying a Specimen from another business works only on the Signing.co.za website while you are signed in, not with an API key")
		return store.User{}, store.Member{}, false
	}
	if _, _, _, ok = s.checkSessionGates(w, u, sess, nil, true); !ok {
		return store.User{}, store.Member{}, false
	}
	m, _, err := s.Business.Accessible(r.Context(), u, businessID)
	if err != nil {
		writeBizErr(w, 403, err)
		return store.User{}, store.Member{}, false
	}
	return u, m, true
}

// sourceSpecimenPart returns the stored key and bytes of one part of the
// person's own Specimen in a source business, or ok=false when there is
// nothing that may be copied.
func (s *Server) sourceSpecimenPart(ctx context.Context, businessID, userID, part string) (key string, raw []byte, savedAt time.Time, ok bool, ferr error) {
	spec, err := s.Store.GetSpecimen(ctx, businessID, userID)
	if err != nil {
		if !errors.Is(err, store.ErrNotFound) {
			return "", nil, time.Time{}, false, err
		}
		return "", nil, time.Time{}, false, nil
	}
	key = spec.SignatureKey
	if part == business.SpecimenPartInitials {
		key = spec.InitialsKey
	}
	if key == "" {
		return "", nil, time.Time{}, false, nil
	}
	b, err := s.Store.GetBlob(ctx, key)
	if err != nil && !errors.Is(err, store.ErrNotFound) {
		return "", nil, time.Time{}, false, err
	}
	if err != nil || len(b.Bytes) == 0 || pdf.IsBlankMark(b.Bytes) {
		return "", nil, time.Time{}, false, nil
	}
	if part == business.SpecimenPartInitials && spec.SignatureKey != "" {
		sb, serr := s.Store.GetBlob(ctx, spec.SignatureKey)
		if serr != nil && !errors.Is(serr, store.ErrNotFound) {
			return "", nil, time.Time{}, false, serr
		}
		if serr == nil && pdf.SpecimenImagesSame(sb.Bytes, b.Bytes) {
			// Older Specimen: the initials are the signature drawn once.
			return "", nil, time.Time{}, false, nil
		}
	}
	savedAt = spec.UpdatedAt
	vers, verr := s.Store.ListSpecimenVersions(ctx, businessID, userID)
	if verr == nil {
		var latest time.Time
		for _, v := range vers {
			vk := v.SignatureKey
			if part == business.SpecimenPartInitials {
				vk = v.InitialsKey
			}
			if vk == key && v.CreatedAt.After(latest) {
				latest = v.CreatedAt
			}
		}
		if !latest.IsZero() {
			savedAt = latest
		}
	} else if verr != nil {
		return "", nil, time.Time{}, false, verr
	}
	return key, b.Bytes, savedAt, true, nil
}

// listSpecimenCopySources returns the person's other businesses that have the
// requested part saved and that the person may open.
func (s *Server) listSpecimenCopySources(ctx context.Context, u store.User, targetID, part string) ([]specimenCopySource, error) {
	out := []specimenCopySource{}
	mems, err := s.Store.ListMemberships(ctx, u.ID)
	if err != nil {
		return nil, err
	}
	for _, m := range mems {
		if m.BusinessID == targetID || m.UserID != u.ID || m.Status != store.MemberActive {
			continue
		}
		b, err := s.Store.GetBusiness(ctx, m.BusinessID)
		if err != nil {
			if errors.Is(err, store.ErrNotFound) {
				continue
			}
			return nil, err
		}
		if business.Needs2FA(m.Role, m.SpecimenEnabled, b.Require2FAAll) && !u.TOTPEnabled {
			continue
		}
		_, raw, savedAt, ok, ferr := s.sourceSpecimenPart(ctx, m.BusinessID, u.ID, part)
		if ferr != nil {
			return nil, ferr
		}
		if !ok {
			continue
		}
		out = append(out, specimenCopySource{
			BusinessID:   b.ID,
			BusinessName: b.Name,
			PNG:          pdf.SpecimenImageDataURL(raw),
			SavedAt:      savedAt,
		})
	}
	sort.Slice(out, func(i, j int) bool {
		if !out[i].SavedAt.Equal(out[j].SavedAt) {
			return out[i].SavedAt.After(out[j].SavedAt)
		}
		return strings.ToLower(out[i].BusinessName) < strings.ToLower(out[j].BusinessName)
	})
	return out, nil
}

func readCopyPart(w http.ResponseWriter, part string) (string, bool) {
	part = strings.ToLower(strings.TrimSpace(part))
	if part != business.SpecimenPartSignature && part != business.SpecimenPartInitials {
		writeErr(w, 400, "part must be signature or initials")
		return "", false
	}
	return part, true
}

// handleSpecimenCopySources lists the caller's other businesses that have a
// saved signature or initials they can copy into this business.
func (s *Server) handleSpecimenCopySources(w http.ResponseWriter, r *http.Request) {
	targetID := r.PathValue("id")
	u, _, ok := s.specimenSessionMember(w, r, targetID)
	if !ok {
		return
	}
	part, ok := readCopyPart(w, r.URL.Query().Get("part"))
	if !ok {
		return
	}
	sources, err := s.listSpecimenCopySources(r.Context(), u, targetID, part)
	if err != nil {
		writeStorageErr(w, err)
		return
	}
	writeJSON(w, 200, map[string]any{"part": part, "sources": sources})
}

// handleCopySpecimen copies the caller's own saved signature or initials from
// one of their other businesses into this business as a new version.
func (s *Server) handleCopySpecimen(w http.ResponseWriter, r *http.Request) {
	targetID := r.PathValue("id")
	u, m, ok := s.specimenSessionMember(w, r, targetID)
	if !ok {
		return
	}
	var in struct {
		Part             string `json:"part"`
		SourceBusinessID string `json:"sourceBusinessId"`
	}
	if err := readJSON(r, &in); err != nil {
		writeErr(w, 400, "invalid request")
		return
	}
	part, ok := readCopyPart(w, in.Part)
	if !ok {
		return
	}
	src := strings.TrimSpace(in.SourceBusinessID)
	if src == "" {
		writeErr(w, 400, "choose the business to copy from")
		return
	}
	if src == targetID {
		writeErr(w, 400, "choose one of your other businesses")
		return
	}
	// The source must be one the list would offer, checked again now.
	allowed := false
	sources, lerr := s.listSpecimenCopySources(r.Context(), u, targetID, part)
	if lerr != nil {
		writeStorageErr(w, lerr)
		return
	}
	for _, c := range sources {
		if c.BusinessID == src {
			allowed = true
			break
		}
	}
	if !allowed {
		writeErrCode(w, 404, "copy_source_unavailable", "that business has no saved "+copyPartName(part)+" you can copy, or you can no longer open it")
		return
	}
	_, raw, _, ok, ferr := s.sourceSpecimenPart(r.Context(), src, u.ID, part)
	if ferr != nil {
		writeStorageErr(w, ferr)
		return
	}
	if !ok {
		writeErrCode(w, 404, "copy_source_unavailable", "that business has no saved "+copyPartName(part)+" you can copy")
		return
	}
	prefix := "sig-"
	if part == business.SpecimenPartInitials {
		prefix = "ini-"
	}
	// A new key inside the target business, holding its own copy of the bytes.
	key := "specimens/" + m.BusinessID + "/" + m.UserID + "/" + prefix + specimenStamp() + ".png"
	stored := append([]byte(nil), raw...)
	if err := s.Store.PutBlob(r.Context(), store.Blob{Key: key, ContentType: "image/png", Bytes: stored}); err != nil {
		writeErr(w, 500, "could not copy your "+copyPartName(part))
		return
	}
	spec, err := s.Business.CopySpecimenPart(r.Context(), u, m, part, key)
	if err != nil {
		if errors.Is(err, business.ErrSpecimenConflict) {
			writeErrCode(w, 409, "specimen_conflict", err.Error())
			return
		}
		writeBizErr(w, 400, err)
		return
	}
	writeJSON(w, 200, map[string]any{"specimen": spec, "part": part})
}
