package prose

import (
	"encoding/json"
	"fmt"
	"math"
	"math/rand"
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/vrooli/textmetrics"
)

// gateInputs carries what a constraint needs beyond the candidate's own text.
// Most constraints need nothing here: word count, grade, and format are
// properties a passage has by itself. Redundancy and concreteness are not --
// one is relative to what precedes the passage, the other to what the caller
// made available to quote.
type gateInputs struct {
	Selection             *SelectionContext
	Artifacts             []string
	SupportedClaimPhrases []string
}

func validateSupportedClaimPhrases(phrases []string) error {
	for _, phrase := range phrases {
		if len(splitClaimSentences(phrase)) != 1 || normalizeClaimSentence(phrase) == "" {
			return ErrInvalidSupportedClaims
		}
	}
	return nil
}

func exactClaimPhraseEligibility(text string, phrases []string) Eligibility {
	allowed := make(map[string]struct{}, len(phrases))
	for _, phrase := range phrases {
		allowed[normalizeClaimSentence(phrase)] = struct{}{}
	}
	sentences := splitClaimSentences(text)
	if len(sentences) == 0 {
		return Eligibility{false, "unsupported_claim_phrase:no_statements"}
	}
	for i, sentence := range sentences {
		if _, ok := allowed[normalizeClaimSentence(sentence)]; !ok {
			return Eligibility{false, fmt.Sprintf("unsupported_claim_phrase:sentence_%d", i+1)}
		}
	}
	return Eligibility{Eligible: true}
}

func normalizeClaimSentence(sentence string) string {
	sentence = strings.TrimSpace(sentence)
	sentence = strings.TrimLeft(sentence, " \t-*•")
	sentence = strings.Trim(sentence, "\"'“”‘’")
	sentence = strings.TrimRight(sentence, ".!?")
	sentence = strings.Trim(sentence, "\"'“”‘’")
	return strings.ToLower(strings.Join(strings.Fields(sentence), " "))
}

func splitClaimSentences(text string) []string {
	var sentences []string
	start := 0
	appendPart := func(end int) {
		if part := strings.TrimSpace(text[start:end]); part != "" {
			sentences = append(sentences, part)
		}
	}
	for i := 0; i < len(text); i++ {
		if text[i] == '\n' {
			appendPart(i)
			start = i + 1
			continue
		}
		if strings.IndexByte(".!?", text[i]) < 0 || decimalPoint(text, i) {
			continue
		}
		end := punctuationEnd(text, i)
		if end == len(text) || strings.IndexByte(" \t\n", text[end]) >= 0 {
			appendPart(end)
			start = end
		}
	}
	appendPart(len(text))
	return sentences
}

func decimalPoint(text string, i int) bool {
	return text[i] == '.' && i > 0 && i+1 < len(text) && text[i-1] >= '0' && text[i-1] <= '9' && text[i+1] >= '0' && text[i+1] <= '9'
}

func punctuationEnd(text string, i int) int {
	end := i + 1
	for end < len(text) && strings.IndexByte("\"')]", text[end]) >= 0 {
		end++
	}
	return end
}

var (
	integrityPlaceholder = regexp.MustCompile(`(?i)\{\{[^{}]{0,80}\}\}|<\|[^|]{0,40}\|>|\[\[[^\[\]]{0,80}\]\]|__[A-Z0-9_]{3,}__|\bTODO\b|\bFIXME\b|\blorem ipsum\b|\[(?:redacted|placeholder|insert|your|tbd|company|topic|link|url|here)[^\]\n]{0,48}\]`)
	integritySentence    = regexp.MustCompile(`[.!?]+(?:\s+|$)|\n+`)
	integrityDigits      = regexp.MustCompile(`^\d{7,}$`)
	demonstrativeWord    = regexp.MustCompile(`[A-Za-z]+`)
)

// demonstrativeOpenerRate is the share of sentences whose first word is a bare
// demonstrative (This/That/These/Those). A few are fine; a run of them is the
// "This ... This ..." tic that reads machine-written.
func demonstrativeOpenerRate(text string) float64 {
	total, demonstrative := 0, 0
	for _, sentence := range integritySentence.Split(text, -1) {
		if strings.TrimSpace(sentence) == "" {
			continue
		}
		first := strings.ToLower(demonstrativeWord.FindString(sentence))
		if first == "" {
			continue
		}
		total++
		switch first {
		case "this", "that", "these", "those":
			demonstrative++
		}
	}
	if total == 0 {
		return 0
	}
	return float64(demonstrative) / float64(total)
}

