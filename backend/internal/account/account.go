// Package account implements "Disable my account" and turning it back on.
// Disabling is reversible and never deletes anything.
package account

import (
	"context"
	"errors"
	"sort"
	"strings"
	"time"

	"github.com/thoughtful-za/signing/internal/auth"
	"github.com/thoughtful-za/signing/internal/crypto"
	"github.com/thoughtful-za/signing/internal/notify"
	"github.com/thoughtful-za/signing/internal/store"
)

const ReenableTTL = time.Hour

var (
	ErrConfirmRequired = errors.New("tick the box to confirm you want to disable your account")
	ErrCodeRequired    = errors.New("enter the 6 numbers from your authenticator app, or a spare code")
	ErrCodeWrong       = errors.New("that authenticator code is not correct")
	ErrLastAdmin       = errors.New("you are the only active Admin")
	ErrBusy            = errors.New("another change is being saved for your business, try again in a moment")
	ErrLinkInvalid     = errors.New("this link is not valid or has expired. Ask for a new one from the sign-in page")
	ErrNotDisabled     = errors.New("this account is already on")
)

// LastAdminError lists the businesses that block disabling.
type LastAdminError struct {
	Businesses []BusinessRef
}

type BusinessRef struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

func (e *LastAdminError) Error() string {
	names := make([]string, 0, len(e.Businesses))
	for _, b := range e.Businesses {
		names = append(names, b.Name)
	}
	if len(names) == 1 {
		return "You are the only active Admin of " + names[0] + ", and other people are in that business. Make someone else an Admin first, then disable your account."
	}
	return "You are the only active Admin of " + strings.Join(names, ", ") + ", and other people are in those businesses. Make someone else an Admin in each one first, then disable your account."
}

func (e *LastAdminError) Unwrap() error { return ErrLastAdmin }

type Service struct {
	Store  store.Store
	Auth   *auth.Service
	Notify notify.Notifier
	Origin string
}

func (s *Service) states() (store.AccountStateStore, error) {
	as, ok := s.Store.(store.AccountStateStore)
	if !ok {
		return nil, errors.New("account state storage is not available")
	}
	return as, nil
}

// State returns the account state. A missing record means active.
func (s *Service) State(ctx context.Context, userID string) (store.AccountState, error) {
	as, err := s.states()
	if err != nil {
		return store.AccountState{}, err
	}
	return as.GetAccountState(ctx, userID)
}

// SessionBlocked reports whether a session may no longer be used because the
// account is disabled or the session was created before the last disable or
// re-enable.
func (s *Service) SessionBlocked(ctx context.Context, userID string, sess store.Session) (bool, error) {
	st, err := s.State(ctx, userID)
	if err != nil {
		return false, err
	}
	if st.Disabled {
		return true, nil
	}
	if !st.SessionsInvalidBefore.IsZero() && sess.ID != "" && sess.CreatedAt.Before(st.SessionsInvalidBefore) {
		return true, nil
	}
	return false, nil
}

func (s *Service) IsDisabled(ctx context.Context, userID string) (bool, error) {
	st, err := s.State(ctx, userID)
	return st.Disabled, err
}

func isActiveAdmin(m store.Member) bool {
	return m.Role == store.RoleAdmin && m.Status == store.MemberActive
}

