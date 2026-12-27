package httpapi

import (
	"bytes"
	"encoding/json"
	"mime/multipart"
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestTemplateImportConvertsTxtAndRejectsClerk(t *testing.T) {
	h := newHarness(t)
	biz, _ := h.readyAdmin()

	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	fw, _ := mw.CreateFormFile("file", "lease.txt")
	_, _ = fw.Write([]byte("Lease agreement\n\nPay rent monthly."))
	_ = mw.Close()

	req, _ := http.NewRequest(http.MethodPost, h.srv.URL+"/api/v1/businesses/"+biz+"/templates/import", &body)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	req.Header.Set("X-CSRF-Token", h.csrf)
	for _, c := range h.cookie {
		req.AddCookie(c)
	}
	res, err := h.client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	var out map[string]any
	_ = json.NewDecoder(res.Body).Decode(&out)
	if res.StatusCode != 200 {
		t.Fatalf("import: %d %+v", res.StatusCode, out)
	}
	html, _ := out["html"].(string)
	if !strings.Contains(html, "Lease agreement") {
		t.Fatalf("html: %s", html)
	}

	_ = h.addMember(biz, "Sipho Dlamini", "sipho-import@example.co.za", "082 555 0102", "Clerk Desk", "Clerk", true)
	h.loginAs(t, "sipho-import@example.co.za")
	st, _, raw := h.do("POST", "/api/v1/businesses/"+biz+"/templates/import", map[string]any{
		"fileName": "lease.txt", "fileBase64": "SGVsbG8=",
	})
	if st != 403 {
		t.Fatalf("clerk import: %d %s", st, raw)
	}
}

func TestFeatureRequestStoreGroupsAndStripsPersonalData(t *testing.T) {
	h := newHarness(t)
	now := time.Now()
	if err := h.store.RecordFeatureRequest(t.Context(), "public-answers", "Please add SMS sending to 0825550101 and me@example.co.za", now); err != nil {
		t.Fatal(err)
	}
	if err := h.store.RecordFeatureRequest(t.Context(), "public-answers", "Please add SMS sending to 0825550101 and me@example.co.za", now); err != nil {
		t.Fatal(err)
	}
	list, err := h.store.ListFeatureRequests(t.Context())
	if err != nil || len(list) != 1 {
		t.Fatalf("list: %v %+v", err, list)
	}
	if list[0].Count != 2 {
		t.Fatalf("count %d", list[0].Count)
	}
	if strings.Contains(list[0].Summary, "@") || strings.Contains(list[0].Summary, "082") {
		t.Fatalf("personal data kept: %s", list[0].Summary)
	}
}
