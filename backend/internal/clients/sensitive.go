package clients

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"regexp"
	"strings"
	"unicode"

	"github.com/thoughtful-za/signing/internal/store"
)

var (
	// Keys or labels that must never be gathered into client records.
	excludedKeyRe = regexp.MustCompile(`(?i)\b(pin|otp|passcode|password|secret|token|ip[_\s-]?addr|ip[_\s-]?address|user[_\s-]?agent|signature|initials|verification[_\s-]?code|auth[_\s-]?code)\b`)

	// Keys or labels considered sensitive under POPIA: masked in UI/API until
	// explicitly revealed, and NEVER sent to Gemini AI.
	sensitiveKeyRe = regexp.MustCompile(`(?i)(id[_\s-]?num|id[_\s-]?no|sa[_\s-]?id|identity|passport|tax[_\s-]?num|tax[_\s-]?no|income[_\s-]?tax|sars|bank|account[_\s-]?num|account[_\s-]?no|acc[_\s-]?num|acc[_\s-]?no|branch[_\s-]?code|iban|swift|bic|card[_\s-]?num|cvv|routing|pin|otp|secret)`)

	// Value patterns that look like South African ID numbers (13 digits),
	// bank account / card numbers (9-19 digits), or passport numbers.
	saIDValueRe     = regexp.MustCompile(`\b\d{13}\b`)
	longDigitsRe    = regexp.MustCompile(`\b(?:\d[\s-]?){9,19}\b`)
	passportValueRe = regexp.MustCompile(`(?i)\b[A-Z]{1,2}\d{7,9}\b`)
	taxValueRe      = regexp.MustCompile(`\b\d{10}\b`)
)

// IsExcludedFromGathering reports whether a package field must never be stored
// on a client record (signatures, initials, PINs, OTPs, IPs).
func IsExcludedFromGathering(fieldType, key, label string) bool {
	ft := strings.ToLower(strings.TrimSpace(fieldType))
	if ft == store.FieldSignature || ft == store.FieldInitials {
		return true
	}
	return excludedKeyRe.MatchString(key) || excludedKeyRe.MatchString(label)
}

// IsSensitiveField reports whether a field holds sensitive personal or financial
// identifiers (ID, passport, tax, bank account, etc.).
func IsSensitiveField(key, label, value string) bool {
	if sensitiveKeyRe.MatchString(key) || sensitiveKeyRe.MatchString(label) {
		return true
	}
	trimmed := strings.TrimSpace(value)
	if trimmed == "" {
		return false
	}
	// Do not flag E.164 phone numbers as sensitive bank/tax numbers.
	if strings.HasPrefix(trimmed, "+") {
		return false
	}
	digits := onlyDigits(trimmed)
	if len(digits) == 13 && saIDValueRe.MatchString(digits) {
		return true
	}
	return false
}

// MaskSensitiveValue replaces most characters with bullets, showing at most
// the last 4 characters when the value is at least 8 characters long.
func MaskSensitiveValue(val string) string {
	r := []rune(strings.TrimSpace(val))
	if len(r) == 0 {
		return ""
	}
	if len(r) < 8 {
		return "••••••••"
	}
	return "••••••••" + string(r[len(r)-4:])
}

// MaskClientForResponse returns a copy of c with all sensitive field values
// replaced by masked strings.
func MaskClientForResponse(c store.Client) store.Client {
	out := c
	// Existing records saved before phones were stored in +27 form are shown
	// and treated in +27 form. The stored record changes on its next write.
	out.Phone = StorePhone(c.Phone)
	if len(c.Fields) > 0 {
		out.Fields = make([]store.ClientField, len(c.Fields))
		for i, f := range c.Fields {
			if f.Sensitive || IsSensitiveField(f.Key, f.Label, f.Value) {
				f.Sensitive = true
				f.Masked = true
				f.Value = MaskSensitiveValue(f.Value)
			}
			out.Fields[i] = f
		}
	}
	// Never expose internal suppression hashes in API responses.
	out.SuppressedHashes = nil
	out.SuppressedPackageIDs = nil
	return out
}

// ScrubForAI strips anything resembling SA ID numbers, bank account numbers,
// tax numbers, or passport numbers from free text before sending to Gemini.
func ScrubForAI(text string) string {
	s := ScrubForAIKeepLen(text)
	if len(s) > 160 {
		s = s[:160]
	}
	return s
}

// ScrubForAIKeepLen strips the same identifiers as ScrubForAI without clipping.
func ScrubForAIKeepLen(text string) string {
	s := strings.TrimSpace(text)
	if s == "" {
		return ""
	}
	s = saIDValueRe.ReplaceAllString(s, "[REDACTED]")
	s = longDigitsRe.ReplaceAllString(s, "[REDACTED]")
	s = passportValueRe.ReplaceAllString(s, "[REDACTED]")
	s = taxValueRe.ReplaceAllString(s, "[REDACTED]")
	return s
}

func onlyDigits(s string) string {
	var b strings.Builder
	for _, r := range s {
		if r >= '0' && r <= '9' {
			b.WriteRune(r)
		}
	}
	return b.String()
}

func NormalizeEmail(email string) string {
	return strings.ToLower(strings.TrimSpace(email))
}

