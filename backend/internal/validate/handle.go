package validate

import (
	"fmt"
	"os"
	"regexp"
	"strings"
	"unicode/utf8"
)

var slugCleanRE = regexp.MustCompile("[^a-z0-9]+")

// Small sensible reserved list for /doc/<handle> routes.
var reservedBusinessHandles = map[string]struct{}{
	"api": {}, "app": {}, "admin": {}, "auth": {}, "billing": {},
	"doc": {}, "docs": {}, "edit": {}, "features": {}, "help": {},
	"internal": {}, "library": {}, "llms": {}, "login": {}, "new": {},
	"openapi": {}, "pricing": {}, "public": {}, "robots": {}, "search": {},
	"settings": {}, "signing": {}, "signup": {}, "sitemap": {}, "static": {},
	"status": {}, "support": {}, "toolkit": {}, "whitepaper": {}, "www": {},
}

const ShortHandleMessage = "Short handles (under 6 characters) are premium and coming soon."

// HandleLimit is the longest handle allowed for a business or template name.
func HandleLimit(name string) int {
	n := utf8.RuneCountInString(strings.TrimSpace(name))
	if n > 100 {
		return 100
	}
	return n
}

// ShortHandleGranted reads server-side grants. Each comma-separated entry is
// business:<business id>:<handle> or template:<business id>/<template id>:<handle>.
// There are no grants by default.
func ShortHandleGranted(owner, handle string) bool {
	if owner == "" {
		return false
	}
	h := strings.ToLower(strings.TrimSpace(handle))
	for _, entry := range strings.Split(os.Getenv("SIGNING_SHORT_HANDLE_GRANTS"), ",") {
		if strings.TrimSpace(entry) == owner+":"+h {
			return true
		}
	}
	return false
}

func checkHandle(raw, kind, name, owner string) (string, error) {
	h := strings.ToLower(strings.TrimSpace(raw))
	if h == "" {
		return "", fmt.Errorf("%s is required", kind)
	}
	for i := 0; i < len(h); i++ {
		c := h[i]
		if !(c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '-') {
			return "", fmt.Errorf("Use only letters a-z, numbers 0-9 and dashes (-).")
		}
	}
	if h[0] >= '0' && h[0] <= '9' {
		return "", fmt.Errorf("A handle can't start with a number. Start with a letter.")
	}
	if h[0] == '-' {
		return "", fmt.Errorf("A handle can't start with a dash.")
	}
	if h[len(h)-1] == '-' {
		return "", fmt.Errorf("A handle can't end with a dash.")
	}
	if strings.Contains(h, "--") {
		return "", fmt.Errorf("A handle can't contain two dashes in a row.")
	}
	return h, checkHandleLength(h, kind, name, owner)
}

func checkHandleLength(h, kind, name, owner string) error {
	if len(h) < 6 && !ShortHandleGranted(owner, h) {
		return fmt.Errorf("%s", ShortHandleMessage)
	}
	if len(h) > 100 {
		return fmt.Errorf("A handle can be at most 100 characters long.")
	}
	if name != "" {
		if limit := HandleLimit(name); len(h) > limit {
			what := "business"
			if strings.HasPrefix(kind, "template") {
				what = "template"
			}
			if limit < 6 && !ShortHandleGranted(owner, h) {
				return fmt.Errorf("The %s name has only %d characters, and a handle needs at least 6. Use a longer %s name to add a handle.", what, limit, what)
			}
			return fmt.Errorf("A handle can't be longer than the %s name (%d characters).", what, limit)
		}
	}
	return nil
}

// BusinessHandle validates and normalises a business permalink handle.
func BusinessHandle(raw string) (string, error) {
	h, err := checkHandle(raw, "handle", "", "")
	if err != nil {
		return "", err
	}
	if BusinessHandleReserved(h) {
		return "", fmt.Errorf("that handle is reserved")
	}
	return h, nil
}

func BusinessHandleReserved(h string) bool {
	_, ok := reservedBusinessHandles[h]
	return ok
}

// BusinessHandleFor also checks the business name and any server-side grant.
func BusinessHandleFor(raw, name, businessID string) (string, error) {
	owner := ""
	if businessID != "" {
		owner = "business:" + businessID
	}
	h, err := checkHandle(raw, "handle", strings.TrimSpace(name), owner)
	if err != nil {
		return "", err
	}
	if BusinessHandleReserved(h) {
		return "", fmt.Errorf("that handle is reserved")
	}
	return h, nil
}

// TemplateHandle validates and normalises a template permalink handle.
func TemplateHandle(raw string) (string, error) {
	return checkHandle(raw, "template handle", "", "")
}

func TemplateHandleFor(raw, name, businessID, templateID string) (string, error) {
	owner := ""
	if businessID != "" && templateID != "" {
		owner = "template:" + businessID + "/" + templateID
	}
	return checkHandle(raw, "template handle", strings.TrimSpace(name), owner)
}

// FixHandle builds a compliant handle from an old one.
func FixHandle(old, name string) string {
	s := slugCleanRE.ReplaceAllString(strings.ToLower(strings.TrimSpace(old)), "-")
	s = strings.TrimLeft(s, "0123456789-")
	if s == "" {
		s = slugCleanRE.ReplaceAllString(strings.ToLower(strings.TrimSpace(name)), "-")
		s = strings.TrimLeft(s, "0123456789-")
	}
	s = strings.Trim(s, "-")
	limit := HandleLimit(name)
	if len(s) > limit {
		s = strings.Trim(s[:limit], "-")
	}
	if len(s) < 6 {
		extra := slugCleanRE.ReplaceAllString(strings.ToLower(strings.TrimSpace(name)), "-")
		extra = strings.Trim(extra, "-")
		if s == "" {
			s = extra
		} else if extra != "" {
			s += "-" + extra
		}
		if len(s) > limit {
			s = strings.Trim(s[:limit], "-")
		}
	}
	return s
}

// Slugify turns a display name into a clean handle suggestion.
func Slugify(raw string) string {
	s := slugCleanRE.ReplaceAllString(strings.ToLower(strings.TrimSpace(raw)), "-")
	s = strings.Trim(strings.TrimLeft(s, "0123456789-"), "-")
	if limit := HandleLimit(raw); limit > 0 && len(s) > limit {
		s = strings.TrimRight(s[:limit], "-")
	}
	if len(s) < 6 {
		return "template"
	}
	return s
}
