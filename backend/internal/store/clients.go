package store

import (
	"fmt"
	"strconv"
	"strings"
	"time"
)

// MaxClientCount is the maximum number of separate clients one template or
// package may require.
const MaxClientCount = 10

// EffectiveClientCount returns the number of clients a template or snapshot
// expects (0 or negative means 1, matching templates saved before multi-client
// support existed).
func EffectiveClientCount(n int) int {
	if n <= 1 {
		return 1
	}
	if n > MaxClientCount {
		return MaxClientCount
	}
	return n
}

// IsCompanyParty reports whether party names the company signer.
func IsCompanyParty(party string) bool {
	return strings.EqualFold(strings.TrimSpace(party), "company")
}

// PartyClientIndex returns:
//   - 0 for "company"
//   - 1 for "", "client", or "client:1"
//   - 2..MaxClientCount for "client:2" .. "client:10"
//   - -1 for anything else
func PartyClientIndex(party string) int {
	p := strings.ToLower(strings.TrimSpace(party))
	if p == "" || p == "client" || p == "client:1" {
		return 1
	}
	if p == "company" {
		return 0
	}
	if strings.HasPrefix(p, "client:") {
		n, err := strconv.Atoi(strings.TrimPrefix(p, "client:"))
		if err == nil && n >= 1 && n <= MaxClientCount {
			return n
		}
	}
	return -1
}

// IsClientParty reports whether party names any client (1..MaxClientCount).
func IsClientParty(party string) bool {
	return PartyClientIndex(party) >= 1
}

// ClientParty returns the canonical Field.Party string for 1-based client index.
// Client 1 stays "client" for full backward compatibility with existing
// templates, snapshots, and API callers.
func ClientParty(index int) string {
	if index <= 1 {
		return "client"
	}
	return fmt.Sprintf("client:%d", index)
}

// NormalizeParty validates and canonicalizes a Field.Party value.
func NormalizeParty(party string) (string, error) {
	if IsCompanyParty(party) {
		return "company", nil
	}
	idx := PartyClientIndex(party)
	if idx < 1 {
		return "", fmt.Errorf("invalid field party %q: use company, client, or client:1..client:%d", party, MaxClientCount)
	}
	return ClientParty(idx), nil
}

// ClientRoleLabel returns a human-friendly label for 1-based client index.
// When a custom role is set (for example "Tenant"), it returns "Tenant (Client 1)"
// if multi is true or "Tenant" if solo, otherwise "Client 1".
func ClientRoleLabel(index int, roles []string) string {
	if index < 1 {
		index = 1
	}
	role := ""
	if index-1 < len(roles) {
		role = strings.TrimSpace(roles[index-1])
	}
	if role != "" {
		return fmt.Sprintf("Client %d (%s)", index, role)
	}
	return fmt.Sprintf("Client %d", index)
}

// ClientRoleName returns the trimmed custom role for 1-based client index, or "".
func ClientRoleName(index int, roles []string) string {
	if index < 1 || index-1 >= len(roles) {
		return ""
	}
	return strings.TrimSpace(roles[index-1])
}

// PageInitialsFieldID returns the AppliedMark.FieldID used for page-corner
// initials for 1-based clientIndex. Client 1 stays "page-initials" for
// backward compatibility.
func PageInitialsFieldID(clientIndex int) string {
	if clientIndex <= 1 {
		return "page-initials"
	}
	return fmt.Sprintf("page-initials:%d", clientIndex)
}

// PageInitialsClientIndex parses a page-initials mark FieldID and returns the
// 1-based client index, or 0 if fieldID is not a page-initials mark.
func PageInitialsClientIndex(fieldID string) int {
	if fieldID == "page-initials" || fieldID == "page-initials:1" {
		return 1
	}
	if strings.HasPrefix(fieldID, "page-initials:") {
		n, err := strconv.Atoi(strings.TrimPrefix(fieldID, "page-initials:"))
		if err == nil && n >= 1 && n <= MaxClientCount {
			return n
		}
	}
	return 0
}

// EffectiveClientCount returns the number of clients this template requires.
func (t Template) EffectiveClientCount() int {
	n := EffectiveClientCount(t.ClientCount)
	for _, f := range t.Fields {
		if idx := PartyClientIndex(f.Party); idx > n {
			n = idx
		}
	}
	return n
}

// EffectiveClientCount returns the number of clients this document snapshot requires.
func (d DocumentSnapshot) EffectiveClientCount() int {
	n := EffectiveClientCount(d.ClientCount)
	for _, f := range d.Fields {
		if idx := PartyClientIndex(f.Party); idx > n {
			n = idx
		}
	}
	return n
}

// IncludesClient reports whether this agreement involves 1-based clientIndex.
func (d DocumentSnapshot) IncludesClient(clientIndex int) bool {
	if clientIndex <= 1 {
		return true
	}
	if d.EffectiveClientCount() >= clientIndex {
		return true
	}
	for _, f := range d.Fields {
		if PartyClientIndex(f.Party) == clientIndex {
			return true
		}
	}
	return false
}

// EffectiveClientCount returns the highest client count across the snapshot.
func (s PackageSnapshot) EffectiveClientCount() int {
	n := EffectiveClientCount(s.ClientCount)
	for _, d := range s.Documents {
		if dn := d.EffectiveClientCount(); dn > n {
			n = dn
		}
	}
	return n
}

