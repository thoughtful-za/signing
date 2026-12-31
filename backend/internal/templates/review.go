package templates

import (
	"context"
	"errors"
	"fmt"
	"html"
	"regexp"
	"strings"
	"time"

	"github.com/thoughtful-za/signing/internal/crypto"
	"github.com/thoughtful-za/signing/internal/store"
)

const (
	MaxVersionLabelLen = 30
	MaxVersionNoteLen  = 300
	MaxCommentBodyLen  = 4000
	MaxSuggestionLen   = 4000
	MaxQuoteLen        = 1000
)

var multiSpaceRE = regexp.MustCompile(`\s+`)

// EffectiveVersionInfo returns the template's current serial, major, minor, and label,
// treating legacy templates (CurrentVersion == 0) as serial 1 (v1.0).
func EffectiveVersionInfo(t store.Template) (serial, major, minor int, label string) {
	serial = t.CurrentVersion
	if serial < 1 {
		serial = 1
	}
	major = t.CurrentVersionMajor
	minor = t.CurrentVersionMinor
	if major < 1 {
		major = 1
		minor = 0
	}
	label = strings.TrimSpace(t.CurrentVersionLabel)
	if label == "" {
		label = fmt.Sprintf("v%d.%d", major, minor)
	}
	return serial, major, minor, label
}

func snapshotFromTemplate(t store.Template, serial, major, minor int, label, changeKind, note string, restoredFrom int, actorID, actorName string, at time.Time) store.TemplateVersion {
	fields := make([]store.Field, len(t.Fields))
	copy(fields, t.Fields)
	roles := make([]string, len(t.ClientRoles))
	copy(roles, t.ClientRoles)
	pics := make([]store.TemplatePicture, len(t.Pictures))
	copy(pics, t.Pictures)
	return store.TemplateVersion{
		TemplateID:                t.ID,
		BusinessID:                t.BusinessID,
		VersionNumber:             serial,
		Major:                     major,
		Minor:                     minor,
		Label:                     label,
		ChangeKind:                changeKind,
		Note:                      strings.TrimSpace(note),
		RestoredFrom:              restoredFrom,
		Name:                      t.Name,
		Kind:                      t.Kind,
		HeaderHTML:                t.HeaderHTML,
		BodyHTML:                  t.BodyHTML,
		FooterHTML:                t.FooterHTML,
		Fields:                    fields,
		ClientCount:               t.ClientCount,
		ClientRoles:               roles,
		RequireInitialsEveryPage:  t.RequireInitialsEveryPage,
		InitialsCorner:            t.InitialsCorner,
		ExcludeFinalSignaturePage: t.ExcludeFinalSignaturePage,
		Pictures:                  pics,
		CreatedBy:                 actorID,
		CreatedByName:             actorName,
		CreatedAt:                 at,
	}
}

func (s *Service) reviewStore() (store.TemplateReviewStore, error) {
	rs, ok := s.Store.(store.TemplateReviewStore)
	if !ok {
		return nil, fmt.Errorf("template versioning and comments are not available on this store")
	}
	return rs, nil
}

func (s *Service) appendAudit(ctx context.Context, businessID, templateID, action, actorID, actorName string, versionNum int, versionLabel, commentID string, details map[string]any) {
	rs, err := s.reviewStore()
	if err != nil {
		return
	}
	id, err := crypto.RandomHex(8)
	if err != nil {
		id = fmt.Sprintf("%d", time.Now().UTC().UnixNano())
	}
	_ = rs.AppendTemplateAudit(ctx, store.TemplateAuditEvent{
		ID:            id,
		BusinessID:    businessID,
		TemplateID:    templateID,
		Action:        action,
		ActorID:       actorID,
		ActorName:     actorName,
		VersionNumber: versionNum,
		VersionLabel:  versionLabel,
		CommentID:     commentID,
		Details:       details,
		CreatedAt:     time.Now().UTC(),
	})
}

