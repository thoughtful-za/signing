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
	SendWhatsAppSecurityAlert(ctx context.Context, phone, businessName, summary, alertID, imageURL string) error
	SendWhatsAppSession(ctx context.Context, phone, text string) error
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

func (m *Memory) SendWhatsAppSecurityAlert(_ context.Context, phone, businessName, summary, alertID, imageURL string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.Messages = append(m.Messages, Message{
		Channel: "whatsapp-security", To: phone, Subject: businessName, Body: summary, Code: alertID + "|" + imageURL,
	})
	return nil
}

func (m *Memory) SendWhatsAppSession(_ context.Context, phone, text string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.Messages = append(m.Messages, Message{Channel: "whatsapp-session", To: phone, Body: text})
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
	SES               *ses.Client
	From              string
	RespondToken      string
	RespondChannelID  string
	RespondTemplate   string
	HTTP              *http.Client
	Fallback          *Memory
	LookupContactName func(ctx context.Context, phone string) (string, error)
}

func (p *Production) client() *http.Client {
	if p.HTTP != nil {
		return p.HTTP
	}
	return &http.Client{Timeout: 12 * time.Second}
}

func (p *Production) SendEmailOTP(ctx context.Context, email, code string) error {
	subject := "Your Signing.co.za verification code"
	body := fmt.Sprintf("Your Signing.co.za verification code is %s. It expires in 4 hours.", code)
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

const (
	msgWhatsAppOurSide   = "We could not send your WhatsApp code right now because of a problem on our side. Please try again in a moment."
	msgWhatsAppBadNumber = "We could not deliver a WhatsApp code to that number. Please check the phone number and try again."
	msgWhatsAppNoWA      = "That number does not appear to be able to receive WhatsApp messages. Please check the number or use a different WhatsApp number."
)

func respondUserMessage(status int, detail string) string {
	d := strings.ToLower(detail)
	switch {
	case status == 401 || status == 403:
		return "WhatsApp delivery is not available right now. Please try again later or contact support."
	case status == 429:
		return "Too many WhatsApp codes were requested. Please wait a minute and try again."
	case strings.Contains(d, "contact not found"):
		// The number is fine; the contact is missing on our Respond.io workspace.
		return msgWhatsAppOurSide
	case strings.Contains(d, "undeliverable") || strings.Contains(d, "not a whatsapp") || strings.Contains(d, "not on whatsapp") || strings.Contains(d, "not registered"):
		return msgWhatsAppNoWA
	case strings.Contains(d, "invalid phone") || strings.Contains(d, "phone number is invalid") || strings.Contains(d, "phone is invalid") || strings.Contains(d, "not a valid phone"):
		return msgWhatsAppBadNumber
	case status == 449:
		return "WhatsApp is still preparing this contact. Please try again in a minute."
	default:
		return msgWhatsAppOurSide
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

// SendWhatsAppSecurityAlert sends the security_unusual_document_alert template (en_GB)
// with an image header. Tests never call this against the live API.
func (p *Production) SendWhatsAppSecurityAlert(ctx context.Context, phone, businessName, summary, alertID, imageURL string) error {
	if p.RespondToken == "" {
		if p.Fallback != nil {
			return p.Fallback.SendWhatsAppSecurityAlert(ctx, phone, businessName, summary, alertID, imageURL)
		}
		return nil
	}
	if strings.TrimSpace(imageURL) == "" {
		imageURL = "https://signing.co.za/whatsapp/security-alert.jpg"
	}
	summary = strings.ReplaceAll(strings.ReplaceAll(summary, "\n", " "), "\r", " ")
	payload := map[string]any{
		"channelId": respondChannelID(p.RespondChannelID),
		"message": map[string]any{
			"type": "whatsapp_template",
			"template": map[string]any{
				"name":         "security_unusual_document_alert",
				"languageCode": "en_GB",
				"components": []map[string]any{
					{
						"type":   "header",
						"format": "image",
						"parameters": []map[string]any{{
							"type":  "image",
							"image": map[string]string{"link": imageURL},
						}},
					},
					{
						"type": "body",
						"parameters": []map[string]string{
							{"type": "text", "text": businessName},
							{"type": "text", "text": summary},
						},
					},
					{
						"type": "buttons",
						"buttons": []map[string]any{
							{"type": "quick_reply", "text": "Show details"},
							{
								"type":       "url",
								"text":       "Open alert",
								"url":        "https://signing.co.za/app/{{1}}",
								"parameters": []map[string]string{{"type": "text", "text": "alerts/" + alertID}},
							},
						},
					},
				},
			},
		},
	}
	return p.postRespond(ctx, phone, payload)
}

func (p *Production) SendWhatsAppSession(ctx context.Context, phone, text string) error {
	return p.SendWhatsAppAlert(ctx, phone, text)
}

func maskPhone(phone string) string {
	if len(phone) <= 6 {
		return "***"
	}
	return phone[:4] + strings.Repeat("*", len(phone)-6) + phone[len(phone)-2:]
}

// respondContactURL builds a Respond.io contact URL for phone:+E164.
func respondContactURL(phone, suffix string) (string, error) {
	msgURL, err := respondContactMessageURL(phone)
	if err != nil {
		return "", err
	}
	return strings.TrimSuffix(msgURL, "/message") + suffix, nil
}

func (p *Production) respondRequest(ctx context.Context, method, endpoint string, body []byte) (int, string, error) {
	var rd io.Reader
	if body != nil {
		rd = bytes.NewReader(body)
	}
	req, err := http.NewRequestWithContext(ctx, method, endpoint, rd)
	if err != nil {
		return 0, "", err
	}
	req.Header.Set("Authorization", "Bearer "+p.RespondToken)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	res, err := p.client().Do(req)
	if err != nil {
		return 0, "", err
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(res.Body, 2048))
	return res.StatusCode, string(b), nil
}

// ensureRespondContact makes sure the phone exists as a Respond.io contact.
// Respond.io's send endpoint answers 404 "Contact not found!" for a phone that
// has never been a contact, so a first-time signup number must be created first.
// It returns created=true when the contact did not exist before.
func (p *Production) ensureRespondContact(ctx context.Context, phone string) (bool, error) {
	getURL, err := respondContactURL(phone, "")
	if err != nil {
		return false, err
	}
	status, body, err := p.getRespondContact(ctx, getURL)
	if err != nil {
		log.Printf("whatsapp contact lookup for %s failed before a response: %v", maskPhone(phone), err)
		return false, &RespondError{Detail: err.Error(), Message: "We could not reach WhatsApp right now. Please try again in a moment."}
	}
	if status < 300 {
		p.renameGenericRespondContact(ctx, phone, getURL, body)
		return false, nil
	}
	if status != 404 {
		log.Printf("whatsapp contact lookup for %s failed: respond.io status %d: %s", maskPhone(phone), status, strings.TrimSpace(body))
		return false, &RespondError{Status: status, Detail: body, Message: withRef(respondUserMessage(status, body), "W1")}
	}
	ident := strings.TrimPrefix(getURL, "https://api.respond.io/v2/contact/")
	// Respond.io rejects a new contact without a first name: 403 {"code":403,"message":"First Name: Cannot be empty"}.
	first, last := p.contactName(ctx, phone)
	contact := map[string]any{"firstName": genericRespondName, "phone": normalizeRespondPhone(phone)}
	if first != "" {
		contact["firstName"] = first
		if last != "" {
			contact["lastName"] = last
		}
	}
	createBody, _ := json.Marshal(contact)
	status, body, err = p.respondRequest(ctx, http.MethodPost, "https://api.respond.io/v2/contact/create_or_update/"+ident, createBody)
	if err != nil {
		log.Printf("whatsapp contact create for %s failed before a response: %v", maskPhone(phone), err)
		return false, &RespondError{Detail: err.Error(), Message: "We could not reach WhatsApp right now. Please try again in a moment."}
	}
	if status >= 300 {
		log.Printf("whatsapp contact create for %s failed: respond.io status %d: %s", maskPhone(phone), status, strings.TrimSpace(body))
		return false, &RespondError{Status: status, Detail: body, Message: withRef(respondUserMessage(status, body), "W2")}
	}
	log.Printf("whatsapp contact created for %s", maskPhone(phone))
	return true, nil
}

func normalizeRespondPhone(phone string) string {
	p := strings.TrimSpace(phone)
	if !strings.HasPrefix(p, "+") {
		p = "+" + p
	}
	return p
}

// withRef appends a neutral step reference so a failure can be located from the
// message the user sees: W1 contact lookup, W2 contact create, W3 message send.
func withRef(msg, ref string) string {
	return msg + " (ref " + ref + ")"
}

func isContactNotFound(status int, body string) bool {
	return status == 404 && strings.Contains(strings.ToLower(body), "contact not found")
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
	created, err := p.ensureRespondContact(ctx, phone)
	if err != nil {
		return err
	}
	// A freshly created contact can take a few seconds to become visible to the
	// send endpoint (Respond.io documents 404 "Contact not found!" meanwhile).
	waits := []time.Duration{0, 1500 * time.Millisecond, 3 * time.Second, 5 * time.Second}
	if !created {
		waits = waits[:2]
	}
	var status int
	var body string
	for i, w := range waits {
		if w > 0 {
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(w):
			}
		}
		status, body, err = p.respondRequest(ctx, http.MethodPost, endpoint, b)
		if err != nil {
			log.Printf("whatsapp send to %s failed before a response: %v", maskPhone(phone), err)
			return &RespondError{Detail: err.Error(), Message: "We could not reach WhatsApp right now. Please try again in a moment."}
		}
		if !isContactNotFound(status, body) {
			break
		}
		log.Printf("whatsapp send to %s: contact not visible yet (attempt %d)", maskPhone(phone), i+1)
	}
	if status >= 300 {
		log.Printf("whatsapp send to %s failed: respond.io status %d: %s", maskPhone(phone), status, strings.TrimSpace(body))
		return &RespondError{Status: status, Detail: body, Message: withRef(respondUserMessage(status, body), "W3")}
	}
	log.Printf("whatsapp send to %s accepted: respond.io status %d: %s", maskPhone(phone), status, strings.TrimSpace(body))
	return nil
}
