package clients

import (
	"strings"
	"testing"

	"github.com/thoughtful-za/signing/internal/store"
)

func TestTidySummariesReadNaturally(t *testing.T) {
	cases := map[string]string{
		tidyFormatSummary("Zanele Khumalo", []string{"Phone changed from 0824445555 to +27 82 444 5555"}):                                                        "Zanele Khumalo: Phone changed from 0824445555 to +27 82 444 5555",
		tidyFormatSummary("Zanele Khumalo", []string{"Phone changed from 0824445555 to +27 82 444 5555", "Email changed from Z@Example.Test to z@example.test"}): "Zanele Khumalo: Phone changed from 0824445555 to +27 82 444 5555 and Email changed from Z@Example.Test to z@example.test",
		tidyFormatSummary("Zanele Khumalo", []string{"Name changed from zanele khumalo to Zanele Khumalo"}):                                                      "Name changed from zanele khumalo to Zanele Khumalo",
		tidyMergeSummary("Sipho Nkosi", "Sipho Nkosi", "Same phone number"):                                                                                      "Combined two records for Sipho Nkosi because they have the same phone number",
		tidyMergeSummary("S. Nkosi", "Sipho Nkosi", "Same email address"):                                                                                        "Combined S. Nkosi into Sipho Nkosi because they have the same email address",
		tidyFlagSummary("John Smith", "john smith"):                                                                                                              "Flagged two records named John Smith for review",
		tidyFlagSummary("Thandi Moyo", "Bheki Zulu"):                                                                                                             "Flagged Thandi Moyo and Bheki Zulu for review",
	}
	for got, want := range cases {
		if got != want {
			t.Errorf("got %q, want %q", got, want)
		}
		if strings.Contains(got, "->") || strings.Contains(got, "\"") || strings.Contains(got, "\u2014") {
			t.Errorf("summary %q has an arrow, quotes or an em dash", got)
		}
	}

	// Summaries saved by earlier runs are rewritten when the report is shown.
	old := store.ClientTidyItem{Kind: "format", ClientName: "Zanele Khumalo",
		Summary: "Formatted Zanele Khumalo: phone \"0824445555\" -> \"+27 82 444 5555\"",
		Before:  &store.ClientTidySnapshot{DisplayName: "Zanele Khumalo", Phone: "0824445555"},
		After:   &store.ClientTidySnapshot{DisplayName: "Zanele Khumalo", Phone: "+27 82 444 5555"}}
	if got := naturalTidySummary(old); got != "Zanele Khumalo: Phone changed from 0824445555 to +27 82 444 5555" {
		t.Errorf("old format summary rewritten to %q", got)
	}
	oldMerge := store.ClientTidyItem{Kind: "merged", ClientName: "Sipho Nkosi", SourceName: "Sipho Nkosi", Reason: "Same phone number", Summary: "Combined Sipho Nkosi into Sipho Nkosi (same phone number)"}
	if got := naturalTidySummary(oldMerge); got != "Combined two records for Sipho Nkosi because they have the same phone number" {
		t.Errorf("old merge summary rewritten to %q", got)
	}
	red := store.ClientTidyItem{Kind: "merged", Redacted: true, ClientName: "(removed)", SourceName: "(removed)", Summary: "Combined client records; one was later removed under POPIA"}
	if got := naturalTidySummary(red); got != red.Summary {
		t.Errorf("redacted summary changed to %q", got)
	}
}
