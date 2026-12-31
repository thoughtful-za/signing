package store

import "time"

const (
	RoleAdmin   = "Admin"
	RoleManager = "Manager"
	RoleFiler   = "Filer"
	RoleClerk   = "Clerk"

	MemberActive  = "active"
	MemberPaused  = "paused"
	MemberRemoved = "removed"

	PkgDraft         = "draft"
	PkgSent          = "sent"
	PkgHalfSigned    = "half-signed"
	PkgPendingReview = "pending_review"
	PkgSigned        = "signed"
	PkgDeclined      = "declined"
	PkgCancelled     = "cancelled"

	FieldInitials    = "initials"
	FieldSignature   = "signature"
	FieldSignerName  = "signername"
	FieldSignerTitle = "signertitle"
)

type User struct {
	ID             string    `json:"id"`
	FullName       string    `json:"fullName"`
	Email          string    `json:"email"`
	Phone          string    `json:"phone"`
	EmailVerified  bool      `json:"emailVerified"`
	PhoneVerified  bool      `json:"phoneVerified"`
	PasswordHash   string    `json:"-"`
	TOTPEnabled    bool      `json:"totpEnabled"`
	TOTPSecretEnc  string    `json:"-"`
	RecoveryHashes []string  `json:"-"`
	CreatedAt      time.Time `json:"createdAt"`
	UpdatedAt      time.Time `json:"updatedAt"`
}

func (u User) FullyVerified() bool {
	return u.EmailVerified && u.PhoneVerified
}

type Session struct {
	ID              string `json:"id"`
	UserID          string `json:"userId"`
	FamilyID        string `json:"familyId"`
	AccessHash      string `json:"-"`
	RefreshHash     string `json:"-"`
	PrevRefreshHash string `json:"-"`
	DeviceLabel     string `json:"deviceLabel"`
	IP              string `json:"ip"`
	UserAgent       string `json:"userAgent"`
	// DeviceID is a random id the browser keeps in a first-party cookie, so
	// sign-ins from the same browser can be grouped and a new sign-in can
	// replace that browser's earlier session. Empty on older sessions.
	DeviceID string `json:"deviceId,omitempty"`
	// ReplacesID is the earlier session this browser held when a sign-in
	// started that still needs a 2FA code. It is ended once 2FA is passed.
	ReplacesID string `json:"replacesId,omitempty"`
	Pending2FA bool   `json:"pending2fa"`
	// SignInMethod records how the session started: "password", "email_link",
	// "signup" or "reenable". Empty on sessions created before this was recorded.
	SignInMethod string `json:"signInMethod,omitempty"`
	Revoked      bool   `json:"revoked"`
	// RefreshEnc is the current refresh token, encrypted with the server session
	// secret. It lets a renewal that arrives twice (two tabs, or a retry after a
	// lost response) hand back the same refresh token instead of treating the
	// repeat as theft. Empty on sessions that have not rotated since this was added.
	RefreshEnc string `json:"-"`
	// RefreshRotatedAt is when the refresh token was last replaced by
	// POST /v1/auth/refresh or by a one-time catch-up. A replaced token is
	// accepted on ordinary requests only for RefreshGrace after this time.
	// Zero on sessions that have not replaced a refresh token since this was added.
	RefreshRotatedAt time.Time `json:"-"`
	AccessExpires    time.Time `json:"accessExpires"`
	LastActive       time.Time `json:"lastActive"`
	CreatedAt        time.Time `json:"createdAt"`
}

type OTP struct {
	Purpose string `json:"purpose"`
	Target  string `json:"target"`
	// CodeHash must be persisted. It was tagged json:"-" until Dec 2026, so the
	// DynamoDB JSON blob dropped it and every verification failed.
	CodeHash string `json:"codeHash,omitempty"`
	// Nonce lets the server re-derive the same code on resend (HMAC with a server
	// secret). The code itself is never stored. Empty on records written before
	// reusable codes were introduced.
	Nonce     string    `json:"nonce,omitempty"`
	Attempts  int       `json:"attempts"`
	Verified  bool      `json:"verified"`
	ExpiresAt time.Time `json:"expiresAt"`
	// Rev increments on every conditional write and guards concurrent updates.
	Rev int64 `json:"rev,omitempty"`
}

