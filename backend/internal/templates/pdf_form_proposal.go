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
	known := knownFieldIDs(in.Fields)
	var fields []store.Field
	for _, f := range fi.Fields {
		if !f.Placed || !strings.Contains(body, "[["+f.ID+"]]") || known[f.ID] {
			continue
		}
		added++
		fields = append(fields, store.Field{
			ID: f.ID, Type: f.Type, Label: f.Label, Party: f.Party, Options: f.Options,
			AutoFillSigningDate: f.AutoFillSigningDate && f.Type == "date", Required: f.Required, MaxLength: f.MaxLength, SafeForAutoSign: f.Party == "company",
		})
	}
	count := formCountText(found, added)
	if fi.Problem != "" || added != found || len(fi.Fields) != found {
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
	out.Reply = "This PDF is a fillable form. " + count + ". Each form field is now a block at its place in the text. Check the labels and who fills each block, then reply yes to use it."
	out.Proposal = &EditProposal{
		Part: "bodyHtml", Find: find, Replace: replace,
		Summary:   "Add the fillable PDF as a template. " + count + ".",
		NewFields: fields,
	}
	return out, true
}
