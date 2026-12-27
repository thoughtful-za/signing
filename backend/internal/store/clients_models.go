package store

import "time"

const (
	ClientKindPerson  = "person"
	ClientKindCompany = "company"

	ClientStatusActive  = "active"
	ClientStatusHidden  = "hidden"
	ClientStatusMerged  = "merged"
	ClientStatusRemoved = "removed"

	ClientSourcePackage      = "package"
	ClientSourceManual       = "manual"
	ClientSourceAIApproved   = "ai_approved"
	ClientSourceAIWeeklyTidy = "ai_weekly_tidy"
)

type ClientContact struct {
	ID             string `json:"id"`
	Name           string `json:"name"`
	Role           string `json:"role,omitempty"`
	Email          string `json:"email,omitempty"`
	Phone          string `json:"phone,omitempty"`
	OriginClientID string `json:"originClientId,omitempty"`
}

type ClientField struct {
	ID                string    `json:"id"`
	Key               string    `json:"key"`
	Label             string    `json:"label"`
	Value             string    `json:"value"`
	Sensitive         bool      `json:"sensitive,omitempty"`
	Masked            bool      `json:"masked,omitempty"`
	Current           bool      `json:"current"`
	SourceKind        string    `json:"sourceKind"`
	SourcePackageID   string    `json:"sourcePackageId,omitempty"`
	SourcePackageName string    `json:"sourcePackageName,omitempty"`
	SourceActorID     string    `json:"sourceActorId,omitempty"`
	SourceActorName   string    `json:"sourceActorName,omitempty"`
	OriginClientID    string    `json:"originClientId,omitempty"`
	RecordedAt        time.Time `json:"recordedAt"`
}

type ClientPackageLink struct {
	PackageID   string    `json:"packageId"`
	PackageName string    `json:"packageName"`
	ClientIndex int       `json:"clientIndex"`
	Status      string    `json:"status"`
	UpdatedAt   time.Time `json:"updatedAt"`
	LinkedAt    time.Time `json:"linkedAt"`
}

type ClientMergeRef struct {
	MergeID        string     `json:"mergeId"`
	SourceClientID string     `json:"sourceClientId"`
	SourceName     string     `json:"sourceName"`
	MergedBy       string     `json:"mergedBy"`
	MergedByName   string     `json:"mergedByName"`
	MergedAt       time.Time  `json:"mergedAt"`
	Undone         bool       `json:"undone,omitempty"`
	UndoneAt       *time.Time `json:"undoneAt,omitempty"`
}

type Client struct {
	ID              string              `json:"id"`
	BusinessID      string              `json:"businessId"`
	Kind            string              `json:"kind"`
	Status          string              `json:"status"`
	DisplayName     string              `json:"displayName"`
	NeedsName       bool                `json:"needsName,omitempty"`
	Email           string              `json:"email,omitempty"`
	EmailNormalized string              `json:"emailNormalized,omitempty"`
	Phone           string              `json:"phone,omitempty"`
	PhoneNormalized string              `json:"phoneNormalized,omitempty"`
	CompanyName     string              `json:"companyName,omitempty"`
	Contacts        []ClientContact     `json:"contacts,omitempty"`
	Tags            []string            `json:"tags,omitempty"`
	Notes           string              `json:"notes,omitempty"`
	Fields          []ClientField       `json:"fields,omitempty"`
	PackageLinks    []ClientPackageLink `json:"packageLinks,omitempty"`
	MergedIntoID    string              `json:"mergedIntoId,omitempty"`
	Merges          []ClientMergeRef    `json:"merges,omitempty"`
	// Suppression fields set only on removed clients so old packages and backfill
	// never resurrect a removed record, without keeping raw personal data.
	SuppressedPackageIDs []string   `json:"suppressedPackageIds,omitempty"`
	SuppressedHashes     []string   `json:"suppressedHashes,omitempty"`
	RemovedAt            *time.Time `json:"removedAt,omitempty"`
	RemovedBy            string     `json:"removedBy,omitempty"`
	HiddenAt             *time.Time `json:"hiddenAt,omitempty"`
	HiddenBy             string     `json:"hiddenBy,omitempty"`
	HiddenByName         string     `json:"hiddenByName,omitempty"`
	HiddenByRole         string     `json:"hiddenByRole,omitempty"`

	CreatedBy      string    `json:"createdBy,omitempty"`
	CreatedByName  string    `json:"createdByName,omitempty"`
	CreatedAt      time.Time `json:"createdAt"`
	UpdatedAt      time.Time `json:"updatedAt"`
	LastActivityAt time.Time `json:"lastActivityAt"`
	Rev            int64     `json:"rev,omitempty"`
}

type ClientPage struct {
	Items      []Client `json:"items"`
	NextCursor string   `json:"nextCursor,omitempty"`
}

type ClientHistoryEvent struct {
	ID         string    `json:"id"`
	BusinessID string    `json:"businessId"`
	ClientID   string    `json:"clientId"`
	Action     string    `json:"action"`
	ActorID    string    `json:"actorId,omitempty"`
	ActorName  string    `json:"actorName,omitempty"`
	ActorRole  string    `json:"actorRole,omitempty"`
	FieldLabel string    `json:"fieldLabel,omitempty"`
	Summary    string    `json:"summary"`
	CreatedAt  time.Time `json:"createdAt"`
}

