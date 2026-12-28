
package httpapi

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/thoughtful-za/signing/internal/store"
)

func waitingPDFText(t *testing.T, data []byte) string {
	t.Helper()
	if _, err := exec.LookPath("pdftotext"); err != nil {
		t.Skip("pdftotext not installed")
	}
	dir := t.TempDir()
	in := filepath.Join(dir, "in.pdf")
	if err := os.WriteFile(in, data, 0o600); err != nil {
		t.Fatal(err)
	}
	out, err := exec.Command("pdftotext", "-layout", in, "-").Output()
	if err != nil {
		t.Fatalf("pdftotext: %v", err)
	}
	return string(out)
}

func auditActions(t *testing.T, f csFixture, pkgID string) []string {
	t.Helper()
	events, err := f.h.store.ListAudit(t.Context(), pkgID)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, e := range events {
		out = append(out, e.Action)
	}
	return out
}

func TestWaitingPDFShowsClientDetails(t *testing.T) {
	f := setupCountersignBiz(t)
	f.enableSpecimen(t)
	tmpl := f.template(t, false, []string{"Administrator"})
	pkgID, code := f.sendDraft(t, tmpl, "Waiting copy")

	// Sent: the PDF is the document as sent.
	st, _, sentClient := f.h.do("GET", "/api/v1/sign/"+code+"/document.pdf", nil)
	if st != 200 {
		t.Fatalf("sent client pdf %d", st)
	}
	st, _, sentTeam := f.h.do("GET", "/api/v1/businesses/"+f.bizID+"/packages/"+pkgID+"/pdf", nil)
	if st != 200 || !bytes.Equal(sentClient, sentTeam) {
		t.Fatalf("sent team pdf should equal the sent PDF, status %d", st)
	}
	if txt := waitingPDFText(t, sentClient); strings.Contains(txt, "Lerato Nkosi") || strings.Contains(txt, "NOT THE FINAL DOCUMENT") {
		t.Fatalf("sent PDF should not have client details or the waiting notice:\n%s", txt)
	}

	// Client started but not finished: still the document as sent.
	f.clientPartial(t, code)
	st, _, partial := f.h.do("GET", "/api/v1/sign/"+code+"/document.pdf", nil)
	if st != 200 || !bytes.Equal(partial, sentClient) {
		t.Fatalf("half-signed PDF should be the sent PDF, status %d", st)
	}

	f.h.do("POST", "/api/v1/sign/"+code+"/marks", map[string]any{"fieldId": "client_ini", "kind": "initials", "method": "draw", "imagePng": makeTestPNGDataURL(t, 24, 18, false)})
	if st, b, _ := f.h.do("POST", "/api/v1/sign/"+code+"/complete", map[string]any{}); st != 200 {
		t.Fatalf("complete %d %v", st, b)
	}
	if got := f.pkg(t, pkgID); got["status"] != store.PkgPendingReview {
		t.Fatalf("expected pending_review, got %v", got)
	}

	before := auditActions(t, f, pkgID)
	p0, _ := f.h.store.GetPackage(t.Context(), f.bizID, pkgID)

	st, _, clientCopy := f.h.do("GET", "/api/v1/sign/"+code+"/document.pdf", nil)
	if st != 200 {
		t.Fatalf("waiting client pdf %d", st)
	}
	st, _, teamCopy := f.h.do("GET", "/api/v1/businesses/"+f.bizID+"/packages/"+pkgID+"/pdf", nil)
	if st != 200 {
		t.Fatalf("waiting team pdf %d", st)
	}
	if bytes.Equal(clientCopy, sentClient) {
		t.Fatal("waiting PDF is still the document as sent")
	}
	for name, data := range map[string][]byte{"client": clientCopy, "team": teamCopy} {
		txt := waitingPDFText(t, data)
		for _, want := range []string{"Lerato Nkosi", "NOT THE FINAL DOCUMENT", "The client has signed. The company has not signed yet.", "Awaiting signature"} {
			if !strings.Contains(txt, want) {
				t.Fatalf("%s waiting PDF missing %q:\n%s", name, want, txt)
			}
		}
		if strings.Contains(txt, "[Client name]") || strings.Contains(txt, "Signing Record") {
			t.Fatalf("%s waiting PDF looks unfinished or like the finished record:\n%s", name, txt)
		}
		if strings.Contains(txt, "—") {
			t.Fatalf("%s waiting PDF uses an em dash", name)
		}
	}
	// Opening the waiting copy adds no audit line and changes nothing stored.
	after := auditActions(t, f, pkgID)
	if strings.Join(before, ",") != strings.Join(after, ",") {
		t.Fatalf("waiting copy changed the audit trail: %v -> %v", before, after)
	}
	p1, _ := f.h.store.GetPackage(t.Context(), f.bizID, pkgID)
	if p1.PDFKey != p0.PDFKey || p1.PDFHash != p0.PDFHash || p1.SignedPDFKey != "" || p1.Status != p0.Status {
		t.Fatalf("waiting copy changed the package: %+v %+v", p0, p1)
	}
	frozen, err := f.h.store.GetBlob(t.Context(), p1.PDFKey)
	if err != nil || !bytes.Equal(frozen.Bytes, sentClient) {
		t.Fatal("stored sent PDF changed")
	}

	// original=1 still returns the document exactly as sent.
	st, _, orig := f.h.do("GET", "/api/v1/businesses/"+f.bizID+"/packages/"+pkgID+"/pdf?original=1", nil)
	if st != 200 || !bytes.Equal(orig, sentClient) {
		t.Fatalf("team original=1 should return the sent PDF, status %d", st)
	}
	st, _, orig = f.h.do("GET", "/api/v1/sign/"+code+"/document.pdf?original=1", nil)
	if st != 200 || !bytes.Equal(orig, sentClient) {
		t.Fatalf("client original=1 should return the sent PDF, status %d", st)
	}

	// Business signs: finished PDF, byte for byte the same from every route,
	// and never the waiting copy.
	if st, b, _ := f.h.do("POST", "/api/v1/businesses/"+f.bizID+"/packages/"+pkgID+"/countersign", map[string]any{}); st != 200 {
		t.Fatalf("countersign %d %v", st, b)
	}
	st, _, finalTeam := f.h.do("GET", "/api/v1/businesses/"+f.bizID+"/packages/"+pkgID+"/pdf", nil)
	st2, _, finalClient := f.h.do("GET", "/api/v1/sign/"+code+"/document.pdf", nil)
	if st != 200 || st2 != 200 || !bytes.Equal(finalTeam, finalClient) {
		t.Fatalf("finished PDFs differ: %d %d", st, st2)
	}
	txt := waitingPDFText(t, finalTeam)
	if strings.Contains(txt, "NOT THE FINAL DOCUMENT") || !strings.Contains(txt, "Lerato Nkosi") {
		t.Fatalf("finished PDF wrong:\n%s", txt)
	}
	st, _, again := f.h.do("GET", "/api/v1/businesses/"+f.bizID+"/packages/"+pkgID+"/pdf", nil)
	if st != 200 || !bytes.Equal(again, finalTeam) {
		t.Fatal("finished PDF changed between downloads")
	}
	st, _, origFinal := f.h.do("GET", "/api/v1/businesses/"+f.bizID+"/packages/"+pkgID+"/pdf?original=1", nil)
	if st != 200 || !bytes.Equal(origFinal, sentClient) {
		t.Fatalf("original=1 after signing should return the sent PDF, status %d", st)
	}
}

