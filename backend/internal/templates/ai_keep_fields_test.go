package templates

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/thoughtful-za/signing/internal/store"
)

type conversionFixture struct {
	SourceHTML string             `json:"sourceHtml"`
	Proposal   helperProposalJSON `json:"proposal"`
}

type neighbourQA struct {
	Failed struct {
		Request  ChatRequest `json:"request"`
		Response ChatResult  `json:"response"`
	} `json:"failed"`
	SuccessfulRetry struct {
		Request  ChatRequest `json:"request"`
		Response ChatResult  `json:"response"`
	} `json:"successful_retry"`
}

func testdataPath(name string) string {
	return filepath.Join("testdata", name)
}

func loadNeighbourQA(t *testing.T) neighbourQA {
	t.Helper()
	raw, err := os.ReadFile(testdataPath("neighbour-conversion.json"))
	if err != nil {
		t.Fatal(err)
	}
	var qa neighbourQA
	if err := json.Unmarshal(raw, &qa); err != nil {
		t.Fatal(err)
	}
	return qa
}

func loadPassingConversions(t *testing.T) map[string]conversionFixture {
	t.Helper()
	raw, err := os.ReadFile(testdataPath("passing-conversions.json"))
	if err != nil {
		t.Fatal(err)
	}
	var out map[string]conversionFixture
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatal(err)
	}
	if len(out) != 39 {
		t.Fatalf("expected 39 passing conversions, got %d", len(out))
	}
	return out
}

func helperJSONFromProposal(reply string, p helperProposalJSON) string {
	body, _ := json.Marshal(map[string]any{
		"reply":        reply,
		"focus":        nil,
		"proposal":     p,
		"unmet":        false,
		"unmetSummary": "",
	})
	return string(body)
}

func helperJSONFromResult(res ChatResult) string {
	p := helperProposalJSON{Part: "bodyHtml", Find: "<p></p>", Replace: "<p></p>", Summary: "Convert", NewFields: nil}
	if res.Proposal != nil {
		p.Part = res.Proposal.Part
		p.Find = res.Proposal.Find
		p.Replace = res.Proposal.Replace
		p.Summary = res.Proposal.Summary
		for _, f := range res.Proposal.NewFields {
			p.NewFields = append(p.NewFields, helperNewField{
				ID: f.ID, Type: f.Type, Label: f.Label, Party: f.Party,
				Options: f.Options, AutoFillSigningDate: f.AutoFillSigningDate, PhoneFormat: f.PhoneFormat,
			})
		}
	}
	return helperJSONFromProposal(res.Reply, p)
}

func mockHelper(t *testing.T, replies []string) (*AIService, *int) {
	t.Helper()
	calls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.ReadAll(r.Body)
		i := calls
		calls++
		reply := replies[len(replies)-1]
		if i < len(replies) {
			reply = replies[i]
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"candidates": []map[string]any{{"content": map[string]any{"parts": []map[string]any{{"text": reply}}}}},
		})
	}))
	t.Cleanup(srv.Close)
	ai := NewAIService(AIConfig{APIKey: "fake-test-key", BaseURL: srv.URL, DailyBudgetUSD: 2}, store.NewMemory())
	return ai, &calls
}

func convertRequest(source string) ChatRequest {
	return ChatRequest{
		Message:    "Convert this document into a signable template. Keep the wording. Replace blanks with fill-in blocks and add signature and signing date blocks for each party.",
		BodyHTML:   "<p></p>",
		Convert:    true,
		SourceHTML: source,
	}
}

func proposalFillIDs(p *EditProposal) map[string]int {
	out := map[string]int{}
	if p == nil {
		return out
	}
	for _, id := range collectFillIDs(p.Replace) {
		out[id]++
	}
	return out
}

