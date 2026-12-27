package store

import (
	"context"
	"encoding/base64"
	"sort"
	"strings"
)

func clientMapKey(bizID, clientID string) string {
	return bizID + ":" + clientID
}

func clientActivitySK(c Client) string {
	ts := c.LastActivityAt
	if ts.IsZero() {
		ts = c.UpdatedAt
	}
	if ts.IsZero() {
		ts = c.CreatedAt
	}
	return ts.UTC().Format("2006-01-02T15:04:05.000000000Z") + "#" + c.ID
}

func (m *Memory) PutClient(_ context.Context, c Client) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.clients == nil {
		m.clients = map[string]Client{}
	}
	m.clients[clientMapKey(c.BusinessID, c.ID)] = cloneClient(c)
	return nil
}

func (m *Memory) CompareAndSwapClient(_ context.Context, next Client, expectRev int64, exists bool) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.clients == nil {
		m.clients = map[string]Client{}
	}
	k := clientMapKey(next.BusinessID, next.ID)
	cur, ok := m.clients[k]
	if !exists {
		if ok {
			return false, nil
		}
		m.clients[k] = cloneClient(next)
		return true, nil
	}
	if !ok || cur.Rev != expectRev {
		return false, nil
	}
	m.clients[k] = cloneClient(next)
	return true, nil
}

func (m *Memory) GetClient(_ context.Context, businessID, clientID string) (Client, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	c, ok := m.clients[clientMapKey(businessID, clientID)]
	if !ok {
		return Client{}, ErrNotFound
	}
	return cloneClient(c), nil
}

func (m *Memory) ListClientsPage(_ context.Context, businessID string, limit int, cursor string) (ClientPage, error) {
	if limit <= 0 {
		limit = 25
	}
	if limit > 200 {
		limit = 200
	}
	m.mu.RLock()
	var active []Client
	for _, c := range m.clients {
		if c.BusinessID == businessID && c.Status == ClientStatusActive {
			active = append(active, cloneClient(c))
		}
	}
	m.mu.RUnlock()

	sort.Slice(active, func(i, j int) bool {
		return clientActivitySK(active[i]) > clientActivitySK(active[j])
	})

	var cursorSK string
	if cursor != "" {
		if raw, err := base64.RawURLEncoding.DecodeString(cursor); err == nil {
			cursorSK = string(raw)
		}
	}

	start := 0
	if cursorSK != "" {
		start = len(active)
		for i, c := range active {
			if clientActivitySK(c) < cursorSK {
				start = i
				break
			}
		}
	}
	if start >= len(active) {
		return ClientPage{Items: []Client{}}, nil
	}
	end := start + limit
	var nextCursor string
	if end < len(active) {
		nextCursor = base64.RawURLEncoding.EncodeToString([]byte(clientActivitySK(active[end-1])))
	} else {
		end = len(active)
	}
	return ClientPage{Items: active[start:end], NextCursor: nextCursor}, nil
}

func (m *Memory) FindClientsByEmail(_ context.Context, businessID, emailNorm string) ([]Client, error) {
	emailNorm = strings.ToLower(strings.TrimSpace(emailNorm))
	if emailNorm == "" {
		return nil, nil
	}
	m.mu.RLock()
	defer m.mu.RUnlock()
	var out []Client
	for _, c := range m.clients {
		if c.BusinessID == businessID && c.Status == ClientStatusActive && c.EmailNormalized == emailNorm {
			out = append(out, cloneClient(c))
		}
	}
	return out, nil
}

func (m *Memory) FindClientsByPhone(_ context.Context, businessID, phoneNorm string) ([]Client, error) {
	phoneNorm = strings.TrimSpace(phoneNorm)
	if phoneNorm == "" {
		return nil, nil
	}
	m.mu.RLock()
	defer m.mu.RUnlock()
	var out []Client
	for _, c := range m.clients {
		if c.BusinessID == businessID && c.Status == ClientStatusActive && c.PhoneNormalized == phoneNorm {
			out = append(out, cloneClient(c))
		}
	}
	return out, nil
}

func (m *Memory) ListRemovedClients(_ context.Context, businessID string) ([]Client, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	var out []Client
	for _, c := range m.clients {
		if c.BusinessID == businessID && c.Status == ClientStatusRemoved {
			out = append(out, cloneClient(c))
		}
	}
	return out, nil
}

func (m *Memory) AppendClientHistory(_ context.Context, e ClientHistoryEvent) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.clientHistory == nil {
		m.clientHistory = map[string][]ClientHistoryEvent{}
	}
	k := clientMapKey(e.BusinessID, e.ClientID)
	m.clientHistory[k] = append(m.clientHistory[k], e)
	return nil
}

func (m *Memory) ListClientHistory(_ context.Context, businessID, clientID string, limit int) ([]ClientHistoryEvent, error) {
	if limit <= 0 {
		limit = 50
	}
	m.mu.RLock()
	list := append([]ClientHistoryEvent(nil), m.clientHistory[clientMapKey(businessID, clientID)]...)
	m.mu.RUnlock()
	sort.Slice(list, func(i, j int) bool {
		if list[i].CreatedAt.Equal(list[j].CreatedAt) {
			return list[i].ID > list[j].ID
		}
		return list[i].CreatedAt.After(list[j].CreatedAt)
	})
	if len(list) > limit {
		list = list[:limit]
	}
	return list, nil
}

