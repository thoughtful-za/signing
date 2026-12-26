package httpapi

import (
	"encoding/json"
	"io"
	"net/http"
	"testing"
)

func TestRootIndexJSON(t *testing.T) {
	h := newHarness(t)
	want := map[string]string{
		"service":             "Signing.co.za REST API",
		"status":              "ok",
		"health":              "https://s.thought.bz/health",
		"docs":                "https://signing.co.za/docs",
		"docs_markdown":       "https://signing.co.za/docs.md",
		"openapi":             "https://signing.co.za/openapi.json",
		"user_guide":          "https://signing.co.za/help",
		"user_guide_markdown": "https://signing.co.za/help.md",
		"llms":                "https://signing.co.za/llms.txt",
	}
	for _, path := range []string{"/", "/api", "/api/"} {
		for _, accept := range []string{"", "application/json", "*/*"} {
			req, _ := http.NewRequest(http.MethodGet, h.srv.URL+path, nil)
			if accept != "" {
				req.Header.Set("Accept", accept)
			}
			resp, err := h.client.Do(req)
			if err != nil {
				t.Fatal(err)
			}
			body, _ := io.ReadAll(resp.Body)
			resp.Body.Close()
			if resp.StatusCode != 200 {
				t.Fatalf("%s accept=%q: status %d body %s", path, accept, resp.StatusCode, body)
			}
			if ct := resp.Header.Get("Content-Type"); ct != "application/json" {
				t.Fatalf("%s accept=%q: content-type %q", path, accept, ct)
			}
			var got map[string]string
			if err := json.Unmarshal(body, &got); err != nil {
				t.Fatalf("%s: bad json %s: %v", path, body, err)
			}
			if len(got) != len(want) {
				t.Fatalf("%s: got %d fields, want %d: %s", path, len(got), len(want), body)
			}
			for k, v := range want {
				if got[k] != v {
					t.Errorf("%s: %s = %q, want %q", path, k, got[k], v)
				}
			}
		}
	}
}

func TestRootIndexBrowserRedirect(t *testing.T) {
	h := newHarness(t)
	noRedirect := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	for _, method := range []string{http.MethodGet, http.MethodHead} {
		for _, path := range []string{"/", "/api", "/api/"} {
			req, _ := http.NewRequest(method, h.srv.URL+path, nil)
			req.Header.Set("Accept", "text/html,application/xhtml+xml,application/xml;q=0.9,*/*;q=0.8")
			resp, err := noRedirect.Do(req)
			if err != nil {
				t.Fatal(err)
			}
			resp.Body.Close()
			if resp.StatusCode != http.StatusFound {
				t.Fatalf("%s %s: status %d, want 302", method, path, resp.StatusCode)
			}
			if loc := resp.Header.Get("Location"); loc != "https://signing.co.za/docs" {
				t.Fatalf("%s %s: location %q", method, path, loc)
			}
		}
	}
}

func TestRootIndexHeadJSON(t *testing.T) {
	h := newHarness(t)
	req, _ := http.NewRequest(http.MethodHead, h.srv.URL+"/", nil)
	resp, err := h.client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != 200 || resp.Header.Get("Content-Type") != "application/json" {
		t.Fatalf("HEAD /: status %d content-type %q", resp.StatusCode, resp.Header.Get("Content-Type"))
	}
}

func TestUnknownRoutesStill404(t *testing.T) {
	h := newHarness(t)
	for _, path := range []string{"/does-not-exist", "/api/does-not-exist", "/v1/does-not-exist", "/health/extra"} {
		resp, err := h.client.Get(h.srv.URL + path)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != 404 {
			t.Errorf("%s: status %d, want 404", path, resp.StatusCode)
		}
	}
	resp, err := h.client.Get(h.srv.URL + "/health")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != 200 {
		t.Errorf("/health: status %d", resp.StatusCode)
	}
}
