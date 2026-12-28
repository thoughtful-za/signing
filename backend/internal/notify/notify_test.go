package notify

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"regexp"
	"strings"
	"testing"
)

func TestRespondOTPUsesContactIdentifierPath(t *testing.T) {
	var gotPath, gotAuth string
	var gotBody map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.RequestURI
		gotAuth = r.Header.Get("Authorization")
		b, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(b, &gotBody)
		w.WriteHeader(200)
		_, _ = w.Write([]byte(`{"contactId":1,"messageId":2}`))
	}))
	defer srv.Close()
	p := &Production{RespondToken: "tok", RespondChannelID: "590854", RespondTemplate: "sys_auth_copy",
		HTTP: &http.Client{Transport: rewriteTransport{srv.URL}}}
	if err := p.SendWhatsAppOTP(context.Background(), "+27831234567", "123456"); err != nil {
		t.Fatal(err)
	}
	if gotPath != "/v2/contact/phone%3A%2B27831234567/message" && gotPath != "/v2/contact/phone:+27831234567/message" {
		t.Fatalf("path %s", gotPath)
	}
	if gotAuth != "Bearer tok" {
		t.Fatalf("auth header missing")
	}
	if _, ok := gotBody["contact"]; ok {
		t.Fatalf("contact must be addressed in the path, not the body")
	}
	if gotBody["channelId"].(float64) != 590854 {
		t.Fatalf("channelId %v", gotBody["channelId"])
	}
	comps := gotBody["message"].(map[string]any)["template"].(map[string]any)["components"].([]any)
	if len(comps) != 2 || comps[1].(map[string]any)["type"] != "buttons" {
		t.Fatalf("expected body + buttons components, got %v", comps)
	}
}

func TestSecurityAlertTemplateNameAndImageHeader(t *testing.T) {
	var gotBody map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(b, &gotBody)
		w.WriteHeader(200)
		_, _ = w.Write([]byte(`{"contactId":1,"messageId":2}`))
	}))
	defer srv.Close()
	p := &Production{RespondToken: "tok", RespondChannelID: "590854", RespondTemplate: "sys_auth_copy",
		HTTP: &http.Client{Transport: rewriteTransport{srv.URL}}}
	if err := p.SendWhatsAppSecurityAlert(context.Background(), "+27831234567", "Mokoena Advisory", "A package needs a look.", "abc123", ""); err != nil {
		t.Fatal(err)
	}
	tmpl := gotBody["message"].(map[string]any)["template"].(map[string]any)
	if tmpl["name"] != "security_unusual_document_alert" {
		t.Fatalf("template name %v", tmpl["name"])
	}
	if tmpl["languageCode"] != "en_GB" {
		t.Fatalf("language %v", tmpl["languageCode"])
	}
	comps := tmpl["components"].([]any)
	header := comps[0].(map[string]any)
	if header["type"] != "header" || header["format"] != "image" {
		t.Fatalf("header %v", header)
	}
	params := header["parameters"].([]any)
	img := params[0].(map[string]any)["image"].(map[string]any)
	if img["link"] != "https://signing.co.za/whatsapp/security-alert.jpg" {
		t.Fatalf("fallback image %v", img["link"])
	}
}

func TestRespondFailureIsReported(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(400)
		_, _ = w.Write([]byte(`{"code":400,"message":"Identifier message is invalid."}`))
	}))
	defer srv.Close()
	p := &Production{RespondToken: "tok", RespondChannelID: "590854", RespondTemplate: "sys_auth_copy",
		HTTP: &http.Client{Transport: rewriteTransport{srv.URL}}}
	err := p.SendWhatsAppOTP(context.Background(), "+27831234567", "123456")
	if err == nil {
		t.Fatal("expected error")
	}
	if msg := UserMessage(err); !strings.Contains(msg, "WhatsApp") {
		t.Fatalf("unfriendly message %q", msg)
	}
}

type rewriteTransport struct{ base string }

func (rt rewriteTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	u := rt.base + req.URL.EscapedPath()
	r2, err := http.NewRequestWithContext(req.Context(), req.Method, u, req.Body)
	if err != nil {
		return nil, err
	}
	r2.Header = req.Header
	return http.DefaultTransport.RoundTrip(r2)
}

