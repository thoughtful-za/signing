package httpapi

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/thoughtful-za/signing/internal/store"
)

func waTestSig(secret, ts string, raw []byte) string {
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(ts + "."))
	mac.Write(raw)
	return "t=" + ts + ",v1=" + hex.EncodeToString(mac.Sum(nil))
}

func waTestPayload(id any, channel int, inner map[string]any) []byte {
	b, _ := json.Marshal(map[string]any{
		"event_type": "message.received",
		"contact":    map[string]any{"id": 42, "firstName": "Test", "lastName": "Reporter", "phone": "+27717772233", "profilePic": "https://example.com/profile.jpg"},
		"message":    map[string]any{"messageId": id, "channelId": channel, "traffic": "incoming", "timestamp": time.Now().UnixMilli(), "message": inner},
		"channel":    map[string]any{"id": channel},
	})
	return b
}

func waTestSend(t *testing.T, h *harness, raw []byte, headers map[string]string) (int, string) {
	t.Helper()
	req, _ := http.NewRequest("POST", h.srv.URL+"/api/v1/hooks/respond", bytes.NewReader(raw))
	req.Header.Set("Content-Type", "application/json")
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	res, err := h.client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(res.Body)
	return res.StatusCode, string(b)
}

func waTestForward(t *testing.T, h *harness, raw []byte) (int, string) {
	ts := strconv.FormatInt(time.Now().Unix(), 10)
	return waTestSend(t, h, raw, map[string]string{"X-Res-Signature": waTestSig("forward-test", ts, raw)})
}

func waTestInbox(t *testing.T, h *harness, method, path, query string, body []byte, token string) (int, map[string]any) {
	t.Helper()
	target := "/api" + path
	if query != "" {
		target += "?" + query
	}
	req, _ := http.NewRequest(method, h.srv.URL+target, bytes.NewReader(body))
	if token != "" {
		ts := strconv.FormatInt(time.Now().Unix(), 10)
		sum := sha256.Sum256(body)
		canonical := strings.Join([]string{"signing-whatsapp-inbox-v1", ts, method, path, query, hex.EncodeToString(sum[:])}, string(byte(10)))
		mac := hmac.New(sha256.New, []byte(token))
		mac.Write([]byte(canonical))
		req.Header.Set("X-Signing-Inbox-Signature", "t="+ts+",v1="+hex.EncodeToString(mac.Sum(nil)))
	}
	res, err := h.client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(res.Body)
	var out map[string]any
	_ = json.Unmarshal(b, &out)
	if token != "" && res.StatusCode == 200 && res.Header.Get("Cache-Control") != "no-store" {
		t.Fatal("inbox response must not be cached")
	}
	return res.StatusCode, out
}

func TestWhatsAppRelayStoresAndDeduplicates(t *testing.T) {
	h := newHarness(t)
	t.Setenv("RES_FORWARD_SECRET", "forward-test")
	raw := waTestPayload(int64(1798156121320010), 590854, map[string]any{"type": "text", "text": "The editor lost my changes"})
	if st, b := waTestForward(t, h, raw); st != 200 || !strings.Contains(b, "true") {
		t.Fatalf("store %d %s", st, b)
	}
	if st, b := waTestForward(t, h, raw); st != 200 || !strings.Contains(b, "duplicate") {
		t.Fatalf("duplicate %d %s", st, b)
	}
	att := waTestPayload(int64(1798156121320011), 590854, map[string]any{
		"type": "attachment", "caption": "Screenshot",
		"attachment": map[string]any{"type": "image", "url": "https://example.com/shot.png", "fileName": "shot.png"},
	})
	if st, b := waTestForward(t, h, att); st != 200 {
		t.Fatalf("attachment %d %s", st, b)
	}
	other := waTestPayload(3, 585294, map[string]any{"type": "text", "text": "Another channel"})
	if st, b := waTestForward(t, h, other); st != 200 || !strings.Contains(b, "ignored") {
		t.Fatalf("other channel %d %s", st, b)
	}
	outgoing := bytes.Replace(waTestPayload(4, 590854, map[string]any{"type": "text", "text": "Outgoing"}), []byte("\"incoming\""), []byte("\"outgoing\""), 1)
	if st, _ := waTestForward(t, h, outgoing); st != 200 {
		t.Fatalf("outgoing %d", st)
	}
	list, _ := h.store.ListWhatsAppMessages(context.Background())
	if len(list) != 2 {
		t.Fatalf("stored %d messages: %+v", len(list), list)
	}
	got := map[string]store.WhatsAppMessage{}
	for _, m := range list {
		got[m.MessageID] = m
	}
	m := got["1798156121320010"]
	if m.Phone != "+27717772233" || m.Name != "Test Reporter" || m.Text != "The editor lost my changes" || m.Timestamp.IsZero() {
		t.Fatalf("message %+v", m)
	}
	a := got["1798156121320011"]
	if len(a.Attachments) != 1 || a.Attachments[0] != "https://example.com/shot.png" || a.Text != "Screenshot" {
		t.Fatalf("attachment %+v", a)
	}
}

