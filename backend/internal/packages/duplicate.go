package packages

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/thoughtful-za/signing/internal/audit"
	"github.com/thoughtful-za/signing/internal/business"
	"github.com/thoughtful-za/signing/internal/crypto"
	"github.com/thoughtful-za/signing/internal/limits"
	"github.com/thoughtful-za/signing/internal/pdf"
	"github.com/thoughtful-za/signing/internal/store"
	"github.com/thoughtful-za/signing/internal/templates"
)

// Duplicating a package for a different client.
//
// A duplicate is always a new draft. It keeps the agreements, their order and
// the settings of the original, and the values the team filled in, but nothing
// the client filled in or signed. It cannot be sent until the team confirms
// they checked the carried-over values (DuplicateNeedsCheck).

// ErrDuplicateChoice is returned when the wording changed and the caller did
// not choose which wording to use.
type DuplicateError struct {
	Msg    string
	Status int
	Code   string
	Extra  map[string]any
}

func (e *DuplicateError) Error() string { return e.Msg }

func dupErr(status int, code, msg string) *DuplicateError {
	return &DuplicateError{Msg: msg, Status: status, Code: code}
}

// DuplicateClient is one client of a package, as the duplicate sees it.
// Today a package has one client, kept in the top-level client fields. When
// packages hold several clients, packageClients reads them all.
type DuplicateClient struct {
	Index int    `json:"index"`
	Role  string `json:"role,omitempty"`
	Name  string `json:"name"`
	Email string `json:"email"`
	Phone string `json:"phone"`
	pin   bool
	// PINNeeded is true when this client of a duplicate still needs a new PIN.
	PINNeeded bool `json:"pinNeeded,omitempty"`
}

func packageClients(p store.Package) []DuplicateClient {
	eff := p.EffectiveClients()
	out := make([]DuplicateClient, 0, len(eff))
	for i, c := range eff {
		idx := c.Index
		if idx <= 0 {
			idx = i + 1
		}
		pin := c.PINProtected || c.PINHash != ""
		if len(eff) == 1 && (p.PINProtected || p.PINHash != "") {
			pin = true
		}
		out = append(out, DuplicateClient{
			Index: idx, Role: c.Role, Name: c.Name, Email: c.Email, Phone: c.Phone,
			pin: pin, PINNeeded: containsInt(p.DuplicatePINNeededFor, idx),
		})
	}
	return out
}

func containsInt(xs []int, n int) bool {
	for _, x := range xs {
		if x == n {
			return true
		}
	}
	return false
}

// setPackageClients writes the new clients onto a package, the same way
// packages.Draft stores them: every client in Clients, with Client 1 mirrored
// onto the top-level fields by SyncLegacyClientFields. A PIN already stored
// for a client is kept when pins has no new PIN for that client.
func setPackageClients(p *store.Package, clients []DuplicateClient, pins []string) {
	prev := map[int]store.PackageClient{}
	for i, c := range p.Clients {
		idx := c.Index
		if idx <= 0 {
			idx = i + 1
		}
		prev[idx] = c
	}
	prevTop := p.PINHash
	out := make([]store.PackageClient, len(clients))
	for i, c := range clients {
		idx := c.Index
		if idx <= 0 {
			idx = i + 1
		}
		pc := store.PackageClient{Index: idx, Role: c.Role, Name: c.Name, Email: c.Email, Phone: c.Phone}
		if old, ok := prev[idx]; ok && old.PINHash != "" {
			pc.PINProtected, pc.PINHash = true, old.PINHash
		} else if len(clients) == 1 && len(p.Clients) == 0 && prevTop != "" {
			pc.PINProtected, pc.PINHash = true, prevTop
		}
		if i < len(pins) && pins[i] != "" {
			pc.PINProtected = true
			pc.PINHash = crypto.SHA256Hex(pins[i])
		}
		out[i] = pc
	}
	p.Clients = out
	p.PINProtected, p.PINHash = false, ""
	p.SyncLegacyClientFields()
}

// DuplicateClientInput is the new details for one client.
type DuplicateClientInput struct {
	Index    int    `json:"index,omitempty"`
	Name     string `json:"name"`
	Email    string `json:"email"`
	Phone    string `json:"phone"`
	PIN      string `json:"pin,omitempty"`
	KeepSame bool   `json:"keepSame,omitempty"`
}

type DuplicateInput struct {
	Clients     []DuplicateClientInput `json:"clients,omitempty"`
	ClientName  *string                `json:"clientName,omitempty"`
	ClientEmail *string                `json:"clientEmail,omitempty"`
	ClientPhone *string                `json:"clientPhone,omitempty"`
	PIN         string                 `json:"pin,omitempty"`
	Name        *string                `json:"name,omitempty"`
	Wording     string                 `json:"wording,omitempty"`
	PresetID    string                 `json:"-"`
}

// DuplicateValue is one value the team filled in that carried over.
type DuplicateValue struct {
	FieldID   string `json:"fieldId"`
	Label     string `json:"label"`
	Agreement string `json:"agreement,omitempty"`
	Value     string `json:"value"`
	Locked    bool   `json:"locked"`
	// FilledFromNewClient is set when the value was the old client's own name,
	// email or phone in a matching box, and now shows the new client's.
	FilledFromNewClient bool `json:"filledFromNewClient,omitempty"`
	// MentionsOldClient is set when the value still contains the old client's
	// name, email or phone. The old detail itself is never returned.
	MentionsOldClient bool `json:"mentionsOldClient,omitempty"`
}

type DuplicateDropped struct {
	FieldID   string `json:"fieldId"`
	Label     string `json:"label"`
	Agreement string `json:"agreement,omitempty"`
	Value     string `json:"value"`
	Reason    string `json:"reason"`
}

type DuplicateAgreement struct {
	TemplateID string `json:"templateId"`
	Name       string `json:"name"`
	// Status: "same", "changed", "unavailable" or "not_sent" (draft, never frozen).
	Status  string   `json:"status"`
	Changes []string `json:"changes,omitempty"`
}

type WordingInfo struct {
	Sent            bool                 `json:"sent"`
	ChoiceNeeded    bool                 `json:"choiceNeeded"`
	OriginalAllowed bool                 `json:"originalAllowed"`
	LatestAllowed   bool                 `json:"latestAllowed"`
	Agreements      []DuplicateAgreement `json:"agreements"`
	Notes           []string             `json:"notes"`
}