func TestEmailTemplates(t *testing.T) {
	otp := renderOTPEmail("275762")
	magic := renderGenericEmail("Your Signing.co.za sign-in link", "Use this link to sign in to Signing.co.za. It expires in 5 minutes and works only once:\n\nhttps://signing.co.za/auth/magic/abc123")
	inv := renderGenericEmail("Invitation to Signing.co.za", "You have been invited to join a business on Signing.co.za. Open this link to continue:\n\nhttps://signing.co.za/invite/xyz")
	mis := renderGenericEmail("Title mismatch on Signing.co.za", `Title mismatch on Acme & Co: no active member with an enabled Specimen holds the Title "Director".`)
	for name, h := range map[string]string{"otp": otp, "magic": magic, "invite": inv, "mismatch": mis} {
		for _, want := range []string{emailLogoURL, emailDogURL, "#112034", "Thought (Pty) Ltd"} {
			if !strings.Contains(h, want) {
				t.Errorf("%s missing %s", name, want)
			}
		}
		if strings.Contains(h, ".svg") {
			t.Errorf("%s references svg", name)
		}
		if strings.Contains(strings.ToLower(h), "payment") {
			t.Errorf("%s mentions payment", name)
		}
	}
	if !strings.Contains(otp, ">275762<") {
		t.Error("otp code missing")
	}
	if !strings.Contains(magic, `href="https://signing.co.za/auth/magic/abc123"`) || !strings.Contains(magic, "Sign in</a>") {
		t.Error("magic button missing")
	}
	if !strings.Contains(inv, "Accept invitation</a>") {
		t.Error("invite button missing")
	}
	if !strings.Contains(mis, "Acme &amp; Co") {
		t.Error("mismatch not escaped")
	}
	if dir := os.Getenv("EMAIL_PREVIEW_DIR"); dir != "" {
		_ = os.WriteFile(dir+"/otp.html", []byte(otp), 0644)
		_ = os.WriteFile(dir+"/magic.html", []byte(magic), 0644)
		_ = os.WriteFile(dir+"/invite.html", []byte(inv), 0644)
		_ = os.WriteFile(dir+"/mismatch.html", []byte(mis), 0644)
	}
}

func TestEmailBrandCapitalised(t *testing.T) {
	otp := renderOTPEmail("275762")
	magic := renderGenericEmail("Your Signing.co.za sign-in link", "Use this link to sign in to Signing.co.za. It expires in 5 minutes and works only once:\n\nhttps://signing.co.za/auth/magic/abc123")
	inv := renderGenericEmail("Invitation to Signing.co.za", "You have been invited to join a business on Signing.co.za. Open this link to continue:\n\nhttps://signing.co.za/invite/xyz")
	mis := renderGenericEmail("Title mismatch on Signing.co.za", "Title mismatch on Acme: no active member.")
	visible := regexp.MustCompile("(^|[^/:@.\\w])signing\\.co\\.za")
	for name, h := range map[string]string{"otp": otp, "magic": magic, "invite": inv, "mismatch": mis} {
		// Strip URLs (href/src attributes and link text) before checking visible brand text.
		stripped := emailURLRE.ReplaceAllString(h, "")
		if m := visible.FindString(stripped); m != "" {
			t.Errorf("%s still shows lowercase brand %q", name, m)
		}
		if !strings.Contains(h, "Signing<span") || !strings.Contains(h, "&#8203;.co&#8203;.za") {
			t.Errorf("%s missing capitalised brand wordmark", name)
		}
		if strings.Contains(h, "\u200b") || strings.Contains(h, "\u200d") {
			t.Errorf("%s contains literal zero-width characters instead of entities", name)
		}
	}
	if !strings.Contains(magic, "Signing<span style=\"color:#34D399;text-decoration:none;\">&#8203;.co&#8203;.za</span>") {
		t.Error("header wordmark should show Signing with .co.za in #34D399")
	}
	if !strings.Contains(magic, "Sign in to "+emailBrandHTML) || !strings.Contains(magic, "sign in to "+emailBrandHTML) {
		t.Error("magic heading/body brand not protected from auto-linking")
	}
	if !strings.Contains(magic, `href="https://signing.co.za/auth/magic/abc123"`) || !strings.Contains(magic, ">https://signing.co.za/auth/magic/abc123</a>") {
		t.Error("magic link URL must stay lowercase and untouched")
	}
	if !strings.Contains(mis, ">Title mismatch</td>") {
		t.Error("mismatch heading should drop the brand suffix")
	}
}
