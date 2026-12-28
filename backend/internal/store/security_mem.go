package store

import (
	"context"
	"strings"
)

func checkKey(bid, id string) string { return bid + "/" + id }
func pauseKey(bid, id string) string { return bid + "/" + id }

func (m *Memory) PutSecuritySettings(_ context.Context, s SecuritySettings) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.securitySettings[s.BusinessID] = s
	return nil
}

func (m *Memory) GetSecuritySettings(_ context.Context, businessID string) (SecuritySettings, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	s, ok := m.securitySettings[businessID]
	if !ok {
		return SecuritySettings{BusinessID: businessID}, nil
	}
	return s, nil
}

func (m *Memory) PutSecurityCheck(_ context.Context, c SecurityCheck) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.securityChecks[checkKey(c.BusinessID, c.ID)] = c
	return nil
}

func (m *Memory) GetSecurityCheck(_ context.Context, businessID, id string) (SecurityCheck, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	c, ok := m.securityChecks[checkKey(businessID, id)]
	if !ok {
		return SecurityCheck{}, ErrNotFound
	}
	return c, nil
}

func (m *Memory) ListSecurityChecks(_ context.Context, businessID string) ([]SecurityCheck, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	var out []SecurityCheck
	prefix := businessID + "/"
	for k, c := range m.securityChecks {
		if strings.HasPrefix(k, prefix) {
			out = append(out, c)
		}
	}
	return out, nil
}

func (m *Memory) DeleteSecurityCheck(_ context.Context, businessID, id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.securityChecks, checkKey(businessID, id))
	return nil
}

func (m *Memory) PutSecurityAlert(_ context.Context, a SecurityAlert) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.securityAlerts[a.ID] = a
	return nil
}

func (m *Memory) GetSecurityAlert(_ context.Context, id string) (SecurityAlert, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	a, ok := m.securityAlerts[id]
	if !ok {
		return SecurityAlert{}, ErrNotFound
	}
	return a, nil
}

func (m *Memory) ListSecurityAlerts(_ context.Context, businessID string) ([]SecurityAlert, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	var out []SecurityAlert
	for _, a := range m.securityAlerts {
		if a.BusinessID == businessID {
			out = append(out, a)
		}
	}
	return out, nil
}

func (m *Memory) PutSecurityPause(_ context.Context, p SecurityPause) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.securityPauses[pauseKey(p.BusinessID, p.ID)] = p
	return nil
}

func (m *Memory) ListSecurityPauses(_ context.Context, businessID string) ([]SecurityPause, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	var out []SecurityPause
	prefix := businessID + "/"
	for k, p := range m.securityPauses {
		if strings.HasPrefix(k, prefix) {
			out = append(out, p)
		}
	}
	return out, nil
}

func (m *Memory) DeleteSecurityPause(_ context.Context, businessID, id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.securityPauses, pauseKey(businessID, id))
	return nil
}

func (m *Memory) PutSecurityPing(_ context.Context, p SecurityPing) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.securityPings[p.Phone] = p
	return nil
}

func (m *Memory) GetSecurityPing(_ context.Context, phone string) (SecurityPing, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	p, ok := m.securityPings[phone]
	if !ok {
		return SecurityPing{}, ErrNotFound
	}
	return p, nil
}

func (m *Memory) PutSecuritySnippetToken(_ context.Context, t SecuritySnippetToken) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.securitySnippets[t.TokenHash] = t
	return nil
}

func (m *Memory) GetSecuritySnippetToken(_ context.Context, tokenHash string) (SecuritySnippetToken, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	t, ok := m.securitySnippets[tokenHash]
	if !ok {
		return SecuritySnippetToken{}, ErrNotFound
	}
	return t, nil
}
