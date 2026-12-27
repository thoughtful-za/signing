package auth

import (
	"errors"
	"context"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/pquerna/otp/totp"
	"github.com/thoughtful-za/signing/internal/config"
	"github.com/thoughtful-za/signing/internal/crypto"
	"github.com/thoughtful-za/signing/internal/notify"
	"github.com/thoughtful-za/signing/internal/store"
	"github.com/thoughtful-za/signing/internal/validate"
)

// CookieTTL is the longest cookie life browsers keep (400 days). The
// refresh and CSRF cookies use it and are renewed on every use, so a
// browser stays signed in until the person logs out or clears browser data.
const (
	CookieAccess  = "__Host-signing-access"
	CookieRefresh = "__Host-signing-refresh"
	CookieCSRF    = "__Host-signing-csrf"
	AccessTTL     = 15 * time.Minute
	OTPTTL        = 4 * time.Hour
	MagicTTL      = 5 * time.Minute
	MaxOTPTries   = 5
	CookieTTL     = 400 * 24 * time.Hour
	// RefreshGrace is how long a refresh token that POST /v1/auth/refresh
	// replaced still works on ordinary requests, so a lost response or a
	// second tab can catch up. After that, presenting it is treated as reuse.
	RefreshGrace = 2 * time.Minute
)

type Service struct {
	Store  store.Store
	Notify notify.Notifier
	Cfg    config.Config
	// Now returns the current time. Nil means the real clock. Tests set it.
	Now func() time.Time
}

func (s *Service) Clock() time.Time {
	if s.Now != nil {
		return s.Now().UTC()
	}
	return time.Now().UTC()
}

type Tokens struct {
	Access  string
	Refresh string
	CSRF    string
	Session store.Session
}

func (s *Service) CheckSignupCode(ctx context.Context, ip, code string) error {
	if _, err := s.Store.IncrRate(ctx, "signup:"+ip, 15*time.Minute, s.Cfg.RateSignupLimit); err != nil {
		if !errors.Is(err, store.ErrConflict) {
			return store.StorageFault(err)
		}
		return fmt.Errorf("too many attempts, try again later")
	}
	got := crypto.HashSignupCode(s.Cfg.SignupCodeSalt, code)
	if !crypto.EqualHash(got, s.Cfg.SignupCodeHash) {
		return fmt.Errorf("that invitation code is not valid")
	}
	return nil
}

type SignupInput struct {
	FullName    string
	Email       string
	CountryCode string
	LocalNumber string
	Password    string
}

func (s *Service) StartSignup(ctx context.Context, in SignupInput) (store.User, error) {
	name, err := validate.FullName(in.FullName)
	if err != nil {
		return store.User{}, err
	}
	email, err := validate.Email(in.Email)
	if err != nil {
		return store.User{}, err
	}
	phone, err := validate.PhoneE164(in.CountryCode, in.LocalNumber)
	if err != nil {
		return store.User{}, err
	}
	if err := validate.Password(in.Password); err != nil {
		return store.User{}, err
	}
	existing, err := s.Store.GetUserByEmail(ctx, email)
	if err != nil && !errors.Is(err, store.ErrNotFound) {
		// A storage failure must not look like "no account yet" and start a second account.
		return store.User{}, store.StorageFault(err)
	}
	if err == nil {
		if existing.FullyVerified() {
			return store.User{}, fmt.Errorf("an account with this email already exists")
		}
		// A half-finished signup may be retried with a corrected phone number.
		if !existing.PhoneVerified && phone != "" && existing.Phone != phone {
			existing.Phone = phone
			existing.UpdatedAt = time.Now().UTC()
			if err := s.Store.PutUser(ctx, existing); err != nil {
				return store.User{}, err
			}
		}
		return existing, nil
	}
	id, err := crypto.RandomHex(12)
	if err != nil {
		return store.User{}, err
	}
	now := time.Now().UTC()
	u := store.User{
		ID:        id,
		FullName:  name,
		Email:     email,
		Phone:     phone,
		CreatedAt: now,
		UpdatedAt: now,
	}
	if in.Password != "" {
		hash, err := crypto.HashPassword(in.Password)
		if err != nil {
			return store.User{}, err
		}
		u.PasswordHash = hash
	}
	if err := s.Store.PutUser(ctx, u); err != nil {
		return store.User{}, err
	}
	return u, nil
}

