// Package attribution compares claims with locally supplied excerpts.
package attribution

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

// Finding compares one sentence to the supplied passages.
// Supported is a compatibility field for a lexical match only.
type Finding struct {
	Text      string `json:"text"`
	Citations []int  `json:"citations,omitempty"`
	Supported bool   `json:"supported"`
	Reason    string `json:"reason,omitempty"`
}

var (
	groundingSentences = regexp.MustCompile(`[.!?]+(?:\s+|$)|\n+`)
	groundingQuantity  = regexp.MustCompile(`[+−-]?[$€£¥]?\p{Nd}+(?:[,.٫٬]\p{Nd}+)*(?:[%٪％]|[xXkKmM])?|(?i)\bper ?cent\b`)
	groundingClaim     = regexp.MustCompile(`(?i)\b(?:stud(?:y|ies)|research|report(?:ed|s)?|found|shows?|showed|proves?|proved|discover(?:ed|y|ies)|announc(?:ed|es)|releas(?:ed|es)|wins?|won|increas(?:e|es|ed|ing)|decreas(?:e|es|ed|ing)|grow(?:s|th|ing)?|grew|declin(?:e|es|ed|ing)|ris(?:e|es|ing)|rose|fall(?:s|ing)?|fell|dropp(?:ed|ing)?|according to|correlation|observed|findings?|results?|significant)\b`)
	groundingTokens    = regexp.MustCompile(`[\p{L}\p{Nd}]+`)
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
		if direction, ok := directionWords[token]; ok {
			out["direction:"+direction] = true
		}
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

// GroundDraft locates passages for manual review. A lexical match is never
// an endorsement of a claim. Keep quantities and negation in the same source
// sentence as the matching words, and check every explicit reference.
func GroundDraft(text string, citations []string) []Finding {
	if len(citations) == 0 {
		return nil
	}
	sources := passages(citations)
	var findings []Finding
	for _, line := range groundingSentences.Split(text, -1) {
		line = strings.TrimSpace(line)
		if line == "" || (!groundingQuantity.MatchString(line) && !groundingClaim.MatchString(line) && !nullResult.MatchString(line)) {
			continue
		}
		findings = append(findings, groundClaim(line, sources))
	}
	return findings
}

type claimTerms struct {
	raw      string
	words    map[string]bool
	numbers  map[string]bool
	negation string
	facts    reviewFacts
}

var groundingNegation = regexp.MustCompile("(?i)\\b(?:not|never|no|without|lack(?:ed|s)?|neither|cannot|[a-z]+n['’]t)\\b")

func terms(text string) claimTerms {
	text = StripCitations(text)
	t := claimTerms{raw: strings.TrimSpace(text), words: distinctiveTokens(text), numbers: map[string]bool{}, negation: strings.ToLower(groundingNegation.FindString(text)), facts: parseReviewFacts(text)}
	for _, v := range groundingQuantity.FindAllString(text, -1) {
		t.numbers[normalizeSymbols(v)] = true
	}
	return t
}

func (claim claimTerms) matches(source claimTerms) bool {
	if claim.negation != source.negation || !sharesWording(claim.words, source.words) {
		return false
	}
	for n := range claim.numbers {
		if !source.numbers[n] {
			return false
		}
	}
	return true
}
func (claim claimTerms) matchesAny(lines []claimTerms) bool {
	for _, line := range lines {
		if claim.matches(line) {
			return true
		}
	}
	return false
}

// Flag an inference for review even when it repeats the source verbatim.
var nullResult = regexp.MustCompile(`(?i)\b(?:no (?:statistically )?significant difference|(?:not (?:statistically )?significant|non[- ]?significant)|fail(?:ed|s)? to reject)\b`)
var deniedInference = regexp.MustCompile(`(?i)\b(?:cannot|not|never|can[’']t|doesn[’']t) (?:alone )?(?:suggest|mean|confirm|prove|establish|demonstrate|imply)\b`)
var positiveInference = regexp.MustCompile(`(?i)\b(?:suggests?|means?|confirms?|proves?|establish(?:es)?|demonstrates?|implies|therefore|hence)\b.*\b(?:equivalen(?:ce|t)|equal(?:ly)?|same|enough|adequate|sufficient|interchangeable|no effect)\b`)

const inferenceReason = "Check the inference. A nonsignificant difference alone cannot establish equivalence or adequate performance. Look for a prespecified margin and an interval."

func weakInference(sentence string) bool {
	return nullResult.MatchString(sentence) && positiveInference.MatchString(deniedInference.ReplaceAllString(sentence, ""))
}

type refReview int

const (
	refNoMatch refReview = iota
	refClean
	refConflict
)

func reviewLines(claim claimTerms, lines []claimTerms, ref int) (refReview, string) {
	matched, clean, conflict := false, false, ""
	for _, line := range lines {
		if !claim.matches(line) {
			continue
		}
		matched = true
		if issue, ok := reviewLexical(claim, line); ok {
			if conflict == "" {
				conflict = issue.reason(ref)
			}
		} else {
			clean = true
		}
	}
	if matched {
		if clean {
			return refClean, ""
		}
		return refConflict, conflict
	}
	return reviewCandidateLines(claim, lines, ref)
}

func reviewCandidateLines(claim claimTerms, lines []claimTerms, ref int) (refReview, string) {
	candidate, clean, conflict := false, false, ""
	for _, line := range lines {
		if !claim.reviewsAgainst(line) {
			continue
		}
		candidate = true
		if issue, ok := reviewLexical(claim, line); ok {
			if conflict == "" {
				conflict = issue.reason(ref)
			}
		} else {
			clean = true
		}
	}
	if !candidate || clean {
		return refNoMatch, ""
	}
	return refConflict, conflict
}

func groundClaim(sentence string, sources [][]claimTerms) Finding {
	refs, reason := citedSources(sentence, len(sources))
	finding := Finding{Text: sentence, Citations: refs}
	if reason != "" {
		finding.Reason = reason
		return finding
	}
	if weakInference(sentence) {
		finding.Reason = inferenceReason
		return finding
	}
	claim := terms(sentence)
	if len(refs) == 0 {
		clean, conflict := groundWithoutRefs(claim, sources)
		if clean {
			finding.Supported = true
			finding.Reason = "shares wording with a supplied source"
			return finding
		}
		if conflict != "" {
			finding.Reason = conflict
			return finding
		}
		finding.Reason = "No matching passage found in the supplied excerpts"
		return finding
	}
	groundWithRefs(claim, sources, refs, &finding)
	return finding
}

func groundWithoutRefs(claim claimTerms, sources [][]claimTerms) (bool, string) {
	conflict := ""
	for _, lines := range sources {
		status, reason := reviewLines(claim, lines, 0)
		if status == refClean {
			return true, ""
		}
		if status == refConflict && conflict == "" {
			conflict = reason
		}
	}
	return false, conflict
}

func groundWithRefs(claim claimTerms, sources [][]claimTerms, refs []int, finding *Finding) {
	for _, i := range refs {
		status, reason := reviewLines(claim, sources[i-1], i)
		switch status {
		case refClean:
			continue
		case refConflict:
			finding.Reason = reason
			return
		default:
			finding.Reason = fmt.Sprintf("Check wording, figures and negation against source [%d]", i)
			return
		}
	}
	finding.Supported = true
}

// Numbered passages in an essay brief can be compared locally. Never promote
// a writer's context into the research ledger or assign a retrieval receipt.
var suppliedPassage = regexp.MustCompile(`^\[([0-9]+)\][ \t]+(.+)$`)
var sourceAddress = regexp.MustCompile(`https?://[^\s<>]+`)

// Numbered returns excerpts in citation order. A gap or duplicate would
// reassign later citations, so reject the entire list in that case.
func Numbered(context string) []string {
	var refs []string
	for _, line := range strings.Split(context, "\n") {
		match := suppliedPassage.FindStringSubmatch(strings.TrimSpace(line))
		if match == nil {
			continue
		}
		if len(refs) >= 64 || match[1] != strconv.Itoa(len(refs)+1) {
			return nil
		}
		excerpt := strings.TrimSpace(sourceAddress.ReplaceAllString(match[2], ""))
		refs = append(refs, excerpt)
	}
	return refs
}

func passages(citations []string) [][]claimTerms {
	sources := make([][]claimTerms, len(citations))
	for i, c := range citations {
		for _, line := range groundingSentences.Split(c, -1) {
			if strings.TrimSpace(line) != "" {
				sources[i] = append(sources[i], terms(line))
			}
		}
	}
	return sources
}
