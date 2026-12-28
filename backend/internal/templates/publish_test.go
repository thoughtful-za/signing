package templates

import (
	"strings"
	"testing"

	"github.com/thoughtful-za/signing/internal/store"
)

func readyTemplate() store.Template {
	return store.Template{
		Name:     "Fixed Term Contract",
		BodyHTML: "<p>Agreement between the parties.</p>",
		AutoSign: true,
		Fields: []store.Field{
			{ID: "sig", Type: "signature", Label: "Signature", Party: "client"},
			{ID: "ini", Type: "initials", Label: "Initials", Party: "client"},
			{ID: "co_sig", Type: "signature", Label: "Business signature", Party: "company"},
		},
		ClientCount: 1,
	}
}

func TestPublishProblemsAcceptDefaultNewTemplate(t *testing.T) {
	if got := PublishProblems(readyTemplate()); len(got) != 0 {
		t.Fatalf("default template should publish, got %v", got)
	}
}

func TestPublishProblemsRequireClientSignatures(t *testing.T) {
	tm := readyTemplate()
	tm.ClientCount = 2
	got := PublishProblems(tm)
	if !containsProblem(got, "Client 2 needs a signature block.") {
		t.Fatalf("expected client 2 signature problem, got %v", got)
	}
}

func TestPublishProblemsRejectClientBeyondCount(t *testing.T) {
	tm := readyTemplate()
	tm.Fields = append(tm.Fields, store.Field{ID: "c2sig", Type: "signature", Label: "Second signature", Party: "client:2"})
	got := PublishProblems(tm)
	if !containsProblem(got, "Client 2") {
		t.Fatalf("expected client beyond count, got %v", got)
	}
}

func TestPublishProblemsNeedBusinessSignatureEvenWithAutoSign(t *testing.T) {
	tm := readyTemplate()
	tm.Fields = tm.Fields[:2]
	tm.AutoSign = true
	got := PublishProblems(tm)
	if !containsProblem(got, "Business signature") {
		t.Fatalf("expected business signature problem, got %v", got)
	}
	tm.AutoSign = false
	got = PublishProblems(tm)
	if !containsProblem(got, "Business signature") {
		t.Fatalf("expected business signature problem with Auto-Sign off, got %v", got)
	}
	tm.Fields = append(tm.Fields, store.Field{ID: "co_sig", Type: "signature", Label: "Business Signature", Party: "company"})
	if got := PublishProblems(tm); len(got) != 0 {
		t.Fatalf("company signature block should satisfy business signing, got %v", got)
	}
}

func TestPublishProblemsEmptyDocumentAndChoices(t *testing.T) {
	tm := readyTemplate()
	tm.BodyHTML = "<p>  </p>"
	tm.Fields = append(tm.Fields, store.Field{ID: "pick", Type: "dropdown", Label: "Pick one", Party: "client"})
	got := PublishProblems(tm)
	if !containsProblem(got, "document is empty") {
		t.Fatalf("expected empty document, got %v", got)
	}
	if !containsProblem(got, "Pick one needs at least one choice.") {
		t.Fatalf("expected dropdown choices, got %v", got)
	}
}

func TestLegacyTemplateStaysPublished(t *testing.T) {
	tm := readyTemplate()
	if !tm.IsPublished() {
		t.Fatal("a template with no publish state must stay published")
	}
	view, err := TemplateForPackage(tm)
	if err != nil {
		t.Fatal(err)
	}
	if view.BodyHTML != tm.BodyHTML {
		t.Fatal("legacy package content changed")
	}
}

func TestDraftCannotBeUsedForPackage(t *testing.T) {
	tm := readyTemplate()
	tm.PublishState = "draft"
	if _, err := TemplateForPackage(tm); err == nil {
		t.Fatal("draft template should not be used for a package")
	}
}

func TestPublishedTemplateUsesCurrentContent(t *testing.T) {
	tm := readyTemplate()
	tm.PublishState = "published"
	view, err := TemplateForPackage(tm)
	if err != nil {
		t.Fatal(err)
	}
	if view.BodyHTML != tm.BodyHTML {
		t.Fatal("published package content should be the template itself")
	}
}

func containsProblem(list []string, part string) bool {
	for _, s := range list {
		if strings.Contains(s, part) {
			return true
		}
	}
	return false
}
