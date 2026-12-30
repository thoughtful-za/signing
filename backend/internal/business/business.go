package business

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/thoughtful-za/signing/internal/crypto"
	"github.com/thoughtful-za/signing/internal/limits"
	"github.com/thoughtful-za/signing/internal/notify"
	"github.com/thoughtful-za/signing/internal/store"
	"github.com/thoughtful-za/signing/internal/validate"
)

// Err2FARequired marks errors where the caller or target member must enable 2FA.
var Err2FARequired = errors.New("2fa_required")

type err2FA struct{ msg string }

func (e err2FA) Error() string { return e.msg }
func (e err2FA) Unwrap() error { return Err2FARequired }

type Service struct {
	Store  store.Store
	Notify notify.Notifier
	Origin string
}

func Needs2FA(role string, specimen bool, requireAll bool) bool {
	if requireAll || specimen {
		return true
	}
	return role == store.RoleAdmin || role == store.RoleManager || role == store.RoleFiler
}

func (s *Service) Accessible(ctx context.Context, u store.User, businessID string) (store.Member, store.Business, error) {
	b, err := s.Store.GetBusiness(ctx, businessID)
	if err != nil {
		// A storage failure is not a missing business.
		return store.Member{}, store.Business{}, store.StorageFault(err)
	}
	m, err := s.Store.GetMember(ctx, businessID, u.ID)
	if err != nil {
		if !errors.Is(err, store.ErrNotFound) {
			// A storage failure is not "not a member".
			return store.Member{}, b, store.StorageFault(err)
		}
		return store.Member{}, b, fmt.Errorf("you are not a member of this business")
	}
	if m.Status != store.MemberActive {
		return m, b, fmt.Errorf("your membership is not active")
	}
	if Needs2FA(m.Role, m.SpecimenEnabled, b.Require2FAAll) && !u.TOTPEnabled {
		return m, b, err2FA{msg: "enable 2FA to access this business"}
	}
	return m, b, nil
}

type CreateInput struct {
	Name              string
	RegNumber         string
	VATNumber         string
	Address           string
	ContactEmail      string
	ContactPhone      string
	Website           string
	BrandColor        string
	Title             string
	DefaultExpiryDays int
	RetentionMonths   int
}

func (s *Service) Create(ctx context.Context, u store.User, in CreateInput) (store.Business, store.Member, error) {
	if !u.FullyVerified() {
		return store.Business{}, store.Member{}, fmt.Errorf("complete verification first")
	}
	if !u.TOTPEnabled {
		return store.Business{}, store.Member{}, err2FA{msg: "enable 2FA before creating a business"}
	}
	if err := limits.CheckBusinesses(ctx, s.Store, u.ID); err != nil {
		return store.Business{}, store.Member{}, err
	}
	title := in.Title
	if strings.TrimSpace(title) == "" {
		title = "Administrator"
	}
	title, err := validate.Title(title)
	if err != nil {
		return store.Business{}, store.Member{}, err
	}
	if strings.TrimSpace(in.Name) == "" {
		return store.Business{}, store.Member{}, fmt.Errorf("business name is required")
	}
	expiry := in.DefaultExpiryDays
	if expiry == 0 {
		expiry = 30
	}
	if expiry < 1 || expiry > 90 {
		return store.Business{}, store.Member{}, fmt.Errorf("signing-link expiry must be between 1 and 90 days")
	}
	retention := in.RetentionMonths
	if retention == 0 {
		retention = 12
	}
	id, err := crypto.RandomHex(10)
	if err != nil {
		return store.Business{}, store.Member{}, err
	}
	now := time.Now().UTC()
	b := store.Business{
		ID:                id,
		Name:              strings.TrimSpace(in.Name),
		RegNumber:         in.RegNumber,
		VATNumber:         in.VATNumber,
		Address:           in.Address,
		ContactEmail:      in.ContactEmail,
		ContactPhone:      in.ContactPhone,
		Website:           in.Website,
		BrandColor:        in.BrandColor,
		DefaultExpiryDays: expiry,
		Timezone:          "Africa/Johannesburg",
		RetentionMonths:   retention,
		CreatedBy:         u.ID,
		CreatedAt:         now,
		UpdatedAt:         now,
	}
	if b.BrandColor == "" {
		b.BrandColor = "#017D47"
	}
	if err := s.Store.PutBusiness(ctx, b); err != nil {
		return store.Business{}, store.Member{}, err
	}
	m := store.Member{
		BusinessID: b.ID,
		UserID:     u.ID,
		Name:       u.FullName,
		Title:      title,
		Role:       store.RoleAdmin,
		Status:     store.MemberActive,
		JoinedAt:   now,
		UpdatedAt:  now,
	}
	return b, m, s.Store.PutMember(ctx, m)
}