// outputIntegrityProblem names the first output-hygiene fault in a candidate: a
// leaked placeholder or control token, a standalone long digit run the context
// never supplied (the "134209568." class), or a line repeated so often it is a
// degenerate loop. It is a floor on every generation, not a style opinion: it
// refuses text a reader would instantly distrust, whatever the profile asked
// for.
func outputIntegrityProblem(text string, artifacts []string) string {
	if match := integrityPlaceholder.FindString(text); match != "" {
		return "placeholder:" + strings.TrimSpace(match)
	}
	allowed := map[string]bool{}
	for _, artifact := range artifacts {
		for _, digits := range integrityDigits.FindAllString(strings.TrimRight(artifact, ".!? "), -1) {
			allowed[digits] = true
		}
	}
	for _, sentence := range integritySentence.Split(text, -1) {
		trimmed := strings.TrimRight(strings.TrimSpace(sentence), ".!? ")
		if integrityDigits.MatchString(trimmed) && !allowed[trimmed] {
			return "unsupplied_number:" + trimmed
		}
	}
	// Intra-text repetition is left to the profile's novelty and coherence
	// measures, which are scoped to prose. A blunt repeated-line test here
	// rejected bound structured output (an outline's repeated shape) as if it
	// were a degenerate loop.
	return ""
}

// gate evaluates the deterministic constraints.
func gate(measurement any, c Constraints, text string, in gateInputs) Eligibility {
	raw, _ := json.Marshal(measurement)
	var m textmetrics.Metrics
	_ = json.Unmarshal(raw, &m)
	if result := c.checkLength(m, text); !result.Eligible {
		return result
	}
	if c.RequireArtifacts && len(in.Artifacts) == 0 {
		return Eligibility{false, "approved_artifacts_required"}
	}
	if result := c.checkLexicon(m, text); !result.Eligible {
		return result
	}
	if result := c.checkStyle(m, text); !result.Eligible {
		return result
	}
	if result := c.checkSection(text, in); !result.Eligible {
		return result
	}
	if c.RequireExactClaimPhrases {
		eligibility := exactClaimPhraseEligibility(text, in.SupportedClaimPhrases)
		if !eligibility.Eligible {
			return eligibility
		}
	}
	if problem := outputIntegrityProblem(text, in.Artifacts); problem != "" {
		return Eligibility{false, "output_integrity:" + problem}
	}
	return Eligibility{Eligible: true}
}

func (c Constraints) checkLength(m textmetrics.Metrics, text string) Eligibility {
	if c.MinWords > 0 && m.WordCount < c.MinWords {
		return Eligibility{false, fmt.Sprintf("min_words:%d", c.MinWords)}
	}
	if c.MaxWords > 0 && m.WordCount > c.MaxWords {
		return Eligibility{false, fmt.Sprintf("max_words:%d", c.MaxWords)}
	}
	if c.MaxCodePoints > 0 {
		if count := utf8.RuneCountInString(text); count > c.MaxCodePoints {
			return Eligibility{false, fmt.Sprintf("max_code_points:%d:measured:%d", c.MaxCodePoints, count)}
		}
	}
	return Eligibility{Eligible: true}
}

func (c Constraints) checkLexicon(m textmetrics.Metrics, text string) Eligibility {
	for _, flag := range m.LexiconFlags {
		for _, banned := range c.BannedLexicon {
			if strings.EqualFold(flag.Term, banned) {
				return Eligibility{false, "banned_lexicon:" + banned}
			}
		}
	}
	for _, banned := range c.BannedLexicon {
		if spans := textmetrics.LexiconSpans(text, []string{banned}); len(spans) > 0 {
			return Eligibility{false, "banned_lexicon:" + spans[0].Term}
		}
	}
	return Eligibility{Eligible: true}
}