type MagicLink struct {
	TokenHash string    `json:"-"`
	UserID    string    `json:"userId"`
	Used      bool      `json:"used"`
	ExpiresAt time.Time `json:"expiresAt"`
}

type RateBucket struct {
	Key       string    `json:"key"`
	Count     int       `json:"count"`
	ExpiresAt time.Time `json:"expiresAt"`
}

type Business struct {
	ID                string    `json:"id"`
	Name              string    `json:"name"`
	Handle            string    `json:"handle,omitempty"`
	RegNumber         string    `json:"regNumber"`
	VATNumber         string    `json:"vatNumber"`
	Address           string    `json:"address"`
	ContactEmail      string    `json:"contactEmail"`
	ContactPhone      string    `json:"contactPhone"`
	Website           string    `json:"website"`
	LogoKey           string    `json:"logoKey"`
	BrandColor        string    `json:"brandColor"`
	DefaultExpiryDays int       `json:"defaultExpiryDays"`
	Timezone          string    `json:"timezone"`
	ReminderDays      int       `json:"reminderDays"`
	RedirectURL       string    `json:"redirectUrl"`
	RetentionMonths   int       `json:"retentionMonths"`
	Require2FAAll     bool      `json:"require2faAll"`
	CreatedBy         string    `json:"createdBy"`
	CreatedAt         time.Time `json:"createdAt"`
	UpdatedAt         time.Time `json:"updatedAt"`
}

type Member struct {
	BusinessID      string    `json:"businessId"`
	UserID          string    `json:"userId"`
	Name            string    `json:"name"`
	Title           string    `json:"title"`
	Role            string    `json:"role"`
	Status          string    `json:"status"`
	SpecimenEnabled bool      `json:"specimenEnabled"`
	JoinedAt        time.Time `json:"joinedAt"`
	UpdatedAt       time.Time `json:"updatedAt"`
}

type Invite struct {
	ID         string    `json:"id"`
	BusinessID string    `json:"businessId"`
	Email      string    `json:"email"`
	Name       string    `json:"name"`
	Title      string    `json:"title"`
	Role       string    `json:"role"`
	TokenHash  string    `json:"-"`
	InvitedBy  string    `json:"invitedBy"`
	Accepted   bool      `json:"accepted"`
	ExpiresAt  time.Time `json:"expiresAt"`
	CreatedAt  time.Time `json:"createdAt"`
}

type Specimen struct {
	BusinessID    string    `json:"businessId"`
	UserID        string    `json:"userId"`
	Enabled       bool      `json:"enabled"`
	ActiveVersion int       `json:"activeVersion"`
	SignatureKey  string    `json:"signatureKey"`
	InitialsKey   string    `json:"initialsKey"`
	UpdatedAt     time.Time `json:"updatedAt"`
}

type SpecimenVersion struct {
	BusinessID   string `json:"businessId"`
	UserID       string `json:"userId"`
	Version      int    `json:"version"`
	SignatureKey string `json:"signatureKey"`
	InitialsKey  string `json:"initialsKey"`
	ActorID      string `json:"actorId"`
	ActorName    string `json:"actorName"`
	Action       string `json:"action"`
	// RestoredVersion is set on a swap: the earlier version whose images this
	// swap brought back. The swap itself has its own new Version number.
	RestoredVersion int       `json:"restoredVersion,omitempty"`
	CreatedAt       time.Time `json:"createdAt"`
}

