package httpapi

import (
	"errors"
	"net/http"
	"sort"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/thoughtful-za/signing/internal/audit"
	"github.com/thoughtful-za/signing/internal/business"
	"github.com/thoughtful-za/signing/internal/crypto"
	"github.com/thoughtful-za/signing/internal/limits"
	"github.com/thoughtful-za/signing/internal/store"
	"github.com/thoughtful-za/signing/internal/validate"
)

// keyManager returns the store's safe API key changer.
func (s *Server) keyManager() (store.APIKeyManager, bool) {
	m, ok := s.Store.(store.APIKeyManager)
	return m, ok
}

// adminForKeys checks that the caller is an Admin of this business. It keeps
// the rules that already applied to the API key endpoints: a browser session,
// or an API key of this business whose role is Admin.
func (s *Server) adminForKeys(w http.ResponseWriter, r *http.Request) (store.User, store.Member, *store.APIKey, bool) {
	u, _, key, ok := s.requireUser(w, r, true)
	if !ok {
		return store.User{}, store.Member{}, nil, false
	}
	businessID := r.PathValue("id")
	if key != nil && key.BusinessID != businessID {
		writeErr(w, 403, "this API key is scoped to another business")
		return store.User{}, store.Member{}, nil, false
	}
	m, b, err := s.Business.Accessible(r.Context(), u, businessID)
	if err != nil {
		writeBizErr(w, 403, err)
		return store.User{}, store.Member{}, nil, false
	}
	if key != nil {
		if business.Needs2FA(key.Role, m.SpecimenEnabled, b.Require2FAAll) && !u.TOTPEnabled {
			writeErrCode(w, 403, "2fa_required", "enable 2FA to access this business")
			return store.User{}, store.Member{}, nil, false
		}
		m.Role = key.Role
		m.Title = key.Title
	}
	if m.Role != store.RoleAdmin {
		writeErr(w, 403, "only an Admin can manage API keys")
		return store.User{}, store.Member{}, nil, false
	}
	return u, m, key, true
}

type apiKeyView struct {
	ID         string    `json:"id"`
	BusinessID string    `json:"businessId"`
	Name       string    `json:"name"`
	Prefix     string    `json:"prefix"`
	Role       string    `json:"role"`
	Title      string    `json:"title"`
	UserID     string    `json:"userId"`
	Scopes     []string  `json:"scopes"`
	Revoked    bool      `json:"revoked"`
	CreatedAt  time.Time `json:"createdAt"`
	Status     string    `json:"status"`
	// CanReactivate tells the screen whether a deactivated key may be turned
	// back on. Keys stopped because their owner's account was disabled may not.
	CanReactivate bool `json:"canReactivate"`
}

// canReactivate decides whether a deactivated key may be turned on again.
// A key stopped by an account disable never can. A key deactivated from the
// API keys screen can. For older keys switched off before this was recorded,
// it is allowed only when the account that created the key has never been
// disabled, because otherwise the key may have been stopped by that disable.
func (s *Server) canReactivate(r *http.Request, k store.APIKey) (bool, error) {
	if !k.Revoked || k.Deleted || k.StoppedByDisable {
		return false, nil
	}
	if k.DeactivatedByAdmin {
		return true, nil
	}
	if k.UserID == "" || s.Account == nil {
		return false, nil
	}
	st, err := s.Account.State(r.Context(), k.UserID)
	if err != nil {
		return false, err
	}
	return !st.Disabled && st.DisabledAt.IsZero(), nil
}

func (s *Server) viewKey(r *http.Request, k store.APIKey) apiKeyView {
	status := "active"
	if k.Revoked {
		status = "deactivated"
	}
	// If the owner's account state cannot be read, the key is shown as not
	// reactivatable; turning it on again checks storage again and answers 503.
	canAgain, _ := s.canReactivate(r, k)
	return apiKeyView{
		ID: k.ID, BusinessID: k.BusinessID, Name: k.Name, Prefix: k.Prefix, Role: k.Role,
		Title: k.Title, UserID: k.UserID, Scopes: k.Scopes, Revoked: k.Revoked, CreatedAt: k.CreatedAt,
		Status: status, CanReactivate: canAgain,
	}
}

