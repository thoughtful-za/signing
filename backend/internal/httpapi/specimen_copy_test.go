package httpapi

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/thoughtful-za/signing/internal/store"
)

type copyEnv struct {
	h      *harness
	a, b   string
	c      string
	secret string
	uid    string
}

// setupCopy: Thandi owns business A and creates B and C. Nothing saved yet.
func setupCopy(t *testing.T) *copyEnv {
	h := newHarness(t)
	a, secret := h.readyAdmin()
	mk := func(name string) string {
		st, body, _ := h.do("POST", "/api/v1/businesses", map[string]any{"name": name, "title": "Administrator"})
		if st != 200 {
			t.Fatalf("create %s %d %v", name, st, body)
		}
		return body["business"].(map[string]any)["id"].(string)
	}
	b := mk("Business B")
	c := mk("Business C")
	return &copyEnv{h: h, a: a, b: b, c: c, secret: secret, uid: h.memberID(a, "thandi@example.co.za")}
}

func savePart(t *testing.T, h *harness, biz, part string, seed int) {
	t.Helper()
	body := map[string]any{"method": "draw", "part": part}
	if part == "signature" {
		body["signaturePng"] = markPNG(t, 120, 40, seed)
	} else {
		body["initialsPng"] = markPNG(t, 50, 40, seed)
	}
	if st, b, _ := h.do("POST", "/api/v1/businesses/"+biz+"/specimen", body); st != 200 {
		t.Fatalf("save %s %d %v", part, st, b)
	}
}

func sources(t *testing.T, h *harness, biz, part string) []map[string]any {
	t.Helper()
	st, body, _ := h.do("GET", "/api/v1/businesses/"+biz+"/specimen/copy-sources?part="+part, nil)
	if st != 200 {
		t.Fatalf("sources %d %v", st, body)
	}
	var out []map[string]any
	if arr, ok := body["sources"].([]any); ok {
		for _, v := range arr {
			out = append(out, v.(map[string]any))
		}
	}
	return out
}

func sourceIDs(list []map[string]any) []string {
	var ids []string
	for _, s := range list {
		ids = append(ids, s["businessId"].(string))
	}
	return ids
}

func has(ids []string, id string) bool {
	for _, x := range ids {
		if x == id {
			return true
		}
	}
	return false
}

func TestCopySourcesListOnlyOtherBusinessesWithThatPartSaved(t *testing.T) {
	e := setupCopy(t)
	h := e.h
	if got := sources(t, h, e.a, "signature"); len(got) != 0 {
		t.Fatalf("nothing saved anywhere, expected no sources, got %v", sourceIDs(got))
	}
	savePart(t, h, e.b, "signature", 3)
	savePart(t, h, e.c, "initials", 5)
	savePart(t, h, e.a, "signature", 7) // target itself is never a source
	sig := sources(t, h, e.a, "signature")
	if len(sig) != 1 || sig[0]["businessId"] != e.b || sig[0]["businessName"] != "Business B" {
		t.Fatalf("signature sources should be only B: %v", sig)
	}
	if png, _ := sig[0]["png"].(string); !strings.HasPrefix(png, "data:image/png;base64,") {
		t.Fatalf("source should include a picture: %v", sig[0])
	}
	if _, err := time.Parse(time.RFC3339Nano, sig[0]["savedAt"].(string)); err != nil {
		t.Fatalf("savedAt missing or invalid: %v", sig[0])
	}
	for _, k := range []string{"signatureKey", "initialsKey", "key"} {
		if _, ok := sig[0][k]; ok {
			t.Fatalf("source leaks storage key %s", k)
		}
	}
	ini := sources(t, h, e.a, "initials")
	if len(ini) != 1 || ini[0]["businessId"] != e.c {
		t.Fatalf("initials sources should be only C: %v", sourceIDs(ini))
	}
	if st, _, _ := h.do("GET", "/api/v1/businesses/"+e.a+"/specimen/copy-sources?part=stamp", nil); st != 400 {
		t.Fatalf("bad part should be 400, got %d", st)
	}
}

