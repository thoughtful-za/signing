package httpapi

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/aws/aws-lambda-go/events"
	"github.com/awslabs/aws-lambda-go-api-proxy/httpadapter"
)

func TestWhatsAppSignaturesThroughLambdaAdapter(t *testing.T) {
	h := newHarness(t)
	t.Setenv("RES_FORWARD_SECRET", "forward-test")
	h.app.Cfg.RespondToken = "read-test-token"
	adapter := httpadapter.NewV2(h.app.Handler())
	ts := strconv.FormatInt(time.Now().Unix(), 10)

	send := func(method, path, body string, headers map[string]string) int {
		var ev events.APIGatewayV2HTTPRequest
		ev.RawPath = "/api" + path
		ev.Body = body
		ev.Headers = headers
		ev.RequestContext.HTTP.Method = method
		ev.RequestContext.DomainName = "signing.co.za"
		res, err := adapter.ProxyWithContext(context.Background(), ev)
		if err != nil {
			t.Fatal(err)
		}
		return res.StatusCode
	}

	raw := string(waTestPayload(1798156121320099, 590854, map[string]any{"type": "text", "text": "Lambda adapter test"}))
	sig := waTestSig("forward-test", ts, []byte(raw))
	if st := send("POST", "/v1/hooks/respond", raw, map[string]string{"x-res-signature": sig}); st != 200 {
		t.Fatalf("forward through adapter: %d", st)
	}
	if st := send("POST", "/v1/hooks/respond", raw, map[string]string{"x-res-signature": sig + ",t=" + ts}); st != 401 {
		t.Fatalf("duplicate timestamp accepted: %d", st)
	}
	list, _ := h.store.ListWhatsAppMessages(context.Background())
	if len(list) != 1 {
		t.Fatalf("stored %d messages", len(list))
	}
	path := "/v1/internal/whatsapp-inbox"
	sum := sha256.Sum256(nil)
	mac := hmac.New(sha256.New, []byte("read-test-token"))
	mac.Write([]byte(strings.Join([]string{"signing-whatsapp-inbox-v1", ts, "GET", path, "", hex.EncodeToString(sum[:])}, string(byte(10)))))
	readSig := "t=" + ts + ",v1=" + hex.EncodeToString(mac.Sum(nil))
	if st := send("GET", path, "", map[string]string{"x-signing-inbox-signature": readSig}); st != 200 {
		t.Fatalf("read through adapter: %d", st)
	}
}