func (s *Service) Update(ctx context.Context, actor store.Member, b store.Business, patch store.Business) (store.Business, error) {
	if actor.Role != store.RoleAdmin {
		return b, fmt.Errorf("only an Admin can change business settings")
	}
	if patch.Name != "" {
		nextHandle := b.Handle
		if strings.TrimSpace(patch.Handle) != "" {
			nextHandle = patch.Handle
		}
		if nextHandle != "" && patch.Name != b.Name {
			if _, err := validate.BusinessHandleFor(nextHandle, patch.Name, b.ID); err != nil {
				return b, fmt.Errorf("change or clear this business's handle before changing its name: %w", err)
			}
		}
		b.Name = patch.Name
	}
	b.RegNumber = patch.RegNumber
	b.VATNumber = patch.VATNumber
	b.Address = patch.Address
	b.ContactEmail = patch.ContactEmail
	b.ContactPhone = patch.ContactPhone
	b.Website = patch.Website
	if patch.BrandColor != "" {
		b.BrandColor = patch.BrandColor
	}
	if patch.DefaultExpiryDays != 0 {
		if patch.DefaultExpiryDays < 1 || patch.DefaultExpiryDays > 90 {
			return b, fmt.Errorf("signing-link expiry must be between 1 and 90 days")
		}
		b.DefaultExpiryDays = patch.DefaultExpiryDays
	}
	if patch.RetentionMonths != 0 {
		b.RetentionMonths = patch.RetentionMonths
	}
	b.Require2FAAll = patch.Require2FAAll
	b.RedirectURL = patch.RedirectURL
	b.ReminderDays = patch.ReminderDays
	b.UpdatedAt = time.Now().UTC()
	return b, s.Store.PutBusiness(ctx, b)
}

func (s *Service) Invite(ctx context.Context, actor store.Member, email, name, title, role string) (store.Invite, string, error) {
	if actor.Role != store.RoleAdmin {
		return store.Invite{}, "", fmt.Errorf("only an Admin can invite members")
	}
	email, err := validate.Email(email)
	if err != nil {
		return store.Invite{}, "", err
	}
	if name != "" {
		name, err = validate.FullName(name)
		if err != nil {
			return store.Invite{}, "", err
		}
	}
	if title != "" {
		title, err = validate.Title(title)
		if err != nil {
			return store.Invite{}, "", err
		}
	}
	if err := validate.Role(role); err != nil {
		return store.Invite{}, "", err
	}
	biz, err := s.Store.GetBusiness(ctx, actor.BusinessID)
	if err != nil {
		return store.Invite{}, "", err
	}
	if err := limits.CheckMembers(ctx, s.Store, biz); err != nil {
		return store.Invite{}, "", err
	}
	raw, err := crypto.RandomHex(20)
	if err != nil {
		return store.Invite{}, "", err
	}
	id, err := crypto.RandomHex(8)
	if err != nil {
		return store.Invite{}, "", err
	}
	inv := store.Invite{
		ID:         id,
		BusinessID: actor.BusinessID,
		Email:      email,
		Name:       name,
		Title:      title,
		Role:       role,
		TokenHash:  crypto.SHA256Hex(raw),
		InvitedBy:  actor.UserID,
		ExpiresAt:  time.Now().UTC().Add(14 * 24 * time.Hour),
		CreatedAt:  time.Now().UTC(),
	}
	if err := s.Store.PutInvite(ctx, inv); err != nil {
		return store.Invite{}, "", err
	}
	link := strings.TrimRight(s.Origin, "/") + "/invite/" + raw
	body := "You have been invited to join a business on Signing.co.za. Open this link to continue:\n\n" + link
	_ = s.Notify.SendEmail(ctx, email, "Invitation to Signing.co.za", body)
	return inv, raw, nil
}

