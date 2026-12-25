package httpapi

import (
	"context"
	"strings"
	"testing"
)

// clientSigns sends a package from a template and has the client sign and
// finish it. It returns the package id and its status afterwards.
func clientSigns(t *testing.T, h *harness, bizID, tmplID, name string, pin string) (string, string) {
	t.Helper()
	body := map[string]any{"name": name, "templateIds": []string{tmplID}, "clientName": "Lerato Dube"}
	if pin != "" {
		body["pin"] = pin
	}
	st, res, _ := h.do("POST", "/api/v1/businesses/"+bizID+"/packages", body)
	if st != 200 {
		t.Fatalf("draft %d %v", st, res)
	}
	pkgID := res["package"].(map[string]any)["id"].(string)
	st, res, _ = h.do("POST", "/api/v1/businesses/"+bizID+"/packages/"+pkgID+"/send", map[string]any{})
	if st != 200 {
		t.Fatalf("send %d %v", st, res)
	}
	code := res["package"].(map[string]any)["shortCode"].(string)
	if pin != "" {
		h.do("POST", "/api/v1/sign/"+code+"/consent", map[string]any{"pin": pin})
	} else {
		h.do("POST", "/api/v1/sign/"+code+"/consent", map[string]any{})
	}
	mark := map[string]any{"kind": "signature", "method": "draw", "imagePng": markPNG(t, 80, 24, 4)}
	if pin != "" {
		mark["pin"] = pin
	}
	mark["fieldId"] = "sig1"
	st, res, _ = h.do("POST", "/api/v1/sign/"+code+"/marks", mark)
	if st != 200 {
		t.Fatalf("client marks %d %v", st, res)
	}
	done := map[string]any{}
	if pin != "" {
		done["pin"] = pin
	}
	st, res, _ = h.do("POST", "/api/v1/sign/"+code+"/complete", done)
	if st != 200 {
		t.Fatalf("client complete %d %v", st, res)
	}
	return pkgID, packageStatus(t, h, bizID, pkgID)
}

func packageStatus(t *testing.T, h *harness, bizID, pkgID string) string {
	t.Helper()
	p, err := h.store.GetPackage(context.Background(), bizID, pkgID)
	if err != nil {
		t.Fatal(err)
	}
	return p.Status
}

func packageCompanySigner(t *testing.T, h *harness, bizID, pkgID string) string {
	t.Helper()
	p, err := h.store.GetPackage(context.Background(), bizID, pkgID)
	if err != nil {
		t.Fatal(err)
	}
	return p.CompanySignedBy
}

// addMemberSecret invites and joins a member who has 2FA on, and returns their
// authenticator secret so the test can sign in as them.
func (h *harness) addMemberSecret(biz, name, email, phone, title, role string) string {
	h.t.Helper()
	status, body, _ := h.do("POST", "/api/v1/businesses/"+biz+"/invites", map[string]string{"email": email, "name": name, "title": title, "role": role})
	if status != 200 {
		h.t.Fatalf("invite %d %v", status, body)
	}
	link := ""
	for _, m := range h.notify.Messages {
		if m.Subject == "Invitation to Signing.co.za" && m.To == email {
			link = m.Body[strings.LastIndex(m.Body, "/invite/")+len("/invite/"):]
		}
	}
	token := strings.TrimSpace(link)
	adminCookies := h.cookie
	h.cookie = csrfOnly(h.cookie)
	h.signup(name, email, phone)
	digits := strings.ReplaceAll(strings.ReplaceAll(phone, " ", ""), "-", "")
	h.verifyBoth(email, "+27"+strings.TrimPrefix(digits, "0"))
	secret := h.enable2FA()
	status, body, _ = h.do("POST", "/api/v1/invites/"+token+"/accept", map[string]string{})
	if status != 200 {
		h.t.Fatalf("accept %d %v", status, body)
	}
	h.cookie = adminCookies
	for _, c := range csrfOnly(adminCookies) {
		h.csrf = c.Value
	}
	return secret
}

func saveBothParts(t *testing.T, h *harness, bizID string) {
	t.Helper()
	if st, body, _ := h.do("POST", "/api/v1/businesses/"+bizID+"/specimen", map[string]any{"method": "draw", "part": "signature", "signaturePng": markPNG(t, 120, 40, 3)}); st != 200 {
		t.Fatalf("save signature while not enabled %d %v", st, body)
	}
	if st, body, _ := h.do("POST", "/api/v1/businesses/"+bizID+"/specimen", map[string]any{"method": "upload", "part": "initials", "initialsPng": markPNG(t, 50, 40, 5)}); st != 200 {
		t.Fatalf("save initials while not enabled %d %v", st, body)
	}
}

