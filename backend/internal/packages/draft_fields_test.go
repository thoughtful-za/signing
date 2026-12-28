package packages

import (
	"context"
	"testing"

	"github.com/thoughtful-za/signing/internal/store"
)

func TestUpdateDraftFieldsLocksUnsafeClientBlockAndKeepsAutoSign(t *testing.T) {
	st, svc, _, _, actor, biz := setupPkgEnv(t)
	ctx := context.Background()
	tmpl := store.Template{
		ID: "t1", BusinessID: "b1", Name: "Lease", Kind: "html",
		BodyHTML: "<p>{{note}} {{sig}}</p>", AutoSign: true, SigningTitles: []string{"HR Manager"},
		Fields: []store.Field{
			{ID: "note", Type: "short", Label: "Note", Party: "client", SafeForAutoSign: false, MaxLength: 80},
			{ID: "sig", Type: "signature", Label: "Signature", Party: "client"},
		},
	}
	_ = st.PutTemplate(ctx, tmpl)
	pkg, auto, err := svc.Draft(ctx, actor, biz, DraftInput{Name: "Lease Ann", TemplateIDs: []string{"t1"}, ClientName: "Ann Client"})
	if err != nil {
		t.Fatal(err)
	}
	if auto.Enabled {
		t.Fatal("open unsafe client block should turn auto-sign off")
	}
	locked := true
	pkg, auto, err = svc.UpdateDraftFields(ctx, actor, pkg.ID, map[string]DraftFieldInput{
		"note": {Value: "Head office", Locked: &locked},
	})
	if err != nil {
		t.Fatal(err)
	}
	if !auto.Enabled || !pkg.Fields["note"].Locked {
		t.Fatalf("locked staff value should keep auto-sign: %+v %+v", auto, pkg.Fields["note"])
	}
	pkg.Status = store.PkgSent
	_ = st.PutPackage(ctx, pkg)
	if _, _, err := svc.UpdateDraftFields(ctx, actor, pkg.ID, map[string]DraftFieldInput{"note": {Value: "x"}}); err == nil {
		t.Fatal("sent package should refuse draft field edits")
	}
}

func TestTeamValuesSkipEveryClientParty(t *testing.T) {
	p := store.Package{Fields: map[string]store.FieldValue{
		"a": {Value: "one", FilledBy: "client"},
		"b": {Value: "two", FilledBy: "client:2"},
		"c": {Value: "team", FilledBy: "team"},
	}}
	docs := []store.DocumentSnapshot{{Fields: []store.Field{
		{ID: "a", Type: "short"}, {ID: "b", Type: "short"}, {ID: "c", Type: "short"},
	}}}
	got, _ := teamValues(p, docs)
	if _, ok := got["a"]; ok {
		t.Fatal("client value copied")
	}
	if _, ok := got["b"]; ok {
		t.Fatal("client:2 value copied")
	}
	if got["c"].Value != "team" {
		t.Fatalf("team value missing: %+v", got)
	}
}
