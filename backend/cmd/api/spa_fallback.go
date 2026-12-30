package main

import (
	"context"
	"io"
	"log"
	"net/http"
	"strings"
	"sync"
	"time"
)

// SPA fallback for signing.co.za client-side routes.
//
// The account's CloudFront Functions quota is full (100/100), so no viewer-request
// rewrite can be attached, and distribution-wide CustomErrorResponses would turn
// /api/* 403/404 JSON (e.g. CSRF 403) into HTML. Instead, CloudFront routes only the
// SPA path patterns (/login, /signup, /verify, /app, /app/*, /auth/*, /invite/*, /s/*, /p/*)
// to the signing-api origin, and this wrapper answers GET/HEAD requests for those
// routes with the CURRENT index.html fetched from the site root (served by S3),
// so the shell always matches the latest web deploy. Every other request is passed
// unchanged to the existing API handler.

const (
	spaIndexURL = "https://signing.co.za/index.html"
	spaCacheTTL = 10 * time.Second
)

var (
	spaClient = &http.Client{Timeout: 8 * time.Second}
	spaMu     sync.Mutex
	spaBody   []byte
	spaAt     time.Time
)

func isSPAShellPath(p string) bool {
	p = strings.TrimSuffix(p, "/")
	switch p {
	case "/login", "/signup", "/verify", "/app", "/lib":
		return true
	}
	for _, prefix := range []string{"/app/", "/auth/", "/invite/", "/s/", "/p/", "/lib/", "/doc/"} {
		if strings.HasPrefix(p, prefix) && len(p) > len(prefix) {
			return true
		}
	}
	return false
}

func fetchSPAIndex() ([]byte, error) {
	spaMu.Lock()
	defer spaMu.Unlock()
	if spaBody != nil && time.Since(spaAt) < spaCacheTTL {
		return spaBody, nil
	}
	req, err := http.NewRequest(http.MethodGet, spaIndexURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Cache-Control", "no-cache")
	resp, err := spaClient.Do(req)
	if err != nil {
		if spaBody != nil {
			return spaBody, nil
		}
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		if spaBody != nil {
			return spaBody, nil
		}
		return nil, &spaStatusError{resp.StatusCode}
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	if err != nil {
		if spaBody != nil {
			return spaBody, nil
		}
		return nil, err
	}
	spaBody, spaAt = body, time.Now()
	return body, nil
}

type spaStatusError struct{ code int }

func (e *spaStatusError) Error() string { return http.StatusText(e.code) }

func withSPAFallback(next http.Handler, resolvers ...func(context.Context, string) string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if len(resolvers) > 0 && (r.Method == http.MethodGet || r.Method == http.MethodHead) && (strings.HasPrefix(r.URL.Path, "/doc/") || strings.HasPrefix(r.URL.Path, "/lib/")) {
			if target := resolvers[0](r.Context(), r.URL.Path); target != "" && target != r.URL.Path {
				if r.URL.RawQuery != "" {
					target += "?" + r.URL.RawQuery
				}
				w.Header().Set("Cache-Control", "no-cache")
				http.Redirect(w, r, target, http.StatusMovedPermanently)
				return
			}
		}
		if (r.Method == http.MethodGet || r.Method == http.MethodHead) && (r.URL.Path == "/library" || r.URL.Path == "/library/" || strings.HasPrefix(r.URL.Path, "/library/")) {
			target := "/lib" + strings.TrimPrefix(r.URL.Path, "/library")
			if r.URL.RawQuery != "" {
				target += "?" + r.URL.RawQuery
			}
			http.Redirect(w, r, target, http.StatusMovedPermanently)
			return
		}
		if (r.Method == http.MethodGet || r.Method == http.MethodHead) && isSPAShellPath(r.URL.Path) {
			body, err := fetchSPAIndex()
			if err != nil {
				log.Printf("spa fallback: fetch index.html: %v", err)
				http.Error(w, "temporarily unavailable", http.StatusBadGateway)
				return
			}
			h := w.Header()
			h.Set("Content-Type", "text/html; charset=utf-8")
			h.Set("Cache-Control", "no-cache")
			h.Set("X-Content-Type-Options", "nosniff")
			h.Set("Referrer-Policy", "strict-origin-when-cross-origin")
			h.Set("X-Frame-Options", "SAMEORIGIN")
			if isPreviewShellPath(r.URL.Path) {
				// Shared template previews are private links: keep them out of search results.
				h.Set("X-Robots-Tag", "noindex, nofollow")
				h.Set("Cache-Control", "no-store")
			}
			w.WriteHeader(http.StatusOK)
			if r.Method == http.MethodGet {
				_, _ = w.Write(body)
			}
			return
		}
		next.ServeHTTP(w, r)
	})
}

func isPreviewShellPath(p string) bool {
	return strings.HasPrefix(p, "/p/") && len(strings.TrimSuffix(p, "/")) > len("/p/")
}
