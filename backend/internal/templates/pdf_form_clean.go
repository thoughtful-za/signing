package templates

import (
	"html"
	"regexp"
	"strings"
	"unicode"
)

const formLabelMax = 90

func formRe(s string) *regexp.Regexp {
	return regexp.MustCompile(strings.ReplaceAll(s, "~", string(rune(92))))
}

var (
	formBlankRe        = formRe("_{2,}|~.{3,}|…+|[☐☑☒□■▪]")
	formEmptyRe        = formRe("~([~s._-]*~)|~[[~s._-]*~]|~{~s*~}")
	formIndexRe        = formRe("~[([0-9]+)~]")
	formRowRe          = formRe("(?i)[_ ]Row[_ ]([0-9]+)$")
	formNumSuffixRe    = formRe("_[0-9]+$")
	formLeadingListRe  = formRe("^(?:[0-9]{1,2}[.)]? +|[a-h][.)] +)+")
	formMoneyRe        = formRe("^(?:R *[0-9]+(?: *[.,] *[0-9]+)? *)+$")
	formParenRe        = formRe("(~p{L})~(")
	formPairRe         = formRe("(?i)^((?:(?:area|dialling|dialing|country|postal|branch) +)?code)(?: *[~([].*?[~])])? *[/_&,:;-]* *(?:and +)?((?:contact|telephone|tel~b|phone|cell|mobile|fax|facsimile|e-?mail).*)$")
	formCodeOnlyRe     = formRe("(?i)^(?:(?:area|dialling|dialing|country|postal|branch) +)?code$")
	formContactRe      = formRe("(?i)contact|telephone|tel~b|phone|cellphone|mobile|fax|facsimile")
	formSplitInitialRe = formRe("(^|[ ~(])([B-HJ-Z]) ([a-z]{2,})")
	formCamelRe        = formRe("([a-z])([A-Z][a-z])")

	formPlaceRe        = formRe("^(?:(?:thus|so) )?(?:(?:signed|sign|executed|done|made|witnessed|declared|dated|concluded)(?: (?:and|/) ?dated| and signed)? (?:at|in)|signedat|place(?: of (?:signing|signature|execution|sign|birth|residence|work|agreement|delivery|meeting|employment|business))?|(?:signing|signature|execution) (?:place|location|town|city)|location(?: of signing)?|at(?: .+)?|where(?: (?:it|was it) )?signed|town|city|venue)$")
	formDateRe         = formRe("(?:^|[^a-z])(?:date|dates|dated|dob)(?:$|[^a-z])|(?:birth|signing|signature|signed|start|end|expiry|incident|effective|commencement|termination)date|date(?:signed|of|on|received)")
	formSigningDateRe  = formRe("(?:date *(?:of *)?(?:sign(?:ed|ing|ature)?|execution)|sign(?:ed|ing|ature)? *(?:date|on)|dated on)")
	formOtherDateRe    = formRe("birth|dob|born|received|incident|start|end date|commenc|expir|terminat|appoint|effective|due|reported|registr|issued")
	formSignatureRe    = formRe("(?:^|[a-z' ]* )?(?:electronic |digital )?signatures?(?: (?:of|by|for) .+)?$|^(?:please )?sign (?:here|below)$|^sign$|^signed by(?: .+)?$|^signed$")
	formNotSignatureRe = formRe("(?:^| )(?:date|dated|day|month|year|time|place|location|print|printed|capacity|designation|reason|title|number|address|name|must|pages)(?: |$)")
	formInitialsRe     = formRe("(?:^| )initials?(?: |$)")
	formDirectPlaceRe  = formRe("(?i)(?:^| )(?:(?:signed|sign|executed|done|witnessed|declared|concluded|dated)(?: *(?:and|&) *dated)? *(?:at|in)|place of signing|at)$")
)

func formHasLetters(s string) bool {
	for _, r := range s {
		if unicode.IsLetter(r) {
			return true
		}
	}
	return false
}

func formTrimEdges(s string) string {
	return strings.TrimFunc(s, func(r rune) bool {
		return unicode.IsSpace(r) || strings.ContainsRune(":;,.-_/|*+<>•‣·…–", r)
	})
}

