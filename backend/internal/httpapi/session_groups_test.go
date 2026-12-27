package httpapi

import (
	"testing"
	"time"

	"github.com/thoughtful-za/signing/internal/store"
)

func TestGroupSessions(t *testing.T) {
	base := time.Date(2026, 12, 25, 10, 0, 0, 0, time.UTC)
	trunc := "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko)"
	full := trunc + " Chrome/131.0.0.0 Safari/537.36"
	phone := "Mozilla/5.0 (Linux; Android 14; Pixel 8) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Mobile Safari/537.36"
	list := []store.Session{
		{ID: "a", UserAgent: trunc, DeviceLabel: trunc, IP: "1.1.1.1", LastActive: base},
		{ID: "b", UserAgent: trunc, DeviceLabel: trunc, IP: "1.1.1.1", LastActive: base.Add(time.Hour)},
		{ID: "c", UserAgent: full, DeviceLabel: trunc, IP: "1.1.1.1", DeviceID: "0123456789abcdef0123456789abcdef", LastActive: base.Add(3 * time.Hour)},
		{ID: "d", UserAgent: trunc, DeviceLabel: trunc, IP: "2.2.2.2", LastActive: base.Add(2 * time.Hour)},
		{ID: "e", UserAgent: phone, IP: "1.1.1.1", LastActive: base.Add(-time.Hour)},
	}
	views, groups := groupSessions(list, "c")
	if len(views) != 5 || views[0].DeviceID != "" {
		t.Fatalf("views: %d", len(views))
	}
	if len(groups) != 3 {
		t.Fatalf("groups: %d %+v", len(groups), groups)
	}
	g := groups[0]
	if g.SignInCount != 3 || !g.Current || g.DeviceName != "Chrome on Windows" || g.DeviceKind != "computer" || g.MatchedBy != "browser" {
		t.Errorf("first group: %+v", g)
	}
	if groups[1].SignInCount != 1 || groups[1].DeviceName != "Browser on Windows" {
		t.Errorf("second group: %+v", groups[1])
	}
	if groups[2].DeviceKind != "mobile" || groups[2].DeviceName != "Chrome on Android" {
		t.Errorf("third group: %+v", groups[2])
	}
}
