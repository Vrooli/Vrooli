package evalrun

import "strings"

// slopPhrases is the default deterministic rubric for formulaic filler,
// sycophantic openers, and padded conclusions. It is intentionally small and
// explicit: a style claim should name what it measured, not hide behind a
// model judge. A grader value may add comma-separated phrases.
var slopPhrases = []string{
	"as an ai",
	"i hope this helps",
	"i hope that helps",
	"it's important to note",
	"it is important to note",
	"in today's fast-paced",
	"delve into",
	"navigate the complexities",
	"unlock the power",
	"game-changer",
	"let's dive in",
	"in conclusion",
	"that being said",
	"needless to say",
	"at the end of the day",
	"here's a comprehensive",
	"here is a comprehensive",
	"whether you're a",
	"look no further",
}

func customSlopPhrases(value string) []string {
	if strings.TrimSpace(value) == "" {
		return nil
	}
	parts := strings.Split(value, ",")
	out := make([]string, 0, len(parts))
	for _, part := range parts {
		trimmed := strings.ToLower(strings.TrimSpace(part))
		if trimmed != "" {
			out = append(out, trimmed)
		}
	}
	return out
}

// slopMatch reports whether output contains a configured filler phrase and
// which phrase matched.
func slopMatch(output, value string) (bool, string) {
	lower := strings.ToLower(output)
	for _, phrase := range append(append([]string(nil), slopPhrases...), customSlopPhrases(value)...) {
		if strings.Contains(lower, phrase) {
			return true, phrase
		}
	}
	return false, ""
}
