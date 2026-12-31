package store

import (
	"context"
	"sync"
	"time"
)

// Memory is an in-process store used for local development and automated tests.
type Memory struct {
	mu sync.RWMutex

	users      map[string]User
	emailIndex map[string]string

	sessions         map[string]Session
	accessIndex      map[string]string
	refreshIndex     map[string]string
	prevRefreshIndex map[string]string

	otps  map[string]OTP
	magic map[string]MagicLink
	rates map[string]RateBucket

	businesses map[string]Business
	members    map[string]Member
	invites    map[string]Invite
	inviteTok  map[string]string

	specimens map[string]Specimen
	versions  map[string][]SpecimenVersion

	templates map[string]Template

	tplPreviews     map[string]TemplatePreviewLink
	tplVersions     map[string]map[int]TemplateVersion
	tplComments     map[string]map[string]TemplateComment
	tplAudits       map[string][]TemplateAuditEvent
	tplPreviewTok   map[string]TemplatePreviewLink
	bizHandles      map[string]BusinessHandleRecord
	tplPublicIDs    map[string]TemplatePublicIDRecord
	tplHandleClaims map[string]TemplateHandleClaim
	packages        map[string]Package
	codeIndex       map[string]string
	signerIndex     map[string]map[string]SignerIndexEntry
	signerBackfill  SignerBackfillState

	idempotency map[string]IdempotencyRecord

	audit map[string][]AuditEvent

	apiKeys       map[string]APIKey
	userSeen      map[string]time.Time
	keyUsed       map[string]time.Time
	apiHash       map[string]string
	webhooks      map[string]Webhook
	alerts        map[string][]TitleAlert
	alertStates   map[string]TitleAlertState
	clients       map[string]Client
	clientHistory map[string][]ClientHistoryEvent
	clientMerges  map[string]ClientMergeSnapshot
	clientSync    map[string]ClientSyncState
	clientTidy    map[string]ClientTidyReport
	clientsAI     map[string]ClientsAIConsent
	blobs         map[string]Blob
	featureReqs   map[string]FeatureRequest
	importUploads map[string]ImportUpload

	securitySettings map[string]SecuritySettings
	securityChecks   map[string]SecurityCheck
	securityAlerts   map[string]SecurityAlert
	securityPauses   map[string]SecurityPause
	securityPings    map[string]SecurityPing
	securitySnippets map[string]SecuritySnippetToken
	whatsappInbox    map[string]WhatsAppMessage
	whatsappMissed   map[string]WhatsAppMissed
}

func NewMemory() *Memory {
	return &Memory{
		users:            map[string]User{},
		emailIndex:       map[string]string{},
		sessions:         map[string]Session{},
		accessIndex:      map[string]string{},
		refreshIndex:     map[string]string{},
		prevRefreshIndex: map[string]string{},
		otps:             map[string]OTP{},
		magic:            map[string]MagicLink{},
		rates:            map[string]RateBucket{},
		businesses:       map[string]Business{},
		members:          map[string]Member{},
		invites:          map[string]Invite{},
		inviteTok:        map[string]string{},
		specimens:        map[string]Specimen{},
		versions:         map[string][]SpecimenVersion{},
		templates:        map[string]Template{},
		packages:         map[string]Package{},
		codeIndex:        map[string]string{},
		signerIndex:      map[string]map[string]SignerIndexEntry{},
		audit:            map[string][]AuditEvent{},
		apiKeys:          map[string]APIKey{},
		apiHash:          map[string]string{},
		webhooks:         map[string]Webhook{},
		alerts:           map[string][]TitleAlert{},
		blobs:            map[string]Blob{},
		featureReqs:      map[string]FeatureRequest{},
		importUploads:    map[string]ImportUpload{},
		clientsAI:        map[string]ClientsAIConsent{},
		securitySettings: map[string]SecuritySettings{},
		securityChecks:   map[string]SecurityCheck{},
		securityAlerts:   map[string]SecurityAlert{},
		securityPauses:   map[string]SecurityPause{},
		securityPings:    map[string]SecurityPing{},
		securitySnippets: map[string]SecuritySnippetToken{},
	}
}