func (s *Service) SendEmailOTP(ctx context.Context, email string) error {
	email, err := validate.Email(email)
	if err != nil {
		return err
	}
	code, err := s.issueOTP(ctx, "email", email)
	if err != nil {
		return err
	}
	return s.Notify.SendEmailOTP(ctx, email, code)
}

func (s *Service) SendWhatsAppOTP(ctx context.Context, phone string) error {
	code, err := s.issueOTP(ctx, "whatsapp", phone)
	if err != nil {
		return err
	}
	return s.Notify.SendWhatsAppOTP(ctx, phone, code)
}

// issueOTP returns the code to send for purpose/target.
//
// If an unused, unexpired code with fewer than MaxOTPTries wrong attempts exists
// and can be re-derived (it has a nonce), the same code is returned and its
// expiry is renewed to OTPTTL from now. The wrong-attempt counter is kept.
// Otherwise a new code is created with a fresh counter. Records written in the
// old format (no stored hash or no nonce) are replaced by a new code.
//
// Writes are conditional on the revision that was read, so concurrent requests
// cannot store two different codes: the loser re-reads and reuses the winner's.
func (s *Service) issueOTP(ctx context.Context, purpose, target string) (string, error) {
	for i := 0; i < 8; i++ {
		now := time.Now().UTC()
		cur, err := s.Store.GetOTP(ctx, purpose, target)
		exists := err == nil
		if err != nil && err != store.ErrNotFound {
			return "", err
		}
		if exists {
			if code, ok := s.reusableOTP(cur, purpose, target, now); ok {
				next := cur
				next.ExpiresAt = now.Add(OTPTTL)
				next.Rev = cur.Rev + 1
				swapped, err := s.Store.CompareAndSwapOTP(ctx, next, cur.Rev, true)
				if err != nil {
					return "", err
				}
				if swapped {
					return code, nil
				}
				continue
			}
		}
		nonce, err := crypto.RandomHex(16)
		if err != nil {
			return "", err
		}
		code := crypto.DeriveOTP(s.Cfg.OTPPepper, purpose, target, nonce)
		next := store.OTP{
			Purpose:   purpose,
			Target:    target,
			Nonce:     nonce,
			CodeHash:  crypto.HashOTP(s.Cfg.OTPPepper, purpose, target, code),
			ExpiresAt: now.Add(OTPTTL),
			Rev:       1,
		}
		if exists {
			next.Rev = cur.Rev + 1
		}
		swapped, err := s.Store.CompareAndSwapOTP(ctx, next, cur.Rev, exists)
		if err != nil {
			return "", err
		}
		if swapped {
			return code, nil
		}
	}
	return "", fmt.Errorf("could not prepare a verification code, try again")
}

func (s *Service) reusableOTP(cur store.OTP, purpose, target string, now time.Time) (string, bool) {
	if cur.Verified || cur.Attempts >= MaxOTPTries || !now.Before(cur.ExpiresAt) {
		return "", false
	}
	if cur.Nonce == "" || cur.CodeHash == "" {
		return "", false
	}
	code := crypto.DeriveOTP(s.Cfg.OTPPepper, purpose, target, cur.Nonce)
	if !crypto.EqualHash(crypto.HashOTP(s.Cfg.OTPPepper, purpose, target, code), cur.CodeHash) {
		// Secret changed since the code was issued; it could never verify.
		return "", false
	}
	return code, true
}

