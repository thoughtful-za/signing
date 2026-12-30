package templates

import (
	htmlpkg "html"
	"regexp"
	"strings"

	"github.com/thoughtful-za/signing/internal/store"
)

// Deterministic tidy-up of blocks the Helper adds when it turns a plain
// document into a ready-to-sign template. The model is asked to follow these
// rules, and this pass enforces them when it does not, so results stay the
// same from one run to the next.

var (
	tokenRe       = regexp.MustCompile(`\[\[\s*([a-z][a-z0-9_]{0,47})\s*\]\]`)
	tagRe         = regexp.MustCompile(`<[^>]*>`)
	witnessWordRe = regexp.MustCompile(`(?i)\bwitness`)
	signedAtRe    = regexp.MustCompile(`(?i)\b(signed|done)\b[^.]{0,40}\bat\b`)
	dayOfRe       = regexp.MustCompile(`(?i)\bday\s+of\b`)
	initialWordRe = regexp.MustCompile(`(?i)\binitial(s|led)?\b`)
	deleteOptRe   = regexp.MustCompile(`(?i)delete\s+(whichever|the\s+one|whichever\s+one|whichever\s+is)?\s*(does\s+not|do\s+not|that\s+does\s+not|not)?\s*appl(y|icable)|delete\s+whichever`)
	centuryRe     = regexp.MustCompile(`(^|[^0-9\[])(19|20)[.…_]{2,}`)
	blankOnlyRe   = regexp.MustCompile(`^[\s.…_\-]*$`)
	blockTagRe    = regexp.MustCompile(`(?i)</?(p|h[1-6]|li|tr|div|table|ul|ol)\b[^>]*>|<br\s*/?>`)
	slashSplitRe  = regexp.MustCompile(`\s*/\s*`)
)

type tokPos struct {
	id         string
	start, end int
}

func tokenPositions(html string) []tokPos {
	var out []tokPos
	for _, m := range tokenRe.FindAllStringSubmatchIndex(html, -1) {
		out = append(out, tokPos{id: html[m[2]:m[3]], start: m[0], end: m[1]})
	}
	return out
}

func plainText(html string) string {
	t := strings.ReplaceAll(tagRe.ReplaceAllString(html, " "), "&nbsp;", " ")
	return strings.Join(strings.Fields(htmlpkg.UnescapeString(t)), " ")
}

func blockBounds(html string, i int) (int, int) {
	start := 0
	for _, m := range blockTagRe.FindAllStringIndex(html[:i], -1) {
		start = m[1]
	}
	end := len(html)
	if m := blockTagRe.FindStringIndex(html[i:]); m != nil {
		end = i + m[0]
	}
	return start, end
}

func blockTextAround(html string, i int) string {
	s, e := blockBounds(html, i)
	return plainText(html[s:e])
}

func textBefore(html string, i, n int) string {
	s, _ := blockBounds(html, i)
	t := plainText(html[s:i])
	r := []rune(t)
	if len(r) > n {
		r = r[len(r)-n:]
	}
	return string(r)
}

func fieldIndex(fields []store.Field) map[string]int {
	m := map[string]int{}
	for i, f := range fields {
		m[f.ID] = i
	}
	return m
}

func removeTokens(html string, ids map[string]bool) string {
	return tokenRe.ReplaceAllStringFunc(html, func(tok string) string {
		id := tokenRe.FindStringSubmatch(tok)[1]
		if ids[id] {
			return ""
		}
		return tok
	})
}

// normalizeConversion enforces the conversion rules on the proposed body and
// the new blocks.
func normalizeConversion(html string, fields []store.Field) ([]store.Field, string, bool) {
	return normalizeConversionFrom(html, "", fields)
}

