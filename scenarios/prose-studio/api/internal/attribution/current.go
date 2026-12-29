package attribution

import (
	"regexp"
	"strings"
	"unicode/utf16"
)

var suppliedLine = regexp.MustCompile(`(?m)^[ \t]*\[\d+\]`)

// Check is anchored in the exact text sent by the browser. Offsets count
// UTF-16 code units so identical sentences remain independently editable.
type Check struct {
	Finding
	Offset int `json:"offset"`
}

// Current checks explicit references against the working brief. A writer may
// have changed either side since generation. Never reuse an earlier verdict.
func Current(text, source string) []Check {
	if !groundingMarker.MatchString(text) && !nullResult.MatchString(text) {
		return nil
	}
	lines := passages(Numbered(source))
	numbered := suppliedLine.MatchString(source)
	var out []Check
	start, offset, skip := 0, 0, 0
	for _, sentence := range groundingSentences.Split(text, -1) {
		line := strings.TrimSpace(sentence)
		if line == "" {
			continue
		}
		pos := start + skip + strings.Index(text[start+skip:], line)
		for _, r := range text[start:pos] {
			offset += utf16.RuneLen(r)
		}
		start, skip = pos, len(line)
		if f := checkLine(line, lines, numbered); f.Reason != "" && !f.Supported {
			out = append(out, Check{Finding: f, Offset: offset})
		}
	}
	return out
}

func checkLine(sentence string, lines [][]claimTerms, numbered bool) Finding {
	if weakInference(sentence) {
		return Finding{Text: sentence, Reason: inferenceReason}
	}
	if !numbered || !groundingMarker.MatchString(sentence) {
		return Finding{}
	}
	if len(lines) == 0 {
		return Finding{Text: sentence, Reason: "Number the source passages consecutively from [1], one per line"}
	}
	return groundClaim(sentence, lines)
}