func (s *Service) AcceptInvite(ctx context.Context, u store.User, raw, title string) (store.Member, error) {
	inv, err := s.Store.GetInviteByTokenHash(ctx, crypto.SHA256Hex(raw))
	if err != nil {
		if !errors.Is(err, store.ErrNotFound) {
			return store.Member{}, store.StorageFault(err)
		}
		return store.Member{}, fmt.Errorf("that invitation is not valid")
	}
	if inv.Accepted || time.Now().UTC().After(inv.ExpiresAt) {
		return store.Member{}, fmt.Errorf("that invitation has expired")
	}
	if !strings.EqualFold(u.Email, inv.Email) {
		return store.Member{}, fmt.Errorf("sign in with the invited email address")
	}
	if !u.EmailVerified {
		u.EmailVerified = true
		_ = s.Store.PutUser(ctx, u)
	}
	if !u.PhoneVerified {
		return store.Member{}, fmt.Errorf("verify your WhatsApp number before joining")
	}
	// Job titles are set by an Admin only. The title sent by the invitee is
	// ignored, and the title the Admin put on the invitation is kept. When the
	// invitation has no title, the person joins without one and an Admin sets it.
	title = strings.TrimSpace(inv.Title)
	b, err := s.Store.GetBusiness(ctx, inv.BusinessID)
	if err != nil {
		return store.Member{}, err
	}
	if Needs2FA(inv.Role, false, b.Require2FAAll) && !u.TOTPEnabled {
		return store.Member{}, err2FA{msg: "enable 2FA before joining with this role"}
	}
	already, aerr := limits.AlreadyMember(ctx, s.Store, inv.BusinessID, u.ID)
	if aerr != nil {
		return store.Member{}, aerr
	}
	if !already {
		if err := limits.CheckBusinesses(ctx, s.Store, u.ID); err != nil {
			return store.Member{}, err
		}
		// A pending invitation already uses a member slot, so accepting it
		// does not add another person. Existing businesses over the cap keep
		// the invitations they already sent.
	}
	now := time.Now().UTC()
	m := store.Member{
		BusinessID: inv.BusinessID,
		UserID:     u.ID,
		Name:       u.FullName,
		Title:      title,
		Role:       inv.Role,
		Status:     store.MemberActive,
		JoinedAt:   now,
		UpdatedAt:  now,
	}
	if err := s.Store.PutMember(ctx, m); err != nil {
		return store.Member{}, err
	}
	inv.Accepted = true
	_ = s.Store.PutInvite(ctx, inv)
	return m, nil
}

func (s *Service) activeAdmins(ctx context.Context, businessID string) (int, error) {
	list, err := s.Store.ListMembers(ctx, businessID)
	if err != nil {
		return 0, err
	}
	n := 0
	for _, m := range list {
		if m.Role == store.RoleAdmin && m.Status == store.MemberActive {
			n++
		}
	}
	return n, nil
}

func (s *Service) guardLastAdmin(ctx context.Context, target store.Member) error {
	if target.Role != store.RoleAdmin || target.Status != store.MemberActive {
		return nil
	}
	n, err := s.activeAdmins(ctx, target.BusinessID)
	if err != nil {
		return err
	}
	if n <= 1 {
		return fmt.Errorf("a business must always have at least one active Admin")
	}
	return nil
}

