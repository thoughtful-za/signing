package pdf

import (
	"strings"
	"testing"
)

func TestMarkSizesAndPlacementSurviveSanitize(t *testing.T) {
	if SignatureMarkWMm <= InitialsMarkWMm || SignatureMarkHMm <= InitialsMarkHMm {
		t.Fatalf("signature box should be larger than initials")
	}
	raw := `<p><span data-field="sig1" data-placed="1" data-dx="10.5" data-dy="-3">{{sig1}}</span></p>`
	clean := SanitizeHTML(raw)
	if !strings.Contains(clean, `data-placed="1"`) || !strings.Contains(clean, `data-dx="10.50"`) {
		t.Fatalf("sanitize dropped placement: %s", clean)
	}
	pl := PlacementFromHTML(clean, "sig1")
	if !pl.Placed || pl.Dx != 10.5 || pl.Dy != -3 {
		t.Fatalf("placement = %+v", pl)
	}
}

func TestOldRendererKeepsEarlierMarkLayout(t *testing.T) {
	if MarkLayoutFor(4) || !MarkLayoutFor(5) || CurrentRendererVersion != 5 {
		t.Fatalf("renderer gate wrong: current=%d", CurrentRendererVersion)
	}
}