// tidyFormLabel removes empty brackets, blank writing lines and stray edge
// punctuation. Meaningful parentheses such as (s) and (B) are kept.
func tidyFormLabel(s string) string {
	s = html.UnescapeString(s)
	s = strings.ReplaceAll(s, "—", "-")
	s = formBlankRe.ReplaceAllString(s, " ")
	s = formIndexRe.ReplaceAllString(s, " $1 ")
	for k := 0; k < 2; k++ {
		s = formEmptyRe.ReplaceAllString(s, " ")
	}
	s = strings.ReplaceAll(s, "_", " ")
	s = formParenRe.ReplaceAllString(s, "$1 (")

	rs := []rune(s)
	drop := make([]bool, len(rs))
	var stack []int
	for i, r := range rs {
		switch r {
		case '(', '[':
			stack = append(stack, i)
		case ')', ']':
			matched := false
			if n := len(stack); n > 0 {
				o := rs[stack[n-1]]
				if o == '(' && r == ')' || o == '[' && r == ']' {
					stack = stack[:n-1]
					matched = true
				}
			}
			drop[i] = !matched
		}
	}
	for _, i := range stack {
		drop[i] = true
	}
	var b strings.Builder
	for i, r := range rs {
		if drop[i] {
			b.WriteRune(' ')
		} else {
			b.WriteRune(r)
		}
	}
	s = strings.Join(strings.Fields(b.String()), " ")
	for _, suffix := range []string{"(s)", "(es)", "(s/es)", "(S)", "(a)"} {
		s = strings.ReplaceAll(s, " "+suffix, suffix)
	}
	s = strings.ReplaceAll(s, "( ", "(")
	s = strings.ReplaceAll(s, " )", ")")
	s = strings.ReplaceAll(s, "E -mail", "E-mail")
	for _, p := range []string{",", ";", ":"} {
		s = strings.ReplaceAll(s, " "+p, p)
		for strings.Contains(s, p+p) {
			s = strings.ReplaceAll(s, p+p, p)
		}
	}
	return formTrimEdges(s)
}

func formJunkLabel(s string) bool {
	s = strings.TrimSpace(s)
	if poorLabel(s) || !formHasLetters(s) || genericFieldName(s) {
		return true
	}
	letters, others := 0, 0
	for _, r := range s {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			letters++
		} else if !unicode.IsSpace(r) {
			others++
		}
	}
	if others > letters {
		return true
	}
	switch strings.ToLower(s) {
	case "undefined", "and", "or", "the", "to", "in", "on", "at", "by", "is", "this", "of":
		return true
	}
	return strings.HasPrefix(strings.ToLower(s), "undefined")
}

func shortenFormLabel(s string, max int) string {
	s = formTrimEdges(s)
	r := []rune(s)
	if len(r) <= max || max <= 0 {
		return s
	}
	if i := strings.Index(s, " ("); i >= 10 {
		head := formTrimEdges(s[:i])
		if len([]rune(head)) <= max && formHasLetters(head) {
			return head
		}
	}
	for _, sep := range []string{". ", "; ", ": "} {
		if i := strings.Index(s, sep); i >= 10 && len([]rune(s[:i])) <= max && len(strings.Fields(s[:i])) >= 2 {
			return formTrimEdges(s[:i])
		}
	}
	cut := string(r[:max])
	if r[max] != ' ' {
		if i := strings.LastIndex(cut, " "); i >= max/3 {
			cut = cut[:i]
		}
	}
	if o := strings.LastIndex(cut, "("); o >= 0 && !strings.Contains(cut[o:], ")") {
		cut = cut[:o]
	}
	words := strings.Fields(cut)
	for len(words) > 1 {
		switch strings.ToLower(formTrimEdges(words[len(words)-1])) {
		case "and", "or", "of", "the", "to", "in", "a", "an", "which", "is", "are", "for", "with", "by", "on", "at", "that", "this", "if", "as", "from", "was", "has", "have", "be":
			words = words[:len(words)-1]
			continue
		}
		break
	}
	return formTrimEdges(strings.Join(words, " "))
}

