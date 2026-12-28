package httpapi

import (
	"bytes"
	"encoding/json"
	"context"
	"os/exec"
	"strings"
	"testing"
)

func pdfText(t *testing.T, raw []byte) string {
	t.Helper()
	cmd := exec.Command("pdftotext", "-", "-")
	cmd.Stdin = bytes.NewReader(raw)
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("pdftotext: %v", err)
	}
	return string(out)
}

// signOne sends a package to a client, has the client sign, and countersigns for the business.
func signOne(t *testing.T, h *harness, biz, tmpl, name string) (pkgID string, signed []byte) {
	t.Helper()
	st, body, _ := h.do("POST", "/api/v1/businesses/"+biz+"/packages", map[string]any{
		"name": name, "templateIds": []string{tmpl}, "clientName": "Lerato Nkosi",
	})
	if st != 200 {
		t.Fatalf("draft %d %v", st, body)
	}
	pkgID = body["package"].(map[string]any)["id"].(string)
	st, body, _ = h.do("POST", "/api/v1/businesses/"+biz+"/packages/"+pkgID+"/send", map[string]any{})
	if st != 200 {
		t.Fatalf("send %d %v", st, body)
	}
	code := body["package"].(map[string]any)["shortCode"].(string)
	st, _, _ = h.do("POST", "/api/v1/sign/"+code+"/consent", map[string]any{})
	if st != 200 {
		t.Fatalf("consent %d", st)
	}
	sig := makeTestPNGDataURL(t, 80, 24, false)
	st, body, _ = h.do("POST", "/api/v1/sign/"+code+"/marks", map[string]any{"fieldId": "sig1", "kind": "signature", "method": "draw", "imagePng": sig})
	if st != 200 {
		t.Fatalf("mark %d %v", st, body)
	}
	st, body, _ = h.do("POST", "/api/v1/sign/"+code+"/marks/all", map[string]any{"kind": "signature", "method": "draw", "imagePng": sig})
	if st != 200 {
		t.Fatalf("marks %d %v", st, body)
	}
	st, body, _ = h.do("POST", "/api/v1/sign/"+code+"/complete", map[string]any{})
	if st != 200 {
		t.Fatalf("complete %d %v", st, body)
	}
	st, body, _ = h.do("POST", "/api/v1/businesses/"+biz+"/packages/"+pkgID+"/countersign", map[string]any{})
	if st != 200 {
		t.Fatalf("countersign %d %v", st, body)
	}
	st, _, signed = h.do("GET", "/api/v1/businesses/"+biz+"/packages/"+pkgID+"/pdf", nil)
	if st != 200 || !bytes.HasPrefix(signed, []byte("%PDF-")) {
		t.Fatalf("download %d", st)
	}
	return pkgID, signed
}

func auditNames(t *testing.T, h *harness, biz, pkg string) []string {
	t.Helper()
	st, body, _ := h.do("GET", "/api/v1/businesses/"+biz+"/packages/"+pkg+"/audit", nil)
	if st != 200 {
		t.Fatalf("audit %d %v", st, body)
	}
	var names []string
	for _, e := range body["events"].([]any) {
		ev := e.(map[string]any)
		if n, _ := ev["name"].(string); n != "" {
			names = append(names, ev["action"].(string)+"="+n)
		}
	}
	return names
}

