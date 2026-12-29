package evalrun

import (
	"regexp"
	"slices"
	"strings"
)

// Changing the English rewrite rubric requires a new kind so frozen suites
// retain their original meaning. Human review still determines fidelity.
var rewriteWords = regexp.MustCompile(`[\p{L}\p{N}]+(?:['’][\p{L}]+)?`)
var rewriteAnchors = regexp.MustCompile("(?i)`[^`\n]+`|[+-]?[0-9]+(?:[.,:/-][0-9]+)*%?|\\b(?:no|never|not|without|cannot|must|only|unless|monday|tuesday|wednesday|thursday|friday|saturday|sunday|january|february|march|april|may|june|july|august|september|october|november|december)\\b|n['’]t\\b")

func rewriteGrade(input, output string) (bool, string, error) {
	if matched, _ := slopMatch(output, ""); matched {
		return false, "filler phrase detected", nil
	}
	if !slices.Equal(rewriteAnchors.FindAllString(input, -1), rewriteAnchors.FindAllString(output, -1)) {
		return false, "number, qualification, date or code changed", nil
	}
	before := rewriteWords.FindAllString(strings.ToLower(input), -1)
	after := rewriteWords.FindAllString(strings.ToLower(output), -1)
	if len(before) == 0 || len(after) == 0 {
		return false, "insufficient words to compare", nil
	}
	if slices.Equal(before, after) {
		return false, "unchanged wording", nil
	}
	if !retainsSubject(before, after) {
		return false, "insufficient shared vocabulary for a constrained rewrite", nil
	}
	return true, "reworded with matching anchors and shared vocabulary", nil
}

func retainsSubject(before, after []string) bool {
	counts := map[string]int{}
	for _, word := range before {
		counts[word]++
	}
	overlap := 0
	for _, word := range after {
		if counts[word] > 0 {
			overlap++
			counts[word]--
		}
	}
	// Require at least half of each passage's words in the other. A repeated
	// token cannot cover more occurrences than the original contains.
	return overlap*2 >= max(len(before), len(after))
}
