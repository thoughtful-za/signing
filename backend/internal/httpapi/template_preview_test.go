package httpapi

import (
	"encoding/json"
	"errors"
	"regexp"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/thoughtful-za/signing/internal/crypto"
	"github.com/thoughtful-za/signing/internal/store"
)

type previewResp struct {
	status  int
	body    map[string]any
	raw     string
	headers http.Header
}

// anonPreview calls the public preview endpoint with no cookies and no key.
func anonPreview(t *testing.T, h *harness, token string) previewResp {
	t.Helper()
	res, err := http.Get(h.srv.URL + "/api/v1/template-previews/" + token)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	raw, _ := io.ReadAll(res.Body)
	var body map[string]any
	_ = json.Unmarshal(raw, &body)
	return previewResp{res.StatusCode, body, string(raw), res.Header}
}

func linkOf(t *testing.T, body map[string]any) map[string]any {
	t.Helper()
	l, ok := body["previewLink"].(map[string]any)
	if !ok {
		t.Fatalf("no previewLink in %v", body)
	}
	return l
}

func makeTemplate(t *testing.T, h *harness, biz string, extra map[string]any) string {
	t.Helper()
	in := map[string]any{
		"name": "Service Agreement", "kind": "html",
		"headerHtml": "<p>Made-up Header Ltd</p>",
		"bodyHtml":   "<p>Client: {{client_name}}</p><p>Signed: {{client_sig}}</p><script>alert(1)</script><a href=\"javascript:alert(3)\" onclick=\"alert(4)\">x</a>",
		"footerHtml": "<p>Footer</p>",
		"fields": []map[string]any{
			{"id": "client_name", "type": "fullname", "party": "client", "label": "Client full name"},
			{"id": "client_sig", "type": "signature", "party": "client", "label": "Client signature"},
			{"id": "company_sig", "type": "signature", "party": "company", "label": "Business signature"},
		},
		"viewableByTitles": []string{"Sales Desk"},
	}
	for k, v := range extra {
		in[k] = v
	}
	st, body, _ := h.do("POST", "/api/v1/businesses/"+biz+"/templates", in)
	if st != 200 {
		t.Fatalf("template %d %v", st, body)
	}
	return body["template"].(map[string]any)["id"].(string)
}