func TestCopyMakesANewVersionInTargetsOwnStorageAndNeverEnables(t *testing.T) {
	e := setupCopy(t)
	h := e.h
	ctx := context.Background()
	savePart(t, h, e.b, "signature", 3)
	savePart(t, h, e.a, "initials", 5)
	before := currentSpecimen(t, h, e.a)
	srcSpec, _ := h.store.GetSpecimen(ctx, e.b, e.uid)

	st, body, _ := h.do("POST", "/api/v1/businesses/"+e.a+"/specimen/copy", map[string]any{"part": "signature", "sourceBusinessId": e.b})
	if st != 200 {
		t.Fatalf("copy %d %v", st, body)
	}
	after := currentSpecimen(t, h, e.a)
	srcCur := currentSpecimen(t, h, e.b)
	if after["signaturePng"] != srcCur["signaturePng"] {
		t.Fatalf("copied signature differs from source")
	}
	if after["initialsPng"] != before["initialsPng"] {
		t.Fatalf("copying the signature changed the initials")
	}
	if after["specimenEnabled"] != false {
		t.Fatalf("copying must not enable the Specimen")
	}
	m, _ := h.store.GetMember(ctx, e.a, e.uid)
	if m.SpecimenEnabled {
		t.Fatalf("copying enabled the member Specimen")
	}
	dst, _ := h.store.GetSpecimen(ctx, e.a, e.uid)
	if dst.Enabled {
		t.Fatalf("stored Specimen marked enabled by copy")
	}
	if dst.SignatureKey == srcSpec.SignatureKey {
		t.Fatalf("target shares the source storage key %s", dst.SignatureKey)
	}
	if !strings.HasPrefix(dst.SignatureKey, "specimens/"+e.a+"/"+e.uid+"/") {
		t.Fatalf("copied image not stored under the target business: %s", dst.SignatureKey)
	}
	sb, _ := h.store.GetBlob(ctx, srcSpec.SignatureKey)
	db, _ := h.store.GetBlob(ctx, dst.SignatureKey)
	if string(sb.Bytes) != string(db.Bytes) {
		t.Fatalf("copied bytes differ")
	}
	vers, _ := h.store.ListSpecimenVersions(ctx, e.a, e.uid)
	last := vers[len(vers)-1]
	if last.Action != "copy_signature" || last.Version != dst.ActiveVersion {
		t.Fatalf("copy not recorded as a copy: %+v", last)
	}
	bName, _ := h.store.GetBusiness(ctx, e.b)
	for _, v := range vers {
		if strings.Contains(v.Action, bName.Name) || strings.Contains(v.ActorName, bName.Name) {
			t.Fatalf("history names the source business")
		}
	}
	// The copy can be swapped back to later, like any saved version.
	savePart(t, h, e.a, "signature", 9)
	if st, b, _ := h.do("POST", "/api/v1/businesses/"+e.a+"/specimen/swap", map[string]any{"version": last.Version}); st != 200 {
		t.Fatalf("swap back to copied version %d %v", st, b)
	}
	if currentSpecimen(t, h, e.a)["signaturePng"] != srcCur["signaturePng"] {
		t.Fatalf("swap back to the copied version did not restore it")
	}
	// Numbers stay unique.
	vers, _ = h.store.ListSpecimenVersions(ctx, e.a, e.uid)
	seen := map[int]bool{}
	for _, v := range vers {
		if seen[v.Version] {
			t.Fatalf("version %d repeated", v.Version)
		}
		seen[v.Version] = true
	}
}

func TestCopyInitialsRefusesOlderInitialsThatAreACopyOfTheSignature(t *testing.T) {
	e := setupCopy(t)
	h := e.h
	same := markPNG(t, 120, 40, 3)
	if st, b, _ := h.do("POST", "/api/v1/businesses/"+e.b+"/specimen", map[string]any{"method": "draw", "signaturePng": same, "initialsPng": same}); st != 200 {
		t.Fatalf("legacy save %d %v", st, b)
	}
	if got := sources(t, h, e.a, "initials"); len(got) != 0 {
		t.Fatalf("older initials that are the signature must not be offered: %v", sourceIDs(got))
	}
	if got := sources(t, h, e.a, "signature"); len(got) != 1 {
		t.Fatalf("the signature of an older Specimen can still be copied: %v", sourceIDs(got))
	}
	if st, b, _ := h.do("POST", "/api/v1/businesses/"+e.a+"/specimen/copy", map[string]any{"part": "initials", "sourceBusinessId": e.b}); st != 404 {
		t.Fatalf("copying older copied initials should be 404, got %d %v", st, b)
	}
}

func TestCopyRefusesAPIKeysAndSignedOutRequests(t *testing.T) {
	e := setupCopy(t)
	h := e.h
	savePart(t, h, e.b, "signature", 3)
	st, body, _ := h.do("POST", "/api/v1/businesses/"+e.a+"/apikeys", map[string]any{"name": "k", "role": "Admin", "title": "Administrator"})
	if st != 200 {
		t.Fatalf("apikey %d %v", st, body)
	}
	key := body["secret"].(string)
	if st, b := h.doKey("GET", "/api/v1/businesses/"+e.a+"/specimen/copy-sources?part=signature", key, nil); st != 403 || b["code"] != "session_required" {
		t.Fatalf("API key list should be 403 session_required, got %d %v", st, b)
	}
	if st, b := h.doKey("POST", "/api/v1/businesses/"+e.a+"/specimen/copy", key, map[string]any{"part": "signature", "sourceBusinessId": e.b}); st != 403 || b["code"] != "session_required" {
		t.Fatalf("API key copy should be 403 session_required, got %d %v", st, b)
	}
	saved := h.cookie
	h.cookie = nil
	if st, _, _ := h.do("GET", "/api/v1/businesses/"+e.a+"/specimen/copy-sources?part=signature", nil); st != 401 {
		t.Fatalf("signed out list should be 401, got %d", st)
	}
	if st, _, _ := h.do("POST", "/api/v1/businesses/"+e.a+"/specimen/copy", map[string]any{"part": "signature", "sourceBusinessId": e.b}); st != 401 && st != 403 {
		t.Fatalf("signed out copy should be refused, got %d", st)
	}
	h.cookie = saved
}