func TestProfileNameChangeReachesMembershipsAndKeepsSignedRecords(t *testing.T) {
	h := newHarness(t)
	biz, _ := h.readyAdmin()
	me, _ := h.store.GetUserByEmail(context.Background(), "thandi@example.co.za")
	_, _, _ = h.do("POST", "/api/v1/businesses/"+biz+"/members/"+me.ID+"/specimen/enable", map[string]any{})
	st, body, _ := h.do("POST", "/api/v1/businesses/"+biz+"/specimen", map[string]any{
		"method": "draw", "signaturePng": makeTestPNGDataURL(t, 80, 24, false), "initialsPng": makeTestPNGDataURL(t, 30, 20, false),
	})
	if st != 200 {
		t.Fatalf("specimen %d %v", st, body)
	}
	st, body, _ = h.do("POST", "/api/v1/businesses/"+biz+"/templates", map[string]any{
		"name": "Service Agreement", "kind": "html", "bodyHtml": "<h2>Agreement</h2><p>Terms</p>",
		"viewableByTitles": []string{"Administrator"}, "signingTitles": []string{"Administrator"},
		"fields": []map[string]any{{"id": "sig1", "type": "signature", "party": "client", "label": "Signature"}},
	})
	if st != 200 {
		t.Fatalf("template %d %v", st, body)
	}
	tmpl := body["template"].(map[string]any)["id"].(string)

	// A second business owned by the same person, to prove every membership is updated.
	st, body, _ = h.do("POST", "/api/v1/businesses", map[string]any{"name": "Second Business", "title": "Director"})
	if st != 200 {
		t.Fatalf("second business %d %v", st, body)
	}
	biz2 := body["business"].(map[string]any)["id"].(string)

	pkgBefore, pdfBefore := signOne(t, h, biz, tmpl, "Before rename")
	textBefore := pdfText(t, pdfBefore)
	if !strings.Contains(textBefore, "Thandi Mokoena") {
		t.Fatalf("signed PDF before rename should show the old name:\n%s", textBefore)
	}
	auditBefore := strings.Join(auditNames(t, h, biz, pkgBefore), ",")
	auditCountBefore := len(auditNames(t, h, biz, pkgBefore))
	if !strings.Contains(auditBefore, "Thandi Mokoena") {
		t.Fatalf("audit before rename should show the old name: %s", auditBefore)
	}
	pkgRec, _ := h.store.GetPackage(context.Background(), biz, pkgBefore)
	createdByBefore := pkgRec.CreatedByName

	// Same rules as sign-up.
	for _, bad := range []string{"", "Thandi", "Erc 9922", "Test User", "aaaa aaaa"} {
		st, body, _ = h.do("PATCH", "/api/v1/auth/profile", map[string]string{"fullName": bad})
		if st != 400 {
			t.Fatalf("name %q should be rejected, got %d %v", bad, st, body)
		}
	}
	u, _ := h.store.GetUser(context.Background(), me.ID)
	if u.FullName != "Thandi Mokoena" {
		t.Fatalf("rejected name changed the user to %q", u.FullName)
	}

	st, body, _ = h.do("PATCH", "/api/v1/auth/profile", map[string]string{"fullName": "  Thandi   Mokoena-Dlamini "})
	if st != 200 {
		t.Fatalf("rename %d %v", st, body)
	}
	if got := body["user"].(map[string]any)["fullName"]; got != "Thandi Mokoena-Dlamini" {
		t.Fatalf("response name %v", got)
	}
	u, _ = h.store.GetUser(context.Background(), me.ID)
	if u.FullName != "Thandi Mokoena-Dlamini" {
		t.Fatalf("stored user name %q", u.FullName)
	}
	for _, b := range []string{biz, biz2} {
		m, err := h.store.GetMember(context.Background(), b, me.ID)
		if err != nil || m.Name != "Thandi Mokoena-Dlamini" {
			t.Fatalf("member copy in %s is %q (%v)", b, m.Name, err)
		}
	}
	st, body, _ = h.do("GET", "/api/v1/businesses/"+biz+"/members", nil)
	if st != 200 || !strings.Contains(string(mustJSONBytes(body)), "Thandi Mokoena-Dlamini") {
		t.Fatalf("team list %d %v", st, body)
	}
	st, body, _ = h.do("GET", "/api/v1/auth/me", nil)
	if st != 200 || strings.Contains(string(mustJSONBytes(body["memberships"])), "\"name\":\"Thandi Mokoena\"") {
		t.Fatalf("me memberships still old %d %v", st, body["memberships"])
	}

	// Records made before the change keep the old name.
	st, _, pdfAgain := h.do("GET", "/api/v1/businesses/"+biz+"/packages/"+pkgBefore+"/pdf", nil)
	if st != 200 || !bytes.Equal(pdfAgain, pdfBefore) {
		t.Fatalf("finished PDF changed after rename (status %d)", st)
	}
	if strings.Contains(pdfText(t, pdfAgain), "Mokoena-Dlamini") {
		t.Fatalf("finished PDF shows the new name")
	}
	if got := strings.Join(auditNames(t, h, biz, pkgBefore)[:auditCountBefore], ","); got != auditBefore {
		t.Fatalf("audit changed after rename:\n%s\n%s", auditBefore, got)
	}
	pkgRec, _ = h.store.GetPackage(context.Background(), biz, pkgBefore)
	if pkgRec.CreatedByName != createdByBefore || createdByBefore != "Thandi Mokoena" {
		t.Fatalf("signature record createdByName %q -> %q", createdByBefore, pkgRec.CreatedByName)
	}

	// A business signature made after the change uses the new name.
	pkgAfter, pdfAfter := signOne(t, h, biz, tmpl, "After rename")
	textAfter := pdfText(t, pdfAfter)
	if !strings.Contains(textAfter, "Thandi Mokoena-Dlamini") {
		t.Fatalf("signed PDF after rename should show the new name:\n%s", textAfter)
	}
	auditAfter := strings.Join(auditNames(t, h, biz, pkgAfter), ",")
	if !strings.Contains(auditAfter, "Mokoena-Dlamini") || strings.Contains(auditAfter, "=Thandi Mokoena,") || strings.HasSuffix(auditAfter, "=Thandi Mokoena") {
		t.Fatalf("audit after rename: %s", auditAfter)
	}
	later := auditNames(t, h, biz, pkgBefore)[auditCountBefore:]
	t.Logf("entries added to the old package after rename (the download above): %v", later)
	t.Logf("audit before: %s", auditBefore)
	t.Logf("audit after: %s", auditAfter)
}

func TestProfileRejectsAPIKeysAndSignedOut(t *testing.T) {
	h := newHarness(t)
	biz, _ := h.readyAdmin()
	st, body, _ := h.do("POST", "/api/v1/businesses/"+biz+"/apikeys", map[string]any{"name": "profile test key", "role": "Admin"})
	if st != 200 {
		t.Fatalf("create key %d %v", st, body)
	}
	key, _ := body["secret"].(string)
	if key == "" {
		key, _ = body["key"].(string)
	}
	if key == "" {
		t.Fatalf("no key secret in response")
	}
	st, body = h.doKey("PATCH", "/api/v1/auth/profile", key, map[string]string{"fullName": "Key Holder Name"})
	if st != 403 || body["code"] != "session_required" {
		t.Fatalf("API key should not change a profile, got %d %v", st, body)
	}
	u, _ := h.store.GetUserByEmail(context.Background(), "thandi@example.co.za")
	if u.FullName != "Thandi Mokoena" {
		t.Fatalf("API key changed the name to %q", u.FullName)
	}
	saved := h.cookie
	h.cookie = nil
	st, _, _ = h.do("PATCH", "/api/v1/auth/profile", map[string]string{"fullName": "Nobody Here"})
	if st != 401 && st != 403 {
		t.Fatalf("signed out should be refused, got %d", st)
	}
	t.Logf("signed out profile change: %d", st)
	h.cookie = saved
}

func mustJSONBytes(v any) []byte {
	b, _ := json.Marshal(v)
	return b
}
