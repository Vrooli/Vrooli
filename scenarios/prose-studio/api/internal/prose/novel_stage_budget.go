package prose

import (
	"regexp"
	"strings"
)

// novelStageBudget reports the new prose words this beat should add. The final
// beat's range excludes the fixed closing line because that line is author
// text appended by the program, not generated lead-in prose, while the chapter
// count includes it. Every beat stays inside a bounded single-completion range
// so a small local model can finish it without truncating or drifting into the
// whole chapter.
func novelStageBudget(w wordRange, count, remainingBeats, endingWords int, final bool) (low, high int) {
	if remainingBeats < 1 {
		remainingBeats = 1
	}
	if final {
		return novelFinalStageBudget(w, count, remainingBeats, endingWords)
	}
	return novelBodyStageBudget(w, count, remainingBeats)
}

func novelFinalStageBudget(w wordRange, count, remainingBeats, endingWords int) (low, high int) {
	aimTotal := (w.low + w.high) / 2
	remaining := max(1, aimTotal-count) - endingWords
	if remaining < 1 {
		remaining = 1
	}
	aim := (remaining + remainingBeats - 1) / remainingBeats
	minimum := max(180, w.low-count-endingWords)
	// A single beat cannot carry an unbounded remainder; later bounded
	// insertions finish a shortfall without asking for a huge completion.
	if minimum > 560 {
		minimum = 560
	}
	maximum := max(minimum, w.high-count-endingWords)
	if maximum > 560 {
		maximum = 560
	}
	center := min(max(aim, minimum), maximum)
	low = max(minimum, center-novelBeatSlack)
	high = min(maximum, center+novelBeatSlack)
	if high < low {
		high = low
	}
	return low, high
}

func novelBodyStageBudget(w wordRange, count, remainingBeats int) (low, high int) {
	aimTotal := (w.low + w.high) / 2
	remaining := max(1, aimTotal-count)
	aim := (remaining + remainingBeats - 1) / remainingBeats
	low = aim - novelBeatSlack
	high = aim + novelBeatSlack
	if low < 120 {
		low = 120
	}
	if high > 560 {
		high = 560
	}
	// Leave a bounded beat for every later beat and room inside the maximum.
	maxNow := w.high - count - (remainingBeats-1)*180
	if maxNow < 200 {
		maxNow = 200
	}
	if high > maxNow {
		high = maxNow
	}
	if low > high {
		low = high
	}
	if high < low+40 && low+40 <= maxNow {
		high = low + 40
	}
	if high < low {
		high = low
	}
	return low, high
}

func novelRedactContracts(text string, contract novelContract) string {
	if contract.ending != "" {
		text = strings.ReplaceAll(text, contract.ending, "[fixed closing line reserved for the final beat; do not write it now]")
	}
	if contract.delimiter != "" {
		text = strings.ReplaceAll(text, contract.delimiter, "[transport delimiter reserved for the final beat]")
	}
	return text
}

// novelStripStageLeakage builds a per-call brief/continuity view without whole
// chapter goals, future beat actions, the chapter length target, or contract
// literals. A bounded beat must see only its own action and the shared scene
// constraints; otherwise a small local model tries to write the whole chapter
// or copies the closing line.
func novelStripStageLeakage(text string, contract novelContract, plan novelStagePlan, keepDelimiter bool) string {
	text = novelStripLeakageTokens(text, contract, plan, keepDelimiter)
	var lines []string
	skipPrev := false
	for _, raw := range strings.Split(text, "\n") {
		line := strings.TrimSpace(raw)
		if line == "" {
			continue
		}
		lower := strings.ToLower(line)
		if skipPrev {
			if isNovelPromptSectionBoundary(lower) {
				skipPrev = false
			} else {
				continue
			}
		}
		if strings.HasPrefix(lower, "previous ending for continuity only") {
			skipPrev = true
			continue
		}
		if strings.HasPrefix(lower, "previous checkpoint:") {
			continue
		}
		if kept := novelLeakageLine(line); kept != "" {
			lines = append(lines, kept)
		}
	}
	return strings.TrimSpace(strings.Join(lines, "\n"))
}

