package store

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"time"
)

const (
	CommentAnchorDoc       = "document"
	CommentAnchorBlock     = "block"
	CommentAnchorSelection = "selection"

	CommentKindComment    = "comment"
	CommentKindSuggestion = "suggestion"

	CommentStatusOpen     = "open"
	CommentStatusResolved = "resolved"
	CommentStatusAccepted = "accepted"
	CommentStatusRejected = "rejected"
	CommentStatusReworded = "reworded"
)

// TemplateVersion is an immutable snapshot of a template saved as a numbered version.
type TemplateVersion struct {
	TemplateID                string            `json:"templateId"`
	BusinessID                string            `json:"businessId"`
	VersionNumber             int               `json:"versionNumber"`
	Major                     int               `json:"major"`
	Minor                     int               `json:"minor"`
	Label                     string            `json:"label"`
	ChangeKind                string            `json:"changeKind,omitempty"`
	Note                      string            `json:"note,omitempty"`
	RestoredFrom              int               `json:"restoredFrom,omitempty"`
	Name                      string            `json:"name"`
	Kind                      string            `json:"kind"`
	HeaderHTML                string            `json:"headerHtml"`
	BodyHTML                  string            `json:"bodyHtml"`
	FooterHTML                string            `json:"footerHtml"`
	Fields                    []Field           `json:"fields"`
	ClientCount               int               `json:"clientCount,omitempty"`
	ClientRoles               []string          `json:"clientRoles,omitempty"`
	RequireInitialsEveryPage  bool              `json:"requireInitialsEveryPage"`
	InitialsCorner            string            `json:"initialsCorner"`
	ExcludeFinalSignaturePage bool              `json:"excludeFinalSignaturePage"`
	Pictures                  []TemplatePicture `json:"pictures,omitempty"`
	CreatedBy                 string            `json:"createdBy"`
	CreatedByName             string            `json:"createdByName"`
	CreatedAt                 time.Time         `json:"createdAt"`
}

// CommentAnchor locates a comment or suggestion inside a template.
type CommentAnchor struct {
	Type          string `json:"type"`
	Part          string `json:"part,omitempty"`
	BlockIndex    int    `json:"blockIndex,omitempty"`
	Quote         string `json:"quote,omitempty"`
	ContextBefore string `json:"contextBefore,omitempty"`
	ContextAfter  string `json:"contextAfter,omitempty"`
	StartOffset   int    `json:"startOffset,omitempty"`
	EndOffset     int    `json:"endOffset,omitempty"`
}

// CommentReply is a threaded reply on a template comment.
type CommentReply struct {
	ID         string    `json:"id"`
	AuthorID   string    `json:"authorId"`
	AuthorName string    `json:"authorName"`
	Body       string    `json:"body"`
	CreatedAt  time.Time `json:"createdAt"`
}

// TemplateComment is a review comment or wording suggestion on a template version.
type TemplateComment struct {
	ID             string         `json:"id"`
	BusinessID     string         `json:"businessId"`
	TemplateID     string         `json:"templateId"`
	VersionNumber  int            `json:"versionNumber"`
	VersionLabel   string         `json:"versionLabel"`
	Kind           string         `json:"kind"`
	Anchor         CommentAnchor  `json:"anchor"`
	Body           string         `json:"body"`
	SuggestionText string         `json:"suggestionText,omitempty"`
	AppliedText    string         `json:"appliedText,omitempty"`
	Status         string         `json:"status"`
	AuthorID       string         `json:"authorId"`
	AuthorName     string         `json:"authorName"`
	CreatedAt      time.Time      `json:"createdAt"`
	UpdatedAt      time.Time      `json:"updatedAt"`
	DecidedBy      string         `json:"decidedBy,omitempty"`
	DecidedByName  string         `json:"decidedByName,omitempty"`
	DecidedAt      *time.Time     `json:"decidedAt,omitempty"`
	DecisionNote   string         `json:"decisionNote,omitempty"`
	Replies        []CommentReply `json:"replies,omitempty"`
	Outdated       bool           `json:"outdated,omitempty"`
}

// TemplateAuditEvent is an append-only audit entry for template versions and comments.
type TemplateAuditEvent struct {
	ID            string         `json:"id"`
	BusinessID    string         `json:"businessId"`
	TemplateID    string         `json:"templateId"`
	Action        string         `json:"action"`
	ActorID       string         `json:"actorId"`
	ActorName     string         `json:"actorName"`
	VersionNumber int            `json:"versionNumber,omitempty"`
	VersionLabel  string         `json:"versionLabel,omitempty"`
	CommentID     string         `json:"commentId,omitempty"`
	Details       map[string]any `json:"details,omitempty"`
	CreatedAt     time.Time      `json:"createdAt"`
}

