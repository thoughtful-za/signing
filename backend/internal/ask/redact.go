package ask

import (
	"regexp"
	"strings"
	"unicode"
)

const redacted = "[removed]"

var (
	reEmail = regexp.MustCompile(`[A-Za-z0-9._%+\-]+@[A-Za-z0-9.\-]+\.[A-Za-z]{2,}`)
	// API keys, bearer tokens and long opaque secrets.
	reSecret = regexp.MustCompile(`(?i)\b(sk_[A-Za-z0-9_\-]{6,}|bearer\s+[A-Za-z0-9._\-]{8,}|[A-Za-z0-9_\-]{32,})\b`)
	// Digit runs that may contain spaces or dashes: card numbers, SA ID numbers, phone numbers.
	reDigitRun = regexp.MustCompile(`\+?\d(?:[\d \-.()]{5,}\d)`)
	// Short codes: 4 to 8 digits, optionally split by one space (for example "123 456").
	reShortCode = regexp.MustCompile(`\b\d{2,4} ?\d{2,4}\b`)
	reCodeWord  = regexp.MustCompile(`(?i)\b(code|codes|pin|otp|password|passcode|recovery)\b`)
	reRecovery  = regexp.MustCompile(`\b[0-9a-f]{8}\b`)
	// Signing links and preview links carry a secret code or token.
	reLinkCode = regexp.MustCompile(`(?i)(/(?:s|p)/)[A-Za-z0-9_\-]{4,}`)
	// A bare code: 10 to 31 letters and digits (no dashes, so page names like enable-2fa stay) with at least one digit and one
	// letter, such as a 12-character signing code. Ordinary words have no digits.
	reBareCode = regexp.MustCompile(`\b[A-Za-z0-9]{10,31}\b`)
	rePage     = regexp.MustCompile(`^/[A-Za-z0-9/_\-.]{0,120}$`)
)

func digitsOnly(s string) string {
	var b strings.Builder
	for _, r := range s {
		if unicode.IsDigit(r) {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// Redact removes obvious emails, phone numbers, SA ID numbers, card numbers,
// one-time codes, recovery codes and secrets from text before it leaves the server.
func Redact(s string) string {
	s = reLinkCode.ReplaceAllString(s, "$1"+redacted)
	s = reBareCode.ReplaceAllStringFunc(s, func(m string) string {
		hasDigit, hasLetter := false, false
		for _, r := range m {
			if r >= '0' && r <= '9' {
				hasDigit = true
			} else if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') {
				hasLetter = true
			}
		}
		if hasDigit && hasLetter {
			return redacted
		}
		return m
	})
	s = reEmail.ReplaceAllString(s, redacted)
	s = reSecret.ReplaceAllString(s, redacted)
	s = reDigitRun.ReplaceAllStringFunc(s, func(m string) string {
		n := len(digitsOnly(m))
		if n >= 9 && n <= 19 {
			return redacted
		}
		return m
	})
	// Short digit codes are removed only when the text mentions a code, PIN or password,
	// so ordinary numbers such as a year or "30 days" stay.
	if reCodeWord.MatchString(s) {
		s = reShortCode.ReplaceAllStringFunc(s, func(m string) string {
			n := len(digitsOnly(m))
			if n >= 4 && n <= 8 {
				return redacted
			}
			return m
		})
	}
	if reCodeWord.MatchString(s) {
		s = reRecovery.ReplaceAllString(s, redacted)
	}
	return s
}

// CleanPage keeps only a plain public path. Signing links (/s/...) carry a
// secret code, so they are reduced to "/s/". Preview links (/p/...) carry a
// secret token, so they are reduced to "/p/".
func CleanPage(p string) string {
	if i := strings.IndexAny(p, "?#"); i >= 0 {
		p = p[:i]
	}
	if !rePage.MatchString(p) {
		return ""
	}
	for _, prefix := range []string{"/s/", "/p/", "/invite/", "/auth/", "/app/b/"} {
		if strings.HasPrefix(p, prefix) {
			return prefix
		}
	}
	return p
}