func (s *Service) Pause(ctx context.Context, actor, target store.Member) error {
	if actor.Role != store.RoleAdmin {
		return fmt.Errorf("only an Admin can pause members")
	}
	if actor.UserID == target.UserID {
		return fmt.Errorf("you cannot pause yourself. Ask another Admin if your access needs to be paused")
	}
	if err := s.guardLastAdmin(ctx, target); err != nil {
		return err
	}
	target.Status = store.MemberPaused
	target.UpdatedAt = time.Now().UTC()
	return s.Store.PutMember(ctx, target)
}

// PauseBySecurity pauses a member after a Security alert. The last-Admin
// guardrail still applies.
func (s *Service) PauseBySecurity(ctx context.Context, target store.Member) error {
	if err := s.guardLastAdmin(ctx, target); err != nil {
		return err
	}
	target.Status = store.MemberPaused
	target.UpdatedAt = time.Now().UTC()
	return s.Store.PutMember(ctx, target)
}

func (s *Service) Remove(ctx context.Context, actor, target store.Member) error {
	if actor.Role != store.RoleAdmin {
		return fmt.Errorf("only an Admin can remove members")
	}
	if err := s.guardLastAdmin(ctx, target); err != nil {
		return err
	}
	target.Status = store.MemberRemoved
	target.UpdatedAt = time.Now().UTC()
	return s.Store.PutMember(ctx, target)
}

func (s *Service) ChangeRole(ctx context.Context, actor, target store.Member, role string) error {
	if actor.Role != store.RoleAdmin {
		return fmt.Errorf("only an Admin can change roles")
	}
	if err := validate.Role(role); err != nil {
		return err
	}
	if target.Role == store.RoleAdmin && role != store.RoleAdmin {
		if err := s.guardLastAdmin(ctx, target); err != nil {
			return err
		}
	}
	u, err := s.Store.GetUser(ctx, target.UserID)
	if err != nil {
		return err
	}
	b, err := s.Store.GetBusiness(ctx, target.BusinessID)
	if err != nil {
		return err
	}
	if Needs2FA(role, target.SpecimenEnabled, b.Require2FAAll) && !u.TOTPEnabled {
		return err2FA{msg: "this member must enable 2FA before taking that role"}
	}
	target.Role = role
	target.UpdatedAt = time.Now().UTC()
	return s.Store.PutMember(ctx, target)
}

func (s *Service) ChangeTitle(ctx context.Context, actor store.Member, target store.Member, title string, self bool) error {
	if !self && actor.Role != store.RoleAdmin {
		return fmt.Errorf("only an Admin can change another member's title")
	}
	title, err := validate.Title(title)
	if err != nil {
		return err
	}
	target.Title = title
	target.UpdatedAt = time.Now().UTC()
	if err := s.Store.PutMember(ctx, target); err != nil {
		return err
	}
	return s.RefreshTitleAlerts(ctx, target.BusinessID)
}

func (s *Service) EnableSpecimen(ctx context.Context, actor, target store.Member) error {
	if actor.Role != store.RoleAdmin {
		return fmt.Errorf("only an Admin can enable a Specimen")
	}
	u, err := s.Store.GetUser(ctx, target.UserID)
	if err != nil {
		return err
	}
	if !u.TOTPEnabled {
		return err2FA{msg: "the member must enable 2FA before a Specimen can be enabled"}
	}
	if _, err := validate.Title(target.Title); err != nil {
		return fmt.Errorf("the member must have a valid Title")
	}
	target.SpecimenEnabled = true
	target.UpdatedAt = time.Now().UTC()
	if err := s.Store.PutMember(ctx, target); err != nil {
		return err
	}
	spec, err := s.Store.GetSpecimen(ctx, target.BusinessID, target.UserID)
	if err != nil {
		spec = store.Specimen{BusinessID: target.BusinessID, UserID: target.UserID}
	}
	spec.Enabled = true
	spec.UpdatedAt = time.Now().UTC()
	if err := s.Store.PutSpecimen(ctx, spec); err != nil {
		return err
	}
	return s.RefreshTitleAlerts(ctx, target.BusinessID)
}

