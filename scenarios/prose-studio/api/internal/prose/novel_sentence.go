package prose

import (
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"
)

func novelStageBeatProblem(assembled, text string, contract novelContract, final bool, low, high int, required []string) string {
	if reason := novelStageBeatTextProblem(text); reason != "" {
		return reason
	}
	if reason := novelStageBeatRepetitionProblem(assembled, text, contract, final); reason != "" {
		return reason
	}
	body, words := novelStageBeatWords(text, contract, final)
	if reason := novelStageBeatBudgetProblem(words, low, high); reason != "" {
		return reason
	}
	if reason := novelStageBeatAnchorsProblem(text, required); reason != "" {
		return reason
	}
	if final {
		if reason := novelStageBeatFinalProblem(assembled, body, contract); reason != "" {
			return reason
		}
	}
	return ""
}

func novelStageBeatTextProblem(text string) string {
	if strings.TrimSpace(text) == "" {
		return "was empty"
	}
	if len(strings.Fields(text)) < 20 {
		return "was too short to advance the scene"
	}
	if strings.Contains(text, "```") {
		return "contained a code fence"
	}
	return ""
}

func novelStageBeatRepetitionProblem(assembled, text string, contract novelContract, final bool) string {
	if !final && novelBeatContainsClosing(text, contract) {
		return "included the fixed closing line before the final beat"
	}
	if repeatsExplanation(assembled, text) {
		return "repeated existing wording"
	}
	if novelRepeatedBlock(text) {
		return "repeated a paragraph within the beat"
	}
	if novelRepeatsParagraph(assembled, text) {
		return "repeated an existing paragraph"
	}
	if novelRepeatsSpan(text) {
		return "repeated a phrase within the beat"
	}
	if final && novelBeatContainsClosing(text, contract) {
		return "repeated the fixed closing line"
	}
	return ""
}

func novelBeatContainsClosing(text string, contract novelContract) bool {
	return contract.ending != "" && strings.Contains(text, contract.ending)
}

func novelStageBeatWords(text string, contract novelContract, final bool) (string, int) {
	body := text
	if final && contract.delimiter != "" {
		body = strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(body), contract.delimiter))
	}
	words := len(strings.Fields(body))
	if final && contract.ending != "" && strings.HasSuffix(strings.TrimSpace(body), contract.ending) {
		words -= len(strings.Fields(contract.ending))
		if words < 0 {
			words = 0
		}
	}
	return body, words
}

func novelStageBeatBudgetProblem(words, low, high int) string {
	minimum := max(25, low*4/5)
	if words < minimum {
		return fmt.Sprintf("was too short (%d words; this beat needs about %d to %d words)", words, low, high)
	}
	if high > 0 && words > high+150 {
		return fmt.Sprintf("overshot the beat word budget (%d words; this beat needs about %d to %d words)", words, low, high)
	}
	return ""
}

func novelStageBeatAnchorsProblem(text string, required []string) string {
	for _, anchor := range required {
		if !strings.Contains(text, anchor) {
			return "missed required exact term: " + anchor
		}
	}
	return ""
}

func novelStageBeatFinalProblem(assembled, body string, contract novelContract) string {
	trimmed := strings.TrimSpace(body)
	if !novelEndsWithPunctuation(trimmed) || !novelQuotesBalanced(trimmed) {
		return "ended mid-sentence or with an open quotation; the program will not append after open prose"
	}
	completed := novelCompleteFinalBody(trimmed, contract)
	full := spliceNovelAddition(assembled, completed, "")
	if !contract.ok(full) {
		if contract.ending != "" && !strings.HasSuffix(strings.TrimSpace(strings.TrimSuffix(completed, contract.delimiter)), contract.ending) {
			return "did not end with the fixed closing line"
		}
		if contract.delimiter != "" && !strings.HasSuffix(strings.TrimSpace(completed), contract.delimiter) {
			return "did not end with the transport delimiter"
		}
		return "broke the required terms or closing line"
	}
	return ""
}

// novelSentenceBoundaries returns byte offsets ending complete sentences.
func novelSentenceBoundaries(text string) []int {
	var out []int
	for i := 0; i < len(text); i++ {
		if end, ok := novelSentenceBoundaryAt(text, i); ok {
			out = append(out, end)
		}
	}
	return out
}

func novelSentenceBoundaryAt(text string, i int) (int, bool) {
	c := text[i]
	if !novelSentenceTerminator(c) {
		return 0, false
	}
	if c == '.' && novelDecimalPoint(text, i) {
		return 0, false
	}
	j := novelSkipTerminators(text, i+1)
	j = novelSkipClosers(text, j)
	k := novelSkipSpaces(text, j)
	if k == len(text) {
		return len(text), true
	}
	if k == j {
		return 0, false
	}
	r, _ := utf8.DecodeRuneInString(text[k:])
	if novelAbbreviationBreak(text, i, c, r) {
		return 0, false
	}
	if novelSentenceStarter(r) {
		return j, true
	}
	return 0, false
}

func novelSentenceTerminator(c byte) bool {
	return c == '.' || c == '!' || c == '?'
}

func novelDecimalPoint(text string, i int) bool {
	return i > 0 && i+1 < len(text) && text[i-1] >= '0' && text[i-1] <= '9' && text[i+1] >= '0' && text[i+1] <= '9'
}

