package httpapi

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"math"
	"net/http"
	"net/url"
	"os"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/thoughtful-za/signing/internal/store"
)

const whatsappInboxChannel = 590854
const whatsappSignatureWindow = 5 * time.Minute

func parseForwardParts(header string) (string, []byte, bool) {
	var ts string
	var sig []byte
	seenT, seenV := false, false
	for _, part := range strings.Split(header, ",") {
		k, v, ok := strings.Cut(strings.TrimSpace(part), "=")
		if !ok {
			return "", nil, false
		}
		switch k {
		case "t":
			if seenT {
				return "", nil, false
			}
			seenT = true
			ts = v
		case "v1":
			if seenV {
				return "", nil, false
			}
			seenV = true
			b, err := hex.DecodeString(v)
			if err != nil || len(b) != sha256.Size {
				return "", nil, false
			}
			sig = b
		default:
			return "", nil, false
		}
	}
	n, err := strconv.ParseInt(ts, 10, 64)
	if !seenT || !seenV || err != nil || n <= 0 {
		return "", nil, false
	}
	now := time.Now().Unix()
	window := int64(whatsappSignatureWindow / time.Second)
	if n < now-window || n > now+window {
		return "", nil, false
	}
	return ts, sig, true
}

func checkTimedSignature(header, secret string, message func(string) []byte) bool {
	if secret == "" || header == "" {
		return false
	}
	ts, got, ok := parseForwardParts(header)
	if !ok {
		return false
	}
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write(message(ts))
	return hmac.Equal(mac.Sum(nil), got)
}

func forwardSecret() string {
	return strings.TrimSpace(os.Getenv("RES_FORWARD_SECRET"))
}

// verifyWhatsAppRequest accepts Mr Wise's signed relay. The original direct
// Respond.io signature remains supported only when its own secret is set.
func (s *Server) verifyWhatsAppRequest(r *http.Request, raw []byte) (bool, string) {
	if values, present := r.Header[http.CanonicalHeaderKey("X-Res-Signature")]; present {
		// API Gateway's adapter splits comma-separated headers into several values.
		ok := checkTimedSignature(strings.Join(values, ","), forwardSecret(), func(ts string) []byte {
			return append([]byte(ts+"."), raw...)
		})
		return ok, "relay"
	}
	return s.verifyRespondSignature(raw, r.Header.Get("X-Webhook-Signature")), "webhook"
}

type waObject map[string]any

func waObj(v any) waObject {
	switch x := v.(type) {
	case map[string]any:
		return waObject(x)
	case waObject:
		return x
	}
	return waObject{}
}

func waStr(v any) string {
	switch x := v.(type) {
	case string:
		return x
	case json.Number:
		return x.String()
	}
	return ""
}

func waFirst(values ...string) string {
	for _, v := range values {
		if v != "" {
			return v
		}
	}
	return ""
}

func waHash(b []byte) string {
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:])
}

func waTruncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return strings.ToValidUTF8(s[:n], "")
}

func waTime(v any) (time.Time, bool) {
	str := waStr(v)
	if str == "" {
		return time.Time{}, false
	}
	if f, err := strconv.ParseFloat(str, 64); err == nil {
		if f <= 0 || math.IsNaN(f) || math.IsInf(f, 0) {
			return time.Time{}, false
		}
		switch {
		case f >= 1e17:
			f /= 1e9
		case f >= 1e14:
			f /= 1e6
		case f >= 1e11:
			f /= 1e3
		}
		if f > 253402300799 {
			return time.Time{}, false
		}
		sec, frac := math.Modf(f)
		return time.Unix(int64(sec), int64(frac*1e9)).UTC(), true
	}
	t, err := time.Parse(time.RFC3339Nano, str)
	return t.UTC(), err == nil
}

func waDecode(raw []byte) (waObject, bool) {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var v map[string]any
	if err := dec.Decode(&v); err != nil || v == nil {
		return nil, false
	}
	if _, err := dec.Token(); err != io.EOF {
		return nil, false
	}
	return waObject(v), true
}

