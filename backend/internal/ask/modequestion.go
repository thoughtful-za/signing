package ask

import (
	"regexp"
	"strings"
)

// A trailing question mark, possibly followed by closing bold markers or quotes.
var reTrailingQ = regexp.MustCompile(`\?[*_"\x{201d}\x{2019}']*\s*$`)

// A markdown link (optionally bold) at the very end, possibly followed by a full stop.
var reTrailingLink = regexp.MustCompile(`(?:\*\*)?\[[^\]\n]{1,160}\]\([^)\n]{1,300}\)(?:\*\*)?[.!]?(?:\*\*)?\s*$`)

var (
	reChoiceWord = regexp.MustCompile(`(?i)\b(or|of|noma|okanye)\b`)
	reShowSide   = regexp.MustCompile(`(?i)(\bshow|\bwys|khombis|bonis|\bguide you|walk you through)`)
	reDoSide     = regexp.MustCompile(`(?i)(\bdo (it|this|that)|\bdoen\b|kwenzel|\benzel)`)
)

// isModeChoiceQuestion reports whether a sentence is the "show you step by
// step, or do it for you?" choice question, in English, Afrikaans, Zulu or Xhosa.
func isModeChoiceQuestion(s string) bool {
	t := strings.ToLower(strings.TrimSpace(s))
	if !strings.HasSuffix(strings.TrimRight(t, `*_'"”’ `), "?") {
		return false
	}
	if len([]rune(t)) > 200 || strings.Contains(t, "](") {
		return false
	}
	return reChoiceWord.MatchString(t) && reShowSide.MatchString(t) && reDoSide.MatchString(t)
}

// sentenceStart returns the index where the sentence ending at end begins.
// Markdown links are treated as single units so dots inside addresses do not count.
func sentenceStart(s string, end int) int {
	masked := []byte(s[:end])
	for _, loc := range mdLink.FindAllStringIndex(s[:end], -1) {
		for i := loc[0]; i < loc[1]; i++ {
			masked[i] = 'x'
		}
	}
	start := 0
	for i := end - 1; i >= 0; i-- {
		c := masked[i]
		if c == '\n' {
			start = i + 1
			break
		}
		if (c == '.' || c == '!' || c == '?') && (i+1 >= end || masked[i+1] == ' ' || masked[i+1] == '\t' || masked[i+1] == '*') {
			start = i + 1
			break
		}
	}
	for start < end && (s[start] == ' ' || s[start] == '\t' || s[start] == '*' || s[start] == '_') {
		start++
	}
	return start
}

// StripModeChoiceQuestion removes a trailing "Shall I show you step by step,
// or do it for you?" style question from an answer. A help link that comes
// after the question is kept. If nothing would be left, the answer is unchanged.
func StripModeChoiceQuestion(answer string) string {
	s := strings.TrimRight(answer, " \t\n")
	tail := ""
	if loc := reTrailingLink.FindStringIndex(s); loc != nil && loc[0] > 0 {
		tail = s[loc[0]:]
		s = strings.TrimRight(s[:loc[0]], " \t\n")
	}
	q := reTrailingQ.FindStringIndex(s)
	if q == nil {
		return answer
	}
	start := sentenceStart(s, q[0])
	if !isModeChoiceQuestion(s[start:q[1]]) {
		return answer
	}
	head := strings.TrimRight(s[:start], " \t\n*_")
	if strings.TrimSpace(head) == "" {
		return answer
	}
	if tail != "" {
		return head + "\n\n" + strings.TrimSpace(tail)
	}
	return head
}