func normalizeConversionFrom(html string, source string, fields []store.Field) (outFields []store.Field, outHTML string, cornerOut bool) {
	defer func() { outFields, outHTML = fields, html }()
	origHTML, origFields := html, append([]store.Field(nil), fields...)
	defer func() {
		if r := recover(); r != nil {
			html, fields = origHTML, origFields
		}
	}()
	fields, html = fixWitnesses(html, fields)
	fields, html = fixSignedAtLine(html, fields)
	fields = fixSigningDates(html, fields)
	fields, html = fixDeleteOptions(html, fields)
	fields, html = fixSlashChoices(html, source, fields)
	fields, html = fixTickLists(html, fields)
	html = dropDeleteNotes(html, fields)
	fields = cleanRadioOptions(fields)
	html = stripDayOfTail(html, fields)
	fields, html = ensureTwoWitnesses(html, source, fields)
	fields = clearNonSigningDates(html, fields)
	for i := range fields {
		f := &fields[i]
		if f.Type != "date" || !f.AutoFillSigningDate {
			continue
		}
		for _, t := range tokenPositions(html) {
			if t.id != f.ID {
				continue
			}
			before := strings.ToLower(textBefore(html, t.start, 40))
			if strings.Contains(before, "every") || strings.Contains(before, "each") {
				f.Type = "short"
				f.AutoFillSigningDate = false
				if strings.EqualFold(f.Label, "Signing date") {
					f.Label = "Pay period"
				}
			}
		}
	}
	fields, corner := fixInitials(html, fields)
	present := map[string]bool{}
	for _, t := range tokenPositions(html) {
		present[t.id] = true
	}
	kept := fields[:0]
	for _, f := range fields {
		if present[f.ID] {
			kept = append(kept, f)
		}
	}
	fields = kept
	cornerOut = corner
	return
}

func isWitness(f store.Field) bool {
	return witnessWordRe.MatchString(f.ID) || witnessWordRe.MatchString(f.Label)
}

// fixWitnesses turns witness lines into witness signature blocks, each with a
// witness name block. The editor has no witness party, so witnesses use the
// Business side.
func fixWitnesses(html string, fields []store.Field) ([]store.Field, string) {
	idx := fieldIndex(fields)
	zone := map[string]bool{}
	inWitnessZone := false
	cursor := 0
	var segs [][2]int
	for _, b := range blockTagRe.FindAllStringIndex(html, -1) {
		if b[0] > cursor {
			segs = append(segs, [2]int{cursor, b[0]})
		}
		cursor = b[1]
	}
	if cursor < len(html) {
		segs = append(segs, [2]int{cursor, len(html)})
	}
	for _, s := range segs {
		p := html[s[0]:s[1]]
		txt := plainText(p)
		if witnessWordRe.MatchString(txt) && len(txt) < 40 && !strings.Contains(txt, "[[") {
			inWitnessZone = true
			continue
		}
		if inWitnessZone {
			ids := tokenPositions(p)
			if len(ids) == 0 && txt != "" && !blankOnlyRe.MatchString(txt) {
				inWitnessZone = false
			}
			for _, t := range ids {
				zone[t.id] = true
			}
		}
	}
	insertAfter := map[string]string{}
	for i := range fields {
		f := &fields[i]
		if !(isWitness(*f) || zone[f.ID]) || f.Type == "initials" {
			continue
		}
		low := strings.ToLower(f.ID + " " + f.Label)
		if strings.Contains(low, "name") && f.Type != "signature" {
			f.Type = "fullname"
			f.Label = "Witness name"
			f.Party = "company"
			f.AutoFillSigningDate = false
			continue
		}
		f.Type = "signature"
		f.Label = "Witness signature"
		f.Party = "company"
		f.Options = nil
		f.AutoFillSigningDate = false
		f.SafeForAutoSign = false
		nameID := f.ID + "_name"
		if _, ok := idx[nameID]; ok || len(nameID) > 48 {
			continue
		}
		hasName := false
		toks := tokenPositions(html)
		for k, t := range toks {
			if t.id == f.ID && k+1 < len(toks) {
				if j, ok := idx[toks[k+1].id]; ok && isWitness(fields[j]) && strings.Contains(strings.ToLower(fields[j].ID+" "+fields[j].Label), "name") {
					hasName = true
				}
			}
		}
		if !hasName {
			insertAfter[f.ID] = nameID
		}
	}
	for sig, name := range insertAfter {
		re := regexp.MustCompile(`\[\[\s*` + regexp.QuoteMeta(sig) + `\s*\]\]`)
		done := false
		html = re.ReplaceAllStringFunc(html, func(tok string) string {
			if done {
				return tok
			}
			done = true
			return tok + " Name: [[" + name + "]]"
		})
		fields = append(fields, store.Field{ID: name, Type: "fullname", Label: "Witness name", Party: "company", Required: false, SafeForAutoSign: true})
	}
	return fields, html
}