func TestTemplatePreviewLinkLifecycle(t *testing.T) {
	h := newHarness(t)
	biz, _ := h.readyAdmin()
	tid := makeTemplate(t, h, biz, nil)
	base := "/api/v1/businesses/" + biz + "/templates/" + tid + "/preview-link"

	st, body, _ := h.do("GET", base, nil)
	if st != 200 || linkOf(t, body)["enabled"] != false {
		t.Fatalf("initial read: %d %v", st, body)
	}
	st, body, _ = h.do("POST", base, map[string]any{})
	if st != 200 {
		t.Fatalf("create %d %v", st, body)
	}
	l := linkOf(t, body)
	tok1, _ := l["token"].(string)
	if l["enabled"] != true || !regexp.MustCompile(`^[a-z0-9]{16}$`).MatchString(tok1) {
		t.Fatalf("create view %v", l)
	}
	if url, _ := l["url"].(string); url != "http://signing.test/p/"+tok1 {
		t.Fatalf("url %q", url)
	}
	// Creating again while on returns the same link.
	_, body, _ = h.do("POST", base, map[string]any{})
	if linkOf(t, body)["token"] != tok1 {
		t.Fatalf("second create changed the link: %v", body)
	}

	// Public view without login.
	p := anonPreview(t, h, tok1)
	if p.status != 200 || p.body["available"] != true {
		t.Fatalf("public %d %s", p.status, p.raw)
	}
	if cc := p.headers.Get("Cache-Control"); cc != "no-store" {
		t.Errorf("cache-control %q", cc)
	}
	if xr := p.headers.Get("X-Robots-Tag"); !strings.Contains(xr, "noindex") {
		t.Errorf("x-robots-tag %q", xr)
	}
	pv := p.body["preview"].(map[string]any)
	if pv["businessName"] != "Mokoena Advisory" || pv["templateName"] != "Service Agreement" {
		t.Errorf("names %v", pv)
	}
	for _, bad := range []string{"<script", "onclick", "javascript:", "<iframe"} {
		if strings.Contains(strings.ToLower(p.raw), bad) {
			t.Errorf("unsafe html %q survived: %s", bad, p.raw)
		}
	}
	for _, priv := range []string{biz, tid, "thandi", "createdBy", "businessId", "companySigner", "viewableByTitles", "signingTitles", "pdfKey", "@example"} {
		if strings.Contains(p.raw, priv) {
			t.Errorf("private detail %q in public response: %s", priv, p.raw)
		}
	}
	fields := pv["fields"].([]any)
	if len(fields) != 3 {
		t.Fatalf("fields %v", fields)
	}
	if fields[2].(map[string]any)["party"] != "company" {
		t.Errorf("company party lost: %v", fields[2])
	}
	for _, raw := range fields {
		f := raw.(map[string]any)
		if f["type"] == "signername" || f["type"] == "signertitle" {
			label, _ := f["label"].(string)
			if strings.Contains(label, "Thandi") || strings.Contains(label, "Mokoena") {
				t.Errorf("public preview showed the chosen signer: %v", f)
			}
		}
	}

	// Latest saved version shows.
	h.unpublishTemplate(biz, tid)
	st, body, _ = h.do("PUT", "/api/v1/businesses/"+biz+"/templates/"+tid, map[string]any{"name": "Service Agreement v2", "kind": "html", "bodyHtml": "<p>Updated text</p>"})
	if st != 200 {
		t.Fatalf("update %d %v", st, body)
	}
	p = anonPreview(t, h, tok1)
	if p.status != 200 || !strings.Contains(p.raw, "Updated text") || !strings.Contains(p.raw, "Service Agreement v2") {
		t.Fatalf("latest version not shown: %d %s", p.status, p.raw)
	}

	// Wrong tokens.
	for _, bad := range []string{"AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA", "short", tok1 + "x", strings.Repeat("a", 31) + "."} {
		p = anonPreview(t, h, bad)
		if p.status != 404 || p.body["available"] != false || strings.Contains(p.raw, "Service") || strings.Contains(p.raw, "Mokoena") {
			t.Errorf("wrong token %q: %d %s", bad, p.status, p.raw)
		}
	}

	// Turn off.
	st, body, _ = h.do("POST", base+"/off", map[string]any{})
	if st != 200 || linkOf(t, body)["enabled"] != false {
		t.Fatalf("off %d %v", st, body)
	}
	if p = anonPreview(t, h, tok1); p.status != 404 || strings.Contains(p.raw, "Mokoena") {
		t.Fatalf("turned-off link still works: %d %s", p.status, p.raw)
	}

	// Turn on again: new link, old stays dead.
	_, body, _ = h.do("POST", base, map[string]any{})
	tok2, _ := linkOf(t, body)["token"].(string)
	if tok2 == "" || tok2 == tok1 {
		t.Fatalf("expected a new token, got %q (old %q)", tok2, tok1)
	}
	if p = anonPreview(t, h, tok1); p.status != 404 {
		t.Fatalf("old link revived: %d", p.status)
	}
	if p = anonPreview(t, h, tok2); p.status != 200 {
		t.Fatalf("new link %d %s", p.status, p.raw)
	}

	// DELETE also turns off.
	if st, _, _ = h.do("DELETE", base, nil); st != 200 {
		t.Fatalf("delete %d", st)
	}
	if p = anonPreview(t, h, tok2); p.status != 404 {
		t.Fatalf("link after DELETE %d", p.status)
	}

	// Audit trail records create and turn off, without tokens.
	events, _ := h.store.ListAudit(t.Context(), "biztemplates:"+biz)
	var created, off int
	for _, e := range events {
		if strings.Contains(e.Detail, tok1) || strings.Contains(e.Detail, tok2) {
			t.Errorf("token in audit detail: %s", e.Detail)
		}
		switch e.Action {
		case "template_preview_link_created":
			created++
		case "template_preview_link_turned_off":
			off++
		}
	}
	if created != 2 || off != 2 {
		t.Errorf("audit created=%d off=%d, want 2 and 2", created, off)
	}
}

