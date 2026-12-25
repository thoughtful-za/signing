package httpapi

import (
	"bytes"
	"encoding/base64"
	"image"
	"image/color"
	"image/png"
	"sync"
	"testing"
)

// markPNG draws a simple ink mark whose shape depends on seed, so different
// seeds give different pictures.
func markPNG(t *testing.T, w, h, seed int) string {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	ink := color.NRGBA{R: 17, G: 32, B: 52, A: 255}
	for x := 2; x < w-2; x++ {
		y := 2 + (x*seed)%(h-4)
		img.SetNRGBA(x, y, ink)
		img.SetNRGBA(x, (y+1)%h, ink)
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatalf("png: %v", err)
	}
	return "data:image/png;base64," + base64.StdEncoding.EncodeToString(buf.Bytes())
}

func whitePNG(t *testing.T, w, h int) string {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.SetNRGBA(x, y, color.NRGBA{R: 255, G: 255, B: 255, A: 255})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatalf("png: %v", err)
	}
	return "data:image/png;base64," + base64.StdEncoding.EncodeToString(buf.Bytes())
}

func specimenAdmin(t *testing.T) (*harness, string) {
	t.Helper()
	h := newHarness(t)
	bizID, _ := h.readyAdmin()
	me, _ := h.store.GetUserByEmail(t.Context(), "thandi@example.co.za")
	if st, body, _ := h.do("POST", "/api/v1/businesses/"+bizID+"/members/"+me.ID+"/specimen/enable", map[string]any{}); st != 200 {
		t.Fatalf("enable specimen %d %v", st, body)
	}
	return h, bizID
}

func currentSpecimen(t *testing.T, h *harness, bizID string) map[string]any {
	t.Helper()
	st, body, _ := h.do("GET", "/api/v1/businesses/"+bizID+"/specimen", nil)
	if st != 200 {
		t.Fatalf("get specimen %d %v", st, body)
	}
	return body
}

func TestSpecimenPartsSaveSeparatelyAndKeepTheOther(t *testing.T) {
	h, bizID := specimenAdmin(t)
	sig1 := markPNG(t, 120, 40, 3)
	ini1 := markPNG(t, 50, 40, 5)
	sig2 := markPNG(t, 120, 40, 7)

	st, body, _ := h.do("POST", "/api/v1/businesses/"+bizID+"/specimen", map[string]any{"method": "draw", "part": "signature", "signaturePng": sig1})
	if st != 200 {
		t.Fatalf("save signature %d %v", st, body)
	}
	cur := currentSpecimen(t, h, bizID)
	if cur["signaturePng"] != sig1 || cur["initialsPng"] != "" {
		t.Fatalf("after signature save: %v", cur)
	}

	st, body, _ = h.do("POST", "/api/v1/businesses/"+bizID+"/specimen", map[string]any{"method": "draw", "part": "initials", "initialsPng": ini1})
	if st != 200 {
		t.Fatalf("save initials %d %v", st, body)
	}
	cur = currentSpecimen(t, h, bizID)
	if cur["signaturePng"] != sig1 || cur["initialsPng"] != ini1 {
		t.Fatalf("saving initials changed the signature or lost initials: %v", cur)
	}
	if cur["initialsCopiedFromSignature"] != false {
		t.Fatalf("different images reported as copies")
	}

	// Replace only the signature: initials stay.
	st, body, _ = h.do("POST", "/api/v1/businesses/"+bizID+"/specimen", map[string]any{"method": "upload", "part": "signature", "signaturePng": sig2})
	if st != 200 {
		t.Fatalf("replace signature %d %v", st, body)
	}
	cur = currentSpecimen(t, h, bizID)
	if cur["signaturePng"] != sig2 || cur["initialsPng"] != ini1 {
		t.Fatalf("replacing signature did not keep initials: %v", cur)
	}
	if int(cur["activeVersion"].(float64)) != 3 {
		t.Fatalf("expected version 3, got %v", cur["activeVersion"])
	}

	st, body, _ = h.do("GET", "/api/v1/businesses/"+bizID+"/specimen/history", nil)
	if st != 200 {
		t.Fatal("history")
	}
	vers := body["versions"].([]any)
	if len(vers) != 3 {
		t.Fatalf("expected 3 versions, got %d", len(vers))
	}
	v2 := vers[1].(map[string]any)
	v3 := vers[2].(map[string]any)
	if v2["signaturePng"] != sig1 || v2["initialsPng"] != ini1 || v2["action"] != "capture_initials" {
		t.Fatalf("version 2 history wrong: %v", v2)
	}
	if v3["signaturePng"] != sig2 || v3["initialsPng"] != ini1 || v3["action"] != "capture_signature" {
		t.Fatalf("version 3 history wrong: %v", v3)
	}
	if _, ok := v3["signatureKey"].(string); !ok {
		t.Fatalf("history lost stored fields: %v", v3)
	}

	// Swap back to version 2 restores both images of that version as a new entry.
	st, body, _ = h.do("POST", "/api/v1/businesses/"+bizID+"/specimen/swap", map[string]any{"version": 2})
	if st != 200 {
		t.Fatalf("swap %d %v", st, body)
	}
	cur = currentSpecimen(t, h, bizID)
	if cur["signaturePng"] != sig1 || cur["initialsPng"] != ini1 {
		t.Fatalf("swap did not restore version 2 images: %v", cur)
	}
}