func (s *Service) DisableSpecimen(ctx context.Context, actor, target store.Member) error {
	if actor.Role != store.RoleAdmin {
		return fmt.Errorf("only an Admin can disable a Specimen")
	}
	target.SpecimenEnabled = false
	target.UpdatedAt = time.Now().UTC()
	if err := s.Store.PutMember(ctx, target); err != nil {
		return err
	}
	spec, err := s.Store.GetSpecimen(ctx, target.BusinessID, target.UserID)
	if err == nil {
		spec.Enabled = false
		spec.UpdatedAt = time.Now().UTC()
		_ = s.Store.PutSpecimen(ctx, spec)
	}
	return s.RefreshTitleAlerts(ctx, target.BusinessID)
}

// CaptureSpecimen saves a new version of the member's own Specimen. A member
// of any role may save before an Admin enables their Specimen, and without
// 2FA, because saving only stores the images. Whether the Specimen is used on documents is decided by
// m.SpecimenEnabled where documents are signed, never by a saved Specimen
// existing.
func (s *Service) CaptureSpecimen(ctx context.Context, u store.User, m store.Member, method, signatureKey, initialsKey string) (store.Specimen, error) {
	if method == "typed" || method == "font" {
		return store.Specimen{}, fmt.Errorf("a business Specimen must be drawn or uploaded")
	}
	if method != "draw" && method != "upload" {
		return store.Specimen{}, fmt.Errorf("draw on screen or upload an image")
	}
	// Written with compare-and-swap so a full save never reuses a version number
	// that a simultaneous save of one part has just taken. The result is the same
	// as before: both images are replaced by what this request sent.
	for attempt := 0; attempt < 8; attempt++ {
		var prev *store.Specimen
		cur, err := s.Store.GetSpecimen(ctx, m.BusinessID, m.UserID)
		if err == nil {
			c := cur
			prev = &c
		} else if errors.Is(err, store.ErrNotFound) {
			cur = store.Specimen{BusinessID: m.BusinessID, UserID: m.UserID, Enabled: m.SpecimenEnabled}
		} else {
			return store.Specimen{}, store.StorageFault(err)
		}
		next, verr := s.nextSpecimenVersion(ctx, m.BusinessID, m.UserID, cur.ActiveVersion)
		if verr != nil {
			return store.Specimen{}, verr
		}
		now := time.Now().UTC()
		spec := cur
		spec.Enabled = m.SpecimenEnabled
		spec.ActiveVersion = next
		spec.SignatureKey = signatureKey
		spec.InitialsKey = initialsKey
		spec.UpdatedAt = now
		ok, err := s.Store.CompareAndSwapSpecimen(ctx, spec, prev)
		if err != nil {
			return store.Specimen{}, err
		}
		if !ok {
			continue
		}
		ver := store.SpecimenVersion{
			BusinessID:   m.BusinessID,
			UserID:       m.UserID,
			Version:      next,
			SignatureKey: signatureKey,
			InitialsKey:  initialsKey,
			ActorID:      u.ID,
			ActorName:    u.FullName,
			Action:       "capture",
			CreatedAt:    now,
		}
		if err := s.Store.PutSpecimenVersion(ctx, ver); err != nil {
			return store.Specimen{}, err
		}
		return spec, nil
	}
	return store.Specimen{}, ErrSpecimenConflict
}

// nextSpecimenVersion returns the next version number: one more than the
// highest number ever used, or than the active number, whichever is larger.
// Using ActiveVersion+1 was wrong after a swap back, because the active number
// was then an older one and the next save reused a number that already
// belonged to a different image. Numbers are never reused, so a document that
// records a version can be matched to it.
func (s *Service) nextSpecimenVersion(ctx context.Context, businessID, userID string, active int) (int, error) {
	highest := active
	vers, err := s.Store.ListSpecimenVersions(ctx, businessID, userID)
	if err != nil {
		// Without the history a new version could reuse an old number.
		return 0, store.StorageFault(err)
	}
	for _, v := range vers {
		if v.Version > highest {
			highest = v.Version
		}
	}
	if highest == 0 {
		return len(vers) + 1, nil
	}
	return highest + 1, nil
}

