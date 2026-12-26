package prose

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

// GroundingFinding records whether one concrete sentence in a research-backed
// draft is attributed to a supplied source. It is a mechanical reading, not a
// truth check: it can say a sentence carries no citation and shares no wording
// with the supplied excerpts; it cannot say the sentence is false. That limit is
// the point — the scenario refuses to claim what it cannot establish.
type GroundingFinding struct {
	Text      string `json:"text"`
	Citations []int  `json:"citations,omitempty"`
	Supported bool   `json:"supported"`
	Reason    string `json:"reason,omitempty"`
}

var (
	groundingSentences = regexp.MustCompile(`[.!?]+(?:\s+|$)|\n+`)
	groundingMarker    = regexp.MustCompile(`\[(\d{1,2})\]`)
	groundingQuantity  = regexp.MustCompile(`[$€£]?\d+(?:[,.]\d+)*(?:%|[xXkKmM])?|(?i)\bper ?cent\b`)
	groundingClaim     = regexp.MustCompile(`(?i)\b(?:stud(?:y|ies)|research|report(?:ed|s)?|found|shows?|showed|proves?|proved|discover(?:ed|y|ies)|announc(?:ed|es)|releas(?:ed|es)|wins?|won|increas(?:e|es|ed|ing)|decreas(?:e|es|ed|ing)|grow(?:s|th|ing)?|grew|declin(?:e|es|ed|ing)|ris(?:e|es|ing)|rose|fall(?:s|ing)?|fell|dropp(?:ed|ing)?|according to)\b`)
	groundingTokens    = regexp.MustCompile(`[a-z0-9]+`)
)

// groundingStopWord keeps the shared-wording test on content, not glue.
var groundingStopWord = map[string]bool{
	"that": true, "this": true, "with": true, "from": true, "have": true, "has": true,
	"were": true, "was": true, "which": true, "their": true, "they": true, "when": true,
	"into": true, "than": true, "then": true, "them": true, "these": true, "those": true,
	"about": true, "would": true, "could": true, "should": true, "there": true, "where": true,
	"also": true, "more": true, "most": true, "over": true, "such": true, "some": true,
	"been": true, "being": true, "because": true, "while": true, "after": true, "before": true,
}

func distinctiveTokens(text string) map[string]bool {
	out := map[string]bool{}
	for _, token := range groundingTokens.FindAllString(strings.ToLower(text), -1) {
		if len(token) >= 4 && !groundingStopWord[token] {
			out[token] = true
		}
	}
	return out
}

// sharesWording reports whether a sentence shares at least three distinctive
// terms with one supplied excerpt. Three is deliberately strict: it favours
// flagging a paraphrase over accepting an unsupported claim. A bare [n] marker
// is not enough — a model can attach a marker to anything — so the cited passage
// itself must carry the sentence's wording.
func sharesWording(sentence, excerpt map[string]bool) bool {
	shared := 0
	for token := range sentence {
		if excerpt[token] {
			shared++
			if shared >= 3 {
				return true
			}
		}
	}
	return false
}

// GroundDraft checks each concrete sentence of a draft against the supplied
// research citations. A sentence is supported when it carries a [n] marker that
// resolves to a supplied source, or when it shares enough distinctive wording
// with a supplied excerpt. Concrete sentences with neither are flagged so a
// reader can check them before publishing.
func GroundDraft(text string, citations []ResearchCitation) []GroundingFinding {
	if len(citations) == 0 {
		return nil
	}
	excerpts := make([]map[string]bool, len(citations))
	for i, citation := range citations {
		excerpts[i] = distinctiveTokens(citation.Excerpt + " " + citation.Title)
	}
	var findings []GroundingFinding
	for _, sentence := range groundingSentences.Split(text, -1) {
		sentence = strings.TrimSpace(sentence)
		if sentence == "" {
			continue
		}
		if !groundingQuantity.MatchString(sentence) && !groundingClaim.MatchString(sentence) {
			continue
		}
		finding := GroundingFinding{Text: sentence}
		seen := map[int]bool{}
		for _, match := range groundingMarker.FindAllStringSubmatch(sentence, -1) {
			index, _ := strconv.Atoi(match[1])
			if index >= 1 && index <= len(citations) && !seen[index] {
				seen[index] = true
				finding.Citations = append(finding.Citations, index)
			}
		}
		sentenceTokens := distinctiveTokens(sentence)
		matching := map[int]bool{}
		for i := range excerpts {
			if sharesWording(sentenceTokens, excerpts[i]) {
				matching[i+1] = true
			}
		}
		switch {
		case len(finding.Citations) > 0:
			for _, index := range finding.Citations {
				if matching[index] {
					finding.Supported = true
					break
				}
			}
			if !finding.Supported {
				finding.Reason = "cited a source, but the supplied passage does not state this"
			}
		case len(matching) > 0:
			finding.Supported = true
			finding.Reason = "shares wording with a supplied source"
		default:
			finding.Reason = "no supplied source supports this concrete claim"
		}
		findings = append(findings, finding)
	}
	return findings
}

// artifactCitations turns supplied source literals into citations the grounding
// review can check against. A document does not run web research, but when the
// caller supplies the facts as artifacts the assembled text can still be
// grounded: a concrete sentence is supported only when it shares wording with a
// supplied source, exactly as for a research run.
func artifactCitations(artifacts []string) []ResearchCitation {
	out := make([]ResearchCitation, 0, len(artifacts))
	for i, artifact := range artifacts {
		out = append(out, ResearchCitation{URL: fmt.Sprintf("artifact:%d", i+1), Title: "Supplied source", Excerpt: artifact})
	}
	return out
}

// UnsupportedGroundingCount counts the flagged sentences across a draft's
// findings, so a caller can summarise without walking every finding.
func UnsupportedGroundingCount(findings []GroundingFinding) int {
	count := 0
	for _, finding := range findings {
		if !finding.Supported {
			count++
		}
	}
	return count
}
