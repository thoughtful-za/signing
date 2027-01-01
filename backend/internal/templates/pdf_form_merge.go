package templates

import (
	"html"
	"strings"
)

type mergeDatePart struct {
	kind      string // day, month, century, year, either
	qualifier string
	fullDate  bool
}

var (
	formMergeBlocksRe = formRe("(?s)<(?:p|h1|h2|h3)>(.*?)</(?:p|h1|h2|h3)>")
	formMergeWordRe   = formRe("[~p{L}0-9]+")
	formMergeIntroRe  = formRe("(?i)(?:on[ _.]*)?this(?:[ _]+the)?")
)

func parseMergeDateText(raw string) (mergeDatePart, bool) {
	w := formWords(raw)
	if w == "" {
		return mergeDatePart{}, false
	}
	switch w {
	case "day", "dd", "d d", "day signed", "signing day", "date day", "date dd":
		return mergeDatePart{kind: "day"}, true
	case "this", "on this", "on this the", "this the":
		return mergeDatePart{kind: "day"}, true
	case "month", "mm", "m m", "month of", "signing month", "date month", "date mm":
		return mergeDatePart{kind: "month"}, true
	case "year", "yr", "yy", "yyyy", "y y", "y y y y", "signing year", "date year", "date yyyy", "date yy":
		return mergeDatePart{kind: "year"}, true
	case "20", "19", "202", "century", "year century", "century year":
		return mergeDatePart{kind: "century"}, true
	case "day of", "days of":
		return mergeDatePart{kind: "either"}, true
	}
	words := strings.Fields(w)
	if len(words) < 2 {
		return mergeDatePart{}, false
	}
	kindOf := func(s string) string {
		switch s {
		case "day", "dd":
			return "day"
		case "month", "mm":
			return "month"
		case "year", "yy", "yyyy":
			return "year"
		case "century":
			return "century"
		}
		return ""
	}
	if k := kindOf(words[0]); k != "" {
		rest := words[1:]
		if len(rest) > 1 && (rest[0] == "of" || rest[0] == "for") {
			rest = rest[1:]
		}
		q := normalizeMergeQualifier(strings.Join(rest, " "))
		return mergeDatePart{kind: k, qualifier: q}, true
	}
	if k := kindOf(words[len(words)-1]); k != "" {
		q := normalizeMergeQualifier(strings.Join(words[:len(words)-1], " "))
		return mergeDatePart{kind: k, qualifier: q}, true
	}
	return mergeDatePart{}, false
}

func normalizeMergeQualifier(q string) string {
	q = strings.TrimSpace(q)
	switch q {
	case "date of birth", "birth date", "dob", "birthdate", "born", "birth":
		return "birth"
	case "date of signing", "date signed", "signed", "signing", "signature", "signature date", "signing date":
		return "signing"
	case "date":
		return ""
	}
	return q
}

func mergePartForField(p placedField, f FormFieldSpec, signingLine bool) (mergeDatePart, bool) {
	if !isTextPDFField(p.src) && p.src.ft != "Ch" {
		return mergeDatePart{}, false
	}
	switch f.Type {
	case "short", "multiline", "date", "dropdown":
	default:
		return mergeDatePart{}, false
	}
	key := formKey(p)

	// The previous signing-line pass labels ambiguous parts such as "date"
	// by their position in the written signing sentence.
	if signingLine && p.fixedLabel && !formOtherDateRe.MatchString(key) {
		switch {
		case f.Label == "Signing date":
			if part, ok := parseMergeDateText(key); ok {
				return part, true
			}
			if key == "date" || key == "dated" || key == "on" || formJunkLabel(tidyFormLabel(p.original)) {
				return mergeDatePart{kind: "either", fullDate: key == "date" || key == "dated"}, true
			}
		case strings.HasPrefix(f.Label, "Day of signing"):
			return mergeDatePart{kind: "day"}, true
		case strings.HasPrefix(f.Label, "Month of signing"):
			if key == "day of" || key == "days of" || key == "of" {
				return mergeDatePart{kind: "either"}, true
			}
			return mergeDatePart{kind: "month"}, true
		case strings.HasPrefix(f.Label, "Year of signing"):
			if part, ok := parseMergeDateText(key); ok && part.kind == "century" {
				return part, true
			}
			return mergeDatePart{kind: "year"}, true
		}
	}

	for k, raw := range []string{p.src.alt, lastNamePart(p.src.name)} {
		raw = strings.TrimSpace(raw)
		if raw == "" || strings.EqualFold(raw, "undefined") {
			continue
		}
		if k == 1 {
			if t := formNumSuffixRe.ReplaceAllString(raw, ""); t != raw && formHasLetters(t) {
				raw = t
			}
		}
		if part, ok := parseMergeDateText(raw); ok {
			// Ambiguous prose labels only count as date parts on signing lines.
			w := formWords(raw)
			if !signingLine && (w == "this" || w == "on this" || w == "on this the" || w == "this the" || w == "day of" || w == "days of" || w == "20" || w == "19" || w == "202") {
				// A plain "20" may still be the century of another date; allow it
				// only as a candidate that must follow a day or month.
				if w == "20" || w == "19" || w == "202" {
					return part, true
				}
				continue
			}
			return part, true
		}
		if k == 0 && !formJunkLabel(tidyFormLabel(raw)) {
			// A meaningful tooltip that is not a date part wins over the name.
			return mergeDatePart{}, false
		}
	}
	return mergeDatePart{}, false
}

