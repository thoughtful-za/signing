package templates

import (
	"regexp"
	"strings"
	"unicode"

	"github.com/thoughtful-za/signing/internal/pdf"
	"github.com/thoughtful-za/signing/internal/store"
)

// conversionSourceHTML is the document being turned into a template.
func conversionSourceHTML(attach, msg string) string {
	if strings.TrimSpace(attach) != "" {
		return attach
	}
	return msg
}

func isPictureFieldID(id string) bool {
	id = strings.ToLower(strings.TrimSpace(id))
	return id == "picture" || strings.HasPrefix(id, "picture:")
}

func normalizeFillID(id string) string {
	return strings.ToLower(strings.TrimSpace(id))
}

// collectFillIDs lists fill-in placeholders in order, including repeats.
// Picture markers are not fill-in fields.
func collectFillIDs(html string) []string {
	var ids []string
	for _, m := range fieldTokenRe.FindAllStringSubmatch(html, -1) {
		id := m[1]
		if id == "" {
			id = m[2]
		}
		id = normalizeFillID(id)
		if id == "" || isPictureFieldID(id) {
			continue
		}
		ids = append(ids, id)
	}
	for _, m := range dataFieldRe.FindAllStringSubmatch(html, -1) {
		id := normalizeFillID(m[1])
		if id == "" || isPictureFieldID(id) {
			continue
		}
		ids = append(ids, id)
	}
	return ids
}

type fillSlot struct {
	id          string
	left, right string
	block       string
}

type fillHit struct {
	id         string
	start, end int
}

func fillHits(html string) []fillHit {
	var hits []fillHit
	add := func(id string, start, end int) {
		id = normalizeFillID(id)
		if id == "" || isPictureFieldID(id) {
			return
		}
		hits = append(hits, fillHit{id: id, start: start, end: end})
	}
	for _, m := range fieldTokenRe.FindAllStringSubmatchIndex(html, -1) {
		id := ""
		if m[2] >= 0 {
			id = html[m[2]:m[3]]
		} else if m[4] >= 0 {
			id = html[m[4]:m[5]]
		}
		add(id, m[0], m[1])
	}
	for _, m := range dataFieldRe.FindAllStringSubmatchIndex(html, -1) {
		if m[2] >= 0 {
			add(html[m[2]:m[3]], m[0], m[1])
		}
	}
	for i := 0; i < len(hits); i++ {
		for j := i + 1; j < len(hits); j++ {
			if hits[j].start < hits[i].start {
				hits[i], hits[j] = hits[j], hits[i]
			}
		}
	}
	return hits
}

func clipContext(s string, before bool) string {
	r := []rune(strings.TrimSpace(s))
	if len(r) > 48 {
		if before {
			r = r[len(r)-48:]
		} else {
			r = r[:48]
		}
	}
	return strings.TrimSpace(string(r))
}

func fillSlots(html string) []fillSlot {
	hits := fillHits(html)
	var slots []fillSlot
	for i, h := range hits {
		leftFrom := 0
		if i > 0 {
			leftFrom = hits[i-1].end
		}
		rightTo := len(html)
		if i+1 < len(hits) {
			rightTo = hits[i+1].start
		}
		slots = append(slots, fillSlot{
			id:    h.id,
			left:  clipContext(plainText(stripFillTokens(html[leftFrom:h.start])), true),
			right: clipContext(plainText(stripFillTokens(html[h.end:rightTo])), false),
			block: blockTextAround(html, h.start),
		})
	}
	return slots
}

func stripFillTokens(s string) string {
	s = fieldTokenRe.ReplaceAllString(s, " ")
	s = dataFieldRe.ReplaceAllString(s, " ")
	return s
}

func contextKey(s string) string {
	s = strings.ToLower(plainText(s))
	var b strings.Builder
	prevSpace := false
	for _, r := range s {
		if unicode.IsSpace(r) {
			if !prevSpace {
				b.WriteByte(' ')
				prevSpace = true
			}
			continue
		}
		prevSpace = false
		b.WriteRune(r)
	}
	return strings.TrimSpace(b.String())
}