// SpecimenPart names which image a partial Specimen save replaces.
const (
	SpecimenPartSignature = "signature"
	SpecimenPartInitials  = "initials"
)

// ErrSpecimenConflict is returned when repeated concurrent saves kept changing
// the Specimen before this save could be written.
var ErrSpecimenConflict = fmt.Errorf("your Specimen was changed by another save at the same moment; please try again")

// CaptureSpecimenPart saves a new Specimen version that replaces only the
// signature or only the initials and keeps the other image exactly as it is
// stored now. The read, merge and write are retried when another save lands in
// between, so two tabs saving different parts never overwrite each other.
// Stored versions are only ever appended, never changed.
// Like CaptureSpecimen, a part can be saved before the Specimen is enabled.
// CopySpecimenPart saves a copy of the member's own signature or initials from
// another business as a new version, exactly like CaptureSpecimenPart, and
// records it in the version history as a copy. It never enables the Specimen.
func (s *Service) CopySpecimenPart(ctx context.Context, u store.User, m store.Member, part, key string) (store.Specimen, error) {
	return s.captureSpecimenPart(ctx, u, m, "upload", part, key, true)
}

func (s *Service) CaptureSpecimenPart(ctx context.Context, u store.User, m store.Member, method, part, key string) (store.Specimen, error) {
	return s.captureSpecimenPart(ctx, u, m, method, part, key, false)
}

func (s *Service) captureSpecimenPart(ctx context.Context, u store.User, m store.Member, method, part, key string, copied bool) (store.Specimen, error) {
	if method == "typed" || method == "font" {
		return store.Specimen{}, fmt.Errorf("a business Specimen must be drawn or uploaded")
	}
	if method != "draw" && method != "upload" {
		return store.Specimen{}, fmt.Errorf("draw on screen or upload an image")
	}
	if part != SpecimenPartSignature && part != SpecimenPartInitials {
		return store.Specimen{}, fmt.Errorf("part must be signature or initials")
	}
	if key == "" {
		return store.Specimen{}, fmt.Errorf("the image is missing")
	}
	for attempt := 0; attempt < 8; attempt++ {
		var prev *store.Specimen
		cur, err := s.Store.GetSpecimen(ctx, m.BusinessID, m.UserID)
		if err == nil {
			c := cur
			prev = &c
		} else if errors.Is(err, store.ErrNotFound) {
			cur = store.Specimen{BusinessID: m.BusinessID, UserID: m.UserID, Enabled: m.SpecimenEnabled}
		} else {
			return store.Specimen{}, store.StorageFault(err)
		}
		next, verr := s.nextSpecimenVersion(ctx, m.BusinessID, m.UserID, cur.ActiveVersion)
		if verr != nil {
			return store.Specimen{}, verr
		}
		now := time.Now().UTC()
		out := cur
		out.Enabled = m.SpecimenEnabled
		out.ActiveVersion = next
		out.UpdatedAt = now
		action := "capture"
		if part == SpecimenPartSignature {
			out.SignatureKey = key
			action = "capture_signature"
		} else {
			out.InitialsKey = key
			action = "capture_initials"
		}
		if copied {
			if part == SpecimenPartSignature {
				action = "copy_signature"
			} else {
				action = "copy_initials"
			}
		}
		ok, err := s.Store.CompareAndSwapSpecimen(ctx, out, prev)
		if err != nil {
			return store.Specimen{}, err
		}
		if !ok {
			continue
		}
		ver := store.SpecimenVersion{
			BusinessID:   m.BusinessID,
			UserID:       m.UserID,
			Version:      next,
			SignatureKey: out.SignatureKey,
			InitialsKey:  out.InitialsKey,
			ActorID:      u.ID,
			ActorName:    u.FullName,
			Action:       action,
			CreatedAt:    now,
		}
		if err := s.Store.PutSpecimenVersion(ctx, ver); err != nil {
			return store.Specimen{}, err
		}
		return out, nil
	}
	return store.Specimen{}, ErrSpecimenConflict
}