// fixSignedAtLine turns "Signed at ___ on this ___ day of ___ 20__" into a place
// text block plus one date block that fills on the signing day.
func fixSignedAtLine(html string, fields []store.Field) ([]store.Field, string) {
	idx := fieldIndex(fields)
	toks := tokenPositions(html)
	drop := map[string]bool{}
	for k, t := range toks {
		j, ok := idx[t.id]
		if !ok || drop[t.id] {
			continue
		}
		f := fields[j]
		if f.Type == "signature" || f.Type == "initials" {
			continue
		}
		before := strings.ToLower(textBefore(html, t.start, 80))
		idLow := strings.ToLower(t.id)
		isDay := strings.Contains(idLow, "signing_day") || strings.Contains(idLow, "day_of") || strings.HasSuffix(idLow, "_day") ||
			dayOfRe.MatchString(before) || strings.HasSuffix(strings.TrimSpace(before), "this")
		if !isDay {
			continue
		}
		ctx := textBefore(html, t.start, 200)
		if !signedAtRe.MatchString(ctx) && !dayOfRe.MatchString(blockTextAround(html, t.start)) && !strings.Contains(idLow, "signing") {
			continue
		}
		for m := k + 1; m < len(toks) && m <= k+3; m++ {
			nid := strings.ToLower(toks[m].id)
			between := plainText(html[toks[m-1].end:toks[m].start])
			jj, known := idx[toks[m].id]
			if !known || fields[jj].Type == "signature" || fields[jj].Type == "initials" {
				break
			}
			if strings.Contains(nid, "month") || strings.Contains(nid, "year") || (blankOnlyRe.MatchString(between) && len(between) < 30) {
				drop[toks[m].id] = true
				continue
			}
			break
		}
		fields[j].Type = "date"
		fields[j].AutoFillSigningDate = true
		fields[j].Label = "Signing date"
		fields[j].Options = nil
	}
	if len(drop) > 0 {
		html = removeTokens(html, drop)
		html = centuryRe.ReplaceAllString(html, "$1")
		kept := fields[:0]
		for _, f := range fields {
			if !drop[f.ID] {
				kept = append(kept, f)
			}
		}
		fields = kept
	}
	idx = fieldIndex(fields)
	for _, t := range tokenPositions(html) {
		j, ok := idx[t.id]
		if !ok || fields[j].Type != "date" {
			continue
		}
		before := strings.ToLower(strings.TrimSpace(textBefore(html, t.start, 60)))
		if (strings.HasSuffix(before, " on") || strings.HasSuffix(before, " on this")) && signedAtRe.MatchString(textBefore(html, t.start, 160)) {
			fields[j].AutoFillSigningDate = true
		}
	}
	return fields, html
}

// fixSigningDates sets the signing-day option on date blocks next to a
// signature, or whose label says signing date.
func fixSigningDates(html string, fields []store.Field) []store.Field {
	idx := fieldIndex(fields)
	toks := tokenPositions(html)
	isSig := func(id string) bool {
		j, ok := idx[id]
		return ok && fields[j].Type == "signature"
	}
	for k, t := range toks {
		j, ok := idx[t.id]
		if !ok || fields[j].Type != "date" || isWitness(fields[j]) {
			continue
		}
		low := strings.ToLower(t.id + " " + fields[j].Label)
		if strings.Contains(low, "signing") || strings.Contains(low, "signature date") || strings.Contains(low, "date signed") || strings.Contains(low, "signed") {
			fields[j].AutoFillSigningDate = true
			continue
		}
		near := false
		if k > 0 && isSig(toks[k-1].id) && len(plainText(html[toks[k-1].end:t.start])) < 60 {
			near = true
		}
		if k+1 < len(toks) && isSig(toks[k+1].id) && len(plainText(html[t.end:toks[k+1].start])) < 60 {
			near = true
		}
		before := strings.ToLower(textBefore(html, t.start, 30))
		if near && !strings.Contains(before, "start") && !strings.Contains(before, "commence") {
			fields[j].AutoFillSigningDate = true
		}
	}
	return fields
}

