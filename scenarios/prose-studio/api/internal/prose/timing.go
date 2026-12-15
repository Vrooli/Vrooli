package prose

import (
	"fmt"
	"regexp"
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

func narrationTiming(message string, pace int) *NarrationTiming {
	words := narrationWords(message, pace)
	if words == 0 {
		return nil
	}
	loc := durationUnits.FindStringIndex(message)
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