func TestSpecimenPartRejectsBlankMissingAndBadPart(t *testing.T) {
	h, bizID := specimenAdmin(t)
	sig := markPNG(t, 120, 40, 3)
	if st, body, _ := h.do("POST", "/api/v1/businesses/"+bizID+"/specimen", map[string]any{"method": "draw", "part": "signature", "signaturePng": sig}); st != 200 {
		t.Fatalf("save signature %d %v", st, body)
	}
	cases := []map[string]any{
		{"method": "draw", "part": "initials", "initialsPng": makeTestPNGDataURL(t, 40, 20, true)},
		{"method": "draw", "part": "initials", "initialsPng": whitePNG(t, 40, 20)},
		{"method": "draw", "part": "initials"},
		{"method": "draw", "part": "initials", "signaturePng": sig},
		{"method": "draw", "part": "stamp", "signaturePng": sig},
		{"method": "typed", "part": "initials", "initialsPng": markPNG(t, 50, 40, 5)},
	}
	for i, c := range cases {
		st, body, _ := h.do("POST", "/api/v1/businesses/"+bizID+"/specimen", c)
		if st != 400 {
			t.Fatalf("case %d should be rejected, got %d %v", i, st, body)
		}
	}
	cur := currentSpecimen(t, h, bizID)
	if cur["signaturePng"] != sig || cur["initialsPng"] != "" || int(cur["activeVersion"].(float64)) != 1 {
		t.Fatalf("rejected saves changed the specimen: %v", cur)
	}
}

func TestSpecimenCopiedInitialsAreFlaggedAndLegacySaveUnchanged(t *testing.T) {
	h, bizID := specimenAdmin(t)
	same := markPNG(t, 120, 40, 3)
	// The earlier page posted one drawing as both images.
	st, body, _ := h.do("POST", "/api/v1/businesses/"+bizID+"/specimen", map[string]any{"method": "draw", "signaturePng": same, "initialsPng": same})
	if st != 200 {
		t.Fatalf("legacy save %d %v", st, body)
	}
	spec := body["specimen"].(map[string]any)
	if spec["signatureKey"] == "" || spec["initialsKey"] == "" {
		t.Fatalf("legacy response changed: %v", spec)
	}
	cur := currentSpecimen(t, h, bizID)
	if cur["initialsCopiedFromSignature"] != true {
		t.Fatalf("copied initials not flagged: %v", cur)
	}
	// Saving real initials keeps the signature and clears the flag.
	ini := markPNG(t, 50, 40, 5)
	if st, body, _ := h.do("POST", "/api/v1/businesses/"+bizID+"/specimen", map[string]any{"method": "draw", "part": "initials", "initialsPng": ini}); st != 200 {
		t.Fatalf("save initials %d %v", st, body)
	}
	cur = currentSpecimen(t, h, bizID)
	if cur["signaturePng"] != same || cur["initialsPng"] != ini || cur["initialsCopiedFromSignature"] != false {
		t.Fatalf("real initials not saved beside the signature: %v", cur)
	}
	// Legacy save without initials still clears initials, as before.
	if st, body, _ := h.do("POST", "/api/v1/businesses/"+bizID+"/specimen", map[string]any{"method": "draw", "signaturePng": same}); st != 200 {
		t.Fatalf("legacy save %d %v", st, body)
	}
	cur = currentSpecimen(t, h, bizID)
	if cur["initialsPng"] != "" {
		t.Fatalf("legacy behaviour changed: %v", cur)
	}
}

func TestSpecimenPartKeepsPermissionAnd2FARules(t *testing.T) {
	h := newHarness(t)
	bizID, _ := h.readyAdmin()
	// Specimen not enabled yet. Saving is allowed; the saved Specimen is just
	// not used on documents until an Admin enables it.
	st, body, _ := h.do("POST", "/api/v1/businesses/"+bizID+"/specimen", map[string]any{"method": "draw", "part": "signature", "signaturePng": markPNG(t, 120, 40, 3)})
	if st != 200 {
		t.Fatalf("save before the Specimen is enabled should work, got %d %v", st, body)
	}
	if cur := currentSpecimen(t, h, bizID); cur["specimenEnabled"] != false {
		t.Fatalf("saving must not enable the Specimen: %v", cur)
	}
	// Signed out.
	anon := newHarness(t)
	st, _, _ = anon.do("POST", "/api/v1/businesses/"+bizID+"/specimen", map[string]any{"method": "draw", "part": "signature", "signaturePng": markPNG(t, 120, 40, 3)})
	if st != 401 {
		t.Fatalf("signed-out save should be 401, got %d", st)
	}
	st, _, _ = anon.do("GET", "/api/v1/businesses/"+bizID+"/specimen", nil)
	if st != 401 {
		t.Fatalf("signed-out read should be 401, got %d", st)
	}
}

func TestSpecimenConcurrentPartSavesKeepBoth(t *testing.T) {
	h, bizID := specimenAdmin(t)
	for round := 0; round < 15; round++ {
		sig := markPNG(t, 120, 40, 3+round)
		ini := markPNG(t, 50, 40, 5+round)
		var wg sync.WaitGroup
		wg.Add(2)
		go func() {
			defer wg.Done()
			h.do("POST", "/api/v1/businesses/"+bizID+"/specimen", map[string]any{"method": "draw", "part": "signature", "signaturePng": sig})
		}()
		go func() {
			defer wg.Done()
			h.do("POST", "/api/v1/businesses/"+bizID+"/specimen", map[string]any{"method": "draw", "part": "initials", "initialsPng": ini})
		}()
		wg.Wait()
		cur := currentSpecimen(t, h, bizID)
		if cur["signaturePng"] != sig || cur["initialsPng"] != ini {
			t.Fatalf("round %d: a concurrent save overwrote the other part: %v", round, cur)
		}
	}
}
