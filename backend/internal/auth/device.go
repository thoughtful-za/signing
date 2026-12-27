package auth

import (
	"context"
	"github.com/thoughtful-za/signing/internal/store"
	"regexp"
	"strings"
)

// DeviceInfo is a readable description of the browser or app behind a session.
type DeviceInfo struct {
	// Name is for people, for example "Chrome on Windows" or "Browser on Windows".
	Name string `json:"deviceName"`
	// Browser is the browser family, or "" when the stored user agent does not say.
	Browser string `json:"browser,omitempty"`
	// OS is the operating system, for example "Windows", "Android", "iOS".
	OS string `json:"os,omitempty"`
	// Kind is one of "computer", "mobile", "tablet", "app" or "unknown".
	Kind string `json:"deviceKind"`
	// KindLabel is the label shown next to the icon.
	KindLabel string `json:"deviceKindLabel"`
}

var (
	reEdge    = regexp.MustCompile(`(?:Edg|EdgA|EdgiOS|Edge)/`)
	reOpera   = regexp.MustCompile(`(?:OPR|Opera|OPiOS)/`)
	reSamsung = regexp.MustCompile(`SamsungBrowser/`)
	reFirefox = regexp.MustCompile(`(?:Firefox|FxiOS)/`)
	reChrome  = regexp.MustCompile(`(?:Chrome|CriOS|Chromium)/`)
	reSafari  = regexp.MustCompile(`Version/[\d.]+.*Safari/`)
	reApp     = regexp.MustCompile(`(?i)\bSigning(?:\.co\.za)?App/`)
)

// DescribeDevice turns a stored user agent into a readable name and a device kind.
// Older sessions stored only the first 80 characters of the user agent in
// DeviceLabel, which often cuts off the browser name. Pass the full user agent
// when it is stored, and the label otherwise.
func DescribeDevice(ua string) DeviceInfo {
	ua = strings.TrimSpace(ua)
	d := DeviceInfo{Kind: "unknown", KindLabel: "Browser"}
	if ua == "" {
		d.Name = "Unknown device"
		return d
	}
	switch {
	case strings.Contains(ua, "iPhone") || strings.Contains(ua, "iPod"):
		d.OS = "iPhone"
	case strings.Contains(ua, "iPad"):
		d.OS = "iPad"
	case strings.Contains(ua, "Android"):
		d.OS = "Android"
	case strings.Contains(ua, "Windows"):
		d.OS = "Windows"
	case strings.Contains(ua, "CrOS"):
		d.OS = "ChromeOS"
	case strings.Contains(ua, "Mac OS X") || strings.Contains(ua, "Macintosh"):
		d.OS = "macOS"
	case strings.Contains(ua, "Linux") || strings.Contains(ua, "X11"):
		d.OS = "Linux"
	}

	switch {
	case reApp.MatchString(ua):
		d.Browser = "Signing.co.za app"
	case reEdge.MatchString(ua):
		d.Browser = "Edge"
	case reOpera.MatchString(ua):
		d.Browser = "Opera"
	case reSamsung.MatchString(ua):
		d.Browser = "Samsung Internet"
	case reFirefox.MatchString(ua):
		d.Browser = "Firefox"
	case reChrome.MatchString(ua):
		d.Browser = "Chrome"
	case reSafari.MatchString(ua):
		d.Browser = "Safari"
	}

	switch {
	case reApp.MatchString(ua):
		d.Kind, d.KindLabel = "app", "App"
	case strings.Contains(ua, "iPad") || (strings.Contains(ua, "Android") && !strings.Contains(ua, "Mobile")) || strings.Contains(ua, "Tablet"):
		d.Kind, d.KindLabel = "tablet", "Tablet browser"
	case strings.Contains(ua, "iPhone") || strings.Contains(ua, "iPod") || strings.Contains(ua, "Mobile"):
		d.Kind, d.KindLabel = "mobile", "Mobile browser"
	case d.OS == "Windows" || d.OS == "macOS" || d.OS == "Linux" || d.OS == "ChromeOS":
		d.Kind, d.KindLabel = "computer", "Computer browser"
	}

	browser := d.Browser
	if browser == "" {
		browser = "Browser"
		if d.Kind == "app" {
			browser = "App"
		}
	}
	if d.OS != "" {
		d.Name = browser + " on " + d.OS
	} else {
		d.Name = browser
		if browser == "Browser" {
			d.Name = "Unknown device"
		}
	}
	return d
}

// SessionDevice describes a stored session, preferring the full user agent.
func SessionDevice(userAgent, label string) DeviceInfo {
	if strings.TrimSpace(userAgent) != "" {
		return DescribeDevice(userAgent)
	}
	return DescribeDevice(label)
}

type deviceIDKey struct{}

// DeviceCookie is the first-party cookie holding the browser's random device id.
const DeviceCookie = "signing_device"

var reDeviceID = regexp.MustCompile(`^[a-f0-9]{32}$`)

// ValidDeviceID reports whether id looks like an id made by the website.
func ValidDeviceID(id string) bool { return reDeviceID.MatchString(id) }

// WithDeviceID remembers the browser's device id for session creation.
func WithDeviceID(ctx context.Context, id string) context.Context {
	if !ValidDeviceID(id) {
		return ctx
	}
	return context.WithValue(ctx, deviceIDKey{}, id)
}

// DeviceIDFrom returns the browser's device id, or "" when there is none.
func DeviceIDFrom(ctx context.Context) string {
	id, _ := ctx.Value(deviceIDKey{}).(string)
	return id
}

// ReplaceEarlierSessions ends earlier sessions of the same user that came
// from the same browser as keep: sessions with the same device id, and the
// session prevID that the browser still held when it signed in again.
// It does nothing while keep is waiting for a 2FA code.
func (s *Service) ReplaceEarlierSessions(ctx context.Context, keep store.Session, prevID string) (int, error) {
	if keep.Pending2FA || keep.ID == "" {
		return 0, nil
	}
	list, err := s.Store.ListSessionsByUser(ctx, keep.UserID)
	if err != nil {
		return 0, err
	}
	n := 0
	for _, old := range list {
		if old.ID == keep.ID || old.Revoked {
			continue
		}
		sameDevice := keep.DeviceID != "" && old.DeviceID == keep.DeviceID
		if !sameDevice && old.ID != prevID {
			continue
		}
		if err := s.Logout(ctx, old); err != nil {
			return n, err
		}
		n++
	}
	return n, nil
}

type replacesKey struct{}

// WithReplaces remembers the session the browser held before this sign-in.
func WithReplaces(ctx context.Context, id string) context.Context {
	if id == "" {
		return ctx
	}
	return context.WithValue(ctx, replacesKey{}, id)
}

func replacesFrom(ctx context.Context) string {
	id, _ := ctx.Value(replacesKey{}).(string)
	return id
}