func (s *Service) VerifyOTP(ctx context.Context, purpose, target, code string) error {
	if err := validate.OTP(code); err != nil {
		return err
	}
	for i := 0; i < 8; i++ {
		otp, err := s.Store.GetOTP(ctx, purpose, target)
		if err != nil {
			if !errors.Is(err, store.ErrNotFound) {
				return store.StorageFault(err)
			}
			return fmt.Errorf("request a new code")
		}
		if time.Now().UTC().After(otp.ExpiresAt) {
			return fmt.Errorf("that code has expired, request a new code")
		}
		if otp.Verified {
			return fmt.Errorf("that code has already been used")
		}
		if otp.Attempts >= MaxOTPTries {
			return fmt.Errorf("too many incorrect attempts, request a new code")
		}
		if otp.CodeHash == "" {
			// Old-format record whose hash was never stored.
			return fmt.Errorf("that code is no longer valid, request a new code")
		}
		want := crypto.HashOTP(s.Cfg.OTPPepper, purpose, target, code)
		next := otp
		next.Rev = otp.Rev + 1
		if !crypto.EqualHash(want, otp.CodeHash) {
			next.Attempts++
			swapped, err := s.Store.CompareAndSwapOTP(ctx, next, otp.Rev, true)
			if err != nil {
				return err
			}
			if !swapped {
				continue
			}
			if next.Attempts >= MaxOTPTries {
				return fmt.Errorf("too many incorrect attempts, request a new code")
			}
			return fmt.Errorf("that code is not correct")
		}
		next.Verified = true
		swapped, err := s.Store.CompareAndSwapOTP(ctx, next, otp.Rev, true)
		if err != nil {
			return err
		}
		if !swapped {
			continue
		}
		return nil
	}
	return fmt.Errorf("could not check that code, try again")
}

func (s *Service) MarkEmailVerified(ctx context.Context, userID string) (store.User, error) {
	u, err := s.Store.GetUser(ctx, userID)
	if err != nil {
		return store.User{}, err
	}
	u.EmailVerified = true
	u.UpdatedAt = time.Now().UTC()
	return u, s.Store.PutUser(ctx, u)
}

func (s *Service) MarkPhoneVerified(ctx context.Context, userID, phone string) (store.User, error) {
	u, err := s.Store.GetUser(ctx, userID)
	if err != nil {
		return store.User{}, err
	}
	if phone != "" {
		u.Phone = phone
	}
	u.PhoneVerified = true
	u.UpdatedAt = time.Now().UTC()
	return u, s.Store.PutUser(ctx, u)
}

func (s *Service) LoginPassword(ctx context.Context, email, password string) (store.User, error) {
	email, err := validate.Email(email)
	if err != nil {
		return store.User{}, err
	}
	u, err := s.Store.GetUserByEmail(ctx, email)
	if err != nil && !errors.Is(err, store.ErrNotFound) {
		return store.User{}, store.StorageFault(err)
	}
	if err != nil || u.PasswordHash == "" || !crypto.VerifyPassword(u.PasswordHash, password) {
		return store.User{}, fmt.Errorf("email or password is not correct")
	}
	return u, nil
}

func (s *Service) IssueMagicLink(ctx context.Context, email, origin string) error {
	email, err := validate.Email(email)
	if err != nil {
		return err
	}
	u, err := s.Store.GetUserByEmail(ctx, email)
	if err != nil {
		if !errors.Is(err, store.ErrNotFound) {
			return store.StorageFault(err)
		}
		return nil
	}
	raw, err := crypto.RandomHex(24)
	if err != nil {
		return err
	}
	ml := store.MagicLink{
		TokenHash: crypto.SHA256Hex(raw),
		UserID:    u.ID,
		ExpiresAt: time.Now().UTC().Add(MagicTTL),
	}
	if err := s.Store.PutMagic(ctx, ml); err != nil {
		return err
	}
	link := strings.TrimRight(origin, "/") + "/auth/magic/" + raw
	body := "Use this link to sign in to Signing.co.za. It expires in 5 minutes and works only once:\n\n" + link
	return s.Notify.SendEmail(ctx, email, "Your Signing.co.za sign-in link", body)
}

