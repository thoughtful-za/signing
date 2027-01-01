package templates

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func importForm(t *testing.T, name string) (string, *formImport) {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("testdata", "forms", name))
	if err != nil {
		t.Fatal(err)
	}
	res, err := ConvertUpload(name, data)
	if err != nil {
		t.Fatalf("%s: %v", name, err)
	}
	body, fi := splitFormMarker(res.HTML)
	return body, fi
}

func TestFillablePDFGeneratedAllFieldTypes(t *testing.T) {
	body, fi := importForm(t, "generated_all_types.pdf")
	if fi == nil {
		t.Fatal("generated fillable PDF was not recognised as a form")
	}
	if fi.Found != 10 {
		t.Fatalf("found %d, want 10", fi.Found)
	}
	want := map[string]string{
		"business_name": "short", "client_full_name": "short", "client_address": "multiline",
		"i_agree_to_the_terms": "checkbox", "payment_method": "radio", "province": "dropdown",
		"city": "dropdown", "date_of_birth": "date", "client_signature": "signature", "business_initials": "initials",
	}
	got := map[string]FormFieldSpec{}
	for _, f := range fi.Fields {
		got[f.ID] = f
		if !f.Placed || !strings.Contains(body, "[["+f.ID+"]]") {
			t.Errorf("%s not placed", f.ID)
		}
	}
	for id, typ := range want {
		f, ok := got[id]
		if !ok {
			t.Errorf("missing %s, got %v", id, keysOf(got))
			continue
		}
		if f.Type != typ {
			t.Errorf("%s type %s, want %s", id, f.Type, typ)
		}
	}
	if f := got["business_name"]; !f.Required || f.Party != "company" {
		t.Errorf("business_name required=%v party=%s", f.Required, f.Party)
	}
	if f := got["client_full_name"]; f.MaxLength != 60 {
		t.Errorf("max length %d", f.MaxLength)
	}
	if f := got["province"]; len(f.Options) != 3 {
		t.Errorf("province options %v", f.Options)
	}
	if f := got["city"]; len(f.Options) != 3 {
		t.Errorf("city options %v", f.Options)
	}
	if f := got["payment_method"]; len(f.Options) < 2 {
		t.Errorf("radio options %v", f.Options)
	}
	if strings.Index(body, "[[business_name]]") > strings.Index(body, "[[client_signature]]") {
		t.Error("fields are out of order")
	}
}

func keysOf(m map[string]FormFieldSpec) []string {
	var out []string
	for k := range m {
		out = append(out, k)
	}
	return out
}

func TestFillableSAFormsKeepEveryField(t *testing.T) {
	cases := map[string]int{
		"popia_form2.pdf":     34,
		"popia_scn1.pdf":      56,
		"popia_children.pdf":  60,
		"popia_io_reg.pdf":    79,
		"paia_form2.pdf":      75,
		"paia_form3.pdf":      60,
	}
	for name, want := range cases {
		body, fi := importForm(t, name)
		if fi == nil {
			t.Errorf("%s: not recognised as fillable", name)
			continue
		}
		placed := 0
		for _, f := range fi.Fields {
			if f.Placed && strings.Count(body, "[["+f.ID+"]]") == 1 {
				n, _ := formAccountedFields(f)
			placed += n
			}
		}
		if fi.Found != want || placed != want || fi.Problem != "" {
			t.Errorf("%s: found %d placed %d problem %q, want %d", name, fi.Found, placed, fi.Problem, want)
		}
	}
}

func TestNonFormPDFStillUsesTextConversion(t *testing.T) {
	data, err := os.ReadFile(filepath.Join("testdata", "forms", "uif19.pdf"))
	if err != nil {
		t.Fatal(err)
	}
	res, err := ConvertUpload("uif19.pdf", data)
	if err != nil {
		t.Fatal(err)
	}
	if _, fi := splitFormMarker(res.HTML); fi != nil {
		t.Fatal("non-form PDF should not carry form fields")
	}
	if !strings.Contains(res.HTML, "<p>") {
		t.Fatalf("expected text conversion, got %q", res.HTML[:min(80, len(res.HTML))])
	}
}

func TestFillablePDFHelperProposalShowsCount(t *testing.T) {
	data, err := os.ReadFile(filepath.Join("testdata", "forms", "popia_form2.pdf"))
	if err != nil {
		t.Fatal(err)
	}
	res, err := ConvertUpload("popia_form2.pdf", data)
	if err != nil {
		t.Fatal(err)
	}
	ai := &AIService{}
	out, err := ai.Chat(context.Background(), ChatRequest{
		Message:    "Turn this imported document into a ready-to-sign template.",
		BodyHTML:   "<p></p>",
		SourceHTML: res.HTML,
		Convert:    true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if out.Proposal == nil {
		t.Fatalf("no proposal: %+v", out)
	}
	if !strings.Contains(out.Reply, "34 form fields found, 32 added (3 date parts merged into 1 date)") {
		t.Fatalf("reply %q", out.Reply)
	}
	if len(out.Proposal.NewFields) != 32 {
		t.Fatalf("new fields %d", len(out.Proposal.NewFields))
	}
	if strings.Contains(out.Proposal.Replace, "sgform:") {
		t.Fatal("marker leaked into proposal")
	}
	if strings.Contains(out.Reply, "\u2014") {
		t.Fatal("em dash")
	}
}