// fixDeleteOptions turns "A ... / B ... (Delete whichever does not apply.)"
// into one radio block whose choices are the alternatives.
func fixDeleteOptions(html string, fields []store.Field) ([]store.Field, string) {
	locs := deleteOptRe.FindAllStringIndex(html, -1)
	for li := len(locs) - 1; li >= 0; li-- {
		idx := fieldIndex(fields)
		i := locs[li][0]
		start, end := blockBounds(html, i)
		seg := html[start:end]
		var ids []string
		for _, t := range tokenPositions(seg) {
			if _, ok := idx[t.id]; ok {
				ids = append(ids, t.id)
			}
		}
		text := plainText(seg)
		if !strings.Contains(text, "/") {
			continue
		}
		already := false
		for _, id := range ids {
			if f := fields[idx[id]]; f.Type == "radio" || f.Type == "dropdown" {
				already = true
			}
		}
		if already || len(ids) > 2 {
			continue
		}
		body := text
		if note := deleteOptRe.FindStringIndex(text); note != nil {
			body = text[:note[0]]
		}
		body = strings.TrimSpace(strings.Trim(strings.TrimSpace(body), "()."))
		var opts []string
		for _, a := range slashSplitRe.Split(body, -1) {
			a = strings.TrimSpace(tokenRe.ReplaceAllString(a, "______"))
			a = strings.Trim(a, " .;()")
			if a != "" && len([]rune(a)) <= 160 {
				opts = append(opts, a)
			}
		}
		if len(opts) < 2 || len(opts) > 6 {
			continue
		}
		id := ""
		party := "company"
		if len(ids) > 0 {
			id = ids[0]
			party = fields[idx[id]].Party
		} else {
			for n := 1; ; n++ {
				cand := "choice"
				if n > 1 {
					cand = "choice_" + itoa(n)
				}
				if _, ok := idx[cand]; !ok && !strings.Contains(html, "[["+cand+"]]") {
					id = cand
					break
				}
			}
		}
		radio := store.Field{ID: id, Type: "radio", Label: "Choose one", Party: party, Options: opts, Required: true, SafeForAutoSign: party == "company"}
		if len(ids) > 0 {
			fields[idx[id]] = radio
		} else {
			fields = append(fields, radio)
		}
		drop := map[string]bool{}
		for _, extra := range ids[1:] {
			drop[extra] = true
		}
		newSeg := "[[" + id + "]]"
		if len(ids) == 0 {
			newSeg = removeTokens(seg, drop) + " [[" + id + "]]"
		}
		html = html[:start] + newSeg + html[end:]
	}
	return fields, html
}

func itoa(n int) string {
	var b []byte
	for n > 0 {
		b = append([]byte{byte('0' + n%10)}, b...)
		n /= 10
	}
	if len(b) == 0 {
		return "0"
	}
	return string(b)
}

// fixInitials turns blocks the document marks as initials into initials blocks,
// and asks for corner initials on every page when the document mentions initials.
func fixInitials(html string, fields []store.Field) ([]store.Field, bool) {
	idx := fieldIndex(fields)
	corner := false
	for _, t := range tokenPositions(html) {
		j, ok := idx[t.id]
		if !ok {
			continue
		}
		f := &fields[j]
		if f.Type == "signature" || f.Type == "initials" {
			continue
		}
		low := strings.ToLower(t.id + " " + f.Label)
		before := textBefore(html, t.start, 40)
		if (initialWordRe.MatchString(low) || initialWordRe.MatchString(before)) && !witnessWordRe.MatchString(low) {
			f.Type = "initials"
			f.Options = nil
			f.AutoFillSigningDate = false
			corner = true
		}
	}
	if initialWordRe.MatchString(plainText(html)) {
		corner = true
	}
	for _, f := range fields {
		if f.Type == "initials" {
			corner = true
		}
	}
	return fields, corner
}

// ---- deterministic tidy-ups added after the first consistency run ----

var (
	dayOfPlainRe = regexp.MustCompile(`(?is)^\s*DAY\s+OF\b[\s.…_]*((19|20)\b[.…_]*)?`)
	dayOfTailRe  = regexp.MustCompile(`(?is)^((?:\s|<[^>]*>|&nbsp;)*)DAY\s+OF\b((?:\s|<[^>]*>|&nbsp;|[.…_])*)(?:(?:19|20)(?:[.…_]+|(?:\s|<[^>]*>|&nbsp;)*$))?`)
	tickRe       = regexp.MustCompile(`[☒☐☑✓✔]`)
	liRe         = regexp.MustCompile(`(?is)<li\b[^>]*>(.*?)</li>`)
	listRe       = regexp.MustCompile(`(?is)<(ul|ol)\b[^>]*>.*?</(?:ul|ol)>`)
)

