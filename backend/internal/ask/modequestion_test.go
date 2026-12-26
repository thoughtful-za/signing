package ask

import (
	"context"
	"encoding/json"
	"testing"
)

func TestStripModeChoiceQuestion(t *testing.T) {
	link := "[Sign up](https://signing.co.za/signup)"
	cases := []struct {
		in, want string
	}{
		{"You can create an account on the Sign up page. Shall I show you step by step, or do it for you?", "You can create an account on the Sign up page."},
		{"You can create an account on the Sign up page.\n\nShall I show you step by step, or do it for you?", "You can create an account on the Sign up page."},
		{"Open the Sign up page. Would you like me to show you how, or shall I do it for you?", "Open the Sign up page."},
		{"Open the Sign up page. Do you want me to show you step by step or do it for you?", "Open the Sign up page."},
		{"Open the Sign up page. **Shall I show you step by step, or do it for you?**", "Open the Sign up page."},
		{"Open the Sign up page. Shall I show you step by step, or do it for you?\n\n" + link, "Open the Sign up page.\n\n" + link},
		{"Open the Sign up page. " + link + "\n\nShall I show you step by step, or do it for you?", "Open the Sign up page. " + link},
		// Afrikaans
		{"Jy kan 'n rekening skep op die Sign up-bladsy. Sal ek jou stap vir stap wys, of dit vir jou doen?", "Jy kan 'n rekening skep op die Sign up-bladsy."},
		{"Jy kan 'n rekening skep. Wil jy hê ek moet jou wys, of moet ek dit vir jou doen?", "Jy kan 'n rekening skep."},
		// Zulu
		{"Ungakwazi ukwenza i-akhawunti ekhasini lokubhalisa. Ngingakukhombisa yini isinyathelo ngesinyathelo, noma ngikwenzele?", "Ungakwazi ukwenza i-akhawunti ekhasini lokubhalisa."},
		// Xhosa
		{"Ungenza iakhawunti kwiphepha lokubhalisa. Ndingakubonisa inyathelo ngenyathelo, okanye ndikwenzele?", "Ungenza iakhawunti kwiphepha lokubhalisa."},
		// Not the choice question: keep
		{"Do you want to sign in or create an account?", "Do you want to sign in or create an account?"},
		{"Open the Profile page. Do you want to change your name or your phone number?", "Open the Profile page. Do you want to change your name or your phone number?"},
		{"Shall I show you step by step, or do it for you?", "Shall I show you step by step, or do it for you?"},
		{"Open the Sign up page. " + link, "Open the Sign up page. " + link},
		{"See [Sign up](https://signing.co.za/signup) to start.", "See [Sign up](https://signing.co.za/signup) to start."},
	}
	for _, c := range cases {
		if got := StripModeChoiceQuestion(c.in); got != c.want {
			t.Errorf("StripModeChoiceQuestion(%q)\n got  %q\n want %q", c.in, got, c.want)
		}
	}
}

func askWithGuide(t *testing.T, question, answer, recipe, modelMode, role string) Result {
	t.Helper()
	reply, _ := json.Marshal(map[string]any{
		"language": "English",
		"answer":   answer,
		"known":    true,
		"guide":    map[string]any{"recipe": recipe, "mode": modelMode},
	})
	s := setup(t, &fakeAI{reply: string(reply)}, Config{})
	res, err := s.Ask(context.Background(), "4.4.4.4", Request{Question: question, PageName: "home", Role: role})
	if err != nil {
		t.Fatal(err)
	}
	return res
}

func TestAskDropsChoiceQuestionWhenModeAlreadyChosen(t *testing.T) {
	link := "[Sign up](https://signing.co.za/signup)"
	cases := []struct {
		name, question, answer, recipe, modelMode, role string
		wantMode, wantAnswer                            string
	}{
		{"show me create account", "Show me how to create an account", "You can create an account on the Sign up page. Shall I show you step by step, or do it for you? " + link, "create_account", "ask", "signed_out", ModeShow, "You can create an account on the Sign up page.\n\n" + link},
		{"do it for me change name", "Do it for me: change my name", "Open your Profile page and type your new name. Shall I show you step by step, or do it for you?", "edit_profile_name", "ask", "Admin", ModeDo, "Open your Profile page and type your new name."},
		{"afrikaans show", "Wys my hoe om 'n rekening te skep", "Jy kan 'n rekening skep op die Sign up-bladsy. Sal ek jou stap vir stap wys, of dit vir jou doen?", "create_account", "ask", "signed_out", ModeShow, "Jy kan 'n rekening skep op die Sign up-bladsy."},
		{"zulu show", "Ngibonise ukuthi ngiyenza kanjani i-akhawunti", "Ungakwazi ukwenza i-akhawunti ekhasini lokubhalisa. Ngingakukhombisa yini isinyathelo ngesinyathelo, noma ngikwenzele?", "create_account", "show", "signed_out", ModeShow, "Ungakwazi ukwenza i-akhawunti ekhasini lokubhalisa."},
		{"xhosa do", "Ndicela undenzele iakhawunti", "Ungenza iakhawunti kwiphepha lokubhalisa. Ndingakubonisa inyathelo ngenyathelo, okanye ndikwenzele?", "create_account", "do", "signed_out", ModeDo, "Ungenza iakhawunti kwiphepha lokubhalisa."},
		{"model chose show", "Help me create an account", "You can create an account on the Sign up page. Shall I show you step by step, or do it for you?", "create_account", "show", "signed_out", ModeShow, "You can create an account on the Sign up page."},
		{"ask keeps question", "Help me create an account", "You can create an account on the Sign up page. Shall I show you step by step, or do it for you?", "create_account", "ask", "signed_out", ModeAsk, "You can create an account on the Sign up page. Shall I show you step by step, or do it for you?"},
		{"ask keeps afrikaans question", "Help my om 'n rekening te skep", "Jy kan 'n rekening skep op die Sign up-bladsy. Sal ek jou stap vir stap wys, of dit vir jou doen?", "create_account", "ask", "signed_out", ModeAsk, "Jy kan 'n rekening skep op die Sign up-bladsy. Sal ek jou stap vir stap wys, of dit vir jou doen?"},
	}
	for _, c := range cases {
		res := askWithGuide(t, c.question, c.answer, c.recipe, c.modelMode, c.role)
		if res.Guide == nil || res.Guide.Mode != c.wantMode {
			t.Errorf("%s: guide %+v, want mode %s", c.name, res.Guide, c.wantMode)
			continue
		}
		if res.Answer != c.wantAnswer {
			t.Errorf("%s: answer\n got  %q\n want %q", c.name, res.Answer, c.wantAnswer)
		}
	}
}