func (s *Service) ConsumeMagic(ctx context.Context, raw string) (store.User, error) {
	ml, err := s.Store.GetMagic(ctx, crypto.SHA256Hex(raw))
	if err != nil {
		if !errors.Is(err, store.ErrNotFound) {
			return store.User{}, store.StorageFault(err)
		}
		return store.User{}, fmt.Errorf("that sign-in link is not valid")
	}
	if ml.Used || time.Now().UTC().After(ml.ExpiresAt) {
		return store.User{}, fmt.Errorf("that sign-in link has expired")
	}
	ml.Used = true
	if err := s.Store.PutMagic(ctx, ml); err != nil {
		return store.User{}, err
	}
	return s.Store.GetUser(ctx, ml.UserID)
}

func (s *Service) CreateSession(ctx context.Context, u store.User, ip, ua string, pending2FA bool) (Tokens, error) {
	return s.CreateSessionWithMethod(ctx, u, ip, ua, pending2FA, "")
}

// Sign-in methods recorded on a session.
const (
	SignInPassword  = "password"
	SignInEmailLink = "email_link"
	SignInSignup    = "signup"
	SignInReenable  = "reenable"
)

// CreateSessionWithMethod starts a session and records how the user signed in.
func (s *Service) CreateSessionWithMethod(ctx context.Context, u store.User, ip, ua string, pending2FA bool, method string) (Tokens, error) {
	sid, err := crypto.RandomHex(16)
	if err != nil {
		return Tokens{}, err
	}
	fid, err := crypto.RandomHex(16)
	if err != nil {
		return Tokens{}, err
	}
	access, err := crypto.RandomHex(24)
	if err != nil {
		return Tokens{}, err
	}
	refresh, err := crypto.RandomHex(32)
	if err != nil {
		return Tokens{}, err
	}
	csrf, err := crypto.RandomHex(16)
	if err != nil {
		return Tokens{}, err
	}
	now := s.Clock()
	sess := store.Session{
		ID:            sid,
		UserID:        u.ID,
		FamilyID:      fid,
		AccessHash:    crypto.SHA256Hex(access),
		RefreshHash:   crypto.SHA256Hex(refresh),
		DeviceLabel:   DescribeDevice(ua).Name,
		IP:            ip,
		UserAgent:     ua,
		DeviceID:      DeviceIDFrom(ctx),
		ReplacesID:    replacesFrom(ctx),
		Pending2FA:    pending2FA,
		SignInMethod:  method,
		AccessExpires: now.Add(AccessTTL),
		LastActive:    now,
		CreatedAt:     now,
	}
	if err := s.Store.PutSession(ctx, sess); err != nil {
		return Tokens{}, err
	}
	return Tokens{Access: access, Refresh: refresh, CSRF: csrf, Session: sess}, nil
}

