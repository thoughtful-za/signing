package notify

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/ses"
	"github.com/aws/aws-sdk-go-v2/service/ses/types"
)

type Message struct {
	Channel string
	To      string
	Subject string
	Body    string
	Code    string
}

type Notifier interface {
	SendEmailOTP(ctx context.Context, email, code string) error
	SendWhatsAppOTP(ctx context.Context, phone, code string) error
	SendEmail(ctx context.Context, to, subject, body string) error
	SendWhatsAppAlert(ctx context.Context, phone, summary string) error
}

// Memory captures outbound messages for local development and tests.
type Memory struct {
	mu       sync.Mutex
	Messages []Message
	EmailOTP map[string]string
	PhoneOTP map[string]string
}

func NewMemory() *Memory {
	return &Memory{EmailOTP: map[string]string{}, PhoneOTP: map[string]string{}}
}

func (m *Memory) SendEmailOTP(_ context.Context, email, code string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.EmailOTP[email] = code
	m.Messages = append(m.Messages, Message{Channel: "email-otp", To: email, Code: code, Subject: "Your Signing.co.za verification code"})
	return nil
}

func (m *Memory) SendWhatsAppOTP(_ context.Context, phone, code string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.PhoneOTP[phone] = code
	m.Messages = append(m.Messages, Message{Channel: "whatsapp-otp", To: phone, Code: code})
	return nil
}

func (m *Memory) SendEmail(_ context.Context, to, subject, body string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.Messages = append(m.Messages, Message{Channel: "email", To: to, Subject: subject, Body: body})
	return nil
}

func (m *Memory) SendWhatsAppAlert(_ context.Context, phone, summary string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.Messages = append(m.Messages, Message{Channel: "whatsapp-alert", To: phone, Body: summary})
	return nil
}

func (m *Memory) LastEmailOTP(email string) string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.EmailOTP[email]
}

func (m *Memory) LastPhoneOTP(phone string) string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.PhoneOTP[phone]
}

// Production sends email through Amazon SES and WhatsApp through Respond.io.
type Production struct {
	SES              *ses.Client
	From             string
	RespondToken     string
	RespondChannelID string
	RespondTemplate  string
	HTTP             *http.Client
	Fallback         *Memory
}

func (p *Production) client() *http.Client {
	if p.HTTP != nil {
		return p.HTTP
	}
	return &http.Client{Timeout: 12 * time.Second}
}

func (p *Production) SendEmailOTP(ctx context.Context, email, code string) error {
	subject := "Your Signing.co.za verification code"
	body := fmt.Sprintf("Your Signing.co.za verification code is %s. It expires in 5 minutes.", code)
	return p.sendEmail(ctx, email, subject, body, renderOTPEmail(code))
}

func (p *Production) SendEmail(ctx context.Context, to, subject, body string) error {
	return p.sendEmail(ctx, to, subject, body, renderGenericEmail(subject, body))
}

func (p *Production) sendEmail(ctx context.Context, to, subject, text, htmlBody string) error {
	if p.SES == nil {
		if p.Fallback != nil {
			return p.Fallback.SendEmail(ctx, to, subject, text)
		}
		log.Printf("email to %s: %s", to, subject)
		return nil
	}
	_, err := p.SES.SendEmail(ctx, &ses.SendEmailInput{
		Source: aws.String(p.From),
		Destination: &types.Destination{
			ToAddresses: []string{to},
		},
		Message: &types.Message{
			Subject: &types.Content{Data: aws.String(subject), Charset: aws.String("UTF-8")},
			Body: &types.Body{
				Text: &types.Content{Data: aws.String(text), Charset: aws.String("UTF-8")},
				Html: &types.Content{Data: aws.String(htmlBody), Charset: aws.String("UTF-8")},
			},
		},
	})
	return err
}

// RespondError is a failed Respond.io delivery. Message is safe to show to the user.
type RespondError struct {
	Status  int
	Detail  string
	Message string
}

func (e *RespondError) Error() string {
	if e.Status == 0 {
		return "respond.io request failed: " + e.Detail
	}
	return fmt.Sprintf("respond.io status %d: %s", e.Status, e.Detail)
}

// UserMessage returns a short, human-readable explanation of a WhatsApp delivery failure.
func UserMessage(err error) string {
	var re *RespondError
	if errors.As(err, &re) && re.Message != "" {
		return re.Message
	}
	return "We could not send your WhatsApp code right now. Please try again in a moment."
}

