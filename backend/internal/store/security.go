package store

import "time"

const (
	SecurityResponseAlert       = "alert"
	SecurityResponseHold        = "hold"
	SecurityResponsePauseEdit   = "pause_edit"
	SecurityResponsePauseAccess = "pause_access"

	SecurityAlertOpen    = "open"
	SecurityAlertCleared = "cleared"

	SecurityCheckPending = "pending"
	SecurityCheckDone    = "done"
	SecurityCheckSkipped = "skipped"

	SecurityPauseTemplate = "template"
	SecurityPauseMember   = "member"
	SecurityPauseAccess   = "access"
)

// SecuritySettings is the business-level Security switch. Off by default.
type SecuritySettings struct {
	BusinessID string    `json:"businessId"`
	Enabled    bool      `json:"enabled"`
	UpdatedBy  string    `json:"updatedBy,omitempty"`
	UpdatedAt  time.Time `json:"updatedAt,omitempty"`
}

// SecurityCheck is one named watch for a business.
type SecurityCheck struct {
	ID          string    `json:"id"`
	BusinessID  string    `json:"businessId"`
	Name        string    `json:"name"`
	TemplateIDs []string  `json:"templateIds,omitempty"`
	Rules       string    `json:"rules"`
	Response    string    `json:"response"`
	Enabled     bool      `json:"enabled"`
	CreatedBy   string    `json:"createdBy,omitempty"`
	CreatedAt   time.Time `json:"createdAt"`
	UpdatedAt   time.Time `json:"updatedAt"`
}

// SecurityFinding is one out-of-line block or value.
type SecurityFinding struct {
	Block         string `json:"block"`
	Value         string `json:"value,omitempty"`
	Usual         string `json:"usual,omitempty"`
	Why           string `json:"why"`
	EnteredBy     string `json:"enteredBy,omitempty"`
	EnteredByName string `json:"enteredByName,omitempty"`
	Surrounding   string `json:"surrounding,omitempty"`
}

// SecurityAlert is one out-of-line result for Admins and Managers.
type SecurityAlert struct {
	ID            string            `json:"id"`
	BusinessID    string            `json:"businessId"`
	BusinessName  string            `json:"businessName"`
	PackageID     string            `json:"packageId"`
	PackageName   string            `json:"packageName"`
	CheckID       string            `json:"checkId"`
	CheckName     string            `json:"checkName"`
	Status        string            `json:"status"`
	Summary       string            `json:"summary"`
	Findings      []SecurityFinding `json:"findings"`
	ActorUserID   string            `json:"actorUserId"`
	ActorName     string            `json:"actorName"`
	Response      string            `json:"response"`
	Actions       []string          `json:"actions,omitempty"`
	SnippetKey    string            `json:"snippetKey,omitempty"`
	SnippetUntil  time.Time         `json:"snippetUntil,omitempty"`
	WhatsAppSent  []string          `json:"whatsappSent,omitempty"`
	CreatedAt     time.Time         `json:"createdAt"`
	ClearedAt     *time.Time        `json:"clearedAt,omitempty"`
	ClearedBy     string            `json:"clearedBy,omitempty"`
	ClearedByName string            `json:"clearedByName,omitempty"`
}

// SecurityPause blocks editing or access until released.
type SecurityPause struct {
	ID         string    `json:"id"`
	BusinessID string    `json:"businessId"`
	Kind       string    `json:"kind"`
	TargetID   string    `json:"targetId"`
	AlertID    string    `json:"alertId"`
	CreatedAt  time.Time `json:"createdAt"`
	// PriorStatus is the member status before Security paused their access.
	PriorStatus string `json:"priorStatus,omitempty"`
}

// SecurityPing tracks one WhatsApp alert conversation for a phone number.
type SecurityPing struct {
	Phone     string    `json:"phone"`
	AlertIDs  []string  `json:"alertIds"`
	SentAt    time.Time `json:"sentAt"`
	RepliedAt time.Time `json:"repliedAt,omitempty"`
}

// SecuritySnippetToken is an unguessable short-lived link to a private snippet image.
type SecuritySnippetToken struct {
	TokenHash string    `json:"tokenHash"`
	AlertID   string    `json:"alertId"`
	BlobKey   string    `json:"blobKey"`
	ExpiresAt time.Time `json:"expiresAt"`
}