func TestNeighbourFailedConversionDoesNotDropSourceFields(t *testing.T) {
	qa := loadNeighbourQA(t)
	src := qa.Failed.Request.SourceHTML
	if got := len(uniqueIDs(collectFillIDs(src))); got != 19 {
		t.Fatalf("neighbour source should have 19 distinct fields, got %d", got)
	}
	lost := conversionLostSourceFields(src, qa.Failed.Response.Proposal.Replace, qa.Failed.Response.Proposal.NewFields)
	if len(lost) != 13 {
		t.Fatalf("failed neighbour proposal should lose 13 fields, got %v", lost)
	}

	ai, calls := mockHelper(t, []string{
		helperJSONFromResult(qa.Failed.Response),
		helperJSONFromResult(qa.SuccessfulRetry.Response),
	})
	res, err := ai.Chat(context.Background(), qa.Failed.Request)
	if err != nil {
		t.Fatal(err)
	}
	if *calls < 2 {
		t.Fatalf("dropped source fields must use the retry path, calls=%d", *calls)
	}
	if res.Proposal == nil {
		t.Fatalf("retry should recover a complete conversion: %+v", res)
	}
	if still := conversionLostSourceFields(src, res.Proposal.Replace, res.Proposal.NewFields); len(still) > 0 {
		t.Fatalf("accepted conversion still missing %v", still)
	}
	if len(uniqueIDs(collectFillIDs(res.Proposal.Replace))) != 19 {
		t.Fatalf("accepted conversion must keep all 19 source fields, got %v", uniqueIDs(collectFillIDs(res.Proposal.Replace)))
	}
}

func TestNeighbourDamagedConversionIsRecoveredWhenRetryStaysBroken(t *testing.T) {
	qa := loadNeighbourQA(t)
	src := qa.Failed.Request.SourceHTML
	ai, calls := mockHelper(t, []string{helperJSONFromResult(qa.Failed.Response)})
	res, err := ai.Chat(context.Background(), qa.Failed.Request)
	if err != nil {
		t.Fatal(err)
	}
	if *calls != 3 {
		t.Fatalf("expected 3 mocked attempts, got %d", *calls)
	}
	if res.Proposal == nil {
		t.Fatalf("safe recovery should restore the neighbour fields: %+v", res)
	}
	if still := conversionLostSourceFields(src, res.Proposal.Replace, res.Proposal.NewFields); len(still) > 0 {
		t.Fatalf("recovered conversion still missing %v in %s", still, res.Proposal.Replace)
	}
	got := proposalFillIDs(res.Proposal)
	for _, id := range uniqueIDs(collectFillIDs(src)) {
		if got[id] == 0 {
			t.Fatalf("recovered proposal missing %s", id)
		}
		found := false
		for _, f := range res.Proposal.NewFields {
			if f.ID == id {
				found = true
				break
			}
		}
		if !found {
			t.Fatalf("recovered field %s missing from newFields", id)
		}
	}
}

func TestConversionRejectsDroppedFieldsWhenRecoveryIsUnsafe(t *testing.T) {
	qa := loadNeighbourQA(t)
	broken := qa.Failed.Response
	broken.Proposal.Replace = "<p>Neighbour Boundary Wall or Fence Agreement</p><p>The neighbours agreed the work in a rewritten summary with no fill-in places left.</p><p>First neighbour</p><p>[[co_sig]]</p><p>Name: [[co_signer]]</p><p>Date: [[co_date]]</p><p>Second neighbour</p><p>[[cl_sig]]</p><p>Name: [[cl_signer]]</p><p>Date: [[cl_date]]</p>"
	ai, _ := mockHelper(t, []string{helperJSONFromResult(broken)})
	res, err := ai.Chat(context.Background(), qa.Failed.Request)
	if err != nil {
		t.Fatal(err)
	}
	if res.Proposal != nil {
		t.Fatalf("damaged conversion must not be offered as successful: %+v", res.Proposal)
	}
	if !res.ProposalRejected {
		t.Fatalf("expected proposalRejected, got %+v", res)
	}
	if !strings.Contains(res.Reply, "couldn't keep every fill-in block") {
		t.Fatalf("clear rejection message missing: %s", res.Reply)
	}
	if strings.Contains(res.Reply, "—") {
		t.Fatal("reply must not contain an em dash")
	}
}

func TestPassingQAConversionsKeepSourceFields(t *testing.T) {
	passing := loadPassingConversions(t)
	for name, fix := range passing {
		t.Run(name, func(t *testing.T) {
			if lost := conversionLostSourceFields(fix.SourceHTML, fix.Proposal.Replace, fieldsFromHelper(fix.Proposal.NewFields)); len(lost) > 0 {
				t.Fatalf("passing fixture lost source fields %v", lost)
			}
			ai, _ := mockHelper(t, []string{helperJSONFromProposal("I've turned your document into a signable template.", fix.Proposal)})
			res, err := ai.Chat(context.Background(), convertRequest(fix.SourceHTML))
			if err != nil {
				t.Fatal(err)
			}
			if res.Proposal == nil {
				t.Fatalf("passing conversion must stay accepted: %+v", res)
			}
			if lost := conversionLostSourceFields(fix.SourceHTML, res.Proposal.Replace, res.Proposal.NewFields); len(lost) > 0 {
				t.Fatalf("accepted passing conversion lost %v", lost)
			}
		})
	}
}

