package store

import (
	"encoding/json"
	"testing"
	"time"
)

func TestDynamoRecordRoundTrip(t *testing.T) {
	u := User{ID: "u1", Email: "thandi@example.co.za", FullName: "Thandi Mokoena", Phone: "+27717772233"}
	data, err := encode(u)
	if err != nil {
		t.Fatal(err)
	}
	var got User
	if err := json.Unmarshal([]byte(data), &got); err != nil {
		t.Fatal(err)
	}
	if got.Phone != "+27717772233" {
		t.Fatalf("phone %s", got.Phone)
	}
	p := Package{ID: "p1", BusinessID: "b1", ShortCode: "k7m9p2x4q8r3", Status: PkgSent, CreatedAt: time.Now().UTC()}
	data, err = encode(p)
	if err != nil {
		t.Fatal(err)
	}
	var pg Package
	if err := json.Unmarshal([]byte(data), &pg); err != nil {
		t.Fatal(err)
	}
	if pg.ShortCode != "k7m9p2x4q8r3" {
		t.Fatal(pg.ShortCode)
	}
}

func TestMemoryAuditAppendOnly(t *testing.T) {
	m := NewMemory()
	ev := AuditEvent{ID: "e1", PackageID: "p1", Action: "viewed", Name: "Thandi Mokoena"}
	if err := m.AppendAudit(t.Context(), ev); err != nil {
		t.Fatal(err)
	}
	if err := m.AppendAudit(t.Context(), ev); err == nil {
		t.Fatal("expected immutable audit")
	}
	list, err := m.ListAudit(t.Context(), "p1")
	if err != nil || len(list) != 1 || list[0].Name != "Thandi Mokoena" {
		t.Fatalf("%v %v", list, err)
	}
}
