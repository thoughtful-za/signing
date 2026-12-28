package security

import (
	"regexp"
	"strings"
	"unicode"

	"github.com/thoughtful-za/signing/internal/clients"
	"github.com/thoughtful-za/signing/internal/store"
)

var (
	htmlTagRe   = regexp.MustCompile(`(?s)<[^>]*>`)
	spaceRe     = regexp.MustCompile(`\s+`)
	sixDigitRe  = regexp.MustCompile(`\b\d{4,8}\b`)
	ipv4Re      = regexp.MustCompile(`\b(?:\d{1,3}\.){3}\d{1,3}\b`)
	secretKeyRe = regexp.MustCompile(`(?i)\b(pin|otp|passcode|password|secret|token|code|ip[_\s-]?addr|ip[_\s-]?address|signature|initials)\b`)
)

func stripHTML(s string) string {
	s = htmlTagRe.ReplaceAllString(s, " ")
	s = strings.ReplaceAll(s, "&nbsp;", " ")
	s = strings.ReplaceAll(s, "&amp;", "&")
	s = strings.ReplaceAll(s, "&lt;", "<")
	s = strings.ReplaceAll(s, "&gt;", ">")
	return strings.TrimSpace(spaceRe.ReplaceAllString(s, " "))
}

func neverSendField(f store.Field) bool {
	ft := strings.ToLower(strings.TrimSpace(f.Type))
	if ft == store.FieldSignature || ft == store.FieldInitials {
		return true
	}
	return secretKeyRe.MatchString(f.ID) || secretKeyRe.MatchString(f.Label) || clients.IsExcludedFromGathering(f.Type, f.ID, f.Label)
}

func maskValue(key, label, value string) string {
	if clients.IsSensitiveField(key, label, value) {
		return clients.MaskSensitiveValue(value)
	}
	return scrubText(value)
}

func scrubText(s string) string {
	s = clients.ScrubForAIKeepLen(s)
	s = ipv4Re.ReplaceAllString(s, "[removed]")
	return s
}

func clipRunes(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n])
}

func oneLine(s string) string {
	s = strings.ReplaceAll(s, "\n", " ")
	s = strings.ReplaceAll(s, "\r", " ")
	s = spaceRe.ReplaceAllString(s, " ")
	return strings.TrimSpace(s)
}

func looksLikeSecret(s string) bool {
	digits := 0
	for _, r := range s {
		if unicode.IsDigit(r) {
			digits++
		}
	}
	return digits >= 4 && sixDigitRe.MatchString(strings.TrimSpace(s)) && len(strings.TrimSpace(s)) <= 8
}
