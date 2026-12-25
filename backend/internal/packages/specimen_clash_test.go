package packages

import (
	"context"
	"image/color"
	"testing"
	"time"

	"github.com/thoughtful-za/signing/internal/store"
)

// Old data: v1 (sigA), v2 (sigB), swap back to v1 (stored again as v1), then a
// save that reused the number v2 with a different signature sigC. A document
// signed while the new v2 was active must show sigC, not the old sigB.
func TestSignedDocumentUsesTheSpecimenActiveWhenSignedAfterNumberClash(t *testing.T) {
	ctx := context.Background()
	st, svc, _, _, actor, biz := setupPkgEnv(t)
	navy := color.NRGBA{R: 17, G: 32, B: 52, A: 255}
	sigA := sizedMark(t, 301, 101, navy)
	sigB := sizedMark(t, 303, 103, navy)
	sigC := sizedMark(t, 305, 105, navy)
	ini := sizedMark(t, 151, 97, navy)
	for k, b := range map[string][]byte{"spec/sigA.png": sigA, "spec/sigB.png": sigB, "spec/sigC.png": sigC, "spec/ini.png": ini} {
		_ = st.PutBlob(ctx, store.Blob{Key: k, Bytes: b, ContentType: "image/png"})
	}
	t0 := time.Now().UTC().Add(-time.Hour)
	rows := []store.SpecimenVersion{
		{Version: 1, SignatureKey: "spec/sigA.png", InitialsKey: "spec/ini.png", Action: "capture_signature", CreatedAt: t0},
		{Version: 2, SignatureKey: "spec/sigB.png", InitialsKey: "spec/ini.png", Action: "capture_signature", CreatedAt: t0.Add(time.Minute)},
		{Version: 1, SignatureKey: "spec/sigA.png", InitialsKey: "spec/ini.png", Action: "swap", CreatedAt: t0.Add(2 * time.Minute)},
		{Version: 2, SignatureKey: "spec/sigC.png", InitialsKey: "spec/ini.png", Action: "capture_signature", CreatedAt: t0.Add(3 * time.Minute)},
	}
	for _, v := range rows {
		v.BusinessID, v.UserID = "b1", "u1"
		_ = st.PutSpecimenVersion(ctx, v)
	}
	_ = st.PutSpecimen(ctx, store.Specimen{BusinessID: "b1", UserID: "u1", Enabled: true, ActiveVersion: 2, SignatureKey: "spec/sigC.png", InitialsKey: "spec/ini.png", UpdatedAt: t0.Add(3 * time.Minute)})

	pdfBytes := autoSignCompanyDoc(t, st, svc, actor, biz, "ClashNewV2")
	sizes := pdfImageSizes(t, pdfBytes)
	if sizes["305x105"] == 0 || sizes["303x103"] != 0 {
		t.Fatalf("document signed with the new v2 should show sigC (305x105), not the old v2 sigB (303x103): %v", sizes)
	}
}
