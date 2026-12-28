package packages

import (
	"testing"
	"time"

	"github.com/thoughtful-za/signing/internal/pdf"
	"github.com/thoughtful-za/signing/internal/store"
)

func TestSigningDayUsesBusinessZoneOrSAST(t *testing.T) {
	// 22:30 UTC on 1 Jan is already 2 Jan in Johannesburg.
	at := time.Date(2026, 1, 1, 22, 30, 0, 0, time.UTC)
	if got := signingDayString("", at); got != "2026-01-02" {
		t.Fatalf("SAST day = %s", got)
	}
	if got := signingDayString("America/New_York", at); got != "2026-01-01" {
		t.Fatalf("New York day = %s", got)
	}
	if got := signingDayString("Not/AZone", at); got != "2026-01-02" {
		t.Fatalf("bad zone should fall back to SAST, got %s", got)
	}
}

func TestCompanySigningDayOnlyBusinessDateBlocks(t *testing.T) {
	p := store.Package{Fields: map[string]store.FieldValue{
		"client_day": {Value: "2026-01-01", FilledBy: "system"},
	}}
	snap := store.PackageSnapshot{Documents: []store.DocumentSnapshot{{
		Fields: []store.Field{
			{ID: "client_day", Type: "date", Party: "client", AutoFillSigningDate: true},
			{ID: "biz_day", Type: "date", Party: "company", AutoFillSigningDate: true},
			{ID: "biz_plain", Type: "date", Party: "company"},
		},
	}}}
	fillCompanySigningDays(&p, snap, "2026-01-03")
	if p.Fields["client_day"].Value != "2026-01-01" {
		t.Fatalf("client signing day changed: %s", p.Fields["client_day"].Value)
	}
	if p.Fields["biz_day"].Value != "2026-01-03" {
		t.Fatalf("business signing day = %s", p.Fields["biz_day"].Value)
	}
	if _, ok := p.Fields["biz_plain"]; ok {
		t.Fatal("plain business date should stay empty")
	}
}

func TestSigningDayAndIndentSkipOlderPackages(t *testing.T) {
	if pdf.IndentFor(4) || pdf.IndentFor(0) {
		t.Fatal("packages sent before renderer 5 must keep the old behaviour")
	}
	if !pdf.IndentFor(5) || pdf.CurrentRendererVersion < 5 {
		t.Fatal("new packages should use signing day and indent")
	}
}
