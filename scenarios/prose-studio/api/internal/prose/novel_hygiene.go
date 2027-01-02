package prose

import (
	"strings"
	"unicode"
)

func novelRepeatedBlock(text string) bool {
	seen := map[string]bool{}
	for _, para := range novelParagraphBreak.Split(strings.TrimSpace(text), -1) {
		norm := strings.Join(strings.Fields(strings.ToLower(para)), " ")
		if len(strings.Fields(norm)) < 8 {
			continue
		}
		if seen[norm] {
			return true
		}
		seen[norm] = true
	}
	return false
}

func novelRepeatsSpan(text string) bool {
	tokens := novelPassageTokens(text)
	const width = 24
	seen := make(map[string]bool, len(tokens))
	for i := width; i <= len(tokens); i++ {
		span := strings.Join(tokens[i-width:i], " ")
		if seen[span] {
			return true
		}
		seen[span] = true
	}
	return false
}

func novelPassageTokens(text string) []string {
	return strings.FieldsFunc(strings.ToLower(text), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsNumber(r) })
}

// novelRepeatedSpanAgainst reports whether text repeats any 24-word passage
// from reference using the same lowercase letter/number token normalization as
// the CLI manuscript repeated-passage check.
func novelRepeatedSpanAgainst(text, reference string) bool {
	const width = 24
	ref := novelPassageTokens(reference)
	if len(ref) < width {
		return false
	}
	seen := make(map[string]struct{}, len(ref)-width+1)
	for i := width; i <= len(ref); i++ {
		seen[strings.Join(ref[i-width:i], " ")] = struct{}{}
	}
	body := novelPassageTokens(text)
	for i := width; i <= len(body); i++ {
		if _, ok := seen[strings.Join(body[i-width:i], " ")]; ok {
			return true
		}
	}
	return false
}

func novelTextRepeats(existing, addition string) bool {
	return repeatsExplanation(existing, addition) ||
		novelRepeatedBlock(addition) ||
		novelRepeatsParagraph(existing, addition) ||
		novelRepeatsSpan(addition)
}

func novelRepeatsParagraph(existing, addition string) bool {
	seen := map[string]bool{}
	for _, para := range novelParagraphBreak.Split(strings.TrimSpace(existing), -1) {
		norm := strings.Join(strings.Fields(strings.ToLower(para)), " ")
		if len(strings.Fields(norm)) >= 8 {
			seen[norm] = true
		}
	}
	for _, para := range novelParagraphBreak.Split(strings.TrimSpace(addition), -1) {
		norm := strings.Join(strings.Fields(strings.ToLower(para)), " ")
		if len(strings.Fields(norm)) >= 8 && seen[norm] {
			return true
		}
	}
	return false
}