// NormalizePhone converts South African phone numbers into E.164 (+27...) and
// cleans international E.164 numbers. Returns "" if empty.
func NormalizePhone(phone string) string {
	raw := strings.TrimSpace(phone)
	if raw == "" {
		return ""
	}
	// Remove common formatting like "(0)" in "+27 (0)82 123 4567"
	cleaned := strings.ReplaceAll(raw, "(0)", "")
	digits := onlyDigits(cleaned)
	if digits == "" {
		return ""
	}
	if strings.HasPrefix(cleaned, "+") {
		if strings.HasPrefix(digits, "270") && len(digits) == 12 {
			digits = "27" + digits[3:]
		}
		return "+" + digits
	}
	if strings.HasPrefix(digits, "00") && len(digits) > 9 {
		return "+" + digits[2:]
	}
	if strings.HasPrefix(digits, "0") && len(digits) == 10 {
		return "+27" + digits[1:]
	}
	if strings.HasPrefix(digits, "27") && len(digits) == 11 {
		return "+" + digits
	}
	if len(digits) >= 7 && len(digits) <= 15 {
		return "+" + digits
	}
	return raw
}

// FormatPhoneDisplay formats a normalized SA number nicely for display.
func FormatPhoneDisplay(phone string) string {
	norm := NormalizePhone(phone)
	if strings.HasPrefix(norm, "+27") && len(norm) == 12 {
		return norm[:3] + " " + norm[3:5] + " " + norm[5:8] + " " + norm[8:]
	}
	return norm
}

func NormalizeName(name string) string {
	fields := strings.Fields(strings.ToLower(strings.TrimSpace(name)))
	return strings.Join(fields, " ")
}

// NamesCompatible returns true when two display names are the same person
// (case/whitespace-insensitive) or when either side is blank.
// It returns false when both sides have distinct non-empty names so shared
// family or office emails/phones are never auto-merged.
func NamesCompatible(a, b string) bool {
	na, nb := NormalizeName(a), NormalizeName(b)
	if na == "" || nb == "" {
		return true
	}
	return na == nb
}

var smallNameWords = map[string]bool{
	"van": true, "der": true, "de": true, "du": true, "la": true, "le": true,
	"of": true, "and": true, "the": true, "for": true,
}

// TidyName cleans whitespace and fixes ALL-CAPS or all-lowercase names into
// readable title case without mangling mixed-case names like "McDonald".
func TidyName(name string) string {
	parts := strings.Fields(strings.TrimSpace(name))
	if len(parts) == 0 {
		return ""
	}
	joined := strings.Join(parts, " ")
	hasLower, hasUpper := false, false
	for _, r := range joined {
		if unicode.IsLower(r) {
			hasLower = true
		} else if unicode.IsUpper(r) {
			hasUpper = true
		}
	}
	if hasLower && hasUpper {
		return joined
	}
	for i, w := range parts {
		lw := strings.ToLower(w)
		if lw == "(pty)" {
			parts[i] = "(Pty)"
			continue
		}
		if lw == "ltd" || lw == "ltd." {
			parts[i] = "Ltd"
			continue
		}
		if lw == "cc" || lw == "npc" || lw == "inc" {
			parts[i] = strings.ToUpper(lw)
			continue
		}
		if i > 0 && smallNameWords[lw] {
			parts[i] = lw
			continue
		}
		r := []rune(lw)
		if len(r) > 0 {
			r[0] = unicode.ToUpper(r[0])
		}
		parts[i] = string(r)
	}
	return strings.Join(parts, " ")
}

func SlugKey(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	var b strings.Builder
	prevUnder := false
	for _, r := range s {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
			prevUnder = false
		} else if !prevUnder && b.Len() > 0 {
			b.WriteByte('_')
			prevUnder = true
		}
	}
	out := strings.Trim(b.String(), "_")
	if out == "" {
		return "detail"
	}
	return out
}

// SuppressionHash computes a keyed HMAC-SHA256 hash using the server secret so
// removed client contact keys are not vulnerable to offline dictionary guessing.
// If secret is empty (e.g. unit tests without secret), returns "" and removal
// relies strictly on SuppressedPackageIDs.
func SuppressionHash(secret, businessID, kind, normalizedValue string) string {
	if normalizedValue == "" || secret == "" {
		return ""
	}
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte("client-suppress:" + businessID + ":" + kind + ":" + normalizedValue))
	return hex.EncodeToString(mac.Sum(nil))
}

// StorePhone returns the stored form of a client phone number: international
// +27 format for South African numbers and international form for other
// numbers that are clearly international. Values that cannot be parsed
// confidently are returned trimmed but otherwise unchanged. This is plain
// data normalization, not AI.
func StorePhone(phone string) string {
	raw := strings.TrimSpace(phone)
	if raw == "" {
		return ""
	}
	for _, r := range raw {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') {
			return raw
		}
	}
	cleaned := strings.ReplaceAll(raw, "(0)", "")
	digits := onlyDigits(cleaned)
	switch {
	case strings.HasPrefix(cleaned, "+"):
		if len(digits) < 7 || len(digits) > 15 {
			return raw
		}
	case strings.HasPrefix(digits, "00") && len(digits) > 9:
	case strings.HasPrefix(digits, "0") && len(digits) == 10:
	case strings.HasPrefix(digits, "27") && len(digits) == 11:
	default:
		return raw
	}
	norm := NormalizePhone(raw)
	if !strings.HasPrefix(norm, "+") {
		return raw
	}
	if strings.HasPrefix(norm, "+27") && len(norm) == 12 {
		return FormatPhoneDisplay(norm)
	}
	return norm
}