// SwapSpecimen makes an earlier version the one in use again. The swap is
// recorded as its own new version number (the highest ever used plus one),
// with RestoredVersion naming the version whose images it brought back, so
// version numbers never repeat. The Specimen is written with compare-and-swap,
// so a save made at the same moment is never overwritten.
//
// createdAt is optional. Older history can hold two different rows with the
// same number (from swaps made before this change). When the number alone is
// ambiguous, createdAt picks the exact row; without it the swap is refused
// rather than guessing which image was meant.
func (s *Service) SwapSpecimen(ctx context.Context, u store.User, m store.Member, version int, createdAt string) (store.Specimen, error) {
	for attempt := 0; attempt < 8; attempt++ {
		vers, err := s.Store.ListSpecimenVersions(ctx, m.BusinessID, m.UserID)
		if err != nil {
			return store.Specimen{}, err
		}
		var want time.Time
		if createdAt != "" {
			w, err := time.Parse(time.RFC3339Nano, createdAt)
			if err != nil {
				return store.Specimen{}, fmt.Errorf("createdAt must be a date and time")
			}
			want = w
		}
		var matches []store.SpecimenVersion
		for _, v := range vers {
			if v.Version == version && (strings.HasPrefix(v.Action, "capture") || strings.HasPrefix(v.Action, "copy_")) {
				if createdAt != "" && !v.CreatedAt.Equal(want) {
					continue
				}
				matches = append(matches, v)
			}
		}
		if len(matches) == 0 {
			return store.Specimen{}, fmt.Errorf("that Specimen version was not found")
		}
		found := matches[0]
		for _, v := range matches[1:] {
			if v.SignatureKey != found.SignatureKey || v.InitialsKey != found.InitialsKey {
				return store.Specimen{}, fmt.Errorf("more than one version is numbered v%d; please reload the page and choose the row again", version)
			}
		}
		cur, err := s.Store.GetSpecimen(ctx, m.BusinessID, m.UserID)
		if err != nil {
			if !errors.Is(err, store.ErrNotFound) {
				return store.Specimen{}, store.StorageFault(err)
			}
			return store.Specimen{}, fmt.Errorf("that Specimen version was not found")
		}
		c := cur
		prev := &c
		next, verr := s.nextSpecimenVersion(ctx, m.BusinessID, m.UserID, cur.ActiveVersion)
		if verr != nil {
			return store.Specimen{}, verr
		}
		now := time.Now().UTC()
		out := cur
		out.ActiveVersion = next
		out.SignatureKey = found.SignatureKey
		out.InitialsKey = found.InitialsKey
		out.UpdatedAt = now
		ok, err := s.Store.CompareAndSwapSpecimen(ctx, out, prev)
		if err != nil {
			return store.Specimen{}, err
		}
		if !ok {
			continue
		}
		swap := store.SpecimenVersion{
			BusinessID:      m.BusinessID,
			UserID:          m.UserID,
			Version:         next,
			SignatureKey:    found.SignatureKey,
			InitialsKey:     found.InitialsKey,
			ActorID:         u.ID,
			ActorName:       u.FullName,
			Action:          "swap",
			RestoredVersion: found.Version,
			CreatedAt:       now,
		}
		if err := s.Store.PutSpecimenVersion(ctx, swap); err != nil {
			return store.Specimen{}, err
		}
		return out, nil
	}
	return store.Specimen{}, ErrSpecimenConflict
}

type MatcherView struct {
	People    []store.Member     `json:"people"`
	Templates []store.Template   `json:"templates"`
	Alerts    []store.TitleAlert `json:"alerts"`
}

