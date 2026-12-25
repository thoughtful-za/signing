package httpapi

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/thoughtful-za/signing/internal/auth"
	"github.com/thoughtful-za/signing/internal/crypto"
	"github.com/thoughtful-za/signing/internal/store"
)

// Proof that the signed-in person is really the account owner, used before
// changing the password or disabling the account.
//
//   - 2FA on: a current 6-digit authenticator code or an unused recovery code.
//   - 2FA off, password set: the current password, or a session started by the
//     emailed sign-in link in the last 15 minutes (for people who forgot it).
//   - 2FA off, no password: a session started by the emailed sign-in link in the
//     last 15 minutes.
//
// Sessions created before the sign-in method was recorded have an empty method.
// They never count as an email-link session.

const (
	emailLinkProofWindow = 15 * time.Minute
	proofMaxWrong        = 5
	proofWrongWindow     = 15 * time.Minute

	proofBy2FA       = "2fa"
	proofByPassword  = "password"
	proofByEmailLink = "email_link"
	proofNeedsLink   = "email_link_required"
)

var (
	errProofPasswordRequired = errors.New("enter your current password")
	errProofPasswordWrong    = errors.New("your current password is not correct")
	errProofCodeRequired     = errors.New("enter the 6 numbers from your authenticator app, or a spare code")
	errProofCodeWrong        = errors.New("that authenticator code is not correct")
	errProofLinkRequired     = errors.New("to confirm it is you, sign out, sign in again with the link we email you, and try again within 15 minutes")
	errProofTooMany          = errors.New("too many incorrect tries. Wait 15 minutes and try again")
)

type proofError struct {
	code string
	err  error
}

func (e *proofError) Error() string { return e.err.Error() }

func emailLinkFresh(sess store.Session, now time.Time) bool {
	if sess.ID == "" {
		return false
	}
	if sess.SignInMethod != auth.SignInEmailLink && sess.SignInMethod != auth.SignInReenable {
		return false
	}
	if sess.CreatedAt.IsZero() {
		return false
	}
	return now.Sub(sess.CreatedAt) <= emailLinkProofWindow
}

// proofNeeded tells the website which proof to ask for.
func proofNeeded(u store.User, sess store.Session, now time.Time) string {
	if u.TOTPEnabled {
		return proofBy2FA
	}
	fresh := emailLinkFresh(sess, now)
	if u.PasswordHash != "" {
		if fresh {
			return proofByEmailLink
		}
		return proofByPassword
	}
	if fresh {
		return proofByEmailLink
	}
	return proofNeedsLink
}

func proofRateKey(kind, userID string) string { return "proof:" + kind + ":" + userID }

// proofLocked reports whether this user already used up the wrong tries.
func (s *Server) proofLocked(ctx context.Context, kind, userID string) bool {
	n, err := s.Store.PeekRate(ctx, proofRateKey(kind, userID))
	if err != nil {
		// Fail closed: if the counter cannot be read, do not allow more tries.
		return true
	}
	return n >= proofMaxWrong
}

func (s *Server) proofFailed(ctx context.Context, kind, userID string) {
	_, _ = s.Store.IncrRate(ctx, proofRateKey(kind, userID), proofWrongWindow, proofMaxWrong)
}

// checkProof verifies the proof for a sensitive account change.
// forgot means the user chose "I forgot my current password".
func (s *Server) checkProof(ctx context.Context, kind string, u store.User, sess store.Session, currentPassword, code string, forgot bool) *proofError {
	now := time.Now().UTC()
	need := proofNeeded(u, sess, now)
	if u.TOTPEnabled {
		code = strings.TrimSpace(code)
		if code == "" {
			return &proofError{"2fa_required", errProofCodeRequired}
		}
		if s.proofLocked(ctx, kind, u.ID) {
			return &proofError{"too_many_tries", errProofTooMany}
		}
		if err := s.Auth.VerifyTOTP(ctx, u, code); err != nil {
			s.proofFailed(ctx, kind, u.ID)
			return &proofError{"2fa_invalid", errProofCodeWrong}
		}
		return nil
	}
	linkOK := emailLinkFresh(sess, now)
	if u.PasswordHash != "" && !forgot {
		if currentPassword == "" {
			if linkOK {
				return nil
			}
			return &proofError{"current_password_required", errProofPasswordRequired}
		}
		if s.proofLocked(ctx, kind, u.ID) {
			return &proofError{"too_many_tries", errProofTooMany}
		}
		if !crypto.VerifyPassword(u.PasswordHash, currentPassword) {
			s.proofFailed(ctx, kind, u.ID)
			return &proofError{"current_password_wrong", errProofPasswordWrong}
		}
		return nil
	}
	if linkOK {
		return nil
	}
	_ = need
	return &proofError{"email_link_required", errProofLinkRequired}
}