func formUpperHeading(s string) bool {
	up := 0
	for _, r := range s {
		if unicode.IsUpper(r) {
			up++
		} else if unicode.IsLower(r) {
			return false
		}
	}
	return up >= 5 && strings.Contains(strings.TrimSpace(s), " ")
}

func formPair(s string) (string, string, bool) {
	s = strings.Join(strings.Fields(strings.ReplaceAll(s, "_", " ")), " ")
	m := formPairRe.FindStringSubmatch(s)
	if m == nil {
		return "", "", false
	}
	code := tidyFormLabel(m[1])
	rest := tidyFormLabel(m[2])
	if rest == "" {
		return "", "", false
	}
	return code, rest, true
}

func stripFormCodePrefix(s string) string {
	if _, rest, ok := formPair(s); ok {
		// Remove code boxes. An explicit combination such as "Postal code and ..."
		// is unusual before a contact field; keep branch codes if needed.
		low := strings.ToLower(s)
		if strings.HasPrefix(low, "code") || strings.HasPrefix(low, "area code") || strings.HasPrefix(low, "postal code") ||
			strings.HasPrefix(low, "country code") || strings.HasPrefix(low, "dialling code") || strings.HasPrefix(low, "dialing code") {
			return rest
		}
	}
	return s
}

func formMetadataLabel(raw string, isName bool) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	low := strings.ToLower(raw)
	if i := strings.Index(low, ":signer:"); i >= 0 {
		switch {
		case strings.Contains(low[i:], ":signer:signature"):
			return "Signature"
		case strings.Contains(low[i:], ":signer:date"):
			return "Signing date"
		case strings.Contains(low[i:], ":signer:initials"):
			return "Initials"
		}
	}
	row := ""
	if m := formRowRe.FindStringSubmatchIndex(raw); m != nil {
		row = " Row " + raw[m[2]:m[3]]
		raw = raw[:m[0]]
	}
	if isName {
		if t := formNumSuffixRe.ReplaceAllString(raw, ""); t != raw && formHasLetters(t) {
			raw = t
		}
	}
	raw = formBlankUnderscores(raw)
	parts := strings.Split(raw, "_")
	var kept []string
	for _, p := range parts {
		if isName && !strings.Contains(strings.TrimSpace(p), " ") {
			p = formCamelRe.ReplaceAllString(p, "$1 $2")
		}
		c := tidyFormLabel(p)
		if c == "" || !formHasLetters(c) {
			continue
		}
		if len(parts) > 1 && formMoneyRe.MatchString(c) {
			continue
		}
		kept = append(kept, c)
	}
	if len(kept) > 1 {
		if formUpperHeading(kept[0]) {
			kept = kept[1:]
		}
	}
	var s string
	if len(kept) <= 1 {
		s = strings.Join(kept, " ")
	} else {
		kept[0] = formCodeStripLeading(kept)
		if kept[0] == "" {
			kept = kept[1:]
		}
		if len(kept) == 1 {
			s = kept[0]
		} else {
			first, last := kept[0], kept[len(kept)-1]
			joined := strings.Join(kept, " ")
			plainName := isName
			for _, k := range kept {
				if strings.Contains(k, " ") || k != strings.ToLower(k) {
					plainName = false
				}
			}
			switch {
			case plainName:
				s = joined
			case len([]rune(first)) > 45 && len([]rune(last)) <= 55 && len([]rune(joined)) > 60 && (strings.Contains(first, " ") && len(strings.Fields(first)) >= 7):
				s = last
			default:
				rest := strings.Join(kept[1:], " ")
				if len([]rune(joined)) > formLabelMax {
					if i := strings.Index(rest, ". "); i > 0 {
						rest = rest[:i]
					}
				}
				if len([]rune(first)) <= 24 {
					s = first + " (" + shortenFormLabel(rest, formLabelMax-len([]rune(first))-3) + ")"
				} else if len([]rune(rest)) <= 30 {
					s = first + " (" + rest + ")"
				} else {
					s = first + " (" + shortenFormLabel(rest, 30) + ")"
				}
				if len([]rune(s)) > formLabelMax+8 {
					s = shortenFormLabel(first, formLabelMax)
				}
			}
		}
	}
	s = stripFormCodePrefix(tidyFormLabel(s))
	if s == "" {
		return ""
	}
	if row != "" {
		return shortenFormLabel(s, formLabelMax-len(row)) + row
	}
	if len([]rune(s)) <= formLabelMax+8 && strings.HasSuffix(s, ")") {
		return s
	}
	return shortenFormLabel(s, formLabelMax)
}