type DuplicatePreview struct {
	PackageID   string `json:"packageId"`
	PackageName string `json:"packageName"`
	Clients     []struct {
		Index       int    `json:"index"`
		Role        string `json:"role,omitempty"`
		PINRequired bool   `json:"pinRequired"`
	} `json:"clients"`
	Wording        WordingInfo `json:"wording"`
	TeamValueCount int         `json:"teamValueCount"`
	CanDuplicate   bool        `json:"canDuplicate"`
	BlockedReason  string      `json:"blockedReason,omitempty"`
	InTrash        bool        `json:"inTrash,omitempty"`
	// LatestClients lists the clients the duplicate has when the latest
	// template is used. It differs from Clients when the template's client
	// count changed since the original package was sent.
	LatestClients []DuplicatePreviewClient `json:"latestClients,omitempty"`
}

type DuplicatePreviewClient struct {
	Index       int    `json:"index"`
	Role        string `json:"role,omitempty"`
	PINRequired bool   `json:"pinRequired"`
}

type DuplicateResult struct {
	Package                  store.Package      `json:"package"`
	DuplicatedFrom           string             `json:"duplicatedFrom"`
	WordingUsed              string             `json:"wordingUsed"`
	Wording                  WordingInfo        `json:"wording"`
	TeamValues               []DuplicateValue   `json:"teamValues"`
	DroppedValues            []DuplicateDropped `json:"droppedValues"`
	NeedsCheck               bool               `json:"needsCheck"`
	PINNeeded                bool               `json:"pinNeeded"`
	NameMentionsOldClient    bool               `json:"nameMentionsOldClient,omitempty"`
	MessageMentionsOldClient bool               `json:"messageMentionsOldClient,omitempty"`
	NextSteps                []string           `json:"nextSteps"`
}

func norm(s string) string { return strings.ToLower(strings.Join(strings.Fields(s), " ")) }

