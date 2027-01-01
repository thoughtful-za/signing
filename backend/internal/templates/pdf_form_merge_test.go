package templates

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// runMergeDoc replaces {0}, {1}, ... with fields named by labels.
func runMergeDoc(t *testing.T, doc string, labels []string, required ...int) (string, formImport) {
	t.Helper()
	used := map[string]bool{}
	var placed []placedField
	line := 0
	for i, label := range labels {
		if i > 0 {
			before := doc[:strings.Index(doc, "{"+formItoa(i)+"}")]
			line = strings.Count(before, "</p>")
		}
		x := 50 + float64(i)*60
		y := 600 - float64(line)*60
		p := testPlaced(label, "Tx", x, y, x+50, y+16, used)
		for _, r := range required {
			if r == i {
				p.spec.Required = true
				p.src.ff |= ffRequired
			}
		}
		p.spec.Party = "client"
		p.order = i
		placed = append(placed, p)
		doc = strings.Replace(doc, "{"+formItoa(i)+"}", "[["+p.spec.ID+"]]", 1)
	}
	refineFormFields(placed, doc)
	fi := formImport{Found: len(placed)}
	for _, p := range placed {
		fi.Fields = append(fi.Fields, p.spec)
	}
	doc = relabelFromContext(doc, &fi, placed)
	doc = mergeFormDateParts(doc, &fi, placed)
	for i := range fi.Fields {
		fi.Fields[i].Placed = strings.Contains(doc, "[["+fi.Fields[i].ID+"]]")
	}
	return doc, fi
}

func TestMergeFillableDateParts(t *testing.T) {
	doc, fi := runMergeDoc(t,
		"<p>Signed at {0} this {1} day of {2} {3} {4}</p>",
		[]string{"Signed at", "Day", "Month", "20", "Year"}, 3)
	if len(fi.Fields) != 2 {
		t.Fatalf("fields = %+v, doc = %s", fi.Fields, doc)
	}
	d := fi.Fields[1]
	if d.Type != "date" || !d.Required || !d.AutoFillSigningDate || len(d.MergedDateParts) != 4 {
		t.Errorf("merged signing date = %+v", d)
	}
	want := "<p>Signed at [[" + fi.Fields[0].ID + "]] on [[" + d.ID + "]]</p>"
	if doc != want {
		t.Errorf("doc = %s, want %s", doc, want)
	}

	doc, fi = runMergeDoc(t, "<p>Date of birth: {0} / {1} / {2}</p>", []string{"birth_day", "birth_month", "birth_year"})
	if len(fi.Fields) != 1 {
		t.Fatalf("birth fields = %+v", fi.Fields)
	}
	d = fi.Fields[0]
	if d.Type != "date" || d.Required || d.AutoFillSigningDate || d.Label != "Date of birth" {
		t.Errorf("birth date = %+v", d)
	}
	if doc != "<p>Date of birth: [["+d.ID+"]]</p>" {
		t.Errorf("birth doc = %s", doc)
	}
}

func TestMergeFillableDatesKeepsDifferentDatesApart(t *testing.T) {
	cases := []struct {
		name   string
		doc    string
		labels []string
		want   int
	}{
		{"repeated sequence", "<p>{0} {1} {2} {3} {4} {5}</p>", []string{"Day", "Month", "Year", "Day", "Month", "Year"}, 2},
		{"from and to", "<p>From {0} / {1} / {2} to {3} / {4} / {5}</p>", []string{"Day", "Month", "Year", "Day", "Month", "Year"}, 2},
		{"different qualifiers", "<p>{0} {1} {2} {3}</p>", []string{"start_day", "start_month", "end_month", "end_year"}, 2},
		{"different dates without repeated parts", "<p>{0} {1}</p>", []string{"birth_day", "incident_month"}, 2},
		{"text between parts", "<p>{0} until {1}</p>", []string{"Month", "Year"}, 2},
		{"different lines", "<p>{0}</p><p>{1}</p>", []string{"Day", "Month"}, 2},
		{"intervening field", "<p>{0} {1} {2}</p>", []string{"Day", "Surname", "Year"}, 3},
		{"separate full dates", "<p>{0} {1}</p>", []string{"Date received", "Date of incident"}, 2},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			doc, fi := runMergeDoc(t, c.doc, c.labels)
			if len(fi.Fields) != c.want {
				t.Errorf("got %d blocks, want %d: %+v; %s", len(fi.Fields), c.want, fi.Fields, doc)
			}
			n := 0
			for _, f := range fi.Fields {
				k, ok := formAccountedFields(f)
				if !ok {
					t.Errorf("invalid field %+v", f)
				}
				n += k
			}
			if n != len(c.labels) {
				t.Errorf("accounted for %d fields, want %d", n, len(c.labels))
			}
		})
	}
}

