package ask

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/thoughtful-za/signing/internal/store"
)

func TestValidatePlanEnforcesSafety(t *testing.T) {
	// Invented controls, arbitrary URLs, serious controls, and sensitive values must all be blocked/downgraded.
	raw := &GuidePlan{
		Recipe: "evil",
		Title:  "Test — Plan",
		Mode:   ModeDo,
		Steps: []GuideStep{
			{Action: ActionNavigate, Route: "https://evil.example/steal", Note: "Go away"},
			{Action: ActionNavigate, Route: "javascript:alert(1)", Note: "Run JS"},
			{Action: ActionClick, Control: "invented.button", Note: "Fake control"},
			{Action: ActionClick, Control: "pkg.send", Note: "Click send"},
			{Action: ActionClick, Control: "pkg.countersign", Note: "Sign company"},
			{Action: ActionClick, Control: "pkg.decline", Note: "Decline package"},
			{Action: ActionClick, Control: "keys.create_submit", Note: "Create API key"},
			{Action: ActionClick, Control: "tpl.save_existing", Note: "Overwrite template"},
			{Action: ActionType, Control: "login.password", Value: "MySecret123!", Note: "Type password"},
			{Action: ActionType, Control: "sec.2fa_code", Value: "123456", Note: "Type 2FA code"},
			{Action: ActionType, Control: "spec.area", Value: "fake", Note: "Sign"},
			{Action: "eval", Control: "pkg.name", Note: "Run code"},
			{Action: ActionNavigate, Route: "/app/security", Note: "Open Security — now"},
		},
	}
	got := ValidatePlan(raw, "Admin")
	if got == nil {
		t.Fatalf("expected non-nil validated plan")
	}
	if strings.Contains(got.Title, "—") {
		t.Fatalf("em dash left in title: %q", got.Title)
	}
	for _, st := range got.Steps {
		if st.Control == "invented.button" {
			t.Fatalf("invented control survived validation")
		}
		if st.Action == "eval" {
			t.Fatalf("unknown action survived validation")
		}
		if st.Action == ActionNavigate && !IsAllowedRoute(st.Route) {
			t.Fatalf("disallowed route survived: %q", st.Route)
		}
		if strings.Contains(st.Note, "—") {
			t.Fatalf("em dash left in note: %q", st.Note)
		}
		if spec, ok := ControlRegistry[st.Control]; ok {
			if spec.Serious && st.Action != ActionWaitUser && st.Action != ActionPoint {
				t.Fatalf("serious control %s not downgraded to wait_user: %s", st.Control, st.Action)
			}
			if spec.Sensitive {
				if st.Action != ActionWaitUser && st.Action != ActionPoint {
					t.Fatalf("sensitive control %s not downgraded: %s", st.Control, st.Action)
				}
				if st.Value != "" || st.LocalSlot != "" {
					t.Fatalf("sensitive control %s kept value %q / slot %q", st.Control, st.Value, st.LocalSlot)
				}
			}
		}
	}
}

func TestRecipesByRole(t *testing.T) {
	// Admin should be able to compile all signed-in recipes
	for _, id := range RecipeIDs {
		if id == "" || id == "none" || id == "create_account" || id == "sign_in" {
			continue
		}
		p := CompileRecipe(id, ModeAsk, map[string]string{"name": "Test Item"}, "dashboard", "Admin")
		if p == nil || len(p.Steps) == 0 {
			t.Errorf("Admin recipe %q failed to compile", id)
		}
	}
	// Signed out can only compile create_account and sign_in
	for _, id := range []string{"create_account", "sign_in"} {
		if p := CompileRecipe(id, ModeShow, nil, "home", "signed_out"); p == nil {
			t.Errorf("signed_out recipe %q failed", id)
		}
	}
	for _, id := range []string{"create_template", "create_api_key", "enable_2fa", "draft_package"} {
		if p := CompileRecipe(id, ModeShow, nil, "home", "signed_out"); p != nil {
			t.Errorf("signed_out unexpectedly got recipe %q", id)
		}
	}
	// Clerk cannot compile Admin/Manager/Filer recipes
	for _, id := range []string{"create_template", "invite_team_member", "create_api_key", "update_business_settings", "draft_package", "send_package"} {
		if p := CompileRecipe(id, ModeDo, nil, "workspace", "Clerk"); p != nil {
			t.Errorf("Clerk unexpectedly got recipe %q", id)
		}
	}
	// Filer can draft/send package and manage specimen, not create_template or create_api_key
	if p := CompileRecipe("draft_package", ModeDo, map[string]string{"name": "Quote 1"}, "workspace", "Filer"); p == nil {
		t.Errorf("Filer should compile draft_package")
	}
	if p := CompileRecipe("create_api_key", ModeDo, nil, "workspace", "Filer"); p != nil {
		t.Errorf("Filer should not compile create_api_key")
	}
}

