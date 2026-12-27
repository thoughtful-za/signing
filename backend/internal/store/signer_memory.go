package store

import (
	"context"
	"time"
)

func (m *Memory) indexSignerPackageLocked(p Package) {
	if m.signerIndex == nil {
		m.signerIndex = map[string]map[string]SignerIndexEntry{}
	}
	for _, row := range SignerIndexEntries(p) {
		bucket := m.signerIndex[row.PK]
		if bucket == nil {
			bucket = map[string]SignerIndexEntry{}
			m.signerIndex[row.PK] = bucket
		}
		bucket[row.SK] = row.Entry
	}
}

func (m *Memory) ListSignerIndex(_ context.Context, pk string) ([]SignerIndexEntry, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	bucket := m.signerIndex[pk]
	out := make([]SignerIndexEntry, 0, len(bucket))
	for _, e := range bucket {
		out = append(out, e)
	}
	return out, nil
}

func (m *Memory) GetSignerBackfillState(_ context.Context) (SignerBackfillState, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.signerBackfill, nil
}

func (m *Memory) PutSignerBackfillState(_ context.Context, st SignerBackfillState) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.signerBackfill = st
	return nil
}

func (m *Memory) BackfillSignerIndex(_ context.Context) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, p := range m.packages {
		m.indexSignerPackageLocked(p)
	}
	m.signerBackfill = SignerBackfillState{Done: true, UpdatedAt: time.Now().UTC()}
	return nil
}

func (m *Memory) ClearSignerIndexForTest(_ context.Context) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.signerIndex = map[string]map[string]SignerIndexEntry{}
	m.signerBackfill = SignerBackfillState{}
	return nil
}