// TemplateReviewStore persists template versions, comments, and immutable audit events.
type TemplateReviewStore interface {
	PutTemplateVersion(ctx context.Context, v TemplateVersion) error
	GetTemplateVersion(ctx context.Context, businessID, templateID string, versionNumber int) (TemplateVersion, error)
	ListTemplateVersions(ctx context.Context, businessID, templateID string) ([]TemplateVersion, error)

	PutTemplateComment(ctx context.Context, c TemplateComment) error
	GetTemplateComment(ctx context.Context, businessID, templateID, commentID string) (TemplateComment, error)
	ListTemplateComments(ctx context.Context, businessID, templateID string) ([]TemplateComment, error)

	AppendTemplateAudit(ctx context.Context, e TemplateAuditEvent) error
	ListTemplateAudit(ctx context.Context, businessID, templateID string) ([]TemplateAuditEvent, error)
}

func reviewKey(businessID, templateID string) string {
	return businessID + "#" + templateID
}

func (m *Memory) reviewMaps() {
	if m.tplVersions == nil {
		m.tplVersions = map[string]map[int]TemplateVersion{}
	}
	if m.tplComments == nil {
		m.tplComments = map[string]map[string]TemplateComment{}
	}
	if m.tplAudits == nil {
		m.tplAudits = map[string][]TemplateAuditEvent{}
	}
}

func (m *Memory) PutTemplateVersion(_ context.Context, v TemplateVersion) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.reviewMaps()
	k := reviewKey(v.BusinessID, v.TemplateID)
	if m.tplVersions[k] == nil {
		m.tplVersions[k] = map[int]TemplateVersion{}
	}
	// Versions are immutable once written.
	if _, exists := m.tplVersions[k][v.VersionNumber]; exists {
		return fmt.Errorf("template version %d already exists", v.VersionNumber)
	}
	m.tplVersions[k][v.VersionNumber] = v
	return nil
}

func (m *Memory) GetTemplateVersion(_ context.Context, businessID, templateID string, versionNumber int) (TemplateVersion, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	if m.tplVersions == nil {
		return TemplateVersion{}, ErrNotFound
	}
	v, ok := m.tplVersions[reviewKey(businessID, templateID)][versionNumber]
	if !ok {
		return TemplateVersion{}, ErrNotFound
	}
	return v, nil
}

func (m *Memory) ListTemplateVersions(_ context.Context, businessID, templateID string) ([]TemplateVersion, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	if m.tplVersions == nil {
		return nil, nil
	}
	mm := m.tplVersions[reviewKey(businessID, templateID)]
	out := make([]TemplateVersion, 0, len(mm))
	for _, v := range mm {
		out = append(out, v)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].VersionNumber > out[j].VersionNumber })
	return out, nil
}

func (m *Memory) PutTemplateComment(_ context.Context, c TemplateComment) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.reviewMaps()
	k := reviewKey(c.BusinessID, c.TemplateID)
	if m.tplComments[k] == nil {
		m.tplComments[k] = map[string]TemplateComment{}
	}
	c.Outdated = false
	m.tplComments[k][c.ID] = c
	return nil
}

func (m *Memory) GetTemplateComment(_ context.Context, businessID, templateID, commentID string) (TemplateComment, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	if m.tplComments == nil {
		return TemplateComment{}, ErrNotFound
	}
	c, ok := m.tplComments[reviewKey(businessID, templateID)][commentID]
	if !ok {
		return TemplateComment{}, ErrNotFound
	}
	return c, nil
}

func (m *Memory) ListTemplateComments(_ context.Context, businessID, templateID string) ([]TemplateComment, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	if m.tplComments == nil {
		return nil, nil
	}
	mm := m.tplComments[reviewKey(businessID, templateID)]
	out := make([]TemplateComment, 0, len(mm))
	for _, c := range mm {
		out = append(out, c)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].CreatedAt.Equal(out[j].CreatedAt) {
			return out[i].ID < out[j].ID
		}
		return out[i].CreatedAt.Before(out[j].CreatedAt)
	})
	return out, nil
}

func (m *Memory) AppendTemplateAudit(_ context.Context, e TemplateAuditEvent) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.reviewMaps()
	k := reviewKey(e.BusinessID, e.TemplateID)
	m.tplAudits[k] = append(m.tplAudits[k], e)
	return nil
}

func (m *Memory) ListTemplateAudit(_ context.Context, businessID, templateID string) ([]TemplateAuditEvent, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	if m.tplAudits == nil {
		return nil, nil
	}
	src := m.tplAudits[reviewKey(businessID, templateID)]
	out := make([]TemplateAuditEvent, len(src))
	copy(out, src)
	sort.Slice(out, func(i, j int) bool {
		if out[i].CreatedAt.Equal(out[j].CreatedAt) {
			return out[i].ID < out[j].ID
		}
		return out[i].CreatedAt.Before(out[j].CreatedAt)
	})
	return out, nil
}

