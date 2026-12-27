package clients_test

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/thoughtful-za/signing/internal/clients"
	"github.com/thoughtful-za/signing/internal/store"
)

func TestClientsAIOffByDefaultAndBlocksProcessing(t *testing.T) {
	ctx := context.Background()
	st := store.NewMemory()
	aiCalls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		aiCalls++
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"candidates":[{"content":{"parts":[{"text":"{\"matches\":[\"C1\"],\"summary\":\"ok\"}"}]}}]}`))
	}))
	defer srv.Close()
	ai := clients.NewAIService(clients.AIConfig{
		APIKey: "test-key", Model: "gemini-2.5-flash", BaseURL: srv.URL, DailyBudgetUSD: 1,
	}, st)
	svc := newTestService(st, ai)
	admin := makeMember("bizOff", "uAdmin", "Alice Admin", store.RoleAdmin)
	clerk := makeMember("bizOff", "uClerk", "Cleo Clerk", store.RoleClerk)

	view, err := svc.GetClientsAIConsent(ctx, admin)
	if err != nil {
		t.Fatal(err)
	}
	if view.Enabled || view.Decided {
		t.Fatalf("expected off and undecided by default, got %+v", view)
	}

	_, _ = svc.Create(ctx, admin, clients.CreateInput{DisplayName: "Thabo Mokoena", Email: "thabo@example.test"})

	res, err := svc.List(ctx, admin, clients.ListQuery{Q: "unmatched query", UseAI: true})
	if err != nil {
		t.Fatal(err)
	}
	if res.AIStatus != "opt_in_required" || aiCalls != 0 {
		t.Fatalf("AI search must stay blocked while off: status=%q calls=%d msg=%q", res.AIStatus, aiCalls, res.AIMessage)
	}

	sugs, err := svc.Suggestions(ctx, admin, true)
	if err != nil {
		t.Fatal(err)
	}
	if sugs.AIStatus != "opt_in_required" || aiCalls != 0 {
		t.Fatalf("AI suggestions must stay blocked while off: %+v calls=%d", sugs, aiCalls)
	}

	rep, err := svc.GetWeeklyTidyReport(ctx, admin)
	if err != nil {
		t.Fatal(err)
	}
	if rep.Status != "off" || aiCalls != 0 || rep.JustRan {
		t.Fatalf("weekly tidy must not run while off: %+v calls=%d", rep, aiCalls)
	}

	org, err := svc.Organize(ctx, admin)
	if err != nil {
		t.Fatal(err)
	}
	if org.Enabled || org.Summary.People != 0 {
		t.Fatalf("organize must stay empty while off: %+v", org)
	}

	clerkView, err := svc.GetClientsAIConsent(ctx, clerk)
	if err != nil {
		t.Fatal(err)
	}
	if clerkView.CanChange {
		t.Fatal("clerk must not be able to change the setting")
	}
	if _, err := svc.SetClientsAIConsent(ctx, clerk, true, true); !errors.Is(err, clients.ErrForbidden) {
		t.Fatalf("clerk enable must be forbidden, got %v", err)
	}
}

func TestClientsAIAdminConsentAuditAndStop(t *testing.T) {
	ctx := context.Background()
	st := store.NewMemory()
	aiCalls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		aiCalls++
		body, _ := io.ReadAll(r.Body)
		if strings.Contains(string(body), "Other Business Secret") {
			t.Errorf("Gemini payload used another business's client data: %s", body)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"candidates":[{"content":{"parts":[{"text":"{\"formats\":[],\"duplicates\":[]}"}]}}]}`))
	}))
	defer srv.Close()
	ai := clients.NewAIService(clients.AIConfig{
		APIKey: "test-key", Model: "gemini-2.5-flash", BaseURL: srv.URL, DailyBudgetUSD: 1,
		InputUSDPerM: 0.30, OutputUSDPerM: 2.50,
	}, st)
	now := time.Date(2026, 12, 27, 10, 0, 0, 0, time.UTC)
	svc := newTestService(st, ai)
	svc.Now = func() time.Time { return now }

	adminA := makeMember("bizA", "uA", "Alice Admin", store.RoleAdmin)
	adminB := makeMember("bizB", "uB", "Bongani Admin", store.RoleAdmin)
	mgrA := makeMember("bizA", "uM", "Mpho Manager", store.RoleManager)

	if _, err := svc.SetClientsAIConsent(ctx, mgrA, true, true); !errors.Is(err, clients.ErrForbidden) {
		t.Fatalf("manager must not enable AI organizing, got %v", err)
	}
	if _, err := svc.SetClientsAIConsent(ctx, adminA, true, false); !errors.Is(err, clients.ErrBadInput) {
		t.Fatalf("enable without permission confirmation must fail, got %v", err)
	}

	on, err := svc.SetClientsAIConsent(ctx, adminA, true, true)
	if err != nil || !on.Enabled || !on.Decided {
		t.Fatalf("admin enable: %+v %v", on, err)
	}
	hist, err := st.ListClientHistory(ctx, "bizA", store.ClientsAIHistoryID, 10)
	if err != nil || len(hist) == 0 || hist[0].Action != "clients_ai_on" || hist[0].ActorName != "Alice Admin" {
		t.Fatalf("audit missing enable: %+v %v", hist, err)
	}

	_, _ = svc.Create(ctx, adminA, clients.CreateInput{DisplayName: "zanele khumalo", Phone: "0824445555", Email: "Zanele@Example.CO.ZA"})
	_, _ = svc.Create(ctx, adminB, clients.CreateInput{DisplayName: "Other Business Secret", Email: "secret-b@example.test"})

	rep, err := svc.GetWeeklyTidyReport(ctx, adminA)
	if err != nil {
		t.Fatal(err)
	}
	if !rep.JustRan || aiCalls == 0 {
		t.Fatalf("weekly tidy should run after opt-in: %+v calls=%d", rep, aiCalls)
	}

	org, err := svc.Organize(ctx, adminA)
	if err != nil {
		t.Fatal(err)
	}
	if !org.Enabled || org.Summary.People < 1 {
		t.Fatalf("organize summary missing: %+v", org)
	}
	for _, c := range org.Comparisons {
		if strings.Contains(c.ClientName, "Other Business Secret") || strings.Contains(c.OtherName, "Other Business Secret") {
			t.Fatalf("compare used another business: %+v", c)
		}
	}

	off, err := svc.SetClientsAIConsent(ctx, adminA, false, false)
	if err != nil || off.Enabled {
		t.Fatalf("admin disable: %+v %v", off, err)
	}
	hist, _ = st.ListClientHistory(ctx, "bizA", store.ClientsAIHistoryID, 10)
	foundOff := false
	for _, h := range hist {
		if h.Action == "clients_ai_off" && h.ActorName == "Alice Admin" {
			foundOff = true
		}
	}
	if !foundOff {
		t.Fatalf("audit missing disable: %+v", hist)
	}

	before := aiCalls
	repOff, err := svc.GetWeeklyTidyReport(ctx, adminA)
	if err != nil {
		t.Fatal(err)
	}
	if repOff.Status != "off" || aiCalls != before {
		t.Fatalf("turning off must stop further tidy AI: %+v calls %d -> %d", repOff, before, aiCalls)
	}

	// Undo of a past tidy change still works after opt-out.
	var changeID string
	for _, it := range rep.Items {
		if it.Kind == "format" {
			changeID = it.ID
			break
		}
	}
	if changeID != "" {
		if _, err := svc.UndoTidyChange(ctx, adminA, changeID); err != nil {
			t.Fatalf("undo after opt-out: %v", err)
		}
	}

	bView, err := svc.GetClientsAIConsent(ctx, adminB)
	if err != nil {
		t.Fatal(err)
	}
	if bView.Enabled || bView.Decided {
		t.Fatalf("business B must stay off when A opts in: %+v", bView)
	}
}