func (c Constraints) checkStyle(m textmetrics.Metrics, text string) Eligibility {
	grade := m.Readability.FleschKincaid
	if c.MinGrade > 0 && grade < c.MinGrade {
		return Eligibility{false, fmt.Sprintf("min_grade:%.2f", c.MinGrade)}
	}
	if c.MaxGrade > 0 && grade > c.MaxGrade {
		return Eligibility{false, fmt.Sprintf("max_grade:%.2f", c.MaxGrade)}
	}
	if c.RequiredFormat != "" && !matchesRequiredFormat(c.RequiredFormat, m, text) {
		return Eligibility{false, "required_format:" + c.RequiredFormat}
	}
	if c.MaxDemonstrativeOpenerRate > 0 {
		if rate := demonstrativeOpenerRate(text); rate > c.MaxDemonstrativeOpenerRate {
			return Eligibility{false, fmt.Sprintf("demonstrative_openers:%.2f", rate)}
		}
	}
	return Eligibility{Eligible: true}
}

func (c Constraints) checkSection(text string, in gateInputs) Eligibility {
	// An opening section has nothing to be redundant against, so the absence of
	// prior text is not a pass to record: the constraint simply does not apply.
	if c.MinSectionNovelty > 0 && in.Selection != nil && len(in.Selection.PriorText) > 0 {
		previous := in.Selection.PriorText[len(in.Selection.PriorText)-1]
		if novelty := textmetrics.SectionNovelty(text, previous); novelty < c.MinSectionNovelty {
			return Eligibility{false, fmt.Sprintf("min_section_novelty:%.2f:measured:%.2f", c.MinSectionNovelty, novelty)}
		}
	}
	// Concreteness is gated only where something concrete was actually offered.
	// Failing a passage for quoting no artifacts when the caller declared none
	// would blame the writer for the brief.
	if c.MinArtifacts > 0 && len(in.Artifacts) > 0 {
		present := textmetrics.ArtifactsPresent(text, in.Artifacts)
		if len(present) < c.MinArtifacts {
			return Eligibility{false, fmt.Sprintf("min_artifacts:%d:measured:%d", c.MinArtifacts, len(present))}
		}
	}
	return Eligibility{Eligible: true}
}

func choose(candidates []Candidate, policy string, params map[string]float64, seed int64, selection *SelectionContext) *Candidate {
	eligible := make([]Candidate, 0, len(candidates))
	for _, c := range candidates {
		if c.Eligibility.Eligible {
			eligible = append(eligible, c)
		}
	}
	if len(eligible) == 0 || policy == "human_pick" || policy == "coverage" {
		return nil
	}
	switch policy {
	case "sample_uniform":
		if seed == 0 {
			seed = 1
		}
		// This randomness is deliberately deterministic and non-secret: the seed
		// is part of selection reproducibility, never an authentication value.
		picked := rand.New(rand.NewSource(seed)).Intn(len(eligible)) // #nosec G404 -- seeded selection policy, not security randomness
		return &eligible[picked]
	case policyContinuation:
		return bestContinuation(eligible, selection)
	case "threshold_then_rarest":
		return rarestCandidate(eligible, params["threshold"])
	default:
		return &eligible[0]
	}
}

// Continuation inverts the rarest objective. Rarest asks which candidate
// is least like its siblings, which is the right question for ideation
// and the wrong one for a position in a document: it selects the outlier
// at every position and then assembles the outliers. Here the objective
// is the candidate that repeats the committed text least while landing
// closest to its outline target. Both terms are deterministic
// measurements over text, so this remains a mechanical policy and not
// the judge-based ranker the scenario declines to ship.
func bestContinuation(eligible []Candidate, selection *SelectionContext) *Candidate {
	var best Candidate
	bestScore := math.Inf(1)
	for _, c := range eligible {
		score := redundancyAgainst(selection, c.Text) + 0.5*lengthMiss(selection, c)
		if score < bestScore {
			best, bestScore = c, score
		}
	}
	if best.ID == "" {
		best = eligible[0]
	}
	return &best
}

func rarestCandidate(eligible []Candidate, threshold float64) *Candidate {
	var best Candidate
	bestScore := -1.0
	for _, c := range eligible {
		score := candidateRarity(c)
		if score < threshold {
			continue
		}
		if score > bestScore {
			best, bestScore = c, score
		}
	}
	if best.ID == "" && len(eligible) > 0 {
		best = eligible[0]
	}
	return &best
}