func TestMergeFillableDateProposalAccounting(t *testing.T) {
	cases := map[string]string{
		"generated_all_types.pdf": "10 form fields found, 10 added",
		"popia_form2.pdf":         "34 form fields found, 32 added (3 date parts merged into 1 date)",
		"popia_scn1.pdf":          "56 form fields found, 54 added (3 date parts merged into 1 date)",
		"popia_children.pdf":      "60 form fields found, 57 added (4 date parts merged into 1 date)",
		"popia_io_reg.pdf":        "79 form fields found, 76 added (4 date parts merged into 1 date)",
		"paia_form2.pdf":          "75 form fields found, 73 added (3 date parts merged into 1 date)",
		"paia_form3.pdf":          "60 form fields found, 58 added (3 date parts merged into 1 date)",
	}
	for name, want := range cases {
		data, err := os.ReadFile(filepath.Join("testdata", "forms", name))
		if err != nil {
			t.Fatal(err)
		}
		res, err := ConvertUpload(name, data)
		if err != nil {
			t.Fatal(err)
		}
		out, ok := formProposal(ChatRequest{BodyHTML: "<p></p>", SourceHTML: res.HTML})
		if !ok || out.Proposal == nil {
			t.Errorf("%s: no proposal: %+v", name, out)
			continue
		}
		if !strings.Contains(out.Reply, want) || !strings.Contains(out.Proposal.Summary, want) {
			t.Errorf("%s: reply %q, want %q", name, out.Reply, want)
		}
		t.Logf("%s: %s", name, want)
	}

	doc, fi := runMergeDoc(t,
		"<p>Start {0} {1} {2} End {3} {4} {5}</p>",
		[]string{"Day", "Month", "Year", "Day", "Month", "Year"})
	fi.Fields[0].Placed = true
	fi.Fields[1].Placed = true
	out, _ := formProposal(ChatRequest{BodyHTML: "<p></p>", SourceHTML: doc + encodeFormMarker(fi)})
	if out.Proposal == nil || !strings.Contains(out.Reply, "6 form fields found, 2 added (6 date parts merged into 2 dates)") {
		t.Fatalf("multiple merged dates: %+v; %s", out, doc)
	}

	// Losing a merged date block must still reject the whole proposal.
	missing := strings.Replace(doc, "[["+fi.Fields[1].ID+"]]", "", 1)
	out, _ = formProposal(ChatRequest{BodyHTML: "<p></p>", SourceHTML: missing + encodeFormMarker(fi)})
	if out.Proposal != nil || !out.ProposalRejected {
		t.Errorf("missing merged date was not rejected: %+v", out)
	}

	// A silently discarded field, with no merge record, must also be rejected.
	lost := fi
	lost.Fields = append([]FormFieldSpec(nil), fi.Fields[:1]...)
	out, _ = formProposal(ChatRequest{BodyHTML: "<p></p>", SourceHTML: doc + encodeFormMarker(lost)})
	if out.Proposal != nil || !out.ProposalRejected {
		t.Errorf("unaccounted field was not rejected: %+v", out)
	}

	// Duplicate accounting must be rejected.
	dup := fi
	dup.Fields = append([]FormFieldSpec(nil), fi.Fields...)
	dup.Fields[1].MergedDateParts = append([]string(nil), fi.Fields[1].MergedDateParts...)
	dup.Fields[1].MergedDateParts[1] = fi.Fields[0].MergedDateParts[1]
	out, _ = formProposal(ChatRequest{BodyHTML: "<p></p>", SourceHTML: doc + encodeFormMarker(dup)})
	if out.Proposal != nil || !out.ProposalRejected {
		t.Errorf("duplicate accounting was not rejected: %+v", out)
	}
}
