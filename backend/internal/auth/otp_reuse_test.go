package auth

import (
	"context"
	"encoding/json"
	"sync"
	"testing"
	"time"

	"github.com/thoughtful-za/signing/internal/config"
	"github.com/thoughtful-za/signing/internal/crypto"
	"github.com/thoughtful-za/signing/internal/notify"
	"github.com/thoughtful-za/signing/internal/store"
)

func newSvc() (*Service, *store.Memory, *notify.Memory) {
	st := store.NewMemory()
	n := notify.NewMemory()
	return &Service{Store: st, Notify: n, Cfg: config.Config{OTPPepper: "test-pepper"}}, st, n
}

func sentCodes(n *notify.Memory, channel, to string) []string {
	var out []string
	for _, m := range n.Messages {
		if m.Channel == channel && m.To == to {
			out = append(out, m.Code)
		}
	}
	return out
}

func TestDynamoEncodingKeepsOTPHash(t *testing.T) {
	o := store.OTP{Purpose: "email", Target: "a@example.co.za", CodeHash: "deadbeef", Nonce: "n1", Rev: 1, ExpiresAt: time.Now().UTC()}
	b, err := json.Marshal(o)
	if err != nil {
		t.Fatal(err)
	}
	var back store.OTP
	if err := json.Unmarshal(b, &back); err != nil {
		t.Fatal(err)
	}
	if back.CodeHash != "deadbeef" || back.Nonce != "n1" || back.Rev != 1 {
		t.Fatalf("OTP fields lost in the stored JSON %s", b)
	}
}

func TestResendWithin4HoursSendsSameCodeAndRenewsExpiry(t *testing.T) {
	s, st, n := newSvc()
	ctx := context.Background()
	email := "same@example.co.za"
	if err := s.SendEmailOTP(ctx, email); err != nil {
		t.Fatal(err)
	}
	first, _ := st.GetOTP(ctx, "email", email)
	// Pretend the first send was 3 hours ago: still inside the 4 hour window.
	aged := first
	aged.ExpiresAt = time.Now().UTC().Add(time.Hour)
	if err := st.PutOTP(ctx, aged); err != nil {
		t.Fatal(err)
	}
	if err := s.SendEmailOTP(ctx, "SAME@example.co.za "); err != nil {
		t.Fatal(err)
	}
	codes := sentCodes(n, "email-otp", email)
	if len(codes) != 2 || codes[0] != codes[1] {
		t.Fatalf("expected the same code twice, got %v", codes)
	}
	second, _ := st.GetOTP(ctx, "email", email)
	if !second.ExpiresAt.After(time.Now().UTC().Add(3*time.Hour + 50*time.Minute)) {
		t.Fatalf("expiry was not renewed to 4 hours from the latest send: %v", second.ExpiresAt)
	}
	if err := s.VerifyOTP(ctx, "email", email, codes[0]); err != nil {
		t.Fatalf("code from the first email should verify after resend: %v", err)
	}
	if err := s.VerifyOTP(ctx, "email", email, codes[0]); err == nil || err.Error() != "that code has already been used" {
		t.Fatalf("second use should be rejected as used, got %v", err)
	}
}

func TestWhatsAppResendSendsSameCode(t *testing.T) {
	s, _, n := newSvc()
	ctx := context.Background()
	phone := "+27820000001"
	if err := s.SendWhatsAppOTP(ctx, phone); err != nil {
		t.Fatal(err)
	}
	if err := s.SendWhatsAppOTP(ctx, phone); err != nil {
		t.Fatal(err)
	}
	codes := sentCodes(n, "whatsapp-otp", phone)
	if len(codes) != 2 || codes[0] != codes[1] {
		t.Fatalf("expected same WhatsApp code twice, got %v", codes)
	}
}

