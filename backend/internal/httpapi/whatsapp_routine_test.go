package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/thoughtful-za/signing/internal/store"
)

func TestWhatsAppRoutineForward(t *testing.T) {
	h := newHarness(t)
	t.Setenv("RES_FORWARD_SECRET", "forward-test")
	t.Setenv("ROUTINE_FORWARD_SECRET", "routine-test-secret")
	h.app.Cfg.RespondToken = "read-test-token"

	var mu sync.Mutex
	var received []map[string]any
	mode := "ok"
	hook := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		mu.Lock()
		current := mode
		mu.Unlock()
		if r.Method != "POST" || !checkTimedSignature(r.Header.Get("X-Signing-Signature"), "routine-test-secret", func(ts string) []byte {
			return append([]byte(ts+"."), body...)
		}) {
			t.Errorf("invalid forwarded request or signature")
		}
		var p map[string]any
		if err := json.Unmarshal(body, &p); err != nil {
			t.Errorf("invalid JSON: %v", err)
		}
		mu.Lock()
		received = append(received, p)
		mu.Unlock()
		switch current {
		case "fail":
			w.WriteHeader(500)
		case "slow":
			select {
			case <-r.Context().Done():
			case <-time.After(3 * time.Second):
			}
		default:
			w.WriteHeader(200)
		}
	}))
	defer hook.Close()
	old := routineForwardURL
	routineForwardURL = hook.URL
	defer func() { routineForwardURL = old }()

	count := func(want int) {
		t.Helper()
		mu.Lock()
		defer mu.Unlock()
		if len(received) != want {
			t.Fatalf("forwarded %d messages, want %d: %+v", len(received), want, received)
		}
	}
	setMode := func(m string) {
		mu.Lock()
		mode = m
		mu.Unlock()
	}

	raw := waTestPayload(101, 590854, map[string]any{
		"type": "attachment", "caption": "Screenshot",
		"attachment": map[string]any{"type": "image", "url": "https://example.com/shot.png"},
	})
	raw = []byte(strings.ReplaceAll(string(raw), "+27717772233", "27717772233"))
	if st, b := waTestForward(t, h, raw); st != 200 {
		t.Fatalf("new message %d %s", st, b)
	}
	count(1)
	mu.Lock()
	got := received[0]
	mu.Unlock()
	when, _ := got["time"].(string)
	if _, err := time.Parse(time.RFC3339Nano, when); err != nil {
		t.Fatalf("time %q", when)
	}
	delete(got, "time")
	want := map[string]any{
		"source": "signing-whatsapp", "messageId": "101", "senderName": "Test Reporter",
		"phone": "+27717772233", "text": "Screenshot",
		"attachments": []any{"https://example.com/shot.png"}, "test": false,
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("payload %+v, want %+v", got, want)
	}

	if st, b := waTestForward(t, h, raw); st != 200 || !strings.Contains(b, "duplicate") {
		t.Fatalf("duplicate %d %s", st, b)
	}
	waTestForward(t, h, waTestPayload(102, 585294, map[string]any{"type": "text", "text": "Other"}))
	out := strings.ReplaceAll(string(waTestPayload(103, 590854, map[string]any{"type": "text", "text": "Out"})), "incoming", "outgoing")
	waTestForward(t, h, []byte(out))
	waTestSend(t, h, waTestPayload(104, 590854, map[string]any{"type": "text", "text": "Unsigned"}), nil)
	count(1)

	recovered := waTestPayload(105, 590854, map[string]any{"type": "text", "text": "Recovered"})
	imp, _ := json.Marshal(map[string]any{"messages": []json.RawMessage{raw, recovered}})
	if st, b := waTestInbox(t, h, "POST", "/v1/internal/whatsapp-inbox/import", "", imp, "read-test-token"); st != 200 {
		t.Fatalf("import %d %+v", st, b)
	}
	count(2)

	testPath := "/v1/internal/whatsapp-inbox/routine-test"
	if st, _ := waTestInbox(t, h, "POST", testPath, "", []byte("{}"), ""); st != 401 && st != 403 {
		t.Fatalf("unauthenticated test %d", st)
	}
	count(2)
	if st, b := waTestInbox(t, h, "POST", testPath, "", []byte("{}"), "read-test-token"); st != 200 || b["status"] != float64(200) {
		t.Fatalf("test notification %d %+v", st, b)
	}
	count(3)
	mu.Lock()
	last := received[2]
	mu.Unlock()
	if last["test"] != true || last["text"] != "SIGNING ROUTINE TEST" {
		t.Fatalf("test payload %+v", last)
	}

	setMode("fail")
	if st, b := waTestForward(t, h, waTestPayload(106, 590854, map[string]any{"type": "text", "text": "Failure"})); st != 200 {
		t.Fatalf("forward failure changed webhook response: %d %s", st, b)
	}
	count(4)

	setMode("slow")
	start := time.Now()
	if st, b := waTestForward(t, h, waTestPayload(107, 590854, map[string]any{"type": "text", "text": "Timeout"})); st != 200 {
		t.Fatalf("forward timeout changed webhook response: %d %s", st, b)
	}
	if elapsed := time.Since(start); elapsed > 1900*time.Millisecond {
		t.Fatalf("webhook took %s", elapsed)
	}
	count(5)
	list, err := h.store.ListWhatsAppMessages(context.Background())
	if err != nil || len(list) != 4 {
		t.Fatalf("stored %d messages, err %v", len(list), err)
	}

	setMode("ok")
	fake := store.NewFakeDynamoClient()
	fake.Fail = func(op, pk string) error {
		if op == "PutItem" {
			return errors.New("throttled")
		}
		return nil
	}
	h.app.Store = store.NewDynamoWithClient(fake, "test-table")
	bad := waTestPayload(108, 590854, map[string]any{"type": "text", "text": "Not stored"})
	req := httptest.NewRequest("POST", "/v1/hooks/respond", strings.NewReader(string(bad)))
	timestamp := strconv.FormatInt(time.Now().Unix(), 10)
	req.Header.Set("X-Res-Signature", waTestSig("forward-test", timestamp, bad))
	w := httptest.NewRecorder()
	h.app.handleRespondWebhook(w, req)
	if w.Code != 503 {
		t.Fatalf("storage failure %d %s", w.Code, w.Body.String())
	}
	count(5)
}
