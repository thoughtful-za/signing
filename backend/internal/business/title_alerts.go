package business

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/thoughtful-za/signing/internal/store"
)

// Reasons stored on a signing Title alert.
const (
	ReasonSpecimenOff = "specimen_off"
	ReasonNoHolder    = "no_holder"
)

const (
	emailSite = "https://signing.co.za"
	help2FA   = emailSite + "/help/enable-2fa"
)

func alertBaseKey(a store.TitleAlert) string {
	return a.Kind + "\x00" + a.TemplateID + "\x00" + a.Title
}

const alertRepeatWindow = 24 * time.Hour

func (s *Service) RefreshTitleAlerts(ctx context.Context, businessID string) error {
	members, err := s.Store.ListMembers(ctx, businessID)
	if err != nil {
		return err
	}
	tmpls, err := s.Store.ListTemplates(ctx, businessID)
	if err != nil {
		return err
	}
	held := map[string]bool{}
	specimenHeld := map[string]bool{}
	holders := map[string][]store.TitleAlertHolder{}
	for _, m := range members {
		if m.Status != store.MemberActive {
			continue
		}
		held[m.Title] = true
		holders[m.Title] = append(holders[m.Title], store.TitleAlertHolder{UserID: m.UserID, Name: m.Name, SpecimenEnabled: m.SpecimenEnabled})
		if m.SpecimenEnabled {
			specimenHeld[m.Title] = true
		}
	}
	b, err := s.Store.GetBusiness(ctx, businessID)
	if err != nil {
		return err
	}

	var next []store.TitleAlert
	now := time.Now().UTC()
	for _, t := range tmpls {
		if t.Archived {
			continue
		}
		for _, title := range t.SigningTitles {
			if specimenHeld[title] {
				continue
			}
			a := store.TitleAlert{BusinessID: businessID, Title: title, Kind: "signing", TemplateID: t.ID, TemplateName: t.Name, CreatedAt: now}
			if held[title] {
				a.Reason = ReasonSpecimenOff
				a.Holders = holders[title]
			} else {
				a.Reason = ReasonNoHolder
			}
			next = append(next, a)
		}
		for _, title := range t.ViewableByTitles {
			if !held[title] {
				next = append(next, store.TitleAlert{BusinessID: businessID, Title: title, Kind: "viewer", TemplateID: t.ID, TemplateName: t.Name, Reason: ReasonNoHolder, CreatedAt: now})
			}
		}
	}

	fresh, err := s.claimTitleNotices(ctx, businessID, next, now)
	if err != nil {
		return err
	}

	_ = s.Store.ClearTitleAlerts(ctx, businessID)
	for _, a := range next {
		_ = s.Store.PutTitleAlert(ctx, a)
	}
	if len(fresh) > 0 {
		s.notifyAdmins(ctx, members, b, fresh)
	}
	return nil
}

// claimTitleNotices records which problems are open and returns the signing
// problems that Admins should be emailed about now. The notice record is
// written with a compare-and-swap, so when two refreshes run at the same time
// only one of them can claim a new problem and send its email.
func (s *Service) claimTitleNotices(ctx context.Context, businessID string, next []store.TitleAlert, now time.Time) ([]store.TitleAlert, error) {
	for attempt := 0; attempt < 8; attempt++ {
		state, exists, err := s.Store.GetTitleAlertState(ctx, businessID)
		if err != nil {
			return nil, err
		}
		if !exists {
			// First refresh since notices were introduced. Problems already
			// stored as alerts were reported by the old code, so record them
			// as notified without emailing again.
			previous, err := s.Store.ListTitleAlerts(ctx, businessID)
			if err != nil {
				return nil, err
			}
			for _, a := range previous {
				state.Notices[alertBaseKey(a)] = store.TitleAlertNotice{Open: true, NotifiedAt: now}
			}
		}
		notices := map[string]store.TitleAlertNotice{}
		for k, v := range state.Notices {
			notices[k] = v
		}
		open := map[string]bool{}
		var fresh []store.TitleAlert
		for _, a := range next {
			key := alertBaseKey(a)
			if open[key] {
				continue
			}
			open[key] = true
			n, known := notices[key]
			if known && n.Open {
				continue
			}
			send := a.Kind == "signing" && (!known || now.Sub(n.NotifiedAt) >= alertRepeatWindow)
			if send {
				fresh = append(fresh, a)
				notices[key] = store.TitleAlertNotice{Open: true, NotifiedAt: now, Emailed: true}
				continue
			}
			n.Open = true
			if !known {
				n.NotifiedAt = now
			}
			notices[key] = n
		}
		for k, n := range notices {
			if n.Open && !open[k] {
				n.Open = false
				notices[k] = n
			}
		}
		updated := store.TitleAlertState{BusinessID: businessID, Rev: state.Rev + 1, Notices: notices}
		ok, err := s.Store.CompareAndSwapTitleAlertState(ctx, updated, state.Rev, exists)
		if err != nil {
			return nil, err
		}
		if ok {
			return fresh, nil
		}
		time.Sleep(time.Duration(attempt+1) * 15 * time.Millisecond)
	}
	return nil, fmt.Errorf("could not update title alert notices")
}

