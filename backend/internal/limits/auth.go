package limits

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/thoughtful-za/signing/internal/store"
)

// AuthSendError is returned when verification codes or sign-in links are asked
// for too often. It is abuse protection, not a business power-up limit.
type AuthSendError struct {
	RetryAfter time.Duration
	Msg        string
}

func (e *AuthSendError) Error() string {
	if e == nil {
		return ""
	}
	return e.Msg
}

type rateWindow interface {
	RateWindowEnd(ctx context.Context, key string) (time.Time, error)
}

// CheckAuthSend counts one verification code or sign-in link against the
// recipient, the account when known, and the connection. It does not look at
// whether an account exists, so a later 429 cannot reveal that.
func CheckAuthSend(ctx context.Context, st store.Store, ip, recipient, accountID string) error {
	lim := Defaults()
	if err := hitAuthBucket(ctx, st, "authsend:ip:"+strings.TrimSpace(ip), lim.AuthSendsPerIPPerHour, true); err != nil {
		return err
	}
	rec := strings.ToLower(strings.TrimSpace(recipient))
	if rec != "" {
		if err := hitAuthBucket(ctx, st, "authsend:to:"+rec, lim.AuthSendsPerHour, false); err != nil {
			return err
		}
	}
	if accountID != "" {
		if err := hitAuthBucket(ctx, st, "authsend:acct:"+accountID, lim.AuthSendsPerHour, false); err != nil {
			return err
		}
	}
	return nil
}

func hitAuthBucket(ctx context.Context, st store.Store, key string, max int, ipGuard bool) error {
	if strings.HasSuffix(key, ":") || max <= 0 {
		return nil
	}
	_, err := st.IncrRate(ctx, key, time.Hour, max)
	if err == nil {
		return nil
	}
	if !errors.Is(err, store.ErrConflict) {
		return err
	}
	wait := time.Hour
	if w, ok := st.(rateWindow); ok {
		if end, werr := w.RateWindowEnd(ctx, key); werr == nil && !end.IsZero() {
			wait = time.Until(end)
		}
	}
	if wait < time.Second {
		wait = time.Second
	}
	msg := fmt.Sprintf("You can ask for at most %d verification codes or sign-in links an hour. You can try again %s.", Defaults().AuthSendsPerHour, retryPhrase(wait))
	if ipGuard {
		msg = fmt.Sprintf("Too many verification codes or sign-in links were requested from this connection. You can try again %s.", retryPhrase(wait))
	}
	return &AuthSendError{RetryAfter: wait, Msg: msg}
}

func retryPhrase(d time.Duration) string {
	if d < time.Minute {
		return "in less than a minute"
	}
	mins := int((d + time.Minute - time.Second) / time.Minute)
	if mins <= 1 {
		return "in 1 minute"
	}
	if mins < 60 {
		return fmt.Sprintf("in %d minutes", mins)
	}
	return "in about an hour"
}

// RetryAfterSeconds is the Retry-After header value for a wait.
func RetryAfterSeconds(d time.Duration) string {
	sec := int(d.Seconds() + 0.5)
	if sec < 1 {
		sec = 1
	}
	return fmt.Sprintf("%d", sec)
}
