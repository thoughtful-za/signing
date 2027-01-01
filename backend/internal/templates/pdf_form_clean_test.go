package templates

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestFillableFormLabelsAreCleaned(t *testing.T) {
	cases := []struct {
		name, alt, want string
	}{
		{"Code  Contact numbers", "Code ( )_Contact number(s):", "Contact number(s)"},
		{"f", "Code ( ) Fax number:", "Fax number"},
		{"f", "[ ] E-mail address ::", "E-mail address"},
		{"f", "( ) ☐ ________________ :", ""},
		{"f", "Code (", "Code"},
		{"f", "DETAILS OF RESPONSIBLE PARTY_Address:", "Address"},
		{"f", "Name of account holder [2]", "Name of account holder 2"},
		{"f", "Tel. (B)", "Tel. (B)"},
		{"Signature1_es_:signer:signature", "", "Signature"},
		{"f", "Total_R40.00 R40.00 R60.00", "Total"},
		{"client_phone", "undefined", "client phone"},
	}
	for _, c := range cases {
		got := formFieldMetadata(pdfFormField{name: c.name, alt: c.alt, ft: "Tx"})
		if got != c.want {
			t.Errorf("label for %q / %q = %q, want %q", c.name, c.alt, got, c.want)
		}
	}
	long := formFieldMetadata(pdfFormField{name: "f", alt: "Record consists of recorded words or information which can be reproduced in sound and then copied by the requester onto another storage device"})
	if len([]rune(long)) > formLabelMax || strings.HasSuffix(long, " ") || len(long) < 20 {
		t.Errorf("long label not trimmed sensibly: %q", long)
	}
	if !strings.Contains("Record consists of recorded words or information which can be reproduced in sound and then copied by the requester onto another storage device ", long+" ") {
		t.Errorf("long label cut through a word: %q", long)
	}
}

func testPlaced(label string, ft string, x0, y0, x1, y1 float64, used map[string]bool) placedField {
	f := pdfFormField{name: label, alt: label, ft: ft, widgets: []pdfWidget{{page: 1, hasRect: true, rect: [4]float64{x0, y0, x1, y1}}}}
	spec, _ := mapFormField(f, used)
	return placedField{spec: spec, page: 1, rect: f.widgets[0].rect, has: true, src: f, original: spec.originalLabel}
}

func TestFillableFormSplitsCodeAndNumber(t *testing.T) {
	used := map[string]bool{}
	placed := []placedField{
		testPlaced("Code ( )", "Tx", 100, 500, 140, 516, used),
		testPlaced("Contact number", "Tx", 150, 500, 400, 516, used),
		testPlaced("Code ( ) Fax number", "Tx", 100, 460, 140, 476, used),
		testPlaced("Code ( ) Fax number", "Tx", 150, 460, 400, 476, used),
	}
	refineFormFields(placed, "<p>Code [["+placed[0].spec.ID+"]] [["+placed[1].spec.ID+"]]</p>"+
		"<p>Code ( ) Fax number [["+placed[2].spec.ID+"]] [["+placed[3].spec.ID+"]]</p>")
	want := []string{"Contact number area code", "Contact number", "Fax area code", "Fax number"}
	for i, p := range placed {
		if p.spec.Label != want[i] {
			t.Errorf("field %d label = %q, want %q", i, p.spec.Label, want[i])
		}
	}
}

func TestFillableFormContextLabels(t *testing.T) {
	used := map[string]bool{}
	a := testPlaced("undefined", "Btn", 100, 500, 112, 512, used)
	b := testPlaced("undefined", "Btn", 200, 500, 212, 512, used)
	c := testPlaced("Text8", "Tx", 200, 460, 400, 476, used)
	d := testPlaced("Text9", "Tx", 200, 420, 400, 436, used)
	e := testPlaced("Text10", "Tx", 200, 380, 400, 396, used)
	placed := []placedField{a, b, c, d, e}
	for i := range placed {
		placed[i].order = i
	}
	var fi formImport
	for _, p := range placed {
		fi.Fields = append(fi.Fields, p.spec)
	}
	doc := "<p>…… [[" + e.spec.ID + "]] ……</p><p>Public Body [[" + a.spec.ID + "]] 2. Private Body [[" + b.spec.ID + "]]</p>" +
		"<p>: Signed at [[" + c.spec.ID + "]]</p>" +
		"<p>Signature of witness [[" + d.spec.ID + "]] ( )</p>" +
		""
	doc = strings.Replace(doc, "[["+d.spec.ID+"]] ( )", "[["+d.spec.ID+"]]", 1)
	relabelFromContext(doc, &fi, placed)
	wantLabels := []string{"Public Body", "Private Body", "Place of signing", "Signature of witness", "Field"}
	wantTypes := []string{"checkbox", "checkbox", "location", "signature", "short"}
	for i, f := range fi.Fields {
		if f.Label != wantLabels[i] || f.Type != wantTypes[i] {
			t.Errorf("field %d = %s %q, want %s %q", i, f.Type, f.Label, wantTypes[i], wantLabels[i])
		}
	}
}

