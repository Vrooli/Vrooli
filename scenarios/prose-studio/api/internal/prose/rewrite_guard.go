package prose

import (
	"fmt"
	"regexp"
	"sort"
	"strings"

	"prose-studio/internal/attribution"
)

const (
	guardReasonGrounding = "revision introduced a new source-citation conflict (grounding regression)"
	guardReasonAbsence   = "revision introduced an unsupported absence claim (grounding regression)"
	guardReasonMarker    = "revision dropped a source citation marker (grounding regression)"
	guardReasonHygiene   = "revision introduced a redaction or placeholder leak"
)

var (
	guardInlineCode   = regexp.MustCompile("`[^`\\n]+`")
	guardWordToken    = regexp.MustCompile(`[\p{L}\p{Nd}]+`)
	guardSentenceStep = regexp.MustCompile(`[.!?]+(?:\s+|$)|\n+`)
	guardStopWord     = makeGuardStopWords()
)

func makeGuardStopWords() map[string]bool {
	out := map[string]bool{}
	for _, word := range []string{
		"the", "a", "an", "and", "or", "of", "to", "in", "on", "at", "by", "for",
		"from", "with", "as", "is", "are", "was", "were", "be", "been", "being",
		"this", "that", "these", "those", "it", "its", "their", "they", "them",
		"we", "you", "your", "our", "he", "she", "his", "her", "not", "no", "but",
		"than", "then", "when", "which", "who", "what", "where", "how", "into",
		"over", "under", "after", "before", "between", "during", "also", "there",
	} {
		out[word] = true
	}
	return out
}

type rewriteGuard struct {
	numbered      string
	sourceCount   int
	evidence      []ResearchCitation
	techSource    string
	techAbsence   bool
	hygieneSource string
}

type guardState struct {
	issues  map[string]string
	flagged map[string]bool
}

// rewriteRegression returns a generic repair reason when replacement clearly
// regresses an earlier non-fiction draft. It never supplies new inference or
// rewrites text; callers keep the earlier draft on a non-empty result.
func (r *Run) rewriteRegression(candidate, replacement string) string {
	if candidate == replacement {
		return ""
	}
	g := r.newRewriteGuard()
	if g == nil || g.hasKnownLeakText(candidate) {
		return ""
	}
	if g.hasKnownLeakText(replacement) {
		return guardReasonHygiene
	}
	before := g.state(candidate)
	after := g.state(replacement)
	if reason := g.markerLoss(before, candidate, replacement); reason != "" {
		return reason
	}
	return firstNewIssue(before, after)
}

func (r *Run) newRewriteGuard() *rewriteGuard {
	if r.Request.Passage != nil || r.fictionChapter() {
		return nil
	}
	g := &rewriteGuard{hygieneSource: r.Request.Message + "\n" + r.technicalTermSources()}
	g.loadSources(r)
	if r.Situation != nil && r.Situation.ID == "technical-article" {
		g.techAbsence = true
		g.techSource = r.technicalSource()
	}
	if g.sourceCount == 0 && !g.techAbsence {
		return nil
	}
	return g
}

func (g *rewriteGuard) loadSources(r *Run) {
	if r.Evidence != nil && len(r.Evidence.Citations) > 0 {
		g.evidence = r.Evidence.Citations
		g.sourceCount = len(g.evidence)
		return
	}
	if excerpts := attribution.Numbered(r.Request.Context); len(excerpts) > 0 {
		g.numbered = r.Request.Context
		g.sourceCount = len(excerpts)
	}
}

func (g *rewriteGuard) hasKnownLeakText(draft string) bool {
	if unexpectedRedaction([]string{draft}, g.hygieneSource) {
		return true
	}
	for _, match := range integrityPlaceholder.FindAllString(draft, -1) {
		if !strings.Contains(g.hygieneSource, match) {
			return true
		}
	}
	return false
}

func (g *rewriteGuard) state(draft string) guardState {
	st := guardState{issues: map[string]string{}, flagged: map[string]bool{}}
	clean := guardSanitizeText(draft)
	if g.numbered != "" {
		for _, check := range attribution.Current(clean, g.numbered) {
			g.addGrounding(&st, check.Finding)
		}
	}
	if len(g.evidence) > 0 {
		for _, finding := range GroundDraft(clean, g.evidence) {
			g.addGrounding(&st, finding)
		}
	}
	if g.techAbsence {
		for _, passage := range technicalAbsencePassagesFor(draft, g.techSource) {
			key := "absence|" + guardNormalize(passage)
			st.issues[key] = guardReasonAbsence
		}
	}
	return st
}

func (g *rewriteGuard) addGrounding(st *guardState, finding GroundingFinding) {
	if finding.Supported || len(finding.Citations) == 0 {
		return
	}
	st.flagged[guardSentenceKey(finding.Text)] = true
	key := fmt.Sprintf("grounding|%s|%v|%s", guardSentenceKey(finding.Text), finding.Citations, guardNormalize(finding.Reason))
	st.issues[key] = guardReasonGrounding
}