type Field struct {
	ID                  string   `json:"id"`
	Type                string   `json:"type"`
	Label               string   `json:"label"`
	Party               string   `json:"party"`
	MaxLength           int      `json:"maxLength"`
	Options             []string `json:"options,omitempty"`
	SafeForAutoSign     bool     `json:"safeForAutoSign"`
	AutoFillSigningDate bool     `json:"autoFillSigningDate"`
	// PhoneFormat is the display format for a phone block in the agreement:
	// empty keeps the value as entered (default), "international" shows
	// +27 82 111 2222, "local" shows 082 111 2222 for South African numbers.
	PhoneFormat string `json:"phoneFormat,omitempty"`
	// Placed is true when a signature or initials block floats in front of the
	// text. PlaceDx and PlaceDy are millimetre offsets from the inline anchor.
	// Unplaced blocks keep the original inline position.
	Placed   bool    `json:"placed,omitempty"`
	PlaceDx  float64 `json:"placeDx,omitempty"`
	PlaceDy  float64 `json:"placeDy,omitempty"`
	Page     int     `json:"page"`
	X        float64 `json:"x"`
	Y        float64 `json:"y"`
	W        float64 `json:"w"`
	H        float64 `json:"h"`
	Required bool    `json:"required"`
}

type Template struct {
	ID                        string   `json:"id"`
	BusinessID                string   `json:"businessId"`
	Name                      string   `json:"name"`
	Kind                      string   `json:"kind"`
	HeaderHTML                string   `json:"headerHtml"`
	BodyHTML                  string   `json:"bodyHtml"`
	FooterHTML                string   `json:"footerHtml"`
	PDFKey                    string   `json:"pdfKey"`
	Fields                    []Field  `json:"fields"`
	ClientCount               int      `json:"clientCount,omitempty"`
	ClientRoles               []string `json:"clientRoles,omitempty"`
	ViewableByTitles          []string `json:"viewableByTitles"`
	SigningTitles             []string `json:"signingTitles"`
	CompanySignerType         string   `json:"companySignerType"`
	CompanySignerID           string   `json:"companySignerId"`
	AutoSign                  bool     `json:"autoSign"`
	RequireInitialsEveryPage  bool     `json:"requireInitialsEveryPage"`
	InitialsCorner            string   `json:"initialsCorner"`
	ExcludeFinalSignaturePage bool     `json:"excludeFinalSignaturePage"`
	ExpiryDays                int      `json:"expiryDays"`
	Archived                  bool     `json:"archived"`
	PublicID                  string   `json:"publicId,omitempty"`
	Handle                    string   `json:"handle,omitempty"`
	PublicProfile             bool     `json:"publicProfile,omitempty"`
	Category                  string   `json:"category,omitempty"`
	Summary                   string   `json:"summary,omitempty"`
	SourceKind                string   `json:"sourceKind,omitempty"`
	SourceName                string   `json:"sourceName,omitempty"`
	SourceURL                 string   `json:"sourceUrl,omitempty"`
	License                   string   `json:"license,omitempty"`
	SourcePlainText           string   `json:"sourcePlainText,omitempty"`
	AiNote                    string   `json:"aiNote,omitempty"`
	// HTMLOmitted is set on list responses that leave out headerHtml, bodyHtml
	// and footerHtml because the full list would be too large. Load the
	// template with GET /v1/businesses/{id}/templates/{tid} to get its HTML.
	HTMLOmitted bool `json:"htmlOmitted,omitempty"`
	// Pictures lists the stored pictures used by this template. Image bytes
	// are kept in blob storage, not in the HTML.
	Pictures  []TemplatePicture `json:"pictures,omitempty"`
	CreatedBy string            `json:"createdBy"`
	CreatedAt time.Time         `json:"createdAt"`
	UpdatedAt time.Time         `json:"updatedAt"`
	// PublishState is empty on templates saved before publishing existed.
	// Those templates stay published. "draft" means the template cannot be
	// used for a new package yet. A published template is read-only until
	// it is unpublished.
	PublishState string `json:"publishState,omitempty"`
	// SaveAsDraft is a request flag. The web app sets it so a new template
	// stays a draft. API callers that leave it out keep the earlier create
	// behaviour: the new template is published and can be used straight away.
	SaveAsDraft bool `json:"saveAsDraft,omitempty"`
	// AllowComments lets signed-in Signing.co.za users who know the template URL
	// leave review comments and suggestions. Off by default.
	AllowComments bool `json:"allowComments,omitempty"`
	// Versioning: internal serial (1, 2, 3...) plus major.minor and editable label.
	// Legacy templates with CurrentVersion == 0 are treated as v1.0.
	CurrentVersion        int    `json:"currentVersion,omitempty"`
	CurrentVersionMajor   int    `json:"currentVersionMajor,omitempty"`
	CurrentVersionMinor   int    `json:"currentVersionMinor,omitempty"`
	CurrentVersionLabel   string `json:"currentVersionLabel,omitempty"`
	PublishedVersion      int    `json:"publishedVersion,omitempty"`
	PublishedVersionLabel string `json:"publishedVersionLabel,omitempty"`
	// OpenCommentCount is populated on read for in-app notifications.
	OpenCommentCount int `json:"openCommentCount,omitempty"`
}

