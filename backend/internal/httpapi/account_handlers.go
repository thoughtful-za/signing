package httpapi

import (
	"errors"
	"log"
	"net/http"
	"strings"
	"time"

	"github.com/thoughtful-za/signing/internal/account"
	"github.com/thoughtful-za/signing/internal/auth"
	"github.com/thoughtful-za/signing/internal/limits"
	"github.com/thoughtful-za/signing/internal/store"
	"github.com/thoughtful-za/signing/internal/validate"
)

const disabledLoginMessage = "This account is disabled. We sent an email with a link to turn it back on. Check your inbox."

func (s *Server) accountRoutes() {
	m := s.Mux
	m.HandleFunc("GET /v1/auth/account/disable", s.handleDisableStatus)
	m.HandleFunc("POST /v1/auth/account/disable", s.handleDisableAccount)
	m.HandleFunc("POST /v1/auth/account/re-enable/request", s.handleReenableRequest)
	m.HandleFunc("GET /v1/auth/account/re-enable/{token}", s.handleReenableCheck)
	m.HandleFunc("POST /v1/auth/account/re-enable", s.handleReenable)
}

// sessionUser loads the signed-in user for account actions. Unlike requireUser it
// does not need a verified email or phone, but it refuses API keys and sessions
// that still wait for the 2FA code.
func (s *Server) sessionUser(w http.ResponseWriter, r *http.Request) (store.User, bool) {
	u, _, ok := s.sessionUserWithSession(w, r)
	return u, ok
}

func (s *Server) sessionUserWithSession(w http.ResponseWriter, r *http.Request) (store.User, store.Session, bool) {
	u, sess, key, err := s.current(r)
	if err != nil {
		var se storageErr
		if errors.As(err, &se) {
			writeStorageErr(w, se.err)
			return store.User{}, store.Session{}, false
		}
		var rl apiRateError
		if errors.As(err, &rl) {
			w.Header().Set("Retry-After", "60")
			writeErrCode(w, 429, "api_rate_limit", rl.Error())
			return store.User{}, store.Session{}, false
		}
		writeErr(w, 401, "sign in to continue")
		return store.User{}, store.Session{}, false
	}
	if key != nil {
		writeErrCode(w, 403, "session_required", "use the Signing.co.za website to change your account, not an API key")
		return store.User{}, store.Session{}, false
	}
	if sess.Pending2FA {
		writeErrCode(w, 403, "2fa_pending", "enter your authenticator code")
		return store.User{}, store.Session{}, false
	}
	markSeen(r, u.ID)
	return u, sess, true
}

func (s *Server) handleDisableStatus(w http.ResponseWriter, r *http.Request) {
	u, sess, ok := s.sessionUserWithSession(w, r)
	if !ok {
		return
	}
	blocking, err := s.Account.BlockingBusinesses(r.Context(), u.ID)
	if err != nil {
		writeErr(w, 500, "could not check your businesses")
		return
	}
	if blocking == nil {
		blocking = []account.BusinessRef{}
	}
	writeJSON(w, 200, map[string]any{
		"email":              u.Email,
		"totpEnabled":        u.TOTPEnabled,
		"canDisable":         len(blocking) == 0,
		"blockingBusinesses": blocking,
		"hasPassword":        u.PasswordHash != "",
		"proof":              proofNeeded(u, sess, time.Now().UTC()),
	})
}

func (s *Server) handleDisableAccount(w http.ResponseWriter, r *http.Request) {
	u, sess, ok := s.sessionUserWithSession(w, r)
	if !ok {
		return
	}
	var in struct {
		Confirm         bool   `json:"confirm"`
		Code            string `json:"code"`
		CurrentPassword string `json:"currentPassword"`
		Forgot          bool   `json:"forgot"`
	}
	if err := readJSON(r, &in); err != nil {
		writeErr(w, 400, "invalid request")
		return
	}
	if !in.Confirm {
		writeErrCode(w, 400, "confirm_required", account.ErrConfirmRequired.Error())
		return
	}
	// Disabling signs the person out everywhere, so confirm it is really them.
	if perr := s.checkProof(r.Context(), "disable", u, sess, in.CurrentPassword, in.Code, in.Forgot); perr != nil {
		status := 400
		if perr.code == "too_many_tries" {
			status = 429
		}
		writeErrCode(w, status, perr.code, perr.Error())
		return
	}
	stopped, err := s.Account.Disable(r.Context(), u, in.Confirm, in.Code)
	var last *account.LastAdminError
	switch {
	case err == nil:
	case errors.Is(err, account.ErrConfirmRequired):
		writeErrCode(w, 400, "confirm_required", err.Error())
		return
	case errors.Is(err, account.ErrCodeRequired):
		writeErrCode(w, 400, "2fa_required", err.Error())
		return
	case errors.Is(err, account.ErrCodeWrong):
		writeErrCode(w, 400, "2fa_invalid", err.Error())
		return
	case errors.As(err, &last):
		writeJSON(w, 409, map[string]any{"error": last.Error(), "code": "last_admin", "businesses": last.Businesses})
		return
	case errors.Is(err, account.ErrBusy):
		writeErrCode(w, 409, "busy", err.Error())
		return
	default:
		log.Printf("disable account failed for user %s: %v", u.ID, err)
		writeErr(w, 500, "could not disable your account, try again")
		return
	}
	auth.ClearAuthCookies(w, s.Cfg.CookieSecure)
	writeJSON(w, 200, map[string]any{"ok": true, "disabled": true, "apiKeysStopped": stopped})
}

