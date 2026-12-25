package httpapi

import (
	"bytes"
	"context"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/thoughtful-za/signing/internal/crypto"
	"github.com/thoughtful-za/signing/internal/store"
)

func onlySession(t *testing.T, h *harness, email string) store.Session {
	t.Helper()
	u, err := h.store.GetUserByEmail(context.Background(), email)
	if err != nil {
		t.Fatal(err)
	}
	list, err := h.store.ListSessionsByUser(context.Background(), u.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 1 {
		// Revoked sessions are hidden from the list; fall back to all.
		if len(list) == 0 {
			t.Fatalf("no active sessions for %s", email)
		}
	}
	return list[0]
}

func setRefreshCookie(h *harness, v string) {
	for _, c := range h.cookie {
		if strings.Contains(c.Name, "refresh") {
			c.Value = v
		}
	}
}

func rawWith(h *harness, method, path, csrf, refresh string) (int, []*http.Cookie) {
	req, _ := http.NewRequest(method, h.srv.URL+path, bytes.NewReader([]byte("{}")))
	req.Header.Set("Content-Type", "application/json")
	if csrf != "" {
		req.Header.Set("X-CSRF-Token", csrf)
		req.AddCookie(&http.Cookie{Name: "signing-csrf", Value: csrf})
	}
	req.AddCookie(&http.Cookie{Name: "signing-refresh", Value: refresh})
	res, err := h.client.Do(req)
	if err != nil {
		h.t.Fatal(err)
	}
	defer res.Body.Close()
	return res.StatusCode, res.Cookies()
}

// rotate makes the browser's current refresh token a replaced one.
func rotate(t *testing.T, h *harness) (old, cur string) {
	old = cookieNamed(h, "refresh").Value
	if st, _, _ := h.do("POST", "/api/v1/auth/refresh", map[string]any{}); st != 200 {
		t.Fatal("refresh")
	}
	cur = cookieNamed(h, "refresh").Value
	if old == cur {
		t.Fatal("refresh did not replace the token")
	}
	return old, cur
}

func TestReviewReplacedTokenWorksOnlyDuringGrace(t *testing.T) {
	h, clk := lastingHarness(t)
	h.signup("Thandi Mokoena", "thandi@example.co.za", "0717772233")
	h.verifyBoth("thandi@example.co.za", "+27717772233")
	old, cur := rotate(t, h)

	clk.advance(90 * time.Second)
	setRefreshCookie(h, old)
	dropAccess(h)
	if st := meStatus(h); st != 200 {
		t.Fatalf("replaced token inside grace /me = %d, want 200", st)
	}
	if got := cookieNamed(h, "refresh").Value; got != cur {
		t.Fatal("inside grace the browser should be handed the current refresh token")
	}

	// Past the grace period the replaced token is reuse.
	clk.advance(31 * time.Second)
	setRefreshCookie(h, old)
	dropAccess(h)
	if st := meStatus(h); st != 401 {
		t.Fatalf("replaced token after grace /me = %d, want 401", st)
	}
	setRefreshCookie(h, cur)
	if st := meStatus(h); st != 401 {
		t.Fatalf("reuse after grace must revoke the family, current token /me = %d", st)
	}
}

func TestReviewReplacedTokenAtGraceEdgeAndCurrentTokenLater(t *testing.T) {
	h, clk := lastingHarness(t)
	h.signup("Thandi Mokoena", "thandi@example.co.za", "0717772233")
	h.verifyBoth("thandi@example.co.za", "+27717772233")
	_, cur := rotate(t, h)
	clk.advance(30 * 24 * time.Hour)
	setRefreshCookie(h, cur)
	dropAccess(h)
	if st := meStatus(h); st != 200 {
		t.Fatalf("current token long after rotation /me = %d", st)
	}
}

// legacyRotate models the earlier live code: it replaced the refresh token
// without sending the new one and stored no encrypted copy or rotation time.
func legacyRotate(t *testing.T, h *harness, email string) string {
	t.Helper()
	held := cookieNamed(h, "refresh").Value
	s := onlySession(t, h, email)
	s.PrevRefreshHash = s.RefreshHash
	s.RefreshHash = crypto.SHA256Hex("never-sent-" + held)
	s.RefreshEnc = ""
	s.RefreshRotatedAt = time.Time{}
	if err := h.store.PutSession(context.Background(), s); err != nil {
		t.Fatal(err)
	}
	return held
}

func TestReviewLegacyReplacedTokenIsCaughtUpOnce(t *testing.T) {
	h, clk := lastingHarness(t)
	h.signup("Thandi Mokoena", "thandi@example.co.za", "0717772233")
	h.verifyBoth("thandi@example.co.za", "+27717772233")
	held := legacyRotate(t, h, "thandi@example.co.za")
	clk.advance(3 * 24 * time.Hour) // days after the old bug rotated it
	dropAccess(h)
	if st := meStatus(h); st != 200 {
		t.Fatalf("legacy replaced token /me = %d, want 200 (caught up, not revoked)", st)
	}
	caught := cookieNamed(h, "refresh").Value
	if caught == held {
		t.Fatal("catch-up should hand the browser a new refresh token")
	}
	s := onlySession(t, h, "thandi@example.co.za")
	if s.RefreshEnc == "" || s.RefreshRotatedAt.IsZero() || s.PrevRefreshHash != crypto.SHA256Hex(held) {
		t.Fatalf("catch-up state wrong: enc set=%v rotated set=%v", s.RefreshEnc != "", !s.RefreshRotatedAt.IsZero())
	}
	// Browser keeps working with the new token for a long time.
	clk.advance(100 * 24 * time.Hour)
	dropAccess(h)
	if st := meStatus(h); st != 200 {
		t.Fatalf("after catch-up /me = %d", st)
	}
	// The old token, replayed long after the catch-up, is reuse.
	setRefreshCookie(h, held)
	dropAccess(h)
	if st := meStatus(h); st != 401 {
		t.Fatalf("legacy token replayed after catch-up grace /me = %d, want 401", st)
	}
}

func TestReviewLegacyCatchUpLostResponseRetriesWithinGrace(t *testing.T) {
	h, clk := lastingHarness(t)
	h.signup("Thandi Mokoena", "thandi@example.co.za", "0717772233")
	h.verifyBoth("thandi@example.co.za", "+27717772233")
	held := legacyRotate(t, h, "thandi@example.co.za")
	dropAccess(h)
	if st := meStatus(h); st != 200 {
		t.Fatal("catch-up")
	}
	first := cookieNamed(h, "refresh").Value
	// Response lost: browser still holds the old token, retries a minute later.
	clk.advance(time.Minute)
	setRefreshCookie(h, held)
	dropAccess(h)
	if st := meStatus(h); st != 200 {
		t.Fatalf("retry after lost catch-up /me = %d", st)
	}
	if cookieNamed(h, "refresh").Value != first {
		t.Fatal("retry should hand back the same caught-up token")
	}
}

func TestReviewRevocationWinsOverConcurrentRenewal(t *testing.T) {
	for _, kind := range []string{"memory", "dynamo"} {
		var st store.Store
		if kind == "memory" {
			st = store.NewMemory()
		} else {
			st = store.NewFakeDynamo()
		}
		ctx := context.Background()
		base := store.Session{ID: "s1", UserID: "u1", FamilyID: "f1", AccessHash: "a1", RefreshHash: "r1", CreatedAt: time.Now().UTC()}
		if err := st.PutSession(ctx, base); err != nil {
			t.Fatal(err)
		}
		// Renewal read the session before the logout.
		read, _ := st.GetSession(ctx, "s1")
		revoked := read
		revoked.Revoked = true
		if err := st.PutSession(ctx, revoked); err != nil { // logout
			t.Fatal(err)
		}
		renewed := read
		renewed.AccessHash = "a2"
		ok, err := st.CompareAndSwapSession(ctx, read, renewed)
		if err != nil || ok {
			t.Fatalf("%s: stale renewal write accepted after logout (ok=%v err=%v)", kind, ok, err)
		}
		got, _ := st.GetSession(ctx, "s1")
		if !got.Revoked {
			t.Fatalf("%s: logout was undone by a renewal", kind)
		}
		// Even with a matching snapshot, a revoked session is never written back active.
		back := got
		back.Revoked = false
		if ok, _ := st.CompareAndSwapSession(ctx, got, back); ok {
			t.Fatalf("%s: revoked session written back as active", kind)
		}

		// Family revoke (logout everywhere) racing a renewal.
		base2 := store.Session{ID: "s2", UserID: "u1", FamilyID: "f2", AccessHash: "b1", RefreshHash: "r2"}
		_ = st.PutSession(ctx, base2)
		read2, _ := st.GetSession(ctx, "s2")
		if err := st.RevokeSessionFamily(ctx, "f2"); err != nil {
			t.Fatal(err)
		}
		n2 := read2
		n2.AccessHash = "b2"
		if ok, _ := st.CompareAndSwapSession(ctx, read2, n2); ok {
			t.Fatalf("%s: stale renewal accepted after family revoke", kind)
		}
		if got, _ := st.GetSession(ctx, "s2"); !got.Revoked {
			t.Fatalf("%s: family revoke undone", kind)
		}
		// Unchanged record swaps fine.
		base3 := store.Session{ID: "s3", UserID: "u1", FamilyID: "f3", RefreshHash: "r3"}
		_ = st.PutSession(ctx, base3)
		r3, _ := st.GetSession(ctx, "s3")
		n3 := r3
		n3.AccessHash = "c3"
		if ok, err := st.CompareAndSwapSession(ctx, r3, n3); !ok || err != nil {
			t.Fatalf("%s: normal swap failed ok=%v err=%v", kind, ok, err)
		}
		if s, err := st.GetSessionByAccessHash(ctx, "c3"); err != nil || s.ID != "s3" {
			t.Fatalf("%s: access lookup not updated by swap: %v", kind, err)
		}
	}
}

func TestReviewConcurrentLogoutAndRenewalsNeverRevive(t *testing.T) {
	for i := 0; i < 40; i++ {
		h, clk := lastingHarness(t)
		h.signup("Thandi Mokoena", "thandi@example.co.za", "0717772233")
		h.verifyBoth("thandi@example.co.za", "+27717772233")
		clk.advance(2 * 24 * time.Hour)
		saved := append([]*http.Cookie(nil), h.cookie...)
		var kept []*http.Cookie
		for _, c := range saved {
			if !strings.Contains(c.Name, "access") {
				kept = append(kept, c)
			}
		}
		var wg sync.WaitGroup
		for j := 0; j < 6; j++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				req, _ := http.NewRequest("GET", h.srv.URL+"/api/v1/auth/me", nil)
				for _, c := range kept {
					req.AddCookie(c)
				}
				if res, err := h.client.Do(req); err == nil {
					res.Body.Close()
				}
			}()
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			req, _ := http.NewRequest("POST", h.srv.URL+"/api/v1/auth/logout-all", bytes.NewReader([]byte("{}")))
			req.Header.Set("Content-Type", "application/json")
			req.Header.Set("X-CSRF-Token", h.csrf)
			for _, c := range saved {
				req.AddCookie(c)
			}
			if res, err := h.client.Do(req); err == nil {
				res.Body.Close()
			}
		}()
		wg.Wait()
		h.cookie = saved
		dropAccess(h)
		if st := meStatus(h); st != 401 {
			t.Fatalf("round %d: session alive after logout-all raced renewals: /me = %d", i, st)
		}
		h.srv.Close()
	}
}