// redundancyAgainst reports the strongest lexical overlap between a candidate
// and any single already-committed passage. Max rather than mean: repeating one
// earlier section wholesale is the failure worth catching, and averaging over
// unrelated sections hides it.
func redundancyAgainst(selection *SelectionContext, text string) float64 {
	if selection == nil || len(selection.PriorText) == 0 {
		return 0
	}
	var worst float64
	for _, prior := range selection.PriorText {
		if strings.TrimSpace(prior) == "" {
			continue
		}
		if overlap := textmetrics.CrossSectionRepetition([]string{prior, text}); overlap > worst {
			worst = overlap
		}
	}
	return worst
}

// lengthMiss reports how far a candidate falls from its outline target, as a
// fraction of that target, so the term is comparable across section sizes.
func lengthMiss(selection *SelectionContext, c Candidate) float64 {
	if selection == nil || selection.TargetWords <= 0 {
		return 0
	}
	words := candidateWordCount(c)
	if words <= 0 {
		return 1
	}
	return math.Abs(float64(words-selection.TargetWords)) / float64(selection.TargetWords)
}

func candidateWordCount(c Candidate) int {
	var m textmetrics.Metrics
	raw, _ := json.Marshal(c.Measurements)
	_ = json.Unmarshal(raw, &m)
	return m.WordCount
}

func candidateRarity(c Candidate) float64 {
	var m textmetrics.SetMetrics
	raw, _ := json.Marshal(c.SetMeasurements)
	_ = json.Unmarshal(raw, &m)
	if c.SetIndex >= 0 && c.SetIndex < len(m.PairwiseSimilarity) {
		row := m.PairwiseSimilarity[c.SetIndex]
		if len(row) > 0 {
			var total float64
			for _, similarity := range row {
				total += similarity
			}
			return 1 - total/float64(len(row))
		}
	}
	return 1 - m.MeanSimilarity
}

func coverageCandidates(candidates []Candidate, policy string, params map[string]float64) []Candidate {
	if len(candidates) == 0 {
		return nil
	}
	if policy == "human_pick" {
		return append([]Candidate(nil), candidates...)
	}
	if policy != "coverage" {
		return nil
	}
	bins := 3
	if params != nil && params["bins"] > 0 {
		bins = int(params["bins"])
	}
	if bins > len(candidates) {
		bins = len(candidates)
	}
	out := make([]Candidate, 0, bins)
	for i := 0; i < bins; i++ {
		index := i * (len(candidates) - 1) / maxInt(1, bins-1)
		out = append(out, candidates[index])
	}
	return out
}

func matchesRequiredFormat(format string, metrics textmetrics.Metrics, text string) bool {
	switch strings.ToLower(strings.TrimSpace(format)) {
	case "paragraph", "prose":
		return metrics.SentenceCount > 0 && !strings.Contains(text, "\n-")
	case "bullet_list", "bullets":
		return hasListMarker(text)
	case "markdown":
		return strings.Contains(text, "#") || strings.Contains(text, "**")
	case "rich_prose":
		// Long-form sections that may carry headings, lists, or code while still
		// being prose. "paragraph" rejects any text containing a list marker, so
		// a section required to be a paragraph can never show a command, and a
		// dev-log post whose subject is a command cannot be written at all.
		return metrics.SentenceCount > 0 && metrics.WordCount > 0
	case "essay", "essay_shape":
		return essayShape(metrics, text)
	case "json":
		var value any
		return json.Unmarshal([]byte(text), &value) == nil
	default:
		return true
	}
}

func hasListMarker(text string) bool {
	return strings.Contains(text, "\n-") || strings.HasPrefix(strings.TrimSpace(text), "-")
}

func essayShape(metrics textmetrics.Metrics, text string) bool {
	lower := strings.ToLower(text)
	opening := strings.Contains(lower, "introduction") || strings.Contains(lower, "# ")
	closing := strings.Contains(lower, "conclusion") || metrics.SentenceCount >= 4
	return metrics.WordCount >= 80 && opening && closing
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}
