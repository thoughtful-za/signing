package store

import (
	"context"
	"time"
)

// PeekRate returns the current count of a rate bucket without increasing it.
// It returns 0 when the bucket does not exist or has expired.
// Used by the answers box to check the daily spending ceiling.
func (m *Memory) PeekRate(_ context.Context, key string) (int, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	b, ok := m.rates[key]
	if !ok || time.Now().UTC().After(b.ExpiresAt) {
		return 0, nil
	}
	return b.Count, nil
}

// PeekRate returns the current count of a rate bucket without increasing it.
func (d *Dynamo) PeekRate(ctx context.Context, key string) (int, error) {
	var b RateBucket
	err := d.get(ctx, "RL#"+key, "META", &b)
	if err == ErrNotFound {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	if time.Now().UTC().After(b.ExpiresAt) {
		return 0, nil
	}
	return b.Count, nil
}