// parseWhatsAppMessage returns only inbound messages for Signing.co.za.
func parseWhatsAppMessage(p waObject, raw []byte, source string) (store.WhatsAppMessage, bool) {
	event := waStr(p["event_type"])
	if event != "" && event != "message.received" {
		return store.WhatsAppMessage{}, false
	}
	contact := waObj(p["contact"])
	msg := waObj(p["message"])
	inner := waObj(msg["message"])
	topChannel := waStr(waObj(p["channel"])["id"])
	msgChannel := waStr(msg["channelId"])
	want := strconv.Itoa(whatsappInboxChannel)
	if (topChannel != "" && topChannel != "0" && topChannel != want) ||
		(msgChannel != "" && msgChannel != "0" && msgChannel != want) {
		return store.WhatsAppMessage{}, false
	}
	if topChannel != want && msgChannel != want {
		return store.WhatsAppMessage{}, false
	}
	if traffic := waStr(msg["traffic"]); traffic != "" && traffic != "incoming" {
		return store.WhatsAppMessage{}, false
	}
	if len(msg) == 0 {
		return store.WhatsAppMessage{}, false
	}
	now := time.Now().UTC()
	id := waStr(msg["messageId"])
	if id == "" {
		id = "sha256-" + waHash(raw)
	}
	if len(id) > 256 {
		id = "sha256-" + waHash([]byte(id))
	}
	ts, ok := waTime(msg["timestamp"])
	if !ok {
		if statuses, isList := msg["status"].([]any); isList {
			for _, st := range statuses {
				if t, good := waTime(waObj(st)["timestamp"]); good && (!ok || t.Before(ts)) {
					ts, ok = t, true
				}
			}
		}
	}
	if !ok {
		// Respond.io message IDs are commonly Unix microseconds.
		if n, err := strconv.ParseInt(id, 10, 64); err == nil && n >= 1e15 && n < 1e17 {
			ts, ok = time.UnixMicro(n).UTC(), true
		}
	}
	if !ok {
		ts = now
	}

	typ := waStr(inner["type"])
	text := waFirst(
		waStr(inner["text"]),
		waStr(inner["caption"]),
		waStr(waObj(inner["attachment"])["caption"]),
		waStr(waObj(inner["attachment"])["description"]),
		waStr(inner["description"]),
		waStr(inner["title"]),
		waStr(inner["message"]),
	)
	if typ == "location" {
		text = waFirst(waStr(inner["address"]), fmt.Sprintf("%s, %s", waStr(inner["latitude"]), waStr(inner["longitude"])))
	}
	if typ == "email" {
		subject := waStr(inner["subject"])
		if subject != "" {
			text = strings.TrimSpace(subject + "\n" + text)
		}
	}

	attachments := []string{}
	add := func(v any) {
		var u string
		if s, isString := v.(string); isString {
			u = s
		} else {
			a := waObj(v)
			u = waFirst(waStr(a["url"]), waStr(a["link"]), waStr(a["fileUrl"]))
		}
		parsed, err := url.Parse(u)
		if err != nil || (parsed.Scheme != "https" && parsed.Scheme != "http") || parsed.Host == "" {
			return
		}
		for _, old := range attachments {
			if old == u {
				return
			}
		}
		if len(attachments) < 10 && len(u) <= 8192 {
			attachments = append(attachments, u)
		}
	}
	add(inner["attachment"])
	for _, key := range []string{"attachments", "files"} {
		if list, isList := inner[key].([]any); isList {
			for _, a := range list {
				add(a)
			}
		}
	}
	for _, key := range []string{"story", "image", "video", "audio", "document", "sticker", "file"} {
		if _, exists := inner[key]; exists {
			add(inner[key])
		}
	}

	var details json.RawMessage
	if typ != "" && typ != "text" {
		if b, err := json.Marshal(inner); err == nil && len(b) <= 16384 {
			details = b
		}
	}
	name := strings.TrimSpace(strings.TrimSpace(waStr(contact["firstName"])) + " " + strings.TrimSpace(waStr(contact["lastName"])))
	return store.WhatsAppMessage{
		MessageID:   id,
		ChannelID:   whatsappInboxChannel,
		ContactID:   waTruncate(waFirst(waStr(contact["id"]), waStr(msg["contactId"])), 256),
		Phone:       waTruncate(waStr(contact["phone"]), 64),
		Name:        waTruncate(name, 512),
		Type:        waTruncate(typ, 64),
		Text:        waTruncate(text, 32768),
		Attachments: attachments,
		Timestamp:   ts,
		ReceivedAt:  now,
		Source:      source,
		Details:     details,
	}, true
}

