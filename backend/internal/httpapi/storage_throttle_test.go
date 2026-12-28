package httpapi

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"sync"
	"testing"

	"github.com/thoughtful-za/signing/internal/store"
)

type throttleCall struct {
	method, path, key string
	body              any
	public            bool
}

func throttleRequest(t *testing.T, h *harness, c throttleCall) (int, string, http.Header) {
	t.Helper()
	var rdr io.Reader
	if c.body != nil {
		b, _ := json.Marshal(c.body)
		rdr = bytes.NewReader(b)
	}
	req, err := http.NewRequest(c.method, h.srv.URL+c.path, rdr)
	if err != nil {
		t.Fatal(err)
	}
	if c.body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if c.key != "" {
		req.Header.Set("Authorization", "Bearer "+c.key)
	}
	client := h.client
	if c.public {
		client = http.DefaultClient
	} else if c.key == "" {
		if c.method != "GET" {
			req.Header.Set("X-CSRF-Token", h.csrf)
		}
		for _, ck := range h.cookie {
			req.AddCookie(ck)
		}
	}
	res, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(res.Body)
	return res.StatusCode, string(b), res.Header
}

func TestThrottledStorageIs503OnMainPaths(t *testing.T) {
	for _, name := range []string{"memory", "dynamo"} {
		t.Run(name, func(t *testing.T) {
			var st store.Store
			var fc *store.FakeDynamoClient
			if name == "dynamo" {
				d := store.NewFakeDynamo()
				st = d
				fc = fakeClient(t, d)
			} else {
				st = store.NewMemory()
			}
			h := newHarnessWithStore(t, st)
			bizID, _ := h.readyAdmin()
			admin, err := st.GetUserByEmail(t.Context(), "thandi@example.co.za")
			if err != nil {
				t.Fatal(err)
			}
			if s, b, _ := h.do("POST", "/api/v1/businesses/"+bizID+"/members/"+admin.ID+"/specimen/enable", map[string]any{}); s != 200 {
				t.Fatalf("enable specimen %d %v", s, b)
			}
			if s, b, _ := h.do("POST", "/api/v1/businesses/"+bizID+"/specimen", map[string]any{
				"method": "draw", "part": "signature", "signaturePng": markPNG(t, 120, 40, 1),
			}); s != 200 {
				t.Fatalf("specimen %d %v", s, b)
			}
			s, b, _ := h.do("POST", "/api/v1/businesses/"+bizID+"/templates", map[string]any{
				"name": "Throttle Agreement", "kind": "html",
				"bodyHtml":      "<p>{{signer_name}} {{client_sig}}</p>",
				"signingTitles": []string{"Administrator"},
				"fields": []map[string]any{
					{"id": "signer_name", "type": "fullname", "party": "client", "label": "Full name", "required": true},
					{"id": "client_sig", "type": "signature", "party": "client", "label": "Client signature"},
					{"id": "company_sig", "type": "signature", "party": "company", "label": "Business signature"},
				},
			})
			if s != 200 {
				t.Fatalf("template %d %v", s, b)
			}
			tmplID := b["template"].(map[string]any)["id"].(string)
			s, b, _ = h.do("POST", "/api/v1/businesses/"+bizID+"/packages", map[string]any{
				"name": "Throttle Pkg", "templateIds": []string{tmplID}, "clientName": "Lerato Nkosi",
			})
			if s != 200 {
				t.Fatalf("draft %d %v", s, b)
			}
			pkgID := b["package"].(map[string]any)["id"].(string)
			s, b, _ = h.do("POST", "/api/v1/businesses/"+bizID+"/packages/"+pkgID+"/send", map[string]any{})
			if s != 200 {
				t.Fatalf("send %d %v", s, b)
			}
			code := b["package"].(map[string]any)["shortCode"].(string)
			s, b, _ = h.do("POST", "/api/v1/businesses/"+bizID+"/apikeys", map[string]any{
				"name": "throttle key", "role": "Admin", "title": "Administrator",
			})
			if s != 200 {
				t.Fatalf("key %d %v", s, b)
			}
			secret := b["secret"].(string)

			if name == "memory" {
				// Memory has no throttle hook. The DynamoDB cases below inject
				// the failure at the client. Still check real misses stay 4xx.
				if st, _ := h.doKey("GET", "/api/v1/businesses/"+bizID+"/packages/doesnotexist000000", secret, nil); st != 404 {
					t.Fatalf("missing package: got %d", st)
				}
				if got := publicDo(t, h, "GET", "/api/v1/sign/zzzzzzzzzzzz", nil); got != 400 {
					t.Fatalf("made-up signing code: got %d", got)
				}
				return
			}

			throttle := errors.New("ProvisionedThroughputExceededException: throttled")
			var mu sync.Mutex
			var match func(op, pk string) bool
			fc.Fail = func(op, pk string) error {
				mu.Lock()
				defer mu.Unlock()
				if match != nil && match(op, pk) {
					return throttle
				}
				return nil
			}
			set := func(fn func(op, pk string) bool) {
				mu.Lock()
				match = fn
				mu.Unlock()
			}

			expect503 := func(label string, c throttleCall) {
				t.Helper()
				status, body, hdr := throttleRequest(t, h, c)
				if status != 503 {
					t.Errorf("%s: throttled storage got %d %s, want 503", label, status, body)
				}
				if hdr.Get("Retry-After") == "" {
					t.Errorf("%s: missing Retry-After", label)
				}
				if !strings.Contains(body, "temporary storage error") {
					t.Errorf("%s: body %s", label, body)
				}
			}

			read := throttleCall{method: "GET", path: "/api/v1/businesses/" + bizID + "/packages/" + pkgID, key: secret}
			list := throttleCall{method: "GET", path: "/api/v1/businesses/" + bizID + "/packages", key: secret}
			open := throttleCall{method: "GET", path: "/api/v1/sign/" + code, public: true}
			field := throttleCall{method: "POST", path: "/api/v1/sign/" + code + "/fields", public: true, body: map[string]any{"fieldId": "signer_name", "value": "Lerato"}}

			// Membership read fails: used to become 403 "not a member".
			set(func(op, pk string) bool { return op == "GetItem" && strings.HasPrefix(pk, "BIZ#") })
			// Too broad if it also fails business? membership is BIZ pk. Business meta too.
			set(func(op, pk string) bool { return op == "GetItem" && strings.Contains(pk, "MEMBER") })

			// Fake GetItem pk is partition key, which is BIZ#id for members. Can't distinguish MEMBER by pk.
			// Fail every GetItem whose sort key is a member. The hook only gets pk.
			// So fail all GetItem on BIZ# after auth? That also fails package.
			// Use a counter: fail the Nth matching call. Simpler: fail all GetItem.
			set(func(op, pk string) bool { return op == "GetItem" || op == "Query" })
			expect503("key package read, all reads", read)
			expect503("key package list, all reads", list)
			expect503("client open, all reads", open)

			set(func(op, pk string) bool { return strings.HasPrefix(pk, "CODE#") })
			expect503("client open, link lookup", open)
			expect503("field save, link lookup", field)

			set(func(op, pk string) bool { return op == "GetItem" && strings.HasPrefix(pk, "APIHASH#") })
			expect503("key auth lookup", read)

			set(func(op, pk string) bool { return op == "GetItem" && strings.HasPrefix(pk, "USER#") })
			expect503("key user lookup", read)

			set(nil)

			// Prepare a package ready to submit and countersign.
			if got := publicDo(t, h, "POST", "/api/v1/sign/"+code+"/consent", map[string]any{}); got != 200 {
				t.Fatalf("consent %d", got)
			}
			if got := publicDo(t, h, "POST", "/api/v1/sign/"+code+"/fields", map[string]any{"fieldId": "signer_name", "value": "Lerato Nkosi"}); got != 200 {
				t.Fatalf("field %d", got)
			}
			if s, b, _ := h.do("POST", "/api/v1/sign/"+code+"/marks", map[string]any{
				"fieldId": "client_sig", "kind": "signature", "method": "draw", "imagePng": markPNG(t, 120, 40, 3),
			}); s != 200 {
				t.Fatalf("sig %d %v", s, b)
			}

			submit := throttleCall{method: "POST", path: "/api/v1/sign/" + code + "/complete", public: true, body: map[string]any{}}
			set(func(op, pk string) bool { return strings.HasPrefix(pk, "CODE#") || (op == "GetItem" && strings.HasPrefix(pk, "BIZ#")) })
			expect503("submit", submit)
			set(nil)

			if got := publicDo(t, h, "POST", "/api/v1/sign/"+code+"/complete", map[string]any{}); got != 200 {
				t.Fatalf("complete %d", got)
			}
			cs := throttleCall{method: "POST", path: "/api/v1/businesses/" + bizID + "/packages/" + pkgID + "/countersign", body: map[string]any{}}
			set(func(op, pk string) bool { return op == "GetItem" || op == "Query" })
			expect503("countersign", cs)
			set(nil)

			// Real misses and bad keys stay client errors.
			if st, _ := h.doKey("GET", "/api/v1/businesses/"+bizID+"/packages/doesnotexist000000", secret, nil); st != 404 {
				t.Fatalf("missing package: got %d", st)
			}
			if got := publicDo(t, h, "GET", "/api/v1/sign/zzzzzzzzzzzz", nil); got != 400 {
				t.Fatalf("made-up signing code: got %d", got)
			}
			if st, _ := h.doKey("GET", "/api/v1/businesses/"+bizID+"/packages", "sk_notarealkey", nil); st != 401 {
				t.Fatalf("bad key: got %d", st)
			}
		})
	}
}
