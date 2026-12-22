package notify

import (
	"html"
	"regexp"
	"strings"
)

// Hosted PNG brand assets. Email clients (Gmail in particular) do not render SVG,
// so only PNGs are referenced here.
const (
	emailLogoURL = "https://signing.co.za/toolkit/brand/signing-icon-white-192.png"
	emailDogURL  = "https://signing.co.za/toolkit/brand/dogs/dog-concierge-512.png"

	emailNavy  = "#112034"
	emailGreen = "#017D47"
	emailSlate = "#F8FAFC"
	emailMuted = "#5B6B7F"
	emailLine  = "#E2E8F0"
)

// emailBrandHTML is the display brand "Signing.co.za" with zero-width spaces that
// stop mail clients (Gmail in particular) auto-linking it as a blue hyperlink.
// Only HTML bodies use it; plain-text bodies keep clean "Signing.co.za".
const emailBrandHTML = "Signing<span style=\"color:inherit;text-decoration:none;\">&#8203;.co&#8203;.za</span>"

// brandSafeHTML rewrites visible brand mentions in already-escaped HTML text.
func brandSafeHTML(escaped string) string {
	escaped = strings.ReplaceAll(escaped, "signing.co.za", "Signing.co.za")
	return strings.ReplaceAll(escaped, "Signing.co.za", emailBrandHTML)
}

var emailURLRE = regexp.MustCompile(`https?://[^\s<>"]+`)

type emailContent struct {
	Preheader    string
	Heading      string
	Intro        string   // plain text, escaped
	Code         string   // optional OTP code shown in a large box
	CodeNote     string   // note under the code box
	Paragraphs   []string // extra plain-text paragraphs, escaped
	ButtonURL    string
	ButtonText   string
	LinkFallback bool
}

func renderOTPEmail(code string) string {
	return renderEmailLayout(emailContent{
		Preheader: "Your Signing.co.za verification code is " + code + ". It expires in 5 minutes.",
		Heading:   "Verify your email",
		Intro:     "Enter this code on Signing.co.za to confirm your email address.",
		Code:      code,
		CodeNote:  "This code expires in 5 minutes. If you did not request it, you can ignore this email.",
	})
}

// renderGenericEmail builds a branded HTML version of a plain-text email.
// The first URL in the body becomes a Seal Green button when the subject is an
// action email (sign-in link or invitation).
func renderGenericEmail(subject, body string) string {
	c := emailContent{Preheader: firstLine(body)}
	lower := strings.ToLower(subject)
	switch {
	case strings.Contains(lower, "sign-in link"):
		c.Heading = "Sign in to Signing.co.za"
		c.ButtonText = "Sign in"
		c.LinkFallback = true
	case strings.Contains(lower, "invitation"):
		c.Heading = "You're invited to Signing.co.za"
		c.ButtonText = "Accept invitation"
		c.LinkFallback = true
	default:
		c.Heading = strings.TrimSpace(subject)
		c.Heading = strings.Replace(c.Heading, " on Signing.co.za", "", 1)
	}
	for _, para := range strings.Split(strings.ReplaceAll(body, "\r\n", "\n"), "\n\n") {
		para = strings.TrimSpace(para)
		if para == "" {
			continue
		}
		if c.ButtonText != "" && c.ButtonURL == "" && emailURLRE.MatchString(para) && strings.TrimSpace(emailURLRE.ReplaceAllString(para, "")) == "" {
			c.ButtonURL = emailURLRE.FindString(para)
			continue
		}
		c.Paragraphs = append(c.Paragraphs, para)
	}
	if len(c.Paragraphs) > 0 {
		c.Intro = c.Paragraphs[0]
		c.Paragraphs = c.Paragraphs[1:]
	}
	if c.ButtonText != "" && c.ButtonURL == "" {
		c.ButtonText = ""
	}
	return renderEmailLayout(c)
}

func firstLine(s string) string {
	s = strings.TrimSpace(s)
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		s = s[:i]
	}
	return strings.TrimSpace(s)
}

// linkify escapes text and turns URLs into links, keeping line breaks.
func linkify(s string) string {
	var b strings.Builder
	last := 0
	for _, loc := range emailURLRE.FindAllStringIndex(s, -1) {
		b.WriteString(brandSafeHTML(html.EscapeString(s[last:loc[0]])))
		u := s[loc[0]:loc[1]]
		b.WriteString(`<a href="` + html.EscapeString(u) + `" style="color:` + emailGreen + `;text-decoration:underline;word-break:break-all;">` + html.EscapeString(u) + `</a>`)
		last = loc[1]
	}
	b.WriteString(brandSafeHTML(html.EscapeString(s[last:])))
	return strings.ReplaceAll(b.String(), "\n", "<br>")
}