func (s *Service) userName(ctx context.Context, userID string) string {
	if strings.TrimSpace(userID) == "" {
		return ""
	}
	u, err := s.Store.GetUser(ctx, userID)
	if err != nil {
		return ""
	}
	if strings.TrimSpace(u.FullName) != "" {
		return strings.TrimSpace(u.FullName)
	}
	return u.Email
}

// EnsureBaselineVersion records v1.0 for an existing template that has no stored versions yet.
func (s *Service) EnsureBaselineVersion(ctx context.Context, t store.Template) ([]store.TemplateVersion, error) {
	rs, err := s.reviewStore()
	if err != nil {
		return nil, err
	}
	list, err := rs.ListTemplateVersions(ctx, t.BusinessID, t.ID)
	if err != nil {
		return nil, err
	}
	if len(list) > 0 {
		return list, nil
	}
	serial, major, minor, label := EffectiveVersionInfo(t)
	createdAt := t.UpdatedAt
	if createdAt.IsZero() {
		createdAt = t.CreatedAt
	}
	if createdAt.IsZero() {
		createdAt = time.Now().UTC()
	}
	v1 := snapshotFromTemplate(t, serial, major, minor, label, "initial", "", 0, t.CreatedBy, s.userName(ctx, t.CreatedBy), createdAt)
	if err := rs.PutTemplateVersion(ctx, v1); err != nil {
		// Another request may have written v1 concurrently; reload.
		list2, lerr := rs.ListTemplateVersions(ctx, t.BusinessID, t.ID)
		if lerr == nil && len(list2) > 0 {
			return list2, nil
		}
		return nil, err
	}
	return []store.TemplateVersion{v1}, nil
}

// ListVersions returns all versions of a template (newest first), ensuring v1.0 exists for legacy templates.
func (s *Service) ListVersions(ctx context.Context, businessID, templateID string) ([]store.TemplateVersion, error) {
	t, err := s.Store.GetTemplate(ctx, businessID, templateID)
	if err != nil {
		return nil, err
	}
	return s.EnsureBaselineVersion(ctx, t)
}

// GetVersion returns one version snapshot.
func (s *Service) GetVersion(ctx context.Context, businessID, templateID string, versionNumber int) (store.TemplateVersion, error) {
	if versionNumber < 1 {
		return store.TemplateVersion{}, store.ErrNotFound
	}
	t, err := s.Store.GetTemplate(ctx, businessID, templateID)
	if err != nil {
		return store.TemplateVersion{}, err
	}
	list, err := s.EnsureBaselineVersion(ctx, t)
	if err != nil {
		return store.TemplateVersion{}, err
	}
	for _, v := range list {
		if v.VersionNumber == versionNumber {
			return v, nil
		}
	}
	return store.TemplateVersion{}, store.ErrNotFound
}

// SaveVersionInput carries the options for saving a new template version.
type SaveVersionInput struct {
	Template   *store.Template `json:"template,omitempty"`
	ChangeKind string          `json:"changeKind"` // "major" or "minor"
	Label      string          `json:"label"`
	Note       string          `json:"note"`
}

func validateVersionLabel(label string, existing []store.TemplateVersion) (string, error) {
	label = strings.TrimSpace(label)
	if label == "" {
		return "", fmt.Errorf("give this version a label")
	}
	if len([]rune(label)) > MaxVersionLabelLen {
		return "", fmt.Errorf("version label must be %d characters or fewer", MaxVersionLabelLen)
	}
	for _, v := range existing {
		if strings.EqualFold(strings.TrimSpace(v.Label), label) {
			return "", fmt.Errorf("a version labelled %q already exists on this template", label)
		}
	}
	return label, nil
}

