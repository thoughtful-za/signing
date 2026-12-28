package templates

import (
	"context"
	"strings"
	"testing"

	"github.com/thoughtful-za/signing/internal/business"
	"github.com/thoughtful-za/signing/internal/store"
)

func TestSaveRejectsMarkAndTextTypeConversion(t *testing.T) {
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
		Name: "Contract", Kind: "html", BodyHTML: "<p>{{sig}} {{name}}</p>",
		Fields: []store.Field{
			{ID: "sig", Type: store.FieldSignature, Label: "Signature", Party: "client"},
			{ID: "name", Type: "fullname", Label: "Full name", Party: "client"},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	saved.PublishState = "draft"
	if err := st.PutTemplate(ctx, saved); err != nil {
		t.Fatal(err)
	}

	changed := saved
	changed.Fields = []store.Field{
		{ID: "sig", Type: "short", Label: "Signature", Party: "client"},
		{ID: "name", Type: "fullname", Label: "Full name", Party: "client"},
	}
	if _, err := svc.Save(ctx, actor, biz, changed); err == nil || !strings.Contains(err.Error(), "cannot be changed") {
		t.Fatalf("expected conversion of a signature block to be refused, got %v", err)
	}

	changed.Fields = []store.Field{
		{ID: "sig", Type: store.FieldSignature, Label: "Signature", Party: "client"},
		{ID: "name", Type: store.FieldInitials, Label: "Full name", Party: "client"},
	}
	if _, err := svc.Save(ctx, actor, biz, changed); err == nil || !strings.Contains(err.Error(), "cannot be changed") {
		t.Fatalf("expected conversion of a text block to be refused, got %v", err)
	}

	changed.Fields = []store.Field{
		{ID: "sig", Type: store.FieldInitials, Label: "Initials", Party: "client"},
		{ID: "name", Type: "fullname", Label: "Full name", Party: "client"},
	}
	if _, err := svc.Save(ctx, actor, biz, changed); err == nil || !strings.Contains(err.Error(), "cannot be changed") {
		t.Fatalf("expected a signature block to stay a signature block, got %v", err)
	}

	changed.Fields = []store.Field{
		{ID: "sig", Type: store.FieldSignature, Label: "Signature", Party: "client"},
		{ID: "name", Type: "short", Label: "Full name", Party: "client"},
	}
	if _, err := svc.Save(ctx, actor, biz, changed); err != nil {
		t.Fatalf("compatible text types should still switch: %v", err)
	}
}
