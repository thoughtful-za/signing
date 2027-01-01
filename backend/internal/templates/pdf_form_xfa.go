package templates

import (
	"encoding/xml"
	"io"
	"strings"

	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu/model"
	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu/types"
)

// readXFAFields reads field names from an XFA form when the PDF has no
// AcroForm fields. XFA positions are not used; the fields are added in the
// order they appear in the form.
func readXFAFields(x *model.XRefTable) []pdfFormField {
	o, ok := x.Form.Find("XFA")
	if !ok {
		return nil
	}
	var packets [][]byte
	if sd, _, err := x.DereferenceStreamDict(o); err == nil && sd != nil {
		if sd.Decode() == nil {
			packets = append(packets, sd.Content)
		}
	} else if arr, err := x.DereferenceArray(o); err == nil {
		for i := 1; i < len(arr); i += 2 {
			if sd, _, err := x.DereferenceStreamDict(arr[i]); err == nil && sd != nil && sd.Decode() == nil {
				packets = append(packets, sd.Content)
			}
		}
	}
	var out []pdfFormField
	for _, p := range packets {
		out = append(out, parseXFATemplate(p)...)
	}
	_ = types.Dict{}
	return out
}

func parseXFATemplate(p []byte) []pdfFormField {
	dec := xml.NewDecoder(strings.NewReader(string(p)))
	dec.Strict = false
	var out []pdfFormField
	type frame struct {
		name string
	}
	var stack []frame
	for {
		t, err := dec.Token()
		if err == io.EOF || err != nil {
			break
		}
		switch e := t.(type) {
		case xml.StartElement:
			name := ""
			for _, a := range e.Attr {
				if a.Name.Local == "name" {
					name = a.Value
				}
			}
			stack = append(stack, frame{name: name})
			switch e.Name.Local {
			case "field":
				f := pdfFormField{ft: "Tx", name: name}
				for i := len(stack) - 2; i >= 0; i-- {
					if stack[i].name != "" {
						f.name = stack[i].name + "." + name
						break
					}
				}
				// Read children for caption, ui type and required.
				depth := 1
				caption := ""
				for depth > 0 {
					t2, err := dec.Token()
					if err != nil {
						break
					}
					switch e2 := t2.(type) {
					case xml.StartElement:
						depth++
						switch e2.Name.Local {
						case "checkButton":
							f.ft = "Btn"
						case "choiceList":
							f.ft = "Ch"
						case "signature":
							f.ft = "Sig"
						case "dateTimeEdit":
							f.dateFmt = true
						case "textEdit":
							for _, a := range e2.Attr {
								if a.Name.Local == "multiLine" && a.Value == "1" {
									f.ff |= ffMultiline
								}
							}
						case "validate":
							for _, a := range e2.Attr {
								if a.Name.Local == "nullTest" && a.Value == "error" {
									f.ff |= ffRequired
								}
							}
						case "text":
							if caption == "" {
								if cd, err := dec.Token(); err == nil {
									if c, ok := cd.(xml.CharData); ok {
										caption = strings.TrimSpace(string(c))
									}
								}
							}
						case "integer", "text ", "items":
						}
					case xml.EndElement:
						depth--
					}
				}
				f.alt = caption
				if f.name == "" {
					f.name = caption
				}
				out = append(out, f)
				if len(stack) > 0 {
					stack = stack[:len(stack)-1]
				}
			}
		case xml.EndElement:
			if len(stack) > 0 {
				stack = stack[:len(stack)-1]
			}
		}
	}
	return out
}
