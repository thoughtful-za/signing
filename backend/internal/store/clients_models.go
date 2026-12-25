package store

import "time"

const (
	ClientKindPerson  = "person"
	ClientKindCompany = "company"

	ClientStatusActive  = "active"
	ClientStatusMerged  = "merged"
	ClientStatusRemoved = "removed"

	ClientSourcePackage    = "package"
	ClientSourceManual     = "manual"
	ClientSourceAIApproved = "ai_approved"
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