func mergeSeparatorOK(segment string) bool {
	text := strings.ToLower(formPlainText(segment))
	for _, w := range formMergeWordRe.FindAllString(text, -1) {
		switch w {
		case "day", "days", "of", "the", "month", "year", "in", "dd", "mm", "yy", "yyyy", "19", "20", "202", "century":
		default:
			return false
		}
	}
	return true
}

type mergeGroup struct {
	tokens []int
	parts  []mergeDatePart
}

func mergeCompatible(g mergeGroup, next mergeDatePart) bool {
	for _, p := range g.parts {
		if p.qualifier != "" && next.qualifier != "" && p.qualifier != next.qualifier {
			return false
		}
	}
	if len(g.parts) == 0 {
		return true
	}
	last := g.parts[len(g.parts)-1]
	if next.kind == "either" {
		return last.kind != "year"
	}

	has := func(k string) bool {
		for _, p := range g.parts {
			if p.kind == k {
				return true
			}
		}
		return false
	}
	if has(next.kind) {
		return false
	}
	// A completed year ends the date.
	if has("year") {
		// Allow year-month-day only when the group started with the year.
		first := g.parts[0].kind
		if first != "year" {
			return false
		}
		switch next.kind {
		case "month":
			return last.kind == "year"
		case "day":
			return last.kind == "month"
		}
		return false
	}
	switch next.kind {
	case "day":
		// Month-day-year is allowed when the date starts with the month.
		if has("month") {
			return g.parts[0].kind == "month" && !has("century")
		}
		return !has("century")
	case "month":
		return !has("century")
	case "century", "year":
		return true
	}
	return false
}

func mergeGroupValid(g mergeGroup) bool {
	if len(g.tokens) < 2 {
		return false
	}
	kinds := map[string]bool{}
	component := false
	for _, p := range g.parts {
		kinds[p.kind] = true
		if p.kind == "day" || p.kind == "month" || p.kind == "year" || p.kind == "century" {
			component = true
		}
	}
	if !component {
		return false
	}
	return g.parts[0].kind != "century"
}

func mergeSigningLineForGroup(line string, g mergeGroup, indices []int, fi *formImport) bool {
	for _, p := range g.parts {
		if p.qualifier != "" && p.qualifier != "signing" {
			return false
		}
	}
	for _, ti := range g.tokens {
		if fi.Fields[indices[ti]].AutoFillSigningDate {
			return true
		}
	}
	low := strings.ReplaceAll(strings.ToLower(line), "anddated", "and dated")
	for _, s := range []string{"signed at", "signed in", "dated at", "executed at", "place of signing", "signature"} {
		if strings.Contains(low, s) {
			return true
		}
	}
	return false
}

