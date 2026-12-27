package httpapi

import (
	"sort"
	"time"

	"github.com/thoughtful-za/signing/internal/auth"
	"github.com/thoughtful-za/signing/internal/store"
)

// sessionView is one signed-in session as the Active sessions page sees it.
type sessionView struct {
	store.Session
	auth.DeviceInfo
	Current bool `json:"current"`
}

type groupSignIn struct {
	ID         string    `json:"id"`
	CreatedAt  time.Time `json:"createdAt"`
	LastActive time.Time `json:"lastActive"`
	Current    bool      `json:"current"`
}

// sessionGroup is one device row: one or more sign-ins that look like the same device.
type sessionGroup struct {
	Key         string    `json:"key"`
	DeviceName  string    `json:"deviceName"`
	DeviceKind  string    `json:"deviceKind"`
	KindLabel   string    `json:"deviceKindLabel"`
	Current     bool      `json:"current"`
	LastActive  time.Time `json:"lastActive"`
	SignInCount int       `json:"signInCount"`
	// MatchedBy is "device" when every sign-in carries this browser's device id,
	// "browser" when older sign-ins were matched by browser, system and IP,
	// and "single" when the row is one sign-in.
	MatchedBy string        `json:"matchedBy"`
	SignIns   []groupSignIn `json:"signIns"`
}

func osKindIP(s store.Session) string {
	d := auth.SessionDevice(s.UserAgent, s.DeviceLabel)
	return d.OS + "|" + d.Kind + "|" + s.IP
}

func browserOf(s store.Session) string {
	return auth.SessionDevice(s.UserAgent, s.DeviceLabel).Browser
}

// compatible says whether two browser names can be the same browser. An empty
// name means the stored user agent was cut off before the browser name.
func compatible(a, b string) bool { return a == "" || b == "" || a == b }

// groupSessions groups sessions that belong to the same device and sorts the
// groups by most recent activity.
func groupSessions(list []store.Session, currentID string) ([]sessionView, []sessionGroup) {
	views := make([]sessionView, 0, len(list))
	for _, s := range list {
		s.DeviceID = ""
		s.ReplacesID = ""
		views = append(views, sessionView{Session: s, DeviceInfo: auth.SessionDevice(s.UserAgent, s.DeviceLabel), Current: s.ID == currentID})
	}

	type bucket struct {
		members   []store.Session
		matchedBy string
	}
	buckets := map[string]*bucket{}
	var order []string
	add := func(key, matched string, s store.Session) {
		b, ok := buckets[key]
		if !ok {
			b = &bucket{matchedBy: matched}
			buckets[key] = b
			order = append(order, key)
		}
		b.members = append(b.members, s)
	}

	// Older sign-ins have no device id. Attach one to a device-id group only
	// when exactly one such group has the same system, kind and IP and a
	// browser name that does not conflict.
	type devGroup struct {
		id       string
		oki      string
		browsers map[string]bool
	}
	var devs []*devGroup
	devByID := map[string]*devGroup{}
	for _, s := range list {
		if s.DeviceID == "" {
			continue
		}
		dg, ok := devByID[s.DeviceID]
		if !ok {
			dg = &devGroup{id: s.DeviceID, oki: osKindIP(s), browsers: map[string]bool{}}
			devByID[s.DeviceID] = dg
			devs = append(devs, dg)
		}
		if br := browserOf(s); br != "" {
			dg.browsers[br] = true
		}
	}
	matches := func(dg *devGroup, s store.Session) bool {
		if dg.oki != osKindIP(s) {
			return false
		}
		br := browserOf(s)
		for known := range dg.browsers {
			if !compatible(known, br) {
				return false
			}
		}
		return true
	}

	// Older sign-ins that match no device group are grouped with each other
	// by system, kind and IP, unless their browser names conflict.
	type oldGroup struct {
		key      string
		oki      string
		browsers map[string]bool
	}
	var olds []*oldGroup

	for _, s := range list {
		if s.DeviceID != "" {
			add("d:"+s.DeviceID, "device", s)
			continue
		}
		var hit []*devGroup
		for _, dg := range devs {
			if matches(dg, s) {
				hit = append(hit, dg)
			}
		}
		if len(hit) == 1 {
			add("d:"+hit[0].id, "browser", s)
			continue
		}
		if len(hit) > 1 {
			// Two browsers of the same kind share this IP, so do not guess.
			add("s:"+s.ID, "single", s)
			continue
		}
		br := browserOf(s)
		placed := false
		for _, og := range olds {
			if og.oki != osKindIP(s) {
				continue
			}
			ok := true
			for known := range og.browsers {
				if !compatible(known, br) {
					ok = false
				}
			}
			if !ok {
				continue
			}
			if br != "" {
				og.browsers[br] = true
			}
			add(og.key, "browser", s)
			placed = true
			break
		}
		if placed {
			continue
		}
		og := &oldGroup{key: "o:" + s.ID, oki: osKindIP(s), browsers: map[string]bool{}}
		if br != "" {
			og.browsers[br] = true
		}
		olds = append(olds, og)
		add(og.key, "browser", s)
	}

	groups := make([]sessionGroup, 0, len(order))
	for _, key := range order {
		b := buckets[key]
		sort.SliceStable(b.members, func(i, j int) bool { return b.members[i].LastActive.After(b.members[j].LastActive) })
		// The key is the newest session id in the group, never the device id.
		g := sessionGroup{Key: b.members[0].ID, MatchedBy: b.matchedBy, SignInCount: len(b.members)}
		if len(b.members) == 1 {
			g.MatchedBy = "single"
		}
		best := auth.SessionDevice(b.members[0].UserAgent, b.members[0].DeviceLabel)
		for _, m := range b.members {
			d := auth.SessionDevice(m.UserAgent, m.DeviceLabel)
			if best.Browser == "" && d.Browser != "" {
				best = d
			}
			if m.ID == currentID {
				g.Current = true
			}
			if m.LastActive.After(g.LastActive) {
				g.LastActive = m.LastActive
			}
			g.SignIns = append(g.SignIns, groupSignIn{ID: m.ID, CreatedAt: m.CreatedAt, LastActive: m.LastActive, Current: m.ID == currentID})
		}
		g.DeviceName, g.DeviceKind, g.KindLabel = best.Name, best.Kind, best.KindLabel
		groups = append(groups, g)
	}
	sort.SliceStable(groups, func(i, j int) bool {
		if !groups[i].LastActive.Equal(groups[j].LastActive) {
			return groups[i].LastActive.After(groups[j].LastActive)
		}
		return groups[i].Current && !groups[j].Current
	})
	return views, groups
}