func templateVersionSK(versionNumber int) string {
	return fmt.Sprintf("V#%06d", versionNumber)
}

func (d *Dynamo) PutTemplateVersion(ctx context.Context, v TemplateVersion) error {
	data, err := encode(v)
	if err != nil {
		return err
	}
	packed, err := d.packLargeData(ctx, v.BusinessID, fmt.Sprintf("%s-v%d", v.TemplateID, v.VersionNumber), data)
	if err != nil {
		return err
	}
	return d.put(ctx, item{
		PK:   "TPLVER#" + v.BusinessID + "#" + v.TemplateID,
		SK:   templateVersionSK(v.VersionNumber),
		Data: packed,
		Type: "template-version",
	})
}

func (d *Dynamo) GetTemplateVersion(ctx context.Context, businessID, templateID string, versionNumber int) (TemplateVersion, error) {
	var raw item
	it, err := d.getItem(ctx, "TPLVER#"+businessID+"#"+templateID, templateVersionSK(versionNumber))
	if err != nil {
		return TemplateVersion{}, err
	}
	raw = it
	plain, err := d.unpackLargeData(ctx, raw.Data)
	if err != nil {
		return TemplateVersion{}, err
	}
	var v TemplateVersion
	if err := json.Unmarshal([]byte(plain), &v); err != nil {
		return TemplateVersion{}, err
	}
	return v, nil
}

func (d *Dynamo) ListTemplateVersions(ctx context.Context, businessID, templateID string) ([]TemplateVersion, error) {
	items, err := d.queryPKPrefix(ctx, "TPLVER#"+businessID+"#"+templateID, "V#")
	if err != nil {
		return nil, err
	}
	out := make([]TemplateVersion, 0, len(items))
	for _, it := range items {
		plain, err := d.unpackLargeData(ctx, it.Data)
		if err != nil {
			return nil, err
		}
		var v TemplateVersion
		if err := json.Unmarshal([]byte(plain), &v); err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].VersionNumber > out[j].VersionNumber })
	return out, nil
}

func (d *Dynamo) PutTemplateComment(ctx context.Context, c TemplateComment) error {
	c.Outdated = false
	data, err := encode(c)
	if err != nil {
		return err
	}
	return d.put(ctx, item{
		PK:   "TPLCMT#" + c.BusinessID + "#" + c.TemplateID,
		SK:   "C#" + strings.TrimSpace(c.ID),
		Data: data,
		Type: "template-comment",
	})
}

func (d *Dynamo) GetTemplateComment(ctx context.Context, businessID, templateID, commentID string) (TemplateComment, error) {
	var c TemplateComment
	err := d.get(ctx, "TPLCMT#"+businessID+"#"+templateID, "C#"+strings.TrimSpace(commentID), &c)
	return c, err
}

func (d *Dynamo) ListTemplateComments(ctx context.Context, businessID, templateID string) ([]TemplateComment, error) {
	items, err := d.queryPKPrefix(ctx, "TPLCMT#"+businessID+"#"+templateID, "C#")
	if err != nil {
		return nil, err
	}
	out := make([]TemplateComment, 0, len(items))
	for _, it := range items {
		var c TemplateComment
		if err := json.Unmarshal([]byte(it.Data), &c); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].CreatedAt.Equal(out[j].CreatedAt) {
			return out[i].ID < out[j].ID
		}
		return out[i].CreatedAt.Before(out[j].CreatedAt)
	})
	return out, nil
}

func (d *Dynamo) AppendTemplateAudit(ctx context.Context, e TemplateAuditEvent) error {
	data, err := encode(e)
	if err != nil {
		return err
	}
	return d.put(ctx, item{
		PK:   "TPLAUDIT#" + e.BusinessID + "#" + e.TemplateID,
		SK:   "A#" + e.CreatedAt.UTC().Format(time.RFC3339Nano) + "#" + e.ID,
		Data: data,
		Type: "template-audit",
	})
}

func (d *Dynamo) ListTemplateAudit(ctx context.Context, businessID, templateID string) ([]TemplateAuditEvent, error) {
	items, err := d.queryPKPrefix(ctx, "TPLAUDIT#"+businessID+"#"+templateID, "A#")
	if err != nil {
		return nil, err
	}
	out := make([]TemplateAuditEvent, 0, len(items))
	for _, it := range items {
		var e TemplateAuditEvent
		if err := json.Unmarshal([]byte(it.Data), &e); err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, nil
}