// handleReenableRequest always answers the same way, so nobody can learn
// whether an email has an account or whether it is disabled.
func (s *Server) handleReenableRequest(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Email string `json:"email"`
	}
	if err := readJSON(r, &in); err != nil {
		writeErr(w, 400, "invalid request")
		return
	}
	_, rerr := s.Store.IncrRate(r.Context(), "reenable:"+clientIP(r), 15*time.Minute, 20)
	if rerr != nil && !errors.Is(rerr, store.ErrConflict) {
		writeStorageErr(w, rerr)
		return
	}
	if rerr == nil {
		if email, err := validate.Email(in.Email); err == nil {
			accountID := ""
			if u, uerr := s.Store.GetUserByEmail(r.Context(), email); uerr == nil {
				accountID = u.ID
			} else if uerr != nil && !errors.Is(uerr, store.ErrNotFound) {
				writeStorageErr(w, uerr)
				return
			}
			if !s.guardAuthSend(w, r, email, accountID) {
				return
			}
			s.Account.SendReenableLink(r.Context(), email)
		}
	}
	writeJSON(w, 200, map[string]any{"ok": true, "message": "If that email belongs to a disabled account, we sent a link to turn it back on."})
}

func (s *Server) handleReenableCheck(w http.ResponseWriter, r *http.Request) {
	_, needs2fa, err := s.Account.CheckLink(r.Context(), r.PathValue("token"))
	if store.IsUnavailable(err) {
		writeStorageErr(w, err)
		return
	}
	if err != nil {
		writeErrCode(w, 400, "reenable_invalid", account.ErrLinkInvalid.Error())
		return
	}
	writeJSON(w, 200, map[string]any{"valid": true, "needs2fa": needs2fa})
}

func (s *Server) handleReenable(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Token string `json:"token"`
		Code  string `json:"code"`
	}
	if err := readJSON(r, &in); err != nil {
		writeErr(w, 400, "invalid request")
		return
	}
	u, err := s.Account.Reenable(r.Context(), in.Token, in.Code)
	switch {
	case err == nil:
	case errors.Is(err, account.ErrCodeRequired):
		writeErrCode(w, 400, "2fa_required", err.Error())
		return
	case errors.Is(err, account.ErrCodeWrong):
		writeErrCode(w, 400, "2fa_invalid", err.Error())
		return
	case errors.Is(err, account.ErrLinkInvalid):
		writeErrCode(w, 400, "reenable_invalid", err.Error())
		return
	default:
		writeErr(w, 500, "could not turn your account back on, try again")
		return
	}
	// The owner proved control of the email, and passed 2FA if it is on, so sign them in.
	// Opening the emailed re-enable link proves control of the inbox, the same
	// proof as an emailed sign-in link.
	prevID := s.previousSessionID(r, u.ID)
	tok, err := s.Auth.CreateSessionWithMethod(deviceContext(r), u, clientIP(r), r.UserAgent(), false, auth.SignInReenable)
	if err != nil {
		writeJSON(w, 200, map[string]any{"ok": true, "enabled": true, "signedIn": false})
		return
	}
	auth.SetAuthCookies(w, tok, s.Cfg.CookieSecure)
	s.replaceEarlierBrowserSessions(r, tok.Session, prevID)
	writeJSON(w, 200, map[string]any{
		"ok": true, "enabled": true, "signedIn": true,
		"user": publicUser(u), "pending2fa": false, "needsVerification": !u.FullyVerified(), "csrf": tok.CSRF,
	})
}

// disabledLoginResponse is sent only after the password was checked and correct.
func (s *Server) disabledLoginResponse(w http.ResponseWriter, r *http.Request, u store.User) {
	sent := true
	msg := disabledLoginMessage
	if err := limits.CheckAuthSend(r.Context(), s.Store, clientIP(r), u.Email, u.ID); err != nil {
		sent = false
		var ae *limits.AuthSendError
		if errors.As(err, &ae) {
			msg = "This account is disabled. " + ae.Msg
		} else if store.IsUnavailable(err) {
			writeStorageErr(w, err)
			return
		}
	} else {
		s.Account.SendReenableLink(r.Context(), u.Email)
	}
	writeJSON(w, 403, map[string]any{
		"error": msg, "code": "account_disabled", "reenableEmailSent": sent, "needs2fa": u.TOTPEnabled,
	})
}

var _ = strings.TrimSpace