func (s *Server) auditKey(r *http.Request, u store.User, m store.Member, key *store.APIKey, k store.APIKey, action string) {
	if s.Audit == nil {
		return
	}
	actor := "member"
	if key != nil {
		actor = "api_key"
	}
	name := k.Name
	if name == "" {
		name = "Unnamed key"
	}
	_, _ = s.Audit.Append(r.Context(), audit.Entry{
		PackageID: "bizkeys:" + k.BusinessID, BusinessID: k.BusinessID, Action: action, State: "recorded",
		ActorType: actor, UserID: u.ID, Name: m.Name, Title: m.Title, Role: m.Role,
		IP: clientIP(r), UserAgent: r.UserAgent(),
		Detail: "API key " + name + " (sk_" + k.Prefix + "…), id " + k.ID,
	})
}

func (s *Server) handleListKeys(w http.ResponseWriter, r *http.Request) {
	_, m, _, ok := s.adminForKeys(w, r)
	if !ok {
		return
	}
	var list []store.APIKey
	var err error
	if mgr, ok := s.keyManager(); ok {
		list, err = mgr.ListAPIKeysStrict(r.Context(), m.BusinessID)
	} else {
		list, err = s.Store.ListAPIKeys(r.Context(), m.BusinessID)
	}
	if err != nil {
		writeErr(w, 500, "could not load API keys")
		return
	}
	out := make([]apiKeyView, 0, len(list))
	for _, k := range list {
		if k.Deleted {
			continue
		}
		out = append(out, s.viewKey(r, k))
	}
	sort.SliceStable(out, func(i, j int) bool {
		if !out[i].CreatedAt.Equal(out[j].CreatedAt) {
			return out[i].CreatedAt.After(out[j].CreatedAt)
		}
		return out[i].ID < out[j].ID
	})
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, 200, map[string]any{"keys": out})
}

func (s *Server) handleCreateKey(w http.ResponseWriter, r *http.Request) {
	u, m, key, ok := s.adminForKeys(w, r)
	if !ok {
		return
	}
	_, b, err := s.Business.Accessible(r.Context(), u, m.BusinessID)
	if err != nil {
		writeBizErr(w, 403, err)
		return
	}
	var in struct {
		Name   string   `json:"name"`
		Role   string   `json:"role"`
		Title  string   `json:"title"`
		Scopes []string `json:"scopes"`
	}
	_ = readJSON(r, &in)
	if in.Role == "" {
		in.Role = store.RoleClerk
	}
	if err := validate.Role(in.Role); err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	if business.Needs2FA(in.Role, false, b.Require2FAAll) && !u.TOTPEnabled {
		writeErrCode(w, 403, "2fa_required", "enable 2FA before creating an API key with this role")
		return
	}
	if err := limits.CheckAPIKeys(r.Context(), s.Store, b); err != nil {
		writeOpErr(w, 400, err)
		return
	}
	raw, _ := crypto.RandomHex(24)
	id, _ := crypto.RandomHex(8)
	k := store.APIKey{
		ID: id, BusinessID: m.BusinessID, Name: strings.TrimSpace(in.Name), Prefix: raw[:8], Hash: crypto.SHA256Hex(raw),
		Role: in.Role, Title: in.Title, UserID: u.ID, Scopes: in.Scopes, CreatedAt: time.Now().UTC(),
	}
	if k.Title == "" {
		k.Title = m.Title
	}
	if err := s.Store.PutAPIKey(r.Context(), k); err != nil {
		writeErr(w, 500, "could not create API key")
		return
	}
	s.auditKey(r, u, m, key, k, "api_key_created")
	writeJSON(w, 200, map[string]any{"key": s.viewKey(r, k), "secret": "sk_" + raw})
}

