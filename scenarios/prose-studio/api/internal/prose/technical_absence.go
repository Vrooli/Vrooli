package prose

import (
	"fmt"
	"regexp"
	"strings"
)

// A caution or prohibition can mention an absence claim without asserting it.
var technicalAbsenceCaution = regexp.MustCompile(`(?i)\b(?:(?:do|does|did|should|must|can|could|would|will)\s+not|don't|doesn't|didn't|shouldn't|mustn't|can't|cannot|won't|never)\s+(?:assume|claim|say|state|conclude|infer|treat|suggest|promise|guarantee|expect|think|believe|report|assert|present|mean|imply|show|prove|establish)\b|\b(?:without|avoid)\s+(?:assuming|claiming|asserting|saying|implying|stating|concluding)\b|\bnot\s+(?:necessarily|true|the\s+case|correct|supported|established)\b|\bno\s+(?:evidence|reason|basis|proof|support)\s+(?:that|for|of)\b`)
var technicalAbsenceListPrefix = regexp.MustCompile(`(?m)^[ \t]*(?:[-*+][ \t]+|\d+[.)][ \t]+|#{1,6}[ \t]+|>[ \t]+)`)

func (r *Run) technicalAbsenceIssues() []string {
	passages := r.technicalAbsencePassages()
	if len(passages) == 0 {
		return nil
	}
	issues := make([]string, 0, len(passages))
	for _, passage := range passages {
		issues = append(issues, technicalAbsenceIssue(passage))
	}
	return issues
}

func (r *Run) technicalAbsencePassages() []string {
	if r.Situation == nil || r.Situation.ID != "technical-article" || r.Request.Passage != nil {
		return nil
	}
	source := r.technicalSource()
	var passages []string
	seen := map[string]bool{}
	for _, draft := range r.Drafts {
		for _, passage := range technicalAbsencePassagesFor(draft, source) {
			if !seen[passage] {
				seen[passage] = true
				passages = append(passages, passage)
			}
		}
	}
	return passages
}

func technicalAbsenceIssuesFor(draft, source string) []string {
	passages := technicalAbsencePassagesFor(draft, source)
	if len(passages) == 0 {
		return nil
	}
	issues := make([]string, 0, len(passages))
	for _, passage := range passages {
		issues = append(issues, technicalAbsenceIssue(passage))
	}
	return issues
}

func technicalAbsencePassagesFor(draft, source string) []string {
	prose := technicalProseOutsideFences(draft)
	var passages []string
	seen := map[string]bool{}
	for _, pattern := range []*regexp.Regexp{technicalAbsenceClaim, technicalAbsenceVerb} {
		for _, loc := range pattern.FindAllStringIndex(prose, -1) {
			passage := technicalAbsencePassage(prose, loc[0], loc[1])
			if seen[passage] || technicalAbsenceCautionAt(prose, loc[0]) || technicalAbsenceSupported(prose[loc[0]:loc[1]], source) {
				continue
			}
			seen[passage] = true
			passages = append(passages, passage)
		}
	}
	return passages
}

func technicalAbsenceSupported(match, source string) bool {
	return sourceSupportsAbsence(technicalAbsenceNormalizeMatch(match), technicalAbsenceNormalizeSource(source))
}

func technicalAbsenceNormalizeMatch(s string) string {
	s = strings.ReplaceAll(s, "`", "")
	return strings.Join(strings.Fields(s), " ")
}

func technicalAbsenceNormalizeSource(s string) string {
	s = strings.ReplaceAll(s, "`", "")
	s = strings.ReplaceAll(s, "\r\n", "\n")
	lines := strings.Split(s, "\n")
	for i, line := range lines {
		lines[i] = strings.Join(strings.Fields(line), " ")
	}
	return strings.Join(lines, "\n")
}

func technicalAbsenceIssue(passage string) string {
	return fmt.Sprintf("Remove or rewrite this unsupported blanket absence claim in the technical article: %q. The supplied source does not state that earlier checkpoints, limits, retries or failures disappear. State only what the source supports, or describe the final status without asserting that no prior events occurred or remain.", passage)
}

func technicalProseOutsideFences(body string) string {
	var out strings.Builder
	inFence := false
	for offset := 0; offset < len(body); {
		line := body[offset:]
		if nl := strings.IndexByte(line, '\n'); nl >= 0 {
			line = line[:nl+1]
		}
		clean := strings.TrimRight(line, "\r\n")
		switch {
		case technicalFenceLine.MatchString(clean):
			inFence = !inFence
			out.WriteByte('\n')
		case inFence:
			out.WriteByte('\n')
		default:
			out.WriteString(line)
		}
		offset += len(line)
	}
	return out.String()
}

func technicalAbsenceCautionAt(prose string, start int) bool {
	return technicalAbsenceCaution.MatchString(prose[technicalAbsenceBoundaryBefore(prose, start):start])
}

func technicalAbsencePassage(prose string, start, end int) string {
	lo := technicalAbsenceBoundaryBefore(prose, start)
	hi := technicalAbsenceBoundaryAfter(prose, end)
	passage := strings.TrimSpace(technicalAbsenceListPrefix.ReplaceAllString(prose[lo:hi], ""))
	if len([]rune(passage)) > 280 {
		passage = strings.TrimSpace(prose[start:end])
	}
	return passage
}

func technicalAbsenceBoundaryBefore(text string, offset int) int {
	for i := offset - 1; i >= 0; i-- {
		if strings.ContainsRune(".!?;\n", rune(text[i])) {
			return i + 1
		}
	}
	return 0
}

func technicalAbsenceBoundaryAfter(text string, offset int) int {
	for i := offset; i < len(text); i++ {
		switch text[i] {
		case '.', '!', '?', ';':
			return i + 1
		case '\n':
			return i
		}
	}
	return len(text)
}
