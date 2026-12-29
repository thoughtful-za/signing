package store

import (
	"context"
	"testing"
)

func TestContactNames(t *testing.T) {
	ctx := context.Background()
	for name, st := range map[string]Store{"memory": NewMemory(), "dynamo": NewFakeDynamo()} {
		t.Run(name, func(t *testing.T) {
			must := func(err error) {
				t.Helper()
				if err != nil {
					t.Fatal(err)
				}
			}
			must(st.PutUser(ctx, User{ID: "u1", Email: "eric@example.com", FullName: "Eric Yin", Phone: "+27766666699", PhoneVerified: true}))
			must(st.PutUser(ctx, User{ID: "u2", Email: "b@example.com", Phone: "+27820000002"}))
			must(st.PutMember(ctx, Member{BusinessID: "b", UserID: "u2", Name: "Member Two", Status: MemberActive}))
			must(st.PutClient(ctx, Client{ID: "c1", BusinessID: "b", DisplayName: "Client Name", Phone: "076 666 6699"}))
			must(st.PutClient(ctx, Client{ID: "c2", BusinessID: "b", DisplayName: "Acme", Contacts: []ClientContact{{Name: "Lerato Dube", Phone: "+27820000003"}}}))
			must(st.PutClient(ctx, Client{ID: "c3", BusinessID: "b", DisplayName: "+27820000004", Phone: "+27820000004"}))
			must(st.PutPackage(ctx, Package{ID: "p1", BusinessID: "b", Clients: []PackageClient{
				{Index: 1, Name: "Package Signer", Phone: "+27820000004"},
				{Index: 2, Name: "Removed Client", Phone: "+27820000005"},
			}}))
			phones := []string{"+27766666699", "+27820000002", "+27820000003", "+27820000004", "+27820000006"}
			got, err := st.(ContactNameStore).ContactNames(ctx, phones)
			must(err)
			want := map[string]string{
				"+27766666699": "Eric Yin",
				"+27820000002": "Member Two",
				"+27820000003": "Lerato Dube",
				"+27820000004": "Package Signer",
			}
			if len(got) != len(want) {
				t.Fatalf("got %v", got)
			}
			for k, v := range want {
				if got[k] != v {
					t.Errorf("%s: got %q want %q", k, got[k], v)
				}
			}
		})
	}
}