func novelStripLeakageTokens(text string, contract novelContract, plan novelStagePlan, keepDelimiter bool) string {
	if contract.ending != "" {
		text = strings.ReplaceAll(text, contract.ending, "[fixed closing line omitted]")
	}
	if !keepDelimiter && contract.delimiter != "" {
		text = strings.ReplaceAll(text, contract.delimiter, "[transport delimiter omitted]")
	}
	for _, action := range plan.actions {
		action = strings.TrimSpace(action)
		if action == "" {
			continue
		}
		text = strings.ReplaceAll(text, action, " ")
	}
	if plan.outcome != "" {
		text = strings.ReplaceAll(text, plan.outcome, " ")
	}
	return text
}

func novelLeakageLine(line string) string {
	if novelLeakageLineDropped(strings.ToLower(line)) {
		return ""
	}
	var keep []string
	for _, sentence := range novelSplitSentences(line) {
		s := strings.TrimSpace(sentence)
		if s == "" {
			continue
		}
		if novelLeakageSentenceDropped(s, strings.ToLower(s)) {
			continue
		}
		if strings.Trim(s, " \t:;,.-") == "" {
			continue
		}
		keep = append(keep, s)
	}
	joined := strings.TrimSpace(strings.Join(keep, " "))
	if joined == "" || strings.Trim(joined, " \t:;,.-") == "" {
		return ""
	}
	return joined
}

func novelLeakageLineDropped(lower string) bool {
	if strings.HasPrefix(lower, "part ") && strings.Contains(lower, " of ") {
		return true
	}
	for _, prefix := range []string{
		"the final sentence is fixed",
		"exact closing line:",
		"write only part",
		"reserve for the following",
		"produce a fresh version",
		"finish this part with the following outcome",
		"by the end establish:",
		"length:",
	} {
		if strings.HasPrefix(lower, prefix) {
			return true
		}
	}
	return false
}

func novelLeakageSentenceDropped(s, sl string) bool {
	if explicitRange.MatchString(s) {
		return true
	}
	for _, prefix := range []string{
		"write only part",
		"write the requested",
		"finish this part with the following outcome",
		"by the end establish:",
	} {
		if strings.HasPrefix(sl, prefix) {
			return true
		}
	}
	return strings.Contains(sl, "reserved for the following")
}

func novelStageBrief(r *Run, contract novelContract, plan novelStagePlan, beat novelStageBeat) string {
	return novelStripStageLeakage(r.Request.Message, contract, plan, beat.final)
}

var novelForbiddenConstraint = regexp.MustCompile(`(?i)\b(?:do not|don't|never|avoid|without)\s+(?:reveal|mention|include|show|describe|name|use|introduce|disclose|state|give)\s+(?:the\s+|any\s+|a\s+|an\s+)?([^.;,\n]+)`)

func novelStageForbiddenTerms(constraints []string) []string {
	var out []string
	seen := map[string]bool{}
	for _, constraint := range constraints {
		for _, m := range novelForbiddenConstraint.FindAllStringSubmatch(constraint, -1) {
			phrase := strings.ToLower(strings.TrimSpace(m[1]))
			for _, suffix := range []string{" yet", " now", " at all", " here", " in this part", " in this chapter"} {
				phrase = strings.TrimSuffix(phrase, suffix)
			}
			phrase = strings.Trim(phrase, " \t:;,.-")
			for _, prefix := range []string{"the ", "any ", "a ", "an "} {
				phrase = strings.TrimPrefix(phrase, prefix)
			}
			if phrase == "" || len(strings.Fields(phrase)) > 6 || seen[phrase] {
				continue
			}
			seen[phrase] = true
			out = append(out, phrase)
		}
	}
	return out
}
