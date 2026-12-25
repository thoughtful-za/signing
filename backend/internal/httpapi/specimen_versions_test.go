package httpapi

import (
	"context"
	"strconv"
	"sync"
	"time"

	"github.com/thoughtful-za/signing/internal/store"
	"testing"
)

func specimenHistory(t *testing.T, h *harness, bizID string) []map[string]any {
	t.Helper()
	st, body, _ := h.do("GET", "/api/v1/businesses/"+bizID+"/specimen/history", nil)
	if st != 200 {
		t.Fatalf("history %d %v", st, body)
	}
	var out []map[string]any
	for _, v := range body["versions"].([]any) {
		out = append(out, v.(map[string]any))
	}
	return out
}

func saveSig(t *testing.T, h *harness, bizID string, seed int) {
	t.Helper()
	if st, b, _ := h.do("POST", "/api/v1/businesses/"+bizID+"/specimen", map[string]any{"method": "draw", "part": "signature", "signaturePng": markPNG(t, 120, 40, seed)}); st != 200 {
		t.Fatalf("save signature %d %v", st, b)
	}
}

// Swap back used to add a second row with the same number, and the next save
// used ActiveVersion+1, so after swapping back to an older version the next
// save reused a number that already belonged to a different image.
func TestSpecimenVersionNumbersNeverRepeatAfterSwapBack(t *testing.T) {
	h, bizID := specimenAdmin(t)
	saveSig(t, h, bizID, 3) // v1
	saveSig(t, h, bizID, 4) // v2
	saveSig(t, h, bizID, 5) // v3
	if st, b, _ := h.do("POST", "/api/v1/businesses/"+bizID+"/specimen/swap", map[string]any{"version": 1}); st != 200 {
		t.Fatalf("swap %d %v", st, b)
	}
	saveSig(t, h, bizID, 6) // must not become v2 again
	rows := specimenHistory(t, h, bizID)
	seen := map[int]int{}
	for _, r := range rows {
		seen[int(r["version"].(float64))]++
	}
	for n, c := range seen {
		if c > 1 {
			t.Errorf("version v%d appears %d times in history", n, c)
		}
	}
	me := h.memberID(bizID, "thandi@example.co.za")
	vers, _ := h.store.ListSpecimenVersions(context.Background(), bizID, me)
	if len(vers) != 5 {
		t.Errorf("expected 5 history rows (3 saves, swap, save), got %d", len(vers))
	}
	var swap *store.SpecimenVersion
	for i := range vers {
		if vers[i].Action == "swap" {
			swap = &vers[i]
		}
	}
	if swap == nil || swap.Version != 4 || swap.RestoredVersion != 1 {
		t.Errorf("swap should be its own v4 that restored v1, got %+v", swap)
	}
	cur := currentSpecimen(t, h, bizID)
	if int(cur["activeVersion"].(float64)) != 5 {
		t.Errorf("after v1,v2,v3, swap to v1, save: active version should be 5, got %v", cur["activeVersion"])
	}
}

