package store

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func TestFeatureRequestsMirroredToAskLogSnapshot(t *testing.T) {
	m := NewMemory()
	ctx := context.Background()
	now := time.Date(2026, 12, 27, 10, 0, 0, 0, time.UTC)
	for _, c := range []struct{ surface, sum string }{
		{"public-answers", "Integrate with Xero and email me at me@example.co.za"},
		{"template-helper", "Fax document"},
		{"clients-ai", "Export clients to Excel"},
		{"template-helper", "Fax document"},
	} {
		if err := m.RecordFeatureRequest(ctx, c.surface, c.sum, now); err != nil {
			t.Fatal(err)
		}
	}
	if err := m.RecordFeatureRequest(ctx, "template-helper", "   ", now); err != nil {
		t.Fatal(err)
	}
	b, err := m.GetBlob(ctx, FeatureLogKey)
	if err != nil {
		t.Fatalf("snapshot missing: %v", err)
	}
	var snap FeatureLogSnapshot
	if err := json.Unmarshal(b.Bytes, &snap); err != nil {
		t.Fatal(err)
	}
	if len(snap.Requests) != 3 {
		t.Fatalf("want 3 grouped requests, got %d: %s", len(snap.Requests), b.Bytes)
	}
	if strings.Contains(string(b.Bytes), "@") {
		t.Fatalf("personal data in snapshot: %s", b.Bytes)
	}
	for _, r := range snap.Requests {
		if r.Summary == "Fax document" && r.Count != 2 {
			t.Fatalf("fax count %d", r.Count)
		}
	}
	if !strings.HasPrefix(FeatureLogKey, "ask-log/feature-requests/") {
		t.Fatal(FeatureLogKey)
	}
}
