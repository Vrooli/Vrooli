package attribution

import (
	"fmt"
	"strings"
)

// Lexical review compares a claim with the passage whose wording matched it.
// It surfaces only explicit, local differences (comparison order, units and
// direction words) for manual review. It never decides truth or rewrites text.
type reviewIssue struct {
	kind   string
	detail string
}

type reviewDirection struct {
	canonical string
	word      string
}

type reviewQuantity struct {
	raw        string
	base       string
	unit       string
	display    string
	start      int
	end        int
	tokenIndex int
}

type reviewPair struct {
	from          string
	to            string
	fromLabel     string
	toLabel       string
	direction     string
	directionWord string
}

type reviewFacts struct {
	quantities []reviewQuantity
	pairs      []reviewPair
	directions []reviewDirection
}

type reviewToken struct {
	text   string
	lower  string
	number bool
	start  int
	end    int
}

func reviewOrder(claimPairs, sourcePairs []reviewPair) *reviewIssue {
	if len(claimPairs) == 0 || len(sourcePairs) == 0 {
		return nil
	}
	for _, claim := range claimPairs {
		exact, reversed := findSourcePair(sourcePairs, claim)
		if exact {
			continue
		}
		if reversed != nil {
			return &reviewIssue{kind: "order", detail: fmt.Sprintf(`the draft says "%s to %s", which is the reverse order of the source's "%s to %s"`, claim.fromLabel, claim.toLabel, reversed.fromLabel, reversed.toLabel)}
		}
		if pairValuesPresent(sourcePairs, claim.from, claim.to) {
			return &reviewIssue{kind: "order", detail: fmt.Sprintf(`the draft pairs "%s" with "%s", while the source does not make that ordered comparison`, claim.fromLabel, claim.toLabel)}
		}
	}
	return nil
}

func pairValuesPresent(pairs []reviewPair, from, to string) bool {
	hasFrom, hasTo := false, false
	for _, pair := range pairs {
		if pair.from == from || pair.to == from {
			hasFrom = true
		}
		if pair.from == to || pair.to == to {
			hasTo = true
		}
	}
	return hasFrom && hasTo
}

func reviewUnits(claimQuantities, sourceQuantities []reviewQuantity) *reviewIssue {
	for i := range claimQuantities {
		claim := &claimQuantities[i]
		if claim.unit == "" {
			continue
		}
		if issue := reviewUnit(claim, sourceQuantities); issue != nil {
			return issue
		}
	}
	return nil
}

func reviewUnit(claim *reviewQuantity, sourceQuantities []reviewQuantity) *reviewIssue {
	matched, conflict := false, (*reviewQuantity)(nil)
	for i := range sourceQuantities {
		source := &sourceQuantities[i]
		if source.base != claim.base {
			continue
		}
		if source.unit == claim.unit {
			matched = true
			break
		}
		if source.unit != "" && conflict == nil {
			conflict = source
		}
	}
	if matched || conflict == nil {
		return nil
	}
	return &reviewIssue{kind: "unit", detail: fmt.Sprintf(`the draft says "%s", while the source says "%s"`, claim.display, conflict.display)}
}

func directionIssue(draft, source string) *reviewIssue {
	return &reviewIssue{kind: "direction", detail: fmt.Sprintf(`the draft says "%s", while the source says "%s"`, draft, source)}
}

func reviewPairDirections(claimPairs, sourcePairs []reviewPair) *reviewIssue {
	for _, claim := range claimPairs {
		if claim.direction == "" {
			continue
		}
		if issue := pairDirectionIssue(claim, sourcePairs); issue != nil {
			return issue
		}
	}
	return nil
}

func pairDirectionIssue(claim reviewPair, sourcePairs []reviewPair) *reviewIssue {
	considered, same := false, false
	var other reviewPair
	for _, source := range sourcePairs {
		if claim.from != source.from || claim.to != source.to || source.direction == "" {
			continue
		}
		considered = true
		if claim.direction == source.direction {
			same = true
			break
		}
		if other.direction == "" {
			other = source
		}
	}
	if !considered || same {
		return nil
	}
	return directionIssue(claim.directionWord, other.directionWord)
}

