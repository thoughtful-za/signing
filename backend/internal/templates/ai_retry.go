package templates

import (
	"regexp"
	"strings"
)

type helperProposalJSON struct {
	Part      string           `json:"part"`
	Find      string           `json:"find"`
	Replace   string           `json:"replace"`
	Summary   string           `json:"summary"`
	NewFields []helperNewField `json:"newFields"`
}

type helperParsed struct {
	Reply        string              `json:"reply"`
	Focus        *FocusHint          `json:"focus"`
	Proposal     *helperProposalJSON `json:"proposal"`
	Unmet        bool                `json:"unmet"`
	UnmetSummary string              `json:"unmetSummary"`
}

// helperResponseSchema pins the Helper answer shape so the model returns the
// same structure every time.
func helperResponseSchema() map[string]any {
	str := map[string]any{"type": "STRING"}
	nullableStr := map[string]any{"type": "STRING", "nullable": true}
	return map[string]any{
		"type": "OBJECT",
		"properties": map[string]any{
			"reply": str,
			"focus": map[string]any{
				"type":     "OBJECT",
				"nullable": true,
				"properties": map[string]any{
					"part":  map[string]any{"type": "STRING", "enum": []string{"headerHtml", "bodyHtml", "footerHtml"}},
					"quote": str,
				},
				"required": []string{"part", "quote"},
			},
			"proposal": map[string]any{
				"type":     "OBJECT",
				"nullable": true,
				"properties": map[string]any{
					"part":    map[string]any{"type": "STRING", "enum": []string{"headerHtml", "bodyHtml", "footerHtml"}},
					"find":    str,
					"replace": str,
					"summary": str,
					"newFields": map[string]any{
						"type": "ARRAY",
						"items": map[string]any{
							"type": "OBJECT",
							"properties": map[string]any{
								"id":    str,
								"type":  map[string]any{"type": "STRING", "enum": []string{"short", "multiline", "fullname", "location", "date", "idpassport", "phone", "email", "number", "dropdown", "radio", "checkbox", "initials", "signature", "signername", "signertitle"}},
								"label": str,
								"party": str,
								"options": map[string]any{
									"type":  "ARRAY",
									"items": str,
								},
								"autoFillSigningDate": map[string]any{"type": "BOOLEAN"},
								"phoneFormat":         nullableStr,
							},
							"required": []string{"id", "type", "label", "party"},
						},
					},
				},
				"required": []string{"part", "find", "replace", "summary", "newFields"},
			},
			"unmet":        map[string]any{"type": "BOOLEAN"},
			"unmetSummary": str,
		},
		"required":         []string{"reply", "focus", "proposal", "unmet", "unmetSummary"},
		"propertyOrdering": []string{"reply", "focus", "proposal", "unmet", "unmetSummary"},
	}
}

var conversionAskRe = regexp.MustCompile(`(?i)(ready[- ]to[- ]sign|signable|convert|turn (this|it|the)|make (this|it) (a )?template|add (the )?(blocks|fields|signature)|fill[- ]in blocks)`)

// looksLikeConversion reports whether the message asks to turn a document into
// a signable template.
func looksLikeConversion(msg, attach string) bool {
	if conversionAskRe.MatchString(msg) {
		return true
	}
	// A long pasted document with no instruction is treated as a conversion.
	return len(strings.Fields(msg)) > 120
}

func isBlankTemplatePart(s string) bool {
	t := strings.TrimSpace(plainText(s))
	return t == "" && !strings.Contains(s, "[[") && !strings.Contains(s, "{{") && !strings.Contains(s, "<img")
}

// repairFind fixes the common failure where the model copies find from the
// attached file or paraphrases it, when the open part is empty or the find is
// meant to be the whole part.
func repairFind(current, find, replace, attach string) (string, string) {
	if find != "" && countOnce(current, find) == 1 {
		return find, replace
	}
	if isBlankTemplatePart(current) {
		return current, replace
	}
	if strings.TrimSpace(find) == "" {
		return find, replace
	}
	// Whitespace-only differences: find the same text ignoring runs of spaces.
	norm := func(s string) string { return strings.Join(strings.Fields(s), " ") }
	if norm(find) == norm(current) {
		return current, replace
	}
	return find, replace
}

// proposalProblem returns why a proposal cannot be applied, or "" when it can.
func proposalProblem(in ChatRequest, parsed helperParsed) string {
	p := parsed.Proposal
	part := cleanPartName(p.Part)
	current := partHTML(in, part)
	find, replace := repairFind(current, p.Find, p.Replace, in.AttachHTML)
	if strings.TrimSpace(replace) == "" {
		return "replace was empty"
	}
	if find == "" || countOnce(current, find) != 1 {
		return "find did not match the current " + part + " exactly once"
	}
	nextPart := strings.Replace(current, find, replace, 1)
	next := withPart(in, part, nextPart)
	before := blockMultiset(in.HeaderHTML, in.BodyHTML, in.FooterHTML)
	after := blockMultiset(next.HeaderHTML, next.BodyHTML, next.FooterHTML)
	if !preservesBlocks(before, after) {
		return "it removed an existing block"
	}
	known := knownFieldIDs(in.Fields)
	for _, nf := range p.NewFields {
		id := strings.ToLower(strings.Trim(strings.TrimSpace(nf.ID), "[]{} "))
		known[id] = true
	}
	if unknownNewBlocks(before, after, known) {
		return "replace used a block code that is not listed in newFields"
	}
	return ""
}
