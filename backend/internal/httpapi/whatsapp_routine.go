package httpapi

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/thoughtful-za/signing/internal/store"
)

const routineForwardTimeout = 1200 * time.Millisecond

var routineForwardURL = "https://api2.cursor.sh/automations/webhook/ab04a04a-b91c-5af4-9845-3078696c5cf2"

var routineHTTPClient = &http.Client{
	Timeout: routineForwardTimeout,
	CheckRedirect: func(req *http.Request, via []*http.Request) error {
		return http.ErrUseLastResponse
	},
}

// sendRoutineForward signs and sends one message. It never logs message content.
func sendRoutineForward(ctx context.Context, m store.WhatsAppMessage, test bool, deadline time.Time) (status int) {
	defer func() {
		if rec := recover(); rec != nil {
			log.Printf("whatsapp routine forward panicked for message %q", m.MessageID)
			status = 0
		}
	}()
	if !test && m.ChannelID != whatsappInboxChannel {
		return 0
	}
	secret := strings.TrimSpace(os.Getenv("ROUTINE_FORWARD_SECRET"))
	if secret == "" {
		log.Printf("whatsapp routine forward skipped for message %q: ROUTINE_FORWARD_SECRET is not set", m.MessageID)
		return 0
	}
	attachments := m.Attachments
	if attachments == nil {
		attachments = []string{}
	}
	phone := store.NormalizeSignerPhone(m.Phone)
	if phone == "" {
		phone = m.Phone
	}
	body, err := json.Marshal(map[string]any{
		"source":      "signing-whatsapp",
		"messageId":   m.MessageID,
		"time":        m.Timestamp.UTC().Format(time.RFC3339Nano),
		"senderName":  m.Name,
		"phone":       phone,
		"text":        m.Text,
		"attachments": attachments,
		"test":        test,
	})
	if err != nil {
		log.Printf("whatsapp routine forward could not encode message %q", m.MessageID)
		return 0
	}
	limit := time.Now().Add(routineForwardTimeout)
	if !deadline.IsZero() && deadline.Before(limit) {
		limit = deadline
	}
	fctx, cancel := context.WithDeadline(context.WithoutCancel(ctx), limit)
	defer cancel()
	ts := strconv.FormatInt(time.Now().Unix(), 10)
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(ts + "."))
	mac.Write(body)
	req, err := http.NewRequestWithContext(fctx, http.MethodPost, routineForwardURL, bytes.NewReader(body))
	if err != nil {
		log.Printf("whatsapp routine forward could not create request for message %q", m.MessageID)
		return 0
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "signing-whatsapp/1.0")
	req.Header.Set("X-Signing-Signature", "t="+ts+",v1="+hex.EncodeToString(mac.Sum(nil)))
	res, err := routineHTTPClient.Do(req)
	if err != nil {
		reason := fmt.Sprintf("%T", err)
		if errors.Is(err, context.DeadlineExceeded) || fctx.Err() != nil {
			reason = "timeout"
		} else if inner := errors.Unwrap(err); inner != nil {
			reason = inner.Error()
		}
		log.Printf("whatsapp routine forward failed for message %q: %s", m.MessageID, reason)
		return 0
	}
	defer res.Body.Close()
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		log.Printf("whatsapp routine forward failed for message %q: HTTP %d", m.MessageID, res.StatusCode)
	} else {
		log.Printf("whatsapp routine forward sent for message %q: HTTP %d test=%t", m.MessageID, res.StatusCode, test)
	}
	return res.StatusCode
}

// forwardRecoveredWhatsApp notifies the routine about messages first stored by
// a rescan, within one shared time limit.
func forwardRecoveredWhatsApp(ctx context.Context, messages []store.WhatsAppMessage) {
	if len(messages) == 0 {
		return
	}
	deadline := time.Now().Add(routineForwardTimeout)
	sem := make(chan struct{}, 10)
	var wg sync.WaitGroup
	for _, item := range messages {
		m := item
		wg.Add(1)
		go func() {
			defer wg.Done()
			timer := time.NewTimer(time.Until(deadline))
			defer timer.Stop()
			select {
			case sem <- struct{}{}:
				defer func() { <-sem }()
			case <-timer.C:
				log.Printf("whatsapp routine forward failed for recovered message %q: timeout", m.MessageID)
				return
			}
			if !time.Now().Before(deadline) {
				log.Printf("whatsapp routine forward failed for recovered message %q: timeout", m.MessageID)
				return
			}
			sendRoutineForward(ctx, m, false, deadline)
		}()
	}
	wg.Wait()
}

// handleWhatsAppRoutineTest sends a fixed test notification using the deployed
// configuration. It does not store or send a WhatsApp message.
func (s *Server) handleWhatsAppRoutineTest(w http.ResponseWriter, r *http.Request) {
	raw, err := io.ReadAll(io.LimitReader(r.Body, 1025))
	if err != nil || len(raw) > 1024 {
		writeErr(w, 400, "invalid request")
		return
	}
	if !s.authenticateWhatsAppInbox(w, r, raw) {
		return
	}
	now := time.Now().UTC()
	m := store.WhatsAppMessage{
		MessageID:   "test-" + strconv.FormatInt(now.UnixNano(), 10),
		ChannelID:   whatsappInboxChannel,
		Phone:       "+27766666699",
		Name:        "Signing.co.za test",
		Text:        "SIGNING ROUTINE TEST",
		Attachments: []string{},
		Timestamp:   now,
	}
	start := time.Now()
	status := sendRoutineForward(r.Context(), m, true, time.Time{})
	writeJSON(w, 200, map[string]any{"status": status, "durationMs": time.Since(start).Milliseconds()})
}
