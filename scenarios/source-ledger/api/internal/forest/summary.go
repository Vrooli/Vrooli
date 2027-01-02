package forest

import (
	"encoding/json"
	"fmt"
	"io"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

const (
	maxSummaryResponseBytes = 8 << 10
	maxSummaryClaims        = 6
	maxSummaryClaimRunes    = 300
	maxExcerptRunes         = 600
)

type summaryClaim struct {
	Text      string   `json:"text"`
	Citations []string `json:"citations"`
}

type summaryResponse struct {
	Claims []summaryClaim `json:"claims"`
}

// orderSummaryInputs agrees with the prompt's A/B labels. Use the ID as a
// stable tie-breaker for simultaneous appends.
func orderSummaryInputs(a, b Candidate) [2]Candidate {
	if b.CreatedAt.Before(a.CreatedAt) || (b.CreatedAt.Equal(a.CreatedAt) && b.ID < a.ID) {
		return [2]Candidate{b, a}
	}
	return [2]Candidate{a, b}
}

func renderSummary(output string, inputs [2]Candidate) string {
	ordered := orderSummaryInputs(inputs[0], inputs[1])
	if rendered, ok := renderCitedClaims(output, ordered); ok {
		return rendered
	}
	// Successful inference may still return unusable prose. Preserve literal
	// evidence from both inputs without serving any unvalidated model text.
	return fmt.Sprintf("[source %s] Excerpt %s\n[source %s] Excerpt %s",
		ordered[0].ID, strconv.Quote(boundedSourceExcerpt(ordered[0].Body)),
		ordered[1].ID, strconv.Quote(boundedSourceExcerpt(ordered[1].Body)))
}

func renderCitedClaims(output string, ordered [2]Candidate) (string, bool) {
	if len(output) > maxSummaryResponseBytes || !utf8.ValidString(output) {
		return "", false
	}
	var response summaryResponse
	decoder := json.NewDecoder(strings.NewReader(output))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&response); err != nil || len(response.Claims) < 2 || len(response.Claims) > maxSummaryClaims {
		return "", false
	}
	var extra json.RawMessage
	if decoder.Decode(&extra) != io.EOF {
		return "", false
	}

	var distinctEvidence [2]bool
	var rendered strings.Builder
	for _, claim := range response.Claims {
		claim.Text = strings.TrimSpace(claim.Text)
		if claim.Text == "" || utf8.RuneCountInString(claim.Text) > maxSummaryClaimRunes ||
			strings.ContainsFunc(claim.Text, invalidClaimRune) || len(claim.Citations) < 1 || len(claim.Citations) > 2 {
			return "", false
		}
		var cited [2]bool
		for _, citation := range claim.Citations {
			if citation != "A" && citation != "B" {
				return "", false
			}
			index := int(citation[0] - 'A')
			if cited[index] {
				return "", false
			}
			cited[index] = true
			if len(claim.Citations) == 1 {
				distinctEvidence[index] = true
			}
		}
		if rendered.Len() > 0 {
			rendered.WriteByte('\n')
		}
		for index, input := range ordered {
			if cited[index] {
				fmt.Fprintf(&rendered, "[source %s] ", input.ID)
			}
		}
		rendered.WriteString(claim.Text)
	}
	// Each input needs its own attributable claim. A joint synthesis alone
	// could otherwise hide one side of a disagreement.
	if !distinctEvidence[0] || !distinctEvidence[1] {
		return "", false
	}
	return rendered.String(), true
}

func invalidClaimRune(r rune) bool {
	// The renderer owns citation markers and line boundaries.
	return r == '[' || r == ']' || r == '\u2028' || r == '\u2029' ||
		unicode.IsControl(r) || unicode.Is(unicode.Bidi_Control, r)
}

func boundedSourceExcerpt(text string) string {
	text = strings.TrimSpace(strings.ToValidUTF8(text, "�"))
	runes := []rune(text)
	if len(runes) <= maxExcerptRunes {
		return text
	}
	const omission = " […] "
	head := (maxExcerptRunes - utf8.RuneCountInString(omission)) / 2
	tail := maxExcerptRunes - utf8.RuneCountInString(omission) - head
	return string(runes[:head]) + omission + string(runes[len(runes)-tail:])
}
