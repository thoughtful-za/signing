package limits

import (
	"context"
	"testing"
	"time"

	"github.com/thoughtful-za/signing/internal/store"
)

func TestDefaultsStayInOnePlace(t *testing.T) {
	d := Defaults()
	if d.MaxActiveTemplates != 100 || d.MaxMembers != 100 || d.MaxBusinessesPerPerson != 10 {
		t.Fatalf("unexpected defaults: %+v", d)
	}
	if d.MaxActiveAPIKeys != 10 || d.APICallsPerMinute != 200 || d.MaxAIRequestsPerDay != 100 {
		t.Fatalf("unexpected defaults: %+v", d)
	}
	if d.MaxTemplatesPerPackage != 10 || d.AuthSendsPerHour != 5 {
		t.Fatalf("unexpected defaults: %+v", d)
	}
	if ForBusiness(store.Business{ID: "b1"}).MaxActiveTemplates != d.MaxActiveTemplates {
		t.Fatal("ForBusiness should use the same defaults today")
	}
}

func TestCountActiveTemplatesIgnoresArchived(t *testing.T) {
	st := store.NewMemory()
	ctx := context.Background()
	_ = st.PutTemplate(ctx, store.Template{ID: "a", BusinessID: "biz", Name: "A"})
	_ = st.PutTemplate(ctx, store.Template{ID: "b", BusinessID: "biz", Name: "B", Archived: true})
	n, err := CountActiveTemplates(ctx, st, "biz")
	if err != nil || n != 1 {
		t.Fatalf("active templates: %d %v", n, err)
	}
}

func TestAuthSendLimitNamesRetry(t *testing.T) {
	st := store.NewMemory()
	ctx := context.Background()
	for i := 0; i < DefaultAuthSendsPerHour; i++ {
		if err := CheckAuthSend(ctx, st, "1.1.1.1", "a@example.co.za", "user1"); err != nil {
			t.Fatalf("send %d: %v", i+1, err)
		}
	}
	err := CheckAuthSend(ctx, st, "1.1.1.1", "a@example.co.za", "user1")
	ae, ok := err.(*AuthSendError)
	if !ok {
		t.Fatalf("want AuthSendError, got %v", err)
	}
	if ae.RetryAfter <= 0 || ae.Msg == "" {
		t.Fatalf("retry message missing: %+v", ae)
	}
}

func TestAIRequestCounter(t *testing.T) {
	st := store.NewMemory()
	ctx := context.Background()
	biz := store.Business{ID: "biz"}
	now := time.Now()
	for i := 0; i < DefaultMaxAIRequestsPerDay; i++ {
		if err := TakeAIRequest(ctx, st, biz, now); err != nil {
			t.Fatalf("take %d: %v", i+1, err)
		}
	}
	if err := CheckAIRequests(ctx, st, biz, now); err == nil {
		t.Fatal("expected AI limit")
	}
}
