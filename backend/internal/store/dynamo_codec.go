package store

import (
	"encoding/json"
	"time"
)

// Storage-only codecs for models that contain json:"-" fields.
// API responses still marshal the model types directly so json:"-" continues
// to keep hashes and secrets out of HTTP responses.

type userStorage struct {
	User
	PasswordHash   string   `json:"passwordHash,omitempty"`
	TOTPSecretEnc  string   `json:"totpSecretEnc,omitempty"`
	RecoveryHashes []string `json:"recoveryHashes,omitempty"`
}

func encodeUser(u User) (string, error) {
	b, err := json.Marshal(userStorage{
		User:           u,
		PasswordHash:   u.PasswordHash,
		TOTPSecretEnc:  u.TOTPSecretEnc,
		RecoveryHashes: u.RecoveryHashes,
	})
	return string(b), err
}

func decodeUser(data string) (User, error) {
	var st userStorage
	if err := json.Unmarshal([]byte(data), &st); err != nil {
		return User{}, err
	}
	u := st.User
	u.PasswordHash = st.PasswordHash
	u.TOTPSecretEnc = st.TOTPSecretEnc
	u.RecoveryHashes = st.RecoveryHashes
	return u, nil
}

type sessionStorage struct {
	Session
	AccessHash       string `json:"accessHash,omitempty"`
	RefreshHash      string `json:"refreshHash,omitempty"`
	PrevRefreshHash  string `json:"prevRefreshHash,omitempty"`
	RefreshEnc       string `json:"refreshEnc,omitempty"`
	RefreshRotatedAt string `json:"refreshRotatedAt,omitempty"`
}

func encodeSession(s Session) (string, error) {
	st := sessionStorage{
		Session:         s,
		AccessHash:      s.AccessHash,
		RefreshHash:     s.RefreshHash,
		PrevRefreshHash: s.PrevRefreshHash,
		RefreshEnc:      s.RefreshEnc,
	}
	if !s.RefreshRotatedAt.IsZero() {
		st.RefreshRotatedAt = s.RefreshRotatedAt.UTC().Format(time.RFC3339Nano)
	}
	b, err := json.Marshal(st)
	return string(b), err
}

func decodeSession(data string) (Session, error) {
	var st sessionStorage
	if err := json.Unmarshal([]byte(data), &st); err != nil {
		return Session{}, err
	}
	s := st.Session
	s.AccessHash = st.AccessHash
	s.RefreshHash = st.RefreshHash
	s.PrevRefreshHash = st.PrevRefreshHash
	s.RefreshEnc = st.RefreshEnc
	if st.RefreshRotatedAt != "" {
		if t, err := time.Parse(time.RFC3339Nano, st.RefreshRotatedAt); err == nil {
			s.RefreshRotatedAt = t.UTC()
		}
	}
	return s, nil
}

type magicLinkStorage struct {
	MagicLink
	TokenHash string `json:"tokenHash,omitempty"`
}

func encodeMagicLink(m MagicLink) (string, error) {
	b, err := json.Marshal(magicLinkStorage{
		MagicLink: m,
		TokenHash: m.TokenHash,
	})
	return string(b), err
}

func decodeMagicLink(data string) (MagicLink, error) {
	var st magicLinkStorage
	if err := json.Unmarshal([]byte(data), &st); err != nil {
		return MagicLink{}, err
	}
	m := st.MagicLink
	m.TokenHash = st.TokenHash
	return m, nil
}

type inviteStorage struct {
	Invite
	TokenHash string `json:"tokenHash,omitempty"`
}

func encodeInvite(inv Invite) (string, error) {
	b, err := json.Marshal(inviteStorage{
		Invite:    inv,
		TokenHash: inv.TokenHash,
	})
	return string(b), err
}

func decodeInvite(data string) (Invite, error) {
	var st inviteStorage
	if err := json.Unmarshal([]byte(data), &st); err != nil {
		return Invite{}, err
	}
	inv := st.Invite
	inv.TokenHash = st.TokenHash
	return inv, nil
}

type packageStorage struct {
	Package
	PINHash         string         `json:"pinHash,omitempty"`
	ClientPINHashes map[int]string `json:"clientPinHashes,omitempty"`
}

func encodePackage(p Package) (string, error) {
	var cPins map[int]string
	for i, c := range p.Clients {
		if c.PINHash != "" {
			if cPins == nil {
				cPins = map[int]string{}
			}
			idx := c.Index
			if idx <= 0 {
				idx = i + 1
			}
			cPins[idx] = c.PINHash
		}
	}
	b, err := json.Marshal(packageStorage{
		Package:         p,
		PINHash:         p.PINHash,
		ClientPINHashes: cPins,
	})
	return string(b), err
}

func decodePackage(data string) (Package, error) {
	var st packageStorage
	if err := json.Unmarshal([]byte(data), &st); err != nil {
		return Package{}, err
	}
	p := st.Package
	p.PINHash = st.PINHash
	if len(st.ClientPINHashes) > 0 {
		for i := range p.Clients {
			idx := p.Clients[i].Index
			if idx <= 0 {
				idx = i + 1
			}
			if h, ok := st.ClientPINHashes[idx]; ok {
				p.Clients[i].PINHash = h
			}
		}
	}
	return p, nil
}

type apiKeyStorage struct {
	APIKey
	Hash string `json:"hash,omitempty"`
}

func encodeAPIKey(k APIKey) (string, error) {
	b, err := json.Marshal(apiKeyStorage{
		APIKey: k,
		Hash:   k.Hash,
	})
	return string(b), err
}

func decodeAPIKey(data string) (APIKey, error) {
	var st apiKeyStorage
	if err := json.Unmarshal([]byte(data), &st); err != nil {
		return APIKey{}, err
	}
	k := st.APIKey
	k.Hash = st.Hash
	return k, nil
}

type webhookStorage struct {
	Webhook
	Secret string `json:"secret,omitempty"`
}

func encodeWebhook(w Webhook) (string, error) {
	b, err := json.Marshal(webhookStorage{
		Webhook: w,
		Secret:  w.Secret,
	})
	return string(b), err
}

func decodeWebhook(data string) (Webhook, error) {
	var st webhookStorage
	if err := json.Unmarshal([]byte(data), &st); err != nil {
		return Webhook{}, err
	}
	w := st.Webhook
	w.Secret = st.Secret
	return w, nil
}