func novelSkipTerminators(text string, j int) int {
	for j < len(text) && novelSentenceTerminator(text[j]) {
		j++
	}
	return j
}

func novelSkipSpaces(text string, j int) int {
	for j < len(text) && (text[j] == ' ' || text[j] == '\t' || text[j] == '\n' || text[j] == '\r') {
		j++
	}
	return j
}

func novelAbbreviationBreak(text string, i int, c byte, r rune) bool {
	return unicode.IsLower(r) && c == '.' && novelAbbreviationBefore(text, i)
}

func novelSentenceStarter(r rune) bool {
	return unicode.IsLetter(r) || unicode.IsDigit(r) || r == '"' || r == '\'' || r == '“' || r == '‘' || r == '(' || r == '['
}

func novelAbbreviationBefore(text string, period int) bool {
	token, start := novelAbbreviationToken(text, period)
	if novelKnownAbbreviation(token) {
		return true
	}
	if novelDottedInitials(token) {
		return true
	}
	// Single-letter initials in a dotted abbreviation such as a.m. or p.m.
	return len(token) == 1 && start >= 2 && text[start-1] == '.'
}

func novelAbbreviationToken(text string, period int) (string, int) {
	start := period
	for start > 0 {
		b := text[start-1]
		if novelAbbrevLetter(b) || b == '.' {
			start--
			continue
		}
		break
	}
	token := strings.ToLower(strings.Trim(text[start:period], "."))
	return token, start
}

func novelAbbrevLetter(b byte) bool {
	return (b >= 'A' && b <= 'Z') || (b >= 'a' && b <= 'z')
}

func novelKnownAbbreviation(token string) bool {
	switch token {
	case "mr", "mrs", "ms", "dr", "st", "jr", "sr", "vs", "etc", "a", "p", "am", "pm", "a.m", "p.m", "u.s", "e.g", "i.e", "ph.d":
		return true
	}
	return false
}

func novelDottedInitials(token string) bool {
	parts := strings.Split(token, ".")
	if len(parts) <= 1 {
		return false
	}
	for _, part := range parts {
		if len(part) != 1 {
			return false
		}
	}
	return true
}

func novelSkipClosers(text string, j int) int {
	for j < len(text) {
		r, size := utf8.DecodeRuneInString(text[j:])
		if r == '"' || r == '\'' || r == ')' || r == ']' || r == '*' || r == '_' || r == '”' || r == '’' {
			j += size
			continue
		}
		break
	}
	return j
}

func novelSplitSentences(text string) []string {
	trimmed := strings.TrimSpace(text)
	if trimmed == "" {
		return nil
	}
	boundaries := novelSentenceBoundaries(trimmed)
	if len(boundaries) == 0 {
		return []string{trimmed}
	}
	var out []string
	start := 0
	for _, end := range boundaries {
		if end <= start {
			continue
		}
		if piece := strings.TrimSpace(trimmed[start:end]); piece != "" {
			out = append(out, piece)
		}
		start = end
	}
	if start < len(trimmed) {
		if tail := strings.TrimSpace(trimmed[start:]); tail != "" {
			out = append(out, tail)
		}
	}
	return out
}

func novelQuotesBalanced(text string) bool {
	straight := 0
	for i := 0; i < len(text); i++ {
		if text[i] == '\\' {
			i++
			continue
		}
		if text[i] == '"' {
			straight++
		}
	}
	if straight%2 != 0 {
		return false
	}
	return strings.Count(text, "“") == strings.Count(text, "”")
}

func novelEndsWithPunctuation(text string) bool {
	runes := []rune(strings.TrimSpace(text))
	for len(runes) > 0 {
		last := runes[len(runes)-1]
		if novelCloserRune(last) {
			runes = []rune(strings.TrimSpace(string(runes[:len(runes)-1])))
			continue
		}
		return novelFinalPunctuation(last)
	}
	return false
}

func novelCloserRune(r rune) bool {
	switch r {
	case '"', '\'', ')', ']', '*', '_', '”', '’':
		return true
	}
	return false
}

func novelFinalPunctuation(r rune) bool {
	return r == '.' || r == '!' || r == '?' || r == '…'
}

func novelIncompleteTailReason(text string) string {
	trimmed := strings.TrimSpace(text)
	if strings.HasSuffix(trimmed, "\\") {
		return "ended with a stray backslash and an incomplete sentence"
	}
	if !novelQuotesBalanced(trimmed) {
		return "ended with an incomplete quotation"
	}
	if !novelEndsWithPunctuation(trimmed) {
		return "ended mid-sentence"
	}
	return ""
}

// novelTrimToCompleteSentence removes only a trailing incomplete fragment back
// to the last complete sentence with balanced quotation marks.
func novelTrimToCompleteSentence(text string) (string, bool) {
	trimmed := strings.TrimSpace(strings.TrimRight(strings.TrimSpace(text), "\\"))
	if trimmed == "" {
		return "", false
	}
	boundaries := novelSentenceBoundaries(trimmed)
	for i := len(boundaries) - 1; i >= 0; i-- {
		end := boundaries[i]
		if end >= len(trimmed) || end <= 0 {
			continue
		}
		prefix := strings.TrimSpace(trimmed[:end])
		if prefix == "" || !novelQuotesBalanced(prefix) || !novelEndsWithPunctuation(prefix) {
			continue
		}
		return prefix, true
	}
	return "", false
}