func memberKey(bid, uid string) string     { return bid + "/" + uid }
func otpKey(purpose, target string) string { return purpose + "/" + target }
func tmplKey(bid, id string) string        { return bid + "/" + id }
func pkgKey(bid, id string) string         { return bid + "/" + id }
func specKey(bid, uid string) string       { return bid + "/" + uid }

func (m *Memory) PutUser(_ context.Context, u User) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if old, ok := m.users[u.ID]; ok && old.Email != u.Email {
		delete(m.emailIndex, old.Email)
	}
	if existing, ok := m.emailIndex[u.Email]; ok && existing != u.ID {
		return ErrConflict
	}
	m.users[u.ID] = u
	m.emailIndex[u.Email] = u.ID
	return nil
}

func (m *Memory) GetUser(_ context.Context, id string) (User, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	u, ok := m.users[id]
	if !ok {
		return User{}, ErrNotFound
	}
	return u, nil
}

func (m *Memory) GetUserByEmail(_ context.Context, email string) (User, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	id, ok := m.emailIndex[email]
	if !ok {
		return User{}, ErrNotFound
	}
	return m.users[id], nil
}

func (m *Memory) PutSession(_ context.Context, s Session) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if old, ok := m.sessions[s.ID]; ok {
		delete(m.accessIndex, old.AccessHash)
		delete(m.refreshIndex, old.RefreshHash)
		if old.PrevRefreshHash != "" {
			delete(m.prevRefreshIndex, old.PrevRefreshHash)
		}
	}
	m.sessions[s.ID] = s
	if s.AccessHash != "" {
		m.accessIndex[s.AccessHash] = s.ID
	}
	if s.RefreshHash != "" {
		m.refreshIndex[s.RefreshHash] = s.ID
	}
	if s.PrevRefreshHash != "" {
		m.prevRefreshIndex[s.PrevRefreshHash] = s.ID
	}
	return nil
}

func (m *Memory) CompareAndSwapSession(_ context.Context, prev, next Session) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	old, ok := m.sessions[prev.ID]
	if !ok || old != prev {
		return false, nil
	}
	if old.Revoked && !next.Revoked {
		return false, nil
	}
	if old.AccessHash != "" {
		delete(m.accessIndex, old.AccessHash)
	}
	if old.RefreshHash != "" {
		delete(m.refreshIndex, old.RefreshHash)
	}
	if old.PrevRefreshHash != "" {
		delete(m.prevRefreshIndex, old.PrevRefreshHash)
	}
	m.sessions[next.ID] = next
	if next.AccessHash != "" {
		m.accessIndex[next.AccessHash] = next.ID
	}
	if next.RefreshHash != "" {
		m.refreshIndex[next.RefreshHash] = next.ID
	}
	if next.PrevRefreshHash != "" {
		m.prevRefreshIndex[next.PrevRefreshHash] = next.ID
	}
	return true, nil
}

func (m *Memory) GetSession(_ context.Context, id string) (Session, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	s, ok := m.sessions[id]
	if !ok {
		return Session{}, ErrNotFound
	}
	return s, nil
}

func (m *Memory) GetSessionByAccessHash(_ context.Context, hash string) (Session, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	id, ok := m.accessIndex[hash]
	if !ok {
		return Session{}, ErrNotFound
	}
	return m.sessions[id], nil
}

func (m *Memory) GetSessionByRefreshHash(_ context.Context, hash string) (Session, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	id, ok := m.refreshIndex[hash]
	if !ok {
		return Session{}, ErrNotFound
	}
	return m.sessions[id], nil
}

func (m *Memory) GetSessionByPrevRefreshHash(_ context.Context, hash string) (Session, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	id, ok := m.prevRefreshIndex[hash]
	if !ok {
		return Session{}, ErrNotFound
	}
	return m.sessions[id], nil
}

func (m *Memory) ListSessionsByUser(_ context.Context, userID string) ([]Session, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	var out []Session
	for _, s := range m.sessions {
		if s.UserID == userID && !s.Revoked {
			out = append(out, s)
		}
	}
	return out, nil
}

