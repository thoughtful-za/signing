package templates

import (
	"strings"
	"unicode/utf8"

	"github.com/thoughtful-za/signing/internal/pdf"
	"github.com/thoughtful-za/signing/internal/store"
)

func formCountText(found, added int) string {
	noun := "form fields"
	if found == 1 {
		noun = "form field"
	}
	return formItoa(found) + " " + noun + " found, " + formItoa(added) + " added"
}

// formProposal turns an imported fillable PDF into a Helper proposal without
// calling the AI, so no form field can be dropped. It returns ok=false when
// the source is not a fillable PDF import.
func formProposal(in ChatRequest) (ChatResult, bool) {
	src := in.AttachHTML
	if strings.TrimSpace(src) == "" {
		src = in.SourceHTML
	}
	body, fi := splitFormMarker(src)
	if fi == nil {
		return ChatResult{}, false
	}
	out := ChatResult{Status: "ok", DocStamp: DocStamp(in.HeaderHTML, in.BodyHTML, in.FooterHTML)}
	found := fi.Found
	added := 0
	represented := 0
	total := 0
	mergedParts, mergedDates := 0, 0
	invalid := false
	known := knownFieldIDs(in.Fields)
	var fields []store.Field

	// Every original field must be represented once, either by its own block
	// or as one part of a merged date.
	seenOriginal := map[string]bool{}
	for _, f := range fi.Fields {
		for _, id := range f.MergedDateParts {
			if id != f.ID && strings.Contains(body, "[["+id+"]]") {
				invalid = true
			}
		}
	}
	for _, f := range fi.Fields {
		n, valid := formAccountedFields(f)
		if !valid {
			invalid = true
			continue
		}
		ids := f.MergedDateParts
		if len(ids) == 0 {
			ids = []string{f.ID}
		}
		for _, id := range ids {
			if seenOriginal[id] {
				invalid = true
			}
			seenOriginal[id] = true
		}
		total += n
		if !f.Placed || strings.Count(body, "[["+f.ID+"]]") != 1 || known[f.ID] {
			continue
		}
		added++
		represented += n
		if len(f.MergedDateParts) > 0 {
			mergedParts += n
			mergedDates++
		}
		fields = append(fields, store.Field{
			ID: f.ID, Type: f.Type, Label: f.Label, Party: f.Party, Options: f.Options,
			AutoFillSigningDate: f.AutoFillSigningDate && f.Type == "date", Required: f.Required, MaxLength: f.MaxLength, SafeForAutoSign: f.Party == "company",
		})
	}
	count := formMergedCountText(found, added, mergedParts, mergedDates)
	if fi.Problem != "" || invalid || represented != found || total != found {
		out.ProposalRejected = true
		out.Reply = count + ". I couldn't place every form field from this PDF, so I haven't suggested a template. " + strings.TrimSpace(fi.Problem)
		return out, true
	}
	if found > helperMaxNewFields {
		out.ProposalRejected = true
		out.Reply = count + ". This form has more fields than one template can take from the Helper."
		return out, true
	}
	body = pdf.SanitizeHTML(body)
	current := in.BodyHTML
	find := current
	replace := body
	if !isBlankTemplatePart(current) {
		replace = current + body
	}
	if strings.TrimSpace(find) == "" || countOnce(current, find) != 1 {
		out.ProposalRejected = true
		out.Reply = count + ". I couldn't place the form into this template safely."
		return out, true
	}
	if utf8.RuneCountInString(replace) > aiMaxReplaceChars {
		out.ProposalRejected = true
		out.Reply = count + ". This form is too long to add in one step."
		return out, true
	}
	next := strings.Replace(current, find, replace, 1)
	if err := pdf.ValidateTemplateHTML("template", in.HeaderHTML, next, in.FooterHTML); err != nil {
		out.ProposalRejected = true
		out.Reply = count + ". I couldn't place the form into this template safely."
		return out, true
	}
	description := "Each form field is now a block at its place in the text. Check the labels and who fills each block, then reply yes to use it."
	if mergedDates > 0 {
		description = "Each form field is now a block at its place in the text, and split date fields are combined into single date blocks. Check the labels and who fills each block, then reply yes to use it."
	}
	out.Reply = "This PDF is a fillable form. " + count + ". " + description
	out.Proposal = &EditProposal{
		Part: "bodyHtml", Find: find, Replace: replace,
		Summary:   "Add the fillable PDF as a template. " + count + ".",
		NewFields: fields,
	}
	return out, true
}