// IsPublished reports whether this template may be used for a new package.
// Templates saved before publishing existed have an empty PublishState and
// stay published.
func (t Template) IsPublished() bool {
	return t.PublishState != "draft"
}

const PublishedEditError = "this template is published. Unpublish it before making changes"

// TemplatePicture is one stored picture belonging to a template.
type TemplatePicture struct {
	ID          string `json:"id"`
	Key         string `json:"key"`
	ContentType string `json:"contentType"`
	Width       int    `json:"width"`
	Height      int    `json:"height"`
	Bytes       int    `json:"bytes"`
}

// SnapshotPicture is a picture frozen with a sent package.
type SnapshotPicture struct {
	ID          string `json:"id"`
	Key         string `json:"key"`
	ContentType string `json:"contentType"`
	Width       int    `json:"width"`
	Height      int    `json:"height"`
}

type FieldValue struct {
	Value    string `json:"value"`
	Locked   bool   `json:"locked"`
	FilledBy string `json:"filledBy"`
}

type AppliedMark struct {
	FieldID         string    `json:"fieldId"`
	Kind            string    `json:"kind"`
	Method          string    `json:"method"`
	ImageKey        string    `json:"imageKey"`
	SpecimenVersion int       `json:"specimenVersion,omitempty"`
	ClientIndex     int       `json:"clientIndex,omitempty"`
	SignerName      string    `json:"signerName,omitempty"`
	AppliedAt       time.Time `json:"appliedAt"`
	Bulk            bool      `json:"bulk"`
}

type DocumentSnapshot struct {
	TemplateID                string            `json:"templateId"`
	Name                      string            `json:"name"`
	Kind                      string            `json:"kind,omitempty"`
	PDFKey                    string            `json:"pdfKey,omitempty"`
	HeaderHTML                string            `json:"headerHtml"`
	BodyHTML                  string            `json:"bodyHtml"`
	FooterHTML                string            `json:"footerHtml"`
	Fields                    []Field           `json:"fields"`
	ClientCount               int               `json:"clientCount,omitempty"`
	ClientRoles               []string          `json:"clientRoles,omitempty"`
	RequireInitialsEveryPage  bool              `json:"requireInitialsEveryPage"`
	InitialsCorner            string            `json:"initialsCorner"`
	ExcludeFinalSignaturePage bool              `json:"excludeFinalSignaturePage"`
	SigningTitles             []string          `json:"signingTitles,omitempty"`
	CompanySignerID           string            `json:"companySignerId,omitempty"`
	AutoSign                  bool              `json:"autoSign,omitempty"`
	Pictures                  []SnapshotPicture `json:"pictures,omitempty"`
}

type PackageSnapshot struct {
	Documents       []DocumentSnapshot    `json:"documents"`
	ClientCount     int                   `json:"clientCount,omitempty"`
	ClientRoles     []string              `json:"clientRoles,omitempty"`
	PrefilledFields map[string]FieldValue `json:"prefilledFields,omitempty"`
	SentAt          time.Time             `json:"sentAt"`
	// RendererVersion is the PDF layout version chosen when the package was
	// sent. Snapshots written before versions existed have 0 and keep the
	// layout they were sent with, so later copies and the finished PDF look
	// like the document that was sent.
	RendererVersion int `json:"rendererVersion,omitempty"`
	// SeparateDocumentPDFs is true for packages with 2 or more agreements sent
	// after per-agreement PDFs were introduced. Snapshots written before (false)
	// and single-agreement packages keep the single-PDF layout and behaviour.
	SeparateDocumentPDFs bool `json:"separateDocumentPdfs,omitempty"`
	// SignerIdentity is true for packages sent after Business signer name and
	// title blocks became automatic. Older snapshots keep the values they were
	// sent with.
	SignerIdentity bool `json:"signerIdentity,omitempty"`
}

