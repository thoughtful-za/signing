package packages

import (
	"strings"

	"github.com/thoughtful-za/signing/internal/clients"
	"github.com/thoughtful-za/signing/internal/store"
)

// FormatPhoneForBlock formats a phone value for a phone block according to the
// template's choice. An empty choice leaves the value as entered. Numbers that
// are not South African are shown in international form, never as a guessed
// local number.
func FormatPhoneForBlock(value, format string) string {
	v := strings.TrimSpace(value)
	if v == "" {
		return value
	}
	norm := clients.NormalizePhone(v)
	sa := strings.HasPrefix(norm, "+27") && len(norm) == 12
	switch format {
	case "international":
		if sa {
			return clients.FormatPhoneDisplay(norm)
		}
		if strings.HasPrefix(norm, "+") {
			return norm
		}
		return value
	case "local":
		if sa {
			d := norm[3:]
			return "0" + d[:2] + " " + d[2:5] + " " + d[5:]
		}
		if strings.HasPrefix(norm, "+") {
			return norm
		}
		return value
	}
	return value
}

func applyPhoneFormats(tmpls []store.Template, fields map[string]store.FieldValue) {
	if len(fields) == 0 {
		return
	}
	for _, t := range tmpls {
		for _, f := range t.Fields {
			if f.Type != "phone" || f.PhoneFormat == "" {
				continue
			}
			v, ok := fields[f.ID]
			if !ok || strings.TrimSpace(v.Value) == "" {
				continue
			}
			v.Value = FormatPhoneForBlock(v.Value, f.PhoneFormat)
			fields[f.ID] = v
		}
	}
}

func phoneFormatForField(tmpls []store.Template, fieldID string) (string, bool) {
	for _, t := range tmpls {
		for _, f := range t.Fields {
			if f.ID == fieldID {
				return f.PhoneFormat, f.Type == "phone"
			}
		}
	}
	return "", false
}

