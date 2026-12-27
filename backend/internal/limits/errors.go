package limits

import "fmt"

// Error is a free-plan cap that was reached. Handlers turn it into a named API error.
type Error struct {
	Code string
	Msg  string
}

func (e *Error) Error() string {
	if e == nil {
		return ""
	}
	return e.Msg
}

func errLimit(code, msg string) *Error {
	return &Error{Code: code, Msg: msg}
}

func ErrActiveTemplates(max int) *Error {
	return errLimit("template_limit", fmt.Sprintf("this business already has %d active templates. Archive a template before adding another.", max))
}

func ErrMembers(max int) *Error {
	return errLimit("member_limit", fmt.Sprintf("this business already has %d members, including pending invitations. Remove a member or wait for an invitation to expire before inviting another person.", max))
}

func ErrBusinesses(max int) *Error {
	return errLimit("business_limit", fmt.Sprintf("you already belong to %d businesses. Leave a business before creating or joining another.", max))
}

func ErrAPIKeys(max int) *Error {
	return errLimit("api_key_limit", fmt.Sprintf("this business already has %d active API keys. Deactivate or delete a key before creating or turning another one on.", max))
}

func ErrPackageTemplates(max int) *Error {
	return errLimit("package_template_limit", fmt.Sprintf("a package can include at most %d agreements.", max))
}

func ErrAIRequests(max int) *Error {
	return errLimit("ai_limit", fmt.Sprintf("this business has used its %d AI requests for today. The Helper and Clients AI share this daily allowance. You can try again tomorrow.", max))
}

func ErrAPIRate(max int) *Error {
	return errLimit("api_rate_limit", fmt.Sprintf("this business has made %d API calls in the last minute. Wait a minute and try again.", max))
}

// KnownFeedbackLimit reports whether a limit-feedback answer may use this name.
func KnownFeedbackLimit(limit string) bool {
	switch limit {
	case "pages", "pictures", "templates", "members", "businesses", "api_keys", "package_templates", "ai":
		return true
	default:
		return false
	}
}