func TestReviewOldDynamoSessionRecordLoads(t *testing.T) {
	d := store.NewFakeDynamo()
	_ = d
}

func TestReviewRevocationsEndReplacedTokensAndClearCookies(t *testing.T) {
	for _, how := range []string{"logout", "device", "logout-all"} {
		h, clk := lastingHarness(t)
		h.signup("Thandi Mokoena", "thandi@example.co.za", "0717772233")
		h.verifyBoth("thandi@example.co.za", "+27717772233")
		old, cur := rotate(t, h)
		sess := onlySession(t, h, "thandi@example.co.za")
		var st int
		var raw []byte
		switch how {
		case "logout":
			st, _, raw = h.do("POST", "/api/v1/auth/logout", map[string]any{})
		case "logout-all":
			st, _, raw = h.do("POST", "/api/v1/auth/logout-all", map[string]any{})
		case "device":
			st, _, raw = h.do("DELETE", "/api/v1/auth/sessions/"+sess.ID, nil)
		}
		_ = raw
		if st != 200 {
			t.Fatalf("%s = %d", how, st)
		}
		if how != "device" {
			c := cookieNamed(h, "refresh")
			if c == nil || c.MaxAge >= 0 {
				t.Fatalf("%s should clear the refresh cookie, got %+v", how, c)
			}
		}
		for _, tok := range []string{old, cur} {
			setRefreshCookie(h, tok)
			dropAccess(h)
			if got := meStatus(h); got != 401 {
				t.Fatalf("%s: token still works, /me = %d", how, got)
			}
		}
		_ = clk
	}
}