// DocumentPDF holds the stored sent and signed PDFs and SHA-256 hashes for one
// agreement in a multi-agreement package (0-based Index matches
// PackageSnapshot.Documents).
type DocumentPDF struct {
	Index        int    `json:"index"`
	TemplateID   string `json:"templateId,omitempty"`
	Name         string `json:"name"`
	PDFKey       string `json:"pdfKey,omitempty"`
	PDFHash      string `json:"pdfHash,omitempty"`
	SignedPDFKey string `json:"signedPdfKey,omitempty"`
	SignedHash   string `json:"signedHash,omitempty"`
}

type PackageClient struct {
	Index         int        `json:"index"`
	Role          string     `json:"role,omitempty"`
	Name          string     `json:"name"`
	Email         string     `json:"email"`
	Phone         string     `json:"phone"`
	ShortCode     string     `json:"shortCode,omitempty"`
	PINProtected  bool       `json:"pinProtected,omitempty"`
	PINHash       string     `json:"-"`
	ExpiresAt     time.Time  `json:"expiresAt,omitempty"`
	Consented     bool       `json:"consented,omitempty"`
	OpenedAt      *time.Time `json:"openedAt,omitempty"`
	CompletedAt   *time.Time `json:"completedAt,omitempty"`
	DeclinedAt    *time.Time `json:"declinedAt,omitempty"`
	DeclineReason string     `json:"declineReason,omitempty"`
}

