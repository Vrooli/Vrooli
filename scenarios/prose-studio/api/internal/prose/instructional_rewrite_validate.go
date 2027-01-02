package prose

import (
	"fmt"
	"slices"
	"sort"
	"strings"
	"unicode"

	"github.com/vrooli/vrooli/packages/modelvariant/evalrun"
)

func checkInstructionalProtectedText(original, restored string) string {
	if last := lastRewriteRune(original); isRewriteTerminalRune(last) && lastRewriteRune(restored) != last {
		return "edited sentence changed its ending punctuation"
	}
	if !slices.Equal(rewriteInstructionSpan.FindAllString(original, -1), rewriteInstructionSpan.FindAllString(restored, -1)) {
		return "menu path, emphasized label or link changed"
	}
	if !slices.Equal(rewriteQuoted.FindAllString(original, -1), rewriteQuoted.FindAllString(restored, -1)) {
		return "quoted text changed"
	}
	if !slices.Equal(rewritePaths(original), rewritePaths(restored)) {
		return "file path changed"
	}
	if !slices.Equal(rewriteURL.FindAllString(original, -1), rewriteURL.FindAllString(restored, -1)) {
		return "link changed"
	}
	if !rewriteAnchorTokensMatch(original, restored) {
		return rewriteAnchorMismatchReason(original, restored)
	}
	return ""
}

func rewriteAnchorMismatchReason(original, restored string) string {
	reason := "number, qualification, date or code changed"
	before, after := rewriteAnchors.FindAllString(original, -1), rewriteAnchors.FindAllString(restored, -1)
	if missing := rewriteMissingTokens(after, before); len(missing) > 0 {
		reason += " (removed " + strings.Join(missing[:min(len(missing), 3)], ", ") + ")"
	} else if extra := rewriteMissingTokens(before, after); len(extra) > 0 {
		reason += " (added " + strings.Join(extra[:min(len(extra), 3)], ", ") + ")"
	}
	return reason
}

func checkInstructionalCasedAndSubject(original, restored string) string {
	if reason := checkRewriteCasedTerms(original, restored); reason != "" {
		return reason
	}
	if !rewriteInitialLabelPreserved(original, restored) {
		return "sentence-initial action or UI label changed"
	}
	if reason := checkRewriteSubjectAction(original, restored); reason != "" {
		return reason
	}
	return ""
}

func checkInstructionalOpeningCapitalization(original, restored string) string {
	originalRunes := []rune(strings.TrimSpace(original))
	restoredRunes := []rune(restored)
	if len(originalRunes) > 0 && len(restoredRunes) > 0 && unicode.IsUpper(originalRunes[0]) && unicode.IsLower(restoredRunes[0]) {
		return "edited sentence changed its opening capitalization"
	}
	return ""
}

func checkInstructionalWordChange(original, restored string) string {
	before := rewriteWord.FindAllString(strings.ToLower(original), -1)
	after := rewriteWord.FindAllString(strings.ToLower(restored), -1)
	if len(before) == 0 || len(after) == 0 {
		return "insufficient words to compare"
	}
	if slices.Equal(before, after) && !rewriteIsSubstantiveSplit(original, restored) {
		return "edited sentence was unchanged"
	}
	if !retainsRewriteSubject(before, after) {
		return "edited sentence lost too much of its original wording"
	}
	if len(after)*100 < len(before)*65 {
		return "edited sentence omitted material from the source"
	}
	if len(after) > len(before)*140/100+8 {
		return "edited sentence added unsupported material"
	}
	if reason := checkRewriteInflation(original, restored, before, after); reason != "" {
		return reason
	}
	return ""
}

func validateInstructionalSentenceEdit(candidate rewriteSentence, edited string) string {
	if strings.ContainsAny(edited, "\r\n") {
		return "edited sentence must stay on one line"
	}
	edited = strings.TrimSpace(edited)
	if edited == "" {
		return "edited sentence was empty"
	}
	if rewritePrivacyTerm.MatchString(edited) {
		return "edited sentence introduced privacy or consent wording"
	}
	restored, err := restoreInstructionalSentence(edited, candidate.Originals)
	if err != nil {
		return err.Error()
	}
	original := candidate.Text
	if reason := checkInstructionalProtectedText(original, restored); reason != "" {
		return reason
	}
	if reason := checkInstructionalCasedAndSubject(original, restored); reason != "" {
		return reason
	}
	if reason := checkInstructionalOpeningCapitalization(original, restored); reason != "" {
		return reason
	}
	return checkInstructionalWordChange(original, restored)
}

type rewriteEditRejection struct {
	ID     string
	Reason string
}

func formatRewriteRejections(rejections []rewriteEditRejection) string {
	parts := make([]string, 0, len(rejections))
	for _, rejection := range rejections {
		parts = append(parts, fmt.Sprintf("[%s] %s", rejection.ID, rejection.Reason))
	}
	return strings.Join(parts, "; ")
}

type rewriteSentenceChange struct {
	candidate  rewriteSentence
	maskedEdit string
	text       string
	obstacle   string
}