// RoleForClient returns the custom role for 1-based clientIndex from the snapshot.
func (s PackageSnapshot) RoleForClient(clientIndex int) string {
	if r := ClientRoleName(clientIndex, s.ClientRoles); r != "" {
		return r
	}
	for _, d := range s.Documents {
		if r := ClientRoleName(clientIndex, d.ClientRoles); r != "" {
			return r
		}
	}
	return ""
}

// EffectiveClients returns the package's client list. For legacy packages
// created before Clients existed, it synthesizes a 1-client entry from the
// top-level Client* and ShortCode fields.
func (p Package) EffectiveClients() []PackageClient {
	if len(p.Clients) > 0 {
		out := make([]PackageClient, len(p.Clients))
		for i, c := range p.Clients {
			cp := c
			if cp.Index <= 0 {
				cp.Index = i + 1
			}
			if c.OpenedAt != nil {
				t := *c.OpenedAt
				cp.OpenedAt = &t
			}
			if c.CompletedAt != nil {
				t := *c.CompletedAt
				cp.CompletedAt = &t
			}
			if c.DeclinedAt != nil {
				t := *c.DeclinedAt
				cp.DeclinedAt = &t
			}
			out[i] = cp
		}
		return out
	}
	c := PackageClient{
		Index:        1,
		Name:         p.ClientName,
		Email:        p.ClientEmail,
		Phone:        p.ClientPhone,
		ShortCode:    p.ShortCode,
		PINProtected: p.PINProtected,
		PINHash:      p.PINHash,
		ExpiresAt:    p.ExpiresAt,
		Consented:    p.Consented,
	}
	if p.ClientCompletedAt != nil {
		t := *p.ClientCompletedAt
		c.CompletedAt = &t
	}
	return []PackageClient{c}
}

// AllShortCodes returns all distinct non-empty short codes on this package.
func (p Package) AllShortCodes() []string {
	seen := map[string]bool{}
	var out []string
	add := func(code string) {
		if code != "" && !seen[code] {
			seen[code] = true
			out = append(out, code)
		}
	}
	add(p.ShortCode)
	for _, c := range p.Clients {
		add(c.ShortCode)
	}
	return out
}

// ClientByCode finds the client record owning code and its 1-based index.
func (p Package) ClientByCode(code string) (PackageClient, int, bool) {
	if code == "" {
		return PackageClient{}, 0, false
	}
	clients := p.EffectiveClients()
	for i, c := range clients {
		if c.ShortCode == code {
			idx := c.Index
			if idx <= 0 {
				idx = i + 1
			}
			return c, idx, true
		}
	}
	// Legacy fallback: an older CODE# link pointing to a 1-client package
	// still resolves to Client 1 even if p.ShortCode was later replaced.
	if len(clients) == 1 {
		return clients[0], 1, true
	}
	return PackageClient{}, 0, false
}

// AllClientsCompleted reports whether every client on the package has finished signing.
func (p Package) AllClientsCompleted() bool {
	if len(p.Clients) == 0 {
		return p.ClientCompletedAt != nil
	}
	for _, c := range p.Clients {
		if c.CompletedAt == nil {
			return false
		}
	}
	return true
}

// SyncLegacyClientFields mirrors Client 1 onto the legacy top-level fields so
// existing 1-client callers, views, and queries keep working seamlessly.
func (p *Package) SyncLegacyClientFields() {
	if len(p.Clients) == 0 {
		return
	}
	c0 := p.Clients[0]
	p.ClientName = c0.Name
	p.ClientEmail = c0.Email
	p.ClientPhone = c0.Phone
	if c0.ShortCode != "" {
		p.ShortCode = c0.ShortCode
	}
	if len(p.Clients) == 1 {
		p.PINProtected = c0.PINProtected
		p.PINHash = c0.PINHash
		p.Consented = c0.Consented
		if !c0.ExpiresAt.IsZero() {
			p.ExpiresAt = c0.ExpiresAt
		}
		if c0.CompletedAt != nil {
			t := *c0.CompletedAt
			p.ClientCompletedAt = &t
		} else {
			p.ClientCompletedAt = nil
		}
	} else {
		// Multi-client: top-level PINProtected is true if any client has a PIN;
		// top-level ExpiresAt is the latest expiry across clients;
		// top-level Consented is true if all clients consented;
		// top-level ClientCompletedAt is set only when all clients have completed.
		anyPIN := false
		allConsented := true
		allCompleted := true
		var latestExp time.Time
		var latestComp time.Time
		for _, c := range p.Clients {
			if c.PINProtected || c.PINHash != "" {
				anyPIN = true
			}
			if !c.Consented {
				allConsented = false
			}
			if c.ExpiresAt.After(latestExp) {
				latestExp = c.ExpiresAt
			}
			if c.CompletedAt == nil {
				allCompleted = false
			} else if c.CompletedAt.After(latestComp) {
				latestComp = *c.CompletedAt
			}
		}
		p.PINProtected = anyPIN
		p.PINHash = c0.PINHash
		p.Consented = allConsented
		if !latestExp.IsZero() {
			p.ExpiresAt = latestExp
		}
		if allCompleted && !latestComp.IsZero() {
			t := latestComp
			p.ClientCompletedAt = &t
		} else {
			p.ClientCompletedAt = nil
		}
	}
}