// Swap back and forth, then save: every row gets its own number, the swap is
// labelled with the version it restored, and a swap can target an exact row.
func TestSpecimenSwapGetsItsOwnNumberAndConcurrentSaveIsKept(t *testing.T) {
	h, bizID := specimenAdmin(t)
	saveSig(t, h, bizID, 3)
	saveSig(t, h, bizID, 4)
	if st, b, _ := h.do("POST", "/api/v1/businesses/"+bizID+"/specimen/swap", map[string]any{"version": 1}); st != 200 {
		t.Fatalf("swap %d %v", st, b)
	}
	if st, b, _ := h.do("POST", "/api/v1/businesses/"+bizID+"/specimen/swap", map[string]any{"version": 2}); st != 200 {
		t.Fatalf("swap %d %v", st, b)
	}
	rows := specimenHistory(t, h, bizID)
	labels := map[int]string{}
	for _, r := range rows {
		if r["action"] == "swap" {
			labels[int(r["version"].(float64))] = "restored " + jsonNumber(r["restoredVersion"])
		}
	}
	if labels[3] != "restored 1" || labels[4] != "restored 2" {
		t.Fatalf("swap rows should be v3 restored 1 and v4 restored 2: %v", labels)
	}
	// A swap row itself cannot be chosen as a target by number? It can be
	// swapped to only through its capture. Swapping to the swap's restored
	// capture works and gets v5.
	if st, b, _ := h.do("POST", "/api/v1/businesses/"+bizID+"/specimen/swap", map[string]any{"version": 1}); st != 200 {
		t.Fatalf("swap %d %v", st, b)
	}
	cur := currentSpecimen(t, h, bizID)
	if int(cur["activeVersion"].(float64)) != 5 {
		t.Fatalf("expected active v5, got %v", cur["activeVersion"])
	}

	// Concurrent saves and swaps never share a number.
	var wg sync.WaitGroup
	for i := 0; i < 6; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			if i%2 == 0 {
				h.do("POST", "/api/v1/businesses/"+bizID+"/specimen", map[string]any{"method": "draw", "part": "signature", "signaturePng": markPNG(t, 120, 40, 7+i)})
			} else {
				h.do("POST", "/api/v1/businesses/"+bizID+"/specimen/swap", map[string]any{"version": 2})
			}
		}(i)
	}
	wg.Wait()
	me := h.memberID(bizID, "thandi@example.co.za")
	vers, _ := h.store.ListSpecimenVersions(context.Background(), bizID, me)
	seen := map[int]bool{}
	for _, v := range vers {
		if seen[v.Version] {
			t.Errorf("version v%d used twice", v.Version)
		}
		seen[v.Version] = true
	}
}

func jsonNumber(v any) string {
	if f, ok := v.(float64); ok {
		return strconv.Itoa(int(f))
	}
	return "?"
}

// Older clashing history: swapping by number alone is refused when the rows
// differ, and createdAt picks the exact row.
func TestSwapOnOldClashingNumberNeedsTheExactRow(t *testing.T) {
	h, bizID := specimenAdmin(t)
	me := h.memberID(bizID, "thandi@example.co.za")
	ctx := context.Background()
	saveSig(t, h, bizID, 3)
	saveSig(t, h, bizID, 4)
	vers, _ := h.store.ListSpecimenVersions(ctx, bizID, me)
	var v1, v2 store.SpecimenVersion
	for _, v := range vers {
		if v.Version == 1 {
			v1 = v
		}
		if v.Version == 2 {
			v2 = v
		}
	}
	// Simulate the old behaviour directly in storage: a swap row stored as v1,
	// then a save stored as v2 again with v1's images? Use different images.
	old := time.Now().UTC()
	_ = h.store.PutSpecimenVersion(ctx, store.SpecimenVersion{BusinessID: bizID, UserID: me, Version: 1, SignatureKey: v1.SignatureKey, InitialsKey: v1.InitialsKey, Action: "swap", CreatedAt: old.Add(time.Second)})
	_ = h.store.PutSpecimenVersion(ctx, store.SpecimenVersion{BusinessID: bizID, UserID: me, Version: 2, SignatureKey: v1.SignatureKey, InitialsKey: v2.InitialsKey, Action: "capture_initials", CreatedAt: old.Add(2 * time.Second)})
	if st, b, _ := h.do("POST", "/api/v1/businesses/"+bizID+"/specimen/swap", map[string]any{"version": 2}); st != 400 {
		t.Fatalf("ambiguous swap should be refused, got %d %v", st, b)
	}
	if st, b, _ := h.do("POST", "/api/v1/businesses/"+bizID+"/specimen/swap", map[string]any{"version": 2, "createdAt": v2.CreatedAt.Format(time.RFC3339Nano)}); st != 200 {
		t.Fatalf("exact swap %d %v", st, b)
	}
	spec, _ := h.store.GetSpecimen(ctx, bizID, me)
	if spec.SignatureKey != v2.SignatureKey || spec.ActiveVersion != 3 {
		t.Fatalf("exact swap restored wrong images or number: %+v", spec)
	}
}