type ClientMergeSnapshot struct {
	ID             string     `json:"id"`
	BusinessID     string     `json:"businessId"`
	TargetClientID string     `json:"targetClientId"`
	SourceClientID string     `json:"sourceClientId"`
	TargetBefore   Client     `json:"targetBefore"`
	SourceBefore   Client     `json:"sourceBefore"`
	ActorID        string     `json:"actorId"`
	ActorName      string     `json:"actorName"`
	CreatedAt      time.Time  `json:"createdAt"`
	Undone         bool       `json:"undone"`
	Removed        bool       `json:"removed,omitempty"`
	UndoneAt       *time.Time `json:"undoneAt,omitempty"`
}

type ClientSyncState struct {
	BusinessID     string    `json:"businessId"`
	LastSyncedAt   time.Time `json:"lastSyncedAt"`
	TotalPackages  int       `json:"totalPackages"`
	ProcessedCount int       `json:"processedCount"`
	Done           bool      `json:"done"`
}

type ClientTidySnapshot struct {
	DisplayName string `json:"displayName,omitempty"`
	Email       string `json:"email,omitempty"`
	Phone       string `json:"phone,omitempty"`
	CompanyName string `json:"companyName,omitempty"`
}

type ClientTidyItem struct {
	ID              string              `json:"id"`
	Kind            string              `json:"kind"` // "format", "merged", "flagged"
	ClientID        string              `json:"clientId"`
	ClientName      string              `json:"clientName"`
	ClientCreatedBy string              `json:"clientCreatedBy,omitempty"`
	SourceClientID  string              `json:"sourceClientId,omitempty"`
	SourceName      string              `json:"sourceName,omitempty"`
	SourceCreatedBy string              `json:"sourceCreatedBy,omitempty"`
	MergeID         string              `json:"mergeId,omitempty"`
	Summary         string              `json:"summary"`
	Reason          string              `json:"reason,omitempty"`
	Before          *ClientTidySnapshot `json:"before,omitempty"`
	After           *ClientTidySnapshot `json:"after,omitempty"`
	Undone          bool                `json:"undone,omitempty"`
	UndoneAt        *time.Time          `json:"undoneAt,omitempty"`
	UndoneBy        string              `json:"undoneBy,omitempty"`
	// Pending is set when the change was recorded just before it was applied.
	// A pending item is confirmed (or dropped) once the run finishes or resumes.
	Pending bool `json:"pending,omitempty"`
	// Redacted is set when POPIA removal scrubbed this item's personal data.
	Redacted bool `json:"redacted,omitempty"`
}

// ClientTidySkip remembers a weekly tidy change an Admin undid, so later
// weekly runs do not apply it again.
type ClientTidySkip struct {
	Kind     string `json:"kind"` // "merge" or "format"
	ClientID string `json:"clientId"`
	OtherID  string `json:"otherId,omitempty"` // merge: the other client of the pair
	Field    string `json:"field,omitempty"`   // format: displayName, email, phone, companyName
	Before   string `json:"before,omitempty"`  // format: value restored by the undo
	After    string `json:"after,omitempty"`   // format: value the tidy had written
}

type ClientTidyReport struct {
	BusinessID   string           `json:"businessId"`
	LastRunAt    time.Time        `json:"lastRunAt"`
	NextRunAt    time.Time        `json:"nextRunAt"`
	RunningUntil *time.Time       `json:"runningUntil,omitempty"`
	Status       string           `json:"status"` // "ok", "budget_exhausted", "not_configured", "error", "off"
	Message      string           `json:"message,omitempty"`
	Items        []ClientTidyItem `json:"items,omitempty"`
	Rev          int64            `json:"rev,omitempty"`
	// RunInProgress marks a run that claimed the report and has not finished.
	RunInProgress bool `json:"runInProgress,omitempty"`
	// Incomplete marks a finished run that stopped early to stay within the
	// request time limit. The next run continues and keeps these items.
	Incomplete bool `json:"incomplete,omitempty"`
	// NoClients marks a run that found no active clients, so it retries sooner.
	NoClients bool `json:"noClients,omitempty"`
	// Undone keeps undone merges and formatting across weekly runs.
	Undone []ClientTidySkip `json:"undone,omitempty"`
}

// ClientsAIConsent is the Admin opt-in for AI organizing of this business's
// client records. Missing records mean off and not yet decided.
type ClientsAIConsent struct {
	BusinessID    string    `json:"businessId"`
	Enabled       bool      `json:"enabled"`
	Decided       bool      `json:"decided"`
	ChangedBy     string    `json:"changedBy,omitempty"`
	ChangedByName string    `json:"changedByName,omitempty"`
	ChangedByRole string    `json:"changedByRole,omitempty"`
	ChangedAt     time.Time `json:"changedAt,omitempty"`
	Rev           int64     `json:"rev,omitempty"`
}

// ClientsAIHistoryID is the reserved client-history key for consent changes.
const ClientsAIHistoryID = "_clients_ai"