// recordWhatsAppMissed persists the relay's note about earlier failed forwards,
// because the operator reads this inbox through the API rather than Lambda logs.
func (s *Server) recordWhatsAppMissed(ctx context.Context, r *http.Request, inbox store.WhatsAppInbox) {
	sinceRaw := r.Header.Get("X-Forward-Missed-Since")
	countRaw := r.Header.Get("X-Forward-Missed-Count")
	if sinceRaw == "" && countRaw == "" {
		return
	}
	count, _ := strconv.Atoi(countRaw)
	since, ok := waTime(sinceRaw)
	if !ok {
		since = time.Now().UTC().Add(-24 * time.Hour)
	}
	log.Printf("whatsapp relay reported missed forwards: since=%s count=%d", since.UTC().Format(time.RFC3339), count)
	missed := store.WhatsAppMissed{
		ID:         waHash([]byte(since.UTC().Format(time.RFC3339Nano) + "#" + strconv.Itoa(count) + "#" + time.Now().UTC().Format(time.RFC3339Nano)))[:24],
		Since:      since.UTC(),
		Count:      count,
		RecordedAt: time.Now().UTC(),
	}
	if inbox != nil {
		if err := inbox.PutWhatsAppMissed(ctx, missed); err != nil {
			log.Printf("whatsapp relay missed-forward note could not be stored: %T", err)
		}
	}
}

func (s *Server) handleRespondWebhook(w http.ResponseWriter, r *http.Request) {
	start := time.Now()
	raw, err := io.ReadAll(io.LimitReader(r.Body, 1<<20))
	if err != nil {
		writeErr(w, 400, "invalid request")
		return
	}
	valid, source := s.verifyWhatsAppRequest(r, raw)
	if !valid {
		writeErr(w, 401, "invalid signature")
		return
	}

	ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), 1500*time.Millisecond)
	defer cancel()
	inbox, _ := s.Store.(store.WhatsAppInbox)
	if source == "relay" {
		s.recordWhatsAppMissed(ctx, r, inbox)
	}

	var created = true
	var stored *store.WhatsAppMessage
	var storeErr error
	if p, ok := waDecode(raw); ok {
		if msg, keep := parseWhatsAppMessage(p, raw, source); keep {
			stored = &msg
			if inbox == nil {
				storeErr = fmt.Errorf("whatsapp inbox unavailable")
			} else {
				created, storeErr = inbox.PutWhatsAppMessage(ctx, msg)
			}
		}
	}

	// Forward in parallel with the existing security handling. Lambda can freeze
	// after the response, so wait for the bounded request before returning.
	var routineDone chan struct{}
	if stored != nil && created && storeErr == nil {
		if strings.TrimSpace(os.Getenv("ROUTINE_FORWARD_SECRET")) != "" {
			routineDone = make(chan struct{})
			msg := *stored
			go func() {
				defer close(routineDone)
				sendRoutineForward(r.Context(), msg, false, start.Add(1800*time.Millisecond))
			}()
		} else {
			log.Printf("whatsapp routine forward skipped: ROUTINE_FORWARD_SECRET is not set")
		}
	}

	// Preserve the existing security-alert reply handling and its exact parsing.
	var payload struct {
		EventType string `json:"event_type"`
		Contact   struct {
			Phone string `json:"phone"`
		} `json:"contact"`
		Message struct {
			ChannelID int `json:"channelId"`
			Message   struct {
				Type string `json:"type"`
				Text string `json:"text"`
			} `json:"message"`
		} `json:"message"`
		Channel struct {
			ID int `json:"id"`
		} `json:"channel"`
	}
	unmarshalErr := json.Unmarshal(raw, &payload)
	channel := payload.Channel.ID
	if channel == 0 {
		channel = payload.Message.ChannelID
	}
	securityRelevant := unmarshalErr == nil && channel == whatsappInboxChannel &&
		(payload.EventType == "" || payload.EventType == "message.received")
	if securityRelevant && (created || storeErr != nil) {
		// The relay waits only 2 seconds. Store first, then hand the reply to
		// the existing security handler within the remaining time.
		secCtx, secCancel := context.WithDeadline(context.WithoutCancel(r.Context()), start.Add(1750*time.Millisecond))
		_ = s.securityService().HandleIncomingWhatsApp(secCtx, payload.Contact.Phone, payload.Message.Message.Text)
		secCancel()
	}
	if routineDone != nil {
		<-routineDone
	}
	if storeErr != nil {
		// A non-2xx makes the relay flag this as a missed forward, so a later
		// rescan can recover it.
		writeStorageErr(w, storeErr)
		return
	}
	if stored == nil && !securityRelevant {
		writeJSON(w, 200, map[string]string{"ok": "ignored"})
		return
	}
	if stored != nil && !created {
		writeJSON(w, 200, map[string]string{"ok": "duplicate"})
		return
	}
	writeJSON(w, 200, map[string]string{"ok": "true"})
}