func lastWords(s string, n int) string {
	f := strings.Fields(contextKey(s))
	if len(f) > n {
		f = f[len(f)-n:]
	}
	return strings.Join(f, " ")
}

func firstWords(s string, n int) string {
	f := strings.Fields(contextKey(s))
	if len(f) > n {
		f = f[:n]
	}
	return strings.Join(f, " ")
}

func contextClose(a, b string, before bool) bool {
	a, b = contextKey(a), contextKey(b)
	if a == "" && b == "" {
		return true
	}
	if a == "" || b == "" {
		return false
	}
	if a == b || strings.Contains(a, b) || strings.Contains(b, a) {
		return true
	}
	if before {
		return lastWords(a, 3) != "" && lastWords(a, 3) == lastWords(b, 3)
	}
	return firstWords(a, 3) != "" && firstWords(a, 3) == firstWords(b, 3)
}

func samePlace(a, b fillSlot) bool {
	return contextClose(a.left, b.left, true) && contextClose(a.right, b.right, false)
}

var dateComponentIDRe = regexp.MustCompile(`(?i)(^|_)(day|month|year|signing_day|signing_month|signing_year)(_|$)`)

func isDateComponentSlot(slot fillSlot) bool {
	if dateComponentIDRe.MatchString(slot.id) {
		return true
	}
	around := slot.left + " " + slot.right + " " + slot.block
	return dayOfRe.MatchString(around)
}

func sourceHasSignedDateLine(source string) bool {
	t := plainText(source)
	return signedAtRe.MatchString(t) || dayOfRe.MatchString(t)
}

func replaceHasDateField(replace string, fields []store.Field) bool {
	ids := map[string]bool{}
	for _, id := range collectFillIDs(replace) {
		ids[id] = true
	}
	for _, f := range fields {
		if f.Type == "date" && ids[normalizeFillID(f.ID)] {
			return true
		}
	}
	low := strings.ToLower(plainText(replace) + " " + replace)
	return strings.Contains(low, "signed") && len(ids) > 0
}

func sourceChoiceIDs(source string) map[string]bool {
	out := map[string]bool{}
	mark := func(seg string) {
		for _, id := range collectFillIDs(seg) {
			out[id] = true
		}
	}
	for _, loc := range deleteOptRe.FindAllStringIndex(source, -1) {
		start, end := blockBounds(source, loc[0])
		mark(source[start:end])
	}
	for _, loc := range listRe.FindAllStringIndex(source, -1) {
		seg := source[loc[0]:loc[1]]
		if tickRe.MatchString(plainText(seg)) {
			mark(seg)
		}
	}
	return out
}

func choiceMergeKept(source, replace string, fields []store.Field, sourceIDs map[string]bool) bool {
	choice := sourceChoiceIDs(source)
	if len(choice) == 0 {
		return false
	}
	replaceIDs := map[string]bool{}
	for _, id := range collectFillIDs(replace) {
		replaceIDs[id] = true
	}
	for id := range choice {
		if replaceIDs[id] {
			return true
		}
	}
	for _, f := range fields {
		if (f.Type == "radio" || f.Type == "dropdown") && replaceIDs[normalizeFillID(f.ID)] {
			return true
		}
	}
	for id := range replaceIDs {
		if !sourceIDs[id] {
			return true
		}
	}
	return false
}

func fieldsFromHelper(in []helperNewField) []store.Field {
	var out []store.Field
	for _, nf := range in {
		out = append(out, store.Field{ID: normalizeFillID(strings.Trim(nf.ID, "[]{} ")), Type: strings.ToLower(strings.TrimSpace(nf.Type)), Label: nf.Label, Party: nf.Party})
	}
	return out
}