// SaveNewVersion saves any pending template edits and records an immutable new version snapshot.
func (s *Service) SaveNewVersion(ctx context.Context, actor store.Member, biz store.Business, templateID string, in SaveVersionInput) (store.Template, store.TemplateVersion, error) {
	if actor.Role != store.RoleAdmin && actor.Role != store.RoleManager {
		return store.Template{}, store.TemplateVersion{}, fmt.Errorf("only a Manager or Admin can edit templates")
	}
	rs, err := s.reviewStore()
	if err != nil {
		return store.Template{}, store.TemplateVersion{}, err
	}
	existing, err := s.Store.GetTemplate(ctx, actor.BusinessID, templateID)
	if err != nil {
		return store.Template{}, store.TemplateVersion{}, err
	}
	if existing.IsPublished() {
		return store.Template{}, store.TemplateVersion{}, fmt.Errorf("%s", store.PublishedEditError)
	}
	// Ensure baseline v1.0 is recorded from the prior saved state BEFORE overwriting with new edits.
	versions, err := s.EnsureBaselineVersion(ctx, existing)
	if err != nil {
		return store.Template{}, store.TemplateVersion{}, err
	}

	cur := existing
	if in.Template != nil {
		toSave := *in.Template
		toSave.ID = templateID
		saved, serr := s.Save(ctx, actor, biz, toSave)
		if serr != nil {
			return store.Template{}, store.TemplateVersion{}, serr
		}
		cur = saved
	}

	maxSerial := 0
	lastMajor, lastMinor := 1, 0
	if len(versions) > 0 {
		for _, v := range versions {
			if v.VersionNumber > maxSerial {
				maxSerial = v.VersionNumber
				lastMajor = v.Major
				lastMinor = v.Minor
			}
		}
	}
	if lastMajor < 1 {
		lastMajor = 1
		lastMinor = 0
	}

	kind := strings.ToLower(strings.TrimSpace(in.ChangeKind))
	if kind != "major" && kind != "minor" {
		kind = "minor"
	}
	nextSerial := maxSerial + 1
	nextMajor, nextMinor := lastMajor, lastMinor+1
	if kind == "major" {
		nextMajor = lastMajor + 1
		nextMinor = 0
	}
	label := strings.TrimSpace(in.Label)
	if label == "" {
		label = fmt.Sprintf("v%d.%d", nextMajor, nextMinor)
	}
	label, err = validateVersionLabel(label, versions)
	if err != nil {
		return store.Template{}, store.TemplateVersion{}, err
	}
	note := strings.TrimSpace(in.Note)
	if len([]rune(note)) > MaxVersionNoteLen {
		return store.Template{}, store.TemplateVersion{}, fmt.Errorf("version note must be %d characters or fewer", MaxVersionNoteLen)
	}

	now := time.Now().UTC()
	actorName := s.userName(ctx, actor.UserID)
	ver := snapshotFromTemplate(cur, nextSerial, nextMajor, nextMinor, label, kind, note, 0, actor.UserID, actorName, now)
	if err := rs.PutTemplateVersion(ctx, ver); err != nil {
		return store.Template{}, store.TemplateVersion{}, err
	}

	cur.CurrentVersion = nextSerial
	cur.CurrentVersionMajor = nextMajor
	cur.CurrentVersionMinor = nextMinor
	cur.CurrentVersionLabel = label
	cur.UpdatedAt = now
	if err := s.Store.PutTemplate(ctx, cur); err != nil {
		return store.Template{}, store.TemplateVersion{}, err
	}
	s.appendAudit(ctx, cur.BusinessID, cur.ID, "version.created", actor.UserID, actorName, nextSerial, label, "", map[string]any{
		"changeKind": kind,
		"note":       note,
	})
	return cur, ver, nil
}