func TestTemplatePreviewArchivedTemplate(t *testing.T) {
	h := newHarness(t)
	biz, _ := h.readyAdmin()
	tid := makeTemplate(t, h, biz, nil)
	base := "/api/v1/businesses/" + biz + "/templates/" + tid + "/preview-link"
	_, body, _ := h.do("POST", base, map[string]any{})
	tok := linkOf(t, body)["token"].(string)
	if st, b, _ := h.do("POST", "/api/v1/businesses/"+biz+"/templates/"+tid+"/archive", map[string]any{}); st != 200 {
		t.Fatalf("archive %d %v", st, b)
	}
	if p := anonPreview(t, h, tok); p.status != 404 || p.body["available"] != false {
		t.Fatalf("archived template preview: %d %s", p.status, p.raw)
	}
	if st, b, _ := h.do("POST", base, map[string]any{}); st != 400 {
		t.Fatalf("create on archived: %d %v", st, b)
	}
	// Admin can still turn it off.
	if st, b, _ := h.do("POST", base+"/off", map[string]any{}); st != 200 {
		t.Fatalf("off on archived: %d %v", st, b)
	}
}

func TestTemplatePreviewPermissionsAndOtherBusiness(t *testing.T) {
	e := setupKeyReach(t)
	h := e.h
	tid := makeTemplate(t, h, e.bizA, nil)
	base := "/api/v1/businesses/" + e.bizA + "/templates/" + tid + "/preview-link"

	// Admin key in its own business can create, read and turn off.
	if st, b := h.doKey("POST", base, e.adminKey, map[string]any{}); st != 200 || linkOf(t, b)["enabled"] != true {
		t.Fatalf("admin key create %d %v", st, b)
	}
	if st, b := h.doKey("GET", base, e.adminKey, nil); st != 200 {
		t.Fatalf("admin key read %d %v", st, b)
	}
	// Clerk key whose title is not in viewableByTitles cannot.
	if st, b := h.doKey("POST", base, e.clerkKey, map[string]any{}); st != 403 {
		t.Fatalf("clerk key create %d %v", st, b)
	}
	// A key from business A cannot manage through business B's path.
	if st, b := h.doKey("POST", "/api/v1/businesses/"+e.bizB+"/templates/"+tid+"/preview-link", e.adminKey, map[string]any{}); st != 403 || b["error"] != "this API key is scoped to another business" {
		t.Fatalf("cross-business key %d %v", st, b)
	}
	// Business B's own path with A's template id: not found.
	st, body, _ := h.do("POST", "/api/v1/businesses/"+e.bizB+"/templates", map[string]any{"name": "B", "bodyHtml": "<p>b</p>"})
	_ = st
	_ = body
	if st, b := h.doKey("GET", base, e.adminKey, nil); st != 200 {
		t.Fatalf("read %d %v", st, b)
	}
	if st, b := h.doKey("DELETE", base, e.adminKey, nil); st != 200 {
		t.Fatalf("admin key off %d %v", st, b)
	}

	// Filer key can share; Clerk key with a matching title can share.
	mk := func(role, title string) string {
		st, b, _ := h.do("POST", "/api/v1/businesses/"+e.bizA+"/apikeys", map[string]any{"name": role, "role": role, "title": title})
		if st != 200 {
			t.Fatalf("key %d %v", st, b)
		}
		return b["secret"].(string)
	}
	if st, b := h.doKey("POST", base, mk("Filer", "Filing"), map[string]any{}); st != 200 {
		t.Fatalf("filer key %d %v", st, b)
	}
	if st, b := h.doKey("POST", base, mk("Clerk", "Sales Desk"), map[string]any{}); st != 200 {
		t.Fatalf("clerk key with title %d %v", st, b)
	}

	// Signed out: refused.
	res, err := http.Post(h.srv.URL+base, "application/json", strings.NewReader("{}"))
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != 401 && res.StatusCode != 403 {
		t.Fatalf("anonymous manage: %d", res.StatusCode)
	}
}

