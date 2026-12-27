package clients_test

import (
	"context"
	"testing"

	"github.com/thoughtful-za/signing/internal/clients"
	"github.com/thoughtful-za/signing/internal/store"
)

func TestStorePhone(t *testing.T) {
	cases := map[string]string{
		"082 111 2222":     "+27 82 111 2222",
		"0821112222":       "+27 82 111 2222",
		"+27821112222":     "+27 82 111 2222",
		"27 82 111 2222":   "+27 82 111 2222",
		"0027 82 111 2222": "+27 82 111 2222",
		"+44 20 7946 0958": "+442079460958",
		"12345":            "12345",
		"call me":          "call me",
		"":                 "",
	}
	for in, want := range cases {
		if got := clients.StorePhone(in); got != want {
			t.Errorf("StorePhone(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestClientPhonesStoredAndReadAsInternational(t *testing.T) {
	ctx := context.Background()
	st := store.NewMemory()
	svc := newTestService(st, nil)
	admin := makeMember("bizPh", "uA", "Alice Admin", store.RoleAdmin)

	c, err := svc.Create(ctx, admin, clients.CreateInput{DisplayName: "Sipho Nkosi", Phone: "083 777 8888"})
	if err != nil {
		t.Fatal(err)
	}
	if c.Phone != "+27 83 777 8888" {
		t.Fatalf("create should store +27 form, got %q", c.Phone)
	}

	// An older record saved in local form reads as +27 without a migration.
	old, _ := st.GetClient(ctx, "bizPh", c.ID)
	old.Phone = "0837778888"
	old.PhoneNormalized = "+27837778888"
	if ok, err := st.CompareAndSwapClient(ctx, old, old.Rev, true); err != nil || !ok {
		t.Fatalf("seed old record: %v %v", ok, err)
	}
	detail, err := svc.Get(ctx, admin, c.ID)
	if err != nil {
		t.Fatal(err)
	}
	if detail.Client.Phone != "+27 83 777 8888" {
		t.Fatalf("old record should read as +27, got %q", detail.Client.Phone)
	}
	for _, q := range []string{"0837778888", "083 777 8888", "+27 83 777 8888"} {
		res, err := svc.List(ctx, admin, clients.ListQuery{Q: q, Limit: 10})
		if err != nil {
			t.Fatal(err)
		}
		if len(res.Clients) != 1 {
			t.Fatalf("search %q found %d clients", q, len(res.Clients))
		}
	}
	notes := "checked"
	if _, err := svc.Update(ctx, admin, c.ID, clients.UpdateInput{Notes: &notes}); err != nil {
		t.Fatal(err)
	}
	stored, _ := st.GetClient(ctx, "bizPh", c.ID)
	if stored.Phone != "+27 83 777 8888" {
		t.Fatalf("next write should store +27 form, got %q", stored.Phone)
	}
}