func TestWhatsAppRelayRejectsInvalidSignatures(t *testing.T) {
	h := newHarness(t)
	raw := waTestPayload(1, 590854, map[string]any{"type": "text", "text": "Hello"})
	now := strconv.FormatInt(time.Now().Unix(), 10)
	old := strconv.FormatInt(time.Now().Add(-6*time.Minute).Unix(), 10)
	future := strconv.FormatInt(time.Now().Add(6*time.Minute).Unix(), 10)

	t.Setenv("RES_FORWARD_SECRET", "")
	if st, _ := waTestSend(t, h, raw, map[string]string{"X-Res-Signature": waTestSig("forward-test", now, raw)}); st != 401 {
		t.Fatalf("unset secret %d", st)
	}
	t.Setenv("RES_FORWARD_SECRET", "forward-test")
	h.app.Cfg.RespondWebhookKey = "legacy"
	legacy := hmac.New(sha256.New, []byte("legacy"))
	legacy.Write(raw)
	legacySig := base64.StdEncoding.EncodeToString(legacy.Sum(nil))
	cases := []map[string]string{
		{},
		{"X-Res-Signature": waTestSig("wrong", now, raw)},
		{"X-Res-Signature": waTestSig("forward-test", old, raw)},
		{"X-Res-Signature": waTestSig("forward-test", future, raw)},
		{"X-Res-Signature": waTestSig("forward-test", now, []byte("changed"))},
		{"X-Res-Signature": "garbage"},
		{"X-Res-Signature": ""},
		// An invalid relay signature must not fall back to the other scheme.
		{"X-Res-Signature": "t=" + now + ",v1=00", "X-Webhook-Signature": legacySig},
	}
	for i, c := range cases {
		if st, b := waTestSend(t, h, raw, c); st != 401 {
			t.Fatalf("case %d: %d %s", i, st, b)
		}
	}
	list, _ := h.store.ListWhatsAppMessages(context.Background())
	if len(list) != 0 {
		t.Fatal("rejected requests stored messages")
	}
}

func TestWhatsAppRelayPreservesSecurityReplies(t *testing.T) {
	h := newHarness(t)
	t.Setenv("RES_FORWARD_SECRET", "forward-test")
	biz, _ := h.readyAdmin()
	ctx := context.Background()
	phone := "+27717772233"
	if err := h.store.PutSecurityAlert(ctx, store.SecurityAlert{ID: "alert1", BusinessID: biz, Summary: "Unusual lease", WhatsAppSent: []string{phone}}); err != nil {
		t.Fatal(err)
	}
	if err := h.store.PutSecurityPing(ctx, store.SecurityPing{Phone: phone, AlertIDs: []string{"alert1"}, SentAt: time.Now()}); err != nil {
		t.Fatal(err)
	}
	h.app.Cfg.SecurityWhatsApp = true
	h.app.Security = nil
	raw := waTestPayload(10, 590854, map[string]any{"type": "text", "text": "Show details"})
	for i := 0; i < 2; i++ {
		if st, b := waTestForward(t, h, raw); st != 200 {
			t.Fatalf("forward %d %s", st, b)
		}
	}
	count := 0
	for _, m := range h.notify.Messages {
		if m.Channel == "whatsapp-session" {
			count++
		}
	}
	if count != 1 {
		t.Fatalf("security replies %d, want 1", count)
	}
}