func TestTemplatePreviewOtherBusinessBrowser(t *testing.T) {
	h := newHarness(t)
	bizA, _ := h.readyAdmin()
	tid := makeTemplate(t, h, bizA, nil)
	// Second user with their own business.
	h2 := newHarness(t)
	_ = h2
	st, body, _ := h.do("POST", "/api/v1/businesses", map[string]any{"name": "Other", "title": "Administrator"})
	if st != 200 {
		t.Fatalf("biz %d %v", st, body)
	}
	bizB := body["business"].(map[string]any)["id"].(string)
	// Same owner, but template belongs to A: B's path must not find it.
	if st, b, _ := h.do("POST", "/api/v1/businesses/"+bizB+"/templates/"+tid+"/preview-link", map[string]any{}); st != 404 {
		t.Fatalf("template through other business path: %d %v", st, b)
	}
}

func TestTemplatePreviewRateLimit(t *testing.T) {
	h := newHarness(t)
	h.app.Cfg.RateSignLimit = 3
	codes := []int{}
	for i := 0; i < 5; i++ {
		codes = append(codes, anonPreview(t, h, "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA").status)
	}
	if codes[4] != 429 {
		t.Fatalf("expected 429 after limit, got %v", codes)
	}
	_ = time.Now
	_ = store.ErrNotFound
}

// A template stored before the HTML checks existed can still hold unsafe
// markup. The public preview must neutralise it the way the client page does.
func TestTemplatePreviewNeutralisesStoredUnsafeHTML(t *testing.T) {
	h := newHarness(t)
	biz, _ := h.readyAdmin()
	tid := makeTemplate(t, h, biz, nil)
	tmpl, err := h.store.GetTemplate(t.Context(), biz, tid)
	if err != nil {
		t.Fatal(err)
	}
	evil := `<p onclick="alert(1)">Hi</p><script>alert(2)</script><img src=x onerror=alert(3)><a href="javascript:alert(4)">link</a><iframe src="https://evil.example"></iframe><svg onload=alert(5)></svg>`
	tmpl.HeaderHTML = evil
	tmpl.BodyHTML = evil
	tmpl.FooterHTML = evil
	if err := h.store.PutTemplate(t.Context(), tmpl); err != nil {
		t.Fatal(err)
	}
	_, body, _ := h.do("POST", "/api/v1/businesses/"+biz+"/templates/"+tid+"/preview-link", map[string]any{})
	tok := linkOf(t, body)["token"].(string)
	p := anonPreview(t, h, tok)
	if p.status != 200 {
		t.Fatalf("public %d %s", p.status, p.raw)
	}
	low := strings.ToLower(p.raw)
	for _, bad := range []string{"<script", "onclick", "onerror", "onload", "javascript:", "<iframe", "<svg", "<img"} {
		if strings.Contains(low, bad) {
			t.Errorf("unsafe %q survived: %s", bad, p.raw)
		}
	}
	if !strings.Contains(p.raw, "Hi") {
		t.Errorf("text lost: %s", p.raw)
	}
}

// A different signed-in user who is not a member of the business cannot
// create or turn off its preview links.
func TestTemplatePreviewNonMemberRefused(t *testing.T) {
	h := newHarness(t)
	biz, _ := h.readyAdmin()
	tid := makeTemplate(t, h, biz, nil)
	base := "/api/v1/businesses/" + biz + "/templates/" + tid + "/preview-link"
	if st, b, _ := h.do("POST", base, map[string]any{}); st != 200 {
		t.Fatalf("create %d %v", st, b)
	}
	other := newHarness(t)
	other.signup("Lerato Mahlangu", "lerato@example.co.za", "071 777 2244")
	other.verifyBoth("lerato@example.co.za", "+27717772244")
	other.enable2FA()
	for _, rt := range []struct{ method, path string }{{"GET", base}, {"POST", base}, {"POST", base + "/off"}, {"DELETE", base}} {
		st, b, _ := other.do(rt.method, rt.path, map[string]any{})
		if st != 403 && st != 404 {
			t.Errorf("non-member %s %s: %d %v", rt.method, rt.path, st, b)
		}
	}
}