// stripDayOfTail removes the leftover "DAY OF .... 20.." wording after the one
// signing date that replaced the day, month and year blanks. Tags are kept.
func stripDayOfTail(html string, fields []store.Field) string {
	idx := fieldIndex(fields)
	toks := tokenPositions(html)
	for k := len(toks) - 1; k >= 0; k-- {
		j, ok := idx[toks[k].id]
		if !ok || fields[j].Type != "date" || !fields[j].AutoFillSigningDate {
			continue
		}
		limit := len(html)
		if k+1 < len(toks) {
			limit = toks[k+1].start
		}
		if limit-toks[k].end > 400 {
			limit = toks[k].end + 400
		}
		seg := html[toks[k].end:limit]
		var plain []byte
		var at []int
		for i := 0; i < len(seg); {
			if seg[i] == '<' {
				if e := strings.IndexByte(seg[i:], '>'); e >= 0 {
					i += e + 1
					continue
				}
			}
			plain = append(plain, seg[i])
			at = append(at, i)
			i++
		}
		m := dayOfPlainRe.FindIndex(plain)
		if m == nil {
			continue
		}
		drop := map[int]bool{}
		for q := m[0]; q < m[1]; q++ {
			drop[at[q]] = true
		}
		var b strings.Builder
		for i := 0; i < len(seg); i++ {
			if !drop[i] {
				b.WriteByte(seg[i])
			}
		}
		html = html[:toks[k].end] + b.String() + html[limit:]
	}
	return html
}

// fixTickLists turns a list of tick options into one radio block whose choices
// are the list items, placed once where the list was.
func fixTickLists(html string, fields []store.Field) ([]store.Field, string) {
	lists := listRe.FindAllStringIndex(html, -1)
	for li := len(lists) - 1; li >= 0; li-- {
		start, end := lists[li][0], lists[li][1]
		seg := html[start:end]
		items := liRe.FindAllStringSubmatch(seg, -1)
		if len(items) < 2 || len(items) > 6 {
			continue
		}
		idx := fieldIndex(fields)
		var ids []string
		seen := map[string]bool{}
		for _, t := range tokenPositions(seg) {
			if _, ok := idx[t.id]; ok && !seen[t.id] {
				seen[t.id] = true
				ids = append(ids, t.id)
			}
		}
		ticked := tickRe.MatchString(plainText(seg))
		repeated := false
		for _, id := range ids {
			if strings.Count(seg, "[["+id+"]]") > 1 {
				repeated = true
			}
		}
		checkboxItems := 0
		for _, it := range items {
			for _, t := range tokenPositions(it[1]) {
				if j, ok := idx[t.id]; ok && fields[j].Type == "checkbox" {
					checkboxItems++
					break
				}
			}
		}
		if !ticked && !repeated && checkboxItems != len(items) {
			continue
		}
		onlyChoice := true
		for _, id := range ids {
			f := fields[idx[id]]
			if f.Type == "signature" || f.Type == "initials" {
				onlyChoice = false
			}
		}
		if !onlyChoice {
			continue
		}
		var opts []string
		party := "company"
		for _, it := range items {
			var keep []string
			for _, t := range tokenPositions(it[1]) {
				if j, ok := idx[t.id]; ok && (fields[j].Type == "number" || fields[j].Type == "short") {
					keep = append(keep, t.id)
				}
			}
			o := tickRe.ReplaceAllString(it[1], "")
			o = tokenRe.ReplaceAllStringFunc(o, func(tok string) string {
				id := tokenRe.FindStringSubmatch(tok)[1]
				for _, k := range keep {
					if k == id {
						return "______"
					}
				}
				return ""
			})
			o = strings.Join(strings.Fields(plainText(o)), " ")
			if o == "" || len([]rune(o)) > 220 {
				opts = nil
				break
			}
			opts = append(opts, o)
		}
		if len(opts) < 2 {
			continue
		}
		id := ""
		if len(ids) > 0 {
			id = ids[0]
			party = fields[idx[id]].Party
		} else {
			for n := 1; ; n++ {
				cand := "choice"
				if n > 1 {
					cand = "choice_" + itoa(n)
				}
				if _, ok := idx[cand]; !ok && !strings.Contains(html, "[["+cand+"]]") {
					id = cand
					break
				}
			}
		}
		radio := store.Field{ID: id, Type: "radio", Label: "Choose one", Party: party, Options: opts, Required: true, SafeForAutoSign: party == "company"}
		drop := map[string]bool{}
		if len(ids) > 0 {
			fields[idx[id]] = radio
			for _, extra := range ids[1:] {
				drop[extra] = true
			}
		} else {
			fields = append(fields, radio)
		}
		if len(drop) > 0 {
			kept := fields[:0]
			for _, f := range fields {
				if !drop[f.ID] {
					kept = append(kept, f)
				}
			}
			fields = kept
		}
		html = html[:start] + "<p>[[" + id + "]]</p>" + html[end:]
	}
	return fields, html
}