// RestoreVersion copies an earlier version's content onto the template and records it as a brand new version.
func (s *Service) RestoreVersion(ctx context.Context, actor store.Member, biz store.Business, templateID string, targetVersion int, customLabel, note string) (store.Template, store.TemplateVersion, error) {
	if actor.Role != store.RoleAdmin && actor.Role != store.RoleManager {
		return store.Template{}, store.TemplateVersion{}, fmt.Errorf("only a Manager or Admin can edit templates")
	}
	rs, err := s.reviewStore()
	if err != nil {
		return store.Template{}, store.TemplateVersion{}, err
	}
	existing, err := s.Store.GetTemplate(ctx, actor.BusinessID, templateID)
	if err != nil {
		return store.Template{}, store.TemplateVersion{}, err
	}
	if existing.IsPublished() {
		return store.Template{}, store.TemplateVersion{}, fmt.Errorf("%s", store.PublishedEditError)
	}
	versions, err := s.EnsureBaselineVersion(ctx, existing)
	if err != nil {
		return store.Template{}, store.TemplateVersion{}, err
	}
	var src *store.TemplateVersion
	maxSerial := 0
	lastMajor, lastMinor := 1, 0
	for i := range versions {
		v := versions[i]
		if v.VersionNumber == targetVersion {
			cp := v
			src = &cp
		}
		if v.VersionNumber > maxSerial {
			maxSerial = v.VersionNumber
			lastMajor = v.Major
			lastMinor = v.Minor
		}
	}
	if src == nil {
		return store.Template{}, store.TemplateVersion{}, store.ErrNotFound
	}
	if lastMajor < 1 {
		lastMajor = 1
		lastMinor = 0
	}

	nextSerial := maxSerial + 1
	nextMajor, nextMinor := lastMajor, lastMinor+1
	label := strings.TrimSpace(customLabel)
	if label == "" {
		label = fmt.Sprintf("v%d.%d", nextMajor, nextMinor)
	}
	label, err = validateVersionLabel(label, versions)
	if err != nil {
		return store.Template{}, store.TemplateVersion{}, err
	}
	note = strings.TrimSpace(note)
	if note == "" {
		note = fmt.Sprintf("Restored from %s", src.Label)
	}
	if len([]rune(note)) > MaxVersionNoteLen {
		return store.Template{}, store.TemplateVersion{}, fmt.Errorf("version note must be %d characters or fewer", MaxVersionNoteLen)
	}

	restored := existing
	restored.Name = src.Name
	restored.HeaderHTML = src.HeaderHTML
	restored.BodyHTML = src.BodyHTML
	restored.FooterHTML = src.FooterHTML
	restored.Fields = make([]store.Field, len(src.Fields))
	copy(restored.Fields, src.Fields)
	restored.ClientCount = src.ClientCount
	restored.ClientRoles = make([]string, len(src.ClientRoles))
	copy(restored.ClientRoles, src.ClientRoles)
	restored.RequireInitialsEveryPage = src.RequireInitialsEveryPage
	restored.InitialsCorner = src.InitialsCorner
	restored.ExcludeFinalSignaturePage = src.ExcludeFinalSignaturePage
	if len(src.Pictures) > 0 {
		restored.Pictures = make([]store.TemplatePicture, len(src.Pictures))
		copy(restored.Pictures, src.Pictures)
	}

	saved, err := s.Save(ctx, actor, biz, restored)
	if err != nil {
		return store.Template{}, store.TemplateVersion{}, err
	}
	now := time.Now().UTC()
	actorName := s.userName(ctx, actor.UserID)
	ver := snapshotFromTemplate(saved, nextSerial, nextMajor, nextMinor, label, "restore", note, src.VersionNumber, actor.UserID, actorName, now)
	if err := rs.PutTemplateVersion(ctx, ver); err != nil {
		return store.Template{}, store.TemplateVersion{}, err
	}
	saved.CurrentVersion = nextSerial
	saved.CurrentVersionMajor = nextMajor
	saved.CurrentVersionMinor = nextMinor
	saved.CurrentVersionLabel = label
	saved.UpdatedAt = now
	if err := s.Store.PutTemplate(ctx, saved); err != nil {
		return store.Template{}, store.TemplateVersion{}, err
	}
	s.appendAudit(ctx, saved.BusinessID, saved.ID, "version.restored", actor.UserID, actorName, nextSerial, label, "", map[string]any{
		"restoredFrom":      src.VersionNumber,
		"restoredFromLabel": src.Label,
		"note":              note,
	})
	return saved, ver, nil
}

func normalizePlainText(rawHTML string) string {
	s := tagRE.ReplaceAllString(rawHTML, " ")
	s = html.UnescapeString(s)
	s = strings.ReplaceAll(s, " ", " ")
	s = strings.TrimSpace(multiSpaceRE.ReplaceAllString(s, " "))
	return s
}

