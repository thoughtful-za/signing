package pdf

import (
	"strings"
	"testing"
)

func TestSanitizeKeepsMarginLeft(t *testing.T) {
	out := SanitizeHTML(`<p style="margin-left: 24px; color: expression(alert(1))">Indented</p>`)
	if !strings.Contains(out, "margin-left: 24px") {
		t.Fatalf("margin-left dropped: %s", out)
	}
	if strings.Contains(out, "expression") {
		t.Fatalf("unsafe style kept: %s", out)
	}
}
