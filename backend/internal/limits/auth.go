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

type ratePeeker interface {
	PeekRate(ctx context.Context, key string) (int, error)
}

func authBucketKeys(ip, channel, recipient, accountID string) (ipKey, recKey, acctKey string) {
	if s := strings.TrimSpace(ip); s != "" {
		ipKey = "authsend:ip:" + s
	}
	if rec := strings.ToLower(strings.TrimSpace(recipient)); rec != "" {
		recKey = "authsend:to:" + rec
	}
	if accountID != "" {
		ch := strings.ToLower(strings.TrimSpace(channel))
		if ch != "" {
			acctKey = "authsend:acct:" + ch + ":" + accountID
		} else {
			acctKey = "authsend:acct:" + accountID
		}
	}
	return ipKey, recKey, acctKey
}

// CheckAuthSend counts one verification code or sign-in link against the
// recipient, the account when known, and the connection. Used on
// unauthenticated flows (magic link, re-enable link) so a later 429 cannot
// reveal whether an account exists.
func CheckAuthSend(ctx context.Context, st store.Store, ip, recipient, accountID string) error {
	return checkAuthSendChannel(ctx, st, ip, "link", recipient, accountID)
}

func checkAuthSendChannel(ctx context.Context, st store.Store, ip, channel, recipient, accountID string) error {
	lim := Defaults()
	ipKey, recKey, acctKey := authBucketKeys(ip, channel, recipient, accountID)
	if err := hitAuthBucket(ctx, st, ipKey, lim.AuthSendsPerIPPerHour, true); err != nil {
		return err
	}
	if err := hitAuthBucket(ctx, st, recKey, lim.AuthSendsPerHour, false); err != nil {
		return err
	}
	if err := hitAuthBucket(ctx, st, acctKey, lim.AuthSendsPerHour, false); err != nil {
		return err
	}
	return nil
}

// PeekAuthSend checks whether another send on this channel is allowed without
// consuming the allowance yet. Call RecordAuthSend after delivery succeeds so
// a failed email or WhatsApp send does not use up the person's allowance.
func PeekAuthSend(ctx context.Context, st store.Store, ip, channel, recipient, accountID string) error {
	peeker, ok := st.(ratePeeker)
	if !ok {
		return nil
	}
	lim := Defaults()
	ipKey, recKey, acctKey := authBucketKeys(ip, channel, recipient, accountID)
	if err := peekAuthBucket(ctx, st, peeker, ipKey, lim.AuthSendsPerIPPerHour, true); err != nil {
		return err
	}
	if err := peekAuthBucket(ctx, st, peeker, recKey, lim.AuthSendsPerHour, false); err != nil {
		return err
	}
	if err := peekAuthBucket(ctx, st, peeker, acctKey, lim.AuthSendsPerHour, false); err != nil {
		return err
	}
	return nil
}

// RecordAuthSend records one delivered verification code on this channel.
func RecordAuthSend(ctx context.Context, st store.Store, ip, channel, recipient, accountID string) {
	lim := Defaults()
	ipKey, recKey, acctKey := authBucketKeys(ip, channel, recipient, accountID)
	if ipKey != "" {
		_, _ = st.IncrRate(ctx, ipKey, time.Hour, lim.AuthSendsPerIPPerHour)
	}
	if recKey != "" {
		_, _ = st.IncrRate(ctx, recKey, time.Hour, lim.AuthSendsPerHour)
	}
	if acctKey != "" {
		_, _ = st.IncrRate(ctx, acctKey, time.Hour, lim.AuthSendsPerHour)
	}
}

func peekAuthBucket(ctx context.Context, st store.Store, peeker ratePeeker, key string, max int, ipGuard bool) error {
	if key == "" || max <= 0 {
		return nil
	}
	n, err := peeker.PeekRate(ctx, key)
	if err != nil {
		return err
	}
	if n < max {
		return nil
	}
	return authSendErr(ctx, st, key, ipGuard)
}

func hitAuthBucket(ctx context.Context, st store.Store, key string, max int, ipGuard bool) error {
	if key == "" || max <= 0 {
		return nil
	}
	_, err := st.IncrRate(ctx, key, time.Hour, max)
	if err == nil {
		return nil
	}
	if !errors.Is(err, store.ErrConflict) {
		return err
	}
	return authSendErr(ctx, st, key, ipGuard)
}

func authSendErr(ctx context.Context, st store.Store, key string, ipGuard bool) error {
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
