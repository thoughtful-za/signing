package notify

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

func TestSplitContactName(t *testing.T) {
	for _, c := range [][3]string{
		{"Eric Yin", "Eric", "Yin"},
		{"  Thandi   Mokoena ", "Thandi", "Mokoena"},
		{"Jan van der Merwe", "Jan", "van der Merwe"},
		{"Sipho", "Sipho", ""},
		{"Acme (Pty) Ltd", "Acme (Pty) Ltd", ""},
		{"", "", ""},
		{"Signing.co.za user", "", ""},
	} {
		f, l := SplitContactName(c[0])
		if f != c[1] || l != c[2] {
			t.Errorf("%q: got %q, %q", c[0], f, l)
		}
	}
}

func TestWhatsAppContactNames(t *testing.T) {
	for _, send := range []string{"otp", "alert", "security", "session"} {
		t.Run(send, func(t *testing.T) {
			var mu sync.Mutex
			var contact map[string]any
			updates := 0
			failUpdate := false
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				mu.Lock()
				defer mu.Unlock()
				switch {
				case r.Method == http.MethodGet:
					if contact == nil {
						w.WriteHeader(404)
						_, _ = w.Write([]byte("not found"))
						return
					}
					_ = json.NewEncoder(w).Encode(contact)
				case strings.Contains(r.URL.Path, "/create_or_update/"):
					_ = json.NewDecoder(r.Body).Decode(&contact)
					contact["profilePic"] = strings.Repeat("x", 3000)
					_, _ = w.Write([]byte("{}"))
				case r.Method == http.MethodPut:
					if failUpdate {
						w.WriteHeader(500)
						return
					}
					updates++
					var in map[string]any
					_ = json.NewDecoder(r.Body).Decode(&in)
					for k, v := range in {
						contact[k] = v
					}
					_, _ = w.Write([]byte("{}"))
				case strings.HasSuffix(r.URL.Path, "/message"):
					_, _ = w.Write([]byte("{}"))
				default:
					w.WriteHeader(500)
				}
			}))
			defer srv.Close()

			known := ""
			var lookupErr error
			p := &Production{RespondToken: "tok", RespondChannelID: "590854", RespondTemplate: "sys_auth_copy",
				HTTP:              &http.Client{Transport: rewriteTransport{srv.URL}},
				LookupContactName: func(context.Context, string) (string, error) { return known, lookupErr }}
			ctx := context.Background()
			do := func(ctx context.Context) {
				t.Helper()
				var err error
				switch send {
				case "otp":
					err = p.SendWhatsAppOTP(ctx, "+27820000002", "123456")
				case "alert":
					err = p.SendWhatsAppAlert(ctx, "+27820000002", "hello")
				case "security":
					err = p.SendWhatsAppSecurityAlert(ctx, "+27820000002", "Biz", "hello", "a", "")
				case "session":
					err = p.SendWhatsAppSession(ctx, "+27820000002", "hello")
				}
				if err != nil {
					t.Fatal(err)
				}
			}
			check := func(first, last any) {
				t.Helper()
				mu.Lock()
				defer mu.Unlock()
				if contact["firstName"] != first || contact["lastName"] != last {
					t.Fatalf("contact name %v / %v, want %v / %v", contact["firstName"], contact["lastName"], first, last)
				}
			}

			do(ctx)
			check(genericRespondName, nil)

			known = "Eric Yin"
			do(ctx)
			check("Eric", "Yin")

			known = ""
			do(ctx)
			check("Eric", "Yin")

			known = "Another Person"
			do(ctx)
			check("Eric", "Yin")

			mu.Lock()
			contact = nil
			mu.Unlock()
			do(ctx)
			check("Another", "Person")

			mu.Lock()
			contact = nil
			mu.Unlock()
			lookupErr = errors.New("storage down")
			do(ctx)
			check(genericRespondName, nil)

			lookupErr = nil
			known = ""
			mu.Lock()
			contact = nil
			mu.Unlock()
			do(WithContactName(ctx, "+27820000002", "Thandi Mokoena"))
			check("Thandi", "Mokoena")

			mu.Lock()
			contact = map[string]any{"firstName": genericRespondName}
			failUpdate = true
			before := updates
			mu.Unlock()
			known = "Eric Yin"
			do(ctx) // A failed rename must not stop sending.
			check(genericRespondName, nil)

			mu.Lock()
			failUpdate = false
			mu.Unlock()
			p.SyncRespondContactName(ctx, "+27820000002")
			check("Eric", "Yin")
			mu.Lock()
			if updates != before+1 {
				t.Errorf("updates %d", updates-before)
			}
			contact = nil
			mu.Unlock()
			p.SyncRespondContactName(ctx, "+27820000002")
			mu.Lock()
			if contact != nil {
				t.Error("sync created a contact")
			}
			mu.Unlock()
		})
	}
}
