package prose

import (
	"fmt"
	"strings"
)

// AuthorCheck is one unresolved constraint in an exact generated candidate.
// Checks are advisory visibility for the writer: they never reject, approve or
// rewrite a draft. Text records the exact candidate inspected so a changed
// working copy can hide checks that no longer describe it.
type AuthorCheck struct {
	Kind    string `json:"kind"`
	Message string `json:"message"`
	Advice  string `json:"advice,omitempty"`
	Literal string `json:"literal,omitempty"`
	Actual  int    `json:"actual,omitempty"`
	Min     int    `json:"min,omitempty"`
	Max     int    `json:"max,omitempty"`
}

// CandidateAuthorChecks binds checks to one exact candidate string. An empty
// Checks slice means the candidate was inspected without warnings; callers
// must not present that as approval or claim the text is error-free.
type CandidateAuthorChecks struct {
	Text   string        `json:"text"`
	Checks []AuthorCheck `json:"checks"`
}

// refreshAuthorChecks records per-candidate checks for the final persisted
// drafts. Existing validator and generation behavior stays unchanged.
func (r *Run) refreshAuthorChecks() {
	if len(r.Drafts) == 0 {
		r.AuthorChecks = nil
		return
	}
	out := make([]CandidateAuthorChecks, 0, len(r.Drafts))
	for _, draft := range r.Drafts {
		checks := r.authorChecksFor(draft)
		if checks == nil {
			checks = []AuthorCheck{}
		}
		out = append(out, CandidateAuthorChecks{Text: draft, Checks: checks})
	}
	r.AuthorChecks = out
}

func (r *Run) authorChecksFor(draft string) []AuthorCheck {
	var checks []AuthorCheck
	checks = append(checks, r.scriptTimingAuthorChecks(draft)...)
	checks = append(checks, r.scriptStructureAuthorChecks(draft)...)
	checks = append(checks, r.literalAuthorChecks(draft)...)
	if issue := r.headingListIssueFor(draft); issue != "" {
		checks = append(checks, AuthorCheck{
			Kind:    "structure",
			Message: issue,
			Advice:  "Format this exact text with a Markdown heading and one Markdown list item per entry.",
		})
	}
	checks = append(checks, r.lengthAuthorChecks(draft)...)
	checks = append(checks, r.characterAuthorChecks(draft)...)
	checks = append(checks, r.technicalAbsenceAuthorChecks(draft)...)
	return dedupeAuthorChecks(checks)
}

const technicalAbsenceAuthorAdvice = "Check the earlier records or describe only the final state."

// technicalAbsenceAuthorChecks surfaces unsupported blanket absence claims for
// one exact technical article candidate. Scope matches technicalAbsenceIssues:
// only full technical article drafts are checked.
func (r *Run) technicalAbsenceAuthorChecks(draft string) []AuthorCheck {
	if r.Situation == nil || r.Situation.ID != "technical-article" || r.Request.Passage != nil {
		return nil
	}
	passages := technicalAbsencePassagesFor(draft, r.technicalSource())
	if len(passages) == 0 {
		return nil
	}
	checks := make([]AuthorCheck, 0, len(passages))
	for _, passage := range passages {
		checks = append(checks, AuthorCheck{
			Kind:    "fidelity",
			Message: technicalAbsenceAuthorMessage(passage),
			Advice:  technicalAbsenceAuthorAdvice,
			Literal: passage,
		})
	}
	return checks
}

func technicalAbsenceAuthorMessage(passage string) string {
	quoted := fmt.Sprintf("%q", passage)
	if strings.HasSuffix(passage, ".") || strings.HasSuffix(passage, "!") || strings.HasSuffix(passage, "?") {
		return "The source doesn't confirm this claim: " + quoted
	}
	return "The source doesn't confirm this claim: " + quoted + "."
}

func (r *Run) scriptTimingAuthorChecks(draft string) []AuthorCheck {
	t := r.ScriptTiming
	if t == nil {
		return nil
	}
	var checks []AuthorCheck
	for _, issue := range t.reviewIssues([]string{draft}) {
		checks = append(checks, AuthorCheck{
			Kind:    "script-timing",
			Message: issue,
			Advice:  scriptTimingAdvice(issue),
		})
	}
	return checks
}

func scriptTimingAdvice(issue string) string {
	lower := strings.ToLower(issue)
	switch {
	case strings.Contains(lower, "too long") && strings.Contains(lower, "spoken words"):
		return "Shorten the spoken lines in the flagged beat to the stated maximum, keeping required facts and caveats."
	case strings.Contains(lower, "missing spoken track"):
		return "Add plain Speech: or Host: lines for the requested spoken track."
	case strings.Contains(lower, "bracketed"):
		return "Replace bracketed [Speech]: or [VO]: labels with a plain Speech: or Host: prefix."
	case strings.Contains(lower, "malformed timestamp"):
		return "Rewrite the range as M:SS with two-digit seconds below 60."
	case strings.Contains(lower, "start at 0:00"), strings.Contains(lower, "contiguous"),
		strings.Contains(lower, "cover the declared"), strings.Contains(lower, "exceeds"),
		strings.Contains(lower, "ends before"):
		return "Use contiguous M:SS beat ranges from 0:00 to the requested duration."
	default:
		return "Revise this exact text to satisfy the flagged timed-script constraint."
	}
}