func TestClientsAIAutofillUsesOnlySameBusinessRecords(t *testing.T) {
	ctx := context.Background()
	st := store.NewMemory()
	svc := newTestService(st, nil)
	adminA := makeMember("bizA", "uA", "Alice Admin", store.RoleAdmin)
	adminB := makeMember("bizB", "uB", "Bongani Admin", store.RoleAdmin)
	enableClientsAI(t, st, "bizA")

	_, _ = svc.Create(ctx, adminA, clients.CreateInput{
		DisplayName: "Lerato Molefe", Phone: "082 111 2222", Email: "lerato@example.test",
	})
	missing, _ := svc.Create(ctx, adminA, clients.CreateInput{
		DisplayName: "Lerato Molefe", Phone: "082 111 2222",
	})
	_, _ = svc.Create(ctx, adminB, clients.CreateInput{
		DisplayName: "Lerato Molefe", Phone: "082 111 2222", Email: "other-biz@example.test", CompanyName: "Other Co",
	})

	org, err := svc.Organize(ctx, adminA)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, fill := range org.Autofill {
		if fill.ClientID == missing.ID && fill.Field == "email" {
			found = true
			if fill.ProposedValue != "lerato@example.test" {
				t.Fatalf("autofill invented or used another business: %+v", fill)
			}
		}
		if fill.ProposedValue == "other-biz@example.test" || fill.ProposedValue == "Other Co" {
			t.Fatalf("autofill used another business: %+v", fill)
		}
	}
	if !found {
		t.Fatalf("expected same-business email autofill, got %+v", org.Autofill)
	}
}

