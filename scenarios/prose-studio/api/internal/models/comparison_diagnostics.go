package models

import (
	"encoding/json"
	"strings"
)

type comparisonDiagnostics struct {
	Evaluated     int                    `json:"evaluated"`
	BothPassed    int                    `json:"bothPassed"`
	NeitherPassed int                    `json:"neitherPassed"`
	Split         int                    `json:"split"`
	Issues        []comparisonIssueCount `json:"issues"`
}

type comparisonIssueCount struct {
	Code  string `json:"code"`
	Count int    `json:"count"`
}

var diagnosticCodes = []string{"facts", "consent", "vocabulary", "format", "other"}

// diagnostics returns an aggregate, blinded outcome summary for a frozen
// evaluation. It is available only when every case records both arms'
// pass outcome; absence means unavailable rather than zero.
func (result evaluation) diagnostics() (comparisonDiagnostics, bool) {
	out := comparisonDiagnostics{Issues: []comparisonIssueCount{}}
	if len(result.Cases) == 0 {
		return out, false
	}
	issues, ok := collectCaseOutcomes(result.Cases, &out)
	if !ok {
		return comparisonDiagnostics{}, false
	}
	return appendIssueCounts(out, issues), true
}

func collectCaseOutcomes(cases []comparisonCase, out *comparisonDiagnostics) (map[string]map[string]bool, bool) {
	issues := newIssueSets()
	seen := map[string]bool{}
	for i := range cases {
		c := &cases[i]
		if c.ID == "" || seen[c.ID] || c.Passed == nil || c.BasePassed == nil {
			return nil, false
		}
		seen[c.ID] = true
		if !recordCaseOutcome(c, out, issues) {
			return nil, false
		}
	}
	return issues, true
}

func newIssueSets() map[string]map[string]bool {
	issues := map[string]map[string]bool{}
	for _, code := range diagnosticCodes {
		issues[code] = map[string]bool{}
	}
	return issues
}

func recordCaseOutcome(c *comparisonCase, out *comparisonDiagnostics, issues map[string]map[string]bool) bool {
	out.Evaluated++
	candidatePassed, basePassed := *c.Passed, *c.BasePassed
	switch {
	case candidatePassed && basePassed:
		out.BothPassed++
	case !candidatePassed && !basePassed:
		out.NeitherPassed++
	default:
		out.Split++
	}
	if candidatePassed && basePassed {
		return true
	}
	return recordFailingNotes(c.ID, c.Notes, candidatePassed, basePassed, issues)
}

func recordFailingNotes(id, notes string, candidatePassed, basePassed bool, issues map[string]map[string]bool) bool {
	for _, note := range failingNotes(notes, candidatePassed, basePassed) {
		if !validFailureNote(note) {
			return false
		}
		issues[classifyIssue(note)][id] = true
	}
	return true
}

func appendIssueCounts(out comparisonDiagnostics, issues map[string]map[string]bool) comparisonDiagnostics {
	for _, code := range diagnosticCodes {
		if count := len(issues[code]); count > 0 {
			out.Issues = append(out.Issues, comparisonIssueCount{Code: code, Count: count})
		}
	}
	return out
}

type armNote struct {
	arm, text string
}

// failingNotes selects only the grader note for an arm that failed. Old
// results prefix notes with "base:" and "candidate:"; if no arm labels are
// present the whole note is used only when at least one arm failed.
func failingNotes(notes string, candidatePassed, basePassed bool) []string {
	notes = strings.TrimSpace(notes)
	if notes == "" {
		return []string{""}
	}
	segments := parseArmNotes(notes)
	if len(segments) == 0 {
		return []string{notes}
	}
	selected := selectFailingArmNotes(segments, candidatePassed, basePassed)
	if len(selected) == 0 {
		return []string{""}
	}
	return selected
}

func parseArmNotes(notes string) []armNote {
	segments := []armNote{}
	for _, part := range strings.Split(notes, ";") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		segments = append(segments, parseArmNote(part))
	}
	return segments
}

func parseArmNote(part string) armNote {
	lower := strings.ToLower(part)
	switch {
	case strings.HasPrefix(lower, "base:"):
		return armNote{"base", strings.TrimSpace(part[len("base:"):])}
	case strings.HasPrefix(lower, "candidate:"):
		return armNote{"candidate", strings.TrimSpace(part[len("candidate:"):])}
	default:
		return armNote{"", part}
	}
}

func selectFailingArmNotes(segments []armNote, candidatePassed, basePassed bool) []string {
	selected := []string{}
	for _, segment := range segments {
		if armNoteApplies(segment, candidatePassed, basePassed) && segment.text != "" {
			selected = append(selected, segment.text)
		}
	}
	return selected
}