func (s *Service) Matcher(ctx context.Context, actor store.Member) (MatcherView, error) {
	if actor.Role != store.RoleAdmin {
		return MatcherView{}, fmt.Errorf("only an Admin can open the Title Matcher")
	}
	people, err := s.Store.ListMembers(ctx, actor.BusinessID)
	if err != nil {
		return MatcherView{}, err
	}
	tmpls, err := s.Store.ListTemplates(ctx, actor.BusinessID)
	if err != nil {
		return MatcherView{}, err
	}
	alerts, err := s.Store.ListTitleAlerts(ctx, actor.BusinessID)
	if err != nil {
		return MatcherView{}, store.StorageFault(err)
	}
	return MatcherView{People: people, Templates: tmpls, Alerts: alerts}, nil
}

func (s *Service) ResolveMismatch(ctx context.Context, actor store.Member, userID, personTitle, templateID, templateTitle, kind string) error {
	if actor.Role != store.RoleAdmin {
		return fmt.Errorf("only an Admin can resolve Title mismatches")
	}
	if userID != "" && personTitle != "" {
		target, err := s.Store.GetMember(ctx, actor.BusinessID, userID)
		if err != nil {
			return err
		}
		if err := s.ChangeTitle(ctx, actor, target, personTitle, false); err != nil {
			return err
		}
	}
	if templateID != "" && templateTitle != "" {
		t, err := s.Store.GetTemplate(ctx, actor.BusinessID, templateID)
		if err != nil {
			return err
		}
		title, err := validate.Title(templateTitle)
		if err != nil {
			return err
		}
		if kind == "viewer" {
			t.ViewableByTitles = replaceTitle(t.ViewableByTitles, title)
		} else {
			t.SigningTitles = replaceTitle(t.SigningTitles, title)
		}
		t.UpdatedAt = time.Now().UTC()
		if err := s.Store.PutTemplate(ctx, t); err != nil {
			return err
		}
	}
	return s.RefreshTitleAlerts(ctx, actor.BusinessID)
}

func replaceTitle(list []string, title string) []string {
	if len(list) == 0 {
		return []string{title}
	}
	list[0] = title
	return list
}

// PackageViewNeedsTemplates reports whether CanViewPackage can still depend on
// the business templates for this member and package. When it cannot, the
// caller may skip listing every template, which reads the whole business.
func PackageViewNeedsTemplates(m store.Member, p store.Package) bool {
	if store.PackageInTrash(p) && m.Role != store.RoleAdmin && m.Role != store.RoleFiler {
		return false
	}
	if m.Role == store.RoleAdmin || m.Role == store.RoleFiler {
		return false
	}
	if p.CreatedBy == m.UserID {
		return false
	}
	if p.CompanySignedBy == m.UserID {
		return false
	}
	return true
}

func CanViewPackage(m store.Member, p store.Package, templates []store.Template) bool {
	if store.PackageInTrash(p) && m.Role != store.RoleAdmin && m.Role != store.RoleFiler {
		return false
	}
	if m.Role == store.RoleAdmin || m.Role == store.RoleFiler {
		return true
	}
	if p.CreatedBy == m.UserID {
		return true
	}
	if p.CompanySignedBy == m.UserID {
		return true
	}
	tmplByID := map[string]store.Template{}
	for _, t := range templates {
		tmplByID[t.ID] = t
	}
	if m.Role == store.RoleManager {
		for _, id := range p.TemplateIDs {
			if t, ok := tmplByID[id]; ok && t.CreatedBy == m.UserID {
				return true
			}
		}
	}
	for _, id := range p.TemplateIDs {
		t, ok := tmplByID[id]
		if !ok {
			continue
		}
		for _, title := range t.ViewableByTitles {
			if title == m.Title {
				return true
			}
		}
		if m.SpecimenEnabled {
			for _, title := range t.SigningTitles {
				if title == m.Title {
					return true
				}
			}
		}
	}
	return false
}

func CanUseTemplate(m store.Member, t store.Template) bool {
	if t.Archived {
		return false
	}
	if m.Role == store.RoleAdmin || m.Role == store.RoleManager {
		return true
	}
	for _, title := range t.ViewableByTitles {
		if title == m.Title {
			return true
		}
	}
	return m.Role == store.RoleFiler
}