func TestCopyOnlyFromOwnActiveMembershipsAndOpenableSources(t *testing.T) {
	e := setupCopy(t)
	h := e.h
	ctx := context.Background()
	savePart(t, h, e.b, "signature", 3)
	savePart(t, h, e.c, "signature", 4)

	// Paused membership in C: not offered, and refused if asked directly.
	m, _ := h.store.GetMember(ctx, e.c, e.uid)
	m.Status = store.MemberPaused
	_ = h.store.PutMember(ctx, m)
	if ids := sourceIDs(sources(t, h, e.a, "signature")); has(ids, e.c) || !has(ids, e.b) {
		t.Fatalf("paused source offered or active one missing: %v", ids)
	}
	if st, _, _ := h.do("POST", "/api/v1/businesses/"+e.a+"/specimen/copy", map[string]any{"part": "signature", "sourceBusinessId": e.c}); st != 404 {
		t.Fatalf("copy from paused membership should be 404, got %d", st)
	}
	m.Status = store.MemberRemoved
	_ = h.store.PutMember(ctx, m)
	if ids := sourceIDs(sources(t, h, e.a, "signature")); has(ids, e.c) {
		t.Fatalf("removed membership offered: %v", ids)
	}
	m.Status = store.MemberActive
	_ = h.store.PutMember(ctx, m)

	// Same business as source is refused.
	if st, _, _ := h.do("POST", "/api/v1/businesses/"+e.a+"/specimen/copy", map[string]any{"part": "signature", "sourceBusinessId": e.a}); st != 400 {
		t.Fatalf("copy from itself should be 400, got %d", st)
	}

	// Another person cannot copy Thandi's Specimen: they are not a member of B.
	secret := h.addMemberSecret(e.a, "Sipho Ndlovu", "sipho@example.co.za", "071 555 0101", "Clerk", "Clerk")
	signInAs(t, h, "sipho@example.co.za", secret)
	if got := sources(t, h, e.a, "signature"); len(got) != 0 {
		t.Fatalf("another person's sources must be empty, got %v", sourceIDs(got))
	}
	if st, _, _ := h.do("POST", "/api/v1/businesses/"+e.a+"/specimen/copy", map[string]any{"part": "signature", "sourceBusinessId": e.b}); st != 404 {
		t.Fatalf("copying someone else's business Specimen should be 404, got %d", st)
	}
	// And cannot reach a business they do not belong to.
	if st, _, _ := h.do("GET", "/api/v1/businesses/"+e.b+"/specimen/copy-sources?part=signature", nil); st != 403 {
		t.Fatalf("non-member target should be 403, got %d", st)
	}
}

func TestCopyRespects2FARuleForOpeningTheSourceBusiness(t *testing.T) {
	e := setupCopy(t)
	h := e.h
	ctx := context.Background()
	// Thandi is a Clerk in D, so she can open D without 2FA.
	st, body, _ := h.do("POST", "/api/v1/businesses", map[string]any{"name": "Business D", "title": "Clerk"})
	if st != 200 {
		t.Fatalf("create D %d %v", st, body)
	}
	d := body["business"].(map[string]any)["id"].(string)
	dm, _ := h.store.GetMember(ctx, d, e.uid)
	dm.Role = store.RoleClerk
	_ = h.store.PutMember(ctx, dm)
	st, body, _ = h.do("POST", "/api/v1/businesses", map[string]any{"name": "Business E", "title": "Clerk"})
	if st != 200 {
		t.Fatalf("create E %d %v", st, body)
	}
	e2 := body["business"].(map[string]any)["id"].(string)
	em, _ := h.store.GetMember(ctx, e2, e.uid)
	em.Role = store.RoleClerk
	_ = h.store.PutMember(ctx, em)
	savePart(t, h, e2, "signature", 8)
	savePart(t, h, e.b, "signature", 3)

	// Without 2FA, Thandi cannot open B (Admin needs 2FA) but can open D (Clerk).
	set2FA(t, h, "thandi@example.co.za", false)
	ids := sourceIDs(sources(t, h, d, "signature"))
	if has(ids, e.b) || !has(ids, e2) {
		t.Fatalf("without 2FA, B (Admin) must be hidden and E (Clerk) offered: %v", ids)
	}
	if st, _, _ := h.do("POST", "/api/v1/businesses/"+d+"/specimen/copy", map[string]any{"part": "signature", "sourceBusinessId": e.b}); st != 404 {
		t.Fatalf("copy from a source that needs 2FA should be refused, got %d", st)
	}
	// Target that needs 2FA cannot be opened at all without it.
	if st, _, _ := h.do("GET", "/api/v1/businesses/"+e.b+"/specimen/copy-sources?part=signature", nil); st != 403 {
		t.Fatalf("target needing 2FA should be 403 without 2FA, got %d", st)
	}
	set2FA(t, h, "thandi@example.co.za", true)
	ids = sourceIDs(sources(t, h, d, "signature"))
	if !has(ids, e.b) || !has(ids, e2) {
		t.Fatalf("with 2FA both sources should be offered: %v", ids)
	}
	_ = ctx
}
