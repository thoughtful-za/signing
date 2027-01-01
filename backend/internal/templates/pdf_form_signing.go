package templates

import (
	"math"
	"sort"
	"strings"
)

func isTextPDFField(f pdfFormField) bool {
	return f.ft != "Btn" && f.ft != "Ch" && f.ft != "Sig"
}

func formSameRow(a, b placedField) bool {
	if !a.has || !b.has || a.page != b.page {
		return false
	}
	ay := (a.rect[1] + a.rect[3]) / 2
	by := (b.rect[1] + b.rect[3]) / 2
	tol := math.Max(8, math.Min(16, math.Max(a.rect[3]-a.rect[1], b.rect[3]-b.rect[1])/2))
	return math.Abs(ay-by) <= tol
}

func formKey(p placedField) string {
	for _, raw := range []string{p.src.alt, lastNamePart(p.src.name)} {
		k := formWords(raw)
		if k != "" && k != "undefined" {
			return k
		}
	}
	return ""
}

func formDatePart(key string) string {
	switch key {
	case "this", "on this", "on this the", "this the", "day", "days", "dd", "day signed":
		return "day"
	case "day of", "days of", "of":
		return "part"
	case "month", "month of", "mm":
		return "month"
	case "year", "yr", "20", "yy", "yyyy":
		return "year"
	case "date", "dated", "on", "date signed", "signing date", "date of signing", "signature date", "date of signature", "signed on", "date of signature signed":
		return "date"
	}
	return ""
}

func formSigningLine(s string) bool {
	low := strings.ToLower(s)
	low = strings.ReplaceAll(low, "anddated", "and dated")
	for _, p := range []string{"signed at", "signed in", "dated at", "executed at", "done at", "signed  at", "place of signing"} {
		if strings.Contains(low, p) {
			return true
		}
	}
	t := strings.TrimSpace(low)
	return strings.HasPrefix(t, "at ") && strings.Contains(t, " on") ||
		strings.Contains(low, "on this") && strings.Contains(low, "day")
}

