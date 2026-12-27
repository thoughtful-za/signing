package store

import (
	"strconv"
	"strings"
	"time"
	"unicode"
)

// SignerIndexEntry points from a verified identity to one package the person signed.
type SignerIndexEntry struct {
	BusinessID  string    `json:"businessId"`
	PackageID   string    `json:"packageId"`
	ClientIndex int       `json:"clientIndex,omitempty"`
	Kind        string    `json:"kind"` // "client" or "company"
	SignedAt    time.Time `json:"signedAt"`
}

// SignerBackfillState records whether packages signed before the index existed
// have been copied into the signer lookup records.
type SignerBackfillState struct {
	Done      bool      `json:"done"`
	CursorPK  string    `json:"cursorPk,omitempty"`
	CursorSK  string    `json:"cursorSk,omitempty"`
	UpdatedAt time.Time `json:"updatedAt"`
}

const (
	SignerKindClient  = "client"
	SignerKindCompany = "company"
)

// NormalizeSignerEmail lowercases and trims an email for matching.
func NormalizeSignerEmail(email string) string {
	return strings.ToLower(strings.TrimSpace(email))
}

// NormalizeSignerPhone converts a stored client or account phone to E.164 when
// it can, so "071 234 5678" matches "+27712345678".
func NormalizeSignerPhone(phone string) string {
	raw := strings.TrimSpace(phone)
	if raw == "" {
		return ""
	}
	cleaned := strings.ReplaceAll(raw, "(0)", "")
	var digits strings.Builder
	for _, r := range cleaned {
		if unicode.IsDigit(r) {
			digits.WriteRune(r)
		}
	}
	d := digits.String()
	if d == "" {
		return ""
	}
	if strings.HasPrefix(cleaned, "+") {
		if strings.HasPrefix(d, "270") && len(d) == 12 {
			d = "27" + d[3:]
		}
		return "+" + d
	}
	if strings.HasPrefix(d, "00") && len(d) > 9 {
		return "+" + d[2:]
	}
	if strings.HasPrefix(d, "0") && len(d) == 10 {
		return "+27" + d[1:]
	}
	if strings.HasPrefix(d, "27") && len(d) == 11 {
		return "+" + d
	}
	if len(d) >= 7 && len(d) <= 15 {
		return "+" + d
	}
	return ""
}

// PackageFullySigned reports whether the package is finished and sealed.
// Only a fully signed package that was moved to Trash earlier comes back.
func PackageFullySigned(p Package) bool {
	return p.Status == PkgSigned
}

// PackageInTrash reports whether a package is in Trash. A fully signed package
// is never treated as trashed, even if an older delete flag is still stored.
// An older delete flag on a package that was never finished keeps it in Trash,
// so its signing link stays closed.
func PackageInTrash(p Package) bool {
	return p.DeletedAt != nil && !PackageFullySigned(p)
}

// PackageHasBeenSigned reports whether at least one party has completed signing.
// Once that happens the package is kept forever and cannot be moved to Trash.
// A client who only placed a mark and did not finish does not count.
func PackageHasBeenSigned(p Package) bool {
	switch p.Status {
	case PkgPendingReview, PkgSigned:
		return true
	}
	if p.ClientCompletedAt != nil {
		return true
	}
	if p.CompanySignedBy != "" || len(p.CompanyDocSigns) > 0 {
		return true
	}
	for _, c := range p.EffectiveClients() {
		if c.CompletedAt != nil {
			return true
		}
	}
	return false
}

// ClientHasSigned reports whether this 1-based client finished their part.
func ClientHasSigned(p Package, clientIndex int) bool {
	clients := p.EffectiveClients()
	for i, c := range clients {
		idx := c.Index
		if idx <= 0 {
			idx = i + 1
		}
		if idx == clientIndex {
			return c.CompletedAt != nil
		}
	}
	return false
}

// SignerIndexEntries returns the lookup rows that should exist for a package.
func SignerIndexEntries(p Package) []signerIndexWrite {
	var out []signerIndexWrite
	seen := map[string]bool{}
	add := func(pk, sk string, e SignerIndexEntry) {
		k := pk + "\x00" + sk
		if seen[k] {
			return
		}
		seen[k] = true
		out = append(out, signerIndexWrite{PK: pk, SK: sk, Entry: e})
	}
	clients := p.EffectiveClients()
	for i, c := range clients {
		idx := c.Index
		if idx <= 0 {
			idx = i + 1
		}
		if c.CompletedAt == nil {
			continue
		}
		entry := SignerIndexEntry{
			BusinessID: p.BusinessID, PackageID: p.ID, ClientIndex: idx,
			Kind: SignerKindClient, SignedAt: c.CompletedAt.UTC(),
		}
		sk := signerIndexSK(p.BusinessID, p.ID, "C", idx)
		if email := NormalizeSignerEmail(c.Email); email != "" {
			add("SIGNEREMAIL#"+email, sk, entry)
		}
		if phone := NormalizeSignerPhone(c.Phone); phone != "" {
			add("SIGNERPHONE#"+phone, sk, entry)
		}
	}
	return out
}

type signerIndexWrite struct {
	PK    string
	SK    string
	Entry SignerIndexEntry
}

func signerIndexSK(businessID, packageID, kind string, clientIndex int) string {
	if kind == "CO" {
		return "BIZ#" + businessID + "#PKG#" + packageID + "#CO"
	}
	return "BIZ#" + businessID + "#PKG#" + packageID + "#C#" + strconv.Itoa(clientIndex)
}

// IdentityMatch is one way a signed-in person is tied to a package.
type IdentityMatch struct {
	ClientIndex int
	Kind        string
}

// MatchSignedPackage returns how user is tied to package p as a client, using
// only identities the account has verified. Company signatures stay in the
// business workspace and are not part of personal history. An empty result
// means no match.
func MatchSignedPackage(u User, p Package) []IdentityMatch {
	var out []IdentityMatch
	email := ""
	if u.EmailVerified {
		email = NormalizeSignerEmail(u.Email)
	}
	phone := ""
	if u.PhoneVerified {
		phone = NormalizeSignerPhone(u.Phone)
	}
	clients := p.EffectiveClients()
	for i, c := range clients {
		idx := c.Index
		if idx <= 0 {
			idx = i + 1
		}
		if c.CompletedAt == nil {
			continue
		}
		emailOK := email != "" && NormalizeSignerEmail(c.Email) == email
		phoneOK := phone != "" && NormalizeSignerPhone(c.Phone) == phone && NormalizeSignerPhone(c.Phone) != ""
		if emailOK || phoneOK {
			out = append(out, IdentityMatch{ClientIndex: idx, Kind: SignerKindClient})
		}
	}
	return out
}

// ClientIndexesForUser returns the 1-based client slots this user signed.
func ClientIndexesForUser(u User, p Package) []int {
	var out []int
	seen := map[int]bool{}
	for _, m := range MatchSignedPackage(u, p) {
		if m.Kind == SignerKindClient && m.ClientIndex > 0 && !seen[m.ClientIndex] {
			seen[m.ClientIndex] = true
			out = append(out, m.ClientIndex)
		}
	}
	return out
}

// UserSignedPackage reports whether the signed-in user may see this package
// in their signed-document history.
func UserSignedPackage(u User, p Package) bool {
	return len(MatchSignedPackage(u, p)) > 0
}