// BlockingBusinesses lists businesses where userID is the only active Admin
// (other Admins whose own accounts are disabled do not count) and at least one
// other member who is not removed remains.
func (s *Service) BlockingBusinesses(ctx context.Context, userID string) ([]BusinessRef, error) {
	memberships, err := s.Store.ListMemberships(ctx, userID)
	if err != nil {
		return nil, err
	}
	var out []BusinessRef
	for _, mine := range memberships {
		if !isActiveAdmin(mine) {
			continue
		}
		members, err := s.Store.ListMembers(ctx, mine.BusinessID)
		if err != nil {
			return nil, err
		}
		others := 0
		otherActiveAdmins := 0
		for _, m := range members {
			if m.UserID == userID || m.Status == store.MemberRemoved {
				continue
			}
			others++
			if !isActiveAdmin(m) {
				continue
			}
			disabled, err := s.IsDisabled(ctx, m.UserID)
			if err != nil {
				return nil, err
			}
			if !disabled {
				otherActiveAdmins++
			}
		}
		if others > 0 && otherActiveAdmins == 0 {
			name := mine.BusinessID
			if b, err := s.Store.GetBusiness(ctx, mine.BusinessID); err == nil && b.Name != "" {
				name = b.Name
			}
			out = append(out, BusinessRef{ID: mine.BusinessID, Name: name})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, nil
}

// guardedBusinesses returns every business where the user is an active Admin.
// Their guards are bumped so two Admins disabling at once cannot both pass.
func (s *Service) guardedBusinesses(ctx context.Context, userID string) ([]string, error) {
	memberships, err := s.Store.ListMemberships(ctx, userID)
	if err != nil {
		return nil, err
	}
	var ids []string
	for _, m := range memberships {
		if isActiveAdmin(m) {
			ids = append(ids, m.BusinessID)
		}
	}
	sort.Strings(ids)
	return ids, nil
}

type guardSnapshot struct {
	id  string
	rev int64
}

// Disable turns off the user's own account after confirmation (and 2FA when on).
// It returns the number of API keys stopped.
func (s *Service) Disable(ctx context.Context, u store.User, confirm bool, code string) (int, error) {
	if !confirm {
		return 0, ErrConfirmRequired
	}
	// The caller (the HTTP handler) has already checked proof that this is the
	// account owner: the 2FA code, the current password, or a recent email-link
	// sign-in. It is checked there so a recovery code is used up only once.
	_ = code
	as, err := s.states()
	if err != nil {
		return 0, err
	}
	st, err := as.GetAccountState(ctx, u.ID)
	if err != nil {
		return 0, err
	}
	if st.Disabled {
		return 0, nil
	}

	ids, err := s.guardedBusinesses(ctx, u.ID)
	if err != nil {
		return 0, err
	}
	var snaps []guardSnapshot
	for _, id := range ids {
		g, err := as.GetAdminGuard(ctx, id)
		if err != nil {
			return 0, err
		}
		snaps = append(snaps, guardSnapshot{id: id, rev: g.Rev})
	}

	if blocking, err := s.BlockingBusinesses(ctx, u.ID); err != nil {
		return 0, err
	} else if len(blocking) > 0 {
		return 0, &LastAdminError{Businesses: blocking}
	}

	now := time.Now().UTC()
	next := st
	next.UserID = u.ID
	next.Disabled = true
	next.DisabledAt = now
	next.SessionsInvalidBefore = now
	swapped, err := as.CompareAndSwapAccountState(ctx, next, st.Rev)
	if err != nil {
		return 0, err
	}
	if !swapped {
		return 0, ErrBusy
	}

	// Claim each business guard. If another Admin changed the same guard after
	// our snapshot, undo this disable and ask the user to try again; the retry
	// re-checks who is still an active Admin.
	claimed := true
	for _, g := range snaps {
		ok, err := as.CompareAndSwapAdminGuard(ctx, g.id, g.rev)
		if err != nil {
			return 0, err
		}
		if !ok {
			claimed = false
			break
		}
	}
	if claimed {
		// Re-check after the write in case another Admin's disable landed
		// between our check and our write without touching a guard we read.
		if blocking, err := s.BlockingBusinesses(ctx, u.ID); err != nil {
			return 0, err
		} else if len(blocking) > 0 {
			claimed = false
		}
	}
	if !claimed {
		cur, err := as.GetAccountState(ctx, u.ID)
		if err != nil {
			return 0, err
		}
		undo := cur
		undo.Disabled = false
		undo.DisabledAt = st.DisabledAt
		undo.SessionsInvalidBefore = st.SessionsInvalidBefore
		if _, err := as.CompareAndSwapAccountState(ctx, undo, cur.Rev); err != nil {
			return 0, err
		}
		if blocking, err := s.BlockingBusinesses(ctx, u.ID); err == nil && len(blocking) > 0 {
			return 0, &LastAdminError{Businesses: blocking}
		}
		return 0, ErrBusy
	}

	_ = s.Auth.LogoutAll(ctx, u.ID)
	stopped, err := s.stopOwnedKeys(ctx, u.ID)
	if err != nil {
		return stopped, err
	}
	return stopped, nil
}

// stopOwnedKeys revokes every API key created by this user. Revoked keys stay
// revoked after the account is turned back on.
func (s *Service) stopOwnedKeys(ctx context.Context, userID string) (int, error) {
	memberships, err := s.Store.ListMemberships(ctx, userID)
	if err != nil {
		return 0, err
	}
	seen := map[string]bool{}
	n := 0
	for _, m := range memberships {
		if seen[m.BusinessID] {
			continue
		}
		seen[m.BusinessID] = true
		keys, err := s.Store.ListAPIKeys(ctx, m.BusinessID)
		if err != nil {
			return n, err
		}
		for _, k := range keys {
			if k.UserID != userID || k.Revoked || k.Deleted {
				continue
			}
			if mgr, ok := s.Store.(store.APIKeyManager); ok {
				// Conditional write: never rewrites a key that was deleted or
				// changed meanwhile, so a deleted key cannot come back.
				stopped := false
				_, err := mgr.MutateAPIKey(ctx, m.BusinessID, k.ID, func(cur store.APIKey) (store.APIKey, bool, error) {
					if cur.UserID != userID || cur.Revoked {
						return cur, false, nil
					}
					cur.Revoked = true
					cur.StoppedByDisable = true
					stopped = true
					return cur, true, nil
				})
				if err == store.ErrNotFound {
					continue
				}
				if err != nil {
					return n, err
				}
				if stopped {
					n++
				}
				continue
			}
			k.Revoked = true
			k.StoppedByDisable = true
			if err := s.Store.PutAPIKey(ctx, k); err != nil {
				return n, err
			}
			n++
		}
	}
	return n, nil
}

// SendReenableLink emails a single-use link if the address belongs to a
// disabled account. It never reports whether the account exists.
func (s *Service) SendReenableLink(ctx context.Context, email string) {
	email = strings.ToLower(strings.TrimSpace(email))
	u, err := s.Store.GetUserByEmail(ctx, email)
	if err != nil {
		return
	}
	disabled, err := s.IsDisabled(ctx, u.ID)
	if err != nil || !disabled {
		return
	}
	_ = s.sendLink(ctx, u)
}

func (s *Service) sendLink(ctx context.Context, u store.User) error {
	as, err := s.states()
	if err != nil {
		return err
	}
	raw, err := crypto.RandomHex(24)
	if err != nil {
		return err
	}
	now := time.Now().UTC()
	if err := as.PutReenableLink(ctx, store.ReenableLink{
		TokenHash: crypto.SHA256Hex(raw),
		UserID:    u.ID,
		ExpiresAt: now.Add(ReenableTTL),
		CreatedAt: now,
	}); err != nil {
		return err
	}
	link := strings.TrimRight(s.Origin, "/") + "/auth/re-enable/" + raw
	body := "Your Signing.co.za account is disabled. To turn it back on, open this link within 1 hour. It works only once:\n\n" + link +
		"\n\nNothing was deleted. Your documents and signing links are still there.\n\nIf you did not ask for this, you can ignore this email. Your account stays disabled."
	return s.Notify.SendEmail(ctx, u.Email, "Turn your Signing.co.za account back on", body)
}

// IssueReenableToken creates a token without emailing it, used when the owner
// already proved control of the email by opening a sign-in link.
func (s *Service) IssueReenableToken(ctx context.Context, u store.User) (string, error) {
	as, err := s.states()
	if err != nil {
		return "", err
	}
	raw, err := crypto.RandomHex(24)
	if err != nil {
		return "", err
	}
	now := time.Now().UTC()
	err = as.PutReenableLink(ctx, store.ReenableLink{TokenHash: crypto.SHA256Hex(raw), UserID: u.ID, ExpiresAt: now.Add(ReenableTTL), CreatedAt: now})
	return raw, err
}

// CheckLink returns the user and whether 2FA is needed, without using the link.
func (s *Service) CheckLink(ctx context.Context, raw string) (store.User, bool, error) {
	l, u, err := s.loadLink(ctx, raw)
	_ = l
	if err != nil {
		return store.User{}, false, err
	}
	return u, u.TOTPEnabled, nil
}

func (s *Service) loadLink(ctx context.Context, raw string) (store.ReenableLink, store.User, error) {
	as, err := s.states()
	if err != nil {
		return store.ReenableLink{}, store.User{}, err
	}
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return store.ReenableLink{}, store.User{}, ErrLinkInvalid
	}
	l, err := as.GetReenableLink(ctx, crypto.SHA256Hex(raw))
	if err != nil && !errors.Is(err, store.ErrNotFound) {
		return store.ReenableLink{}, store.User{}, store.StorageFault(err)
	}
	if err != nil || l.Used || time.Now().UTC().After(l.ExpiresAt) {
		return store.ReenableLink{}, store.User{}, ErrLinkInvalid
	}
	u, err := s.Store.GetUser(ctx, l.UserID)
	if err != nil && !errors.Is(err, store.ErrNotFound) {
		return store.ReenableLink{}, store.User{}, store.StorageFault(err)
	}
	if err != nil {
		return store.ReenableLink{}, store.User{}, ErrLinkInvalid
	}
	disabled, err := s.IsDisabled(ctx, u.ID)
	if err != nil {
		return store.ReenableLink{}, store.User{}, err
	}
	if !disabled {
		return store.ReenableLink{}, store.User{}, ErrLinkInvalid
	}
	return l, u, nil
}

// Reenable turns the account back on after the emailed link and, if 2FA is on, a code.
func (s *Service) Reenable(ctx context.Context, raw, code string) (store.User, error) {
	l, u, err := s.loadLink(ctx, raw)
	if err != nil {
		return store.User{}, err
	}
	if u.TOTPEnabled {
		if strings.TrimSpace(code) == "" {
			return store.User{}, ErrCodeRequired
		}
		if err := s.Auth.VerifyTOTP(ctx, u, strings.TrimSpace(code)); err != nil {
			return store.User{}, ErrCodeWrong
		}
	}
	as, err := s.states()
	if err != nil {
		return store.User{}, err
	}
	used, err := as.ConsumeReenableLink(ctx, l.TokenHash)
	if err != nil {
		return store.User{}, err
	}
	if !used {
		return store.User{}, ErrLinkInvalid
	}
	for i := 0; i < 5; i++ {
		st, err := as.GetAccountState(ctx, u.ID)
		if err != nil {
			return store.User{}, err
		}
		if !st.Disabled {
			return u, nil
		}
		next := st
		next.Disabled = false
		next.EnabledAt = time.Now().UTC()
		// Sessions from before this moment, including any created while disabled, stay signed out.
		next.SessionsInvalidBefore = next.EnabledAt
		ok, err := as.CompareAndSwapAccountState(ctx, next, st.Rev)
		if err != nil {
			return store.User{}, err
		}
		if ok {
			_ = s.Auth.LogoutAll(ctx, u.ID)
			return u, nil
		}
	}
	return store.User{}, ErrBusy
}