func formBlankUnderscores(s string) string {
	var b strings.Builder
	rs := []rune(s)
	for i := 0; i < len(rs); {
		if rs[i] != '_' {
			b.WriteRune(rs[i])
			i++
			continue
		}
		j := i
		for j < len(rs) && rs[j] == '_' {
			j++
		}
		if j-i == 1 {
			b.WriteRune('_')
		} else {
			b.WriteRune(' ')
		}
		i = j
	}
	return b.String()
}

func formCodeStripLeading(kept []string) string {
	if len(kept) > 1 && formCodeOnlyRe.MatchString(kept[0]) {
		next := strings.ToLower(kept[1])
		for _, p := range []string{"contact", "telephone", "tel", "phone", "cell", "mobile", "fax", "facsimile", "e-mail", "email"} {
			if strings.HasPrefix(next, p) {
				return ""
			}
		}
	}
	return kept[0]
}

func formFieldMetadata(f pdfFormField) string {
	low := strings.ToLower(f.name + " " + f.alt)
	if strings.Contains(low, ":signer:signature") {
		return "Signature"
	}
	if tip := formMetadataLabel(f.alt, false); !formJunkLabel(tip) {
		return tip
	}
	if name := formMetadataLabel(lastNamePart(f.name), true); !formJunkLabel(name) {
		return name
	}
	return ""
}

func formContextLabel(s string) string {
	c := tidyFormLabel(s)
	c = formLeadingListRe.ReplaceAllString(c, "")
	words := strings.Fields(c)
	// Remove a short lowercase fragment from the previous column.
	for k := 1; k <= 6 && k+1 < len(words); k++ {
		w := []rune(words[k])
		if len(w) == 0 || !unicode.IsUpper(w[0]) {
			continue
		}
		lower := true
		for _, prev := range words[:k] {
			for _, r := range prev {
				if !unicode.IsLower(r) {
					lower = false
				}
			}
		}
		if lower {
			words = words[k:]
		} else if k == 3 && len(words) > 6 && len(c) > 80 {
			// A heading such as "Method of notification" can precede the
			// actual label in the next column.
			words = words[k:]
		}
		break
	}
	if len(words) > 1 && len(words[0]) == 1 && words[0][0] >= 'B' && words[0][0] <= 'H' {
		switch strings.ToLower(words[1]) {
		case "has", "have", "is", "was", "are", "of", "the", "to", "and", "in", "will", "must":
			words = words[1:]
		}
	}
	c = strings.Join(words, " ")
	c = formSplitInitialRe.ReplaceAllStringFunc(c, func(m string) string {
		parts := formSplitInitialRe.FindStringSubmatch(m)
		switch strings.ToLower(parts[3]) {
		case "and", "or", "the", "of", "to", "in", "is", "has", "for", "with":
			return m
		}
		return parts[1] + parts[2] + parts[3]
	})
	c = stripFormCodePrefix(tidyFormLabel(c))
	if formJunkLabel(c) {
		return ""
	}
	return c
}

func formWords(s string) string {
	s = formIndexRe.ReplaceAllString(s, " ")
	s = formCamelRe.ReplaceAllString(s, "$1 $2")
	s = strings.NewReplacer("_", " ", "-", " ", ".", " ", ":", " ", "?", " ", "(", " ", ")", " ", "[", " ", "]", " ").Replace(s)
	return strings.ToLower(strings.Join(strings.Fields(s), " "))
}

func formWordsNoNumber(s string) string {
	words := strings.Fields(formWords(s))
	for len(words) > 1 {
		last := words[len(words)-1]
		if strings.Trim(last, "0123456789") != "" {
			break
		}
		words = words[:len(words)-1]
	}
	// "Signature1" and similar numbered names.
	if len(words) == 1 {
		w := words[0]
		if t := strings.TrimRight(w, "0123456789"); t == "signature" || t == "sign" || t == "initials" || t == "date" {
			return t
		}
	}
	return strings.Join(words, " ")
}

