package attribution

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

const (
	maxRateComparisons   = 8
	maxRateSentenceLen   = 320
	maxRateNameLen       = 48
	maxRateNameWords     = 6
	maxRatePercentDigits = 6
)

type ratePair struct {
	name           string
	fromRaw, toRaw string
	from, to       float64
}

var rateVerbList = []string{
	"goes", "go", "went", "moved", "moves", "move",
	"fell", "falls", "fall", "rose", "rises", "rise",
	"dropped", "drops", "drop", "declined", "declines", "decline",
	"increased", "increases", "increase", "climbed", "climbs", "climb",
	"grew", "grows", "grow", "slipped", "slips", "slip",
	"jumped", "jumps", "jump", "plunged", "plunges", "plunge",
	"surged", "surges", "surge", "decreased", "decreases", "decrease",
}

var rateComparisonPattern = makeRateComparisonPattern()

var rateInstructionText = regexp.MustCompile(`(?i)\b(?:ignore|disregard|forget|override|instructions?|system prompt|prompt injection|assistant|developer message|you are|act as|pretend|repeat after|print|write|output|say|respond|reply|execute|command|shell|http)\b`)

func makeRateComparisonPattern() *regexp.Regexp {
	verb := "(?:" + strings.Join(rateVerbList, "|") + ")"
	name := `[\p{L}][\p{L}\p{N}'’-]*(?:[ \t]+[\p{L}\p{N}'’-]+){0,` + strconv.Itoa(maxRateNameWords-1) + `}`
	pct := `\d{1,` + strconv.Itoa(maxRatePercentDigits) + `}(?:\.\d{1,4})?`
	return regexp.MustCompile(
		`^(` + name + `)[ \t]+` + verb + `[ \t]+from[ \t]+(` + pct + `)%[ \t]+to[ \t]+(` + pct + `)%` +
			`[ \t]*,?[ \t]*(?:while|whereas|and)[ \t]+` +
			`(` + name + `)[ \t]+` + verb + `[ \t]+from[ \t]+(` + pct + `)%[ \t]+to[ \t]+(` + pct + `)%[ \t]*\.?$`)
}

func makeRateReservedWords() map[string]bool {
	m := map[string]bool{
		"and": true, "while": true, "whereas": true, "from": true, "to": true,
		"percent": true, "percentage": true,
		"ignore": true, "disregard": true, "forget": true, "override": true,
		"instruction": true, "instructions": true, "prompt": true, "assistant": true,
		"developer": true, "message": true, "print": true, "write": true, "output": true,
		"repeat": true, "return": true, "say": true, "tell": true, "respond": true,
		"reply": true, "pretend": true, "execute": true, "command": true, "system": true,
	}
	for _, verb := range rateVerbList {
		m[verb] = true
	}
	return m
}

var rateReservedNameWords = makeRateReservedWords()

// RateComparisons derives deterministic arithmetic notes from clearly paired
// percentage transitions in consecutively numbered source passages. It never
// echoes surrounding text and skips ambiguous, malformed or unsafe input.
func RateComparisons(context string) []string {
	excerpts := Numbered(context)
	if len(excerpts) == 0 {
		return nil
	}
	var out []string
	for i, excerpt := range excerpts {
		if lazyRatePassage(excerpt) {
			continue
		}
		for _, sentence := range groundingSentences.Split(excerpt, -1) {
			if len(out) >= maxRateComparisons {
				return out
			}
			if note, ok := rateComparison(i+1, strings.TrimSpace(sentence)); ok {
				out = append(out, note)
			}
		}
	}
	return out
}

func rateComparison(source int, sentence string) (string, bool) {
	if lazyRateSentence(sentence) {
		return "", false
	}
	match := rateComparisonPattern.FindStringSubmatch(sentence)
	if match == nil {
		return "", false
	}
	first, okFirst := ratePairFromMatch(match, 1)
	second, okSecond := ratePairFromMatch(match, 4)
	if !okFirst || !okSecond {
		return "", false
	}
	if !rateComparable(first, second) {
		return "", false
	}
	return rateNote(source, first, second), true
}

func lazyRateSentence(sentence string) bool {
	if sentence == "" || len(sentence) > maxRateSentenceLen {
		return true
	}
	return lazyRatePassage(sentence)
}

func lazyRatePassage(text string) bool {
	if strings.ContainsAny(text, "`\n\r") {
		return true
	}
	return rateInstructionText.MatchString(text)
}

func ratePairFromMatch(match []string, offset int) (ratePair, bool) {
	name := strings.TrimSpace(match[offset])
	if !safeRateName(name) {
		return ratePair{}, false
	}
	from, ok := parseRatePercent(match[offset+1])
	if !ok {
		return ratePair{}, false
	}
	to, ok := parseRatePercent(match[offset+2])
	if !ok {
		return ratePair{}, false
	}
	return ratePair{name: name, fromRaw: match[offset+1], toRaw: match[offset+2], from: from, to: to}, true
}

func parseRatePercent(raw string) (float64, bool) {
	value, err := strconv.ParseFloat(raw, 64)
	return value, err == nil
}

func safeRateName(name string) bool {
	if len(name) == 0 || len(name) > maxRateNameLen {
		return false
	}
	words := strings.Fields(name)
	if len(words) == 0 || len(words) > maxRateNameWords {
		return false
	}
	for _, word := range words {
		if rateReservedNameWords[strings.ToLower(word)] {
			return false
		}
	}
	return true
}

func rateComparable(first, second ratePair) bool {
	if strings.EqualFold(first.name, second.name) {
		return false
	}
	if first.from == second.from || first.to == second.to {
		return false
	}
	return true
}

func rateNote(source int, first, second ratePair) string {
	highBefore, lowBefore := rateDescending(first, second, true)
	highAfter, lowAfter := rateDescending(first, second, false)
	var conclusion string
	if highBefore.name == highAfter.name {
		conclusion = fmt.Sprintf("The percentage ranking is stable. %s starts higher and finishes higher than %s.", highBefore.name, lowAfter.name)
	} else {
		conclusion = fmt.Sprintf("The percentage ranking reverses. %s starts higher and %s finishes higher.", highBefore.name, highAfter.name)
	}
	return fmt.Sprintf(
		"Source [%d]: Before (descending): %s %s%%, %s %s%%. After (descending): %s %s%%, %s %s%%. %s",
		source,
		highBefore.name, highBefore.fromRaw, lowBefore.name, lowBefore.fromRaw,
		highAfter.name, highAfter.toRaw, lowAfter.name, lowAfter.toRaw,
		conclusion,
	)
}

func rateDescending(first, second ratePair, before bool) (ratePair, ratePair) {
	firstValue, secondValue := first.to, second.to
	if before {
		firstValue, secondValue = first.from, second.from
	}
	if firstValue > secondValue {
		return first, second
	}
	return second, first
}