// conversionLostSourceFields returns source placeholders that disappeared from
// the conversion and were not replaced by a same-place rename or a kept merge.
func conversionLostSourceFields(source, replace string, fields []store.Field) []string {
	srcSlots := fillSlots(source)
	if len(srcSlots) == 0 {
		return nil
	}
	dstSlots := fillSlots(replace)
	used := make([]bool, len(dstSlots))
	matched := make([]bool, len(srcSlots))

	for i, src := range srcSlots {
		for j, dst := range dstSlots {
			if used[j] || dst.id != src.id {
				continue
			}
			used[j] = true
			matched[i] = true
			break
		}
	}
	for i, src := range srcSlots {
		if matched[i] {
			continue
		}
		for j, dst := range dstSlots {
			if used[j] {
				continue
			}
			if samePlace(src, dst) {
				used[j] = true
				matched[i] = true
				break
			}
		}
	}

	sourceIDs := map[string]bool{}
	for _, s := range srcSlots {
		sourceIDs[s.id] = true
	}
	dateOK := sourceHasSignedDateLine(source) && replaceHasDateField(replace, fields)
	choiceOK := choiceMergeKept(source, replace, fields, sourceIDs)

	var lost []string
	seen := map[string]bool{}
	for i, src := range srcSlots {
		if matched[i] {
			continue
		}
		if dateOK && isDateComponentSlot(src) {
			continue
		}
		if choiceOK && sourceChoiceIDs(source)[src.id] {
			continue
		}
		if !seen[src.id] {
			lost = append(lost, src.id)
			seen[src.id] = true
		}
	}
	return lost
}

func conversionDroppedPictures(source, replace string) bool {
	need := sourcePictureIDs(source)
	if len(need) == 0 {
		return false
	}
	got := map[string]int{}
	for _, id := range pdf.CollectPictureIDs(replace) {
		got[id]++
	}
	for _, m := range helperPicIDRe.FindAllStringSubmatch(replace, -1) {
		got[m[1]]++
	}
	for id, n := range need {
		if got[id] < n {
			return true
		}
	}
	return false
}

var helperPicIDRe = regexp.MustCompile(`\[\[picture:([A-Za-z0-9_-]{8,64})\]\]`)

func sourcePictureIDs(source string) map[string]int {
	need := map[string]int{}
	for _, id := range pdf.CollectPictureIDs(source) {
		need[id]++
	}
	for _, m := range helperPicIDRe.FindAllStringSubmatch(source, -1) {
		if need[m[1]] == 0 {
			need[m[1]]++
		}
	}
	return need
}

func conversionDropProblem(source, replace string, fields []store.Field) string {
	if conversionDroppedPictures(source, replace) {
		return "the conversion dropped a picture from the source document"
	}
	if lost := conversionLostSourceFields(source, replace, fields); len(lost) > 0 {
		return "the conversion dropped fill-in blocks that were already in the document: " + strings.Join(lost, ", ")
	}
	return ""
}

func inferRecoveredField(id string) store.Field {
	id = normalizeFillID(id)
	party := "company"
	if strings.HasPrefix(id, "cl_") || strings.HasPrefix(id, "client") {
		party = "client"
	}
	typ := "short"
	label := strings.ReplaceAll(id, "_", " ")
	low := id
	switch {
	case strings.Contains(low, "sig") && !strings.Contains(low, "signer"):
		typ = "signature"
	case strings.Contains(low, "initial"):
		typ = "initials"
	case strings.Contains(low, "signer") || strings.HasSuffix(low, "name") || strings.Contains(low, "_name"):
		typ = "fullname"
	case strings.Contains(low, "address") || strings.Contains(low, "place") || strings.Contains(low, "location"):
		typ = "location"
	case strings.Contains(low, "date"):
		typ = "date"
	case strings.Contains(low, "email"):
		typ = "email"
	case strings.Contains(low, "phone") || strings.Contains(low, "mobile"):
		typ = "phone"
	case strings.Contains(low, "cost") || strings.Contains(low, "fee") || strings.Contains(low, "amount") || strings.Contains(low, "price") || strings.Contains(low, "pay"):
		typ = "number"
	case strings.Contains(low, "desc") || strings.Contains(low, "note") || strings.Contains(low, "maint"):
		typ = "multiline"
	}
	f := store.Field{ID: id, Type: typ, Label: label, Party: party, Required: true}
	if party == "company" {
		f.SafeForAutoSign = true
	}
	if typ == "date" && (strings.Contains(low, "sign") || strings.HasSuffix(low, "_date") && (strings.HasPrefix(low, "co_") || strings.HasPrefix(low, "cl_"))) {
		if strings.HasSuffix(low, "_date") && (low == "co_date" || low == "cl_date" || strings.Contains(low, "sign")) {
			f.AutoFillSigningDate = true
		}
	}
	return f
}

