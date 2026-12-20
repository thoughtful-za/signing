package notify

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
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
	m.Messages = append(m.Messages, Message{Channel: "email-otp", To: email, Code: code, Subject: "Your signing.co.za verification code"})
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
	body := fmt.Sprintf("Your signing.co.za verification code is %s. It expires in 5 minutes.", code)
	return p.SendEmail(ctx, email, "Your signing.co.za verification code", body)
}

func (p *Production) SendEmail(ctx context.Context, to, subject, body string) error {
	if p.SES == nil {
		if p.Fallback != nil {
			return p.Fallback.SendEmail(ctx, to, subject, body)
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
			Subject: &types.Content{Data: aws.String(subject)},
			Body:    &types.Body{Text: &types.Content{Data: aws.String(body)}},
		},
	})
	return err
}

func (p *Production) SendWhatsAppOTP(ctx context.Context, phone, code string) error {
	if p.RespondToken == "" {
		if p.Fallback != nil {
			return p.Fallback.SendWhatsAppOTP(ctx, phone, code)
		}
		return fmt.Errorf("Respond.io token is not configured")
	}
	payload := map[string]any{
		"channelId": p.RespondChannelID,
		"message": map[string]any{
			"type": "whatsapp_template",
			"template": map[string]any{
				"name": p.RespondTemplate,
				"languageCode": "en",
				"components": []map[string]any{
					{"type": "body", "parameters": []map[string]string{{"type": "text", "text": code}}},
				},
			},
		},
		"contact": map[string]string{"phone": phone},
	}
	return p.postRespond(ctx, payload)
}

func (p *Production) SendWhatsAppAlert(ctx context.Context, phone, summary string) error {
	if p.RespondToken == "" {
		if p.Fallback != nil {
			return p.Fallback.SendWhatsAppAlert(ctx, phone, summary)
		}
		return nil
	}
	payload := map[string]any{
		"channelId": p.RespondChannelID,
		"message":   map[string]any{"type": "text", "text": summary},
		"contact":   map[string]string{"phone": phone},
	}
	return p.postRespond(ctx, payload)
}

func (p *Production) postRespond(ctx context.Context, payload map[string]any) error {
	b, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "https://api.respond.io/v2/contact/message", bytes.NewReader(b))
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+p.RespondToken)
	req.Header.Set("Content-Type", "application/json")
	res, err := p.client().Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode >= 300 {
		body, _ := io.ReadAll(io.LimitReader(res.Body, 2048))
		return fmt.Errorf("respond.io status %d: %s", res.StatusCode, string(body))
	}
	return nil
}
