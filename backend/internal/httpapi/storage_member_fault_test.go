package httpapi

import (
	"context"
	"errors"
	"sync"
	"testing"

	"github.com/thoughtful-za/signing/internal/store"
)

type memberFaultStore struct {
	*store.Memory
	mu         sync.Mutex
	failMember error
	failCode   error
}

func (f *memberFaultStore) GetMember(ctx context.Context, businessID, userID string) (store.Member, error) {
	f.mu.Lock()
	err := f.failMember
	f.mu.Unlock()
	if err != nil {
		return store.Member{}, err
	}
	return f.Memory.GetMember(ctx, businessID, userID)
}

func (f *memberFaultStore) GetPackageByCode(ctx context.Context, code string) (store.Package, error) {
	f.mu.Lock()
	err := f.failCode
	f.mu.Unlock()
	if err != nil {
		return store.Package{}, err
	}
	return f.Memory.GetPackageByCode(ctx, code)
}

func TestMemoryStorageFaultsAreNotClientErrors(t *testing.T) {
	base := store.NewMemory()
	fs := &memberFaultStore{Memory: base}
	h := newHarnessWithStore(t, fs)
	bizID, _ := h.readyAdmin()
	s, b, _ := h.do("POST", "/api/v1/businesses/"+bizID+"/templates", map[string]any{
		"name": "Memory Fault", "kind": "html", "bodyHtml": "<p>Hello</p>",
		"fields": []map[string]any{{"id": "signer_name", "type": "fullname", "party": "client", "label": "Name"}},
	})
	if s != 200 {
		t.Fatalf("template %d %v", s, b)
	}
	tmplID := b["template"].(map[string]any)["id"].(string)
	s, b, _ = h.do("POST", "/api/v1/businesses/"+bizID+"/packages", map[string]any{
		"name": "Memory Pkg", "templateIds": []string{tmplID}, "clientName": "Lerato",
	})
	if s != 200 {
		t.Fatalf("draft %d %v", s, b)
	}
	pkgID := b["package"].(map[string]any)["id"].(string)
	s, b, _ = h.do("POST", "/api/v1/businesses/"+bizID+"/packages/"+pkgID+"/send", map[string]any{})
	if s != 200 {
		t.Fatalf("send %d %v", s, b)
	}
	code := b["package"].(map[string]any)["shortCode"].(string)
	s, b, _ = h.do("POST", "/api/v1/businesses/"+bizID+"/apikeys", map[string]any{
		"name": "memory key", "role": "Admin", "title": "Administrator",
	})
	if s != 200 {
		t.Fatalf("key %d %v", s, b)
	}
	secret := b["secret"].(string)
	throttle := errors.New("ProvisionedThroughputExceededException: throttled")

	fs.mu.Lock()
	fs.failMember = throttle
	fs.mu.Unlock()
	for _, path := range []string{
		"/api/v1/businesses/" + bizID + "/packages/" + pkgID,
		"/api/v1/businesses/" + bizID + "/packages",
	} {
		st, body := h.doKey("GET", path, secret, nil)
		if st != 503 {
			t.Errorf("memory membership fault %s: got %d %v, want 503", path, st, body)
		}
	}
	fs.mu.Lock()
	fs.failMember = nil
	fs.failCode = throttle
	fs.mu.Unlock()
	if got := publicDo(t, h, "GET", "/api/v1/sign/"+code, nil); got != 503 {
		t.Errorf("memory link fault: got %d, want 503", got)
	}
	if got := publicDo(t, h, "POST", "/api/v1/sign/"+code+"/fields", map[string]any{"fieldId": "signer_name", "value": "Lerato"}); got != 503 {
		t.Errorf("memory field save fault: got %d, want 503", got)
	}
	fs.mu.Lock()
	fs.failCode = nil
	fs.mu.Unlock()

	if st, _ := h.doKey("GET", "/api/v1/businesses/"+bizID+"/packages/"+pkgID, secret, nil); st != 200 {
		t.Fatalf("after fault cleared, package read got %d", st)
	}
	if st, _ := h.doKey("GET", "/api/v1/businesses/not-a-business/packages", secret, nil); st != 403 && st != 404 {
		t.Fatalf("unknown business got %d", st)
	}
}
