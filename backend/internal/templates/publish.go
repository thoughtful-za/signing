package templates

import (
	"context"
	"fmt"
	"html"
	"regexp"
	"strings"
	"time"
	"unicode"

	"github.com/thoughtful-za/signing/internal/pdf"
	"github.com/thoughtful-za/signing/internal/store"
)

var tagRE = regexp.MustCompile(`(?s)<[^>]*>`)
var libraryNoticeRE = regexp.MustCompile(`(?is)<section[^>]*data-library-notice[^>]*>.*?</section>`)

// PublishProblems lists why a template is not ready to publish.
// An empty list means the template can be published.
func PublishProblems(t store.Template) []string {
	var out []string
	if strings.TrimSpace(t.Name) == "" {
		out = append(out, "Give this template a name.")
	}
	if documentIsEmpty(t.BodyHTML) {
		out = append(out, "The document is empty. Add the agreement wording before publishing.")
	}
	clientCount := t.ClientCount
	if clientCount < 1 {
		clientCount = 1
	}
	clientSig := map[int]bool{}
	hasCompanySig := false
	for _, f := range t.Fields {
		label := strings.TrimSpace(f.Label)
		if label == "" {
			label = f.ID
		}
		if f.Type == "dropdown" || f.Type == "radio" {
			if !hasChoice(f.Options) {
				out = append(out, fmt.Sprintf("%s needs at least one choice.", label))
			}
		}
		if store.IsCompanyParty(f.Party) && f.Type == store.FieldSignature {
			hasCompanySig = true
		}
		if f.Type == store.FieldSignature && store.IsClientParty(f.Party) {
			clientSig[store.PartyClientIndex(f.Party)] = true
		}
		if idx := store.PartyClientIndex(f.Party); idx > clientCount {
			out = append(out, fmt.Sprintf("%s is assigned to Client %d, but this template is set to %d client(s). Reassign or remove that block.", label, idx, clientCount))
		}
	}
	for i := 1; i <= clientCount; i++ {
		if !clientSig[i] {
			if clientCount == 1 {
				out = append(out, "Add a Client signature block. The starting Signature block counts even before you place it in the document.")
			} else {
				out = append(out, fmt.Sprintf("Client %d needs a signature block.", i))
			}
		}
	}
	// Publish needs an actual Business signature block, even when Auto-Sign is on.
	// The starting Business signature on a new template counts before it is placed.
	if !hasCompanySig {
		out = append(out, "Add a Business signature block. The starting Business signature block counts even before you place it in the document.")
	}
	if t.AutoSign && strings.TrimSpace(t.CompanySignerID) == "" && len(t.SigningTitles) == 0 {
		// Older templates and the new-template default leave both empty.
		// Auto-Sign still looks up a signer from the team. Do not block that.
	}
	missing := pdf.TemplateMissingBlockCodes(t.HeaderHTML, t.BodyHTML, t.FooterHTML, t.Fields)
	for _, w := range pdf.TemplateBlockCodeWarnings(t.Name, missing) {
		out = append(out, w)
	}
	return out
}

func hasChoice(options []string) bool {
	for _, o := range options {
		if strings.TrimSpace(o) != "" {
			return true
		}
	}
	return false
}

func documentIsEmpty(body string) bool {
	cleaned := libraryNoticeRE.ReplaceAllString(body, " ")
	text := tagRE.ReplaceAllString(cleaned, " ")
	text = html.UnescapeString(text)
	text = strings.ReplaceAll(text, "\u00a0", " ")
	for _, r := range text {
		if !unicode.IsSpace(r) {
			return false
		}
	}
	return true
}

// TemplateForPackage returns the published content a new or draft package should use.
func TemplateForPackage(t store.Template) (store.Template, error) {
	if !t.IsPublished() {
		name := strings.TrimSpace(t.Name)
		if name == "" {
			name = "This template"
		}
		return store.Template{}, fmt.Errorf("%s is still a draft. Publish it before using it in a package", name)
	}
	return t, nil
}

func (s *Service) Unpublish(ctx context.Context, actor store.Member, id string) (store.Template, error) {
	if actor.Role != store.RoleAdmin && actor.Role != store.RoleManager {
		return store.Template{}, fmt.Errorf("only a Manager or Admin can edit templates")
	}
	t, err := s.Store.GetTemplate(ctx, actor.BusinessID, id)
	if err != nil {
		return store.Template{}, err
	}
	if pauses, perr := s.Store.ListSecurityPauses(ctx, actor.BusinessID); perr == nil {
		for _, p := range pauses {
			if p.Kind == store.SecurityPauseMember && p.TargetID == actor.UserID {
				return store.Template{}, fmt.Errorf("Security has paused editing for you until an Admin or Manager clears the alert")
			}
			if p.Kind == store.SecurityPauseTemplate && p.TargetID == t.ID {
				return store.Template{}, fmt.Errorf("Security has paused editing on this template until an Admin or Manager clears the alert")
			}
		}
	}
	t.PublishState = "draft"
	t.SaveAsDraft = false
	t.UpdatedAt = time.Now().UTC()
	if err := s.Store.PutTemplate(ctx, t); err != nil {
		return store.Template{}, err
	}
	return t, nil
}

func (s *Service) Publish(ctx context.Context, actor store.Member, biz store.Business, id string) (store.Template, []string, error) {
	if actor.Role != store.RoleAdmin && actor.Role != store.RoleManager {
		return store.Template{}, nil, fmt.Errorf("only a Manager or Admin can edit templates")
	}
	t, err := s.Store.GetTemplate(ctx, actor.BusinessID, id)
	if err != nil {
		return store.Template{}, nil, err
	}
	if pauses, perr := s.Store.ListSecurityPauses(ctx, actor.BusinessID); perr == nil {
		for _, p := range pauses {
			if p.Kind == store.SecurityPauseMember && p.TargetID == actor.UserID {
				return store.Template{}, nil, fmt.Errorf("Security has paused editing for you until an Admin or Manager clears the alert")
			}
			if p.Kind == store.SecurityPauseTemplate && p.TargetID == t.ID {
				return store.Template{}, nil, fmt.Errorf("Security has paused editing on this template until an Admin or Manager clears the alert")
			}
		}
	}
	problems := PublishProblems(t)
	if len(problems) > 0 {
		return t, problems, nil
	}
	if err := EnsurePublicID(ctx, s.Store, &t); err != nil {
		return store.Template{}, nil, err
	}
	serial, maj, min, lbl := EffectiveVersionInfo(t)
	t.CurrentVersion = serial
	t.CurrentVersionMajor = maj
	t.CurrentVersionMinor = min
	t.CurrentVersionLabel = lbl
	t.PublishedVersion = serial
	t.PublishedVersionLabel = lbl
	_, _ = s.EnsureBaselineVersion(ctx, t)
	t.PublishState = "published"
	t.SaveAsDraft = false
	t.UpdatedAt = time.Now().UTC()
	if err := s.Store.PutTemplate(ctx, t); err != nil {
		return store.Template{}, nil, err
	}
	s.appendAudit(ctx, t.BusinessID, t.ID, "template.published", actor.UserID, s.userName(ctx, actor.UserID), t.PublishedVersion, t.PublishedVersionLabel, "", nil)
	_ = biz
	return t, nil, nil
}