func TestWaitingPDFDoesNotChangeSeal(t *testing.T) {
	f := setupCountersignBiz(t)
	f.enableSpecimen(t)
	tmpl := f.template(t, false, []string{"Administrator"})

	run := func(openWaiting bool) ([]string, string) {
		pkgID, code := f.sendDraft(t, tmpl, "Seal compare")
		f.clientFinish(t, code)
		if openWaiting {
			for i := 0; i < 3; i++ {
				if st, _, _ := f.h.do("GET", "/api/v1/sign/"+code+"/document.pdf", nil); st != 200 {
					t.Fatalf("waiting pdf %d", st)
				}
				if st, _, _ := f.h.do("GET", "/api/v1/businesses/"+f.bizID+"/packages/"+pkgID+"/pdf", nil); st != 200 {
					t.Fatalf("waiting team pdf %d", st)
				}
			}
		}
		if st, b, _ := f.h.do("POST", "/api/v1/businesses/"+f.bizID+"/packages/"+pkgID+"/countersign", map[string]any{}); st != 200 {
			t.Fatalf("countersign %d %v", st, b)
		}
		_, _, final := f.h.do("GET", "/api/v1/businesses/"+f.bizID+"/packages/"+pkgID+"/pdf", nil)
		return auditActions(t, f, pkgID), waitingPDFText(t, final)
	}
	aActions, aText := run(false)
	bActions, bText := run(true)
	if strings.Join(aActions, ",") != strings.Join(bActions, ",") {
		t.Fatalf("audit differs when the waiting copy was opened:\n%v\n%v", aActions, bActions)
	}
	// Package ids differ, so compare the agreement text and the record actions.
	norm := func(s string) string {
		var keep []string
		for _, ln := range strings.Split(s, "\n") {
			ln = strings.Join(strings.Fields(ln), " ")
			// Package ids, links and clock times differ between the two packages.
			// The sent-PDF fingerprint and the signing link's short code are unique per package.
			if len(ln) == 64 && strings.Trim(ln, "0123456789abcdef") == "" {
				continue
			}
			if strings.HasPrefix(ln, "(Administrator) ") {
				continue
			}
			if ln == "" || strings.Contains(ln, "SAST") || strings.Contains(ln, "Package ID") || strings.Contains(ln, "signing.co.za/s/") {
				continue
			}
			keep = append(keep, ln)
		}
		return strings.Join(keep, "\n")
	}
	if norm(aText) != norm(bText) {
		t.Fatalf("finished PDF differs when the waiting copy was opened first:\n%s\n---\n%s", norm(aText), norm(bText))
	}
	if strings.Contains(bText, "NOT THE FINAL DOCUMENT") {
		t.Fatal("finished PDF contains the waiting notice")
	}
	if strings.Contains(bText, "downloaded") {
		t.Fatal("finished PDF record mentions a download of the waiting copy")
	}
}