func (m *Memory) RevokeSessionFamily(_ context.Context, familyID string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for id, s := range m.sessions {
		if s.FamilyID == familyID {
			s.Revoked = true
			m.sessions[id] = s
			delete(m.accessIndex, s.AccessHash)
			delete(m.refreshIndex, s.RefreshHash)
		}
	}
	return nil
}

func (m *Memory) PutOTP(_ context.Context, o OTP) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.otps[otpKey(o.Purpose, o.Target)] = o
	return nil
}

func (m *Memory) CompareAndSwapOTP(_ context.Context, next OTP, expectRev int64, exists bool) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	cur, ok := m.otps[otpKey(next.Purpose, next.Target)]
	if !exists {
		if ok {
			return false, nil
		}
	} else if !ok || cur.Rev != expectRev {
		return false, nil
	}
	m.otps[otpKey(next.Purpose, next.Target)] = next
	return true, nil
}

func (m *Memory) GetOTP(_ context.Context, purpose, target string) (OTP, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	o, ok := m.otps[otpKey(purpose, target)]
	if !ok {
		return OTP{}, ErrNotFound
	}
	return o, nil
}

func (m *Memory) PutMagic(_ context.Context, ml MagicLink) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.magic[ml.TokenHash] = ml
	return nil
}

func (m *Memory) GetMagic(_ context.Context, tokenHash string) (MagicLink, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	ml, ok := m.magic[tokenHash]
	if !ok {
		return MagicLink{}, ErrNotFound
	}
	return ml, nil
}

func (m *Memory) IncrRate(_ context.Context, key string, window time.Duration, limit int) (int, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	now := time.Now().UTC()
	b, ok := m.rates[key]
	if !ok || now.After(b.ExpiresAt) {
		b = RateBucket{Key: key, Count: 0, ExpiresAt: now.Add(window)}
	}
	b.Count++
	m.rates[key] = b
	if b.Count > limit {
		return b.Count, ErrConflict
	}
	return b.Count, nil
}

func (m *Memory) PeekRate(_ context.Context, key string) (int, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	b, ok := m.rates[key]
	if !ok || time.Now().UTC().After(b.ExpiresAt) {
		return 0, nil
	}
	return b.Count, nil
}

func (m *Memory) RateWindowEnd(_ context.Context, key string) (time.Time, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	b, ok := m.rates[key]
	if !ok || time.Now().UTC().After(b.ExpiresAt) {
		return time.Time{}, nil
	}
	return b.ExpiresAt, nil
}

func (m *Memory) PutBusiness(_ context.Context, b Business) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.businesses[b.ID] = b
	return nil
}

func (m *Memory) GetBusiness(_ context.Context, id string) (Business, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	b, ok := m.businesses[id]
	if !ok {
		return Business{}, ErrNotFound
	}
	return b, nil
}

func (m *Memory) ListBusinessesForUser(_ context.Context, userID string) ([]Business, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	var out []Business
	for _, mem := range m.members {
		if mem.UserID == userID && mem.Status != MemberRemoved {
			if b, ok := m.businesses[mem.BusinessID]; ok {
				out = append(out, b)
			}
		}
	}
	return out, nil
}

func (m *Memory) PutMember(_ context.Context, mem Member) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.members[memberKey(mem.BusinessID, mem.UserID)] = mem
	return nil
}

func (m *Memory) GetMember(_ context.Context, businessID, userID string) (Member, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	mem, ok := m.members[memberKey(businessID, userID)]
	if !ok {
		return Member{}, ErrNotFound
	}
	return mem, nil
}

func (m *Memory) ListMembers(_ context.Context, businessID string) ([]Member, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	var out []Member
	for _, mem := range m.members {
		if mem.BusinessID == businessID {
			out = append(out, mem)
		}
	}
	return out, nil
}