type Package struct {
	ID             string   `json:"id"`
	BusinessID     string   `json:"businessId"`
	Name           string   `json:"name"`
	TemplateIDs    []string `json:"templateIds"`
	CreatedBy      string   `json:"createdBy"`
	CreatedByName  string   `json:"createdByName"`
	CreatedByTitle string   `json:"createdByTitle"`
	Status         string   `json:"status"`
	ShortCode      string   `json:"shortCode"`
	ExpiryDays     int      `json:"expiryDays"`
	// ExpiryOverride is the number chosen for this package alone. 0 means the
	// package uses its template or the business setting when the link is made.
	ExpiryOverride  int                   `json:"expiryOverride,omitempty"`
	ExpiresAt       time.Time             `json:"expiresAt"`
	AutoSign        bool                  `json:"autoSign"`
	AutoSignWarning string                `json:"autoSignWarning,omitempty"`
	Fields          map[string]FieldValue `json:"fields"`
	Marks           []AppliedMark         `json:"marks"`
	ClientID        string                `json:"clientId,omitempty"`
	ClientIDs       []string              `json:"clientIds,omitempty"`
	ClientName      string                `json:"clientName"`
	ClientEmail     string                `json:"clientEmail"`
	ClientPhone     string                `json:"clientPhone"`
	Clients         []PackageClient       `json:"clients,omitempty"`
	PINProtected    bool                  `json:"pinProtected,omitempty"`
	PINHash         string                `json:"-"`
	RequireWhatsApp bool                  `json:"requireWhatsapp"`
	RedirectURL     string                `json:"redirectUrl"`
	Message         string                `json:"message"`
	SnapshotKey     string                `json:"snapshotKey,omitempty"`
	PDFKey          string                `json:"pdfKey"`
	SignedPDFKey    string                `json:"signedPdfKey"`
	PDFHash         string                `json:"pdfHash"`
	// DocumentPDFs holds the per-agreement PDFs and hashes for packages sent with
	// SeparateDocumentPDFs enabled (2+ agreements). Empty for single-agreement
	// packages and packages sent before this release.
	DocumentPDFs       []DocumentPDF `json:"documentPdfs,omitempty"`
	Consented          bool          `json:"consented"`
	ClientCompletedAt  *time.Time    `json:"clientCompletedAt,omitempty"`
	CompanySignedBy    string        `json:"companySignedBy,omitempty"`
	CompanySpecimenVer int           `json:"companySpecimenVer,omitempty"`
	// CompanySpecimenSigKey and CompanySpecimenIniKey are the exact Specimen
	// images that were active when the company signed. Older packages do not
	// have them; they are resolved from the version history by time instead.
	CompanySpecimenSigKey string `json:"companySpecimenSigKey,omitempty"`
	CompanySpecimenIniKey string `json:"companySpecimenIniKey,omitempty"`
	// CompanyDocSigns records each agreement's own company signature when the
	// company signs by hand and different agreements are signed by different
	// people. It is empty when one person signed the whole package for the
	// company, which keeps using the CompanySignedBy fields above.
	CompanyDocSigns []CompanyDocSign `json:"companyDocSigns,omitempty"`
	DeclineReason   string           `json:"declineReason,omitempty"`
	DeclinedBy      string           `json:"declinedBy,omitempty"`
	DeletedAt       *time.Time       `json:"deletedAt,omitempty"`
	DeletedBy       string           `json:"deletedBy,omitempty"`
	DeletedByName   string           `json:"deletedByName,omitempty"`
	// Duplicate fields. Set only on a package made by duplicating another one.
	// DuplicatedFrom is the id of the package it was copied from.
	DuplicatedFrom string `json:"duplicatedFrom,omitempty"`
	// DuplicateNeedsCheck is true until the team confirms they checked the
	// values carried over from the original. It cannot be sent before that.
	DuplicateNeedsCheck bool `json:"duplicateNeedsCheck,omitempty"`
	// DuplicateWording is "original" or "latest".
	DuplicateWording string `json:"duplicateWording,omitempty"`
	// DuplicateWordingKey holds the original wording when that was chosen.
	DuplicateWordingKey string `json:"duplicateWordingKey,omitempty"`
	// DuplicatePINNeeded is true when the original used a PIN and the duplicate
	// has no new PIN yet.
	DuplicatePINNeeded bool `json:"duplicatePinNeeded,omitempty"`
	// DuplicatePINNeededFor lists the clients (1-based) of a duplicate that
	// still need a new PIN, because the same client of the original used one.
	DuplicatePINNeededFor []int `json:"duplicatePinNeededFor,omitempty"`
	// DuplicateKeepSame lists the clients (1-based) kept as the same person as
	// in the original package (keepSame). Their details may stay in copied values.
	DuplicateKeepSame []int `json:"duplicateKeepSame,omitempty"`
	// SecurityHold is true while Security is holding this sent package.
	// The frozen document is not changed. Clients cannot sign until an
	// Admin or Manager clears the hold.
	SecurityHold        bool      `json:"securityHold,omitempty"`
	SecurityHoldAlertID string    `json:"securityHoldAlertId,omitempty"`
	SecurityCheck       string    `json:"securityCheck,omitempty"`
	CreatedAt           time.Time `json:"createdAt"`
	UpdatedAt           time.Time `json:"updatedAt"`
}

// CompanyDocSign is one agreement's company signature, made by hand by a
// member allowed to sign that agreement.
type CompanyDocSign struct {
	// Index is the agreement's position in the frozen snapshot, from 0.
	Index       int       `json:"index"`
	SignedBy    string    `json:"signedBy"`
	SignerName  string    `json:"signerName,omitempty"`
	SignerTitle string    `json:"signerTitle,omitempty"`
	SpecimenVer int       `json:"specimenVer"`
	SigKey      string    `json:"sigKey,omitempty"`
	IniKey      string    `json:"iniKey,omitempty"`
	SignedAt    time.Time `json:"signedAt"`
}

type AuditEvent struct {
	ID         string    `json:"id"`
	PackageID  string    `json:"packageId"`
	BusinessID string    `json:"businessId"`
	Action     string    `json:"action"`
	State      string    `json:"state"`
	ActorType  string    `json:"actorType"`
	UserID     string    `json:"userId,omitempty"`
	Name       string    `json:"name"`
	Title      string    `json:"title,omitempty"`
	Role       string    `json:"role,omitempty"`
	IP         string    `json:"ip,omitempty"`
	UserAgent  string    `json:"userAgent,omitempty"`
	Detail     string    `json:"detail,omitempty"`
	ViaAPI     bool      `json:"viaApi,omitempty"`
	PrevHash   string    `json:"prevHash"`
	Hash       string    `json:"hash"`
	CreatedAt  time.Time `json:"createdAt"`
}