func TestNewCodeAfterExpiryUseAndLockout(t *testing.T) {
	ctx := context.Background()
	cases := []struct {
		name  string
		spoil func(t *testing.T, s *Service, st *store.Memory, email, code string)
	}{
		{"expired", func(t *testing.T, s *Service, st *store.Memory, email, code string) {
			o, _ := st.GetOTP(ctx, "email", email)
			o.ExpiresAt = time.Now().UTC().Add(-time.Minute)
			_ = st.PutOTP(ctx, o)
			if err := s.VerifyOTP(ctx, "email", email, code); err == nil || err.Error() != "that code has expired, request a new code" {
				t.Fatalf("expired message: %v", err)
			}
		}},
		{"used", func(t *testing.T, s *Service, st *store.Memory, email, code string) {
			if err := s.VerifyOTP(ctx, "email", email, code); err != nil {
				t.Fatal(err)
			}
		}},
		{"locked", func(t *testing.T, s *Service, st *store.Memory, email, code string) {
			wrong := "000000"
			if wrong == code {
				wrong = "111111"
			}
			var last error
			for i := 0; i < MaxOTPTries; i++ {
				last = s.VerifyOTP(ctx, "email", email, wrong)
			}
			if last == nil || last.Error() != "too many incorrect attempts, request a new code" {
				t.Fatalf("lockout message: %v", last)
			}
			if err := s.VerifyOTP(ctx, "email", email, code); err == nil || err.Error() != "too many incorrect attempts, request a new code" {
				t.Fatalf("correct code after lockout should be refused: %v", err)
			}
		}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			s, st, n := newSvc()
			email := c.name + "@example.co.za"
			if err := s.SendEmailOTP(ctx, email); err != nil {
				t.Fatal(err)
			}
			code := n.LastEmailOTP(email)
			c.spoil(t, s, st, email, code)
			if err := s.SendEmailOTP(ctx, email); err != nil {
				t.Fatal(err)
			}
			codes := sentCodes(n, "email-otp", email)
			if len(codes) != 2 || codes[0] == codes[1] {
				t.Fatalf("expected a new code after %s, got %v", c.name, codes)
			}
			o, _ := st.GetOTP(ctx, "email", email)
			if o.Attempts != 0 || o.Verified {
				t.Fatalf("new code should start fresh: %+v", o)
			}
			if err := s.VerifyOTP(ctx, "email", email, codes[1]); err != nil {
				t.Fatalf("new code should verify: %v", err)
			}
		})
	}
}

func TestResendKeepsWrongTryCounter(t *testing.T) {
	s, st, n := newSvc()
	ctx := context.Background()
	email := "counter@example.co.za"
	_ = s.SendEmailOTP(ctx, email)
	code := n.LastEmailOTP(email)
	wrong := "000000"
	if wrong == code {
		wrong = "111111"
	}
	for i := 0; i < 3; i++ {
		if err := s.VerifyOTP(ctx, "email", email, wrong); err == nil || err.Error() != "that code is not correct" {
			t.Fatalf("wrong code: %v", err)
		}
	}
	_ = s.SendEmailOTP(ctx, email)
	o, _ := st.GetOTP(ctx, "email", email)
	if o.Attempts != 3 {
		t.Fatalf("resend reset the counter: attempts=%d", o.Attempts)
	}
	for i := 0; i < 2; i++ {
		_ = s.VerifyOTP(ctx, "email", email, wrong)
	}
	if err := s.VerifyOTP(ctx, "email", email, code); err == nil || err.Error() != "too many incorrect attempts, request a new code" {
		t.Fatalf("5 wrong tries across a resend should lock the code: %v", err)
	}
}

func TestConcurrentSendsShareOneCode(t *testing.T) {
	s, _, n := newSvc()
	ctx := context.Background()
	email := "race@example.co.za"
	var wg sync.WaitGroup
	for i := 0; i < 12; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if err := s.SendEmailOTP(ctx, email); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	codes := sentCodes(n, "email-otp", email)
	if len(codes) != 12 {
		t.Fatalf("sent %d", len(codes))
	}
	for _, c := range codes {
		if c != codes[0] {
			t.Fatalf("concurrent sends produced different codes: %v", codes)
		}
	}
	if err := s.VerifyOTP(ctx, "email", email, codes[0]); err != nil {
		t.Fatal(err)
	}
}

func TestOldFormatRecordIssuesNewCodeWithoutError(t *testing.T) {
	s, st, n := newSvc()
	ctx := context.Background()
	email := "old@example.co.za"
	// Record as written before this fix: hash dropped by json:"-", no nonce, no rev.
	_ = st.PutOTP(ctx, store.OTP{Purpose: "email", Target: email, ExpiresAt: time.Now().UTC().Add(3 * time.Minute)})
	if err := s.VerifyOTP(ctx, "email", email, "596238"); err == nil || err.Error() != "that code is no longer valid, request a new code" {
		t.Fatalf("old-format verify message: %v", err)
	}
	if err := s.SendEmailOTP(ctx, email); err != nil {
		t.Fatal(err)
	}
	code := n.LastEmailOTP(email)
	o, _ := st.GetOTP(ctx, "email", email)
	if o.Nonce == "" || o.CodeHash == "" || o.CodeHash != crypto.HashOTP("test-pepper", "email", email, code) {
		t.Fatalf("new record not stored properly: %+v", o)
	}
	if err := s.VerifyOTP(ctx, "email", email, code); err != nil {
		t.Fatalf("new code after old-format record: %v", err)
	}
}