func fieldDefForID(id string, have []store.Field, declared []helperNewField) (store.Field, bool) {
	id = normalizeFillID(id)
	for _, f := range have {
		if normalizeFillID(f.ID) == id {
			return f, true
		}
	}
	cleaned, ok := cleanHelperNewFields(declared, map[string]bool{}, map[string]int{}, map[string]int{id: 1})
	if ok {
		for _, f := range cleaned {
			if f.ID == id {
				return f, true
			}
		}
	}
	if !helperNewIDRe.MatchString(id) {
		return store.Field{}, false
	}
	return inferRecoveredField(id), true
}

type plainMap struct {
	collapsed string
	htmlAt    []int
}

func utf8Decode(s string) (rune, int) {
	for i, r := range s {
		if i == 0 {
			return r, len(string(r))
		}
	}
	return 0, 1
}

func rebuildPlainMap(html string) plainMap {
	type pair struct {
		ch rune
		at int
	}
	var runes []pair
	inTag := false
	for i := 0; i < len(html); {
		if html[i] == '<' {
			inTag = true
			i++
			continue
		}
		if inTag {
			if html[i] == '>' {
				inTag = false
				runes = append(runes, pair{ch: ' ', at: i})
			}
			i++
			continue
		}
		r, size := utf8Decode(html[i:])
		runes = append(runes, pair{ch: r, at: i})
		i += size
	}
	var b strings.Builder
	var at []int
	prevSpace := true
	for _, p := range runes {
		r := p.ch
		if unicode.IsSpace(r) || r == '\u00a0' {
			if !prevSpace {
				b.WriteByte(' ')
				at = append(at, p.at)
				prevSpace = true
			}
			continue
		}
		prevSpace = false
		s := string(r)
		b.WriteString(s)
		for k := 0; k < len(s); k++ {
			at = append(at, p.at)
		}
	}
	collapsed := b.String()
	if strings.HasPrefix(collapsed, " ") {
		collapsed = collapsed[1:]
		if len(at) > 0 {
			at = at[1:]
		}
	}
	if strings.HasSuffix(collapsed, " ") {
		collapsed = collapsed[:len(collapsed)-1]
		if len(at) > 0 {
			at = at[:len(at)-1]
		}
	}
	return plainMap{collapsed: collapsed, htmlAt: at}
}

func findGapHTML(html, left, right string, fromPlain int) (int, int, bool) {
	pm := rebuildPlainMap(html)
	hay := strings.ToLower(pm.collapsed)
	left = strings.ToLower(strings.Join(strings.Fields(plainText(left)), " "))
	right = strings.ToLower(strings.Join(strings.Fields(plainText(right)), " "))
	if fromPlain < 0 {
		fromPlain = 0
	}
	if fromPlain > len(hay) {
		return 0, 0, false
	}
	search := hay[fromPlain:]
	try := func(l, r string) (int, int, bool) {
		if l == "" && r == "" {
			return 0, 0, false
		}
		idx := 0
		if l != "" {
			p := strings.Index(search[idx:], l)
			if p < 0 {
				return 0, 0, false
			}
			idx = p + len(l)
		}
		gapStart := fromPlain + idx
		if r != "" {
			rest := hay[gapStart:]
			trimmed := strings.TrimLeft(rest, " ")
			skip := len(rest) - len(trimmed)
			if !strings.HasPrefix(trimmed, r) {
				// allow a short hole of leftover punctuation or spaces
				p := strings.Index(trimmed, r)
				if p < 0 || p > 12 {
					return 0, 0, false
				}
				hole := strings.TrimSpace(trimmed[:p])
				if hole != "" && !blankOnlyRe.MatchString(hole) && hole != "." && hole != "," {
					return 0, 0, false
				}
				gapStart += skip + p
			} else {
				gapStart += skip
			}
		}
		if gapStart > len(pm.htmlAt) {
			return 0, 0, false
		}
		htmlPos := len(html)
		if gapStart < len(pm.htmlAt) {
			htmlPos = pm.htmlAt[gapStart]
		} else if len(pm.htmlAt) > 0 {
			htmlPos = pm.htmlAt[len(pm.htmlAt)-1] + 1
		}
		return htmlPos, gapStart, true
	}
	if pos, next, ok := try(left, right); ok {
		return pos, next, true
	}
	if left != "" {
		if pos, next, ok := try(lastWords(left, 3), right); ok {
			return pos, next, true
		}
	}
	if right != "" {
		if pos, next, ok := try(left, firstWords(right, 3)); ok {
			return pos, next, true
		}
	}
	if left != "" && right != "" {
		if pos, next, ok := try(lastWords(left, 2), firstWords(right, 2)); ok {
			return pos, next, true
		}
	}
	return 0, 0, false
}