// IsAnchorOutdated checks whether a comment's quoted text still exists in the template's current HTML.
func IsAnchorOutdated(t store.Template, a store.CommentAnchor) bool {
	if a.Type == "" || a.Type == store.CommentAnchorDoc {
		return false
	}
	quote := strings.TrimSpace(multiSpaceRE.ReplaceAllString(strings.ReplaceAll(a.Quote, " ", " "), " "))
	if quote == "" {
		return false
	}
	var source string
	switch a.Part {
	case "headerHtml":
		source = t.HeaderHTML
	case "footerHtml":
		source = t.FooterHTML
	default:
		source = t.HeaderHTML + " " + t.BodyHTML + " " + t.FooterHTML
	}
	plain := normalizePlainText(source)
	return !strings.Contains(plain, quote)
}

// ListComments returns all comments on a template with computed Outdated flags and open count.
func (s *Service) ListComments(ctx context.Context, t store.Template) ([]store.TemplateComment, int, error) {
	rs, err := s.reviewStore()
	if err != nil {
		return nil, 0, err
	}
	list, err := rs.ListTemplateComments(ctx, t.BusinessID, t.ID)
	if err != nil {
		return nil, 0, err
	}
	openCount := 0
	for i := range list {
		list[i].Outdated = IsAnchorOutdated(t, list[i].Anchor)
		if list[i].Status == store.CommentStatusOpen {
			openCount++
		}
	}
	if list == nil {
		list = []store.TemplateComment{}
	}
	return list, openCount, nil
}

// CreateCommentInput holds fields for creating a comment or suggestion.
type CreateCommentInput struct {
	Kind           string              `json:"kind"`
	Anchor         store.CommentAnchor `json:"anchor"`
	Body           string              `json:"body"`
	SuggestionText string              `json:"suggestionText"`
}

// AddComment adds a comment or suggestion on a template for a signed-in user.
func (s *Service) AddComment(ctx context.Context, user store.User, t store.Template, in CreateCommentInput) (store.TemplateComment, error) {
	rs, err := s.reviewStore()
	if err != nil {
		return store.TemplateComment{}, err
	}
	kind := strings.ToLower(strings.TrimSpace(in.Kind))
	if kind == "" {
		kind = store.CommentKindComment
	}
	if kind != store.CommentKindComment && kind != store.CommentKindSuggestion {
		return store.TemplateComment{}, fmt.Errorf("comment kind must be comment or suggestion")
	}
	body := strings.TrimSpace(in.Body)
	suggestion := strings.TrimSpace(in.SuggestionText)
	if kind == store.CommentKindComment && body == "" {
		return store.TemplateComment{}, fmt.Errorf("write a comment first")
	}
	if kind == store.CommentKindSuggestion && suggestion == "" {
		return store.TemplateComment{}, fmt.Errorf("enter the suggested wording first")
	}
	if len([]rune(body)) > MaxCommentBodyLen {
		return store.TemplateComment{}, fmt.Errorf("comment is too long")
	}
	if len([]rune(suggestion)) > MaxSuggestionLen {
		return store.TemplateComment{}, fmt.Errorf("suggestion is too long")
	}
	anchor := in.Anchor
	switch anchor.Type {
	case "", store.CommentAnchorDoc:
		anchor.Type = store.CommentAnchorDoc
	case store.CommentAnchorBlock, store.CommentAnchorSelection:
		anchor.Quote = strings.TrimSpace(anchor.Quote)
		if len([]rune(anchor.Quote)) > MaxQuoteLen {
			anchor.Quote = string([]rune(anchor.Quote)[:MaxQuoteLen])
		}
		if anchor.Part != "headerHtml" && anchor.Part != "footerHtml" {
			anchor.Part = "bodyHtml"
		}
	default:
		return store.TemplateComment{}, fmt.Errorf("invalid comment anchor type")
	}

	verNum, _, _, verLabel := EffectiveVersionInfo(t)
	if t.IsPublished() && t.PublishedVersion > 0 {
		verNum = t.PublishedVersion
		if strings.TrimSpace(t.PublishedVersionLabel) != "" {
			verLabel = t.PublishedVersionLabel
		}
	}
	id, err := crypto.RandomHex(8)
	if err != nil {
		return store.TemplateComment{}, err
	}
	now := time.Now().UTC()
	authorName := strings.TrimSpace(user.FullName)
	if authorName == "" {
		authorName = user.Email
	}
	c := store.TemplateComment{
		ID:             id,
		BusinessID:     t.BusinessID,
		TemplateID:     t.ID,
		VersionNumber:  verNum,
		VersionLabel:   verLabel,
		Kind:           kind,
		Anchor:         anchor,
		Body:           body,
		SuggestionText: suggestion,
		Status:         store.CommentStatusOpen,
		AuthorID:       user.ID,
		AuthorName:     authorName,
		CreatedAt:      now,
		UpdatedAt:      now,
		Replies:        []store.CommentReply{},
	}
	if err := rs.PutTemplateComment(ctx, c); err != nil {
		return store.TemplateComment{}, err
	}
	s.appendAudit(ctx, t.BusinessID, t.ID, "comment.created", user.ID, authorName, verNum, verLabel, c.ID, map[string]any{
		"kind":       kind,
		"anchorType": anchor.Type,
	})
	return c, nil
}