func refineFormFields(placed []placedField, htmlDoc string) {
	n := len(placed)
	before := make([]string, n)
	whole := make([]string, n)
	lineOf := make([]int, n)
	byID := map[string]int{}
	for i := range lineOf {
		lineOf[i] = -1
		byID[placed[i].spec.ID] = i
	}
	blocks := formRe("(?s)<(?:p|h1|h2|h3)>(.*?)</(?:p|h1|h2|h3)>")
	for li, loc := range blocks.FindAllStringSubmatchIndex(htmlDoc, -1) {
		inner := htmlDoc[loc[2]:loc[3]]
		toks := tokenInHTMLRe.FindAllStringSubmatchIndex(inner, -1)
		start := 0
		for _, tk := range toks {
			if i, ok := byID[inner[tk[2]:tk[3]]]; ok {
				before[i] = formPlainText(inner[start:tk[0]])
				whole[i] = formPlainText(inner)
				lineOf[i] = li
			}
			start = tk[1]
		}
	}

	// Separate code and number fields sharing a line get separate labels.
	for i := range placed {
		a := &placed[i]
		if !isTextPDFField(a.src) || !a.has {
			continue
		}
		rawA := a.src.alt
		if strings.TrimSpace(rawA) == "" {
			rawA = lastNamePart(a.src.name)
		}
		labelA := tidyFormLabel(a.spec.Label)
		_, pairRest, isPair := formPair(rawA)
		if !isPair && !formCodeOnlyRe.MatchString(labelA) && !formCodeOnlyRe.MatchString(tidyFormLabel(before[i])) {
			continue
		}
		// The printed word Code applies only to a field without its own label.
		if !isPair && !formCodeOnlyRe.MatchString(labelA) && !formJunkLabel(a.original) {
			continue
		}
		if a.rect[2]-a.rect[0] > 150 {
			continue
		}
		next := -1
		for j := range placed {
			b := placed[j]
			if i == j || !isTextPDFField(b.src) || !formSameRow(*a, b) || b.fixedLabel {
				continue
			}
			if b.rect[0] < a.rect[2]-4 {
				continue
			}
			if next < 0 || b.rect[0] < placed[next].rect[0] {
				next = j
			}
		}
		if next < 0 {
			continue
		}
		b := &placed[next]
		rawB := b.src.alt
		if formJunkLabel(tidyFormLabel(rawB)) {
			rawB = lastNamePart(b.src.name)
		}
		number := formFieldMetadata(b.src)
		if _, rest, ok := formPair(rawB); ok {
			number = rest
		}
		if number == "" {
			number = stripFormCodePrefix(formContextLabel(before[next]))
		}
		if (number == "" || strings.EqualFold(number, "number")) && isPair {
			number = pairRest
		}
		context := number + " " + whole[i] + " " + rawA
		if !formContactRe.MatchString(context) {
			continue
		}
		if number == "" {
			_, number, _ = formPair(before[i])
		}
		if number == "" {
			number = "Contact number"
		}
		code := "Area code"
		low := strings.ToLower(number)
		if explicit := tidyFormLabel(rawA); formCodeOnlyRe.MatchString(explicit) && !strings.EqualFold(explicit, "code") {
			code = explicit
		} else if strings.Contains(low, "fax") || strings.Contains(low, "facsimile") {
			code = "Fax area code"
		} else if formContactRe.MatchString(low) {
			code = "Contact number area code"
		}
		a.spec.Label = code
		a.fixedLabel = true
		b.spec.Label = shortenFormLabel(number, formLabelMax)
		b.fixedLabel = true
	}

	// A separate code box under an address is its postal code.
	for i := range placed {
		a := &placed[i]
		if a.fixedLabel || !isTextPDFField(a.src) || !a.has {
			continue
		}
		if !formCodeOnlyRe.MatchString(tidyFormLabel(a.spec.Label)) &&
			!(formJunkLabel(a.original) && strings.EqualFold(tidyFormLabel(before[i]), "code")) {
			continue
		}
		best := 1e9
		for j := range placed {
			b := placed[j]
			if i == j || !b.has || a.page != b.page || !strings.Contains(strings.ToLower(b.spec.Label), "address") {
				continue
			}
			dy := b.rect[1] - a.rect[3]
			if dy >= -8 && dy <= 65 && dy < best {
				best = dy
			}
		}
		if best < 1e9 {
			a.spec.Label = "Postal code"
			a.fixedLabel = true
		}
	}

	signing := make([]bool, n)
	for i := range placed {
		p := &placed[i]
		if !isTextPDFField(p.src) || p.spec.Type == "signature" || p.spec.Type == "initials" {
			continue
		}
		left := strings.ToLower(tidyFormLabel(before[i]))
		left = strings.ReplaceAll(left, "anddated", "and dated")
		key := formKey(*p)
		if formDirectPlaceRe.MatchString(left) && formDatePart(key) == "" {
			vague := formJunkLabel(tidyFormLabel(p.original)) || key == "time" || key == "at"
			if p.spec.Type == "location" || vague && (formSigningLine(whole[i]) || left == "at" || strings.HasPrefix(left, "at ")) {
				p.spec.Type = "location"
				p.spec.AutoFillSigningDate = false
			}
		}
		if p.spec.Type == "location" {
			original := strings.ToLower(formWords(p.original))
			signingPlace := strings.Contains(original, "sign") || strings.Contains(original, "execut") ||
				strings.HasPrefix(original, "at") || formDirectPlaceRe.MatchString(left) && formSigningLine(whole[i])
			if signingPlace {
				signing[i] = true
				label := "Place of signing"
				if m := formIndexRe.FindStringSubmatch(p.src.alt); m != nil {
					label += " " + m[1]
				}
				p.spec.Label = label
				p.fixedLabel = true
			}
		}
	}

	done := make([]bool, n)
	for i := range placed {
		if done[i] || !isTextPDFField(placed[i].src) {
			continue
		}
		anchor := signing[i] || placed[i].spec.Type == "location" && formWords(placed[i].original) == "place"
		if !anchor && !formSigningLine(whole[i]) {
			continue
		}
		var group []int
		for j := range placed {
			p := placed[j]
			if done[j] || !isTextPDFField(p.src) || p.spec.Type == "location" || p.spec.Type == "signature" || p.spec.Type == "initials" {
				continue
			}
			same := i == j || lineOf[i] >= 0 && lineOf[i] == lineOf[j] || formSameRow(placed[i], p)
			if !same {
				continue
			}
			key := formKey(p)
			if formOtherDateRe.MatchString(key) {
				continue
			}
			if formDatePart(key) != "" || formJunkLabel(tidyFormLabel(p.original)) && formDateBefore(before[j]) {
				group = append(group, j)
			}
		}
		if len(group) == 0 {
			continue
		}
		sort.SliceStable(group, func(a, b int) bool {
			pa, pb := placed[group[a]], placed[group[b]]
			if pa.has && pb.has && pa.page == pb.page {
				return pa.rect[0] < pb.rect[0]
			}
			return group[a] < group[b]
		})

		// Use the first date field for the complete signing date. Keep every
		// remaining PDF field, with a clear label for the part it represented.
		for k, j := range group {
			p := &placed[j]
			done[j] = true
			part := formDatePart(formKey(*p))
			if k == 0 {
				p.spec.Type = "date"
				p.spec.AutoFillSigningDate = true
				p.spec.Label = "Signing date"
				p.spec.MaxLength = 0
				p.fixedLabel = true
				continue
			}
			label := ""
			switch part {
			case "day":
				label = "Day of signing"
			case "month":
				label = "Month of signing"
			case "year":
				label = "Year of signing"
			case "date":
				label = "Month of signing"
				if k >= 2 {
					label = "Year of signing"
				}
			default:
				label = "Month of signing"
				if k >= 2 {
					label = "Year of signing"
				}
			}
			// Avoid giving two remaining parts the same label.
			duplicates := 0
			for _, prev := range group[1:k] {
				if strings.HasPrefix(placed[prev].spec.Label, label) {
					duplicates++
				}
			}
			if duplicates > 0 {
				label += " " + formItoa(duplicates+1)
			}
			p.spec.Type = "short"
			p.spec.AutoFillSigningDate = false
			p.spec.Label = label
			p.fixedLabel = true
		}
	}

	// A generic date next to a signature is the date of signing.
	for i := range placed {
		p := &placed[i]
		if done[i] || !isTextPDFField(p.src) || p.spec.Type == "signature" || p.spec.Type == "initials" || p.spec.Type == "location" {
			continue
		}
		key := formKey(*p)
		if formOtherDateRe.MatchString(key) {
			continue
		}
		generic := p.spec.Type == "date" && (key == "date" || key == "dated" || formJunkLabel(tidyFormLabel(p.original)))
		if !generic && formJunkLabel(tidyFormLabel(p.original)) && (p.spec.Type == "short" || p.spec.Type == "multiline") && formDateBefore(before[i]) {
			generic = true
		}
		if !generic {
			continue
		}
		near := strings.Contains(strings.ToLower(whole[i]), "signature") && formDateBefore(before[i])
		for j := range placed {
			s := placed[j]
			if i == j || s.spec.Type != "signature" {
				continue
			}
			if lineOf[i] >= 0 && lineOf[i] == lineOf[j] {
				near = true
				break
			}
			if p.has && s.has && p.page == s.page &&
				math.Abs((p.rect[1]+p.rect[3])/2-(s.rect[1]+s.rect[3])/2) <= 65 {
				near = true
				break
			}
		}
		if near {
			p.spec.Type = "date"
			p.spec.AutoFillSigningDate = true
			p.spec.MaxLength = 0
			p.spec.Label = "Signing date"
			p.fixedLabel = true
		}
	}
}

func formDateBefore(s string) bool {
	switch strings.ToLower(tidyFormLabel(s)) {
	case "date", "dated", "on", "on this", "on this the", "this", "date signed", "signing date", "signed on":
		return true
	}
	return false
}