// The operator already holds the Respond.io API token, which can read every
// message in the workspace. The same token signs requests to this private
// inbox API, so reading stored messages needs no extra Lambda configuration.
// Business admins and ordinary API keys are never allowed to read it.
func (s *Server) authenticateWhatsAppInbox(w http.ResponseWriter, r *http.Request, body []byte) bool {
	w.Header().Set("Cache-Control", "no-store")
	header := strings.Join(r.Header.Values("X-Signing-Inbox-Signature"), ",")
	path := r.URL.Path
	if strings.HasPrefix(path, "/api/") {
		path = strings.TrimPrefix(path, "/api")
	}
	ok := checkTimedSignature(header, s.Cfg.RespondToken, func(ts string) []byte {
		sum := sha256.Sum256(body)
		return []byte(strings.Join([]string{
			"signing-whatsapp-inbox-v1", ts, r.Method, path, r.URL.RawQuery, hex.EncodeToString(sum[:]),
		}, "\n"))
	})
	if !ok {
		writeErr(w, 401, "invalid signature")
		return false
	}
	return true
}

func waOrder(m store.WhatsAppMessage) string {
	return m.Timestamp.UTC().Format("20060102T150405.000000000") + "#" + m.MessageID
}

func (s *Server) handleListWhatsAppInbox(w http.ResponseWriter, r *http.Request) {
	if !s.authenticateWhatsAppInbox(w, r, nil) {
		return
	}
	inbox, ok := s.Store.(store.WhatsAppInbox)
	if !ok {
		writeErr(w, 503, "whatsapp inbox unavailable")
		return
	}
	q := r.URL.Query()
	var since time.Time
	if v := q.Get("since"); v != "" {
		t, good := waTime(v)
		if !good {
			writeErr(w, 400, "invalid since")
			return
		}
		since = t
	}
	limit := 100
	if v := q.Get("limit"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 || n > 500 {
			writeErr(w, 400, "limit must be between 1 and 500")
			return
		}
		limit = n
	}
	var cursor string
	if v := q.Get("cursor"); v != "" {
		b, err := base64.RawURLEncoding.DecodeString(v)
		if err != nil {
			writeErr(w, 400, "invalid cursor")
			return
		}
		cursor = string(b)
	}
	all, err := inbox.ListWhatsAppMessages(r.Context())
	if err != nil {
		writeStorageErr(w, err)
		return
	}
	sort.Slice(all, func(i, j int) bool { return waOrder(all[i]) > waOrder(all[j]) })
	out := []store.WhatsAppMessage{}
	size := 0
	next := ""
	for _, m := range all {
		if m.ChannelID != whatsappInboxChannel {
			continue
		}
		// Include messages stored late by a rescan only according to their own time.
		if !since.IsZero() && m.Timestamp.Before(since) {
			continue
		}
		key := waOrder(m)
		if cursor != "" && key >= cursor {
			continue
		}
		b, _ := json.Marshal(m)
		if len(out) >= limit || (len(out) > 0 && size+len(b) > 2<<20) {
			next = base64.RawURLEncoding.EncodeToString([]byte(waOrder(out[len(out)-1])))
			break
		}
		out = append(out, m)
		size += len(b)
	}
	missed, err := inbox.ListWhatsAppMissed(r.Context())
	if err != nil {
		writeStorageErr(w, err)
		return
	}
	pending := []store.WhatsAppMissed{}
	for _, m := range missed {
		if !m.Resolved {
			pending = append(pending, m)
		}
	}
	sort.Slice(pending, func(i, j int) bool { return pending[i].Since.Before(pending[j].Since) })
	writeJSON(w, 200, map[string]any{
		"messages": out, "next": next, "missed": pending,
		"relayConfigured": forwardSecret() != "",
	})
}