func (m *Memory) ListMembersWithSpecimens(ctx context.Context, businessID string) ([]Member, map[string]Specimen, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	var out []Member
	for _, mem := range m.members {
		if mem.BusinessID == businessID {
			out = append(out, mem)
		}
	}
	specs := map[string]Specimen{}
	for _, mem := range out {
		if sp, ok := m.specimens[specKey(businessID, mem.UserID)]; ok {
			specs[mem.UserID] = sp
		}
	}
	return out, specs, nil
}

func (m *Memory) ListMemberships(_ context.Context, userID string) ([]Member, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	var out []Member
	for _, mem := range m.members {
		if mem.UserID == userID {
			out = append(out, mem)
		}
	}
	return out, nil
}

func (m *Memory) PutInvite(_ context.Context, inv Invite) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.invites[inv.ID] = inv
	m.inviteTok[inv.TokenHash] = inv.ID
	return nil
}

func (m *Memory) GetInvite(_ context.Context, id string) (Invite, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	inv, ok := m.invites[id]
	if !ok {
		return Invite{}, ErrNotFound
	}
	return inv, nil
}

func (m *Memory) GetInviteByTokenHash(_ context.Context, hash string) (Invite, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	id, ok := m.inviteTok[hash]
	if !ok {
		return Invite{}, ErrNotFound
	}
	return m.invites[id], nil
}

func (m *Memory) ListInvites(_ context.Context, businessID string) ([]Invite, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	var out []Invite
	for _, inv := range m.invites {
		if inv.BusinessID == businessID {
			out = append(out, inv)
		}
	}
	return out, nil
}

func (m *Memory) PutSpecimen(_ context.Context, s Specimen) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.specimens[specKey(s.BusinessID, s.UserID)] = s
	return nil
}

func (m *Memory) CompareAndSwapSpecimen(_ context.Context, next Specimen, prev *Specimen) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	k := specKey(next.BusinessID, next.UserID)
	cur, ok := m.specimens[k]
	if prev == nil {
		if ok {
			return false, nil
		}
	} else if !ok || cur != *prev {
		return false, nil
	}
	m.specimens[k] = next
	return true, nil
}

func (m *Memory) GetSpecimen(_ context.Context, businessID, userID string) (Specimen, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	s, ok := m.specimens[specKey(businessID, userID)]
	if !ok {
		return Specimen{}, ErrNotFound
	}
	return s, nil
}

func (m *Memory) PutSpecimenVersion(_ context.Context, v SpecimenVersion) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	k := specKey(v.BusinessID, v.UserID)
	m.versions[k] = append(m.versions[k], v)
	return nil
}

func (m *Memory) ListSpecimenVersions(_ context.Context, businessID, userID string) ([]SpecimenVersion, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	src := m.versions[specKey(businessID, userID)]
	out := make([]SpecimenVersion, len(src))
	copy(out, src)
	return out, nil
}

func (m *Memory) PutTemplate(_ context.Context, t Template) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.templates[tmplKey(t.BusinessID, t.ID)] = t
	return nil
}

func (m *Memory) GetTemplate(_ context.Context, businessID, id string) (Template, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	t, ok := m.templates[tmplKey(businessID, id)]
	if !ok {
		return Template{}, ErrNotFound
	}
	return t, nil
}

func (m *Memory) ListTemplates(_ context.Context, businessID string) ([]Template, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	var out []Template
	for _, t := range m.templates {
		if t.BusinessID == businessID {
			out = append(out, t)
		}
	}
	return out, nil
}

func (m *Memory) PutPackage(_ context.Context, p Package) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	nextCodes := map[string]bool{}
	for _, c := range p.AllShortCodes() {
		nextCodes[c] = true
	}
	if old, ok := m.packages[pkgKey(p.BusinessID, p.ID)]; ok {
		for _, c := range old.AllShortCodes() {
			if !nextCodes[c] {
				delete(m.codeIndex, c)
			}
		}
	}
	m.packages[pkgKey(p.BusinessID, p.ID)] = p.Clone()
	for _, c := range p.AllShortCodes() {
		m.codeIndex[c] = pkgKey(p.BusinessID, p.ID)
	}
	m.indexSignerPackageLocked(p)
	return nil
}