func mergeFormDateParts(doc string, fi *formImport, placed []placedField) string {
	byID := map[string]int{}
	for i, f := range fi.Fields {
		byID[f.ID] = i
	}
	removed := map[int]bool{}
	type replacement struct {
		start, end int
		text       string
	}
	var repls []replacement

	for _, loc := range formMergeBlocksRe.FindAllStringSubmatchIndex(doc, -1) {
		base := loc[2]
		inner := doc[loc[2]:loc[3]]
		tokens := tokenInHTMLRe.FindAllStringIndex(inner, -1)
		if len(tokens) < 2 {
			continue
		}
		indices := make([]int, len(tokens))
		parts := make([]mergeDatePart, len(tokens))
		okPart := make([]bool, len(tokens))
		line := formPlainText(inner)
		signingLine := formSigningLine(line)
		for ti, t := range tokens {
			id := inner[t[0]+2 : t[1]-2]
			i, ok := byID[id]
			if !ok || i >= len(placed) {
				indices[ti] = -1
				continue
			}
			indices[ti] = i
			if strings.Count(doc, "[["+id+"]]") != 1 {
				continue
			}
		}
		if !signingLine {
			for _, i := range indices {
				if i >= 0 && (fi.Fields[i].AutoFillSigningDate || fi.Fields[i].Type == "signature" || fi.Fields[i].Label == "Place of signing") {
					signingLine = true
				}
			}
		}
		for ti, i := range indices {
			if i < 0 {
				continue
			}
			if strings.Count(doc, "[["+fi.Fields[i].ID+"]]") != 1 {
				continue
			}
			parts[ti], okPart[ti] = mergePartForField(placed[i], fi.Fields[i], signingLine)
		}

		for ti := 0; ti < len(tokens); {
			if !okPart[ti] {
				ti++
				continue
			}
			g := mergeGroup{tokens: []int{ti}, parts: []mergeDatePart{parts[ti]}}
			tj := ti + 1
			for tj < len(tokens) && okPart[tj] {
				a, b := placed[indices[tj-1]], placed[indices[tj]]
				if a.page != b.page {
					break
				}
				if a.has && b.has && !formSameRow(a, b) {
					break
				}
				if fi.Fields[indices[tj-1]].Party != fi.Fields[indices[tj]].Party {
					break
				}
				between := inner[tokens[tj-1][1]:tokens[tj][0]]
				if !mergeSeparatorOK(between) || !mergeCompatible(g, parts[tj]) {
					break
				}
				g.tokens = append(g.tokens, tj)
				g.parts = append(g.parts, parts[tj])
				tj++
			}
			if !mergeGroupValid(g) {
				ti++
				continue
			}

			firstTok, lastTok := g.tokens[0], g.tokens[len(g.tokens)-1]
			main := indices[firstTok]
			merged := fi.Fields[main]
			merged.Type = "date"
			merged.MaxLength = 0
			merged.Options = nil
			merged.Required = false
			merged.AutoFillSigningDate = false
			qualifier := ""
			for k, t := range g.tokens {
				i := indices[t]
				f := fi.Fields[i]
				if f.Required || placed[i].src.ff&ffRequired != 0 {
					merged.Required = true
				}
				// Record a unique identifier for every original field.
				merged.MergedDateParts = append(merged.MergedDateParts, f.ID)
				if g.parts[k].qualifier != "" && qualifier == "" {
					qualifier = g.parts[k].qualifier
				}
				if i != main {
					removed[i] = true
				}
			}
			signing := mergeSigningLineForGroup(line, g, indices, fi)
			merged.AutoFillSigningDate = signing

			start := tokens[firstTok][0]
			end := tokens[lastTok][1]
			leftStart := 0
			if firstTok > 0 {
				leftStart = tokens[firstTok-1][1]
			}
			rightEnd := len(inner)
			if lastTok+1 < len(tokens) {
				rightEnd = tokens[lastTok+1][0]
			}
			prefix := inner[leftStart:start]
			suffix := inner[end:rightEnd]
			token := "[[" + merged.ID + "]]"
			insert := token

			if signing {
				merged.Label = "Signing date"
				if intro := signingDateIntro(prefix); intro >= 0 {
					keep := strings.TrimRight(prefix[:intro], " ")
					// Blank lines after a preceding place block can go too.
					if strings.TrimSpace(keep) != "" || firstTok > 0 {
						trimmed := strings.TrimRight(keep, " ._…–-")
						if strings.TrimSpace(trimmed) == "" && firstTok > 0 {
							keep = ""
						} else if strings.HasSuffix(trimmed, " at") || strings.EqualFold(strings.TrimSpace(trimmed), "at") || strings.HasSuffix(strings.ToLower(trimmed), "dated at") || strings.HasSuffix(strings.ToLower(strings.ReplaceAll(trimmed, "_", "")), " at") {
							// Keep a visible blank for a place that is not itself a field.
							if trimmed != keep {
								keep = trimmed + " ________________"
							}
						} else {
							keep = trimmed
						}
					}
					keep = strings.ReplaceAll(keep, "andDATED", "and DATED")
					start = leftStart
					if keep != "" {
						insert = keep + " on " + token
					} else if firstTok > 0 || leftStart > 0 {
						insert = " on " + token
					} else {
						insert = "On " + token
					}
				} else if firstTok > 0 && mergeOnlyBlanks(prefix) {
					// Some PDFs print the whole signing sentence before all of the
					// fields. Rebuild that sentence around the place and date.
					prev := firstTok - 1
					prevLeft := 0
					if prev > 0 {
						prevLeft = tokens[prev-1][1]
					}
					prevIdx := indices[prev]
					beforePlace := inner[prevLeft:tokens[prev][0]]
					if prevIdx >= 0 && fi.Fields[prevIdx].Type == "location" {
						if intro := signingDateIntro(beforePlace); intro >= 0 {
							keep := strings.TrimRight(beforePlace[:intro], " ._…–-")
							start = prevLeft + len(keep)
							insert = " [[" + fi.Fields[prevIdx].ID + "]] on " + token
						}
					}
				}
			} else {
				merged.Label = mergedDateLabel(qualifier, prefix)
				// Remove a printed component label directly before the first part.
				cut := strings.TrimRight(prefix, " :")
				low := strings.ToLower(cut)
				for _, word := range []string{"day", "dd", "month", "mm"} {
					if strings.HasSuffix(low, word) {
						at := len(cut) - len(word)
						if at == 0 || !isMergeLetter(cut[at-1]) {
							start = leftStart + len(strings.TrimRight(cut[:at], " "))
							if start > leftStart {
								insert = " " + token
							}
							break
						}
					}
				}
			}

			// Remove trailing blank lines that belonged to the last date part.
			if strings.TrimSpace(suffix) != "" && mergeOnlyBlanks(suffix) {
				end = rightEnd
				if rightEnd < len(inner) {
					insert += " "
				}
			} else if end < len(inner) {
				c := inner[end]
				if c != ' ' && c != '.' && c != ',' && c != ';' && c != ')' && c != '<' {
					insert += " "
				}
			}
			if start > 0 && !strings.HasPrefix(insert, " ") {
				c := inner[start-1]
				if c != ' ' {
					insert = " " + insert
				}
			}

			fi.Fields[main] = merged
			repls = append(repls, replacement{base + start, base + end, insert})
			ti = lastTok + 1
		}
	}

	for i := len(repls) - 1; i >= 0; i-- {
		r := repls[i]
		doc = doc[:r.start] + r.text + doc[r.end:]
	}
	if len(removed) > 0 {
		var kept []FormFieldSpec
		for i, f := range fi.Fields {
			if !removed[i] {
				kept = append(kept, f)
			}
		}
		fi.Fields = kept
	}
	return doc
}