// handleImportWhatsAppInbox stores messages recovered from the Respond.io API.
// Recovered messages do not trigger security-alert replies.
func (s *Server) handleImportWhatsAppInbox(w http.ResponseWriter, r *http.Request) {
	raw, err := io.ReadAll(io.LimitReader(r.Body, (1<<20)+1))
	if err != nil || len(raw) > 1<<20 {
		writeErr(w, 400, "invalid request")
		return
	}
	if !s.authenticateWhatsAppInbox(w, r, raw) {
		return
	}
	inbox, ok := s.Store.(store.WhatsAppInbox)
	if !ok {
		writeErr(w, 503, "whatsapp inbox unavailable")
		return
	}
	var in struct {
		Messages []json.RawMessage `json:"messages"`
		Resolve  []string          `json:"resolve"`
	}
	if err := json.Unmarshal(raw, &in); err != nil || len(in.Messages) > 100 {
		writeErr(w, 400, "invalid request")
		return
	}
	msgs := make([]store.WhatsAppMessage, 0, len(in.Messages))
	for _, item := range in.Messages {
		p, good := waDecode(item)
		m, keep := parseWhatsAppMessage(p, item, "rescan")
		if !good || !keep {
			writeErr(w, 400, "only inbound messages for channel 590854 can be imported")
			return
		}
		msgs = append(msgs, m)
	}
	created, duplicates := 0, 0
	var recovered []store.WhatsAppMessage
	for _, m := range msgs {
		c, err := inbox.PutWhatsAppMessage(r.Context(), m)
		if err != nil {
			forwardRecoveredWhatsApp(r.Context(), recovered)
			writeStorageErr(w, err)
			return
		}
		if c {
			created++
			recovered = append(recovered, m)
		} else {
			duplicates++
		}
	}
	forwardRecoveredWhatsApp(r.Context(), recovered)
	if len(in.Resolve) > 0 {
		missed, err := inbox.ListWhatsAppMissed(r.Context())
		if err != nil {
			writeStorageErr(w, err)
			return
		}
		resolve := map[string]bool{}
		for _, id := range in.Resolve {
			resolve[id] = true
		}
		for _, m := range missed {
			if resolve[m.ID] && !m.Resolved {
				m.Resolved = true
				if err := inbox.PutWhatsAppMissed(r.Context(), m); err != nil {
					writeStorageErr(w, err)
					return
				}
			}
		}
	}
	writeJSON(w, 200, map[string]int{"created": created, "duplicates": duplicates})
}