// Refresh rotates the refresh token. It is used by POST /v1/auth/refresh.
// Presenting a refresh token that was already replaced revokes the whole
// session family, as before.
func (s *Service) Refresh(ctx context.Context, refresh string) (Tokens, error) {
	hash := crypto.SHA256Hex(refresh)
	sess, err := s.Store.GetSessionByRefreshHash(ctx, hash)
	if err != nil && !errors.Is(err, store.ErrNotFound) {
		return Tokens{}, store.StorageFault(err)
	}
	if err != nil {
		stolen, err2 := s.Store.GetSessionByPrevRefreshHash(ctx, hash)
		if err2 != nil && !errors.Is(err2, store.ErrNotFound) {
			return Tokens{}, store.StorageFault(err2)
		}
		if err2 == nil {
			_ = s.Store.RevokeSessionFamily(ctx, stolen.FamilyID)
			return Tokens{}, fmt.Errorf("session reuse detected")
		}
		return Tokens{}, fmt.Errorf("session expired")
	}
	if sess.Revoked {
		return Tokens{}, fmt.Errorf("session expired")
	}
	before := sess
	access, err := crypto.RandomHex(24)
	if err != nil {
		return Tokens{}, err
	}
	next, err := crypto.RandomHex(32)
	if err != nil {
		return Tokens{}, err
	}
	csrf, err := crypto.RandomHex(16)
	if err != nil {
		return Tokens{}, err
	}
	enc, err := crypto.Encrypt(crypto.KeyFromSecret(s.Cfg.SessionSecret), next)
	if err != nil {
		return Tokens{}, err
	}
	now := s.Clock()
	sess.PrevRefreshHash = sess.RefreshHash
	sess.RefreshHash = crypto.SHA256Hex(next)
	sess.RefreshEnc = enc
	sess.RefreshRotatedAt = now
	sess.AccessHash = crypto.SHA256Hex(access)
	sess.AccessExpires = now.Add(AccessTTL)
	sess.LastActive = now
	ok, err := s.Store.CompareAndSwapSession(ctx, before, sess)
	if err != nil {
		return Tokens{}, err
	}
	if !ok {
		// A logout, revoke or another rotation changed the session first.
		return Tokens{}, fmt.Errorf("session expired")
	}
	return Tokens{Access: access, Refresh: next, CSRF: csrf, Session: sess}, nil
}

// Renew keeps a signed-in browser signed in without replacing its refresh
// token. It issues a new access token when the current one is missing or
// past its 15 minutes, and otherwise keeps the current one. Because the
// refresh token does not change, two tabs renewing at the same moment, a
// retry after a lost response, or a request sent just as the access token
// runs out can never look like token theft.
//
// If the browser still holds the refresh token that POST /v1/auth/refresh
// replaced, the session carries on only during RefreshGrace, and
// cookieRefresh returns the current refresh token so the browser catches up.
// After the grace period the replaced token is treated as reuse and the
// session family is revoked, as POST /v1/auth/refresh does.
//
// Sessions rotated by the earlier live code, which replaced the refresh
// token without sending the new one and stored no encrypted copy, have no
// rotation time. Their replaced token is caught up once: a new refresh token
// is issued and sent, and the old one then has only RefreshGrace left.
//
// Every write is a compare-and-swap against the record that was read, so a
// logout, logout everywhere, device revoke or family revoke that lands at
// the same moment cannot be overwritten and bring the session back.
func (s *Service) Renew(ctx context.Context, refresh, access string) (sess store.Session, newAccess, cookieRefresh string, rotated bool, err error) {
	if refresh == "" {
		return store.Session{}, "", "", false, fmt.Errorf("not signed in")
	}
	hash := crypto.SHA256Hex(refresh)
	for attempt := 0; attempt < 4; attempt++ {
		sess, newAccess, cookieRefresh, rotated, err, retry := s.renewOnce(ctx, hash, refresh, access)
		if !retry {
			return sess, newAccess, cookieRefresh, rotated, err
		}
	}
	return store.Session{}, "", "", false, fmt.Errorf("not signed in")
}

