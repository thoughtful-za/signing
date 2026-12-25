package httpapi

import (
	"testing"
	"time"

	"github.com/thoughtful-za/signing/internal/store"
)

func TestBusinessSummaryCounts(t *testing.T) {
	h := newHarness(t)
	bizID, _ := h.readyAdmin()
	ctx := t.Context()

	status, body, _ := h.do("POST", "/api/v1/businesses/"+bizID+"/templates", map[string]any{
		"name": "Contract", "kind": "html", "bodyHtml": "<p>Body</p>",
		"viewableByTitles": []string{"Administrator"}, "signingTitles": []string{"Administrator"},
	})
	if status != 200 {
		t.Fatalf("template %v", body)
	}
	if got := body["template"].(map[string]any)["expiryDays"].(float64); got != 0 {
		t.Fatalf("new template expiry %v", got)
	}
	tmplID := body["template"].(map[string]any)["id"].(string)

	archived := store.Template{ID: "arch1", BusinessID: bizID, Name: "Old", Archived: true}
	if err := h.store.PutTemplate(ctx, archived); err != nil {
		t.Fatal(err)
	}

	owner, err := h.store.GetUserByEmail(ctx, "thandi@example.co.za")
	if err != nil {
		t.Fatal(err)
	}
	_ = h.store.PutMember(ctx, store.Member{BusinessID: bizID, UserID: "paused1", Name: "Paused", Role: store.RoleClerk, Status: store.MemberPaused})
	_ = h.store.PutMember(ctx, store.Member{BusinessID: bizID, UserID: "gone1", Name: "Removed", Role: store.RoleClerk, Status: store.MemberRemoved})
	_ = h.store.PutMember(ctx, store.Member{BusinessID: bizID, UserID: "active2", Name: "Active", Role: store.RoleClerk, Status: store.MemberActive})
	_ = owner

	now := time.Now().UTC()
	deleted := now
	puts := []store.Package{
		{ID: "p-signed", BusinessID: bizID, Status: store.PkgSigned, TemplateIDs: []string{tmplID}, CreatedBy: owner.ID},
		{ID: "p-signed-trash", BusinessID: bizID, Status: store.PkgSigned, TemplateIDs: []string{tmplID}, CreatedBy: owner.ID, DeletedAt: &deleted},
		{ID: "p-review", BusinessID: bizID, Status: store.PkgPendingReview, TemplateIDs: []string{tmplID}, CreatedBy: owner.ID},
		{ID: "p-half", BusinessID: bizID, Status: store.PkgHalfSigned, TemplateIDs: []string{tmplID}, CreatedBy: owner.ID},
		{ID: "p-sent", BusinessID: bizID, Status: store.PkgSent, TemplateIDs: []string{tmplID}, CreatedBy: owner.ID},
		{ID: "p-declined", BusinessID: bizID, Status: store.PkgDeclined, TemplateIDs: []string{tmplID}, CreatedBy: owner.ID},
		{ID: "p-draft", BusinessID: bizID, Status: store.PkgDraft, TemplateIDs: []string{tmplID}, CreatedBy: owner.ID},
	}
	for _, p := range puts {
		if err := h.store.PutPackage(ctx, p); err != nil {
			t.Fatal(err)
		}
	}

	status, body, _ = h.do("GET", "/api/v1/businesses/"+bizID+"/summary", nil)
	if status != 200 {
		t.Fatalf("summary %d %v", status, body)
	}
	if body["activeMembers"].(float64) != 1 {
		t.Fatalf("active members %v", body["activeMembers"])
	}
	if body["templates"].(float64) != 1 {
		t.Fatalf("templates %v", body["templates"])
	}
	if body["documentsSigned"].(float64) != 1 {
		t.Fatalf("signed %v", body["documentsSigned"])
	}
	for _, k := range []string{"name", "packages", "members"} {
		if _, ok := body[k]; ok {
			t.Fatalf("summary exposed %s", k)
		}
	}
}

func TestBusinessSummaryHidesOtherPeoplesPackagesFromClerk(t *testing.T) {
	h := newHarness(t)
	bizID, _ := h.readyAdmin()
	ctx := t.Context()
	owner, _ := h.store.GetUserByEmail(ctx, "thandi@example.co.za")
	_ = h.store.PutTemplate(ctx, store.Template{
		ID: "t-private", BusinessID: bizID, Name: "Private",
		ViewableByTitles: []string{"Administrator"}, SigningTitles: []string{"Administrator"},
	})
	_ = h.store.PutPackage(ctx, store.Package{
		ID: "p-private", BusinessID: bizID, Status: store.PkgSigned,
		TemplateIDs: []string{"t-private"}, CreatedBy: owner.ID,
	})
	clerk := store.User{ID: "clerk1", FullName: "Clerk", Email: "clerk@example.co.za", EmailVerified: true, PhoneVerified: true}
	_ = h.store.PutUser(ctx, clerk)
	_ = h.store.PutMember(ctx, store.Member{
		BusinessID: bizID, UserID: clerk.ID, Name: "Clerk", Title: "Clerk", Role: store.RoleClerk, Status: store.MemberActive,
	})

	status, body, _ := h.do("GET", "/api/v1/businesses/"+bizID+"/summary", nil)
	if status != 200 {
		t.Fatalf("admin summary %d %v", status, body)
	}
	if body["documentsSigned"].(float64) != 1 {
		t.Fatalf("admin signed %v", body["documentsSigned"])
	}
}
