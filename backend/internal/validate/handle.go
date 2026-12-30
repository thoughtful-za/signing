package validate

import (
	"fmt"
	"regexp"
	"strings"
)

var (
	bizHandleRE = regexp.MustCompile("^[a-z0-9](?:[a-z0-9-]{1,28}[a-z0-9])$")
	tplHandleRE = regexp.MustCompile("^[a-z0-9](?:[a-z0-9-]{0,78}[a-z0-9])$")
	slugCleanRE = regexp.MustCompile("[^a-z0-9]+")

	// Small sensible reserved list for /doc/<handle> routes.
	reservedBusinessHandles = map[string]struct{}{
		"api": {}, "app": {}, "admin": {}, "auth": {}, "billing": {},
		"doc": {}, "docs": {}, "edit": {}, "features": {}, "help": {},
		"internal": {}, "library": {}, "llms": {}, "login": {}, "new": {},
		"openapi": {}, "pricing": {}, "public": {}, "robots": {}, "search": {},
		"settings": {}, "signing": {}, "signup": {}, "sitemap": {}, "static": {},
		"status": {}, "support": {}, "toolkit": {}, "whitepaper": {}, "www": {},
	}
)

// BusinessHandle validates and normalises a business permalink handle.
func BusinessHandle(raw string) (string, error) {
	h := strings.ToLower(strings.TrimSpace(raw))
	if h == "" {
		return "", fmt.Errorf("handle is required")
	}
	if len(h) < 3 || len(h) > 30 {
		return "", fmt.Errorf("handle must be 3 to 30 characters")
	}
	if strings.Contains(h, "--") || !bizHandleRE.MatchString(h) {
		return "", fmt.Errorf("handle may only use lowercase letters, numbers and single hyphens")
	}
	if _, reserved := reservedBusinessHandles[h]; reserved {
		return "", fmt.Errorf("that handle is reserved")
	}
	return h, nil
}

// TemplateHandle validates and normalises a template permalink handle.
func TemplateHandle(raw string) (string, error) {
	h := strings.ToLower(strings.TrimSpace(raw))
	if h == "" {
		return "", fmt.Errorf("template handle is required")
	}
	if len(h) < 2 || len(h) > 80 {
		return "", fmt.Errorf("template handle must be 2 to 80 characters")
	}
	if strings.Contains(h, "--") || !tplHandleRE.MatchString(h) {
		return "", fmt.Errorf("template handle may only use lowercase letters, numbers and single hyphens")
	}
	return h, nil
}

// Slugify turns a display name into a clean handle suggestion.
func Slugify(raw string) string {
	s := strings.ToLower(strings.TrimSpace(raw))
	s = slugCleanRE.ReplaceAllString(s, "-")
	s = strings.Trim(s, "-")
	if len(s) > 80 {
		s = strings.TrimRight(s[:80], "-")
	}
	if len(s) < 2 {
		return "template"
	}
	return s
}