func (s *Service) renewOnce(ctx context.Context, hash, refresh, access string) (store.Session, string, string, bool, error, bool) {
	notIn := fmt.Errorf("not signed in")
	prev := false
	sess, err := s.Store.GetSessionByRefreshHash(ctx, hash)
	if err != nil && !errors.Is(err, store.ErrNotFound) {
		return store.Session{}, "", "", false, store.StorageFault(err), false
	}
	if err != nil {
		found, err2 := s.Store.GetSessionByPrevRefreshHash(ctx, hash)
		if err2 != nil && !errors.Is(err2, store.ErrNotFound) {
			return store.Session{}, "", "", false, store.StorageFault(err2), false
		}
		if err2 != nil || found.Revoked || found.PrevRefreshHash != hash {
			return store.Session{}, "", "", false, notIn, false
		}
		sess = found
		prev = true
		access = ""
	}
	if sess.Revoked {
		return store.Session{}, "", "", false, notIn, false
	}
	before := sess
	now := s.Clock()
	cookieRefresh := refresh
	changed := false

	if prev {
		legacy := sess.RefreshRotatedAt.IsZero() && sess.RefreshEnc == ""
		if !legacy && (sess.RefreshRotatedAt.IsZero() || now.Sub(sess.RefreshRotatedAt) > RefreshGrace) {
			_ = s.Store.RevokeSessionFamily(ctx, sess.FamilyID)
			return store.Session{}, "", "", false, notIn, false
		}
		if legacy {
			next, err := crypto.RandomHex(32)
			if err != nil {
				return store.Session{}, "", "", false, err, false
			}
			enc, err := crypto.Encrypt(crypto.KeyFromSecret(s.Cfg.SessionSecret), next)
			if err != nil {
				return store.Session{}, "", "", false, err, false
			}
			// Keep the browser's old token as the previous one, so a lost
			// response can retry within the grace period.
			sess.RefreshHash = crypto.SHA256Hex(next)
			sess.RefreshEnc = enc
			sess.RefreshRotatedAt = now
			cookieRefresh = next
			changed = true
		} else if cur, ok := s.currentRefresh(sess); ok {
			cookieRefresh = cur
		} else {
			return store.Session{}, "", "", false, notIn, false
		}
	}

	if !changed && access != "" && crypto.SHA256Hex(access) == sess.AccessHash && now.Before(sess.AccessExpires) {
		return sess, "", cookieRefresh, false, nil, false
	}
	nextAccess, err := crypto.RandomHex(24)
	if err != nil {
		return store.Session{}, "", "", false, err, false
	}
	sess.AccessHash = crypto.SHA256Hex(nextAccess)
	sess.AccessExpires = now.Add(AccessTTL)
	sess.LastActive = now
	ok, err := s.Store.CompareAndSwapSession(ctx, before, sess)
	if err != nil {
		return store.Session{}, "", "", false, err, false
	}
	if !ok {
		return store.Session{}, "", "", false, notIn, true
	}
	return sess, nextAccess, cookieRefresh, true, nil, false
}

func (s *Service) currentRefresh(sess store.Session) (string, bool) {
	if sess.RefreshEnc == "" {
		return "", false
	}
	cur, err := crypto.Decrypt(crypto.KeyFromSecret(s.Cfg.SessionSecret), sess.RefreshEnc)
	if err != nil || crypto.SHA256Hex(cur) != sess.RefreshHash {
		return "", false
	}
	return cur, true
}

func (s *Service) UserFromAccess(ctx context.Context, access string) (store.User, store.Session, error) {
	if access == "" {
		return store.User{}, store.Session{}, fmt.Errorf("not signed in")
	}
	sess, err := s.Store.GetSessionByAccessHash(ctx, crypto.SHA256Hex(access))
	if err != nil && !errors.Is(err, store.ErrNotFound) {
		return store.User{}, store.Session{}, store.StorageFault(err)
	}
	if err != nil || sess.Revoked {
		return store.User{}, store.Session{}, fmt.Errorf("not signed in")
	}
	if s.Clock().After(sess.AccessExpires) {
		return store.User{}, sess, fmt.Errorf("access expired")
	}
	u, err := s.Store.GetUser(ctx, sess.UserID)
	if err != nil && !errors.Is(err, store.ErrNotFound) {
		return store.User{}, sess, store.StorageFault(err)
	}
	return u, sess, err
}

func (s *Service) Complete2FA(ctx context.Context, sess store.Session) error {
	before := sess
	sess.Pending2FA = false
	sess.LastActive = s.Clock()
	ok, err := s.Store.CompareAndSwapSession(ctx, before, sess)
	if err != nil {
		return err
	}
	if !ok {
		return fmt.Errorf("session changed, sign in again")
	}
	return nil
}