func respondUserMessage(status int, detail string) string {
	d := strings.ToLower(detail)
	switch {
	case status == 401 || status == 403:
		return "WhatsApp delivery is not available right now. Please try again later or contact support."
	case status == 429:
		return "Too many WhatsApp codes were requested. Please wait a minute and try again."
	case status == 404 || strings.Contains(d, "phone") || strings.Contains(d, "identifier") || strings.Contains(d, "not a valid"):
		return "We could not deliver a WhatsApp code to that number. Please check the phone number and try again."
	case status == 449:
		return "WhatsApp is still preparing this contact. Please try again in a minute."
	default:
		return "We could not send your WhatsApp code right now. Please try again in a moment."
	}
}

// respondContactMessageURL addresses a contact by phone:+E164 in the path, which is
// what Respond.io's POST /v2/contact/{identifier}/message expects.
func respondContactMessageURL(phone string) (string, error) {
	p := strings.TrimSpace(phone)
	if !strings.HasPrefix(p, "+") {
		p = "+" + strings.TrimPrefix(p, "+")
	}
	if len(p) < 8 {
		return "", &RespondError{Detail: "invalid phone number", Message: "Please check the phone number and try again."}
	}
	for _, r := range p[1:] {
		if r < '0' || r > '9' {
			return "", &RespondError{Detail: "invalid phone number", Message: "Please check the phone number and try again."}
		}
	}
	return "https://api.respond.io/v2/contact/" + url.PathEscape("phone:"+p) + "/message", nil
}

func respondChannelID(id string) any {
	if n, err := strconv.ParseInt(strings.TrimSpace(id), 10, 64); err == nil {
		return n
	}
	return id
}

func (p *Production) SendWhatsAppOTP(ctx context.Context, phone, code string) error {
	if p.RespondToken == "" {
		if p.Fallback != nil {
			return p.Fallback.SendWhatsAppOTP(ctx, phone, code)
		}
		return &RespondError{Detail: "Respond.io token is not configured", Message: "WhatsApp delivery is not available right now. Please try again later or contact support."}
	}
	// sys_auth_copy is a Meta AUTHENTICATION template with a "Copy code" URL button,
	// so the code must be passed both in the body and as the button parameter.
	payload := map[string]any{
		"channelId": respondChannelID(p.RespondChannelID),
		"message": map[string]any{
			"type": "whatsapp_template",
			"template": map[string]any{
				"name":         p.RespondTemplate,
				"languageCode": "en",
				"components": []map[string]any{
					{"type": "body", "parameters": []map[string]string{{"type": "text", "text": code}}},
					{"type": "buttons", "buttons": []map[string]any{{
						"type":       "url",
						"text":       "Copy code",
						"url":        "https://www.whatsapp.com/otp/code/?otp_type=COPY_CODE&code_expiration_minutes=15&code=otp{{1}}",
						"parameters": []map[string]string{{"type": "text", "text": code}},
					}}},
				},
			},
		},
	}
	return p.postRespond(ctx, phone, payload)
}

func (p *Production) SendWhatsAppAlert(ctx context.Context, phone, summary string) error {
	if p.RespondToken == "" {
		if p.Fallback != nil {
			return p.Fallback.SendWhatsAppAlert(ctx, phone, summary)
		}
		return nil
	}
	payload := map[string]any{
		"channelId": respondChannelID(p.RespondChannelID),
		"message":   map[string]any{"type": "text", "text": summary},
	}
	return p.postRespond(ctx, phone, payload)
}

func maskPhone(phone string) string {
	if len(phone) <= 6 {
		return "***"
	}
	return phone[:4] + strings.Repeat("*", len(phone)-6) + phone[len(phone)-2:]
}

func (p *Production) postRespond(ctx context.Context, phone string, payload map[string]any) error {
	endpoint, err := respondContactMessageURL(phone)
	if err != nil {
		log.Printf("whatsapp send rejected for %s: %v", maskPhone(phone), err)
		return err
	}
	b, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(b))
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+p.RespondToken)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	res, err := p.client().Do(req)
	if err != nil {
		log.Printf("whatsapp send to %s failed before a response: %v", maskPhone(phone), err)
		return &RespondError{Detail: err.Error(), Message: "We could not reach WhatsApp right now. Please try again in a moment."}
	}
	defer res.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(res.Body, 2048))
	if res.StatusCode >= 300 {
		log.Printf("whatsapp send to %s failed: respond.io status %d: %s", maskPhone(phone), res.StatusCode, strings.TrimSpace(string(body)))
		return &RespondError{Status: res.StatusCode, Detail: string(body), Message: respondUserMessage(res.StatusCode, string(body))}
	}
	log.Printf("whatsapp send to %s accepted: respond.io status %d: %s", maskPhone(phone), res.StatusCode, strings.TrimSpace(string(body)))
	return nil
}