func TestWhatsAppInboxReadAndRescan(t *testing.T) {
	h := newHarness(t)
	t.Setenv("RES_FORWARD_SECRET", "forward-test")
	h.app.Cfg.RespondToken = "read-test-token"
	h.readyAdmin()
	path := "/v1/internal/whatsapp-inbox"

	raw := waTestPayload(20, 590854, map[string]any{"type": "text", "text": "First"})
	ts := strconv.FormatInt(time.Now().Unix(), 10)
	st, b := waTestSend(t, h, raw, map[string]string{
		"X-Res-Signature":        waTestSig("forward-test", ts, raw),
		"X-Forward-Missed-Since": time.Now().Add(-time.Hour).UTC().Format(time.RFC3339),
		"X-Forward-Missed-Count": "2",
	})
	if st != 200 {
		t.Fatalf("forward %d %s", st, b)
	}
	// A signed-in business admin still cannot read the platform inbox.
	if st, _ := waTestInbox(t, h, "GET", path, "", nil, ""); st != 401 {
		t.Fatalf("unauthenticated read %d", st)
	}
	if st, _ := waTestInbox(t, h, "GET", path, "", nil, "wrong"); st != 401 {
		t.Fatalf("wrong token read %d", st)
	}
	st, out := waTestInbox(t, h, "GET", path, "", nil, "read-test-token")
	if st != 200 {
		t.Fatalf("read %d %v", st, out)
	}
	missed, _ := out["missed"].([]any)
	if len(missed) != 1 {
		t.Fatalf("missed %v", out)
	}
	missedID := missed[0].(map[string]any)["id"].(string)

	second := waTestPayload(21, 590854, map[string]any{"type": "text", "text": "Recovered"})
	body, _ := json.Marshal(map[string]any{"messages": []json.RawMessage{raw, second}, "resolve": []string{missedID}})
	importPath := path + "/import"
	if st, _ := waTestInbox(t, h, "POST", importPath, "", body, "wrong"); st != 401 {
		t.Fatalf("wrong import %d", st)
	}
	st, out = waTestInbox(t, h, "POST", importPath, "", body, "read-test-token")
	if st != 200 || out["created"] != float64(1) || out["duplicates"] != float64(1) {
		t.Fatalf("import %d %v", st, out)
	}
	other, _ := json.Marshal(map[string]any{"messages": []json.RawMessage{waTestPayload(22, 585294, map[string]any{"type": "text", "text": "Other"})}})
	if st, _ := waTestInbox(t, h, "POST", importPath, "", other, "read-test-token"); st != 400 {
		t.Fatalf("other channel import %d", st)
	}

	st, out = waTestInbox(t, h, "GET", path, "limit=1", nil, "read-test-token")
	if st != 200 || len(out["messages"].([]any)) != 1 || out["next"] == "" || len(out["missed"].([]any)) != 0 {
		t.Fatalf("page 1 %d %v", st, out)
	}
	st, out2 := waTestInbox(t, h, "GET", path, "cursor="+out["next"].(string)+"&limit=1", nil, "read-test-token")
	if st != 200 || len(out2["messages"].([]any)) != 1 {
		t.Fatalf("page 2 %d %v", st, out2)
	}
	future := fmt.Sprint(time.Now().Add(time.Hour).Unix())
	st, out = waTestInbox(t, h, "GET", path, "since="+future, nil, "read-test-token")
	if st != 200 || len(out["messages"].([]any)) != 0 {
		t.Fatalf("since %d %v", st, out)
	}
}

func TestWhatsAppInboxDynamo(t *testing.T) {
	ctx := context.Background()
	d := store.NewFakeDynamo()
	m := store.WhatsAppMessage{MessageID: "1", ChannelID: 590854, Text: "Hi", Attachments: []string{}, Timestamp: time.Now().UTC()}
	if c, err := d.PutWhatsAppMessage(ctx, m); err != nil || !c {
		t.Fatalf("first %v %v", c, err)
	}
	m.Attachments = []string{"https://example.com/a.png"}
	if c, err := d.PutWhatsAppMessage(ctx, m); err != nil || c {
		t.Fatalf("duplicate %v %v", c, err)
	}
	list, err := d.ListWhatsAppMessages(ctx)
	if err != nil || len(list) != 1 || len(list[0].Attachments) != 1 {
		t.Fatalf("list %+v %v", list, err)
	}

	h := newHarness(t)
	t.Setenv("RES_FORWARD_SECRET", "forward-test")
	// Report a storage failure so the relay records a missed forward.
	fake := store.NewFakeDynamoClient()
	fake.Fail = func(op, pk string) error {
		if op == "PutItem" {
			return errors.New("throttled")
		}
		return nil
	}
	h.app.Store = store.NewDynamoWithClient(fake, "test-table")
	raw := waTestPayload(2, 590854, map[string]any{"type": "text", "text": "Hi"})
	req := httptest.NewRequest("POST", "/v1/hooks/respond", bytes.NewReader(raw))
	ts := strconv.FormatInt(time.Now().Unix(), 10)
	req.Header.Set("X-Res-Signature", waTestSig("forward-test", ts, raw))
	w := httptest.NewRecorder()
	h.app.handleRespondWebhook(w, req)
	if w.Code != 503 {
		t.Fatalf("storage failure %d %s", w.Code, w.Body.String())
	}
}
