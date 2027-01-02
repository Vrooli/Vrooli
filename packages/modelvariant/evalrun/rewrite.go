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

// A new grader kind keeps the decision for an already pinned suite replayable.
// Deliberately conservative for instructional text. These high-impact clauses
// are copied as written, even when a paraphrase might have been harmless.
var instructionLabels = regexp.MustCompile(`\[[^\]\n]+\]\([^)\n]+\)|https?://[^\s<>]+|\*\*[^*\n]+\*\*|__[^_\n]+__|\*[^*\n]+\*|_[^_\n]+_|[\p{L}\p{N}_.-]+(?:[ \t]*[→>›][ \t]*[\p{L}\p{N}_.-]+)+`)
var privacyTerms = regexp.MustCompile(`(?i)\b(?:private|privacy|confidential|consent|permissions?|disclosure|redacted|encrypted)\b`)
var statementBreak = regexp.MustCompile(`[.!?]+(?:\s+|$)|\n+`)

func privacyStatements(text string) []string {
	var protected []string
	for _, sentence := range statementBreak.Split(text, -1) {
		if privacyTerms.MatchString(sentence) {
			protected = append(protected, strings.Join(strings.Fields(sentence), " "))
		}
	}
	return protected
}

// GradeRewriteV2 exposes the frozen rewrite_v2 decision to a runtime that
// wants the same deterministic correction feedback as held-out evaluation.
func GradeRewriteV2(input, output string) (bool, string) {
	ok, reason, err := instructionalRewriteGrade(input, output)
	if err != nil {
		return false, err.Error()
	}
	return ok, reason
}

func instructionalRewriteGrade(input, output string) (bool, string, error) {
	if !slices.Equal(instructionLabels.FindAllString(input, -1), instructionLabels.FindAllString(output, -1)) {
		return false, "menu path, emphasized label or link changed", nil
	}
	if !slices.Equal(privacyStatements(input), privacyStatements(output)) {
		return false, "privacy or consent statement changed", nil
	}
	return rewriteGrade(input, output)
}