// changeKey applies one change to one key of this business.
func (s *Server) changeKey(w http.ResponseWriter, r *http.Request, change store.APIKeyChange) (store.User, store.Member, *store.APIKey, store.APIKey, bool) {
	u, m, key, ok := s.adminForKeys(w, r)
	if !ok {
		return u, m, key, store.APIKey{}, false
	}
	mgr, ok := s.keyManager()
	if !ok {
		writeErr(w, 500, "could not change API key")
		return u, m, key, store.APIKey{}, false
	}
	k, err := mgr.MutateAPIKey(r.Context(), m.BusinessID, r.PathValue("kid"), change)
	if errors.Is(err, store.ErrNotFound) {
		writeErrCode(w, 404, "key_not_found", "this API key was not found, or it was deleted")
		return u, m, key, store.APIKey{}, false
	}
	if err != nil {
		var refused errKeyRefused
		if errors.As(err, &refused) {
			writeErrCode(w, 409, refused.code, refused.msg)
			return u, m, key, store.APIKey{}, false
		}
		if store.IsUnavailable(err) {
			writeStorageErr(w, err)
			return u, m, key, store.APIKey{}, false
		}
		if writePlanLimit(w, err) {
			return u, m, key, store.APIKey{}, false
		}
		writeErr(w, 500, "could not change API key, please try again")
		return u, m, key, store.APIKey{}, false
	}
	return u, m, key, k, true
}

type errKeyRefused struct{ code, msg string }

func (e errKeyRefused) Error() string { return e.msg }

// handleRevokeKey deactivates a key. It stops working at once and stays listed.
func (s *Server) handleRevokeKey(w http.ResponseWriter, r *http.Request) {
	changed := false
	u, m, key, k, ok := s.changeKey(w, r, func(cur store.APIKey) (store.APIKey, bool, error) {
		if cur.Revoked {
			return cur, false, nil
		}
		cur.Revoked = true
		cur.DeactivatedByAdmin = true
		changed = true
		return cur, true, nil
	})
	if !ok {
		return
	}
	if changed {
		s.auditKey(r, u, m, key, k, "api_key_deactivated")
	}
	writeJSON(w, 200, map[string]any{"ok": true, "key": s.viewKey(r, k)})
}

func (s *Server) handleReactivateKey(w http.ResponseWriter, r *http.Request) {
	changed := false
	u, m, _, ok := s.adminForKeys(w, r)
	if !ok {
		return
	}
	mgr, mok := s.keyManager()
	if !mok {
		writeErr(w, 500, "could not change API key")
		return
	}
	cur, err := mgr.GetAPIKey(r.Context(), m.BusinessID, r.PathValue("kid"))
	if errors.Is(err, store.ErrNotFound) || (err == nil && cur.Deleted) {
		writeErrCode(w, 404, "key_not_found", "this API key was not found, or it was deleted")
		return
	}
	if err != nil {
		if store.IsUnavailable(err) {
			writeStorageErr(w, err)
			return
		}
		writeErr(w, 500, "could not change API key, please try again")
		return
	}
	if cur.Revoked {
		biz, berr := s.Store.GetBusiness(r.Context(), m.BusinessID)
		if berr != nil {
			writeStorageErr(w, berr)
			return
		}
		if err := limits.CheckAPIKeys(r.Context(), s.Store, biz); err != nil {
			writeOpErr(w, 400, err)
			return
		}
	}
	_ = u
	u, m, key, k, ok := s.changeKey(w, r, func(cur store.APIKey) (store.APIKey, bool, error) {
		if !cur.Revoked {
			return cur, false, nil
		}
		if canAgain, cerr := s.canReactivate(r, cur); cerr != nil {
			return cur, false, store.StorageFault(cerr)
		} else if !canAgain {
			return cur, false, errKeyRefused{"key_stopped_by_disable", "this key was stopped when its owner's account was disabled, so it stays off. Create a new key instead."}
		}
		// The owner's account must not be disabled right now either.
		if cur.UserID != "" && s.Account != nil {
			blocked, err := s.Account.IsDisabled(r.Context(), cur.UserID)
			if err != nil {
				return cur, false, store.StorageFault(err)
			}
			if blocked {
				return cur, false, errKeyRefused{"key_owner_disabled", "the account that created this key is disabled, so the key stays off"}
			}
		}
		cur.Revoked = false
		cur.DeactivatedByAdmin = false
		changed = true
		return cur, true, nil
	})
	if !ok {
		return
	}
	if changed {
		s.auditKey(r, u, m, key, k, "api_key_reactivated")
	}
	writeJSON(w, 200, map[string]any{"ok": true, "key": s.viewKey(r, k)})
}

