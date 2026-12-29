package prose

import (
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"
)

// NarrationTiming is shared by guidance previews, generation and review.
// The spoken target excludes the studio's separate source credits.
type NarrationTiming struct {
	Planned   int `json:"plannedBeats,omitempty"`
	Completed int `json:"completedBeats"`
	Pace      int `json:"wordsPerMinute"`
	Target    int `json:"targetWords"`
	Min       int `json:"minWords"`
	Max       int `json:"maxWords"`
}

var minimumDuration = regexp.MustCompile(`(?i)(?:at least|minimum(?: of)?|no less than)\s*$`)
var maximumDuration = regexp.MustCompile(`(?i)(?:at most|maximum(?: of)?|no more than|up to)\s*$`)
var orLonger = regexp.MustCompile(`(?i)^\s+or (?:longer|more)\b`)
var orShorter = regexp.MustCompile(`(?i)^\s+or (?:shorter|less)\b`)
var durationRange = regexp.MustCompile(`(?i)\b([0-9]{1,4}(?:\.[0-9]+)?)\s*(?:(min|minute|sec|second)s?\s*)?(?:to|through|[-–—])\s*([0-9]{1,4}(?:\.[0-9]+)?)\s*(min|minute|sec|second)s?\b`)

func narrationTiming(message string, pace int) *NarrationTiming {
	words := narrationWords(message, pace)
	if words == 0 {
		return nil
	}
	loc := durationUnits.FindStringIndex(message)
	// Only interpret a range that contains the first duration. This keeps an
	// unrelated later range from overriding an earlier explicit duration.
	if span := durationRange.FindStringSubmatchIndex(message); span != nil && span[0] <= loc[0] && span[1] >= loc[1] {
		if timing := rangeTiming(message, span, pace); timing != nil {
			return timing
		}
	}
	before, after := message[:loc[0]], message[loc[1]:]
	timing := &NarrationTiming{Pace: pace, Target: words, Min: (9*words + 9) / 10, Max: 11 * words / 10}
	if minimumDuration.MatchString(before) || orLonger.MatchString(after) {
		timing.Min = words
	}
	if maximumDuration.MatchString(before) || orShorter.MatchString(after) {
		timing.Max = words
	}
	return timing
}

func rangeTiming(message string, span []int, pace int) *NarrationTiming {
	part := func(i int) string {
		if span[2*i] < 0 {
			return ""
		}
		return message[span[2*i]:span[2*i+1]]
	}
	lower, _ := strconv.ParseFloat(part(1), 64)
	upper, _ := strconv.ParseFloat(part(3), 64)
	lowerUnit, upperUnit := part(2), part(4)
	if lowerUnit == "" {
		lowerUnit = upperUnit
	}
	if strings.HasPrefix(strings.ToLower(lowerUnit), "sec") {
		lower /= 60
	}
	if strings.HasPrefix(strings.ToLower(upperUnit), "sec") {
		upper /= 60
	}
	if lower > 0 && lower <= upper {
		minWords := int(math.Ceil(lower * float64(pace)))
		maxWords := int(math.Floor(upper * float64(pace)))
		if minWords <= maxWords {
			return &NarrationTiming{Pace: pace, Target: (minWords + maxWords + 1) / 2, Min: minWords, Max: maxWords}
		}
	}
	return nil
}

func (n *NarrationTiming) outside(drafts []string) bool {
	if n == nil {
		return false
	}
	for _, d := range drafts {
		count := len(strings.Fields(d))
		if count < n.Min || count > n.Max {
			return true
		}
	}
	return false
}

func (n *NarrationTiming) check(drafts []string) error {
	if n.outside(drafts) {
		return fmt.Errorf("draft saved for revision: check the spoken length against the %d-word target (%d to %d). Confirm with a timed read", n.Target, n.Min, n.Max)
	}
	return nil
}
