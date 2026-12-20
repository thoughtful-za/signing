package validate

import (
	"fmt"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"
)

var (
	emailRE = regexp.MustCompile(`^[A-Za-z0-9._%+\-]+@[A-Za-z0-9.\-]+\.[A-Za-z]{2,}$`)
	junkNames = map[string]struct{}{
		"test": {}, "user": {}, "name": {}, "admin": {}, "asdf": {}, "qwerty": {},
		"aaaa": {}, "abcd": {}, "xxxx": {}, "null": {}, "none": {}, "fake": {},
		"sample": {}, "demo": {}, "placeholder": {}, "unknown": {},
	}
)

// CollapseSpace trims and collapses internal whitespace.
func CollapseSpace(s string) string {
	return strings.Join(strings.Fields(strings.TrimSpace(s)), " ")
}

// FullName checks that a name looks like a real person's name.
func FullName(raw string) (string, error) {
	name := CollapseSpace(raw)
	if name == "" {
		return "", fmt.Errorf("full name is required")
	}
	if utf8.RuneCountInString(name) > 80 {
		return "", fmt.Errorf("full name is too long")
	}
	words := strings.Fields(name)
	if len(words) < 2 {
		return "", fmt.Errorf("full name must include at least two words")
	}
	for _, r := range name {
		if r == ' ' || r == '-' || r == '\'' || r == '.' {
			continue
		}
		if unicode.IsLetter(r) {
			continue
		}
		return "", fmt.Errorf("full name may only contain letters, spaces, hyphens, apostrophes and periods")
	}
	allJunk := true
	for _, w := range words {
		key := strings.ToLower(strings.Trim(w, ".-'"))
		if _, junk := junkNames[key]; !junk {
			allJunk = false
			break
		}
	}
	if allJunk {
		return "", fmt.Errorf("full name must look like a real person's name")
	}
	return name, nil
}

// Title checks a job title and returns the normalised form.
func Title(raw string) (string, error) {
	title := CollapseSpace(raw)
	n := utf8.RuneCountInString(title)
	if n < 2 || n > 60 {
		return "", fmt.Errorf("title must be 2 to 60 characters")
	}
	for _, r := range title {
		if r == ' ' || r == '-' || r == '/' || r == '&' || r == '.' || r == ',' || r == '(' || r == ')' {
			continue
		}
		if unicode.IsLetter(r) {
			continue
		}
		return "", fmt.Errorf("title may only contain letters, spaces and standard title punctuation")
	}
	return title, nil
}

func Email(raw string) (string, error) {
	email := strings.ToLower(strings.TrimSpace(raw))
	if !emailRE.MatchString(email) {
		return "", fmt.Errorf("enter a valid email address")
	}
	return email, nil
}

// PhoneE164 normalises a country code and local number to E.164.
// A leading 0 on the local number is stripped. Spaces and dashes are ignored.
func PhoneE164(countryCode, local string) (string, error) {
	cc := strings.TrimSpace(countryCode)
	if cc == "" {
		cc = "+27"
	}
	if !strings.HasPrefix(cc, "+") {
		cc = "+" + cc
	}
	ccDigits := digitsOnly(cc)
	if ccDigits == "" || len(ccDigits) > 4 {
		return "", fmt.Errorf("enter a valid country code")
	}
	localDigits := digitsOnly(local)
	localDigits = strings.TrimPrefix(localDigits, "0")
	if len(localDigits) < 6 || len(localDigits) > 14 {
		return "", fmt.Errorf("enter a valid phone number")
	}
	e164 := "+" + ccDigits + localDigits
	if len(e164) < 9 || len(e164) > 16 {
		return "", fmt.Errorf("enter a valid phone number")
	}
	return e164, nil
}

func digitsOnly(s string) string {
	var b strings.Builder
	for _, r := range s {
		if r >= '0' && r <= '9' {
			b.WriteRune(r)
		}
	}
	return b.String()
}

func Role(role string) error {
	switch role {
	case "Admin", "Manager", "Filer", "Clerk":
		return nil
	default:
		return fmt.Errorf("role must be Admin, Manager, Filer or Clerk")
	}
}

func Password(pw string) error {
	if pw == "" {
		return nil
	}
	if utf8.RuneCountInString(pw) < 10 {
		return fmt.Errorf("password must be at least 10 characters")
	}
	return nil
}

func OTP(code string) error {
	if len(code) != 6 {
		return fmt.Errorf("enter the 6-digit code")
	}
	for _, r := range code {
		if r < '0' || r > '9' {
			return fmt.Errorf("enter the 6-digit code")
		}
	}
	return nil
}