func TestFillableFormJunkContextFallsBackToMetadata(t *testing.T) {
	f := pdfFormField{name: "Telephone", alt: "( ) ...", ft: "Tx"}
	spec, _ := mapFormField(f, map[string]bool{})
	p := placedField{spec: spec, src: f, original: spec.originalLabel}
	fi := formImport{Fields: []FormFieldSpec{p.spec}}
	relabelFromContext("<p>( ) ... [["+p.spec.ID+"]] []</p>", &fi, []placedField{p})
	if fi.Fields[0].Label != "Telephone" {
		t.Errorf("label = %q, want Telephone", fi.Fields[0].Label)
	}

	f = pdfFormField{name: "ID", alt: "[]", ft: "Tx"}
	spec, _ = mapFormField(f, map[string]bool{})
	f.alt = "ID"
	p = placedField{spec: spec, src: f, original: spec.originalLabel}
	fi = formImport{Fields: []FormFieldSpec{p.spec}}
	relabelFromContext("<p>( ) [["+p.spec.ID+"]] []</p>", &fi, []placedField{p})
	if fi.Fields[0].Label != "ID" {
		t.Errorf("short metadata label = %q, want ID", fi.Fields[0].Label)
	}
}

func TestFillableFormClassifiesPlacesDatesAndSignatures(t *testing.T) {
	cases := []struct {
		name, alt, ft, typ string
		auto               bool
	}{
		{"Signed at", "Signed at", "Tx", "location", false},
		{"Signed at 1", "Signed at [1]", "Tx", "location", false},
		{"Place", "", "Tx", "location", false},
		{"f", "at ... on ...", "Tx", "location", false},
		{"f", "Place of signing", "Tx", "location", false},
		{"f", "Signed and dated at", "Tx", "location", false},
		{"f", "Date signed", "Tx", "date", true},
		{"f", "Signing date", "Tx", "date", true},
		{"f", "Date of signature", "Tx", "date", true},
		{"f", "Date of birth", "Tx", "date", false},
		{"f", "Date received", "Tx", "date", false},
		{"f", "Signature of witness", "Tx", "signature", false},
		{"f", "Client signature", "Tx", "signature", false},
		{"f", "Sign here", "Tx", "signature", false},
		{"f", "Signature", "Tx", "signature", false},
		{"Signature1_es_:signer:signature", "", "Tx", "signature", false},
		{"f", "Name of person signing", "Tx", "short", false},
		{"f", "Name of signatory", "Tx", "short", false},
		{"f", "All pages must be signed", "Tx", "short", false},
		{"f", "Capacity of signature", "Tx", "short", false},
		{"f", "Update details", "Tx", "short", false},
		{"client", "Signed at", "Sig", "signature", false},
		{"client", "Client approval", "Sig", "signature", false},
		{"f", "Signed at", "Btn", "checkbox", false},
	}
	for _, c := range cases {
		f := pdfFormField{name: c.name, alt: c.alt, ft: c.ft, widgets: []pdfWidget{{page: 1, hasRect: true, rect: [4]float64{50, 100, 250, 120}}}}
		got, _ := mapFormField(f, map[string]bool{})
		if got.Type != c.typ || got.AutoFillSigningDate != c.auto {
			t.Errorf("%q/%q (%s) = %s auto=%v, want %s auto=%v", c.name, c.alt, c.ft, got.Type, got.AutoFillSigningDate, c.typ, c.auto)
		}
	}
}

func TestFillableFormDatesNearSignature(t *testing.T) {
	used := map[string]bool{}
	placed := []placedField{
		testPlaced("Client signature", "Sig", 50, 500, 250, 530, used),
		testPlaced("Date", "Tx", 260, 500, 400, 520, used),
		testPlaced("Date of birth", "Tx", 410, 500, 500, 520, used),
		testPlaced("Date", "Tx", 50, 100, 200, 120, used),
	}
	doc := "<p>[[" + placed[0].spec.ID + "]] [[" + placed[1].spec.ID + "]] [[" + placed[2].spec.ID + "]]</p>" +
		"<p>[[" + placed[3].spec.ID + "]]</p>"
	refineFormFields(placed, doc)
	if f := placed[1].spec; f.Type != "date" || !f.AutoFillSigningDate {
		t.Errorf("date near signature = %+v", f)
	}
	if f := placed[2].spec; f.Type != "date" || f.AutoFillSigningDate {
		t.Errorf("birth date = %+v", f)
	}
	if f := placed[3].spec; f.Type != "date" || f.AutoFillSigningDate {
		t.Errorf("unrelated date = %+v", f)
	}

	used = map[string]bool{}
	placed = []placedField{
		testPlaced("undefined", "Tx", 80, 500, 200, 520, used),
		testPlaced("undefined", "Tx", 230, 500, 350, 520, used),
	}
	doc = "<p>at [[" + placed[0].spec.ID + "]] on [[" + placed[1].spec.ID + "]]</p>"
	refineFormFields(placed, doc)
	if placed[0].spec.Type != "location" {
		t.Errorf("at ... on place = %+v", placed[0].spec)
	}
	if f := placed[1].spec; f.Type != "date" || !f.AutoFillSigningDate {
		t.Errorf("at ... on date = %+v", f)
	}
}