func TestConversionAllowsRenamedPlaceholderInSamePlace(t *testing.T) {
	src := "<p>This agreement is between [[name]] of [[address]].</p><p>[[sig]]</p>"
	proposal := helperProposalJSON{
		Part: "bodyHtml", Find: "<p></p>", Summary: "Convert",
		Replace: "<p>This agreement is between [[co_name]] of [[co_address]].</p><p>[[co_sig]]</p>",
		NewFields: []helperNewField{
			{ID: "co_name", Type: "fullname", Label: "Name", Party: "company"},
			{ID: "co_address", Type: "location", Label: "Address", Party: "company"},
			{ID: "co_sig", Type: "signature", Label: "Signature", Party: "company"},
		},
	}
	if lost := conversionLostSourceFields(src, proposal.Replace, fieldsFromHelper(proposal.NewFields)); len(lost) > 0 {
		t.Fatalf("same-place rename must be kept, lost %v", lost)
	}
	ai, _ := mockHelper(t, []string{helperJSONFromProposal("Ready.", proposal)})
	res, err := ai.Chat(context.Background(), convertRequest(src))
	if err != nil {
		t.Fatal(err)
	}
	if res.Proposal == nil || !strings.Contains(res.Proposal.Replace, "[[co_name]]") {
		t.Fatalf("renamed conversion should be accepted: %+v", res)
	}
}

func TestConversionAllowsMergedDateComponents(t *testing.T) {
	src := "<p>Signed at [[place]] on this [[signing_day]] day of [[signing_month]] [[signing_year]]</p><p>[[co_sig]]</p>"
	proposal := helperProposalJSON{
		Part: "bodyHtml", Find: "<p></p>", Summary: "Convert",
		Replace: "<p>Signed at [[place]] on [[signing_date]]</p><p>[[co_sig]]</p>",
		NewFields: []helperNewField{
			{ID: "place", Type: "location", Label: "Place", Party: "company"},
			{ID: "signing_date", Type: "date", Label: "Signing date", Party: "company", AutoFillSigningDate: true},
			{ID: "co_sig", Type: "signature", Label: "Signature", Party: "company"},
		},
	}
	if lost := conversionLostSourceFields(src, proposal.Replace, fieldsFromHelper(proposal.NewFields)); len(lost) > 0 {
		t.Fatalf("merged date components must not count as dropped fields, lost %v", lost)
	}
	ai, _ := mockHelper(t, []string{helperJSONFromProposal("Ready.", proposal)})
	res, err := ai.Chat(context.Background(), convertRequest(src))
	if err != nil {
		t.Fatal(err)
	}
	if res.Proposal == nil {
		t.Fatalf("merged signing date conversion should be accepted: %+v", res)
	}
	if !strings.Contains(res.Proposal.Replace, "[[place]]") || !strings.Contains(res.Proposal.Replace, "[[co_sig]]") {
		t.Fatalf("place and signature must stay: %s", res.Proposal.Replace)
	}
}

func TestConversionAllowsChoiceListMerge(t *testing.T) {
	src := "<p>Payment: [[pay_cash]] cash / [[pay_eft]] EFT (Delete whichever does not apply.)</p><p>Amount: [[amount]]</p><p>[[co_sig]]</p>"
	proposal := helperProposalJSON{
		Part: "bodyHtml", Find: "<p></p>", Summary: "Convert",
		Replace: "<p>[[pay_method]]</p><p>Amount: [[amount]]</p><p>[[co_sig]]</p>",
		NewFields: []helperNewField{
			{ID: "pay_method", Type: "radio", Label: "Choose one", Party: "company", Options: []string{"cash", "EFT"}},
			{ID: "amount", Type: "number", Label: "Amount", Party: "company"},
			{ID: "co_sig", Type: "signature", Label: "Signature", Party: "company"},
		},
	}
	if lost := conversionLostSourceFields(src, proposal.Replace, fieldsFromHelper(proposal.NewFields)); len(lost) > 0 {
		t.Fatalf("choice list merge must not count as dropped fields, lost %v", lost)
	}
	ai, _ := mockHelper(t, []string{helperJSONFromProposal("Ready.", proposal)})
	res, err := ai.Chat(context.Background(), convertRequest(src))
	if err != nil {
		t.Fatal(err)
	}
	if res.Proposal == nil || !strings.Contains(res.Proposal.Replace, "[[amount]]") {
		t.Fatalf("choice conversion should keep the other fields: %+v", res)
	}
}