func TestWaitingPDFKeepsPIN(t *testing.T) {
	f := setupCountersignBiz(t)
	f.enableSpecimen(t)
	tmpl := f.template(t, false, []string{"Administrator"})
	st, body, _ := f.h.do("POST", "/api/v1/businesses/"+f.bizID+"/packages", map[string]any{
		"name": "PIN waiting", "templateIds": []string{tmpl}, "clientName": "Lerato Nkosi", "pin": "2468",
	})
	if st != 200 {
		t.Fatalf("draft %d %v", st, body)
	}
	pkgID := body["package"].(map[string]any)["id"].(string)
	st, body, _ = f.h.do("POST", "/api/v1/businesses/"+f.bizID+"/packages/"+pkgID+"/send", map[string]any{})
	if st != 200 {
		t.Fatalf("send %d %v", st, body)
	}
	code := body["package"].(map[string]any)["shortCode"].(string)
	f.h.doWithHeader("POST", "/api/v1/sign/"+code+"/consent", map[string]any{}, "X-Signing-Pin", "2468")
	f.h.doWithHeader("POST", "/api/v1/sign/"+code+"/fields", map[string]any{"fieldId": "client_name", "value": "Lerato Nkosi"}, "X-Signing-Pin", "2468")
	f.h.doWithHeader("POST", "/api/v1/sign/"+code+"/marks", map[string]any{"fieldId": "client_sig", "kind": "signature", "method": "draw", "imagePng": makeTestPNGDataURL(t, 60, 20, false)}, "X-Signing-Pin", "2468")
	f.h.doWithHeader("POST", "/api/v1/sign/"+code+"/marks", map[string]any{"fieldId": "client_ini", "kind": "initials", "method": "draw", "imagePng": makeTestPNGDataURL(t, 24, 18, false)}, "X-Signing-Pin", "2468")
	if st, b, _ := f.h.doWithHeader("POST", "/api/v1/sign/"+code+"/complete", map[string]any{}, "X-Signing-Pin", "2468"); st != 200 {
		t.Fatalf("complete %d %v", st, b)
	}
	if got := f.pkg(t, pkgID); got["status"] != store.PkgPendingReview {
		t.Fatalf("expected pending_review, got %v", got)
	}
	if st, _, _ := f.h.do("GET", "/api/v1/sign/"+code+"/document.pdf", nil); st != 400 {
		t.Fatalf("waiting PDF without PIN should be refused, got %d", st)
	}
	if st, _, _ := f.h.doWithHeader("GET", "/api/v1/sign/"+code+"/document.pdf", nil, "X-Signing-Pin", "0000"); st != 400 {
		t.Fatalf("waiting PDF with wrong PIN should be refused, got %d", st)
	}
	if st, _, _ := f.h.do("GET", "/api/v1/sign/"+code+"/document.pdf?original=1", nil); st != 400 {
		t.Fatalf("original with no PIN should be refused, got %d", st)
	}
	st, _, got := f.h.doWithHeader("GET", "/api/v1/sign/"+code+"/document.pdf", nil, "X-Signing-Pin", "2468")
	if st != 200 || !strings.Contains(waitingPDFText(t, got), "NOT THE FINAL DOCUMENT") {
		t.Fatalf("waiting PDF with PIN should be the copy, status %d", st)
	}
	// No session: the team endpoint refuses.
	anon := newHarness(t)
	if st, _, _ := anon.do("GET", "/api/v1/businesses/"+f.bizID+"/packages/"+pkgID+"/pdf", nil); st == 200 {
		t.Fatal("team PDF without sign-in must be refused")
	}
}

func TestDeclinedPDFStaysAsSent(t *testing.T) {
	f := setupCountersignBiz(t)
	f.enableSpecimen(t)
	tmpl := f.template(t, false, []string{"Administrator"})
	pkgID, code := f.sendDraft(t, tmpl, "Declined copy")
	_, _, sent := f.h.do("GET", "/api/v1/businesses/"+f.bizID+"/packages/"+pkgID+"/pdf", nil)
	f.clientFinish(t, code)
	if st, b, _ := f.h.do("POST", "/api/v1/businesses/"+f.bizID+"/packages/"+pkgID+"/decline", map[string]any{"reason": "Not needed"}); st != 200 {
		t.Fatalf("decline %d %v", st, b)
	}
	st, _, got := f.h.do("GET", "/api/v1/businesses/"+f.bizID+"/packages/"+pkgID+"/pdf", nil)
	if st != 200 || !bytes.Equal(got, sent) {
		t.Fatalf("declined package PDF should stay the sent PDF, status %d", st)
	}
}