func TestFillablePOPIAForm2SigningRegression(t *testing.T) {
	data, err := os.ReadFile(filepath.Join("testdata", "forms", "popia_form2.pdf"))
	if err != nil {
		t.Fatal(err)
	}
	res, err := ConvertUpload("popia_form2.pdf", data)
	if err != nil {
		t.Fatal(err)
	}
	out, err := (&AIService{}).Chat(context.Background(), ChatRequest{
		Message:  "Turn this imported document into a ready-to-sign template.",
		BodyHTML: "<p></p>", SourceHTML: res.HTML, Convert: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if out.Proposal == nil {
		t.Fatalf("no proposal: %+v", out)
	}
	counts := map[string]int{}
	for _, f := range out.Proposal.NewFields {
		if strings.Contains(f.Label, "( )") || strings.Contains(f.Label, "()") || strings.HasPrefix(f.Label, "Code (") {
			t.Errorf("noisy label %q", f.Label)
		}
		switch f.Label {
		case "Place of signing":
			counts["place"]++
			if f.Type != "location" {
				t.Errorf("place type %s", f.Type)
			}
		case "Signing date":
			counts["date"]++
			if f.Type != "date" || !f.AutoFillSigningDate {
				t.Errorf("signing date = %+v", f)
			}
		case "Contact number(s)":
			counts["contact"]++
		case "Fax number":
			counts["fax"]++
		case "E-mail address":
			counts["email"]++
		case "Postal code":
			counts["postal"]++
		}
		if f.Type == "signature" {
			counts["signature"]++
			if f.Label != "Signature of Data subject" {
				t.Errorf("unexpected signature %q", f.Label)
			}
		}
	}
	want := map[string]int{"place": 1, "date": 1, "contact": 3, "fax": 3, "email": 3, "postal": 3, "signature": 1}
	for k, v := range want {
		if counts[k] != v {
			t.Errorf("%s count = %d, want %d (all: %v)", k, counts[k], v, counts)
		}
	}
}

func TestFillableFormsImportAccountsForEveryField(t *testing.T) {
	cases := map[string]int{
		"generated_all_types.pdf": 10, "popia_form2.pdf": 34, "popia_scn1.pdf": 56,
		"popia_children.pdf": 60, "popia_io_reg.pdf": 79, "paia_form2.pdf": 75, "paia_form3.pdf": 60,
	}
	for name, want := range cases {
		t.Run(name, func(t *testing.T) {
			data, err := os.ReadFile(filepath.Join("testdata", "forms", name))
			if err != nil {
				t.Fatal(err)
			}
			res, err := ConvertUpload(name, data)
			if err != nil {
				t.Fatal(err)
			}
			out, err := (&AIService{}).Chat(context.Background(), ChatRequest{
				Message:  "Turn this imported document into a ready-to-sign template.",
				BodyHTML: "<p></p>", SourceHTML: res.HTML, Convert: true,
			})
			if err != nil {
				t.Fatal(err)
			}
			if out.Proposal == nil {
				t.Fatalf("no proposal: %+v", out)
			}
			_, fi := importForm(t, name)
			represented := 0
			mergedParts, mergedDates := 0, 0
			for _, f := range fi.Fields {
				n, valid := formAccountedFields(f)
				if !valid {
					t.Errorf("invalid merge metadata: %+v", f)
				}
				represented += n
				if len(f.MergedDateParts) > 0 {
					mergedParts += n
					mergedDates++
				}
			}
			count := formMergedCountText(want, len(out.Proposal.NewFields), mergedParts, mergedDates)
			if fi.Found != want || represented != want || !strings.Contains(out.Reply, count) || len(out.Proposal.NewFields) != len(fi.Fields) {
				t.Errorf("reply %q, fields %d, represented %d, want %d original fields", out.Reply, len(out.Proposal.NewFields), represented, want)
			}
		})
	}
}
