package notify

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

func TestWhatsAppCreatesMissingContactBeforeSending(t *testing.T) {
	var mu sync.Mutex
	var calls []string
	contactExists := false
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		calls = append(calls, r.Method+" "+r.URL.EscapedPath())
		switch {
		case r.Method == http.MethodGet:
			if !contactExists {
				w.WriteHeader(404)
				_, _ = w.Write([]byte(`{"code":404,"message":"Contact not found!"}`))
				return
			}
			_, _ = w.Write([]byte(`{"id":1}`))
		case strings.Contains(r.URL.Path, "/contact/create_or_update/"):
			contactExists = true
			_, _ = w.Write([]byte(`{"id":1}`))
		case strings.HasSuffix(r.URL.Path, "/message"):
			if !contactExists {
				w.WriteHeader(404)
				_, _ = w.Write([]byte(`{"code":404,"message":"Contact not found!"}`))
				return
			}
			_, _ = w.Write([]byte(`{"contactId":1,"messageId":2}`))
		default:
			w.WriteHeader(500)
		}
	}))
	defer srv.Close()
	p := &Production{RespondToken: "tok", RespondChannelID: "590854", RespondTemplate: "sys_auth_copy",
		HTTP: &http.Client{Transport: rewriteTransport{srv.URL}}}
	if err := p.SendWhatsAppOTP(context.Background(), "+27820000002", "123456"); err != nil {
		t.Fatalf("send to a first-time number failed: %v", err)
	}
	joined := strings.Join(calls, " | ")
	if !strings.Contains(joined, "POST /v2/contact/create_or_update/") {
		t.Fatalf("contact was not created: %s", joined)
	}
	if !contactExists {
		t.Fatal("contact missing")
	}
}

func TestWhatsAppContactNotFoundIsOurSideNotBadNumber(t *testing.T) {
	msg := respondUserMessage(404, `{"code":404,"message":"Contact not found!"}`)
	if strings.Contains(msg, "check the phone number") {
		t.Fatalf("missing contact reported as a bad number: %q", msg)
	}
	if !strings.Contains(msg, "our side") {
		t.Fatalf("expected our-side message, got %q", msg)
	}
	if msg := respondUserMessage(400, `{"message":"Invalid phone number"}`); !strings.Contains(msg, "check the phone number") {
		t.Fatalf("invalid phone should ask to check the number: %q", msg)
	}
	if msg := respondUserMessage(400, `{"message":"Message undeliverable"}`); !strings.Contains(msg, "receive WhatsApp") {
		t.Fatalf("undeliverable should say the number cannot receive WhatsApp: %q", msg)
	}
}

func TestOTPEmailSaysFourHours(t *testing.T) {
	html := renderOTPEmail("123456")
	if !strings.Contains(html, "4 hours") || strings.Contains(html, "5 minutes") {
		t.Fatalf("OTP email expiry wording not updated")
	}
}