// AddCommentReply appends a reply to an existing comment.
func (s *Service) AddCommentReply(ctx context.Context, user store.User, t store.Template, commentID, body string) (store.TemplateComment, error) {
	rs, err := s.reviewStore()
	if err != nil {
		return store.TemplateComment{}, err
	}
	body = strings.TrimSpace(body)
	if body == "" {
		return store.TemplateComment{}, fmt.Errorf("write a reply first")
	}
	if len([]rune(body)) > MaxCommentBodyLen {
		return store.TemplateComment{}, fmt.Errorf("reply is too long")
	}
	c, err := rs.GetTemplateComment(ctx, t.BusinessID, t.ID, commentID)
	if err != nil {
		return store.TemplateComment{}, err
	}
	rid, err := crypto.RandomHex(6)
	if err != nil {
		return store.TemplateComment{}, err
	}
	now := time.Now().UTC()
	authorName := strings.TrimSpace(user.FullName)
	if authorName == "" {
		authorName = user.Email
	}
	c.Replies = append(c.Replies, store.CommentReply{
		ID:         rid,
		AuthorID:   user.ID,
		AuthorName: authorName,
		Body:       body,
		CreatedAt:  now,
	})
	c.UpdatedAt = now
	if err := rs.PutTemplateComment(ctx, c); err != nil {
		return store.TemplateComment{}, err
	}
	s.appendAudit(ctx, t.BusinessID, t.ID, "comment.replied", user.ID, authorName, c.VersionNumber, c.VersionLabel, c.ID, map[string]any{
		"replyId": rid,
	})
	c.Outdated = IsAnchorOutdated(t, c.Anchor)
	return c, nil
}

// ResolveComment marks a comment resolved or reopens it.
func (s *Service) ResolveComment(ctx context.Context, actor store.Member, t store.Template, commentID string, resolved bool) (store.TemplateComment, error) {
	if actor.Role != store.RoleAdmin && actor.Role != store.RoleManager {
		return store.TemplateComment{}, fmt.Errorf("only a Manager or Admin can resolve comments")
	}
	rs, err := s.reviewStore()
	if err != nil {
		return store.TemplateComment{}, err
	}
	c, err := rs.GetTemplateComment(ctx, t.BusinessID, t.ID, commentID)
	if err != nil {
		return store.TemplateComment{}, err
	}
	now := time.Now().UTC()
	actorName := s.userName(ctx, actor.UserID)
	if resolved {
		c.Status = store.CommentStatusResolved
		c.DecidedBy = actor.UserID
		c.DecidedByName = actorName
		c.DecidedAt = &now
	} else {
		c.Status = store.CommentStatusOpen
	}
	c.UpdatedAt = now
	if err := rs.PutTemplateComment(ctx, c); err != nil {
		return store.TemplateComment{}, err
	}
	action := "comment.reopened"
	if resolved {
		action = "comment.resolved"
	}
	s.appendAudit(ctx, t.BusinessID, t.ID, action, actor.UserID, actorName, c.VersionNumber, c.VersionLabel, c.ID, nil)
	c.Outdated = IsAnchorOutdated(t, c.Anchor)
	return c, nil
}