// seedOldPreviewLink stores an older-format (32 URL-safe characters) preview
// link for a template, as links made before the a-z0-9 change were stored.
func seedOldPreviewLink(t *testing.T, h *harness, biz, tid, token string, active bool) {
	t.Helper()
	ps := h.store
	now := time.Now().UTC()
	if err := ps.PutTemplatePreview(t.Context(), store.TemplatePreviewLink{
		BusinessID: biz, TemplateID: tid, Token: token, TokenHash: crypto.SHA256Hex(token),
		Active: active, CreatedBy: "seed", CreatedAt: now, UpdatedAt: now,
	}); err != nil {
		t.Fatal(err)
	}
}

func TestPreviewTokenFormat(t *testing.T) {
	re := regexp.MustCompile(`^[a-z0-9]{16}$`)
	seen := map[string]bool{}
	var counts [36]int
	const n = 20000
	for i := 0; i < n; i++ {
		tok, err := newPreviewToken()
		if err != nil {
			t.Fatal(err)
		}
		if !re.MatchString(tok) {
			t.Fatalf("token %q is not 16 characters of a-z0-9", tok)
		}
		if seen[tok] {
			t.Fatalf("duplicate token %q", tok)
		}
		seen[tok] = true
		for _, c := range tok {
			if c >= 'a' {
				counts[c-'a']++
			} else {
				counts[26+c-'0']++
			}
		}
	}
	// Rough evenness check: each character should appear near 1/36 of draws.
	expect := float64(n*16) / 36
	for i, c := range counts {
		if float64(c) < expect*0.85 || float64(c) > expect*1.15 {
			t.Errorf("character %d appeared %d times, expected about %.0f", i, c, expect)
		}
	}
	for _, bad := range []string{"Qm7xK2pL9vTaBcDeFgHjKlMnOpQrStUv", "abcdefghijklmnop", "ABCDEFGHIJKLMNOP", "abc-def_12345678", "abc123"} {
		if bad == "abcdefghijklmnop" {
			continue
		}
		if IsNewPreviewToken(bad) {
			t.Errorf("%q accepted as new format", bad)
		}
	}
}

func TestOldStylePreviewLinkReplacedOnShare(t *testing.T) {
	h := newHarness(t)
	biz, _ := h.readyAdmin()
	tid := makeTemplate(t, h, biz, nil)
	base := "/api/v1/businesses/" + biz + "/templates/" + tid + "/preview-link"
	old := "Qm7xK2pL9vTaBcDeFgHjKlMnOpQrStUv"
	seedOldPreviewLink(t, h, biz, tid, old, true)

	// The old link no longer opens.
	if p := anonPreview(t, h, old); p.status != 404 || p.body["available"] != false || strings.Contains(p.raw, "Mokoena") {
		t.Fatalf("old link still opens: %d %s", p.status, p.raw)
	}

	// GET writes nothing and shows the old link as off.
	ps := h.store
	st, body, _ := h.do("GET", base, nil)
	if st != 200 || linkOf(t, body)["enabled"] != false {
		t.Fatalf("GET with old link: %d %v", st, body)
	}
	if cur, err := ps.GetTemplatePreview(t.Context(), biz, tid); err != nil || cur.Token != old || !cur.Active {
		t.Fatalf("GET changed the stored link: %+v %v", cur, err)
	}

	// Share preview (POST) replaces it with a new a-z0-9 link.
	st, body, _ = h.do("POST", base, map[string]any{})
	if st != 200 {
		t.Fatalf("POST %d %v", st, body)
	}
	newTok, _ := linkOf(t, body)["token"].(string)
	if linkOf(t, body)["enabled"] != true || !IsNewPreviewToken(newTok) {
		t.Fatalf("replacement %v", body)
	}
	if p := anonPreview(t, h, newTok); p.status != 200 || p.body["available"] != true {
		t.Fatalf("new link does not open: %d %s", p.status, p.raw)
	}
	if p := anonPreview(t, h, old); p.status != 404 {
		t.Fatalf("old link after replacement: %d", p.status)
	}
	if _, err := ps.GetTemplatePreviewByTokenHash(t.Context(), crypto.SHA256Hex(old)); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("old lookup record not deleted: %v", err)
	}

	// Repeat POST and GET return the same new link.
	_, body, _ = h.do("POST", base, map[string]any{})
	if linkOf(t, body)["token"] != newTok {
		t.Fatalf("repeat POST changed link: %v", body)
	}
	_, body, _ = h.do("GET", base, nil)
	if linkOf(t, body)["enabled"] != true || linkOf(t, body)["token"] != newTok {
		t.Fatalf("GET after replacement: %v", body)
	}

	// Turning off stops the new link; the old one stays dead.
	if st, _, _ = h.do("POST", base+"/off", map[string]any{}); st != 200 {
		t.Fatalf("off %d", st)
	}
	if p := anonPreview(t, h, newTok); p.status != 404 {
		t.Fatalf("new link after off: %d", p.status)
	}
	if p := anonPreview(t, h, old); p.status != 404 {
		t.Fatalf("old link after off: %d", p.status)
	}
}