func TestSpecimenCanBeSavedBeforeItIsEnabled(t *testing.T) {
	h := newHarness(t)
	bizID, _ := h.readyAdmin()
	me := h.memberID(bizID, "thandi@example.co.za")

	saveBothParts(t, h, bizID)
	// Full save (both images in one request) also works while not enabled.
	if st, body, _ := h.do("POST", "/api/v1/businesses/"+bizID+"/specimen", map[string]any{"method": "draw", "signaturePng": markPNG(t, 120, 40, 7), "initialsPng": markPNG(t, 50, 40, 8)}); st != 200 {
		t.Fatalf("full save while not enabled %d %v", st, body)
	}
	// Replace again.
	saveBothParts(t, h, bizID)

	cur := currentSpecimen(t, h, bizID)
	if cur["specimenEnabled"] != false || cur["signaturePng"] == "" || cur["initialsPng"] == "" {
		t.Fatalf("expected saved images with Specimen still off: %v", cur)
	}
	if cur["role"] != "Admin" || cur["userId"] != me || cur["totpEnabled"] != true {
		t.Fatalf("GET specimen should report role, userId and 2FA: %v", cur)
	}
	spec, err := h.store.GetSpecimen(context.Background(), bizID, me)
	if err != nil {
		t.Fatal(err)
	}
	if spec.Enabled {
		t.Fatalf("saving while not enabled must not mark the stored Specimen enabled")
	}
	m, _ := h.store.GetMember(context.Background(), bizID, me)
	if m.SpecimenEnabled {
		t.Fatalf("saving must not enable the member's Specimen")
	}
	st, hist, _ := h.do("GET", "/api/v1/businesses/"+bizID+"/specimen/history", nil)
	if st != 200 || len(hist["versions"].([]any)) != 5 {
		t.Fatalf("history %d %v", st, hist)
	}

	// Other rules still apply while not enabled: typed is refused.
	if st, body, _ := h.do("POST", "/api/v1/businesses/"+bizID+"/specimen", map[string]any{"method": "typed", "part": "signature", "signaturePng": markPNG(t, 120, 40, 3)}); st != 400 {
		t.Fatalf("typed should still be refused, got %d %v", st, body)
	}
	// Signed out is still refused.
	anon := newHarness(t)
	if st, _, _ := anon.do("POST", "/api/v1/businesses/"+bizID+"/specimen", map[string]any{"method": "draw", "part": "signature", "signaturePng": markPNG(t, 120, 40, 3)}); st != 401 {
		t.Fatalf("signed-out save should be 401, got %d", st)
	}
}

// signInAs switches the harness session to another made-up account.
func signInAs(t *testing.T, h *harness, email, secret string) {
	t.Helper()
	h.cookie = csrfOnly(h.cookie)
	st, body, _ := h.do("POST", "/api/v1/auth/login", map[string]string{"email": email, "password": "correct horse battery"})
	if st != 200 {
		t.Fatalf("login %s %d %v", email, st, body)
	}
	if body["pending2fa"] == true {
		if st, b, _ := h.do("POST", "/api/v1/auth/2fa/login", map[string]string{"code": totpNow(t, secret)}); st != 200 {
			t.Fatalf("2fa login %s %d %v", email, st, b)
		}
	}
	h.refreshCSRF()
}

func set2FA(t *testing.T, h *harness, email string, on bool) {
	t.Helper()
	u, err := h.store.GetUserByEmail(context.Background(), email)
	if err != nil {
		t.Fatal(err)
	}
	u.TOTPEnabled = on
	if err := h.store.PutUser(context.Background(), u); err != nil {
		t.Fatal(err)
	}
}

