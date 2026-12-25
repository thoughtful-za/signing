package httpapi

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/thoughtful-za/signing/internal/store"
)

// The team list says, per member, whether a signature and initials are saved,
// so the Team tab can show a green tick only for a Specimen that is enabled
// and has both pictures. It never includes images, image keys or links.

func addTeamMember(t *testing.T, st store.Store, biz, uid, name, role string, enabled bool, sigKey, iniKey string, hasSpec bool) {
	t.Helper()
	ctx := context.Background()
	now := time.Now().UTC()
	if err := st.PutMember(ctx, store.Member{BusinessID: biz, UserID: uid, Name: name, Title: "Tester", Role: role, Status: store.MemberActive, SpecimenEnabled: enabled, JoinedAt: now, UpdatedAt: now}); err != nil {
		t.Fatal(err)
	}
	if hasSpec {
		if err := st.PutSpecimen(ctx, store.Specimen{BusinessID: biz, UserID: uid, Enabled: enabled, ActiveVersion: 1, SignatureKey: sigKey, InitialsKey: iniKey, UpdatedAt: now}); err != nil {
			t.Fatal(err)
		}
	}
}

func seedSpecimenStates(t *testing.T, st store.Store, biz string) {
	addTeamMember(t, st, biz, "u-both-on", "Both Enabled", "Manager", true, "specimens/SECRET-SIG-KEY-1", "specimens/SECRET-INI-KEY-1", true)
	addTeamMember(t, st, biz, "u-both-off", "Both Saved Off", "Clerk", false, "specimens/SECRET-SIG-KEY-2", "specimens/SECRET-INI-KEY-2", true)
	addTeamMember(t, st, biz, "u-sig-on", "Signature Only On", "Filer", true, "specimens/SECRET-SIG-KEY-3", "", true)
	addTeamMember(t, st, biz, "u-ini-on", "Initials Only On", "Filer", true, "", "specimens/SECRET-INI-KEY-4", true)
	addTeamMember(t, st, biz, "u-none-on", "Nothing On", "Clerk", true, "", "", false)
	addTeamMember(t, st, biz, "u-none-off", "Nothing Off", "Clerk", false, "", "", false)
	addTeamMember(t, st, biz, "u-sig-off", "Signature Only Off", "Clerk", false, "specimens/SECRET-SIG-KEY-7", "", true)
	addTeamMember(t, st, biz, "u-empty-spec-off", "Empty Record Off", "Clerk", false, "", "", true)
}

type wantFlags struct{ sig, ini, enabled bool }

var specimenStateWants = map[string]wantFlags{
	"u-both-on":        {true, true, true},
	"u-both-off":       {true, true, false},
	"u-sig-on":         {true, false, true},
	"u-ini-on":         {false, true, true},
	"u-none-on":        {false, false, true},
	"u-none-off":       {false, false, false},
	"u-sig-off":        {true, false, false},
	"u-empty-spec-off": {false, false, false},
}

func checkTeamList(t *testing.T, raw []byte, body map[string]any) {
	t.Helper()
	text := string(raw)
	for _, bad := range []string{"SECRET-SIG-KEY", "SECRET-INI-KEY", "signatureKey", "initialsKey", "signaturePng", "initialsPng", "data:image", "SignatureKey", "InitialsKey"} {
		if strings.Contains(text, bad) {
			t.Fatalf("team list leaked %q: %s", bad, text)
		}
	}
	rows, _ := body["members"].([]any)
	seen := map[string]bool{}
	for _, r := range rows {
		m := r.(map[string]any)
		uid, _ := m["userId"].(string)
		want, ok := specimenStateWants[uid]
		if !ok {
			continue
		}
		seen[uid] = true
		sig, ok1 := m["specimenSignatureSaved"].(bool)
		ini, ok2 := m["specimenInitialsSaved"].(bool)
		if !ok1 || !ok2 {
			t.Fatalf("%s: missing yes/no flags: %v", uid, m)
		}
		if sig != want.sig || ini != want.ini || m["specimenEnabled"].(bool) != want.enabled {
			t.Fatalf("%s: got sig=%v ini=%v enabled=%v, want %+v", uid, sig, ini, m["specimenEnabled"], want)
		}
		for _, k := range []string{"businessId", "name", "title", "role", "status", "joinedAt", "updatedAt"} {
			if _, ok := m[k]; !ok {
				t.Fatalf("%s: existing field %s missing", uid, k)
			}
		}
	}
	for uid := range specimenStateWants {
		if !seen[uid] {
			t.Fatalf("%s missing from team list: %s", uid, text)
		}
	}
}