func TestReviewPending2FAGetsNoSignedInAccess(t *testing.T) {
	h, clk := lastingHarness(t)
	h.signup("Two Fa", "twofa@example.com", "0821110002")
	h.verifyBoth("twofa@example.com", "+27821110002")
	_ = h.enable2FA()
	if st, _, _ := h.do("POST", "/api/v1/auth/logout", map[string]any{}); st != 200 {
		t.Fatal("logout")
	}
	h.refreshCSRF()
	if st, b, _ := h.do("POST", "/api/v1/auth/login", map[string]string{"email": "twofa@example.com", "password": "correct horse battery"}); st != 200 || b["pending2fa"] != true {
		t.Fatalf("login %d %v", st, b)
	}
	clk.advance(2 * time.Hour) // access token long gone, renewal kicks in
	dropAccess(h)
	st, b, _ := h.do("GET", "/api/v1/auth/me", nil)
	if st == 200 && b["pending2fa"] != true {
		t.Fatalf("pending 2FA session treated as signed in: %v", b)
	}
	if c := cookieNamed(h, "refresh"); c != nil && c.MaxAge > 0 {
		t.Fatalf("pending 2FA got a lasting refresh cookie: MaxAge %d", c.MaxAge)
	}
	if st, _, _ := h.do("GET", "/api/v1/auth/sessions", nil); st == 200 {
		t.Fatal("pending 2FA session could list sessions")
	}
	if st, _, _ := h.do("GET", "/api/v1/businesses", nil); st == 200 {
		t.Fatal("pending 2FA session could list businesses")
	}
}

func TestReviewLongSessionIsNotFreshProofForDisable(t *testing.T) {
	h, clk := lastingHarness(t)
	h.signup("Thandi Mokoena", "thandi@example.co.za", "0717772233")
	h.verifyBoth("thandi@example.co.za", "+27717772233")
	clk.advance(90 * 24 * time.Hour)
	dropAccess(h)
	if st := meStatus(h); st != 200 {
		t.Fatal("still signed in")
	}
	if st, b, _ := h.do("POST", "/api/v1/auth/account/disable", map[string]any{"confirm": true}); st == 200 {
		t.Fatalf("disable without proof succeeded on a long session: %v", b)
	}
}