func (r *Run) scriptStructureAuthorChecks(draft string) []AuthorCheck {
	t := r.ScriptTiming
	if t == nil {
		return nil
	}
	var checks []AuthorCheck
	if t.TotalMax > 0 {
		if n := len(strings.Fields(draft)); n > t.TotalMax {
			checks = append(checks, AuthorCheck{
				Kind: "length",
				Message: fmt.Sprintf("Shorten the timed script to at most %d words total while keeping every requested beat, supplied fact, privacy boundary and required closing line. Keep the spoken words within %d to %d at %d words per minute.",
					t.TotalMax, t.SpokenMin, t.SpokenMax, t.Pace),
				Advice: fmt.Sprintf("Currently %d words; cut at least %d words of directions or repetition, not required facts or caveats.", n, n-t.TotalMax),
				Actual: n,
				Max:    t.TotalMax,
			})
		}
	}
	if format := placementFormat.FindString(r.Request.Message); format != "" && !draftsContainFold([]string{draft}, format) {
		checks = append(checks, AuthorCheck{
			Kind:    "script-format",
			Message: fmt.Sprintf("State the requested format %q in the opening header.", strings.ToLower(format)),
			Advice:  fmt.Sprintf("Add %s to the opening header of this exact script.", strings.ToLower(format)),
			Literal: strings.ToLower(format),
		})
	}
	if duration := durationUnits.FindString(r.Request.Message); duration != "" && !draftsContainDuration([]string{draft}, duration) {
		checks = append(checks, AuthorCheck{
			Kind:    "script-format",
			Message: fmt.Sprintf("State the requested runtime %q in the opening header and time the beats to it.", duration),
			Advice:  fmt.Sprintf("Add %s to the opening header and keep the beat ranges timing to it.", duration),
			Literal: duration,
		})
	}
	if timedBeatsOutsideOne(draft) {
		checks = append(checks, AuthorCheck{
			Kind:    "script-structure",
			Message: "Use at least two contiguous timed beats covering the requested duration.",
			Advice:  "Add explicit M:SS beat ranges starting at 0:00 and ending at the requested duration.",
		})
	}
	return checks
}

func (r *Run) literalAuthorChecks(draft string) []AuthorCheck {
	var checks []AuthorCheck
	for _, literal := range r.missingLiteralsFor(draft) {
		checks = append(checks, AuthorCheck{
			Kind:    "literal",
			Message: fmt.Sprintf("Copy this required literal exactly: %s", literal),
			Literal: literal,
			Advice:  "Restore this exact string character for character; do not change hyphens, underscores, capitalization or spacing.",
		})
	}
	return checks
}

func (r *Run) lengthAuthorChecks(draft string) []AuthorCheck {
	var checks []AuthorCheck
	if w, ok := r.lengthTarget(); ok {
		n := r.draftWordCount(draft)
		if n < w.low || n > w.high {
			advice := fmt.Sprintf("Add at least %d words from the supplied material and evidence.", w.low-n)
			if n > w.high {
				advice = fmt.Sprintf("Cut at least %d words while keeping every required point.", n-w.high)
			}
			checks = append(checks, AuthorCheck{
				Kind:    "length",
				Message: fmt.Sprintf("Length: %d words; requested %d–%d.", n, w.low, w.high),
				Advice:  advice,
				Actual:  n,
				Min:     w.low,
				Max:     w.high,
			})
		}
	}
	checks = append(checks, r.emailLengthAuthorChecks(draft)...)
	if r.Timing != nil {
		if n := len(strings.Fields(draft)); n < r.Timing.Min || n > r.Timing.Max {
			advice := fmt.Sprintf("Add at least %d spoken words to reach the %d-word target.", r.Timing.Min-n, r.Timing.Target)
			if n > r.Timing.Max {
				advice = fmt.Sprintf("Cut at least %d spoken words to reach the %d-word target.", n-r.Timing.Max, r.Timing.Target)
			}
			checks = append(checks, AuthorCheck{
				Kind:    "length",
				Message: fmt.Sprintf("Spoken length: %d words; requested %d–%d.", n, r.Timing.Min, r.Timing.Max),
				Advice:  advice,
				Actual:  n,
				Min:     r.Timing.Min,
				Max:     r.Timing.Max,
			})
		}
	}
	return checks
}

func (r *Run) emailLengthAuthorChecks(draft string) []AuthorCheck {
	limit, ok := r.emailWordLimit()
	if !ok {
		return nil
	}
	n := r.draftWordCount(draft)
	if n <= limit {
		return nil
	}
	return []AuthorCheck{{
		Kind:    "length",
		Message: fmt.Sprintf("Length: %d words; requested at most %d.", n, limit),
		Advice:  fmt.Sprintf("Cut at least %d words while keeping every required event meaning, effect, action and condition.", n-limit),
		Actual:  n,
		Max:     limit,
	}}
}

func timedBeatsOutsideOne(draft string) bool {
	return len(timedBeatRange.FindAllString(draft, 2)) < 2
}

func dedupeAuthorChecks(checks []AuthorCheck) []AuthorCheck {
	seen := map[string]bool{}
	out := make([]AuthorCheck, 0, len(checks))
	for _, check := range checks {
		if check.Message == "" || seen[check.Kind+"\x00"+check.Message] {
			continue
		}
		seen[check.Kind+"\x00"+check.Message] = true
		out = append(out, check)
	}
	return out
}