// Every role can save, read and swap back their own Specimen, whether or not it
// is enabled and whether or not they have 2FA, unless the wider rule that a
// role needs 2FA to open the business stops them first.
func TestSpecimenSaveForEveryRoleWithAndWithout2FA(t *testing.T) {
	for _, role := range []string{"Admin", "Manager", "Filer", "Clerk"} {
		for _, with2FA := range []bool{true, false} {
			for _, enabled := range []bool{false, true} {
				name := role + "/2fa=" + map[bool]string{true: "on", false: "off"}[with2FA] + "/enabled=" + map[bool]string{true: "yes", false: "no"}[enabled]
				t.Run(name, func(t *testing.T) {
					h := newHarness(t)
					bizID, adminSecret := h.readyAdmin()
					email := "thandi@example.co.za"
					secret := adminSecret
					if role != "Admin" {
						email = strings.ToLower(role) + "@example.co.za"
						secret = h.addMemberSecret(bizID, role+" Person", email, "071 555 0102", role, role)
					}
					uid := h.memberID(bizID, email)
					if enabled {
						if st, body, _ := h.do("POST", "/api/v1/businesses/"+bizID+"/members/"+uid+"/specimen/enable", map[string]any{}); st != 200 {
							t.Fatalf("enable %d %v", st, body)
						}
					}
					if role != "Admin" {
						signInAs(t, h, email, secret)
					}
					if !with2FA {
						set2FA(t, h, email, false)
					}

					st, body, _ := h.do("POST", "/api/v1/businesses/"+bizID+"/specimen", map[string]any{"method": "draw", "part": "signature", "signaturePng": markPNG(t, 120, 40, 3)})
					roleNeeds2FA := role != "Clerk" || enabled
					if !with2FA && roleNeeds2FA {
						// Wider rule: this role needs 2FA to open the business at all.
						if st != 403 {
							t.Fatalf("expected the business 2FA rule to apply, got %d %v", st, body)
						}
						t.Logf("%s: blocked by the business-wide 2FA rule (%d %v)", name, st, body)
						return
					}
					if st != 200 {
						t.Fatalf("save signature %d %v", st, body)
					}
					if st, body, _ := h.do("POST", "/api/v1/businesses/"+bizID+"/specimen", map[string]any{"method": "upload", "part": "initials", "initialsPng": markPNG(t, 50, 40, 5)}); st != 200 {
						t.Fatalf("save initials %d %v", st, body)
					}
					if st, body, _ := h.do("POST", "/api/v1/businesses/"+bizID+"/specimen", map[string]any{"method": "draw", "signaturePng": markPNG(t, 120, 40, 6), "initialsPng": markPNG(t, 50, 40, 7)}); st != 200 {
						t.Fatalf("full save %d %v", st, body)
					}
					st, cur, _ := h.do("GET", "/api/v1/businesses/"+bizID+"/specimen", nil)
					if st != 200 || cur["signaturePng"] == "" || cur["initialsPng"] == "" || cur["specimenEnabled"] != enabled || cur["role"] != role {
						t.Fatalf("read own specimen %d %v", st, cur)
					}
					st, hist, _ := h.do("GET", "/api/v1/businesses/"+bizID+"/specimen/history", nil)
					if st != 200 || len(hist["versions"].([]any)) != 3 {
						t.Fatalf("history %d %v", st, hist)
					}
					if st, body, _ := h.do("POST", "/api/v1/businesses/"+bizID+"/specimen/swap", map[string]any{"version": 1}); st != 200 {
						t.Fatalf("swap back %d %v", st, body)
					}
					// Image checks still apply.
					if st, _, _ := h.do("POST", "/api/v1/businesses/"+bizID+"/specimen", map[string]any{"method": "draw", "part": "signature", "signaturePng": whitePNG(t, 120, 40)}); st != 400 {
						t.Fatalf("blank image should be refused, got %d", st)
					}
					if st, _, _ := h.do("POST", "/api/v1/businesses/"+bizID+"/specimen", map[string]any{"method": "typed", "part": "signature", "signaturePng": markPNG(t, 120, 40, 3)}); st != 400 {
						t.Fatalf("typed should be refused, got %d", st)
					}
					// Enabling stays Admin only.
					if role != "Admin" && !enabled {
						if st, body, _ := h.do("POST", "/api/v1/businesses/"+bizID+"/members/"+uid+"/specimen/enable", map[string]any{}); st == 200 {
							t.Fatalf("%s enabled their own Specimen: %v", role, body)
						}
					}
					m, _ := h.store.GetMember(context.Background(), bizID, uid)
					if m.SpecimenEnabled != enabled {
						t.Fatalf("saving changed the enabled flag")
					}
				})
			}
		}
	}
}

