package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/thoughtful-za/signing/internal/config"
	"github.com/thoughtful-za/signing/internal/notify"
	"github.com/thoughtful-za/signing/internal/signing"
	"github.com/thoughtful-za/signing/internal/store"
	"github.com/thoughtful-za/signing/internal/validate"
)

func TestLibraryMergeMovesOnlyLibrary(t *testing.T) {
	ctx := context.Background()
	st := store.NewMemory()
	signer, err := signing.NewLocalSigner()
	if err != nil {
		t.Fatal(err)
	}
	srv := New(config.Config{LocalMode: true, PublicOrigin: "https://signing.co.za", SessionSecret: "0123456789abcdef0123456789abcdef"}, st, notify.NewMemory(), signer)
	h := srv.Handler()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	src, dst := libraryDuplicateID, libraryTargetID
	must(st.PutUser(ctx, store.User{ID: "eric", Email: "eric@am.co.za", FullName: "Eric"}))
	must(st.PutUser(ctx, store.User{ID: "lib", Email: "library@signing.co.za"}))
	must(st.PutBusiness(ctx, store.Business{ID: src, Name: "Thought (Pty) Ltd", Handle: "thought"}))
	must(st.PutBusiness(ctx, store.Business{ID: dst, Name: "Thought (Pty) Ltd", Website: "https://example.com"}))
	must(st.PutMember(ctx, store.Member{BusinessID: dst, UserID: "eric", Role: store.RoleAdmin, Status: store.MemberActive}))
	must(st.PutMember(ctx, store.Member{BusinessID: src, UserID: "lib", Role: store.RoleAdmin, Status: store.MemberActive}))
	must(st.PutBusinessHandle(ctx, store.BusinessHandleRecord{Handle: "thought", BusinessID: src}))
	private := store.Template{ID: "private", BusinessID: dst, Name: "Private operator agreement", Kind: "html", BodyHTML: "<p>Private draft</p>", PublishState: "draft"}
	must(st.PutTemplate(ctx, private))
	must(st.PutBusiness(ctx, store.Business{ID: "other", Name: "Other Business Trading", Handle: "Other_Business"}))
	must(st.PutBusinessHandle(ctx, store.BusinessHandleRecord{Handle: "Other_Business", BusinessID: "other"}))
	must(st.PutTemplate(ctx, store.Template{ID: "other-t", BusinessID: "other", Name: "Other Agreement Template", Handle: "1bad--handle", Kind: "html"}))
	for i := 0; i < 28; i++ {
		tid := fmt.Sprintf("lib-%02d", i)
		pid := fmt.Sprintf("publicidentifier%02d", i)
		must(st.PutTemplate(ctx, store.Template{ID: tid, BusinessID: src, Name: fmt.Sprintf("Library Agreement Number %02d", i), Handle: fmt.Sprintf("library-agreement-%02d", i), PublicID: pid, PublicProfile: true, Category: "commercial", Kind: "html", BodyHTML: "<p>Library text</p>", PublishState: "published"}))
		_, err := st.PutTemplatePublicIDIfAbsent(ctx, store.TemplatePublicIDRecord{PublicID: pid, BusinessID: src, TemplateID: tid})
		must(err)
	}
	call := func(action, hash, confirm string) (int, map[string]any) {
		b, _ := json.Marshal(map[string]string{"action": action, "backupHash": hash, "confirm": confirm})
		req := httptest.NewRequest("POST", "/v1/internal/library/merge", bytes.NewReader(b))
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		out := map[string]any{}
		_ = json.Unmarshal(rec.Body.Bytes(), &out)
		return rec.Code, out
	}
	ok := func(action, hash string) map[string]any {
		t.Helper()
		code, out := call(action, hash, "delete-"+src)
		if code != 200 {
			t.Fatalf("%s: %d %v", action, code, out)
		}
		return out
	}
	if code, _ := call("switch", "", ""); code == 200 {
		t.Fatal("switched before copy")
	}
	if code, _ := call("delete", "", "delete-"+src); code == 200 {
		t.Fatal("deleted before copy")
	}
	ok("copy", "")
	ok("copy", "")
	ok("switch", "")
	target, _ := st.GetBusiness(ctx, dst)
	if target.Handle != "thought" || target.Website != "https://example.com" {
		t.Fatalf("unexpected target: %+v", target)
	}
	got, _ := st.GetTemplate(ctx, dst, "private")
	if !reflect.DeepEqual(got, private) {
		t.Fatal("private template changed")
	}
	if redirect := srv.PublicPageRedirect(ctx, "/doc/"+src+"/library-agreement-00"); redirect != "/doc/thought/library-agreement-00" {
		t.Fatalf("old business redirect: %q", redirect)
	}
	if redirect := srv.PublicPageRedirect(ctx, "/doc/publicidentifier00"); redirect != "/doc/thought/library-agreement-00" {
		t.Fatalf("public id redirect: %q", redirect)
	}
	if code, _ := call("delete", "wrong", "delete-"+src); code == 200 {
		t.Fatal("deleted with wrong backup")
	}
	backup := ok("backup", "")
	ok("delete", backup["sourceHash"].(string))
	if _, err := st.GetBusiness(ctx, src); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("duplicate still exists: %v", err)
	}
	members, _ := st.ListMembers(ctx, dst)
	if len(members) != 1 || members[0].UserID != "eric" {
		t.Fatalf("members changed: %+v", members)
	}
	list, _ := st.ListTemplates(ctx, dst)
	if len(list) != 29 {
		t.Fatalf("expected 29 templates, got %d", len(list))
	}

	seed := httptest.NewRequest("POST", "/v1/internal/library/seed", strings.NewReader("{\"businessName\":\"Changed name\",\"website\":\"https://changed.example\",\"adminEmails\":[\"library@signing.co.za\"],\"templates\":[]}"))
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, seed)
	if rec.Code != 200 {
		t.Fatalf("seed after merge: %d %s", rec.Code, rec.Body.String())
	}
	members, _ = st.ListMembers(ctx, dst)
	target, _ = st.GetBusiness(ctx, dst)
	if len(members) != 1 || target.Website != "https://example.com" {
		t.Fatal("seed changed existing business or members")
	}

	if code, _ := call("handles-fix", "", ""); code == 200 {
		t.Fatal("fixed handles without backup")
	}
	hb := ok("handles-backup", "")
	ok("handles-fix", hb["backupHash"].(string))
	other, _ := st.GetBusiness(ctx, "other")
	ot, _ := st.GetTemplate(ctx, "other", "other-t")
	if other.Handle == "Other_Business" || ot.Handle == "1bad--handle" {
		t.Fatal("invalid handles not fixed")
	}
	if got := srv.PublicPageRedirect(ctx, "/doc/other_business/1bad--handle"); got != "/doc/"+other.Handle+"/"+ot.Handle {
		t.Fatalf("fixed redirect = %q", got)
	}
	again := ok("handles-inspect", "")
	if fixes, _ := again["fixes"].([]any); len(fixes) != 0 {
		t.Fatalf("remaining fixes: %v", fixes)
	}

	for _, path := range []string{"/v1/public/doc/thought", "/v1/public/doc/thought/library-agreement-01", "/v1/public/lib.md"} {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest("GET", path, nil))
		if rec.Code != 200 || strings.Contains(rec.Body.String(), "Private operator agreement") {
			t.Fatalf("%s: %d", path, rec.Code)
		}
	}

	actor := members[0]
	next := "renamed-library-agreement"
	_, err = srv.Templates.UpdatePermalink(ctx, actor, target, "lib-01", &next, nil)
	must(err)
	if got := srv.PublicPageRedirect(ctx, "/lib/commercial/library-agreement-01"); got != "/lib/commercial/"+next {
		t.Fatalf("library redirect=%q", got)
	}
	if _, err = srv.Templates.UpdatePermalink(ctx, actor, target, "lib-02", &next, nil); !errors.Is(err, store.ErrTemplateHandleTaken) {
		t.Fatalf("expected taken: %v", err)
	}
	must(st.PutTemplate(ctx, store.Template{ID: "other-2", BusinessID: "other", Name: "Another Agreement Template", Kind: "html", PublishState: "draft"}))
	if err := store.ReserveTemplateHandle(ctx, st, "other", "other-2", next); err != nil {
		t.Fatalf("different business should allow same handle: %v", err)
	}

	var wins atomic.Int32
	var wg sync.WaitGroup
	for i := 0; i < 10; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			id := fmt.Sprintf("business-%d", i)
			created, err := st.PutBusinessHandleIfAbsent(ctx, store.BusinessHandleRecord{Handle: "contested-handle", BusinessID: id})
			if err == nil && created {
				wins.Add(1)
			}
		}(i)
	}
	wg.Wait()
	if wins.Load() != 1 {
		t.Fatalf("business handle winners: %d", wins.Load())
	}
	wins.Store(0)
	for i := 0; i < 10; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			if err := store.ReserveTemplateHandle(ctx, st, dst, fmt.Sprintf("contender-%d", i), "contested-template"); err == nil {
				wins.Add(1)
			}
		}(i)
	}
	wg.Wait()
	if wins.Load() != 1 {
		t.Fatalf("template handle winners: %d", wins.Load())
	}
}

func TestHandleValidationRules(t *testing.T) {
	name := strings.Repeat("long business name ", 8)
	if h, err := validate.BusinessHandleFor("  MY-Business  ", name, ""); err != nil || h != "my-business" {
		t.Fatalf("%q %v", h, err)
	}
	for _, bad := range []string{"1abcdef", "-abcdef", "abcdef-", "abc--def", "abc_def", "abc def", strings.Repeat("a", 101), "abc"} {
		if _, err := validate.TemplateHandleFor(bad, name, "b", "t"); err == nil {
			t.Errorf("accepted %q", bad)
		}
	}
	if _, err := validate.TemplateHandleFor(strings.Repeat("a", 100), name, "b", "t"); err != nil {
		t.Fatal(err)
	}
	if _, err := validate.BusinessHandleFor("longer-handle", "Short name", ""); err == nil {
		t.Fatal("accepted handle longer than name")
	}
	t.Setenv("SIGNING_SHORT_HANDLE_GRANTS", "business:b:abc")
	if _, err := validate.BusinessHandleFor("abc", name, "b"); err != nil {
		t.Fatal(err)
	}
	if _, err := validate.BusinessHandleFor("abc", name, "other"); err == nil {
		t.Fatal("grant applied to another business")
	}
}