func sourceOccurrences(source string) []fillSlot {
	return fillSlots(source)
}

// recoverDroppedSourceFields puts missing source placeholders back only when
// each hole can be found from the surrounding wording. It does not guess.
func recoverDroppedSourceFields(source, replace string, fields []store.Field, declared []helperNewField) (string, []store.Field, bool) {
	lost := conversionLostSourceFields(source, replace, fields)
	if len(lost) == 0 {
		return replace, fields, true
	}
	if conversionDroppedPictures(source, replace) {
		return replace, fields, false
	}
	src := sourceOccurrences(source)
	dst := fillSlots(replace)
	used := make([]bool, len(dst))
	matched := make([]bool, len(src))
	for i, s := range src {
		for j, d := range dst {
			if !used[j] && d.id == s.id {
				used[j] = true
				matched[i] = true
				break
			}
		}
	}
	for i, s := range src {
		if matched[i] {
			continue
		}
		for j, d := range dst {
			if !used[j] && samePlace(s, d) {
				used[j] = true
				matched[i] = true
				break
			}
		}
	}
	sourceIDs := map[string]bool{}
	for _, s := range src {
		sourceIDs[s.id] = true
	}
	dateOK := sourceHasSignedDateLine(source) && replaceHasDateField(replace, fields)
	choiceOK := choiceMergeKept(source, replace, fields, sourceIDs)
	choice := sourceChoiceIDs(source)

	html := replace
	cursor := 0
	have := append([]store.Field(nil), fields...)
	haveIDs := map[string]bool{}
	for _, f := range have {
		haveIDs[normalizeFillID(f.ID)] = true
	}
	for i, s := range src {
		if matched[i] {
			continue
		}
		if dateOK && isDateComponentSlot(s) {
			continue
		}
		if choiceOK && choice[s.id] {
			continue
		}
		pos, next, ok := findGapHTML(html, s.left, s.right, cursor)
		if !ok {
			return replace, fields, false
		}
		token := "[[" + s.id + "]]"
		if pos > 0 {
			prev := html[pos-1]
			if prev != ' ' && prev != '>' && prev != '\n' {
				token = " " + token
			}
		}
		if pos < len(html) {
			n := html[pos]
			if n != ' ' && n != '<' && n != '.' && n != ',' && n != ';' {
				token = token + " "
			}
		}
		html = html[:pos] + token + html[pos:]
		cursor = next
		if !haveIDs[s.id] {
			def, ok := fieldDefForID(s.id, have, declared)
			if !ok {
				return replace, fields, false
			}
			have = append(have, def)
			haveIDs[s.id] = true
		}
	}
	if still := conversionLostSourceFields(source, html, have); len(still) > 0 {
		return replace, fields, false
	}
	return html, have, true
}

func conversionRetryHint(problem string) string {
	if strings.Contains(problem, "picture") {
		return "Your previous conversion dropped a picture that was in the source document. Keep every picture, using the same picture markers. Propose the full document again."
	}
	if strings.Contains(problem, "dropped fill-in") {
		return "Your previous conversion dropped fill-in blocks that were already in the source document. Keep every existing [[field]] and {{field}} placeholder from the source, in the same places. You may rename a placeholder only when a block still fills that same place. Propose the full document again with every kept or added block listed in newFields."
	}
	return "Your previous answer did not propose the converted template with new blocks. Propose the full document with every blank replaced by a new block listed in newFields."
}