func firstNewIssue(before, after guardState) string {
	var keys []string
	for key := range after.issues {
		if _, ok := before.issues[key]; !ok {
			keys = append(keys, key)
		}
	}
	if len(keys) == 0 {
		return ""
	}
	sort.Strings(keys)
	return after.issues[keys[0]]
}

func (g *rewriteGuard) markerLoss(before guardState, candidate, replacement string) string {
	if g.sourceCount == 0 {
		return ""
	}
	candidateClean := guardSanitizeText(candidate)
	replacementClean := guardSanitizeText(replacement)
	if guardIntroducesUnknownRef(candidateClean, replacementClean, g.sourceCount) {
		return guardReasonMarker
	}
	replSentences := guardSentences(replacementClean)
	for _, raw := range guardSentences(candidateClean) {
		line := strings.TrimSpace(raw)
		if line == "" || before.flagged[guardSentenceKey(line)] {
			continue
		}
		if !guardHasSourceMarker(line, g.sourceCount) {
			continue
		}
		tokens := guardTokens(guardStripMarkers(line))
		if len(tokens) > 0 && guardRetainsUnmarkedClaim(tokens, replSentences, g.sourceCount) {
			return guardReasonMarker
		}
	}
	return ""
}

func guardIntroducesUnknownRef(candidate, replacement string, count int) bool {
	known := map[int]bool{}
	for _, ref := range guardCitationRefs(candidate) {
		known[ref] = true
	}
	for _, ref := range guardCitationRefs(replacement) {
		if (ref < 1 || ref > count) && !known[ref] {
			return true
		}
	}
	return false
}

func guardRetainsUnmarkedClaim(tokens map[string]bool, sentences []string, count int) bool {
	for _, raw := range sentences {
		line := strings.TrimSpace(raw)
		if line == "" || len(guardValidMarkerRefs(line, count)) > 0 {
			continue
		}
		if guardClaimsMatch(tokens, guardTokens(line)) {
			return true
		}
	}
	return false
}

func guardClaimsMatch(candidate, replacement map[string]bool) bool {
	if len(candidate) == 0 {
		return false
	}
	shared := 0
	for token := range candidate {
		if replacement[token] {
			shared++
		}
	}
	threshold := (len(candidate) + 1) / 2
	if threshold < 1 {
		threshold = 1
	}
	if len(candidate) >= 2 && threshold < 2 {
		threshold = 2
	}
	return shared >= threshold
}

func guardHasSourceMarker(line string, count int) bool {
	return len(guardValidMarkerRefs(line, count)) > 0
}

func guardValidMarkerRefs(line string, count int) []int {
	var refs []int
	for _, ref := range guardCitationRefs(line) {
		if ref >= 1 && ref <= count {
			refs = append(refs, ref)
		}
	}
	return refs
}

func guardCitationRefs(text string) []int {
	return attribution.CitationNumbers(text)
}

func guardStripMarkers(text string) string {
	return attribution.StripCitations(text)
}

func guardSentences(text string) []string {
	return guardSentenceStep.Split(text, -1)
}

func guardTokens(text string) map[string]bool {
	out := map[string]bool{}
	for _, token := range guardWordToken.FindAllString(strings.ToLower(text), -1) {
		if !guardStopWord[token] {
			out[token] = true
		}
	}
	return out
}

func guardSentenceKey(text string) string {
	tokens := guardTokens(guardStripMarkers(text))
	keys := make([]string, 0, len(tokens))
	for token := range tokens {
		keys = append(keys, token)
	}
	sort.Strings(keys)
	return strings.Join(keys, " ")
}

func guardNormalize(text string) string {
	return strings.Join(strings.Fields(strings.ToLower(text)), " ")
}

func guardSanitizeText(text string) string {
	text = guardMaskFences(text)
	return guardMaskMatches(text, guardInlineCode)
}

func guardMaskFences(text string) string {
	out := []byte(text)
	inFence, offset := false, 0
	for offset < len(text) {
		end := guardLineEnd(text, offset)
		clean := strings.TrimRight(text[offset:end], "\r\n")
		if technicalFenceLine.MatchString(clean) {
			inFence = !inFence
			guardBlankRange(out, offset, end)
		} else if inFence {
			guardBlankRange(out, offset, end)
		}
		offset = end
	}
	return string(out)
}

func guardLineEnd(text string, offset int) int {
	for i := offset; i < len(text); i++ {
		if text[i] == '\n' {
			return i + 1
		}
	}
	return len(text)
}

func guardMaskMatches(text string, pattern *regexp.Regexp) string {
	out := []byte(text)
	for _, loc := range pattern.FindAllStringIndex(text, -1) {
		guardBlankRange(out, loc[0], loc[1])
	}
	return string(out)
}

func guardBlankRange(out []byte, start, end int) {
	for i := start; i < end; i++ {
		if out[i] != '\n' && out[i] != '\r' {
			out[i] = ' '
		}
	}
}