func TestTeamListSpecimenFlagsMemory(t *testing.T) {
	h := newHarness(t)
	biz, _ := h.readyAdmin()
	seedSpecimenStates(t, h.store, biz)
	st, body, raw := h.do("GET", "/api/v1/businesses/"+biz+"/members", nil)
	if st != 200 {
		t.Fatalf("list %d %s", st, raw)
	}
	checkTeamList(t, raw, body)

	// Turning a Specimen off and on again changes only specimenEnabled.
	if st, _, raw := h.do("POST", "/api/v1/businesses/"+biz+"/members/u-both-on/specimen/disable", map[string]any{}); st != 200 {
		t.Fatalf("disable %d %s", st, raw)
	}
	_, body, raw = h.do("GET", "/api/v1/businesses/"+biz+"/members", nil)
	for _, r := range body["members"].([]any) {
		m := r.(map[string]any)
		if m["userId"] == "u-both-on" && (m["specimenEnabled"] != false || m["specimenSignatureSaved"] != true || m["specimenInitialsSaved"] != true) {
			t.Fatalf("after disable: %v", m)
		}
	}
	_ = raw
}

func TestTeamListSpecimenFlagsDynamo(t *testing.T) {
	h := newDynamoHarness(t)
	ctx := context.Background()
	biz := "biz-dyn-team"
	now := time.Now().UTC()
	if err := h.store.PutBusiness(ctx, store.Business{ID: biz, Name: "Dyn Team", CreatedAt: now, UpdatedAt: now}); err != nil {
		t.Fatal(err)
	}
	seedSpecimenStates(t, h.store, biz)
	list, specs, err := h.store.ListMembersWithSpecimens(ctx, biz)
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != len(specimenStateWants) {
		t.Fatalf("expected %d members, got %d", len(specimenStateWants), len(list))
	}
	for _, m := range list {
		want := specimenStateWants[m.UserID]
		sp := specs[m.UserID]
		if (sp.SignatureKey != "") != want.sig || (sp.InitialsKey != "") != want.ini || m.SpecimenEnabled != want.enabled {
			t.Fatalf("%s: dynamo flags wrong: %+v %+v", m.UserID, m, sp)
		}
	}
	// Same members as the plain list.
	plain, _ := h.store.ListMembers(ctx, biz)
	if len(plain) != len(list) {
		t.Fatalf("combined read returned %d members, plain list %d", len(list), len(plain))
	}
}

func TestTeamListStillNeedsSignIn(t *testing.T) {
	h := newHarness(t)
	biz, _ := h.readyAdmin()
	seedSpecimenStates(t, h.store, biz)
	res, err := http.Get(h.srv.URL + "/api/v1/businesses/" + biz + "/members")
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	if res.StatusCode != 401 && res.StatusCode != 403 {
		t.Fatalf("team list without sign-in returned %d", res.StatusCode)
	}
	var out map[string]any
	_ = json.NewDecoder(res.Body).Decode(&out)
	if _, ok := out["members"]; ok {
		t.Fatalf("team list without sign-in returned members: %v", out)
	}
}

func TestTeamListSavedThroughAPI(t *testing.T) {
	h, biz := specimenAdmin(t)
	me, _ := h.store.GetUserByEmail(t.Context(), "thandi@example.co.za")
	find := func() map[string]any {
		_, body, _ := h.do("GET", "/api/v1/businesses/"+biz+"/members", nil)
		for _, r := range body["members"].([]any) {
			m := r.(map[string]any)
			if m["userId"] == me.ID {
				return m
			}
		}
		t.Fatal("admin missing")
		return nil
	}
	m := find()
	if m["specimenSignatureSaved"] != false || m["specimenInitialsSaved"] != false {
		t.Fatalf("before saving: %v", m)
	}
	if st, _, raw := h.do("POST", "/api/v1/businesses/"+biz+"/specimen", map[string]any{"method": "draw", "part": "signature", "signaturePng": markPNG(t, 120, 40, 3)}); st != 200 {
		t.Fatalf("save signature %d %s", st, raw)
	}
	m = find()
	if m["specimenSignatureSaved"] != true || m["specimenInitialsSaved"] != false {
		t.Fatalf("after signature: %v", m)
	}
	if st, _, raw := h.do("POST", "/api/v1/businesses/"+biz+"/specimen", map[string]any{"method": "draw", "part": "initials", "initialsPng": markPNG(t, 50, 40, 5)}); st != 200 {
		t.Fatalf("save initials %d %s", st, raw)
	}
	m = find()
	if m["specimenSignatureSaved"] != true || m["specimenInitialsSaved"] != true || m["specimenEnabled"] != true {
		t.Fatalf("after both: %v", m)
	}
}
