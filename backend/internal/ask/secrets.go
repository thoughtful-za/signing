package ask

import (
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Masking of passwords, PINs and other secrets that a visitor types into the
// answers box. This runs only on the copy saved in the private usage record
// (see Log.Save). The question sent to the model and the answer shown to the
// visitor are not changed by it.

// secretLabel matches the words that name a password-type secret, in English,
// Afrikaans, Zulu and Xhosa.
const secretLabel = `(?:passwords?|passwd|pass\s?codes?|pass\s?phrases?|pwd|pins?|pin\s?codes?|secrets?|secret\s+keys?|api[\s_-]?keys?|access\s+keys?|private\s+keys?|tokens?|recovery\s+(?:codes?|keys?|phrase)|wagwoorde?|iphasiwedi|amaphasiwedi|ipasiwedi|igama\s+lokungena|amagama\s+okungena)`

var (
	reSecretLabel = regexp.MustCompile(`(?i)\b` + secretLabel + `\b`)
	// "X is my password", "X is the PIN", quoted values included.
	reValueBefore = regexp.MustCompile(`(?i)("([^"\n]{1,80})"|'([^'\n]{1,80})'|“([^”\n]{1,80})”|\x60([^\x60\\n]{1,80})\x60|[^\s"'\x60“”,;:!?]+)\s+(?:is|was|ys|yi|ngu|ke)\s+(?:my|the|our|your|his|her|their|myne|die|wami|yam|yami)\s+` + secretLabel + `\b`)
	// What may sit between the label and its value: spaces, "is", "was", ":", "=".
	reConnector = regexp.MustCompile(`(?i)^\s*(?:(?:yam|yami|yakho|yakhe|yethu|yenu|yabo|lam|lakho|lakhe|lethus?|ami|jou|sy|haar|ons)\b\s*)?(?:(?:for|vir)\s+(?:the\s+|die\s+)?[\p{L}]+\s+)?(?:(?:is|was|are|ys|being|set\s+to|equals|ngu|yi)\b\s*)?[:=]?\s*`)
	reQuoted    = regexp.MustCompile(`^(?:"([^"\n]*)"|'([^'\n]*)'|“([^”\n]*)”|\x60([^\x60\n]*)\x60)`)
)

func wordSet(s string) map[string]bool {
	m := map[string]bool{}
	for _, w := range strings.Fields(s) {
		m[w] = true
	}
	return m
}

// ordinaryAfter are words that follow a password word in normal questions and
// are never the secret itself.
var ordinaryAfter = wordSet(`
a an the my your our his her their its this that these those it is was are be been being am
not no yes never always still again also too very so just only even now then here there
and or but if when while because as than to of for in on at by with from about into onto
do does did done doing can could will would shall should may might must need needs needed
required require requires requirement optional mandatory necessary used use using
reset resetting change changed changing changes recover recovering recovery forgot forgotten
forget lost lose wrong incorrect invalid expired expire expires correct right new old current
working work works fail fails failed failing error errors broken issue problem problems
field fields box inputs input page link links email manager managers hint hints rules rule policy
length strength protected protection login log sign signing signed enter entered
entry prompt asked ask asking request requested set setting setup create created choose chosen
sent emailed displayed remember remembered saved save stored store shared share shown show hidden hide visible
what which who whom whose why how where whether please help i me we you they he she
one two three four five six seven eight characters character letters digits least most
nie is was word nodig vereis vergeet verander herstel terugstel foutief verkeerd
werk gewerk asseblief hoe wat waar
ayisebenzi iyadingeka ikhohlakele
`)

// questionStarters are words that begin a new sentence or question, so an
// unquoted value never runs into them.
var questionStarters = wordSet(`
how what why where when who which can could do does did is are was will would should may i my we you please
hoe wat waar hoekom kan moet ek
kanjani yini ngabe njani yintoni ndicela ngicela
`)

const trimPunct = ".,;:!?()[]{}\"'\x60“”‘’"

func bareWord(tok string) string {
	return strings.ToLower(strings.Trim(tok, trimPunct))
}

func titleCase(tok string) string {
	r := []rune(strings.ToLower(tok))
	if len(r) == 0 {
		return tok
	}
	r[0] = unicode.ToUpper(r[0])
	return string(r)
}

// looksSecret reports whether a word has a digit or symbol, or mixed capitals
// inside it, which ordinary words in a question rarely do.
func looksSecret(tok string) bool {
	letters, digits, symbols := 0, 0, 0
	for _, r := range tok {
		switch {
		case unicode.IsLetter(r):
			letters++
		case unicode.IsDigit(r):
			digits++
		case strings.ContainsRune(trimPunct, r):
		default:
			symbols++
		}
	}
	core := strings.Trim(tok, trimPunct)
	mixed := letters > 0 && core != strings.ToLower(core) && core != strings.ToUpper(core) && core != titleCase(core)
	return digits > 0 || symbols > 0 || mixed
}

type span struct{ start, end int }

// startsValueRun reports whether an ordinary-looking first word is really the
// start of a multi-word value, such as "correct horse battery staple": a
// connector came before it and at least two more words follow that are not
// ordinary, question or joining words.
func startsValueRun(words []string) bool {
	if len(words) < 2 {
		return false
	}
	if strings.ContainsAny(words[0][len(words[0])-1:], ",;.!?") {
		return false
	}
	n := 2
	if len(words) == 2 {
		n = 1
	}
	for _, w := range words[1 : 1+n] {
		bw := bareWord(w)
		if bw == "" || ordinaryAfter[bw] || questionStarters[bw] || isRemoved(w) {
			return false
		}
		if strings.ContainsAny(w[len(w)-1:], ",;.!?") {
			return false
		}
	}
	return true
}

func isRemoved(tok string) bool {
	return strings.Contains(tok, "removed]") || tok == redacted
}

// MaskTypedSecrets replaces a password, PIN, secret, API key, token or recovery
// code that a visitor plainly typed with [removed]. Ordinary questions such as
// "How do I reset my password?" are left readable.
func MaskTypedSecrets(s string) string {
	out, _ := maskTypedSecrets(s)
	return out
}

// maskTypedSecrets also returns the values it masked, so the same values can be
// masked where they are repeated without a password word next to them.
func maskTypedSecrets(s string) (string, []string) {
	var spans []span

	// "X is my password": mask X when it is not an ordinary word.
	for _, m := range reValueBefore.FindAllStringSubmatchIndex(s, -1) {
		start, end := m[2], m[3]
		quoted := false
		for g := 2; g <= 5; g++ {
			if m[2*g] >= 0 {
				start, end, quoted = m[2*g], m[2*g+1], true
			}
		}
		if start < 0 || end <= start {
			continue
		}
		tok := s[start:end]
		if !quoted {
			w := bareWord(tok)
			if w == "" || (ordinaryAfter[w] && !looksSecret(tok)) || questionStarters[w] || isRemoved(tok) {
				continue
			}
			trimmed := strings.TrimLeft(tok, "(")
			start += len(tok) - len(trimmed)
			cut := strings.TrimRight(s[start:end], ".,;:!?)]")
			end = start + len(cut)
		}
		if end <= start || strings.TrimSpace(s[start:end]) == "" {
			continue
		}
		spans = append(spans, span{start, end})
	}

	// Label first: "password is X", "password: X", "my password X isn't working".
	for _, m := range reSecretLabel.FindAllStringIndex(s, -1) {
		rest := s[m[1]:]
		c := reConnector.FindStringIndex(rest)
		conn := rest[:c[1]]
		hasConnector := strings.ContainsAny(conn, ":=") || len(strings.Fields(conn)) > 0
		pos := m[1] + c[1]
		after := s[pos:]
		if after == "" {
			continue
		}
		if q := reQuoted.FindStringSubmatchIndex(after); q != nil {
			for g := 1; g <= 4; g++ {
				if q[2*g] >= 0 && q[2*g+1] > q[2*g] && strings.TrimSpace(after[q[2*g]:q[2*g+1]]) != "" {
					spans = append(spans, span{pos + q[2*g], pos + q[2*g+1]})
				}
			}
			continue
		}
		words := strings.Fields(after)
		if len(words) == 0 {
			continue
		}
		first := words[0]
		fw := bareWord(first)
		if fw == "" || isRemoved(first) {
			continue
		}
		if ordinaryAfter[fw] && !looksSecret(first) && !(hasConnector && startsValueRun(words)) {
			continue
		}
		if questionStarters[fw] && !looksSecret(first) {
			continue
		}
		if !hasConnector {
			// Without "is", ":" or "=", only mask a word that looks like a
			// secret, or is followed by "isn't working" and similar.
			next := ""
			if len(words) > 1 {
				next = strings.ToLower(strings.Trim(words[1], ".,;:!?"))
			}
			switch next {
			case "isn't", "isnt", "is", "not", "doesn't", "doesnt", "won't", "wont", "nie", "failed", "fails", "stopped", "ayisebenzi", "was":
			default:
				next = ""
			}
			if !looksSecret(first) && next == "" {
				continue
			}
		}
		off := strings.Index(after, first)
		vStart := pos + off
		vEnd := vStart + len(first)
		// With a connector, keep masking later words of a multi-word value
		// until punctuation, an ordinary joining word or a question word.
		if hasConnector {
			cursor := vEnd
			for n := 0; n < 6; n++ {
				tail := s[cursor:]
				sp := len(tail) - len(strings.TrimLeft(tail, " "))
				if sp == 0 || sp == len(tail) {
					break
				}
				prev := s[vStart:cursor]
				if strings.ContainsAny(prev[len(prev)-1:], ",;.!?") {
					break
				}
				w := strings.Fields(tail)[0]
				bw := bareWord(w)
				if bw == "" || ordinaryAfter[bw] || questionStarters[bw] || isRemoved(w) {
					break
				}
				cursor += sp + strings.Index(tail[sp:], w) + len(w)
				vEnd = cursor
			}
		}
		for vEnd > vStart {
			r, size := utf8.DecodeLastRuneInString(s[vStart:vEnd])
			if strings.ContainsRune(".,;:!?)]}", r) {
				vEnd -= size
				continue
			}
			break
		}
		if vEnd > vStart {
			spans = append(spans, span{vStart, vEnd})
		}
	}

	if len(spans) == 0 {
		return s, nil
	}
	for i := 0; i < len(spans); i++ {
		for j := i + 1; j < len(spans); j++ {
			if spans[j].start < spans[i].start {
				spans[i], spans[j] = spans[j], spans[i]
			}
		}
	}
	var merged []span
	for _, sp := range spans {
		if n := len(merged); n > 0 && sp.start <= merged[n-1].end {
			if sp.end > merged[n-1].end {
				merged[n-1].end = sp.end
			}
			continue
		}
		merged = append(merged, sp)
	}
	var values []string
	for _, sp := range merged {
		values = append(values, s[sp.start:sp.end])
	}
	for i := len(merged) - 1; i >= 0; i-- {
		s = s[:merged[i].start] + redacted + s[merged[i].end:]
	}
	return s, values
}

// MaskRepeated masks each value in text, as a whole word, ignoring case.
func MaskRepeated(text string, values []string) string {
	for _, v := range values {
		v = strings.TrimSpace(v)
		if utf8.RuneCountInString(v) < 3 || v == redacted {
			continue
		}
		re := regexp.MustCompile(`(?i)(^|[^\p{L}\p{N}])` + regexp.QuoteMeta(v) + `($|[^\p{L}\p{N}])`)
		for i := 0; i < 20; i++ {
			next := re.ReplaceAllString(text, "${1}"+redacted+"${2}")
			if next == text {
				break
			}
			text = next
		}
	}
	return text
}

// MaskTypedNames masks personal or client names typed into a guide request
// (such as "invite Naledi Sithole" or "name is Thabo Mokoena") before a record
// is saved to ask-log/. It runs only in Log.Save.
var reTypedName = regexp.MustCompile(`\b((?i:invite|add|colleague|client|person|named|called|name\s+is|full\s+name\s+is|for\s+client))\s+([A-Z][a-z]+(?:\s+(?:van|de|der|du|le|la|di|mc|mac|[A-Z][a-z]+)){1,3})\b`)

func MaskTypedNames(s string) string {
	out, _ := maskTypedNames(s)
	return out
}

func maskTypedNames(s string) (string, []string) {
	var vals []string
	out := reTypedName.ReplaceAllStringFunc(s, func(m string) string {
		g := reTypedName.FindStringSubmatch(m)
		if len(g) >= 3 {
			vals = append(vals, g[2])
			return g[1] + " [removed]"
		}
		return m
	})
	return out, vals
}
