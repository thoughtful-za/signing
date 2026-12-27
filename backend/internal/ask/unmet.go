package ask

import (
	"regexp"
	"strings"
	"unicode"
)

var capabilityAsk = regexp.MustCompile(`(?i)\b(can you|could you|please add|please support|i wish|would be good|feature|export|sms|whatsapp all|bulk|dark mode|mobile app|api for|integrate)\b`)

var offTopic = regexp.MustCompile(`(?i)\b(weather|recipe|football|joke|poem|bitcoin|homework)\b`)

var abusive = regexp.MustCompile(`(?i)\b(kill|bomb|hack into|steal password)\b`)

// LooksLikeCapability is true when the question asks Signing.co.za to do
// something the product may not offer yet. Off-topic, abusive and empty
// questions are left out.
func LooksLikeCapability(q string) bool {
	q = strings.TrimSpace(q)
	if q == "" || offTopic.MatchString(q) || abusive.MatchString(q) {
		return false
	}
	letters := 0
	for _, r := range q {
		if unicode.IsLetter(r) {
			letters++
		}
	}
	if letters < 8 {
		return false
	}
	return capabilityAsk.MatchString(q)
}

func CapabilitySummary(q string) string {
	q = strings.Join(strings.Fields(q), " ")
	if len([]rune(q)) > 80 {
		q = string([]rune(q)[:80])
	}
	return q
}

const UnmetReply = " Signing.co.za is AI driven, so we move quickly and will add this for you."
