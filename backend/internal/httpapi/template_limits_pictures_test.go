package httpapi

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/thoughtful-za/signing/internal/store"
)

func testPNG(t *testing.T, w, h int) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.Set(x, y, color.RGBA{R: uint8(40 + x), G: uint8(80 + y), B: 120, A: 255})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func (h *harness) doRaw(method, path string, body []byte, contentType string) (int, map[string]any, []byte) {
	h.t.Helper()
	req, err := http.NewRequest(method, h.srv.URL+path, bytes.NewReader(body))
	if err != nil {
		h.t.Fatal(err)
	}
	req.Header.Set("Content-Type", contentType)
	req.Header.Set("X-CSRF-Token", h.csrf)
	for _, c := range h.cookie {
		req.AddCookie(c)
	}
	res, err := h.client.Do(req)
	if err != nil {
		h.t.Fatal(err)
	}
	defer res.Body.Close()
	h.capture(res)
	raw, _ := io.ReadAll(res.Body)
	var parsed map[string]any
	_ = json.Unmarshal(raw, &parsed)
	return res.StatusCode, parsed, raw
}

func TestTemplatePageLimitOnSaveAndImport(t *testing.T) {
	h := newHarness(t)
	biz, _ := h.readyAdmin()
	var body strings.Builder
	for i := 0; i < 60; i++ {
		body.WriteString(`<hr style="page-break-before: always" /><p>Page content for the limit check.</p>`)
	}
	st, saved, raw := h.do("POST", "/api/v1/businesses/"+biz+"/templates", map[string]any{
		"name": "Too long", "kind": "html", "bodyHtml": body.String(),
	})
	if st != 400 || !strings.Contains(string(raw), "A4 pages") {
		t.Fatalf("save over page limit: %d %s", st, raw)
	}
	if saved["code"] != "page_limit" {
		t.Fatalf("API should name the page limit: %v", saved)
	}

	long := store.Template{ID: "oldlong", BusinessID: biz, Name: "Old long", Kind: "html", BodyHTML: body.String()}
	if err := h.store.PutTemplate(t.Context(), long); err != nil {
		t.Fatal(err)
	}
	st, got, raw := h.do("GET", "/api/v1/businesses/"+biz+"/templates/oldlong", nil)
	if st != 200 || !strings.Contains(got["template"].(map[string]any)["bodyHtml"].(string), "Page content") {
		t.Fatalf("open old long template: %d %s", st, raw)
	}

	st, draft, raw := h.do("POST", "/api/v1/businesses/"+biz+"/packages", map[string]any{
		"name": "From old", "templateIds": []string{"oldlong"}, "clientName": "Lerato", "clientEmail": "lerato@example.co.za", "clientPhone": "+27821234567",
	})
	if st != 200 {
		t.Fatalf("draft: %d %s", st, raw)
	}
	pid := draft["package"].(map[string]any)["id"].(string)
	st, _, raw = h.do("POST", "/api/v1/businesses/"+biz+"/packages/"+pid+"/send", map[string]any{})
	if st != 400 || !strings.Contains(string(raw), "A4 pages") {
		t.Fatalf("new package from over-limit template: %d %s", st, raw)
	}

	html := []byte("<h1>Lease</h1>" + body.String())
	st, _, raw = h.do("POST", "/api/v1/businesses/"+biz+"/templates/import", map[string]any{
		"fileName": "long.html", "fileBase64": base64.StdEncoding.EncodeToString(html),
	})
	if st != 400 || !strings.Contains(string(raw), "pages") {
		t.Fatalf("import over page limit: %d %s", st, raw)
	}
}

func TestTemplatePicturesPersistInSentPackageAndPDF(t *testing.T) {
	h := newHarness(t)
	biz, _ := h.readyAdmin()
	st, up, raw := h.doRaw("POST", "/api/v1/businesses/"+biz+"/pictures", testPNG(t, 80, 40), "image/png")
	if st != 200 {
		t.Fatalf("upload picture: %d %s", st, raw)
	}
	picID := up["picture"].(map[string]any)["id"].(string)
	body := `<p>Logo below.</p><img data-pic="` + picID + `" alt="Logo" width="40" data-align="center" style="width: 40%" />`
	st, created, raw := h.do("POST", "/api/v1/businesses/"+biz+"/templates", map[string]any{
		"name": "With logo", "kind": "html", "bodyHtml": body,
		"fields": []map[string]any{{"id": "sig", "type": "signature", "party": "client", "label": "Signature"}},
	})
	if st != 200 {
		t.Fatalf("save with picture: %d %s", st, raw)
	}
	tid := created["template"].(map[string]any)["id"].(string)
	st, _, raw = h.do("GET", "/api/v1/businesses/"+biz+"/templates/"+tid+"/preview", nil)
	if st != 200 || !strings.HasPrefix(string(raw), "%PDF") {
		t.Fatalf("preview pdf: %d", st)
	}

	st, draft, raw := h.do("POST", "/api/v1/businesses/"+biz+"/packages", map[string]any{
		"name": "Pic package", "templateIds": []string{tid}, "clientName": "Lerato Nkosi", "clientEmail": "lerato@example.co.za", "clientPhone": "+27821234567",
	})
	if st != 200 {
		t.Fatalf("draft: %d %s", st, raw)
	}
	pkg := draft["package"].(map[string]any)["id"].(string)
	st, sent, raw := h.do("POST", "/api/v1/businesses/"+biz+"/packages/"+pkg+"/send", map[string]any{})
	if st != 200 {
		t.Fatalf("send: %d %s", st, raw)
	}
	code := sent["package"].(map[string]any)["shortCode"].(string)

	h.unpublishTemplate(biz, tid)
	st, _, raw = h.do("PUT", "/api/v1/businesses/"+biz+"/templates/"+tid, map[string]any{
		"name": "With logo", "kind": "html", "bodyHtml": "<p>No picture now.</p>",
		"fields": []map[string]any{{"id": "sig", "type": "signature", "party": "client", "label": "Signature"}},
	})
	if st != 200 {
		t.Fatalf("edit template: %d %s", st, raw)
	}

	st, _, raw = h.do("GET", "/api/v1/sign/"+code, nil)
	if st != 200 || !strings.Contains(string(raw), picID) {
		t.Fatalf("signing view lost picture: %d %s", st, raw)
	}
	st, _, raw = h.do("GET", "/api/v1/sign/"+code+"/pictures/"+picID, nil)
	if st != 200 || len(raw) < 20 {
		t.Fatalf("sign picture: %d", st)
	}
	st, _, raw = h.do("GET", "/api/v1/sign/"+code+"/document.pdf", nil)
	if st != 200 || !strings.HasPrefix(string(raw), "%PDF") {
		t.Fatalf("sent pdf: %d", st)
	}
}