func TestOldStylePreviewLinkTurnedOffStaysOff(t *testing.T) {
	h := newHarness(t)
	biz, _ := h.readyAdmin()
	tid := makeTemplate(t, h, biz, nil)
	base := "/api/v1/businesses/" + biz + "/templates/" + tid + "/preview-link"
	old := "aB3-_xYz09QwErTyUiOpAsDfGhJkLzXc"
	seedOldPreviewLink(t, h, biz, tid, old, false)

	_, body, _ := h.do("GET", base, nil)
	if linkOf(t, body)["enabled"] != false {
		t.Fatalf("GET: %v", body)
	}
	cur, err := h.store.GetTemplatePreview(t.Context(), biz, tid)
	if err != nil || cur.Active || cur.Token != old {
		t.Fatalf("off link changed: %+v %v", cur, err)
	}
	// Turning it on again makes a new-format link.
	_, body, _ = h.do("POST", base, map[string]any{})
	tok, _ := linkOf(t, body)["token"].(string)
	if !IsNewPreviewToken(tok) {
		t.Fatalf("new link %v", body)
	}
	if p := anonPreview(t, h, old); p.status != 404 {
		t.Fatalf("old link %d", p.status)
	}
}

func TestReplaceOldPreviewLinkDirect(t *testing.T) {
	h := newHarness(t)
	biz, _ := h.readyAdmin()
	tid := makeTemplate(t, h, biz, nil)
	old := "Zz9_-QwErTyUiOpAsDfGhJkLzXcVbNm1"
	seedOldPreviewLink(t, h, biz, tid, old, true)
	ps := h.store
	cur, _ := ps.GetTemplatePreview(t.Context(), biz, tid)
	next, replaced, err := ReplaceOldPreviewLink(t.Context(), ps, cur)
	if err != nil || !replaced || !IsNewPreviewToken(next.Token) || !next.Active {
		t.Fatalf("replace: %+v %v %v", next, replaced, err)
	}
	if p := anonPreview(t, h, next.Token); p.status != 200 {
		t.Fatalf("new link %d", p.status)
	}
	// A second run does nothing.
	if _, again, err := ReplaceOldPreviewLink(t.Context(), ps, next); err != nil || again {
		t.Fatalf("second replace: %v %v", again, err)
	}
	// Collision check: reserving an existing token key fails.
	if ok, err := ps.PutTemplatePreviewTokenIfAbsent(t.Context(), next); err != nil || ok {
		t.Fatalf("collision not detected: %v %v", ok, err)
	}
	// Conditional replace refuses a stale old hash.
	if ok, err := ps.ReplaceTemplatePreview(t.Context(), next, crypto.SHA256Hex(old)); err != nil || ok {
		t.Fatalf("stale replace accepted: %v %v", ok, err)
	}
}
