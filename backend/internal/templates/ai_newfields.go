package templates

import (
	"regexp"
	"strings"

	"github.com/thoughtful-za/signing/internal/store"
)

// helperNewField is one block the Helper wants to add.
type helperNewField struct {
	ID                  string   `json:"id"`
	Type                string   `json:"type"`
	Label               string   `json:"label"`
	Party               string   `json:"party"`
	Options             []string `json:"options"`
	AutoFillSigningDate bool     `json:"autoFillSigningDate"`
	PhoneFormat         string   `json:"phoneFormat"`
}

var helperNewIDRe = regexp.MustCompile(`^[a-z][a-z0-9_]{0,47}$`)

var helperAllowedTypes = map[string]bool{
	"multiline": true, "short": true, "fullname": true, "location": true, "date": true,
	"idpassport": true, "phone": true, "email": true, "number": true, "dropdown": true,
	"radio": true, "checkbox": true, "initials": true, "signature": true,
	"signername": true, "signertitle": true,
}

const helperMaxNewFields = 120

// cleanHelperNewFields validates the blocks the Helper wants to add. It returns
// the cleaned list and false when a declared block is unusable. Only blocks
// that actually appear as new codes in the proposal are kept.
func cleanHelperNewFields(in []helperNewField, known map[string]bool, before, after map[string]int) ([]store.Field, bool) {
	if len(in) == 0 {
		return nil, true
	}
	if len(in) > helperMaxNewFields {
		return nil, false
	}
	seen := map[string]bool{}
	var out []store.Field
	for _, nf := range in {
		id := strings.ToLower(strings.TrimSpace(nf.ID))
		id = strings.Trim(id, "[]{} ")
		if !helperNewIDRe.MatchString(id) {
			return nil, false
		}
		if known[id] || before[id] > 0 {
			// Already exists: the block is not new, so nothing to add.
			continue
		}
		if seen[id] {
			continue
		}
		if after[id] == 0 {
			// Declared but not placed. Skip it rather than create an unused block.
			continue
		}
		typ := strings.ToLower(strings.TrimSpace(nf.Type))
		switch typ {
		case "text", "input":
			typ = "short"
		case "textarea", "long":
			typ = "multiline"
		case "name":
			typ = "fullname"
		case "address", "place":
			typ = "location"
		case "id", "idnumber", "id_number", "passport":
			typ = "idpassport"
		case "amount", "currency":
			typ = "number"
		case "sign":
			typ = "signature"
		case "initial":
			typ = "initials"
		case "check", "tick":
			typ = "checkbox"
		case "select":
			typ = "dropdown"
		}
		if !helperAllowedTypes[typ] {
			return nil, false
		}
		party := strings.ToLower(strings.TrimSpace(nf.Party))
		switch party {
		case "", "client", "client:1", "client1":
			party = "client"
		case "business", "company", "employer":
			party = "company"
		}
		norm, err := store.NormalizeParty(party)
		if err != nil {
			return nil, false
		}
		label := strings.TrimSpace(noEmDash(nf.Label))
		if label == "" {
			label = strings.ReplaceAll(id, "_", " ")
		}
		if len([]rune(label)) > 120 {
			label = string([]rune(label)[:120])
		}
		f := store.Field{ID: id, Type: typ, Label: label, Party: norm, Required: true}
		if typ == "dropdown" || typ == "radio" {
			var opts []string
			for _, o := range nf.Options {
				o = strings.TrimSpace(noEmDash(o))
				if o != "" && len(opts) < 30 {
					opts = append(opts, o)
				}
			}
			if len(opts) < 2 {
				// A choose-one block needs choices. Fall back to a short text block.
				f.Type = "short"
			} else {
				f.Options = opts
			}
		}
		if typ == "date" && nf.AutoFillSigningDate {
			f.AutoFillSigningDate = true
		}
		if typ == "phone" {
			pf := strings.ToLower(strings.TrimSpace(nf.PhoneFormat))
			if pf == "local" || pf == "international" {
				f.PhoneFormat = pf
			}
		}
		if norm == "company" {
			f.SafeForAutoSign = true
		}
		seen[id] = true
		out = append(out, f)
	}
	return out, true
}