func (s *Service) Logout(ctx context.Context, sess store.Session) error {
	sess.Revoked = true
	return s.Store.PutSession(ctx, sess)
}

// LogoutOthers revokes every session of the user except the one kept.
// Sessions without a family are revoked one by one.
func (s *Service) LogoutOthers(ctx context.Context, userID, keepSessionID string) (int, error) {
	list, err := s.Store.ListSessionsByUser(ctx, userID)
	if err != nil {
		return 0, err
	}
	keepFamily := ""
	for _, sess := range list {
		if sess.ID == keepSessionID {
			keepFamily = sess.FamilyID
		}
	}
	seen := map[string]struct{}{}
	n := 0
	for _, sess := range list {
		if sess.ID == keepSessionID || sess.Revoked {
			continue
		}
		if sess.FamilyID != "" && keepFamily != "" && sess.FamilyID == keepFamily {
			continue
		}
		if sess.FamilyID == "" {
			if err := s.Logout(ctx, sess); err != nil {
				return n, err
			}
			n++
			continue
		}
		if _, ok := seen[sess.FamilyID]; ok {
			continue
		}
		seen[sess.FamilyID] = struct{}{}
		if err := s.Store.RevokeSessionFamily(ctx, sess.FamilyID); err != nil {
			return n, err
		}
		n++
	}
	return n, nil
}

func (s *Service) LogoutAll(ctx context.Context, userID string) error {
	list, err := s.Store.ListSessionsByUser(ctx, userID)
	if err != nil {
		return err
	}
	seen := map[string]struct{}{}
	for _, sess := range list {
		if _, ok := seen[sess.FamilyID]; ok {
			continue
		}
		seen[sess.FamilyID] = struct{}{}
		if err := s.Store.RevokeSessionFamily(ctx, sess.FamilyID); err != nil {
			return err
		}
	}
	return nil
}

func (s *Service) SetupTOTP(ctx context.Context, u store.User) (secret, url string, err error) {
	key, err := totp.Generate(totp.GenerateOpts{Issuer: "Signing.co.za", AccountName: u.Email})
	if err != nil {
		return "", "", err
	}
	enc, err := crypto.Encrypt(crypto.KeyFromSecret(s.Cfg.TOTPKey), key.Secret())
	if err != nil {
		return "", "", err
	}
	u.TOTPSecretEnc = enc
	u.UpdatedAt = time.Now().UTC()
	if err := s.Store.PutUser(ctx, u); err != nil {
		return "", "", err
	}
	return key.Secret(), key.URL(), nil
}

func (s *Service) ConfirmTOTP(ctx context.Context, u store.User, code string) ([]string, error) {
	secret, err := crypto.Decrypt(crypto.KeyFromSecret(s.Cfg.TOTPKey), u.TOTPSecretEnc)
	if err != nil {
		return nil, fmt.Errorf("start 2FA setup first")
	}
	if !totp.Validate(code, secret) {
		return nil, fmt.Errorf("that authenticator code is not correct")
	}
	var plain []string
	var hashes []string
	for i := 0; i < 8; i++ {
		c, err := crypto.RandomHex(4)
		if err != nil {
			return nil, err
		}
		plain = append(plain, c)
		hashes = append(hashes, crypto.SHA256Hex(c))
	}
	u.TOTPEnabled = true
	u.RecoveryHashes = hashes
	u.UpdatedAt = time.Now().UTC()
	return plain, s.Store.PutUser(ctx, u)
}

func (s *Service) VerifyTOTP(ctx context.Context, u store.User, code string) error {
	secret, err := crypto.Decrypt(crypto.KeyFromSecret(s.Cfg.TOTPKey), u.TOTPSecretEnc)
	if err != nil {
		return fmt.Errorf("2FA is not set up")
	}
	if totp.Validate(code, secret) {
		return nil
	}
	h := crypto.SHA256Hex(code)
	for i, rh := range u.RecoveryHashes {
		if crypto.EqualHash(h, rh) {
			u.RecoveryHashes = append(u.RecoveryHashes[:i], u.RecoveryHashes[i+1:]...)
			_ = s.Store.PutUser(ctx, u)
			return nil
		}
	}
	return fmt.Errorf("that authenticator code is not correct")
}