// DecideSuggestion records accept, reject, or reword on a suggestion comment and logs an immutable audit event.
func (s *Service) DecideSuggestion(ctx context.Context, actor store.Member, t store.Template, commentID, decision, appliedText, note string) (store.TemplateComment, error) {
	if actor.Role != store.RoleAdmin && actor.Role != store.RoleManager {
		return store.TemplateComment{}, fmt.Errorf("only a Manager or Admin can decide on suggestions")
	}
	rs, err := s.reviewStore()
	if err != nil {
		return store.TemplateComment{}, err
	}
	c, err := rs.GetTemplateComment(ctx, t.BusinessID, t.ID, commentID)
	if err != nil {
		return store.TemplateComment{}, err
	}
	if c.Kind != store.CommentKindSuggestion {
		return store.TemplateComment{}, fmt.Errorf("this comment is not a suggestion")
	}
	decision = strings.ToLower(strings.TrimSpace(decision))
	var nextStatus, action string
	switch decision {
	case "accept":
		if t.IsPublished() {
			return store.TemplateComment{}, fmt.Errorf("%s", store.PublishedEditError)
		}
		nextStatus = store.CommentStatusAccepted
		action = "suggestion.accepted"
		if strings.TrimSpace(appliedText) == "" {
			appliedText = c.SuggestionText
		}
	case "reject":
		nextStatus = store.CommentStatusRejected
		action = "suggestion.rejected"
		appliedText = ""
	case "reword":
		if t.IsPublished() {
			return store.TemplateComment{}, fmt.Errorf("%s", store.PublishedEditError)
		}
		appliedText = strings.TrimSpace(appliedText)
		if appliedText == "" {
			return store.TemplateComment{}, fmt.Errorf("enter the reworded text before applying")
		}
		if len([]rune(appliedText)) > MaxSuggestionLen {
			return store.TemplateComment{}, fmt.Errorf("reworded text is too long")
		}
		nextStatus = store.CommentStatusReworded
		action = "suggestion.reworded"
	default:
		return store.TemplateComment{}, fmt.Errorf("decision must be accept, reject, or reword")
	}

	now := time.Now().UTC()
	actorName := s.userName(ctx, actor.UserID)
	c.Status = nextStatus
	c.AppliedText = strings.TrimSpace(appliedText)
	c.DecisionNote = strings.TrimSpace(note)
	c.DecidedBy = actor.UserID
	c.DecidedByName = actorName
	c.DecidedAt = &now
	c.UpdatedAt = now
	if err := rs.PutTemplateComment(ctx, c); err != nil {
		return store.TemplateComment{}, err
	}
	s.appendAudit(ctx, t.BusinessID, t.ID, action, actor.UserID, actorName, c.VersionNumber, c.VersionLabel, c.ID, map[string]any{
		"suggestionText": c.SuggestionText,
		"appliedText":    c.AppliedText,
		"note":           c.DecisionNote,
	})
	c.Outdated = IsAnchorOutdated(t, c.Anchor)
	return c, nil
}

// ListTemplateAudit returns the immutable audit log for a template.
func (s *Service) ListTemplateAudit(ctx context.Context, businessID, templateID string) ([]store.TemplateAuditEvent, error) {
	rs, err := s.reviewStore()
	if err != nil {
		return nil, err
	}
	list, err := rs.ListTemplateAudit(ctx, businessID, templateID)
	if err != nil && !errors.Is(err, store.ErrNotFound) {
		return nil, err
	}
	if list == nil {
		list = []store.TemplateAuditEvent{}
	}
	return list, nil
}
