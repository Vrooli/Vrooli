package inspection

import (
	"fmt"
	"regexp"
	"strings"
)

// This flags only strong clues in the opening, not every missing referent. A
// demonstrative followed by a noun ("This release", for example) may itself
// supply context, so it is deliberately excluded.
var dependentOpening = regexp.MustCompile(`(?i)^(?:this|that|these|those|it|they|he|she)\s+(?:is|was|has|had|means|shows|works|worked|changed|matters|happened|are|were|have|do|does|did|can|could|will|would)\b|^(?:as (?:mentioned|discussed|noted) (?:above|earlier|before)|(?:following|building on) (?:our|the) (?:previous|last|earlier) (?:post|discussion|conversation))\b`)

// A generated first-person line can turn a writer's real background into an
// invented activity. This is a reminder to compare the whole line, not a claim
// that the line is false (or that other lines are safe).
var firstPerson = regexp.MustCompile(`(?i)(?:^|[^\pL\pN_])(?:i(?:['’](?:m|ve|d))?|we(?:['’](?:re|ve|d))?|my|our)(?:$|[^\pL\pN_])`)

func personalClaimFindings(text string) []Finding {
	var findings []Finding
	for i, line := range strings.Split(text, "\n") {
		if !firstPerson.MatchString(line) {
			continue
		}
		runes := []rune(strings.TrimSpace(line))
		if len(runes) > 240 {
			runes = append(runes[:239], '…')
		}
		findings = append(findings, Finding{ID: fmt.Sprintf("personal-claim-%d", i+1), Label: "Check personal experience", Detail: "Compare the activities, observations and opinions attributed to the writer with the original brief and evidence. This is a reminder, not a determination that the line is wrong; other lines also need review.", Severity: "suggestion", Line: i + 1, Evidence: string(runes)})
		if len(findings) == 4 {
			break
		}
	}
	return findings
}

func openingContextFinding(text string) []Finding {
	for i, line := range strings.Split(text, "\n") {
		opening := strings.TrimSpace(line)
		if opening == "" {
			continue
		}
		opening = strings.TrimLeft(opening, "#>* \t")
		match := dependentOpening.FindString(opening)
		if match == "" {
			return nil
		}
		return []Finding{{ID: fmt.Sprintf("opening-context-%d", i+1), Label: "Possible missing opening context", Detail: "A first-time reader may not know what this refers to. Name the subject or supply the necessary situation from your evidence; if it is a deliberate continuation, check the surrounding text.", Severity: "suggestion", Line: i + 1, Evidence: match}}
	}
	return nil
}
