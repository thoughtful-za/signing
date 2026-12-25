package store

import (
	"context"
	"encoding/json"
	"time"
)

// Activity records are kept apart from user, session and API key records, so
// writing a "last seen" time never overwrites a sign-out, a deactivation or a
// settings change, and signing out never erases it.

type activityRecord struct {
	At time.Time `json:"at"`
}

// TouchUserSeen records that a signed-in person used the website at "at".
func (d *Dynamo) TouchUserSeen(ctx context.Context, userID string, at time.Time) error {
	data, err := encode(activityRecord{At: at.UTC()})
	if err != nil {
		return err
	}
	return d.put(ctx, item{PK: "USERSEEN#" + userID, SK: "META", Data: data, Type: "user-seen"})
}

// GetUserSeen returns the stored last-seen time, or zero when none is stored.
func (d *Dynamo) GetUserSeen(ctx context.Context, userID string) (time.Time, error) {
	it, err := d.getItem(ctx, "USERSEEN#"+userID, "META")
	if err == ErrNotFound {
		return time.Time{}, nil
	}
	if err != nil {
		return time.Time{}, err
	}
	var rec activityRecord
	if err := json.Unmarshal([]byte(it.Data), &rec); err != nil {
		return time.Time{}, err
	}
	return rec.At, nil
}

// ListUserSessionsAll returns every session of a user, including signed-out
// (revoked) ones, so a recent sign-out does not hide when the person was last seen.
func (d *Dynamo) ListUserSessionsAll(ctx context.Context, userID string) ([]Session, error) {
	items, err := d.queryGSI(ctx, "GSI1", "GSI1PK", "USERSESS#"+userID)
	if err != nil {
		return nil, err
	}
	var out []Session
	for _, it := range items {
		s, err := decodeSession(it.Data)
		if err != nil {
			return nil, err
		}
		if s.ID != "" {
			if fresh, err := d.GetSession(ctx, s.ID); err == nil {
				s = fresh
			}
		}
		out = append(out, s)
	}
	return out, nil
}

// TouchAPIKeyUsed records that an API key made a successful call at "at".
func (d *Dynamo) TouchAPIKeyUsed(ctx context.Context, businessID, keyID string, at time.Time) error {
	data, err := encode(activityRecord{At: at.UTC()})
	if err != nil {
		return err
	}
	return d.put(ctx, item{PK: "BIZ#" + businessID, SK: "KEYUSE#" + keyID, Data: data, Type: "apikey-use"})
}

// ListAPIKeyUses returns the last successful use of each key in a business.
func (d *Dynamo) ListAPIKeyUses(ctx context.Context, businessID string) (map[string]time.Time, error) {
	items, err := d.queryPK(ctx, "BIZ#"+businessID)
	if err != nil {
		return nil, err
	}
	out := map[string]time.Time{}
	for _, it := range items {
		if it.Type != "apikey-use" || len(it.SK) <= len("KEYUSE#") {
			continue
		}
		var rec activityRecord
		if err := json.Unmarshal([]byte(it.Data), &rec); err != nil {
			return nil, err
		}
		out[it.SK[len("KEYUSE#"):]] = rec.At
	}
	return out, nil
}

func (m *Memory) TouchUserSeen(_ context.Context, userID string, at time.Time) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.userSeen == nil {
		m.userSeen = map[string]time.Time{}
	}
	m.userSeen[userID] = at.UTC()
	return nil
}

func (m *Memory) GetUserSeen(_ context.Context, userID string) (time.Time, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.userSeen[userID], nil
}

func (m *Memory) ListUserSessionsAll(_ context.Context, userID string) ([]Session, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	var out []Session
	for _, s := range m.sessions {
		if s.UserID == userID {
			out = append(out, s)
		}
	}
	return out, nil
}

func (m *Memory) TouchAPIKeyUsed(_ context.Context, businessID, keyID string, at time.Time) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.keyUsed == nil {
		m.keyUsed = map[string]time.Time{}
	}
	m.keyUsed[businessID+"#"+keyID] = at.UTC()
	return nil
}

func (m *Memory) ListAPIKeyUses(_ context.Context, businessID string) (map[string]time.Time, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := map[string]time.Time{}
	prefix := businessID + "#"
	for k, v := range m.keyUsed {
		if len(k) > len(prefix) && k[:len(prefix)] == prefix {
			out[k[len(prefix):]] = v
		}
	}
	return out, nil
}