func TestAskReturnsValidatedGuideAndMasksPrivacy(t *testing.T) {
	replyJSON, _ := json.Marshal(map[string]any{
		"language": "English",
		"answer":   "You can invite a colleague from the Team tab. Shall I show you step by step, or do it for you?",
		"known":    true,
		"guide": map[string]any{
			"recipe": "invite_team_member",
			"mode":   "ask",
			"params": map[string]string{"name": "Naledi Sithole", "title": "HR Manager", "role": "Manager"},
		},
	})
	f := &fakeAI{reply: string(replyJSON)}
	s := setup(t, f, Config{})
	res, err := s.Ask(context.Background(), "2.2.2.2", Request{
		Question: "Invite Naledi Sithole naledi@company.co.za as HR Manager",
		Page:     "/app/b/biz_secret_12345",
		PageName: "workspace",
		Role:     "Admin",
		Controls: []ControlState{{ID: "ws.tab.team", State: "visible"}, {ID: "invented.ctrl", State: "visible"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if res.Guide == nil || res.Guide.Recipe != "invite_team_member" || res.Guide.Mode != ModeAsk {
		t.Fatalf("unexpected guide: %+v", res.Guide)
	}
	// Business ID and email must NOT be sent to Gemini
	sent := f.sent()
	for _, bad := range []string{"biz_secret_12345", "naledi@company.co.za", "invented.ctrl"} {
		if strings.Contains(sent, bad) {
			t.Errorf("private/unregistered %q was sent to Gemini", bad)
		}
	}
	// Last step (team.inv_submit) must be wait_user and serious
	last := res.Guide.Steps[len(res.Guide.Steps)-1]
	if last.Control != "team.inv_submit" || last.Action != ActionWaitUser || !last.Serious {
		t.Fatalf("invite submit must be serious wait_user, got %+v", last)
	}
}

func TestGuideReplyRateBucketAndLogEvent(t *testing.T) {
	f := &fakeAI{}
	s := setup(t, f, Config{IPLimit: 2})
	// 2 normal questions hit IPLimit, but GuideReply still works in its own bucket (within daily budget)
	for i := 0; i < 2; i++ {
		if _, err := s.Ask(context.Background(), "3.3.3.3", Request{Question: "What is 2FA?"}); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := s.Ask(context.Background(), "3.3.3.3", Request{Question: "What is 2FA?"}); err == nil {
		t.Fatalf("expected normal IP limit")
	}
	if _, err := s.Ask(context.Background(), "3.3.3.3", Request{Question: "use name Acme", GuideReply: true}); err != nil {
		t.Fatalf("expected guide reply to succeed in reply bucket: %v", err)
	}

	// Test Log.Save name masking + RecordGuideEvent
	blobs := &guideMemBlobs{m: map[string][]byte{}}
	lg := NewLog(blobs)
	lg.Now = func() time.Time { return time.Date(2026, 12, 25, 18, 0, 0, 0, SAST) }
	id, err := lg.Save(context.Background(), LogRecord{
		Question:    "Invite Naledi Sithole naledi@company.co.za on 0821234567",
		Answer:      "Sure, inviting Naledi Sithole.",
		Status:      LogAnswered,
		GuideRecipe: "invite_team_member",
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := lg.RecordGuideEvent(context.Background(), GuideEvent{
		ID:      id,
		Recipe:  "invite_team_member",
		Mode:    ModeShow,
		Outcome: "finished",
		Step:    "5/5:team.inv_submit",
	}); err != nil {
		t.Fatal(err)
	}
	key, _ := LogKey(id)
	raw := string(blobs.m[key])
	for _, bad := range []string{"Naledi Sithole", "naledi@company.co.za", "0821234567"} {
		if strings.Contains(raw, bad) {
			t.Errorf("saved ask-log leaked %q: %s", bad, raw)
		}
	}
	if !strings.Contains(raw, `"guide_outcome":"finished"`) {
		t.Errorf("guide outcome not saved: %s", raw)
	}
	if err := lg.RecordGuideEvent(context.Background(), GuideEvent{ID: id, Outcome: "bad"}); err == nil {
		t.Fatalf("invalid outcome accepted")
	}
}

type guideMemBlobs struct{ m map[string][]byte }

func (b *guideMemBlobs) PutLogObject(_ context.Context, k string, v []byte) error {
	b.m[k] = append([]byte(nil), v...)
	return nil
}
func (b *guideMemBlobs) GetLogObject(_ context.Context, k string) ([]byte, error) {
	v, ok := b.m[k]
	if !ok {
		return nil, store.ErrNotFound
	}
	return v, nil
}