// ensureTwoWitnesses adds a second witness signature and name when the source
// document has a Witnesses heading followed by two witness lines but only one
// witness signature was proposed.
func ensureTwoWitnesses(html string, source string, fields []store.Field) ([]store.Field, string) {
	src := plainText(source)
	m := regexp.MustCompile(`(?i)witnesses\s*:`).FindStringIndex(src)
	if m == nil {
		return fields, html
	}
	tail := src[m[1]:]
	if g := strings.Index(strings.ToUpper(tail), "GUIDELINES"); g >= 0 {
		tail = tail[:g]
	}
	lines := len(regexp.MustCompile(`[.…_]{4,}`).FindAllString(tail, -1))
	if lines < 2 {
		return fields, html
	}
	var sigs []string
	for _, f := range fields {
		if f.Type == "signature" && isWitness(f) {
			sigs = append(sigs, f.ID)
		}
	}
	if len(sigs) != 1 {
		return fields, html
	}
	idx := fieldIndex(fields)
	sig2, name2 := "witness_signature_2", "witness_name_2"
	if _, ok := idx[sig2]; ok {
		return fields, html
	}
	anchor := sigs[0]
	last := -1
	for _, t := range tokenPositions(html) {
		if t.id == sigs[0] && last < 0 {
			last = t.start
		}
	}
	for _, t := range tokenPositions(html) {
		if j, ok := idx[t.id]; ok && t.start > last && isWitness(fields[j]) && strings.Contains(strings.ToLower(fields[j].ID+" "+fields[j].Label), "name") {
			anchor = t.id
			break
		}
	}
	re := regexp.MustCompile(`\[\[\s*` + regexp.QuoteMeta(anchor) + `\s*\]\]`)
	loc := re.FindStringIndex(html)
	if loc == nil {
		return fields, html
	}
	end := loc[1]
	if c := strings.Index(html[loc[1]:], "</p>"); c >= 0 && c < 300 {
		end = loc[1] + c
	}
	html = html[:end] + "</p><p>Witness signature: [[" + sig2 + "]] Name: [[" + name2 + "]]" + html[end:]
	fields = append(fields,
		store.Field{ID: sig2, Type: "signature", Label: "Witness signature", Party: "company", Required: false},
		store.Field{ID: name2, Type: "fullname", Label: "Witness name", Party: "company", Required: false, SafeForAutoSign: true},
	)
	return fields, html
}

// clearNonSigningDates turns the signing-day option off for dates that are not
// signing dates, such as an effective, start or commencement date.
func clearNonSigningDates(html string, fields []store.Field) []store.Field {
	idx := fieldIndex(fields)
	for _, t := range tokenPositions(html) {
		j, ok := idx[t.id]
		if !ok || fields[j].Type != "date" || !fields[j].AutoFillSigningDate {
			continue
		}
		low := strings.ToLower(t.id + " " + fields[j].Label)
		if strings.Contains(low, "sign") {
			continue
		}
		if strings.Contains(low, "effective") || strings.Contains(low, "start") || strings.Contains(low, "commence") || strings.Contains(low, "payment") || strings.Contains(low, "birth") {
			fields[j].AutoFillSigningDate = false
		}
	}
	return fields
}

var deleteNoteRe = regexp.MustCompile(`(?i)\s*\(?\s*delete\s+(whichever|the\s+one|whichever\s+one)?\s*(does\s+not|do\s+not|that\s+does\s+not|not)?\s*apply\.?\s*\)?`)