// handleDeleteKey deletes a key for good. The stored record becomes a tombstone
// so the key can never work again, and it disappears from the list.
func (s *Server) handleDeleteKey(w http.ResponseWriter, r *http.Request) {
	u, m, key, k, ok := s.changeKey(w, r, func(cur store.APIKey) (store.APIKey, bool, error) {
		cur.Deleted = true
		cur.Revoked = true
		return cur, true, nil
	})
	if !ok {
		return
	}
	s.auditKey(r, u, m, key, k, "api_key_deleted")
	writeJSON(w, 200, map[string]any{"ok": true})
}

// maxAPIKeyNameLen is the longest name a key may be given when it is renamed.
const maxAPIKeyNameLen = 80

// cleanAPIKeyName trims a new key name and checks it: it must not be empty,
// must be at most 80 characters, and must not contain control characters.
func cleanAPIKeyName(raw string) (string, string) {
	name := strings.TrimSpace(raw)
	if name == "" {
		return "", "Enter a name for this key."
	}
	for _, r := range name {
		if unicode.IsControl(r) {
			return "", "The key name cannot contain line breaks or other hidden characters."
		}
	}
	if utf8.RuneCountInString(name) > maxAPIKeyNameLen {
		return "", "Use 80 characters or fewer for the key name."
	}
	return name, ""
}

// handleRenameKey changes only the name of one key of this business. It follows
// the same rules as deactivating a key: a signed-in Admin in the browser, never
// an API key. Active and deactivated keys can both be renamed. The change is a
// conditional update on the stored key, so a deactivate or delete made at the
// same moment is never undone, and the secret, role, owner and status stay as
// they are.
func (s *Server) handleRenameKey(w http.ResponseWriter, r *http.Request) {
	if _, _, _, ok := s.adminForKeys(w, r); !ok {
		return
	}
	var in struct {
		Name *string `json:"name"`
	}
	if err := readJSON(r, &in); err != nil || in.Name == nil {
		writeErrCode(w, 400, "key_name_required", "Enter a name for this key.")
		return
	}
	name, problem := cleanAPIKeyName(*in.Name)
	if problem != "" {
		writeErrCode(w, 400, "key_name_invalid", problem)
		return
	}
	oldName := ""
	changed := false
	u, m, key, k, ok := s.changeKey(w, r, func(cur store.APIKey) (store.APIKey, bool, error) {
		if cur.Name == name {
			return cur, false, nil
		}
		oldName = cur.Name
		cur.Name = name
		changed = true
		return cur, true, nil
	})
	if !ok {
		return
	}
	if changed {
		s.auditKeyRename(r, u, m, key, k, oldName)
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, 200, map[string]any{"ok": true, "key": s.viewKey(r, k)})
}

func (s *Server) auditKeyRename(r *http.Request, u store.User, m store.Member, key *store.APIKey, k store.APIKey, oldName string) {
	if s.Audit == nil {
		return
	}
	if oldName == "" {
		oldName = "Unnamed key"
	}
	_, _ = s.Audit.Append(r.Context(), audit.Entry{
		PackageID: "bizkeys:" + k.BusinessID, BusinessID: k.BusinessID, Action: "api_key_renamed", State: "recorded",
		ActorType: "member", UserID: u.ID, Name: m.Name, Title: m.Title, Role: m.Role,
		IP: clientIP(r), UserAgent: r.UserAgent(),
		Detail: "API key " + oldName + " renamed to " + k.Name + " (sk_" + k.Prefix + "…), id " + k.ID,
	})
}
