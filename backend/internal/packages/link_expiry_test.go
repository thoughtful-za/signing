package packages

import (
	"testing"
	"time"

	"github.com/thoughtful-za/signing/internal/business"
	"github.com/thoughtful-za/signing/internal/store"
	"github.com/thoughtful-za/signing/internal/templates"
)

func TestEffectiveExpiryLevelsAndCap(t *testing.T) {
	cases := []struct {
		name             string
		biz, tmpl, pkg   int
		want             int
	}{
		{"default 30", 0, 0, 0, 30},
		{"business 7", 7, 0, 0, 7},
		{"template overrides business", 7, 14, 0, 14},
		{"template shorter", 30, 10, 0, 10},
		{"package overrides template", 7, 14, 3, 3},
		{"package overrides business", 7, 0, 21, 21},
		{"cap business", 120, 0, 0, 90},
	}
	for _, c := range cases {
		got, err := templates.EffectiveExpiry(c.biz, c.tmpl, c.pkg)
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		if got != c.want {
			t.Fatalf("%s: got %d want %d", c.name, got, c.want)
		}
	}
	if _, err := templates.EffectiveExpiry(30, 0, 91); err == nil {
		t.Fatal("package over 90 should be rejected")
	}
	if got := templates.TemplateExpiryDays([]int{0, 0}); got != 0 {
		t.Fatalf("unset templates %d", got)
	}
	if got := templates.TemplateExpiryDays([]int{0, 20, 9}); got != 9 {
		t.Fatalf("shortest template %d", got)
	}
}

func TestBusinessChangeFrom30To7AppliesToNewLink(t *testing.T) {
	ctx := t.Context()
	st, svc, _, _, actor, biz := setupPkgEnv(t)
	tmpl := store.Template{
		ID: "t-follow", BusinessID: biz.ID, Name: "Follows business", Kind: "html",
		BodyHTML: "<p>Body</p>", ViewableByTitles: []string{"HR Manager"}, SigningTitles: []string{"HR Manager"},
		ExpiryDays: 0,
	}
	if err := st.PutTemplate(ctx, tmpl); err != nil {
		t.Fatal(err)
	}
	before, _, err := svc.Draft(ctx, actor, biz, DraftInput{Name: "Before", TemplateIDs: []string{tmpl.ID}, ClientName: "Test Client"})
	if err != nil {
		t.Fatal(err)
	}
	sentBefore, err := svc.Send(ctx, actor, biz, before.ID)
	if err != nil {
		t.Fatal(err)
	}
	if sentBefore.ExpiryDays != 30 {
		t.Fatalf("before change got %d", sentBefore.ExpiryDays)
	}
	kept := sentBefore.ExpiresAt

	biz.DefaultExpiryDays = 7
	if err := st.PutBusiness(ctx, biz); err != nil {
		t.Fatal(err)
	}
	after, _, err := svc.Draft(ctx, actor, biz, DraftInput{Name: "After", TemplateIDs: []string{tmpl.ID}, ClientName: "Test Client"})
	if err != nil {
		t.Fatal(err)
	}
	sentAfter, err := svc.Send(ctx, actor, biz, after.ID)
	if err != nil {
		t.Fatal(err)
	}
	if sentAfter.ExpiryDays != 7 {
		t.Fatalf("after change got %d want 7", sentAfter.ExpiryDays)
	}
	if d := sentAfter.ExpiresAt.Sub(time.Now().UTC()); d < 6*24*time.Hour || d > 8*24*time.Hour {
		t.Fatalf("expiresAt not about 7 days away: %s", d)
	}

	again, err := st.GetPackage(ctx, biz.ID, sentBefore.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !again.ExpiresAt.Equal(kept) || again.ExpiryDays != 30 {
		t.Fatalf("sent link changed: %v %d", again.ExpiresAt, again.ExpiryDays)
	}
}

func TestTemplateStoredThirtyStillWinsUntilCleared(t *testing.T) {
	ctx := t.Context()
	st, svc, _, _, actor, biz := setupPkgEnv(t)
	tmpl := store.Template{
		ID: "t-thirty", BusinessID: biz.ID, Name: "Stored 30", Kind: "html",
		BodyHTML: "<p>Body</p>", ViewableByTitles: []string{"HR Manager"}, SigningTitles: []string{"HR Manager"},
		ExpiryDays: 30,
	}
	_ = st.PutTemplate(ctx, tmpl)
	biz.DefaultExpiryDays = 7
	_ = st.PutBusiness(ctx, biz)
	pkg, _, err := svc.Draft(ctx, actor, biz, DraftInput{Name: "Old template", TemplateIDs: []string{tmpl.ID}, ClientName: "Test Client"})
	if err != nil {
		t.Fatal(err)
	}
	sent, err := svc.Send(ctx, actor, biz, pkg.ID)
	if err != nil {
		t.Fatal(err)
	}
	if sent.ExpiryDays != 30 {
		t.Fatalf("stored template 30 should still apply, got %d", sent.ExpiryDays)
	}
}

func TestNewTemplateDoesNotCopyBusinessThirty(t *testing.T) {
	ctx := t.Context()
	st, _, _, _, actor, biz := setupPkgEnv(t)
	bizSvc := &business.Service{Store: st}
	svcT := &templates.Service{Store: st, Business: bizSvc}
	saved, err := svcT.Save(ctx, actor, biz, store.Template{
		Name: "New", Kind: "html", BodyHTML: "<p>Body</p>",
		ViewableByTitles: []string{"HR Manager"}, SigningTitles: []string{"HR Manager"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if saved.ExpiryDays != 0 {
		t.Fatalf("new template copied %d", saved.ExpiryDays)
	}
}
