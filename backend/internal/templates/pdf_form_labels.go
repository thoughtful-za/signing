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

type formCandidate struct {
	text     string
	fromLeft bool
}

// fitFormContext keeps the part of nearby text closest to the field.
func fitFormContext(s string, fromLeft bool) string {
	return shortenFormLabel(s, 80)
}

// relabelFromContext gives fields with poor names (undefined, Text1, checkbox
// groups) a label from the text next to them, and guesses the party from the
// nearest section heading.
func relabelFromContext(htmlDoc string, fi *formImport, sources ...[]placedField) string {
	blocks := regexp.MustCompile(`(?s)<(p|h1|h2|h3)>(.*?)<\/(?:p|h1|h2|h3)>`)
	locs := blocks.FindAllStringSubmatchIndex(htmlDoc, -1)
	byID := map[string]int{}
	for i, f := range fi.Fields {
		byID[f.ID] = i
	}
	section := ""
	prevText := ""
	for bi, loc := range locs {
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
			leftStart := 0
			if ti > 0 {
				leftStart = toks[ti-1][1]
			}
			left := formPlainText(inner[leftStart:tk[0]])
			rightEnd := len(inner)
			if ti+1 < len(toks) {
				rightEnd = toks[ti+1][0]
			}
			right := formPlainText(inner[tk[1]:rightEnd])
			var src *placedField
			if len(sources) > 0 && idx < len(sources[0]) {
				src = &sources[0][idx]
			}
			nextText := ""
			if bi+1 < len(locs) {
				nl := locs[bi+1]
				nextText = formPlainText(htmlDoc[nl[4]:nl[5]])
			}
			original := f.Label
			if src != nil {
				original = src.original
			}
			needs := poorLabel(original) || formJunkLabel(tidyFormLabel(original))
			if src != nil {
				if src.fixedLabel || formFieldMetadata(src.src) != "" {
					needs = false
				}
				if strings.EqualFold(strings.TrimSpace(original), "signature") && f.Type == "signature" {
					needs = false
				}
			}
			if needs {
				var candidates []formCandidate
				leftC := formCandidate{left, true}
				rightC := formCandidate{right, false}
				prevC := formCandidate{prevText, false}
				if f.Type == "checkbox" || f.Type == "radio" {
					candidates = []formCandidate{leftC, rightC, prevC}
				} else {
					candidates = []formCandidate{leftC, prevC, rightC}
				}
				// An unlabelled field on its own line may have a caption directly
				// below it, as with a signature line.
				if src != nil && isTextPDFField(src.src) && formContextLabel(left) == "" && formContextLabel(right) == "" && nextText != "" {
					next := formContextLabel(nextText)
					if formIsSignature(next) || strings.EqualFold(next, "signature") || formIsPlace(next) {
						candidates = append([]formCandidate{{nextText, false}}, candidates...)
					}
				}
				if formSigningLine(prevText) && formDatePart(formWords(prevText)) == "" {
					// The previous signing sentence is not a label for a field on
					// another line.
					var filtered []formCandidate
					for _, c := range candidates {
						if c.text == prevText && prevText != left && prevText != right {
							continue
						}
						filtered = append(filtered, c)
					}
					candidates = filtered
				}
				chosen := ""
				for _, c := range candidates {
					if text := formContextLabel(c.text); text != "" {
						chosen = fitFormContext(text, c.fromLeft)
						break
					}
				}
				if chosen == "" && src != nil {
					// Prefer meaningful metadata over junk printed near the field.
					for _, raw := range []string{src.src.alt, lastNamePart(src.src.name)} {
						t := tidyFormLabel(raw)
						if t != "" && formHasLetters(t) && !genericFieldName(t) && !poorLabelRe.MatchString(t) {
							chosen = shortenFormLabel(stripFormCodePrefix(t), formLabelMax)
							break
						}
					}
				}
				if chosen != "" {
					f.Label = chosen
					if src != nil && isTextPDFField(src.src) && (f.Type == "short" || f.Type == "multiline") {
						switch {
						case formIsPlace(chosen):
							f.Type = "location"
							if strings.Contains(strings.ToLower(chosen), "sign") || strings.HasPrefix(strings.ToLower(chosen), "at ") {
								f.Label = "Place of signing"
							}
						case formSigningDateRe.MatchString(formWords(chosen)) && !formOtherDateRe.MatchString(formWords(chosen)):
							f.Type = "date"
							f.AutoFillSigningDate = true
						case formIsSignature(chosen):
							f.Type = "signature"
						case strings.EqualFold(chosen, "signature"):
							f.Type = "signature"
						}
					}
				} else if f.Type == "checkbox" {
					f.Label = "Tick box"
				} else if f.Type == "signature" {
					f.Label = "Signature"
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