func digits(s string) string {
	var b strings.Builder
	for _, r := range s {
		if r >= '0' && r <= '9' {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// oldDetail is one piece of an old client's details.
type oldDetail struct {
	kind  string // name, email, phone
	value string
}

// withoutKept drops the old clients that are kept as the same person.
func withoutKept(clients []DuplicateClient, keep []int) []DuplicateClient {
	if len(keep) == 0 {
		return clients
	}
	var out []DuplicateClient
	for _, c := range clients {
		if !containsInt(keep, c.Index) {
			out = append(out, c)
		}
	}
	return out
}

func oldDetails(clients []DuplicateClient) []oldDetail {
	var out []oldDetail
	for _, c := range clients {
		if len([]rune(norm(c.Name))) >= 3 {
			out = append(out, oldDetail{"name", norm(c.Name)})
			// Also each part of the name (first name, surname) of 3+ letters.
			for _, part := range strings.Fields(norm(c.Name)) {
				if len([]rune(part)) >= 3 && part != norm(c.Name) {
					out = append(out, oldDetail{"name", part})
				}
			}
		}
		if e := norm(c.Email); e != "" {
			out = append(out, oldDetail{"email", e})
		}
		if d := digits(c.Phone); len(d) >= 6 {
			out = append(out, oldDetail{"phone", d})
			if len(d) > 9 {
				out = append(out, oldDetail{"phone", d[len(d)-9:]})
			}
		}
	}
	return out
}

func mentionsOld(text string, olds []oldDetail) bool {
	n := norm(text)
	d := digits(text)
	for _, o := range olds {
		if o.kind == "phone" {
			if strings.Contains(d, o.value) {
				return true
			}
			continue
		}
		if strings.Contains(n, o.value) {
			return true
		}
	}
	return false
}

func samePhone(a, b string) bool {
	da, db := digits(a), digits(b)
	if da == "" || db == "" {
		return false
	}
	if da == db {
		return true
	}
	if len(da) >= 9 && len(db) >= 9 {
		return da[len(da)-9:] == db[len(db)-9:]
	}
	return false
}

func isMarkType(t string) bool { return t == store.FieldSignature || t == store.FieldInitials }

type fieldPlace struct {
	field     store.Field
	agreement string
}

func fieldIndex(docs []store.DocumentSnapshot) map[string]fieldPlace {
	out := map[string]fieldPlace{}
	for _, d := range docs {
		for _, f := range d.Fields {
			if _, ok := out[f.ID]; !ok {
				out[f.ID] = fieldPlace{f, d.Name}
			}
		}
	}
	return out
}

func templateDocs(tmpls []store.Template) []store.DocumentSnapshot {
	return snapshotFromTemplates(tmpls, nil, time.Time{}).Documents
}

// sourceDocs returns the documents the original package shows: its frozen
// snapshot when it was sent, otherwise the templates as they are now.
func (s *Service) sourceDocs(ctx context.Context, p store.Package) ([]store.DocumentSnapshot, bool, error) {
	if p.SnapshotKey != "" {
		snap, err := s.LoadSnapshot(ctx, p)
		if err != nil {
			return nil, false, err
		}
		return snap.Documents, true, nil
	}
	var docs []store.DocumentSnapshot
	for _, id := range p.TemplateIDs {
		t, err := s.Store.GetTemplate(ctx, p.BusinessID, id)
		if err != nil {
			if errors.Is(err, store.ErrNotFound) {
				continue
			}
			return nil, false, err
		}
		t, err = templates.TemplateForPackage(t)
		if err != nil {
			return nil, false, err
		}
		docs = append(docs, templateDocs([]store.Template{t})...)
	}
	return docs, false, nil
}

func sameField(a, b store.Field) bool {
	if a.Type != b.Type || a.Label != b.Label || a.Required != b.Required || a.MaxLength != b.MaxLength {
		return false
	}
	pa, pb := strings.ToLower(a.Party), strings.ToLower(b.Party)
	if pa == "" {
		pa = "client"
	}
	if pb == "" {
		pb = "client"
	}
	if pa != pb || len(a.Options) != len(b.Options) {
		return false
	}
	for i := range a.Options {
		if a.Options[i] != b.Options[i] {
			return false
		}
	}
	return true
}

func compareDocs(orig, latest store.DocumentSnapshot) []string {
	var ch []string
	if orig.Name != latest.Name {
		ch = append(ch, fmt.Sprintf("The agreement name changed from %q to %q.", orig.Name, latest.Name))
	}
	if strings.TrimSpace(orig.BodyHTML) != strings.TrimSpace(latest.BodyHTML) || strings.TrimSpace(orig.HeaderHTML) != strings.TrimSpace(latest.HeaderHTML) || strings.TrimSpace(orig.FooterHTML) != strings.TrimSpace(latest.FooterHTML) {
		ch = append(ch, "The text of the agreement changed.")
	}
	om := map[string]store.Field{}
	for _, f := range orig.Fields {
		om[f.ID] = f
	}
	lm := map[string]store.Field{}
	for _, f := range latest.Fields {
		lm[f.ID] = f
	}
	for _, f := range latest.Fields {
		if _, ok := om[f.ID]; !ok {
			ch = append(ch, fmt.Sprintf("A box was added: %s.", fieldDisplayLabel(f)))
		}
	}
	for _, f := range orig.Fields {
		l, ok := lm[f.ID]
		if !ok {
			ch = append(ch, fmt.Sprintf("A box was removed: %s.", fieldDisplayLabel(f)))
		} else if !sameField(f, l) {
			ch = append(ch, fmt.Sprintf("A box was changed: %s.", fieldDisplayLabel(l)))
		}
	}
	if orig.RequireInitialsEveryPage != latest.RequireInitialsEveryPage || orig.InitialsCorner != latest.InitialsCorner {
		ch = append(ch, "The initials on every page setting changed.")
	}
	return ch
}

type wordingPlan struct {
	info     WordingInfo
	origDocs []store.DocumentSnapshot
	sent     bool
	latest   []store.Template
}

func (s *Service) planWording(ctx context.Context, actor store.Member, p store.Package) (wordingPlan, error) {
	var wp wordingPlan
	origDocs, sent, err := s.sourceDocs(ctx, p)
	if err != nil {
		return wp, err
	}
	wp.origDocs, wp.sent = origDocs, sent
	notAllowed := false
	unavailable := false
	info := WordingInfo{Sent: sent, OriginalAllowed: sent, LatestAllowed: true, Agreements: []DuplicateAgreement{}, Notes: []string{}}
	origByID := map[string]store.DocumentSnapshot{}
	for _, d := range origDocs {
		origByID[d.TemplateID] = d
	}
	for _, id := range p.TemplateIDs {
		t, err := s.Store.GetTemplate(ctx, p.BusinessID, id)
		if err == nil {
			t, err = templates.TemplateForPackage(t)
		}
		a := DuplicateAgreement{TemplateID: id}
		if d, ok := origByID[id]; ok {
			a.Name = d.Name
		}
		switch {
		case err != nil && errors.Is(err, store.ErrNotFound):
			a.Status = "unavailable"
			info.LatestAllowed = false
			info.OriginalAllowed = false
			unavailable = true
			a.Changes = []string{"This template was deleted."}
		case err != nil:
			return wp, err
		case t.Archived:
			a.Name = t.Name
			a.Status = "unavailable"
			info.LatestAllowed = false
			info.OriginalAllowed = false
			unavailable = true
			a.Changes = []string{"This template was archived."}
		case !business.CanUseTemplate(actor, t):
			a.Name = t.Name
			a.Status = "unavailable"
			info.LatestAllowed = false
			info.OriginalAllowed = false
			notAllowed = true
			a.Changes = []string{"This template is not available to your job title."}
		default:
			wp.latest = append(wp.latest, t)
			if a.Name == "" {
				a.Name = t.Name
			}
			if !sent {
				a.Status = "not_sent"
			} else if d, ok := origByID[id]; ok {
				if ch := compareDocs(d, templateDocs([]store.Template{t})[0]); len(ch) > 0 {
					a.Status = "changed"
					a.Changes = ch
					info.ChoiceNeeded = true
				} else {
					a.Status = "same"
				}
			} else {
				a.Status = "changed"
				info.ChoiceNeeded = true
			}
		}
		info.Agreements = append(info.Agreements, a)
	}
	if !sent {
		info.OriginalAllowed = false
		if p.Status == store.PkgDraft {
			info.Notes = append(info.Notes, "This package was never sent, so the duplicate uses the templates as they are now.")
		} else {
			info.Notes = append(info.Notes, "This package was sent with an older version of Signing.co.za that did not keep a copy of its wording, so the duplicate uses the templates as they are now.")
		}
	}
	for _, a := range info.Agreements {
		if a.Status == "unavailable" && len(a.Changes) > 0 && !strings.Contains(a.Changes[0], "job title") {
			info.Notes = append(info.Notes, fmt.Sprintf("%s: %s An archived template cannot be used for a new package, so this package cannot be duplicated.", a.Name, a.Changes[0]))
		}
	}
	if sent && !info.LatestAllowed {
		info.ChoiceNeeded = false
	}
	if notAllowed {
		info.OriginalAllowed = false
		info.LatestAllowed = false
		info.Notes = append(info.Notes, "An agreement in this package uses a template that is not available to your job title, so you cannot duplicate this package.")
	}
	if unavailable {
		info.OriginalAllowed = false
		info.LatestAllowed = false
	}
	wp.info = info
	return wp, nil
}

func (s *Service) canDuplicateSource(ctx context.Context, actor store.Member, p store.Package) error {
	if actor.Role != store.RoleAdmin && actor.Role != store.RoleManager && actor.Role != store.RoleFiler && actor.Role != store.RoleClerk {
		return dupErr(403, "cannot_duplicate", "you cannot create packages")
	}
	return nil
}

// DuplicatePreview describes what duplicating a package would involve, without
// revealing the old client's details.
func (s *Service) DuplicatePreview(ctx context.Context, actor store.Member, p store.Package) (DuplicatePreview, error) {
	var out DuplicatePreview
	if err := s.canDuplicateSource(ctx, actor, p); err != nil {
		return out, err
	}
	wp, err := s.planWording(ctx, actor, p)
	if err != nil {
		return out, err
	}
	out.PackageID, out.PackageName = p.ID, p.Name
	out.InTrash = store.PackageInTrash(p)
	olds := packageClients(p)
	pinOf := func(idx int) bool {
		for _, c := range olds {
			if c.Index == idx {
				return c.pin
			}
		}
		return false
	}
	origSlots := slotsFromDocs(wp.origDocs)
	if len(olds) > len(origSlots) {
		origSlots = nil
		for _, c := range olds {
			origSlots = append(origSlots, clientSlot{c.Index, c.Role})
		}
	}
	for _, sl := range origSlots {
		role := sl.Role
		for _, c := range olds {
			if c.Index == sl.Index && c.Role != "" {
				role = c.Role
			}
		}
		out.Clients = append(out.Clients, DuplicatePreviewClient{sl.Index, role, pinOf(sl.Index)})
	}
	if wp.info.LatestAllowed {
		for _, sl := range slotsFromTemplates(wp.latest) {
			out.LatestClients = append(out.LatestClients, DuplicatePreviewClient{sl.Index, sl.Role, pinOf(sl.Index)})
		}
	}
	out.Wording = wp.info
	out.CanDuplicate = wp.info.LatestAllowed || wp.info.OriginalAllowed
	if !out.CanDuplicate {
		out.BlockedReason = "An agreement in this package uses a template that was archived or is no longer available. An archived template cannot be used for a new package, so this package cannot be duplicated."
		for _, n := range wp.info.Notes {
			if strings.Contains(n, "not available to your job title, so you cannot") {
				out.BlockedReason = n
			}
		}
	}
	team, _ := teamValues(p, wp.origDocs)
	out.TeamValueCount = len(team)
	return out, nil
}

// clientSlot is one client the duplicate will have, for one choice of wording.
type clientSlot struct {
	Index int
	Role  string
}

func slotsFromDocs(docs []store.DocumentSnapshot) []clientSlot {
	n := 1
	for _, d := range docs {
		if k := d.EffectiveClientCount(); k > n {
			n = k
		}
	}
	out := make([]clientSlot, n)
	for i := 0; i < n; i++ {
		role := ""
		for _, d := range docs {
			if role == "" {
				role = store.ClientRoleName(i+1, d.ClientRoles)
			}
		}
		out[i] = clientSlot{Index: i + 1, Role: role}
	}
	return out
}

func slotsFromTemplates(ts []store.Template) []clientSlot {
	return slotsFromDocs(templateDocs(ts))
}

// teamValues picks the values the team filled in before sending. Values the
// client filled in, and dates the system filled in, are left out.
func teamValues(p store.Package, docs []store.DocumentSnapshot) (map[string]store.FieldValue, map[string]fieldPlace) {
	idx := fieldIndex(docs)
	out := map[string]store.FieldValue{}
	for id, v := range p.Fields {
		if filledByClient(v.FilledBy) || v.FilledBy == "system" {
			continue
		}
		if strings.TrimSpace(v.Value) == "" && !v.Locked {
			continue
		}
		if fp, ok := idx[id]; ok && (isMarkType(fp.field.Type) || isSignerIdentityField(fp.field)) {
			continue
		}
		out[id] = store.FieldValue{Value: v.Value, Locked: v.Locked, FilledBy: "team"}
	}
	return out, idx
}

func clientKindOfField(f store.Field) string {
	switch f.Type {
	case "fullname":
		return "name"
	case "email":
		return "email"
	case "phone":
		return "phone"
	}
	return ""
}

// Duplicate makes a new draft package for new clients from an existing one.
func (s *Service) Duplicate(ctx context.Context, actor store.Member, biz store.Business, src store.Package, in DuplicateInput) (DuplicateResult, error) {
	var res DuplicateResult
	if err := guardSecurityEdit(ctx, s.Store, actor, src.TemplateIDs); err != nil {
		return res, err
	}
	if err := s.canDuplicateSource(ctx, actor, src); err != nil {
		return res, err
	}
	if err := limits.CheckPackageTemplates(biz, len(src.TemplateIDs)); err != nil {
		return res, err
	}
	wp, err := s.planWording(ctx, actor, src)
	if err != nil {
		return res, err
	}
	info := wp.info
	wording := strings.ToLower(strings.TrimSpace(in.Wording))
	switch wording {
	case "", "original", "latest":
	default:
		return res, dupErr(400, "bad_wording", "wording must be \"original\" or \"latest\"")
	}
	if !info.LatestAllowed && !info.OriginalAllowed {
		return res, dupErr(409, "template_unavailable", "An agreement in this package uses a template that is no longer available, and this package has no saved wording to copy, so it cannot be duplicated.")
	}
	if wording == "" {
		switch {
		case info.ChoiceNeeded:
			return res, &DuplicateError{Msg: "An agreement in this package changed since it was sent. Choose wording: \"original\" (the wording that was sent) or \"latest\" (the template as it is now).", Status: 409, Code: "wording_choice_needed", Extra: map[string]any{"wording": info}}
		case !info.LatestAllowed:
			wording = "original"
		default:
			wording = "latest"
		}
	}
	if wording == "original" && !info.OriginalAllowed {
		return res, dupErr(409, "original_unavailable", "This package has no saved wording, so only the latest wording can be used.")
	}
	if wording == "latest" && !info.LatestAllowed {
		return res, &DuplicateError{Msg: "The latest wording cannot be used because an agreement's template is no longer available. Use wording \"original\" instead.", Status: 409, Code: "latest_unavailable", Extra: map[string]any{"wording": info}}
	}

	// Documents of the duplicate.
	var docs []store.DocumentSnapshot
	if wording == "original" {
		docs = wp.origDocs
	} else {
		docs = templateDocs(wp.latest)
	}

	// New clients. The duplicate has as many clients as the wording it uses,
	// which can differ from the original when the latest template changed.
	olds := packageClients(src)
	oldByIdx := map[int]DuplicateClient{}
	for _, o := range olds {
		oldByIdx[o.Index] = o
	}
	slots := slotsFromDocs(docs)
	if len(in.Clients) > 0 && (in.ClientName != nil || in.ClientEmail != nil || in.ClientPhone != nil) {
		return res, dupErr(400, "ambiguous_clients", "send either clients or clientName, clientEmail and clientPhone, not both")
	}
	inputs := in.Clients
	legacy := len(inputs) == 0
	if legacy {
		ci := DuplicateClientInput{PIN: in.PIN}
		if in.ClientName != nil {
			ci.Name = *in.ClientName
		}
		if in.ClientEmail != nil {
			ci.Email = *in.ClientEmail
		}
		if in.ClientPhone != nil {
			ci.Phone = *in.ClientPhone
		}
		inputs = []DuplicateClientInput{ci}
	}
	if len(inputs) != len(slots) {
		msg := fmt.Sprintf("this package has %d client(s), so give details for %d client(s)", len(slots), len(slots))
		if len(slots) != len(olds) {
			msg = fmt.Sprintf("with this wording the duplicate has %d client(s), so give details for %d client(s) in clients", len(slots), len(slots))
		}
		if legacy && len(slots) > 1 {
			msg = fmt.Sprintf("the duplicate has %d clients; send a clients list with %d entries", len(slots), len(slots))
		}
		return res, &DuplicateError{Msg: msg, Status: 400, Code: "client_count", Extra: map[string]any{"clientCount": len(slots)}}
	}
	var newClients []DuplicateClient
	var pins []string
	var pinNeededFor []int
	var keepSame []int
	for i, ci := range inputs {
		sl := slots[i]
		o, hadOld := oldByIdx[sl.Index]
		nc := DuplicateClient{Index: sl.Index, Role: sl.Role}
		if nc.Role == "" && hadOld {
			nc.Role = o.Role
		}
		pin := strings.TrimSpace(ci.PIN)
		if ci.KeepSame {
			if !hadOld {
				return res, dupErr(400, "keep_same_unavailable", fmt.Sprintf("Client %d was not in the original package, so there is no same person to keep. Enter the new client's details.", sl.Index))
			}
			nc.Name, nc.Email, nc.Phone = o.Name, o.Email, o.Phone
			keepSame = append(keepSame, sl.Index)
		} else {
			nc.Name, nc.Email, nc.Phone = strings.TrimSpace(ci.Name), strings.TrimSpace(ci.Email), strings.TrimSpace(ci.Phone)
		}
		oldPin := hadOld && o.pin
		if oldPin && pin == "" {
			pinNeededFor = append(pinNeededFor, sl.Index)
		}
		if !oldPin && pin != "" {
			if len(slots) > 1 || len(olds) > 1 {
				return res, dupErr(400, "pin_not_used", fmt.Sprintf("Client %d of the original package does not use a PIN, so the duplicate does not either", sl.Index))
			}
			return res, dupErr(400, "pin_not_used", "the original package does not use a PIN, so the duplicate does not either")
		}
		if pin != "" && (len(pin) < 4 || len(pin) > 32) {
			return res, dupErr(400, "bad_pin", "a PIN must be 4 to 32 characters")
		}
		newClients = append(newClients, nc)
		pins = append(pins, pin)
	}

	team, srcIdx := teamValues(src, wp.origDocs)
	newIdx := fieldIndex(docs)
	oldDs := oldDetails(withoutKept(olds, keepSame))
	fields := map[string]store.FieldValue{}
	carried := []DuplicateValue{}
	dropped := []DuplicateDropped{}
	for _, d := range wp.origDocs {
		for _, f := range d.Fields {
			v, ok := team[f.ID]
			if !ok {
				continue
			}
			delete(team, f.ID)
			label := fieldDisplayLabel(f)
			np, exists := newIdx[f.ID]
			if !exists {
				dropped = append(dropped, DuplicateDropped{f.ID, label, d.Name, v.Value, "This box is not in the latest wording."})
				continue
			}
			if np.field.Type != f.Type || isMarkType(np.field.Type) {
				dropped = append(dropped, DuplicateDropped{f.ID, label, d.Name, v.Value, "This box changed type in the latest wording."})
				continue
			}
			if len(np.field.Options) > 0 && v.Value != "" {
				found := false
				for _, o := range np.field.Options {
					if o == v.Value {
						found = true
					}
				}
				if !found && (np.field.Type == "dropdown" || np.field.Type == "radio") {
					dropped = append(dropped, DuplicateDropped{f.ID, label, d.Name, v.Value, "This choice is no longer offered in the latest wording."})
					continue
				}
			}
			dv := DuplicateValue{FieldID: f.ID, Label: fieldDisplayLabel(np.field), Agreement: np.agreement, Value: v.Value, Locked: v.Locked}
			// A box for the client's own name, email or phone that held the old
			// client's detail now shows the new client's.
			if kind := clientKindOfField(f); kind != "" && !strings.EqualFold(f.Party, "company") {
				owner := store.PartyClientIndex(f.Party)
				for _, o := range olds {
					if len(olds) > 1 && o.Index != owner {
						// In a package with several clients, a client's own box
						// only follows the client it belongs to.
						continue
					}
					match := false
					switch kind {
					case "name":
						match = o.Name != "" && norm(v.Value) == norm(o.Name)
					case "email":
						match = o.Email != "" && norm(v.Value) == norm(o.Email)
					case "phone":
						match = samePhone(v.Value, o.Phone)
					}
					if match {
						j := -1
						for k := range newClients {
							if newClients[k].Index == o.Index {
								j = k
							}
						}
						if j < 0 {
							// That client is not part of the new wording.
							continue
						}
						nv := ""
						switch kind {
						case "name":
							nv = newClients[j].Name
						case "email":
							nv = newClients[j].Email
						case "phone":
							nv = newClients[j].Phone
						}
						v.Value = nv
						dv.Value = nv
						dv.FilledFromNewClient = true
					}
				}
			}
			if dv.Value == "" && !v.Locked {
				if dv.FilledFromNewClient {
					carried = append(carried, dv)
				}
				continue
			}
			dv.MentionsOldClient = mentionsOld(dv.Value, oldDs)
			fields[f.ID] = store.FieldValue{Value: v.Value, Locked: v.Locked, FilledBy: "team"}
			carried = append(carried, dv)
		}
	}
	_ = srcIdx

	id := in.PresetID
	if id == "" {
		var err error
		id, err = crypto.RandomHex(10)
		if err != nil {
			return res, err
		}
	}
	now := time.Now().UTC()
	np := store.Package{
		ID:                  id,
		BusinessID:          src.BusinessID,
		Name:                src.Name,
		TemplateIDs:         append([]string(nil), src.TemplateIDs...),
		CreatedBy:           actor.UserID,
		CreatedByName:       actor.Name,
		CreatedByTitle:      actor.Title,
		Status:              store.PkgDraft,
		ExpiryDays:          src.ExpiryDays,
		ExpiryOverride:      src.ExpiryOverride,
		Fields:              fields,
		RequireWhatsApp:     src.RequireWhatsApp,
		RedirectURL:         src.RedirectURL,
		Message:             src.Message,
		CreatedAt:           now,
		UpdatedAt:           now,
		DuplicatedFrom:      src.ID,
		DuplicateNeedsCheck: true,
		DuplicateWording:    wording,
	}
	if in.Name != nil && strings.TrimSpace(*in.Name) != "" {
		np.Name = strings.TrimSpace(*in.Name)
	} else {
		// Keep the package name, with the old client's name swapped for the new one.
		for _, o := range olds {
			for _, nc := range newClients {
				if nc.Index == o.Index && o.Name != "" && nc.Name != "" && strings.Contains(strings.ToLower(np.Name), strings.ToLower(o.Name)) {
					np.Name = replaceFold(np.Name, o.Name, nc.Name)
				}
			}
		}
	}
	setPackageClients(&np, newClients, pins)
	np.DuplicatePINNeededFor = pinNeededFor
	np.DuplicatePINNeeded = len(pinNeededFor) > 0
	np.DuplicateKeepSame = keepSame

	var tmplDays []int
	for _, t := range wp.latest {
		tmplDays = append(tmplDays, t.ExpiryDays)
	}
	auto := EvaluateAutoSign(wp.latest, fields)
	if wording == "original" || len(wp.latest) == 0 {
		np.AutoSign = false
	} else {
		np.AutoSign = auto.Enabled
		np.AutoSignWarning = auto.Warning
	}
	_ = tmplDays

	if wording == "original" {
		rv := pdf.CellBlocksRendererVersion
		if srcSnap, serr := s.LoadSnapshot(ctx, src); serr == nil && srcSnap.RendererVersion > rv {
			rv = srcSnap.RendererVersion
		}
		for _, d := range wp.origDocs {
			if len(d.Pictures) > 0 && rv < pdf.PicturesRendererVersion {
				rv = pdf.PicturesRendererVersion
			}
		}
		held := store.PackageSnapshot{Documents: wp.origDocs, RendererVersion: rv}
		b, err := json.Marshal(held)
		if err != nil {
			return res, err
		}
		key := fmt.Sprintf("packages/%s/%s/duplicate-wording.json", np.BusinessID, np.ID)
		if err := s.Store.PutBlob(ctx, store.Blob{Key: key, ContentType: "application/json", Bytes: b}); err != nil {
			return res, err
		}
		np.DuplicateWordingKey = key
	}
	if err := s.Store.PutPackage(ctx, np); err != nil {
		return res, err
	}
	_, _ = s.Audit.Append(ctx, audit.Entry{
		PackageID: np.ID, BusinessID: np.BusinessID, Action: "drafted", State: np.Status,
		ActorType: "member", UserID: actor.UserID, Name: actor.Name, Title: actor.Title, Role: actor.Role,
		Detail: "duplicated from package " + src.ID,
	})
	return s.duplicateResult(ctx, np, info, carried, dropped, oldDs), nil
}

func replaceFold(s, old, new string) string {
	ls, lo := strings.ToLower(s), strings.ToLower(old)
	var b strings.Builder
	for {
		i := strings.Index(ls, lo)
		if i < 0 || lo == "" {
			b.WriteString(s)
			return b.String()
		}
		b.WriteString(s[:i])
		b.WriteString(new)
		s, ls = s[i+len(old):], ls[i+len(old):]
	}
}

func (s *Service) duplicateResult(ctx context.Context, np store.Package, info WordingInfo, carried []DuplicateValue, dropped []DuplicateDropped, olds []oldDetail) DuplicateResult {
	res := DuplicateResult{
		Package: np, DuplicatedFrom: np.DuplicatedFrom, WordingUsed: np.DuplicateWording, Wording: info,
		TeamValues: carried, DroppedValues: dropped, NeedsCheck: np.DuplicateNeedsCheck, PINNeeded: np.DuplicatePINNeeded,
	}
	if res.TeamValues == nil {
		res.TeamValues = []DuplicateValue{}
	}
	if res.DroppedValues == nil {
		res.DroppedValues = []DuplicateDropped{}
	}
	res.NameMentionsOldClient = mentionsOld(np.Name, olds)
	res.MessageMentionsOldClient = mentionsOld(np.Message, olds) || mentionsOld(np.RedirectURL, olds)
	res.NextSteps = []string{
		"Check the values your team filled in. They were copied from the original package and may belong to the first client.",
		"Confirm the check with POST /v1/businesses/{id}/packages/{newPackageId}/duplicate-check.",
		"Then send the package with POST /v1/businesses/{id}/packages/{newPackageId}/send to create the signing link.",
	}
	return res
}

// DuplicateCheckView is what the check step shows for a duplicate draft.
type DuplicateCheckView struct {
	PackageID                string            `json:"packageId"`
	DuplicatedFrom           string            `json:"duplicatedFrom,omitempty"`
	NeedsCheck               bool              `json:"needsCheck"`
	PINNeeded                bool              `json:"pinNeeded"`
	WordingUsed              string            `json:"wordingUsed,omitempty"`
	TeamValues               []DuplicateValue  `json:"teamValues"`
	Name                     string            `json:"name"`
	Message                  string            `json:"message"`
	NameMentionsOldClient    bool              `json:"nameMentionsOldClient,omitempty"`
	MessageMentionsOldClient bool              `json:"messageMentionsOldClient,omitempty"`
	Clients                  []DuplicateClient `json:"clients"`
	ExpiryDays               int               `json:"expiryDays"`
	OriginalGone             bool              `json:"originalGone,omitempty"`
}

type DuplicateCheckInput struct {
	Confirm bool                        `json:"confirm"`
	Fields  map[string]store.FieldValue `json:"fields,omitempty"`
	Name    *string                     `json:"name,omitempty"`
	Message *string                     `json:"message,omitempty"`
	PIN     string                      `json:"pin,omitempty"`
	// ClientName sets the new client's name, for a duplicate made without one.
	ClientName *string                `json:"clientName,omitempty"`
	Clients    []DuplicateClientInput `json:"clients,omitempty"`
}

func (s *Service) oldDetailsOfSource(ctx context.Context, np store.Package) ([]oldDetail, bool) {
	if np.DuplicatedFrom == "" {
		return nil, false
	}
	src, err := s.Store.GetPackage(ctx, np.BusinessID, np.DuplicatedFrom)
	if err != nil {
		return nil, false
	}
	return oldDetails(withoutKept(packageClients(src), np.DuplicateKeepSame)), true
}

func (s *Service) duplicateDocs(ctx context.Context, np store.Package) ([]store.DocumentSnapshot, error) {
	if np.DuplicateWordingKey != "" {
		blob, err := s.Store.GetBlob(ctx, np.DuplicateWordingKey)
		if err != nil {
			return nil, err
		}
		var snap store.PackageSnapshot
		if err := json.Unmarshal(blob.Bytes, &snap); err != nil {
			return nil, err
		}
		return snap.Documents, nil
	}
	var tmpls []store.Template
	for _, id := range np.TemplateIDs {
		t, err := s.Store.GetTemplate(ctx, np.BusinessID, id)
		if err != nil {
			if errors.Is(err, store.ErrNotFound) {
				continue
			}
			return nil, err
		}
		t, err = templates.TemplateForPackage(t)
		if err != nil {
			return nil, err
		}
		tmpls = append(tmpls, t)
	}
	return templateDocs(tmpls), nil
}

func (s *Service) checkView(ctx context.Context, np store.Package) (DuplicateCheckView, error) {
	docs, err := s.duplicateDocs(ctx, np)
	if err != nil {
		return DuplicateCheckView{}, err
	}
	idx := fieldIndex(docs)
	olds, found := s.oldDetailsOfSource(ctx, np)
	v := DuplicateCheckView{
		PackageID: np.ID, DuplicatedFrom: np.DuplicatedFrom, NeedsCheck: np.DuplicateNeedsCheck,
		PINNeeded: np.DuplicatePINNeeded, WordingUsed: np.DuplicateWording, Name: np.Name, Message: np.Message,
		TeamValues: []DuplicateValue{}, ExpiryDays: np.ExpiryDays, OriginalGone: np.DuplicatedFrom != "" && !found,
	}
	for _, c := range packageClients(np) {
		v.Clients = append(v.Clients, c)
	}
	for _, d := range docs {
		for _, f := range d.Fields {
			fv, ok := np.Fields[f.ID]
			if !ok || isMarkType(f.Type) || isSignerIdentityField(f) {
				continue
			}
			if filledByClient(fv.FilledBy) || fv.FilledBy == "system" {
				continue
			}
			if fv.Value == "" && !fv.Locked {
				continue
			}
			v.TeamValues = append(v.TeamValues, DuplicateValue{
				FieldID: f.ID, Label: fieldDisplayLabel(f), Agreement: idx[f.ID].agreement, Value: fv.Value, Locked: fv.Locked,
				MentionsOldClient: mentionsOld(fv.Value, olds),
			})
		}
	}
	v.NameMentionsOldClient = mentionsOld(np.Name, olds)
	v.MessageMentionsOldClient = mentionsOld(np.Message, olds) || mentionsOld(np.RedirectURL, olds)
	return v, nil
}

// DuplicateCheck shows the check step of a duplicate.
func (s *Service) DuplicateCheck(ctx context.Context, actor store.Member, np store.Package) (DuplicateCheckView, error) {
	if np.DuplicatedFrom == "" {
		return DuplicateCheckView{}, dupErr(400, "not_duplicate", "this package was not made by duplicating another package")
	}
	if !canManagePackage(actor, np) {
		return DuplicateCheckView{}, dupErr(403, "cannot_manage", "only the person who made this duplicate, an Admin or a Manager can check it")
	}
	return s.checkView(ctx, np)
}

// ConfirmDuplicateCheck saves any corrections and confirms the check, so the
// duplicate can be sent.
func (s *Service) ConfirmDuplicateCheck(ctx context.Context, actor store.Member, np store.Package, in DuplicateCheckInput) (DuplicateCheckView, store.Package, error) {
	if np.DuplicatedFrom == "" {
		return DuplicateCheckView{}, np, dupErr(400, "not_duplicate", "this package was not made by duplicating another package")
	}
	if !canManagePackage(actor, np) {
		return DuplicateCheckView{}, np, dupErr(403, "cannot_manage", "only the person who made this duplicate, an Admin or a Manager can check it")
	}
	if np.Status != store.PkgDraft {
		return DuplicateCheckView{}, np, dupErr(409, "already_sent", "this duplicate was already sent")
	}
	docs, err := s.duplicateDocs(ctx, np)
	if err != nil {
		return DuplicateCheckView{}, np, err
	}
	idx := fieldIndex(docs)
	next, err := s.updatePackage(ctx, np.BusinessID, np.ID, func(cur *store.Package) (bool, error) {
		if cur.Status != store.PkgDraft {
			return false, dupErr(409, "already_sent", "this duplicate was already sent")
		}
		if cur.Fields == nil {
			cur.Fields = map[string]store.FieldValue{}
		}
		for id, v := range in.Fields {
			fp, ok := idx[id]
			if !ok || isMarkType(fp.field.Type) {
				return false, dupErr(400, "unknown_field", "unknown box "+id)
			}
			if fp.field.MaxLength > 0 && len([]rune(v.Value)) > fp.field.MaxLength {
				return false, dupErr(400, "too_long", fmt.Sprintf("%s is limited to %d characters", fieldDisplayLabel(fp.field), fp.field.MaxLength))
			}
			locked := cur.Fields[id].Locked
			if v.Locked {
				locked = true
			} else if !v.Locked && cur.Fields[id].Locked && strings.TrimSpace(v.Value) != "" {
				locked = v.Locked
			}
			if locked && fp.field.Required && strings.TrimSpace(v.Value) == "" && !(fp.field.Type == "date" && fp.field.AutoFillSigningDate) {
				return false, dupErr(400, "empty_lock", "cannot lock "+fieldDisplayLabel(fp.field)+" while it is empty")
			}
			cur.Fields[id] = store.FieldValue{Value: v.Value, Locked: locked, FilledBy: "team"}
		}
		if in.Name != nil && strings.TrimSpace(*in.Name) != "" {
			cur.Name = strings.TrimSpace(*in.Name)
		}
		cs := packageClients(*cur)
		pins := make([]string, len(cs))
		changed := false
		if in.ClientName != nil {
			cs[0].Name = strings.TrimSpace(*in.ClientName)
			changed = true
		}
		if len(in.Clients) > 0 {
			indexed := true
			for _, ci := range in.Clients {
				if ci.Index <= 0 {
					indexed = false
				}
			}
			if !indexed && len(in.Clients) != len(cs) {
				return false, dupErr(400, "client_count", "give details for each client")
			}
			for k, ci := range in.Clients {
				j := k
				if ci.Index > 0 {
					j = -1
					for q := range cs {
						if cs[q].Index == ci.Index {
							j = q
						}
					}
					if j < 0 {
						return false, dupErr(400, "client_count", fmt.Sprintf("this duplicate has no Client %d", ci.Index))
					}
				}
				cs[j].Name = strings.TrimSpace(ci.Name)
				changed = true
			}
		}
		legacyNeeded := len(cur.DuplicatePINNeededFor) == 0 && cur.DuplicatePINNeeded
		if legacyNeeded {
			cur.DuplicatePINNeededFor = []int{cs[0].Index}
		}
		setPin := func(j int, pin string) error {
			pin = strings.TrimSpace(pin)
			if pin == "" {
				return nil
			}
			c := cs[j]
			if !containsInt(cur.DuplicatePINNeededFor, c.Index) && !c.pin && !(len(cs) == 1 && cur.PINProtected) {
				if len(cs) > 1 {
					return dupErr(400, "pin_not_used", fmt.Sprintf("Client %d of the original package does not use a PIN, so the duplicate does not either", c.Index))
				}
				return dupErr(400, "pin_not_used", "the original package does not use a PIN, so the duplicate does not either")
			}
			if len(pin) < 4 || len(pin) > 32 {
				return dupErr(400, "bad_pin", "a PIN must be 4 to 32 characters")
			}
			pins[j] = pin
			var left []int
			for _, n := range cur.DuplicatePINNeededFor {
				if n != c.Index {
					left = append(left, n)
				}
			}
			cur.DuplicatePINNeededFor = left
			changed = true
			return nil
		}
		if err := setPin(0, in.PIN); err != nil {
			return false, err
		}
		for k, ci := range in.Clients {
			j := k
			if ci.Index > 0 {
				for q := range cs {
					if cs[q].Index == ci.Index {
						j = q
					}
				}
			}
			if err := setPin(j, ci.PIN); err != nil {
				return false, err
			}
		}
		if changed || len(cur.Clients) == 0 {
			setPackageClients(cur, cs, pins)
		}
		cur.DuplicatePINNeeded = len(cur.DuplicatePINNeededFor) > 0
		if in.Message != nil {
			cur.Message = *in.Message
		}
		if in.Confirm {
			if left := s.flaggedLeft(ctx, *cur); len(left) > 0 {
				who := "the first client's"
				if len(packageClients(*cur)) > 1 {
					who = "an earlier client's"
				}
				return false, dupErr(400, "old_client_details", "These still contain "+who+" name, email or phone: "+strings.Join(left, ", ")+". Change them before confirming.")
			}
			if miss := missingClientNames(*cur); len(miss) > 0 {
				verb := "Enter it"
				if len(miss) > 1 {
					verb = "Enter them"
				}
				return false, dupErr(400, "client_name_missing", "Missing "+strings.Join(miss, ", ")+". "+verb+" before confirming.")
			}
			if cur.DuplicatePINNeeded {
				if len(packageClients(*cur)) > 1 {
					return false, dupErr(400, "pin_needed", "The original package used a PIN. Choose a new PIN for "+strings.Join(pinNeededLabels(*cur), ", ")+" before confirming.")
				}
				return false, dupErr(400, "pin_needed", "The original package used a PIN. Choose a new PIN for this client before confirming.")
			}
			cur.DuplicateNeedsCheck = false
		}
		if docs, derr := s.duplicateDocs(ctx, *cur); derr == nil {
			tmpls := make([]store.Template, 0, len(docs))
			for _, d := range docs {
				tmpls = append(tmpls, store.Template{Name: d.Name, AutoSign: d.AutoSign, SigningTitles: d.SigningTitles, CompanySignerID: d.CompanySignerID, Fields: d.Fields})
			}
			auto := EvaluateAutoSign(tmpls, cur.Fields)
			cur.AutoSign = auto.Enabled
			cur.AutoSignWarning = auto.Warning
		}
		cur.UpdatedAt = time.Now().UTC()
		return true, nil
	})
	if err != nil {
		return DuplicateCheckView{}, np, err
	}
	if in.Confirm && np.DuplicateNeedsCheck {
		_, _ = s.Audit.Append(ctx, audit.Entry{
			PackageID: next.ID, BusinessID: next.BusinessID, Action: "duplicate_checked", State: next.Status,
			ActorType: "member", UserID: actor.UserID, Name: actor.Name, Title: actor.Title, Role: actor.Role,
		})
	}
	v, err := s.checkView(ctx, next)
	return v, next, err
}

// flaggedLeft lists the parts of a duplicate that still contain an old
// client's name, email or phone.
func (s *Service) flaggedLeft(ctx context.Context, np store.Package) []string {
	v, err := s.checkView(ctx, np)
	if err != nil {
		return nil
	}
	var left []string
	if v.NameMentionsOldClient {
		left = append(left, "the package name")
	}
	for _, tv := range v.TeamValues {
		if tv.MentionsOldClient {
			left = append(left, tv.Label)
		}
	}
	if v.MessageMentionsOldClient {
		left = append(left, "the message for the client")
	}
	return left
}

// missingClientNames names the clients of a duplicate that have no name.
// Every client must have a name before the duplicate can be confirmed or sent.
// pinNeededLabels names the clients of a duplicate that still need a new PIN.
func pinNeededLabels(p store.Package) []string {
	cs := packageClients(p)
	var out []string
	for _, c := range cs {
		if containsInt(p.DuplicatePINNeededFor, c.Index) {
			out = append(out, clientNameLabel(c, len(cs)))
		}
	}
	return out
}

func clientNameLabel(c DuplicateClient, total int) string {
	if total <= 1 {
		return "the new client"
	}
	if c.Role != "" {
		return fmt.Sprintf("%s (Client %d)", c.Role, c.Index)
	}
	return fmt.Sprintf("Client %d", c.Index)
}

func missingClientNames(p store.Package) []string {
	cs := packageClients(p)
	var out []string
	for _, c := range cs {
		if strings.TrimSpace(c.Name) == "" {
			if len(cs) > 1 {
				label := c.Role
				if label == "" {
					label = fmt.Sprintf("Client %d", c.Index)
				}
				out = append(out, label+"'s name")
			} else {
				out = append(out, "the new client's name")
			}
		}
	}
	return out
}