func renderEmailLayout(c emailContent) string {
	var b strings.Builder
	font := "font-family:-apple-system,BlinkMacSystemFont,'Segoe UI',Roboto,Helvetica,Arial,sans-serif;"
	b.WriteString(`<!DOCTYPE html>
<html lang="en" xmlns="http://www.w3.org/1999/xhtml">
<head>
<meta charset="UTF-8">
<meta name="viewport" content="width=device-width,initial-scale=1">
<meta name="color-scheme" content="light">
<meta name="supported-color-schemes" content="light">
<title>` + brandSafeHTML(html.EscapeString(c.Heading)) + `</title>
</head>
<body style="margin:0;padding:0;background-color:` + emailSlate + `;">
<div style="display:none;max-height:0;overflow:hidden;opacity:0;color:transparent;">` + brandSafeHTML(html.EscapeString(c.Preheader)) + `</div>
<table role="presentation" width="100%" cellpadding="0" cellspacing="0" border="0" bgcolor="` + emailSlate + `" style="background-color:` + emailSlate + `;">
<tr><td align="center" style="padding:32px 12px;">
<table role="presentation" width="100%" cellpadding="0" cellspacing="0" border="0" style="max-width:560px;width:100%;">
<tr><td bgcolor="` + emailNavy + `" style="background-color:` + emailNavy + `;border-radius:12px 12px 0 0;padding:20px 28px;">
<table role="presentation" cellpadding="0" cellspacing="0" border="0"><tr>
<td style="vertical-align:middle;padding-right:12px;"><img src="` + emailLogoURL + `" width="40" height="40" alt="Signing.co.za" style="display:block;border:0;outline:none;width:40px;height:40px;"></td>
<td style="vertical-align:middle;` + font + `font-size:20px;font-weight:700;color:#FFFFFF;letter-spacing:-0.2px;">Signing<span style="color:#34D399;text-decoration:none;">&#8203;.co&#8203;.za</span></td>
</tr></table>
</td></tr>
<tr><td bgcolor="#FFFFFF" style="background-color:#FFFFFF;border-left:1px solid ` + emailLine + `;border-right:1px solid ` + emailLine + `;padding:32px 28px 28px 28px;">
<table role="presentation" width="100%" cellpadding="0" cellspacing="0" border="0">
<tr><td style="` + font + `font-size:22px;line-height:30px;font-weight:700;color:` + emailNavy + `;padding-bottom:12px;">` + brandSafeHTML(html.EscapeString(c.Heading)) + `</td></tr>
`)
	if c.Intro != "" {
		b.WriteString(`<tr><td style="` + font + `font-size:16px;line-height:24px;color:` + emailNavy + `;padding-bottom:20px;">` + linkify(c.Intro) + `</td></tr>
`)
	}
	if c.Code != "" {
		b.WriteString(`<tr><td align="center" style="padding:4px 0 16px 0;">
<table role="presentation" cellpadding="0" cellspacing="0" border="0" width="100%"><tr>
<td align="center" bgcolor="` + emailSlate + `" style="background-color:` + emailSlate + `;border:2px solid ` + emailGreen + `;border-radius:10px;padding:18px 12px;font-family:'SFMono-Regular',Consolas,'Liberation Mono',Menlo,Courier,monospace;font-size:40px;line-height:48px;font-weight:700;letter-spacing:12px;color:` + emailNavy + `;">` + html.EscapeString(c.Code) + `</td>
</tr></table>
</td></tr>
`)
		if c.CodeNote != "" {
			b.WriteString(`<tr><td align="center" style="` + font + `font-size:14px;line-height:20px;color:` + emailMuted + `;padding-bottom:8px;">` + html.EscapeString(c.CodeNote) + `</td></tr>
`)
		}
	}
	for _, p := range c.Paragraphs {
		b.WriteString(`<tr><td style="` + font + `font-size:16px;line-height:24px;color:` + emailNavy + `;padding-bottom:16px;">` + linkify(p) + `</td></tr>
`)
	}
	if c.ButtonURL != "" && c.ButtonText != "" {
		u := html.EscapeString(c.ButtonURL)
		b.WriteString(`<tr><td align="center" style="padding:8px 0 20px 0;">
<table role="presentation" cellpadding="0" cellspacing="0" border="0"><tr>
<td align="center" bgcolor="` + emailGreen + `" style="background-color:` + emailGreen + `;border-radius:8px;">
<a href="` + u + `" target="_blank" style="display:inline-block;padding:14px 32px;` + font + `font-size:16px;font-weight:700;color:#FFFFFF;text-decoration:none;border-radius:8px;">` + html.EscapeString(c.ButtonText) + `</a>
</td></tr></table>
</td></tr>
`)
		if c.LinkFallback {
			b.WriteString(`<tr><td style="` + font + `font-size:13px;line-height:20px;color:` + emailMuted + `;">If the button does not work, copy and paste this link into your browser:<br><a href="` + u + `" style="color:` + emailGreen + `;word-break:break-all;">` + u + `</a></td></tr>
`)
		}
	}
	b.WriteString(`</table>
</td></tr>
<tr><td bgcolor="#FFFFFF" style="background-color:#FFFFFF;border:1px solid ` + emailLine + `;border-top:0;border-radius:0 0 12px 12px;padding:16px 28px 20px 28px;">
<table role="presentation" width="100%" cellpadding="0" cellspacing="0" border="0"><tr>
<td style="vertical-align:middle;` + font + `font-size:13px;line-height:19px;color:` + emailMuted + `;">
<strong style="color:` + emailNavy + `;">Thought (Pty) Ltd</strong> &middot; <a href="https://signing.co.za" style="color:` + emailGreen + `;text-decoration:none;">Signing<span style="color:inherit;text-decoration:none;">&#8203;.co&#8203;.za</span></a><br>
This is an automated message from ` + emailBrandHTML + `.
</td>
<td align="right" width="80" style="vertical-align:middle;padding-left:12px;"><img src="` + emailDogURL + `" width="72" height="72" alt="" style="display:block;border:0;outline:none;width:72px;height:72px;"></td>
</tr></table>
</td></tr>
</table>
</td></tr>
</table>
</body>
</html>`)
	return b.String()
}