func assembleInstructionalEdits(source string, changes []rewriteSentenceChange, rejections []rewriteEditRejection) (string, string) {
	ordered := append([]rewriteSentenceChange(nil), changes...)
	sort.Slice(ordered, func(i, j int) bool {
		return ordered[i].candidate.Start > ordered[j].candidate.Start
	})
	output := source
	for _, ch := range ordered {
		output = output[:ch.candidate.Start] + ch.text + output[ch.candidate.End:]
	}
	ok, reason := validateInstructionalRewrite(source, output)
	if !ok {
		if len(rejections) > 0 {
			reason += " (rejected edits: " + formatRewriteRejections(rejections) + ")"
		}
		return "", reason
	}
	return output, ""
}

func applyInstructionalEditsChecked(source string, candidates []rewriteSentence, edits []rewriteEdit) (string, []rewriteSentenceChange, []rewriteEditRejection, string) {
	byID := map[string]rewriteSentence{}
	for _, candidate := range candidates {
		byID[candidate.ID] = candidate
	}
	seen := map[string]bool{}
	changes := make([]rewriteSentenceChange, 0, len(edits))
	var rejections []rewriteEditRejection
	for _, edit := range edits {
		id := strings.TrimSpace(edit.ID)
		candidate, ok := byID[id]
		if !ok {
			return "", nil, nil, "unknown or protected sentence id"
		}
		if seen[id] {
			return "", nil, nil, "the same sentence was edited more than once"
		}
		seen[id] = true
		text := strings.TrimSpace(edit.Text)
		if reason := validateInstructionalSentenceEdit(candidate, text); reason != "" {
			rejections = append(rejections, rewriteEditRejection{ID: id, Reason: reason})
			continue
		}
		restored, err := restoreInstructionalSentence(text, candidate.Originals)
		if err != nil {
			rejections = append(rejections, rewriteEditRejection{ID: id, Reason: err.Error()})
			continue
		}
		changes = append(changes, rewriteSentenceChange{
			candidate:  candidate,
			maskedEdit: text,
			text:       restored,
			obstacle:   strings.Join(strings.Fields(edit.Obstacle), " "),
		})
	}
	if len(changes) == 0 {
		if len(rejections) == 0 {
			return "", nil, nil, "no sentence edits were supplied"
		}
		return "", nil, rejections, formatRewriteRejections(rejections)
	}
	output, failure := assembleInstructionalEdits(source, changes, rejections)
	if failure != "" {
		return "", nil, rejections, failure
	}
	return output, changes, rejections, ""
}

// applyInstructionalEditsDetailed applies every individually safe sentence edit
// and rejects the rest. The combined result must still pass whole-rewrite
// validation before any surviving edit is accepted.
func applyInstructionalEditsDetailed(source string, candidates []rewriteSentence, edits []rewriteEdit) (string, []rewriteEditRejection, string) {
	output, _, rejections, failure := applyInstructionalEditsChecked(source, candidates, edits)
	return output, rejections, failure
}

func applyInstructionalEdits(source string, candidates []rewriteSentence, edits []rewriteEdit) (string, string) {
	output, _, failure := applyInstructionalEditsDetailed(source, candidates, edits)
	return output, failure
}

// validateInstructionalRewrite combines the frozen modelvariant rewrite_v2
// decision with stricter checks for block structure, quoted text and paths.
// A failure reason is safe to return as deterministic correction feedback.
func gradeInstructionalRewrite(source, output string) (bool, string) {
	ok, reason := evalrun.GradeRewriteV2(instructionalGradeText(source), instructionalGradeText(output))
	if !ok {
		if !(strings.Contains(strings.ToLower(reason), "unchanged") && rewriteWordsEqual(source, output) && rewriteIsSubstantiveSplit(source, output)) {
			return false, reason
		}
	}
	return true, ""
}

func checkInstructionalRewriteStructure(source, output string) string {
	if !slices.Equal(fencedBlocks(source), fencedBlocks(output)) {
		return "fenced code block changed"
	}
	if !slices.Equal(rewriteQuoted.FindAllString(source, -1), rewriteQuoted.FindAllString(output, -1)) {
		return "quoted text changed"
	}
	if !slices.Equal(rewritePaths(source), rewritePaths(output)) {
		return "file path changed"
	}
	if !slices.Equal(structureMarkers(source), structureMarkers(output)) {
		return "heading, list or table structure changed"
	}
	return ""
}

func checkInstructionalRewriteLength(source, output string) string {
	sourceWords, outputWords := len(strings.Fields(source)), len(strings.Fields(output))
	if sourceWords > 0 && outputWords*100 < sourceWords*65 {
		return "rewrite omitted material from the source"
	}
	if sourceWords > 0 && outputWords > sourceWords*140/100+8 {
		return "rewrite added unsupported material"
	}
	return ""
}

func validateInstructionalRewrite(source, output string) (bool, string) {
	output = strings.TrimSpace(output)
	if output == "" {
		return false, "the rewritten passage was empty"
	}
	if ok, reason := gradeInstructionalRewrite(source, output); !ok {
		return false, reason
	}
	if reason := checkInstructionalRewriteStructure(source, output); reason != "" {
		return false, reason
	}
	if reason := checkInstructionalRewriteLength(source, output); reason != "" {
		return false, reason
	}
	return true, "rewrote wording while preserving protected source text"
}