func TestClientsAIAutofillSkipsDifferentPeopleWithSameName(t *testing.T) {
	ctx := context.Background()
	st := store.NewMemory()
	svc := newTestService(st, nil)
	admin := makeMember("bizSame", "uA", "Alice Admin", store.RoleAdmin)
	enableClientsAI(t, st, "bizSame")

	// Same name and phone, but different emails: may be two people.
	_, _ = svc.Create(ctx, admin, clients.CreateInput{
		DisplayName: "Sipho Dlamini", Phone: "083 555 0000", Email: "sipho.one@example.test", CompanyName: "One Co",
	})
	conflict, _ := svc.Create(ctx, admin, clients.CreateInput{
		DisplayName: "Sipho Dlamini", Phone: "083 555 0000", Email: "sipho.two@example.test",
	})
	// Same name and email, but the matching records disagree on the phone.
	_, _ = svc.Create(ctx, admin, clients.CreateInput{
		DisplayName: "Naledi Khumalo", Email: "naledi@example.test", Phone: "071 000 0001",
	})
	_, _ = svc.Create(ctx, admin, clients.CreateInput{
		DisplayName: "Naledi Khumalo", Email: "naledi@example.test", Phone: "071 000 0002",
	})
	noPhone, _ := svc.Create(ctx, admin, clients.CreateInput{
		DisplayName: "Naledi Khumalo", Email: "naledi@example.test",
	})

	org, err := svc.Organize(ctx, admin)
	if err != nil {
		t.Fatal(err)
	}
	for _, fill := range org.Autofill {
		if fill.ClientID == conflict.ID {
			t.Fatalf("copied a detail onto a record with a different email: %+v", fill)
		}
		if fill.ClientID == noPhone.ID && fill.Field == "phone" {
			t.Fatalf("copied a phone when matching records disagree: %+v", fill)
		}
	}
}

