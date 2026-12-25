package httpapi

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"

	"github.com/thoughtful-za/signing/internal/store"
)

type faultStore struct {
	store.Store
	store.AccountStateStore
	store.PackageCAS

	mu            sync.Mutex
	failKeyLookup error
	failGetUser   error
	failAccState  error
	failListPkgs  error
	failListTmpls error
}

func (f *faultStore) GetAPIKeyByHash(ctx context.Context, hash string) (store.APIKey, error) {
	f.mu.Lock()
	err := f.failKeyLookup
	f.mu.Unlock()
	if err != nil {
		return store.APIKey{}, err
	}
	return f.Store.GetAPIKeyByHash(ctx, hash)
}

func (f *faultStore) GetUser(ctx context.Context, id string) (store.User, error) {
	f.mu.Lock()
	err := f.failGetUser
	f.mu.Unlock()
	if err != nil {
		return store.User{}, err
	}
	return f.Store.GetUser(ctx, id)
}

func (f *faultStore) GetAccountState(ctx context.Context, userID string) (store.AccountState, error) {
	f.mu.Lock()
	err := f.failAccState
	f.mu.Unlock()
	if err != nil {
		return store.AccountState{}, err
	}
	return f.AccountStateStore.GetAccountState(ctx, userID)
}

func (f *faultStore) ListPackages(ctx context.Context, businessID string) ([]store.Package, error) {
	f.mu.Lock()
	err := f.failListPkgs
	f.mu.Unlock()
	if err != nil {
		return nil, err
	}
	return f.Store.ListPackages(ctx, businessID)
}

func (f *faultStore) ListTemplates(ctx context.Context, businessID string) ([]store.Template, error) {
	f.mu.Lock()
	err := f.failListTmpls
	f.mu.Unlock()
	if err != nil {
		return nil, err
	}
	return f.Store.ListTemplates(ctx, businessID)
}

func TestStorageErrorsNeverMaskAs401OrEmptyList(t *testing.T) {
	base := store.NewFakeDynamo()
	fs := &faultStore{
		Store:             base,
		AccountStateStore: base,
		PackageCAS:        base,
	}
	h := newHarnessWithStore(t, fs)
	bizID, _ := h.readyAdmin()

	// Create a valid API key.
	st, body, _ := h.do("POST", "/api/v1/businesses/"+bizID+"/apikeys", map[string]any{
		"name": "ci key", "role": "Admin", "title": "Administrator",
	})
	if st != 200 {
		t.Fatalf("create api key %d %v", st, body)
	}
	secret := body["secret"].(string)

	// Truly empty packages and trash must return [] (never null).
	for _, path := range []string{
		"/api/v1/businesses/" + bizID + "/packages",
		"/api/v1/businesses/" + bizID + "/trash",
	} {
		st, _, raw := h.doWithHeader("GET", path, nil, "Authorization", "Bearer "+secret)
		if st != 200 {
			t.Fatalf("%s empty: got %d %s", path, st, raw)
		}
		if !strings.Contains(string(raw), `"packages":[]`) {
			t.Fatalf("%s empty: expected packages:[], got %s", path, raw)
		}
	}

	// Unknown API key must still return 401.
	if st, _ := h.doKey("GET", "/api/v1/businesses/"+bizID+"/packages", "sk_notarealkey", nil); st != 401 {
		t.Fatalf("invalid key: expected 401, got %d", st)
	}

	throttle := errors.New("ProvisionedThroughputExceededException: throttled")

	// Storage error on GetAPIKeyByHash -> 503 (never 401).
	fs.mu.Lock()
	fs.failKeyLookup = throttle
	fs.mu.Unlock()
	if st, _ := h.doKey("GET", "/api/v1/businesses/"+bizID+"/packages", secret, nil); st != 503 {
		t.Fatalf("throttled key lookup: expected 503, got %d", st)
	}
	fs.mu.Lock()
	fs.failKeyLookup = nil
	fs.mu.Unlock()

	// Storage error on GetUser -> 503 (never 401).
	fs.mu.Lock()
	fs.failGetUser = throttle
	fs.mu.Unlock()
	if st, _ := h.doKey("GET", "/api/v1/businesses/"+bizID+"/packages", secret, nil); st != 503 {
		t.Fatalf("throttled user lookup: expected 503, got %d", st)
	}
	fs.mu.Lock()
	fs.failGetUser = nil
	fs.mu.Unlock()

	// Storage error on GetAccountState -> 503 (never 401).
	fs.mu.Lock()
	fs.failAccState = throttle
	fs.mu.Unlock()
	if st, _ := h.doKey("GET", "/api/v1/businesses/"+bizID+"/packages", secret, nil); st != 503 {
		t.Fatalf("throttled account state lookup: expected 503, got %d", st)
	}
	fs.mu.Lock()
	fs.failAccState = nil
	fs.mu.Unlock()

	// Storage error on ListPackages -> 503 on both /packages and /trash (never 200 null).
	fs.mu.Lock()
	fs.failListPkgs = throttle
	fs.mu.Unlock()
	for _, path := range []string{
		"/api/v1/businesses/" + bizID + "/packages",
		"/api/v1/businesses/" + bizID + "/trash",
	} {
		if st, _ := h.doKey("GET", path, secret, nil); st != 503 {
			t.Fatalf("throttled %s: expected 503, got %d", path, st)
		}
	}
	fs.mu.Lock()
	fs.failListPkgs = nil
	fs.mu.Unlock()

	// Storage error on ListTemplates -> 503 on /templates.
	// An Admin's package list does not read templates, because an Admin can
	// see every package without them, so a template read failure does not
	// change that list.
	fs.mu.Lock()
	fs.failListTmpls = throttle
	fs.mu.Unlock()
	if st, _ := h.doKey("GET", "/api/v1/businesses/"+bizID+"/templates", secret, nil); st != 503 {
		t.Fatalf("throttled templates: expected 503, got %d", st)
	}
	for _, path := range []string{
		"/api/v1/businesses/" + bizID + "/packages",
		"/api/v1/businesses/" + bizID + "/trash",
	} {
		if st, _ := h.doKey("GET", path, secret, nil); st != 200 {
			t.Fatalf("admin list while templates fail %s: expected 200, got %d", path, st)
		}
	}
	fs.mu.Lock()
	fs.failListTmpls = nil
	fs.mu.Unlock()
}
