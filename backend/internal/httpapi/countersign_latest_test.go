package httpapi

import (
	"bytes"
	"encoding/base64"
	"image"
	"os"
	"os/exec"
	"strings"
	"testing"

	"github.com/thoughtful-za/signing/internal/store"
)

func pngSize(t *testing.T, dataURL string) string {
	t.Helper()
	i := strings.Index(dataURL, ",")
	if i < 0 {
		t.Fatalf("not a data url: %.40s", dataURL)
	}
	raw, err := base64.StdEncoding.DecodeString(dataURL[i+1:])
	if err != nil {
		t.Fatal(err)
	}
	cfg, _, err := image.DecodeConfig(bytes.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	return strings.TrimSpace(strings.Join([]string{itoa(cfg.Width), itoa(cfg.Height)}, "x"))
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var b []byte
	for n > 0 {
		b = append([]byte{byte('0' + n%10)}, b...)
		n /= 10
	}
	return string(b)
}

// save > swap back > save > sign: the review screen before signing, the review
// screen after signing, and the finished PDF must all show the latest signature.
func TestSaveSwapBackSaveThenSignUsesLatestSignature(t *testing.T) {
	f := setupCountersignBiz(t)
	h := f.h
	h.do("POST", "/api/v1/businesses/"+f.bizID+"/members/"+f.uid+"/specimen/enable", map[string]any{})
	save := func(w, hh int) {
		st, b, _ := h.do("POST", "/api/v1/businesses/"+f.bizID+"/specimen", map[string]any{
			"method": "draw", "part": "signature", "signaturePng": markPNG(t, w, hh, w),
		})
		if st != 200 {
			t.Fatalf("save %d %v", st, b)
		}
	}
	save(121, 41) // v1, signature A
	st, b, _ := h.do("POST", "/api/v1/businesses/"+f.bizID+"/specimen", map[string]any{
		"method": "draw", "part": "initials", "initialsPng": markPNG(t, 51, 37, 3),
	})
	if st != 200 {
		t.Fatalf("initials %d %v", st, b)
	}
	save(123, 43) // signature B
	if st, b, _ := h.do("POST", "/api/v1/businesses/"+f.bizID+"/specimen/swap", map[string]any{"version": 1}); st != 200 {
		t.Fatalf("swap %d %v", st, b)
	}
	save(125, 45) // signature C, the latest

	vers, _ := h.store.ListSpecimenVersions(t.Context(), f.bizID, f.uid)
	seen := map[int]bool{}
	for _, v := range vers {
		if seen[v.Version] {
			t.Fatalf("version %d used twice", v.Version)
		}
		seen[v.Version] = true
	}
	spec, _ := h.store.GetSpecimen(t.Context(), f.bizID, f.uid)

	tmpl := f.template(t, false, []string{"Administrator"})
	pkgID, code := f.sendDraft(t, tmpl, "Latest signature")
	f.clientFinish(t, code)

	_, rv := f.review(t, pkgID)
	before := pngSize(t, rv["viewer"].(map[string]any)["signaturePng"].(string))
	if before != "125x45" {
		t.Fatalf("review before signing should show the latest signature 125x45, got %s (active v%d)", before, spec.ActiveVersion)
	}
	if st, b, _ := h.do("POST", "/api/v1/businesses/"+f.bizID+"/packages/"+pkgID+"/countersign", map[string]any{}); st != 200 {
		t.Fatalf("countersign %d %v", st, b)
	}
	rec, _ := h.store.GetPackage(t.Context(), f.bizID, pkgID)
	if rec.Status != store.PkgSigned || rec.CompanySpecimenSigKey == "" {
		t.Fatalf("signed package should record the specimen image key: status %s key %q", rec.Status, rec.CompanySpecimenSigKey)
	}

	// Save a newer signature after signing: the signed screen must keep the recorded one.
	save(127, 47)
	_, rv = f.review(t, pkgID)
	after := pngSize(t, rv["company"].(map[string]any)["signedSignaturePng"].(string))
	if after != "125x45" {
		t.Fatalf("review after signing should show the recorded signature 125x45, got %s", after)
	}

	st, _, pdfBytes := h.do("GET", "/api/v1/businesses/"+f.bizID+"/packages/"+pkgID+"/pdf", nil)
	if st != 200 {
		t.Fatalf("pdf %d", st)
	}
	sizes := pdfImageSizesHTTP(t, pdfBytes)
	if sizes["125x45"] == 0 {
		t.Fatalf("finished PDF should contain the latest signature 125x45: %v", sizes)
	}
	for _, old := range []string{"121x41", "123x43", "127x47"} {
		if sizes[old] != 0 {
			t.Fatalf("finished PDF contains another signature %s: %v", old, sizes)
		}
	}
}

func pdfImageSizesHTTP(t *testing.T, data []byte) map[string]int {
	t.Helper()
	path := t.TempDir() + "/signed.pdf"
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
	out, err := exec.Command("pdfimages", "-list", path).CombinedOutput()
	if err != nil {
		t.Fatalf("pdfimages: %v %s", err, out)
	}
	sizes := map[string]int{}
	for _, line := range bytes.Split(out, []byte("\n")) {
		f := bytes.Fields(line)
		if len(f) < 5 || string(f[2]) != "image" {
			continue
		}
		sizes[string(f[3])+"x"+string(f[4])]++
	}
	return sizes
}