func quote(s string) string { return "\"" + s + "\"" }

func joinNames(hs []store.TitleAlertHolder) string {
	names := make([]string, 0, len(hs))
	for _, h := range hs {
		n := strings.TrimSpace(h.Name)
		if n == "" {
			n = "A team member"
		}
		names = append(names, n)
	}
	switch len(names) {
	case 0:
		return "A team member"
	case 1:
		return names[0]
	case 2:
		return names[0] + " and " + names[1]
	}
	return strings.Join(names[:len(names)-1], ", ") + " and " + names[len(names)-1]
}

func templateLabel(a store.TitleAlert) string {
	if strings.TrimSpace(a.TemplateName) == "" {
		return "a template"
	}
	return quote(a.TemplateName)
}

// alertEmail builds the subject and plain-text body for one Admin. The HTML
// version is produced from this text by the shared branded email layout, which
// escapes names and titles.
func alertEmail(b store.Business, recipient store.Member, fresh []store.TitleAlert) (string, string) {
	teamLink := emailSite + "/app/b/" + b.ID + "?tab=team"
	tmplLink := emailSite + "/app/b/" + b.ID + "?tab=templates"
	specLink := emailSite + "/app/b/" + b.ID + "?tab=specimen"
	clients := "Clients can still sign. Only the business signature waits until this is fixed."

	var subject string
	var paras []string

	if len(fresh) == 1 {
		a := fresh[0]
		if a.Reason == ReasonSpecimenOff {
			mine := len(a.Holders) == 1 && a.Holders[0].UserID == recipient.UserID
			switch {
			case mine:
				subject = "Turn on your Specimen so you can sign for " + b.Name
				paras = append(paras, fmt.Sprintf("Your job title %s is the signing title on the template %s for %s, but your Specimen is off. The business signature cannot be added until your Specimen is on.", quote(a.Title), templateLabel(a), b.Name))
				paras = append(paras, clients)
				paras = append(paras, "To fix this:\n1. Open the Team tab of "+b.Name+":\n"+teamLink+"\n2. Click Enable Specimen on your row.\n3. If your 2FA is off, turn it on first: "+help2FA+"\n4. Then save your signature and initials in the Specimen tab:\n"+specLink)
			case len(a.Holders) == 1:
				name := joinNames(a.Holders)
				subject = "Turn on " + name + "'s Specimen so they can sign for " + b.Name
				paras = append(paras, fmt.Sprintf("%s holds the job title %s, which is the signing title on the template %s for %s, but their Specimen is off. The business signature cannot be added until their Specimen is on.", name, quote(a.Title), templateLabel(a), b.Name))
				paras = append(paras, clients)
				paras = append(paras, "To fix this:\n1. Open the Team tab of "+b.Name+":\n"+teamLink+"\n2. Click Enable Specimen on "+name+"'s row.\n3. If their 2FA is off, they need to turn it on first: "+help2FA+"\n4. Then "+name+" saves their signature and initials in the Specimen tab:\n"+specLink)
			default:
				names := joinNames(a.Holders)
				subject = "Turn on a Specimen so someone can sign for " + b.Name
				paras = append(paras, fmt.Sprintf("%s hold the job title %s, which is the signing title on the template %s for %s, but none of them has their Specimen on. The business signature cannot be added until one of them turns their Specimen on.", names, quote(a.Title), templateLabel(a), b.Name))
				paras = append(paras, clients)
				paras = append(paras, "To fix this:\n1. Open the Team tab of "+b.Name+":\n"+teamLink+"\n2. Click Enable Specimen on the row of one of them.\n3. If their 2FA is off, they need to turn it on first: "+help2FA+"\n4. Then that person saves their signature and initials in the Specimen tab:\n"+specLink)
			}
		} else {
			subject = "No active team member holds the signing title " + quote(a.Title) + " for " + b.Name
			paras = append(paras, fmt.Sprintf("The template %s for %s needs someone with the signing title %s, but no active team member holds that title. The business signature cannot be added until someone does.", templateLabel(a), b.Name, quote(a.Title)))
			paras = append(paras, clients)
			paras = append(paras, "You can fix this in either of two ways:\n1. Open the Team tab of "+b.Name+" and click Edit job title on the row of the person who should sign, then give them the title "+quote(a.Title)+":\n"+teamLink+"\n2. Or open the Templates tab and change \"Signing job title(s)\" on "+templateLabel(a)+" to a title someone on your team already holds:\n"+tmplLink)
		}
		return subject, strings.Join(paras, "\n\n")
	}

	subject = "Business signatures for " + b.Name + " need attention"
	paras = append(paras, fmt.Sprintf("%d signing titles on templates for %s cannot get a business signature yet. Here is what is missing for each one.", len(fresh), b.Name))
	for i, a := range fresh {
		n := fmt.Sprintf("%d. ", i+1)
		if a.Reason == ReasonSpecimenOff {
			names := joinNames(a.Holders)
			if len(a.Holders) == 1 && a.Holders[0].UserID == recipient.UserID {
				paras = append(paras, n+"Your Specimen is off: your job title "+quote(a.Title)+" is the signing title on the template "+templateLabel(a)+", but your Specimen is off. Open the Team tab and click Enable Specimen on your row. If your 2FA is off, turn it on first: "+help2FA+". Then save your signature and initials in the Specimen tab.")
				continue
			}
			verb, poss := "has", "their Specimen is"
			if len(a.Holders) > 1 {
				verb, poss = "have", "none of their Specimens are"
			}
			paras = append(paras, n+"Specimen off: "+names+" "+verb+" the job title "+quote(a.Title)+", the signing title on the template "+templateLabel(a)+", but "+poss+" not on. Open the Team tab and click Enable Specimen on their row. If their 2FA is off, they need to turn it on first: "+help2FA+". Then they save their signature and initials in the Specimen tab.")
		} else {
			paras = append(paras, n+"No one holds the title: the template "+templateLabel(a)+" needs the signing title "+quote(a.Title)+", but no active team member holds it. Either click Edit job title on the Team tab and give the right person that title, or change \"Signing job title(s)\" on the template.")
		}
	}
	paras = append(paras, clients)
	paras = append(paras, "Team tab of "+b.Name+":\n"+teamLink+"\n\nTemplates tab:\n"+tmplLink+"\n\nSpecimen tab:\n"+specLink)
	return subject, strings.Join(paras, "\n\n")
}

func (s *Service) notifyAdmins(ctx context.Context, members []store.Member, b store.Business, fresh []store.TitleAlert) {
	for _, m := range members {
		if m.Role != store.RoleAdmin || m.Status != store.MemberActive {
			continue
		}
		u, err := s.Store.GetUser(ctx, m.UserID)
		if err != nil || u.Email == "" {
			continue
		}
		subject, body := alertEmail(b, m, fresh)
		_ = s.Notify.SendEmail(ctx, u.Email, subject, body)
	}
}