func (m *Memory) GetPackage(_ context.Context, businessID, id string) (Package, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	p, ok := m.packages[pkgKey(businessID, id)]
	if !ok {
		return Package{}, ErrNotFound
	}
	return p.Clone(), nil
}

func (m *Memory) GetPackageByCode(_ context.Context, code string) (Package, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	k, ok := m.codeIndex[code]
	if !ok {
		return Package{}, ErrNotFound
	}
	return m.packages[k].Clone(), nil
}

func (m *Memory) ListPackages(_ context.Context, businessID string) ([]Package, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	var out []Package
	for _, p := range m.packages {
		if p.BusinessID == businessID {
			out = append(out, p.Clone())
		}
	}
	return out, nil
}

func (m *Memory) AppendAudit(_ context.Context, e AuditEvent) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, existing := range m.audit[e.PackageID] {
		if existing.ID == e.ID {
			return ErrAuditImmutable
		}
	}
	m.audit[e.PackageID] = append(m.audit[e.PackageID], e)
	return nil
}

func (m *Memory) ListAudit(_ context.Context, packageID string) ([]AuditEvent, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	src := m.audit[packageID]
	out := make([]AuditEvent, len(src))
	copy(out, src)
	return out, nil
}

func (m *Memory) LastAudit(_ context.Context, packageID string) (AuditEvent, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	src := m.audit[packageID]
	if len(src) == 0 {
		return AuditEvent{}, ErrNotFound
	}
	return src[len(src)-1], nil
}

func (m *Memory) PutAPIKey(_ context.Context, k APIKey) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.apiKeys[k.ID] = k
	m.apiHash[k.Hash] = k.ID
	return nil
}

func (m *Memory) GetAPIKeyByHash(_ context.Context, hash string) (APIKey, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	id, ok := m.apiHash[hash]
	if !ok {
		return APIKey{}, ErrNotFound
	}
	k := m.apiKeys[id]
	if k.Deleted {
		return APIKey{}, ErrNotFound
	}
	return k, nil
}

func (m *Memory) ListAPIKeys(_ context.Context, businessID string) ([]APIKey, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	var out []APIKey
	for _, k := range m.apiKeys {
		if k.BusinessID == businessID {
			out = append(out, k)
		}
	}
	return out, nil
}

func (m *Memory) PutWebhook(_ context.Context, w Webhook) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.webhooks[w.BusinessID+"/"+w.ID] = w
	return nil
}

func (m *Memory) ListWebhooks(_ context.Context, businessID string) ([]Webhook, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	var out []Webhook
	for _, w := range m.webhooks {
		if w.BusinessID == businessID {
			out = append(out, w)
		}
	}
	return out, nil
}

func (m *Memory) GetWebhook(_ context.Context, businessID, id string) (Webhook, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	w, ok := m.webhooks[businessID+"/"+id]
	if !ok {
		return Webhook{}, ErrNotFound
	}
	return w, nil
}

func (m *Memory) DeleteWebhook(_ context.Context, businessID, id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.webhooks, businessID+"/"+id)
	return nil
}

func (m *Memory) PutTitleAlert(_ context.Context, a TitleAlert) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.alerts[a.BusinessID] = append(m.alerts[a.BusinessID], a)
	return nil
}

func (m *Memory) ListTitleAlerts(_ context.Context, businessID string) ([]TitleAlert, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	src := m.alerts[businessID]
	out := make([]TitleAlert, len(src))
	copy(out, src)
	return out, nil
}

func (m *Memory) ClearTitleAlerts(_ context.Context, businessID string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.alerts, businessID)
	return nil
}

func (m *Memory) PutBlob(_ context.Context, b Blob) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	cp := make([]byte, len(b.Bytes))
	copy(cp, b.Bytes)
	b.Bytes = cp
	m.blobs[b.Key] = b
	return nil
}

func (m *Memory) GetBlob(_ context.Context, key string) (Blob, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	b, ok := m.blobs[key]
	if !ok {
		return Blob{}, ErrNotFound
	}
	return b, nil
}

func (m *Memory) DeleteBlob(_ context.Context, key string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.blobs, key)
	return nil
}