// dropDeleteNotes removes a leftover "(Delete whichever does not apply.)" note
// that sits right after a radio or dropdown block.
func dropDeleteNotes(html string, fields []store.Field) string {
	idx := fieldIndex(fields)
	for _, t := range tokenPositions(html) {
		j, ok := idx[t.id]
		if !ok || (fields[j].Type != "radio" && fields[j].Type != "dropdown") {
			continue
		}
		_, end := blockBounds(html, t.end)
		seg := html[t.end:end]
		if m := deleteNoteRe.FindStringIndex(plainText(seg)); m == nil {
			continue
		}
		// Remove the note text but keep tags.
		cleaned := deleteNoteRe.ReplaceAllString(seg, "")
		if strings.Contains(cleaned, "<") || !strings.Contains(seg, "<") {
			html = html[:t.end] + cleaned + html[end:]
		}
	}
	return html
}

// fixSlashChoices turns "A ... / B ... [[choice]]" into one radio block when the
// source document says to delete whichever does not apply, even if the model
// replaced that note with a plain block.
func fixSlashChoices(html string, source string, fields []store.Field) ([]store.Field, string) {
	if !deleteOptRe.MatchString(plainText(source)) {
		return fields, html
	}
	idx := fieldIndex(fields)
	toks := tokenPositions(html)
	for k := len(toks) - 1; k >= 0; k-- {
		t := toks[k]
		j, ok := idx[t.id]
		if !ok {
			continue
		}
		f := fields[j]
		if f.Type != "short" && f.Type != "multiline" {
			continue
		}
		start, end := blockBounds(html, t.start)
		seg := html[start:end]
		text := plainText(seg)
		if !strings.Contains(text, " / ") || !strings.HasSuffix(strings.TrimSpace(text), "[["+t.id+"]]") && !strings.HasSuffix(strings.TrimRight(text, " ."), "]]") {
			continue
		}
		var ids []string
		for _, u := range tokenPositions(seg) {
			if _, ok := idx[u.id]; ok {
				ids = append(ids, u.id)
			}
		}
		if len(ids) == 0 || ids[len(ids)-1] != t.id || len(ids) > 3 {
			continue
		}
		body := strings.TrimSpace(tokenRe.ReplaceAllString(text, "______"))
		body = strings.TrimSuffix(body, "______")
		var opts []string
		for _, a := range slashSplitRe.Split(body, -1) {
			a = strings.Trim(strings.TrimSpace(a), " .;()")
			if a != "" && len([]rune(a)) <= 160 {
				opts = append(opts, a)
			}
		}
		if len(opts) != 2 {
			continue
		}
		fields[j] = store.Field{ID: t.id, Type: "radio", Label: "Choose one", Party: f.Party, Options: opts, Required: true, SafeForAutoSign: f.Party == "company"}
		drop := map[string]bool{}
		for _, extra := range ids[:len(ids)-1] {
			drop[extra] = true
		}
		if len(drop) > 0 {
			kept := fields[:0]
			for _, g := range fields {
				if !drop[g.ID] {
					kept = append(kept, g)
				}
			}
			fields = kept
		}
		html = html[:start] + "[[" + t.id + "]]" + html[end:]
	}
	return fields, html
}

// cleanRadioOptions drops an option that is only the "delete whichever does not
// apply" instruction.
func cleanRadioOptions(fields []store.Field) []store.Field {
	for i := range fields {
		f := &fields[i]
		if (f.Type != "radio" && f.Type != "dropdown") || len(f.Options) == 0 {
			continue
		}
		var keep []string
		for _, o := range f.Options {
			if deleteOptRe.MatchString(o) && len(strings.Fields(o)) <= 6 {
				continue
			}
			keep = append(keep, o)
		}
		if len(keep) >= 2 {
			f.Options = keep
		}
	}
	return fields
}

var blankRunRe = regexp.MustCompile(`[.…_]{3,}`)

// conversionMissedBlanks reports a conversion that left most blanks without a block.
func conversionMissedBlanks(source, replace string, newCount int) bool {
	blanks := len(blankRunRe.FindAllString(plainText(source), -1))
	if blanks < 4 {
		return false
	}
	blocks := len(tokenRe.FindAllString(replace, -1))
	_ = newCount
	return blocks*2 < blanks
}