func (s *Service) DisableTOTP(ctx context.Context, u store.User, code string) error {
	if err := s.VerifyTOTP(ctx, u, code); err != nil {
		return err
	}
	u.TOTPEnabled = false
	u.UpdatedAt = time.Now().UTC()
	return s.Store.PutUser(ctx, u)
}

func (s *Service) SetPassword(ctx context.Context, u store.User, password string) error {
	if err := validate.Password(password); err != nil {
		return err
	}
	if password == "" {
		return fmt.Errorf("password is required")
	}
	hash, err := crypto.HashPassword(password)
	if err != nil {
		return err
	}
	u.PasswordHash = hash
	u.UpdatedAt = time.Now().UTC()
	return s.Store.PutUser(ctx, u)
}

// SetAuthCookies writes the sign-in cookies for a new or rotated session.
// A session still waiting for its authenticator code keeps browser-session
// cookies, as before, so closing the browser ends that half-finished step.
func SetAuthCookies(w http.ResponseWriter, t Tokens, secure bool) {
	SetSessionCookies(w, t, secure, !t.Session.Pending2FA)
}

// SetSessionCookies writes the sign-in cookies. When lasting is true the
// refresh and CSRF cookies live for CookieTTL (400 days) and are written
// again on later visits, which restarts those 400 days.
func SetSessionCookies(w http.ResponseWriter, t Tokens, secure, lasting bool) {
	life := 0
	if lasting {
		life = int(CookieTTL.Seconds())
	}
	if t.Access != "" {
		writeCookie(w, CookieAccess, t.Access, int(AccessTTL.Seconds()), true, secure)
	}
	if t.Refresh != "" {
		writeCookie(w, CookieRefresh, t.Refresh, life, true, secure)
	}
	if t.CSRF != "" {
		writeCookie(w, CookieCSRF, t.CSRF, life, false, secure)
	}
}

func ClearAuthCookies(w http.ResponseWriter, secure bool) {
	writeCookie(w, CookieAccess, "", -1, true, secure)
	writeCookie(w, CookieRefresh, "", -1, true, secure)
	writeCookie(w, CookieCSRF, "", -1, false, secure)
}

func writeCookie(w http.ResponseWriter, name, value string, maxAge int, httpOnly, secure bool) {
	c := &http.Cookie{
		Name:     name,
		Value:    value,
		Path:     "/",
		HttpOnly: httpOnly,
		Secure:   secure || strings.HasPrefix(name, "__Host-"),
		SameSite: http.SameSiteLaxMode,
	}
	if !secure && strings.HasPrefix(name, "__Host-") {
		// Local HTTP cannot set __Host- cookies without Secure. Keep the prefix in production.
		c.Secure = false
		c.Name = strings.TrimPrefix(name, "__Host-")
	}
	if maxAge != 0 {
		c.MaxAge = maxAge
	}
	http.SetCookie(w, c)
}

func CookieValue(r *http.Request, name string, secure bool) string {
	if c, err := r.Cookie(name); err == nil {
		return c.Value
	}
	if !secure {
		if c, err := r.Cookie(strings.TrimPrefix(name, "__Host-")); err == nil {
			return c.Value
		}
	}
	return ""
}

func deviceLabel(ua string) string {
	ua = strings.TrimSpace(ua)
	if ua == "" {
		return "Unknown device"
	}
	if len(ua) > 80 {
		return ua[:80]
	}
	return ua
}

func DashboardAllowed(u store.User, sess store.Session) error {
	if !u.FullyVerified() {
		return fmt.Errorf("verify both email and WhatsApp before opening the dashboard")
	}
	if sess.Pending2FA {
		return fmt.Errorf("enter your authenticator code")
	}
	return nil
}