func reviewDirectionSets(claimDirs, sourceDirs []reviewDirection) *reviewIssue {
	if len(claimDirs) == 0 || len(sourceDirs) == 0 {
		return nil
	}
	sourceSet := map[string]bool{}
	for _, direction := range sourceDirs {
		sourceSet[direction.canonical] = true
	}
	for _, direction := range claimDirs {
		if sourceSet[direction.canonical] {
			return nil
		}
	}
	return directionIssue(claimDirs[0].word, sourceDirs[0].word)
}

const reviewDensityLimit = 256

func denseIssue(claim, source claimTerms) *reviewIssue {
	if len(claim.facts.quantities) <= reviewDensityLimit &&
		len(source.facts.quantities) <= reviewDensityLimit &&
		len(claim.facts.pairs) <= reviewDensityLimit &&
		len(source.facts.pairs) <= reviewDensityLimit {
		return nil
	}
	return &reviewIssue{kind: "dense", detail: "the passage compares too many figures to verify locally; review it manually"}
}

func subjectIssue(claim, source claimTerms) *reviewIssue {
	if len(claim.facts.pairs) == 0 || len(source.facts.pairs) == 0 {
		return nil
	}
	reason := strings.TrimSpace(reviewSubjects(claim.raw, source.raw))
	if reason == "" {
		return nil
	}
	return &reviewIssue{kind: "subject", detail: strings.TrimSuffix(reason, ".")}
}

func reviewLexical(claim, source claimTerms) (reviewIssue, bool) {
	if issue := denseIssue(claim, source); issue != nil {
		return *issue, true
	}
	if issue := reviewOrder(claim.facts.pairs, source.facts.pairs); issue != nil {
		return *issue, true
	}
	if issue := reviewUnits(claim.facts.quantities, source.facts.quantities); issue != nil {
		return *issue, true
	}
	if issue := reviewPairDirections(claim.facts.pairs, source.facts.pairs); issue != nil {
		return *issue, true
	}
	if issue := reviewDirectionSets(claim.facts.directions, source.facts.directions); issue != nil {
		return *issue, true
	}
	if issue := subjectIssue(claim, source); issue != nil {
		return *issue, true
	}
	return reviewIssue{}, false
}

func (issue reviewIssue) reason(ref int) string {
	place := "the matching passage"
	if ref > 0 {
		place = fmt.Sprintf("source [%d]", ref)
	}
	switch issue.kind {
	case "order":
		return fmt.Sprintf("Check the comparison order against %s: %s.", place, issue.detail)
	case "unit":
		return fmt.Sprintf("Check the unit against %s: %s.", place, issue.detail)
	case "direction":
		return fmt.Sprintf("Check the direction against %s: %s.", place, issue.detail)
	case "subject":
		return fmt.Sprintf("Check the subject against %s: %s.", place, issue.detail)
	case "dense":
		return fmt.Sprintf("Check the figures against %s: %s.", place, issue.detail)
	default:
		return fmt.Sprintf("Check wording, figures and negation against %s", place)
	}
}

func reviewContentWords(t claimTerms) map[string]bool {
	out := map[string]bool{}
	for word := range t.words {
		if strings.HasPrefix(word, "direction:") {
			continue
		}
		if _, ok := directionWords[word]; ok {
			continue
		}
		if _, ok := unitAliases[word]; ok {
			continue
		}
		out[word] = true
	}
	return out
}

// reviewsAgainst is a conservative candidate test used only to explain a
// specific conflict when the normal lexical match already failed (for example
// when the only differing word is a direction verb or a unit).
func (claim claimTerms) reviewsAgainst(source claimTerms) bool {
	if claim.negation != source.negation {
		return false
	}
	for number := range claim.numbers {
		if !source.numbers[number] {
			return false
		}
	}
	claimWords, sourceWords := reviewContentWords(claim), reviewContentWords(source)
	shared := 0
	for word := range claimWords {
		if sourceWords[word] {
			shared++
		}
	}
	if shared >= 2 {
		return true
	}
	return shared == 1 && len(claimWords) == 1 && len(sourceWords) == 1
}