func TestPictureLimitAndBusinessLogo(t *testing.T) {
	h := newHarness(t)
	biz, _ := h.readyAdmin()
	var tags strings.Builder
	for i := 0; i < 21; i++ {
		st, up, raw := h.doRaw("POST", "/api/v1/businesses/"+biz+"/pictures", testPNG(t, 24, 16), "image/png")
		if st != 200 {
			t.Fatalf("upload %d: %d %s", i, st, raw)
		}
		id := up["picture"].(map[string]any)["id"].(string)
		tags.WriteString(`<img data-pic="` + id + `" alt="Picture" width="30" />`)
	}
	st, body, raw := h.do("POST", "/api/v1/businesses/"+biz+"/templates", map[string]any{
		"name": "Too many pictures", "kind": "html", "bodyHtml": tags.String(),
	})
	if st != 400 || !strings.Contains(string(raw), "20 pictures") {
		t.Fatalf("picture limit: %d %s", st, raw)
	}
	if body["code"] != "picture_limit" {
		t.Fatalf("API should name the picture limit: %v", body)
	}

	st, _, raw = h.doRaw("POST", "/api/v1/businesses/"+biz+"/logo", testPNG(t, 60, 30), "image/png")
	if st != 200 {
		t.Fatalf("logo upload: %d %s", st, raw)
	}
	st, _, raw = h.do("GET", "/api/v1/businesses/"+biz+"/logo", nil)
	if st != 200 || len(raw) < 20 {
		t.Fatalf("get logo: %d", st)
	}

	st, created, raw := h.do("POST", "/api/v1/businesses/"+biz+"/templates", map[string]any{
		"name": "Plain", "kind": "html", "bodyHtml": "<p>Hello</p>",
		"fields": []map[string]any{{"id": "sig", "type": "signature", "party": "client", "label": "Signature"}},
	})
	if st != 200 {
		t.Fatalf("save: %d %s", st, raw)
	}
	tid := created["template"].(map[string]any)["id"].(string)
	st, draft, raw := h.do("POST", "/api/v1/businesses/"+biz+"/packages", map[string]any{
		"name": "Logo package", "templateIds": []string{tid}, "clientName": "Lerato", "clientEmail": "lerato@example.co.za", "clientPhone": "+27821234567",
	})
	if st != 200 {
		t.Fatalf("draft: %d %s", st, raw)
	}
	pkg := draft["package"].(map[string]any)["id"].(string)
	st, sent, raw := h.do("POST", "/api/v1/businesses/"+biz+"/packages/"+pkg+"/send", map[string]any{})
	if st != 200 {
		t.Fatalf("send: %d %s", st, raw)
	}
	code := sent["package"].(map[string]any)["shortCode"].(string)
	st, view, raw := h.do("GET", "/api/v1/sign/"+code, nil)
	if st != 200 {
		t.Fatalf("sign: %d %s", st, raw)
	}
	bizView := view["business"].(map[string]any)
	if bizView["hasLogo"] != true {
		t.Fatalf("signing payload should say the business has a logo: %v", bizView)
	}
	st, _, raw = h.do("GET", "/api/v1/sign/"+code+"/logo", nil)
	if st != 200 || len(raw) < 20 {
		t.Fatalf("client logo: %d", st)
	}

	st, _, raw = h.do("POST", "/api/v1/businesses/"+biz+"/limit-feedback", map[string]any{
		"limit": "pages", "answer": "I would like 80 pages and a modest monthly amount.",
	})
	if st != 200 || !strings.Contains(string(raw), "Thank you") {
		t.Fatalf("limit feedback: %d %s", st, raw)
	}
	st, _, raw = h.do("POST", "/api/v1/businesses/"+biz+"/limit-feedback", map[string]any{
		"limit": "pictures", "answer": "Thirty pictures would help.",
	})
	if st != 200 {
		t.Fatalf("second feedback: %d %s", st, raw)
	}
	list, err := h.store.ListFeatureRequests(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	for _, r := range list {
		if r.Surface == "template-limit" {
			n++
			if r.BusinessID != biz || r.Answer == "" || r.Limit == "" {
				t.Fatalf("limit answer missing fields: %+v", r)
			}
		}
	}
	if n != 2 {
		t.Fatalf("answers should stay separate, got %d", n)
	}
}