func TestSavedButNotEnabledSpecimenIsNeverUsedOnDocuments(t *testing.T) {
	h := newHarness(t)
	bizID, _ := h.readyAdmin()
	me := h.memberID(bizID, "thandi@example.co.za")

	// Saved first, while not enabled.
	saveBothParts(t, h, bizID)

	st, body, _ := h.do("POST", "/api/v1/businesses/"+bizID+"/templates", map[string]any{
		"name": "Auto Agreement", "kind": "html", "bodyHtml": "<p>Auto</p>", "signingTitles": []string{"Administrator"},
		"autoSign": true, "expiryDays": 30,
		"fields": []map[string]any{{"id": "sig1", "type": "signature", "party": "client", "label": "Signature"}},
	})
	if st != 200 {
		t.Fatalf("auto template %d %v", st, body)
	}
	autoTmpl := body["template"].(map[string]any)["id"].(string)
	st, body, _ = h.do("POST", "/api/v1/businesses/"+bizID+"/templates", map[string]any{
		"name": "Review Agreement", "kind": "html", "bodyHtml": "<p>Review</p>", "signingTitles": []string{"Administrator"},
		"autoSign": false, "expiryDays": 30,
		"fields": []map[string]any{{"id": "sig1", "type": "signature", "party": "client", "label": "Signature"}},
	})
	if st != 200 {
		t.Fatalf("review template %d %v", st, body)
	}
	reviewTmpl := body["template"].(map[string]any)["id"].(string)

	// Title alerts still report the Specimen as off, even though it is saved.
	st, body, _ = h.do("GET", "/api/v1/businesses/"+bizID+"/alerts", nil)
	if st != 200 {
		t.Fatalf("alerts %d %v", st, body)
	}
	off := 0
	for _, a := range body["alerts"].([]any) {
		if a.(map[string]any)["reason"] == "specimen_off" {
			off++
		}
	}
	if off == 0 {
		t.Fatalf("a saved but not enabled Specimen must still raise the Specimen-off title alert: %v", body)
	}

	// Auto-sign must not use it.
	autoPkg, status := clientSigns(t, h, bizID, autoTmpl, "Auto 1", "")
	if status != "pending_review" || packageCompanySigner(t, h, bizID, autoPkg) != "" {
		t.Fatalf("auto-sign used a saved but not enabled Specimen: status %s signer %q", status, packageCompanySigner(t, h, bizID, autoPkg))
	}
	// Countersign must not use it.
	reviewPkg, status := clientSigns(t, h, bizID, reviewTmpl, "Review 1", "")
	if status != "pending_review" {
		t.Fatalf("review package status %s", status)
	}
	st, body, _ = h.do("POST", "/api/v1/businesses/"+bizID+"/packages/"+reviewPkg+"/countersign", map[string]any{})
	if st == 200 || packageCompanySigner(t, h, bizID, reviewPkg) != "" {
		t.Fatalf("countersign used a saved but not enabled Specimen: %d %v", st, body)
	}

	// Enabled later: now both may use the saved Specimen.
	if st, body, _ := h.do("POST", "/api/v1/businesses/"+bizID+"/members/"+me+"/specimen/enable", map[string]any{}); st != 200 {
		t.Fatalf("enable %d %v", st, body)
	}
	if cur := currentSpecimen(t, h, bizID); cur["specimenEnabled"] != true || cur["signaturePng"] == "" {
		t.Fatalf("after enable the saved Specimen should be enabled: %v", cur)
	}
	st, body, _ = h.do("POST", "/api/v1/businesses/"+bizID+"/packages/"+reviewPkg+"/countersign", map[string]any{})
	if st != 200 || packageCompanySigner(t, h, bizID, reviewPkg) != me {
		t.Fatalf("countersign after enabling %d %v", st, body)
	}
	autoPkg2, status := clientSigns(t, h, bizID, autoTmpl, "Auto 2", "")
	if status != "signed" || packageCompanySigner(t, h, bizID, autoPkg2) != me {
		t.Fatalf("auto-sign after enabling: status %s signer %q", status, packageCompanySigner(t, h, bizID, autoPkg2))
	}

	// Turned off again: the saved Specimen stays saved but is not used.
	if st, body, _ := h.do("POST", "/api/v1/businesses/"+bizID+"/members/"+me+"/specimen/disable", map[string]any{}); st != 200 {
		t.Fatalf("disable %d %v", st, body)
	}
	if cur := currentSpecimen(t, h, bizID); cur["specimenEnabled"] != false || cur["signaturePng"] == "" {
		t.Fatalf("after disable the Specimen should stay saved but be off: %v", cur)
	}
	autoPkg3, status := clientSigns(t, h, bizID, autoTmpl, "Auto 3", "")
	if status != "pending_review" || packageCompanySigner(t, h, bizID, autoPkg3) != "" {
		t.Fatalf("auto-sign used a Specimen after it was turned off: status %s", status)
	}
	reviewPkg3, _ := clientSigns(t, h, bizID, reviewTmpl, "Review 3", "")
	st, body, _ = h.do("POST", "/api/v1/businesses/"+bizID+"/packages/"+reviewPkg3+"/countersign", map[string]any{})
	if st == 200 || packageCompanySigner(t, h, bizID, reviewPkg3) != "" {
		t.Fatalf("countersign used a Specimen after it was turned off: %d %v", st, body)
	}
	// Saving again while off still works and still does not turn it on.
	saveBothParts(t, h, bizID)
	autoPkg4, status := clientSigns(t, h, bizID, autoTmpl, "Auto 4", "")
	if status != "pending_review" || packageCompanySigner(t, h, bizID, autoPkg4) != "" {
		t.Fatalf("saving while off made auto-sign use the Specimen: status %s", status)
	}
}