func formIsPlace(s string) bool {
	w := formWordsNoNumber(s)
	if w == "" {
		return false
	}
	if strings.HasPrefix(w, "at ") {
		// Only "at ... on ..." describes a place and date.
		return w == "at ..." || strings.Contains(w+" ", " on ")
	}
	if strings.HasPrefix(w, "signed in ") {
		rest := strings.TrimPrefix(w, "signed in ")
		for _, x := range []string{"triplicate", "duplicate", "counterpart", "presence"} {
			if strings.Contains(rest, x) {
				return false
			}
		}
		// "Signed in person" is not a location.
		if rest == "person" {
			return false
		}
	}
	return formPlaceRe.MatchString(w)
}

func formIsSignature(s string) bool {
	low := strings.ToLower(s)
	if strings.Contains(low, ":signer:signature") {
		return true
	}
	if formIsPlace(s) {
		return false
	}
	w := formWordsNoNumber(s)
	if w == "" || formNotSignatureRe.MatchString(w) {
		return false
	}
	if strings.HasPrefix(w, "signed by") {
		// "Signed by" usually asks for the name of the signatory, unless it is
		// simply the signature instruction. Keep names as text.
		return w == "signed by"
	}
	if strings.Contains(w, "/") && !strings.HasPrefix(w, "signature of ") {
		return false
	}
	if strings.Contains(w, "/") {
		for _, x := range []string{"/ date", "/date", "/ name", "/name"} {
			if strings.Contains(w, x) {
				return false
			}
		}
	}
	if strings.HasPrefix(w, "no ") || strings.Contains(w, "without ") || strings.Contains(w, "copy of ") {
		return false
	}
	return formSignatureRe.MatchString(w)
}

func formClassText(f pdfFormField) string {
	candidates := []string{f.alt, lastNamePart(f.name)}
	for k, raw := range candidates {
		raw = strings.TrimSpace(raw)
		if raw == "" {
			continue
		}
		low := strings.ToLower(raw)
		if strings.Contains(low, ":signer:") {
			return formMetadataLabel(raw, k == 1)
		}
		if formIsPlace(raw) {
			return raw
		}
		l := formMetadataLabel(raw, k == 1)
		if l == "" {
			continue
		}
		if formJunkLabel(l) {
			w := formWordsNoNumber(l)
			if w == "signature" || w == "date" || w == "signed" || w == "sign" {
				return l
			}
			continue
		}
		return l
	}
	return ""
}

func formTextFieldType(f pdfFormField, w, h float64) (string, bool) {
	for _, raw := range []string{f.name, f.alt} {
		if strings.Contains(strings.ToLower(raw), ":signer:signature") {
			return "signature", false
		}
	}
	primary := formClassText(f)
	words := formWordsNoNumber(primary)
	if formIsPlace(primary) {
		return "location", false
	}
	// A place named internally should not become a signature because of a
	// vague tooltip.
	if formIsPlace(lastNamePart(f.name)) && !formIsSignature(primary) {
		return "location", false
	}
	if formSigningDateRe.MatchString(words) && !formOtherDateRe.MatchString(words) {
		return "date", true
	}
	if f.dateFmt || formDateRe.MatchString(words) {
		return "date", false
	}
	if formInitialsRe.MatchString(words) && h < 40 && w < 120 && !strings.Contains(words, "name") &&
		!strings.Contains(words, "initial payment") && !strings.Contains(words, "initial deposit") &&
		(strings.Contains(words, "initials") || words == "initial") {
		return "initials", false
	}
	if formIsSignature(primary) {
		return "signature", false
	}
	// A field named Signature with a tooltip that does not contradict it.
	if primary == "" || formJunkLabel(f.alt) {
		if formIsSignature(lastNamePart(f.name)) {
			return "signature", false
		}
	}
	if f.ff&ffMultiline != 0 || h >= 28 {
		return "multiline", false
	}
	return "short", false
}
