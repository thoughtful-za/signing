package templates

import (
	"context"
	"strings"
	"testing"

	"github.com/thoughtful-za/signing/internal/business"
	"github.com/thoughtful-za/signing/internal/store"
)

func TestSaveAddsSignerTitleAndKeepsCompanyTextName(t *testing.T) {
	ctx := context.Background()
	st := store.NewMemory()
	biz := store.Business{ID: "b1", Name: "Biz"}
	if err := st.PutBusiness(ctx, biz); err != nil {
		t.Fatal(err)
	}
	actor := store.Member{BusinessID: "b1", UserID: "u1", Role: store.RoleAdmin, Status: store.MemberActive, Title: "Director", Name: "Ada"}
	if err := st.PutMember(ctx, actor); err != nil {
		t.Fatal(err)
	}
	svc := &Service{Store: st, Business: &business.Service{Store: st}}
	saved, err := svc.Save(ctx, actor, biz, store.Template{
		Name: "Contract", Kind: "html",
		BodyHTML:      "<p>{{co_sig}} {{company_name}}</p>",
		SigningTitles: []string{"Director"},
		Fields: []store.Field{
			{ID: "co_sig", Type: store.FieldSignature, Label: "Business signature", Party: "company"},
			{ID: "company_name", Type: "short", Label: "Company name", Party: "company"},
			{ID: "biz_name", Type: "fullname", Label: "Business Full Name", Party: "company"},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	var title, name, companyText *store.Field
	for i := range saved.Fields {
		f := &saved.Fields[i]
		if f.Type == store.FieldSignerTitle {
			title = f
		}
		if f.Type == store.FieldSignerName {
			name = f
		}
		if f.ID == "company_name" {
			companyText = f
		}
	}
	if title == nil || title.Party != "company" || strings.Contains(title.ID, saved.ID) {
		t.Fatalf("expected an automatic signer title block, got %+v", saved.Fields)
	}
	if name != nil {
		t.Fatalf("existing Business Full Name should stay the signer name, got extra %+v", name)
	}
	if companyText == nil || companyText.Type != "short" {
		t.Fatalf("company text name should stay a text block: %+v", companyText)
	}
	if !strings.Contains(saved.BodyHTML, "{{"+title.ID+"}}") {
		t.Fatalf("signer title token missing: %s", saved.BodyHTML)
	}
}
