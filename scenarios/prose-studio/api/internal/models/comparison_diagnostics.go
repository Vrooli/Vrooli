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
	issues := map[string]map[string]bool{}
	for _, code := range diagnosticCodes {
		issues[code] = map[string]bool{}
	}
	seen := map[string]bool{}
	for _, c := range result.Cases {
		if c.ID == "" || seen[c.ID] || c.Passed == nil || c.BasePassed == nil {
			return comparisonDiagnostics{}, false
		}
		seen[c.ID] = true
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
			continue
		}
		for _, note := range failingNotes(c.Notes, candidatePassed, basePassed) {
			if !validFailureNote(note) {
				return comparisonDiagnostics{}, false
			}
			code := classifyIssue(note)
			issues[code][c.ID] = true
		}
	}
	for _, code := range diagnosticCodes {
		if count := len(issues[code]); count > 0 {
			out.Issues = append(out.Issues, comparisonIssueCount{Code: code, Count: count})
		}
	}
	return out, true
}

// failingNotes selects only the grader note for an arm that failed. Old
// results prefix notes with "base:" and "candidate:"; if no arm labels are
// present the whole note is used only when at least one arm failed.
func failingNotes(notes string, candidatePassed, basePassed bool) []string {
	notes = strings.TrimSpace(notes)
	if notes == "" {
		return []string{""}
	}
	type armNote struct {
		arm, text string
	}
	segments := []armNote{}
	for _, part := range strings.Split(notes, ";") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		lower := strings.ToLower(part)
		switch {
		case strings.HasPrefix(lower, "base:"):
			segments = append(segments, armNote{"base", strings.TrimSpace(part[len("base:"):])})
		case strings.HasPrefix(lower, "candidate:"):
			segments = append(segments, armNote{"candidate", strings.TrimSpace(part[len("candidate:"):])})
		default:
			segments = append(segments, armNote{"", part})
		}
	}
	if len(segments) == 0 {
		return []string{notes}
	}
	selected := []string{}
	for _, segment := range segments {
		if (segment.arm == "base" && !basePassed) || (segment.arm == "candidate" && !candidatePassed) || segment.arm == "" {
			if segment.text != "" {
				selected = append(selected, segment.text)
			}
		}
	}
	if len(selected) == 0 {
		return []string{""}
	}
	return selected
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
	case strings.Contains(note, "privacy") || strings.Contains(note, "consent"):
		return "consent"
	case strings.Contains(note, "number, qualification, date") || strings.Contains(note, "fact"):
		return "facts"
	case strings.Contains(note, "shared vocabulary") || strings.Contains(note, "vocabulary"):
		return "vocabulary"
	case strings.Contains(note, "menu path") || strings.Contains(note, "emphasized label") || strings.Contains(note, "link changed") || strings.Contains(note, "format"):
		return "format"
	default:
		return "other"
	}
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
	if passed, state := parseBoolScore(raw.Passed); state == scoreValid {
		c.Passed = &passed
	} else {
		c.Passed = nil
	}

	top, topState := parseBoolScore(raw.BasePassed)
	nested, nestedState := false, scoreAbsent
	metrics := map[string]json.RawMessage{}
	if trimmed := strings.TrimSpace(string(raw.Metrics)); trimmed != "" && trimmed != "null" {
		if json.Unmarshal([]byte(trimmed), &metrics) != nil {
			nestedState = scoreMalformed
		} else if value, ok := metrics["base_passed"]; ok {
			nested, nestedState = parseBaseMetricScore(value)
		}
	}
	c.BasePassed = nil
	switch {
	case topState == scoreValid && nestedState == scoreValid:
		if top == nested {
			c.BasePassed = &top
		}
	case topState == scoreValid && nestedState == scoreAbsent:
		c.BasePassed = &top
	case topState == scoreAbsent && nestedState == scoreValid:
		c.BasePassed = &nested
	}
	return nil
}
