package templates

import (
	"html"
	"regexp"
	"strings"
)

var tokenInHTMLRe = regexp.MustCompile(`\[\[([a-z][a-z0-9_]*)\]\]`)
var formTagRe = regexp.MustCompile(`<[^>]+>`)
var poorLabelRe = regexp.MustCompile(`(?i)^(undefined|text ?\d*|check ?box.*|[a-z]\d+|\d+|of|field)$`)

func formPlainText(s string) string {
	s = formTagRe.ReplaceAllString(s, " ")
	s = html.UnescapeString(s)
	s = tokenInHTMLRe.ReplaceAllString(s, " ")
	return strings.Join(strings.Fields(s), " ")
}

func poorLabel(s string) bool {
	s = strings.TrimSpace(s)
	return s == "" || poorLabelRe.MatchString(s) || len([]rune(s)) <= 2
}

func trimLabel(s string) string {
	s = strings.TrimSpace(s)
	s = strings.Trim(s, " :.-_")
	s = strings.Join(strings.Fields(s), " ")
	if len([]rune(s)) > 80 {
		r := []rune(s)
		s = string(r[len(r)-80:])
		if i := strings.Index(s, " "); i > 0 {
			s = s[i+1:]
		}
	}
	return strings.TrimSpace(s)
}

// relabelFromContext gives fields with poor names (undefined, Text1, checkbox
// groups) a label from the text next to them, and guesses the party from the
// nearest section heading.
func relabelFromContext(htmlDoc string, fi *formImport) string {
	blocks := regexp.MustCompile(`(?s)<(p|h1|h2|h3)>(.*?)<\/(?:p|h1|h2|h3)>`)
	locs := blocks.FindAllStringSubmatchIndex(htmlDoc, -1)
	byID := map[string]int{}
	for i, f := range fi.Fields {
		byID[f.ID] = i
	}
	section := ""
	prevText := ""
	for _, loc := range locs {
		tag := htmlDoc[loc[2]:loc[3]]
		inner := htmlDoc[loc[4]:loc[5]]
		if strings.HasPrefix(tag, "h") {
			section = formPlainText(inner)
		}
		toks := tokenInHTMLRe.FindAllStringSubmatchIndex(inner, -1)
		for ti, tk := range toks {
			id := inner[tk[2]:tk[3]]
			idx, ok := byID[id]
			if !ok {
				continue
			}
			f := &fi.Fields[idx]
			left := formPlainText(inner[:tk[0]])
			rightEnd := len(inner)
			if ti+1 < len(toks) {
				rightEnd = toks[ti+1][0]
			}
			right := formPlainText(inner[tk[1]:rightEnd])
			if poorLabel(f.Label) {
				cand := ""
				if f.Type == "checkbox" || f.Type == "radio" {
					// Tick boxes usually have their text on the left, or on the right.
					if left != "" {
						cand = left
					} else if right != "" {
						cand = right
					} else {
						cand = prevText
					}
				} else {
					if left != "" {
						cand = left
					} else if prevText != "" {
						cand = prevText
					} else {
						cand = right
					}
				}
				if c := trimLabel(cand); c != "" && !poorLabel(c) {
					f.Label = c
				} else if f.Type == "checkbox" {
					f.Label = "Tick box"
				} else {
					f.Label = "Field"
				}
			}
			if f.Party == "client" {
				if p := guessParty(f.Label + " " + section); p == "company" {
					f.Party = "company"
				}
			}
		}
		if t := formPlainText(inner); t != "" {
			prevText = t
		}
	}
	// Make ids readable when they came from poor names.
	used := map[string]bool{}
	rename := map[string]string{}
	for i := range fi.Fields {
		f := &fi.Fields[i]
		old := f.ID
		if poorID(old) {
			f.ID = slugID(f.Label, used)
		} else {
			used[old] = true
		}
		rename[old] = f.ID
	}
	htmlDoc = tokenInHTMLRe.ReplaceAllStringFunc(htmlDoc, func(t string) string {
		id := t[2 : len(t)-2]
		if n, ok := rename[id]; ok {
			return "[[" + n + "]]"
		}
		return t
	})
	return htmlDoc
}

func poorID(id string) bool {
	return regexp.MustCompile(`^(undefined|text\d*|check_?box.*|field(_\d+)?|[a-d]\d+(_\d+)?|of)(_\d+)?$`).MatchString(id)
}