func TestConversionKeepsCurlyPlaceholdersWitnessAndInitials(t *testing.T) {
	src := "<p>Party: {{co_name}}</p><p>Initials: [[co_initials]]</p><p>Witness signature: [[witness_sig]]</p><p>Witness name: [[witness_name]]</p><p>{{cl_sig}}</p>"
	proposal := helperProposalJSON{
		Part: "bodyHtml", Find: "<p></p>", Summary: "Convert",
		Replace: "<p>Party: [[co_name]]</p><p>Initials: [[co_initials]]</p><p>Witness signature: [[witness_sig]]</p><p>Name: [[witness_name]]</p><p>[[cl_sig]]</p>",
		NewFields: []helperNewField{
			{ID: "co_name", Type: "fullname", Label: "Name", Party: "company"},
			{ID: "co_initials", Type: "initials", Label: "Initials", Party: "company"},
			{ID: "witness_sig", Type: "signature", Label: "Witness signature", Party: "company"},
			{ID: "witness_name", Type: "fullname", Label: "Witness name", Party: "company"},
			{ID: "cl_sig", Type: "signature", Label: "Signature", Party: "client"},
		},
	}
	ai, _ := mockHelper(t, []string{helperJSONFromProposal("Ready.", proposal)})
	res, err := ai.Chat(context.Background(), convertRequest(src))
	if err != nil {
		t.Fatal(err)
	}
	if res.Proposal == nil {
		t.Fatalf("witness and initials conversion should be accepted: %+v", res)
	}
	for _, id := range []string{"co_name", "co_initials", "witness_sig", "witness_name", "cl_sig"} {
		if !strings.Contains(res.Proposal.Replace, "[["+id+"]]") && !strings.Contains(res.Proposal.Replace, "{{"+id+"}}") {
			t.Fatalf("missing %s in %s", id, res.Proposal.Replace)
		}
	}
}

func TestConversionKeepsSourcePictures(t *testing.T) {
	pic := `<img data-pic="abcd1234efgh5678" alt="Logo" width="40" data-align="center" />`
	src := "<p>" + pic + "</p><p>Party: [[co_name]]</p><p>[[co_sig]]</p>"
	good := helperProposalJSON{
		Part: "bodyHtml", Find: "<p></p>", Summary: "Convert",
		Replace: "<p>[[picture:abcd1234efgh5678]]</p><p>Party: [[co_name]]</p><p>[[co_sig]]</p>",
		NewFields: []helperNewField{
			{ID: "co_name", Type: "fullname", Label: "Name", Party: "company"},
			{ID: "co_sig", Type: "signature", Label: "Signature", Party: "company"},
		},
	}
	ai, _ := mockHelper(t, []string{helperJSONFromProposal("Ready.", good)})
	res, err := ai.Chat(context.Background(), convertRequest(src))
	if err != nil {
		t.Fatal(err)
	}
	if res.Proposal == nil || !strings.Contains(res.Proposal.Replace, `data-pic="abcd1234efgh5678"`) {
		t.Fatalf("source picture must be restored: %+v", res)
	}

	dropped := good
	dropped.Replace = "<p>Party: [[co_name]]</p><p>[[co_sig]]</p>"
	ai2, _ := mockHelper(t, []string{helperJSONFromProposal("Ready.", dropped)})
	res2, err := ai2.Chat(context.Background(), convertRequest(src))
	if err != nil {
		t.Fatal(err)
	}
	if res2.Proposal != nil {
		t.Fatalf("conversion that drops a source picture must be rejected: %+v", res2.Proposal)
	}
}

func TestConversionDoesNotTreatPictureMarkerAsFillField(t *testing.T) {
	src := "<p>[[picture:abcd1234efgh5678]]</p><p>Name: [[co_name]]</p>"
	replace := "<p>[[picture:abcd1234efgh5678]]</p><p>Name: [[co_name]]</p>"
	if lost := conversionLostSourceFields(src, replace, nil); len(lost) > 0 {
		t.Fatalf("picture markers are not fill-in fields: %v", lost)
	}
}

func uniqueIDs(ids []string) []string {
	seen := map[string]bool{}
	var out []string
	for _, id := range ids {
		if !seen[id] {
			seen[id] = true
			out = append(out, id)
		}
	}
	return out
}