func TestOrganizeAppliesFormattingOnlyChanges(t *testing.T) {
	ctx := context.Background()
	st := store.NewMemory()
	svc := newTestService(st, nil)
	admin := makeMember("bizFmt", "uA", "Alice Admin", store.RoleAdmin)
	c, _ := svc.Create(ctx, admin, clients.CreateInput{DisplayName: "lerato  molefe", Phone: "082 111 2222", Email: "Lerato@Example.Test"})

	// Off: nothing changes and the formatting suggestion is still listed.
	if _, err := svc.Organize(ctx, admin); err != nil {
		t.Fatal(err)
	}
	got, _ := st.GetClient(ctx, "bizFmt", c.ID)
	if got.Phone != "+27 82 111 2222" {
		t.Fatalf("client phone should be stored in +27 form: %q", got.Phone)
	}
	if got.Email != "Lerato@Example.Test" {
		t.Fatalf("email formatting ran while organizing is off: %q", got.Email)
	}

	enableClientsAI(t, st, "bizFmt")
	if _, err := svc.Organize(ctx, admin); err != nil {
		t.Fatal(err)
	}
	got, _ = st.GetClient(ctx, "bizFmt", c.ID)
	if got.Phone != "+27 82 111 2222" || got.Email != "lerato@example.test" {
		t.Fatalf("expected formatted phone and email, got %q %q", got.Phone, got.Email)
	}
	sugs, err := svc.Suggestions(ctx, admin, false)
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range sugs.Suggestions {
		if s.Kind == "tidy_phone" || s.Kind == "tidy_email" || s.Kind == "tidy_name" {
			t.Fatalf("formatting suggestion still listed while organizing is on: %+v", s)
		}
	}
	rep, exists, _ := st.GetClientTidyReport(ctx, "bizFmt")
	if !exists {
		t.Fatal("expected tidy report with undoable formatting")
	}
	var changeID string
	for _, it := range rep.Items {
		if it.Kind == "format" && it.ClientID == c.ID && !it.Pending {
			changeID = it.ID
		}
	}
	if changeID == "" {
		t.Fatalf("expected undoable format item, got %+v", rep.Items)
	}
	if _, err := svc.UndoTidyChange(ctx, admin, changeID); err != nil {
		t.Fatalf("undo: %v", err)
	}
	if _, err := svc.Organize(ctx, admin); err != nil {
		t.Fatal(err)
	}
	got, _ = st.GetClient(ctx, "bizFmt", c.ID)
	if got.Phone == "+27 82 111 2222" && got.Email == "lerato@example.test" {
		t.Fatalf("undone formatting was applied again: %+v", got)
	}
}

func TestPackageKeepsItsOwnCopyOfClientDetails(t *testing.T) {
	ctx := context.Background()
	st := store.NewMemory()
	svc := newTestService(st, nil)
	admin := makeMember("bizPkg", "uA", "Alice Admin", store.RoleAdmin)
	c, _ := svc.Create(ctx, admin, clients.CreateInput{DisplayName: "Sipho Nkosi", Phone: "083 777 8888", Email: "sipho@example.test"})
	pkg := store.Package{
		ID: "pkg1", BusinessID: "bizPkg", Name: "Service agreement", Status: store.PkgSent,
		ClientID: c.ID, ClientName: "Sipho Nkosi", ClientPhone: "083 777 8888", ClientEmail: "sipho@example.test",
		Fields: map[string]store.FieldValue{"ph": {Value: "083 777 8888"}},
	}
	if err := st.PutPackage(ctx, pkg); err != nil {
		t.Fatal(err)
	}
	enableClientsAI(t, st, "bizPkg")
	if _, err := svc.Organize(ctx, admin); err != nil {
		t.Fatal(err)
	}
	newPhone := "+27 83 000 1111"
	newName := "Sipho Nkosi Jr"
	if _, err := svc.Update(ctx, admin, c.ID, clients.UpdateInput{Phone: &newPhone, DisplayName: &newName}); err != nil {
		t.Fatal(err)
	}
	after, _ := st.GetPackage(ctx, "bizPkg", "pkg1")
	if after.ClientPhone != "083 777 8888" || after.ClientName != "Sipho Nkosi" || after.Fields["ph"].Value != "083 777 8888" {
		t.Fatalf("package changed after client edit: %+v", after)
	}
}
