package ask

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
)

// Made-up values only.
func TestMaskTypedSecrets(t *testing.T) {
	cases := []struct {
		in, want string
	}{
		// A value is plainly given: mask it.
		{"my password is hunter2", "my password is [removed]"},
		{"my password is examplepass1, how do I change it?", "my password is [removed], how do I change it?"},
		{"password: hunter2", "password: [removed]"},
		{"password=hunter2", "password=[removed]"},
		{"Password = hunter2", "Password = [removed]"},
		{"my password hunter2 isn't working", "my password [removed] isn't working"},
		{"my password sunshine isn't working", "my password [removed] isn't working"},
		{"my password is \"correct horse\" ok?", "my password is \"[removed]\" ok?"},
		{"my password is 'two words'", "my password is '[removed]'"},
		{"passphrase \"open sesame\"", "passphrase \"[removed]\""},
		{"hunter2 is my password", "[removed] is my password"},
		{"sunshine is my password, how do I change it?", "[removed] is my password, how do I change it?"},
		{"\"correct horse\" is my password", "\"[removed]\" is my password"},
		{"my password is sunshine", "my password is [removed]"},
		{"my passphrase is correct horse battery staple", "my passphrase is [removed]"},
		{"the password for signing is sunshine", "the password for signing is [removed]"},
		{"secret: open sesame please", "secret: [removed] please"},
		{"pwd is letmein", "pwd is [removed]"},
		{"passcode is 12ab", "passcode is [removed]"},
		{"my api key is abcd-efgh please help", "my api key is [removed] please help"},
		{"API key = abcdef", "API key = [removed]"},
		{"my token is abcdef please", "my token is [removed] please"},
		{"token abc123 expired", "token [removed] expired"},
		{"my recovery code is ab12 cd34", "my recovery code is [removed]"},
		{"my PIN is abcd", "my PIN is [removed]"},
		{"my password is hunter2 and my pin is ab99", "my password is [removed] and my pin is [removed]"},
		{"my wagwoord is geheim", "my wagwoord is [removed]"},
		{"wagwoord: geheimwoord", "wagwoord: [removed]"},
		{"iphasiwedi yami ngu abc", "iphasiwedi yami ngu [removed]"},
		{"igama lokungena lam ngu sunshine", "igama lokungena lam ngu [removed]"},
		{"ipasiwedi yam yi sunshine", "ipasiwedi yam yi [removed]"},
		// Saved answers that repeat the value.
		{"Your password examplepass1 was accepted", "Your password [removed] was accepted"},

		// Ordinary questions stay readable.
		{"How do I reset my password?", "How do I reset my password?"},
		{"Do I need a password?", "Do I need a password?"},
		{"Is a password required to sign?", "Is a password required to sign?"},
		{"password is not working", "password is not working"},
		{"My password is not working", "My password is not working"},
		{"password is correct, thanks", "password is correct, thanks"},
		{"Is my password strong enough?", "Is my password strong enough?"},
		{"password is required for signers?", "password is required for signers?"},
		{"I forgot my password, can you help?", "I forgot my password, can you help?"},
		{"Can I sign with a PIN?", "Can I sign with a PIN?"},
		{"the signer PIN is sent by email?", "the signer PIN is sent by email?"},
		{"PIN protected link", "PIN protected link"},
		{"Where do I find my API key?", "Where do I find my API key?"},
		{"How do I create an API key?", "How do I create an API key?"},
		{"Is the token expired?", "Is the token expired?"},
		{"the token is invalid", "the token is invalid"},
		{"What is a recovery code?", "What is a recovery code?"},
		{"Die wagwoord is verkeerd", "Die wagwoord is verkeerd"},
		{"Hoe verander ek my wagwoord?", "Hoe verander ek my wagwoord?"},
		{"Ngingayishintsha kanjani iphasiwedi yami?", "Ngingayishintsha kanjani iphasiwedi yami?"},
		{"my password is", "my password is"},
		{"password:", "password:"},
		{"How do I sign a document?", "How do I sign a document?"},
	}
	for _, c := range cases {
		if got := MaskTypedSecrets(Redact(c.in)); got != c.want {
			t.Errorf("%q:\n got  %q\n want %q", c.in, got, c.want)
		}
	}
}

func TestSavedRecordMasksTypedPasswordInQuestionAndAnswer(t *testing.T) {
	b := &memBlobs{}
	l := NewLog(b)
	id, err := l.Save(context.Background(), LogRecord{
		Question: "my password is examplepass1, how do I change it?",
		Answer:   "You typed examplepass1. Open Profile, then change your password.",
		Status:   LogAnswered,
	})
	if err != nil {
		t.Fatal(err)
	}
	key, _ := LogKey(id)
	var rec LogRecord
	if err := json.Unmarshal(b.m[key], &rec); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(b.m[key]), "examplepass1") {
		t.Fatalf("saved record holds the typed password: %s", b.m[key])
	}
	if rec.Question != "my password is [removed], how do I change it?" {
		t.Errorf("question: %q", rec.Question)
	}
	if rec.Answer != "You typed [removed]. Open Profile, then change your password." {
		t.Errorf("answer: %q", rec.Answer)
	}
}