type APIKey struct {
	ID         string    `json:"id"`
	BusinessID string    `json:"businessId"`
	Name       string    `json:"name"`
	Prefix     string    `json:"prefix"`
	Hash       string    `json:"-"`
	Role       string    `json:"role"`
	Title      string    `json:"title"`
	UserID     string    `json:"userId"`
	Scopes     []string  `json:"scopes"`
	Revoked    bool      `json:"revoked"`
	CreatedAt  time.Time `json:"createdAt"`
	// Deleted marks a key the owner deleted. The record stays as a tombstone so
	// the key can never work again, and it is left out of every list.
	Deleted bool `json:"deleted,omitempty"`
	// StoppedByDisable marks a key that was switched off because the account
	// that created it was disabled. Such a key can never be turned back on.
	StoppedByDisable bool `json:"stoppedByDisable,omitempty"`
	// DeactivatedByAdmin marks a key switched off from the API keys screen or
	// the revoke endpoint, which may be turned back on.
	DeactivatedByAdmin bool `json:"deactivatedByAdmin,omitempty"`
}

type Webhook struct {
	ID         string    `json:"id"`
	BusinessID string    `json:"businessId"`
	URL        string    `json:"url"`
	Secret     string    `json:"-"`
	Events     []string  `json:"events"`
	CreatedAt  time.Time `json:"createdAt"`
}

type TitleAlert struct {
	BusinessID string    `json:"businessId"`
	Title      string    `json:"title"`
	Kind       string    `json:"kind"`
	TemplateID string    `json:"templateId"`
	CreatedAt  time.Time `json:"createdAt"`

	// Added fields. Existing fields keep their meaning, so older API users are unaffected.
	// Reason is "specimen_off" when an active member holds the signing Title but
	// none of them has an enabled Specimen, or "no_holder" when no active member
	// holds the Title.
	Reason       string             `json:"reason,omitempty"`
	TemplateName string             `json:"templateName,omitempty"`
	Holders      []TitleAlertHolder `json:"holders,omitempty"`
}

// TitleAlertHolder is an active member who holds a Title named in an alert.
type TitleAlertHolder struct {
	UserID          string `json:"userId"`
	Name            string `json:"name"`
	SpecimenEnabled bool   `json:"specimenEnabled"`
}

type Blob struct {
	Key         string
	ContentType string
	Bytes       []byte
}

// ImportUpload is a temporary chunked template-file upload. Chunk bytes live
// in blob storage. The record is removed after the file is imported, or when
// an abandoned upload is cleaned up.
type ImportUpload struct {
	ID             string    `json:"id"`
	BusinessID     string    `json:"businessId"`
	UserID         string    `json:"userId"`
	FileName       string    `json:"fileName"`
	Size           int64     `json:"size"`
	ChunkSize      int       `json:"chunkSize"`
	ChunkCount     int       `json:"chunkCount"`
	ReceivedMask   uint32    `json:"receivedMask"`
	Status         string    `json:"status"`
	ResultHTML     string    `json:"resultHtml,omitempty"`
	ResultName     string    `json:"resultName,omitempty"`
	ResultFormat   string    `json:"resultFormat,omitempty"`
	ResultWarnings []string  `json:"resultWarnings,omitempty"`
	CreatedAt      time.Time `json:"createdAt"`
	ExpiresAt      time.Time `json:"expiresAt"`
}

// TemplatePreviewLink is the share-for-preview link of one template.
// Token is the secret in the public link. Only its SHA-256 is used as the
// lookup key, so a database read by token cannot be done from the key alone.
type TemplatePreviewLink struct {
	BusinessID string    `json:"businessId"`
	TemplateID string    `json:"templateId"`
	Token      string    `json:"token"`
	TokenHash  string    `json:"tokenHash"`
	Active     bool      `json:"active"`
	CreatedBy  string    `json:"createdBy"`
	CreatedAt  time.Time `json:"createdAt"`
	UpdatedAt  time.Time `json:"updatedAt"`
}
