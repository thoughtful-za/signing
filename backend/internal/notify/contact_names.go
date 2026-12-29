package notify

import (
	"context"
	"encoding/json"
	"io"
	"log"
	"net/http"
	"strings"
	"time"
	"unicode"
)

const genericRespondName = "Signing.co.za user"

type contactNameKey struct{}
type contactNameHint struct {
	phone string
	name  string
}

func contactDigits(p string) string {
	var b strings.Builder
	for _, r := range p {
		if unicode.IsDigit(r) {
			b.WriteRune(r)
		}
	}
	d := b.String()
	if len(d) == 10 && strings.HasPrefix(d, "0") {
		return "27" + d[1:]
	}
	return strings.TrimPrefix(d, "00")
}

// WithContactName supplies a name the caller already knows for this phone.
func WithContactName(ctx context.Context, phone, name string) context.Context {
	return context.WithValue(ctx, contactNameKey{}, contactNameHint{phone: contactDigits(phone), name: strings.Join(strings.Fields(name), " ")})
}

func (p *Production) contactName(ctx context.Context, phone string) (first, last string) {
	name := ""
	if p.LookupContactName != nil {
		lctx, cancel := context.WithTimeout(ctx, 3*time.Second)
		found, err := p.LookupContactName(lctx, phone)
		cancel()
		if err != nil {
			log.Printf("whatsapp contact name lookup for %s failed", maskPhone(phone))
		} else {
			name = found
		}
	}
	if name == "" {
		if h, ok := ctx.Value(contactNameKey{}).(contactNameHint); ok && h.phone != "" && h.phone == contactDigits(phone) {
			name = h.name
		}
	}
	return SplitContactName(name)
}

// SplitContactName splits a full name into first and last name. Company names
// stay together in the first-name field.
func SplitContactName(name string) (string, string) {
	name = strings.Join(strings.Fields(name), " ")
	if name == "" || strings.EqualFold(name, genericRespondName) {
		return "", ""
	}
	// Keep comma-separated business names intact rather than guessing.
	if strings.Contains(name, ",") {
		return name, ""
	}
	if looksLikeCompany(name) {
		return name, ""
	}
	first, last, _ := strings.Cut(name, " ")
	return first, strings.TrimSpace(last)
}

func looksLikeCompany(name string) bool {
	words := strings.FieldsFunc(strings.ToLower(name), func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r)
	})
	for _, w := range words {
		switch w {
		case "pty", "ltd", "llc", "inc", "cc", "npc", "corp", "company", "holdings", "enterprises":
			return true
		}
	}
	return false
}

func isGenericRespondContact(first, last string) bool {
	return strings.EqualFold(strings.TrimSpace(first), genericRespondName) && strings.TrimSpace(last) == ""
}

// getRespondContact reads the whole contact. Other Respond.io responses are
// kept short, but a contact can exceed that limit.
func (p *Production) getRespondContact(ctx context.Context, getURL string) (int, string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, getURL, nil)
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
	b, err := io.ReadAll(io.LimitReader(res.Body, 256<<10))
	if err != nil {
		// Preserve the previous behaviour for successful status codes unless
		// the body is needed; an unreadable body simply skips renaming.
		if res.StatusCode < 300 {
			return res.StatusCode, "", nil
		}
	}
	return res.StatusCode, string(b), nil
}

// renameGenericRespondContact replaces only the generic name. A failed rename
// never prevents the message from being sent.
func (p *Production) renameGenericRespondContact(ctx context.Context, phone, getURL, body string) {
	var c struct {
		FirstName string `json:"firstName"`
		LastName  string `json:"lastName"`
	}
	if json.Unmarshal([]byte(body), &c) != nil || !isGenericRespondContact(c.FirstName, c.LastName) {
		return
	}
	first, last := p.contactName(ctx, phone)
	if first == "" {
		return
	}
	update := map[string]any{"firstName": first}
	if last != "" {
		update["lastName"] = last
	}
	b, _ := json.Marshal(update)
	status, _, err := p.respondRequest(ctx, http.MethodPut, getURL, b)
	if err != nil || status >= 300 {
		log.Printf("whatsapp contact rename for %s failed: respond.io status %d", maskPhone(phone), status)
		return
	}
	log.Printf("whatsapp contact renamed for %s", maskPhone(phone))
}

// SyncRespondContactName updates an existing contact that still has the
// generic name. It does not create a contact and does not send a message.
func (p *Production) SyncRespondContactName(ctx context.Context, phone string) {
	if p.RespondToken == "" || strings.TrimSpace(phone) == "" {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	getURL, err := respondContactURL(phone, "")
	if err != nil {
		return
	}
	status, body, err := p.getRespondContact(ctx, getURL)
	if err != nil || status >= 300 {
		return
	}
	p.renameGenericRespondContact(ctx, phone, getURL, body)
}