func isMergeLetter(c byte) bool {
	return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c >= 128
}

func mergeOnlyBlanks(s string) bool {
	s = html.UnescapeString(s)
	return strings.TrimSpace(strings.Trim(s, " ._…–-/")) == ""
}

// signingDateIntro finds the "this" or "on this the" that begins a written
// signing date, when everything after it is part of the same date phrase.
func signingDateIntro(prefix string) int {
	locs := formMergeIntroRe.FindAllStringIndex(prefix, -1)
	for n := len(locs) - 1; n >= 0; n-- {
		l := locs[n]
		if l[0] > 0 && isMergeLetter(prefix[l[0]-1]) {
			continue
		}
		if l[1] < len(prefix) && isMergeLetter(prefix[l[1]]) {
			continue
		}
		rest := prefix[l[1]:]
		if mergeSeparatorOK(rest) {
			return l[0]
		}
	}
	return -1
}

func mergedDateLabel(qualifier, prefix string) string {
	switch qualifier {
	case "":
	case "birth":
		return "Date of birth"
	case "signing":
		return "Date of signing"
	case "start":
		return "Start date"
	case "end":
		return "End date"
	default:
		r := []rune(qualifier)
		return shortenFormLabel(strings.ToUpper(string(r[:1]))+string(r[1:])+" date", formLabelMax)
	}
	p := formContextLabel(prefix)
	// Drop a trailing printed component label.
	words := strings.Fields(p)
	for len(words) > 0 {
		switch strings.ToLower(strings.Trim(words[len(words)-1], ":()")) {
		case "day", "dd", "month", "mm":
			words = words[:len(words)-1]
			continue
		}
		break
	}
	p = formTrimEdges(strings.Join(words, " "))
	if p != "" && !formJunkLabel(p) {
		return shortenFormLabel(p, formLabelMax)
	}
	return "Date"
}

// formAccountedFields returns the number of original PDF fields represented
// by a block. Invalid merge metadata is rejected by the proposal.
func formAccountedFields(f FormFieldSpec) (int, bool) {
	if len(f.MergedDateParts) == 0 {
		return 1, true
	}
	if f.Type != "date" || len(f.MergedDateParts) < 2 {
		return 0, false
	}
	seen := map[string]bool{}
	self := false
	for _, id := range f.MergedDateParts {
		if id == "" || seen[id] {
			return 0, false
		}
		seen[id] = true
		if id == f.ID {
			self = true
		}
	}
	if !self {
		return 0, false
	}
	return len(f.MergedDateParts), true
}

func formMergedCountText(found, added, mergedParts, mergedDates int) string {
	s := formCountText(found, added)
	if mergedParts == 0 {
		return s
	}
	noun := "dates"
	if mergedDates == 1 {
		noun = "date"
	}
	return s + " (" + formItoa(mergedParts) + " date parts merged into " + formItoa(mergedDates) + " " + noun + ")"
}