func (m *Memory) PutClientMerge(_ context.Context, snap ClientMergeSnapshot) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.clientMerges == nil {
		m.clientMerges = map[string]ClientMergeSnapshot{}
	}
	snap.TargetBefore = cloneClient(snap.TargetBefore)
	snap.SourceBefore = cloneClient(snap.SourceBefore)
	m.clientMerges[clientMapKey(snap.BusinessID, snap.ID)] = snap
	return nil
}

func (m *Memory) GetClientMerge(_ context.Context, businessID, mergeID string) (ClientMergeSnapshot, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	snap, ok := m.clientMerges[clientMapKey(businessID, mergeID)]
	if !ok {
		return ClientMergeSnapshot{}, ErrNotFound
	}
	snap.TargetBefore = cloneClient(snap.TargetBefore)
	snap.SourceBefore = cloneClient(snap.SourceBefore)
	return snap, nil
}

func (m *Memory) GetClientSyncState(_ context.Context, businessID string) (ClientSyncState, bool, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	st, ok := m.clientSync[businessID]
	return st, ok, nil
}

func (m *Memory) PutClientSyncState(_ context.Context, st ClientSyncState) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.clientSync == nil {
		m.clientSync = map[string]ClientSyncState{}
	}
	m.clientSync[st.BusinessID] = st
	return nil
}

func cloneClient(c Client) Client {
	out := c
	if c.Contacts != nil {
		out.Contacts = append([]ClientContact(nil), c.Contacts...)
	}
	if c.Tags != nil {
		out.Tags = append([]string(nil), c.Tags...)
	}
	if c.Fields != nil {
		out.Fields = append([]ClientField(nil), c.Fields...)
	}
	if c.PackageLinks != nil {
		out.PackageLinks = append([]ClientPackageLink(nil), c.PackageLinks...)
	}
	if c.Merges != nil {
		out.Merges = append([]ClientMergeRef(nil), c.Merges...)
	}
	if c.SuppressedPackageIDs != nil {
		out.SuppressedPackageIDs = append([]string(nil), c.SuppressedPackageIDs...)
	}
	if c.SuppressedHashes != nil {
		out.SuppressedHashes = append([]string(nil), c.SuppressedHashes...)
	}
	return out
}

func (m *Memory) ListClientMerges(_ context.Context, businessID string) ([]ClientMergeSnapshot, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	var out []ClientMergeSnapshot
	for _, snap := range m.clientMerges {
		if snap.BusinessID == businessID {
			snap.TargetBefore = cloneClient(snap.TargetBefore)
			snap.SourceBefore = cloneClient(snap.SourceBefore)
			out = append(out, snap)
		}
	}
	return out, nil
}

func (m *Memory) RedactClientHistory(_ context.Context, businessID, clientID string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	k := clientMapKey(businessID, clientID)
	list := m.clientHistory[k]
	for i := range list {
		list[i].FieldLabel = ""
		if list[i].Action != "removed" {
			list[i].Summary = "Personal details removed under POPIA"
		}
	}
	m.clientHistory[k] = list
	return nil
}

func (m *Memory) ListHiddenClients(_ context.Context, businessID string) ([]Client, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	var out []Client
	for _, c := range m.clients {
		if c.BusinessID == businessID && c.Status == ClientStatusHidden {
			out = append(out, cloneClient(c))
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].UpdatedAt.Equal(out[j].UpdatedAt) {
			return out[i].ID > out[j].ID
		}
		return out[i].UpdatedAt.After(out[j].UpdatedAt)
	})
	return out, nil
}

func cloneTidyReport(r ClientTidyReport) ClientTidyReport {
	out := r
	if r.RunningUntil != nil {
		t := *r.RunningUntil
		out.RunningUntil = &t
	}
	if r.Undone != nil {
		out.Undone = append([]ClientTidySkip(nil), r.Undone...)
	}
	if r.Items != nil {
		out.Items = make([]ClientTidyItem, len(r.Items))
		for i, it := range r.Items {
			cp := it
			if it.Before != nil {
				b := *it.Before
				cp.Before = &b
			}
			if it.After != nil {
				a := *it.After
				cp.After = &a
			}
			if it.UndoneAt != nil {
				t := *it.UndoneAt
				cp.UndoneAt = &t
			}
			out.Items[i] = cp
		}
	}
	return out
}

func (m *Memory) GetClientTidyReport(_ context.Context, businessID string) (ClientTidyReport, bool, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	rep, ok := m.clientTidy[businessID]
	if !ok {
		return ClientTidyReport{}, false, nil
	}
	return cloneTidyReport(rep), true, nil
}

func (m *Memory) CompareAndSwapClientTidyReport(_ context.Context, next ClientTidyReport, expectRev int64, exists bool) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.clientTidy == nil {
		m.clientTidy = map[string]ClientTidyReport{}
	}
	cur, ok := m.clientTidy[next.BusinessID]
	if !exists {
		if ok {
			return false, nil
		}
	} else {
		if !ok || cur.Rev != expectRev {
			return false, nil
		}
	}
	m.clientTidy[next.BusinessID] = cloneTidyReport(next)
	return true, nil
}

func (m *Memory) GetClientsAIConsent(_ context.Context, businessID string) (ClientsAIConsent, bool, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	c, ok := m.clientsAI[businessID]
	if !ok {
		return ClientsAIConsent{BusinessID: businessID}, false, nil
	}
	return c, true, nil
}

func (m *Memory) PutClientsAIConsent(_ context.Context, c ClientsAIConsent) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.clientsAI == nil {
		m.clientsAI = map[string]ClientsAIConsent{}
	}
	m.clientsAI[c.BusinessID] = c
	return nil
}