func armNoteApplies(segment armNote, candidatePassed, basePassed bool) bool {
	return (segment.arm == "base" && !basePassed) || (segment.arm == "candidate" && !candidatePassed) || segment.arm == ""
}

// validFailureNote rejects missing reasons and generation errors so incomplete
// results omit diagnostics instead of being counted as a grader issue.
func validFailureNote(note string) bool {
	text := strings.ToLower(strings.TrimSpace(note))
	if text == "" || strings.HasPrefix(text, "base error:") || strings.HasPrefix(text, "candidate error:") {
		return false
	}
	return true
}

func classifyIssue(note string) string {
	note = strings.ToLower(note)
	switch {
	case isConsentIssue(note):
		return "consent"
	case isFactsIssue(note):
		return "facts"
	case isVocabularyIssue(note):
		return "vocabulary"
	case isFormatIssue(note):
		return "format"
	default:
		return "other"
	}
}

func isConsentIssue(note string) bool {
	return strings.Contains(note, "privacy") || strings.Contains(note, "consent")
}

func isFactsIssue(note string) bool {
	return strings.Contains(note, "number, qualification, date") || strings.Contains(note, "fact")
}

func isVocabularyIssue(note string) bool {
	return strings.Contains(note, "shared vocabulary") || strings.Contains(note, "vocabulary")
}

func isFormatIssue(note string) bool {
	return strings.Contains(note, "menu path") || strings.Contains(note, "emphasized label") || strings.Contains(note, "link changed") || strings.Contains(note, "format")
}

const (
	scoreAbsent = iota
	scoreValid
	scoreMalformed
)

func parseBoolScore(raw json.RawMessage) (bool, int) {
	trimmed := strings.TrimSpace(string(raw))
	if trimmed == "" || trimmed == "null" {
		return false, scoreAbsent
	}
	var value *bool
	if json.Unmarshal([]byte(trimmed), &value) != nil || value == nil {
		return false, scoreMalformed
	}
	return *value, scoreValid
}

func parseBaseMetricScore(raw json.RawMessage) (bool, int) {
	trimmed := strings.TrimSpace(string(raw))
	if trimmed == "" || trimmed == "null" {
		return false, scoreAbsent
	}
	var value *float64
	if json.Unmarshal([]byte(trimmed), &value) != nil || value == nil {
		return false, scoreMalformed
	}
	switch *value {
	case 0:
		return false, scoreValid
	case 1:
		return true, scoreValid
	default:
		return false, scoreMalformed
	}
}

func (c *comparisonCase) UnmarshalJSON(data []byte) error {
	var raw struct {
		ID         string          `json:"case_id"`
		Base       string          `json:"base_output"`
		Candidate  string          `json:"candidate_output"`
		Passed     json.RawMessage `json:"passed"`
		BasePassed json.RawMessage `json:"base_passed"`
		Notes      string          `json:"notes"`
		Metrics    json.RawMessage `json:"metrics"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	c.ID, c.Base, c.Candidate = raw.ID, raw.Base, raw.Candidate
	c.Notes = raw.Notes
	c.Passed = optionalBoolScore(raw.Passed)
	c.BasePassed = resolveBasePassed(raw.BasePassed, raw.Metrics)
	return nil
}

func optionalBoolScore(raw json.RawMessage) *bool {
	if passed, state := parseBoolScore(raw); state == scoreValid {
		return &passed
	}
	return nil
}

func resolveBasePassed(topRaw, metricsRaw json.RawMessage) *bool {
	top, topState := parseBoolScore(topRaw)
	nested, nestedState := parseNestedBaseScore(metricsRaw)
	return chooseBasePassed(top, topState, nested, nestedState)
}

func parseNestedBaseScore(raw json.RawMessage) (bool, int) {
	if !hasJSONValue(raw) {
		return false, scoreAbsent
	}
	var metrics map[string]json.RawMessage
	if json.Unmarshal([]byte(strings.TrimSpace(string(raw))), &metrics) != nil {
		return false, scoreMalformed
	}
	value, ok := metrics["base_passed"]
	if !ok {
		return false, scoreAbsent
	}
	return parseBaseMetricScore(value)
}

func hasJSONValue(raw json.RawMessage) bool {
	trimmed := strings.TrimSpace(string(raw))
	return trimmed != "" && trimmed != "null"
}

func chooseBasePassed(top bool, topState int, nested bool, nestedState int) *bool {
	switch {
	case topState == scoreValid && nestedState == scoreValid:
		if top == nested {
			return &top
		}
		return nil
	case topState == scoreValid && nestedState == scoreAbsent:
		return &top
	case topState == scoreAbsent && nestedState == scoreValid:
		return &nested
	default:
		return nil
	}
}
