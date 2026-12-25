package store

import (
	"context"
	"sync"
)

// MemoryAccount backs the account-state methods for the in-memory store.
// Kept separate from the Memory struct so local development keeps working
// without changing existing maps.
type memoryAccount struct {
	mu       sync.Mutex
	states   map[string]AccountState
	reenable map[string]ReenableLink
	guards   map[string]AdminGuard
}

var memoryAccounts sync.Map // *Memory -> *memoryAccount

func (m *Memory) acct() *memoryAccount {
	if v, ok := memoryAccounts.Load(m); ok {
		return v.(*memoryAccount)
	}
	v, _ := memoryAccounts.LoadOrStore(m, &memoryAccount{
		states:   map[string]AccountState{},
		reenable: map[string]ReenableLink{},
		guards:   map[string]AdminGuard{},
	})
	return v.(*memoryAccount)
}

func (m *Memory) GetAccountState(_ context.Context, userID string) (AccountState, error) {
	a := m.acct()
	a.mu.Lock()
	defer a.mu.Unlock()
	st, ok := a.states[userID]
	if !ok {
		return AccountState{UserID: userID}, nil
	}
	return st, nil
}

func (m *Memory) CompareAndSwapAccountState(_ context.Context, next AccountState, expectRev int64) (bool, error) {
	a := m.acct()
	a.mu.Lock()
	defer a.mu.Unlock()
	cur := a.states[next.UserID]
	if cur.Rev != expectRev {
		return false, nil
	}
	next.Rev = expectRev + 1
	a.states[next.UserID] = next
	return true, nil
}

func (m *Memory) PutReenableLink(_ context.Context, l ReenableLink) error {
	if l.TokenHash == "" {
		return ErrConflict
	}
	a := m.acct()
	a.mu.Lock()
	defer a.mu.Unlock()
	a.reenable[l.TokenHash] = l
	return nil
}

func (m *Memory) GetReenableLink(_ context.Context, tokenHash string) (ReenableLink, error) {
	a := m.acct()
	a.mu.Lock()
	defer a.mu.Unlock()
	l, ok := a.reenable[tokenHash]
	if !ok {
		return ReenableLink{}, ErrNotFound
	}
	return l, nil
}

func (m *Memory) ConsumeReenableLink(_ context.Context, tokenHash string) (bool, error) {
	a := m.acct()
	a.mu.Lock()
	defer a.mu.Unlock()
	l, ok := a.reenable[tokenHash]
	if !ok {
		return false, ErrNotFound
	}
	if l.Used {
		return false, nil
	}
	l.Used = true
	a.reenable[tokenHash] = l
	return true, nil
}

func (m *Memory) GetAdminGuard(_ context.Context, businessID string) (AdminGuard, error) {
	a := m.acct()
	a.mu.Lock()
	defer a.mu.Unlock()
	g, ok := a.guards[businessID]
	if !ok {
		return AdminGuard{BusinessID: businessID}, nil
	}
	return g, nil
}

func (m *Memory) CompareAndSwapAdminGuard(_ context.Context, businessID string, expectRev int64) (bool, error) {
	a := m.acct()
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.guards[businessID].Rev != expectRev {
		return false, nil
	}
	a.guards[businessID] = AdminGuard{BusinessID: businessID, Rev: expectRev + 1}
	return true, nil
}

var (
	_ AccountStateStore = (*Memory)(nil)
	_ AccountStateStore = (*Dynamo)(nil)
)
