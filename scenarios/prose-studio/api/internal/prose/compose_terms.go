package prose

import (
	"regexp"
	"strings"
	"unicode"
)

var (
	termWord      = regexp.MustCompile(`[A-Za-z0-9]+(?:[.'’+#_/-][A-Za-z0-9]+)*`)
	termUnitToken = regexp.MustCompile(`^\d+[a-z]{1,2}$`)
)

type termToken struct {
	raw, norm string
	start     int
	end       int
}

// requiredTechnicalTerms extracts technical terms that the brief explicitly
// asks for and the supplied sources support, such as product terms with
// internal capitals, acronyms, versions or mixed casing. It derives the terms
// from the request and source overlap instead of a case-specific vocabulary so
// the check stays faithful to new briefs and evidence.
func (r *Run) requiredTechnicalTerms() []string {
	brief := tokenizeTermWords(r.Request.Message)
	if len(brief) == 0 {
		return nil
	}
	source := tokenizeTermWords(r.technicalTermSources())
	if len(source) == 0 {
		return nil
	}
	collector := termCollector{seen: map[string]bool{}}
	sourceNorms := termTokenNorms(source)
	collector.addSingleTokenTerms(r.Request.Message, brief, sourceNorms)
	collector.addTitleCaseTerms(r.Request.Message, brief, sourceNorms)
	return collector.out
}

type termCollector struct {
	out  []string
	seen map[string]bool
}

func (c *termCollector) add(tokens []termToken) {
	if len(tokens) == 0 {
		return
	}
	display := make([]string, 0, len(tokens))
	norms := make([]string, 0, len(tokens))
	for _, token := range tokens {
		display = append(display, cleanTermDisplay(token.raw))
		norms = append(norms, token.norm)
	}
	text := strings.Join(display, " ")
	key := strings.ToLower(strings.Join(norms, " "))
	if text == "" || c.seen[key] {
		return
	}
	c.seen[key] = true
	c.out = append(c.out, text)
}

func (c *termCollector) addSingleTokenTerms(text string, brief []termToken, sourceNorms []string) {
	for i, token := range brief {
		if !isTechnicalTermToken(token.raw) || !containsTermSequence(sourceNorms, []string{token.norm}) {
			continue
		}
		// Extend a technical term with following content words only when the
		// exact phrase also appears in the source and no punctuation separates
		// the words. This preserves qualifiers like "OAuth consent" without
		// requiring unrelated sentence text. Digit-led tokens stay single so a
		// standard such as "2FA" does not absorb the following verb.
		if strings.ContainsAny(token.raw, "0123456789") {
			c.add([]termToken{token})
			continue
		}
		c.add(extendSingleTokenTerm(text, brief, i, sourceNorms))
	}
}

func extendSingleTokenTerm(text string, brief []termToken, i int, sourceNorms []string) []termToken {
	best := []termToken{brief[i]}
	for j := i + 1; j < len(brief) && len(best) < 4; j++ {
		if !onlyTermGap(text, brief[j-1], brief[j]) {
			break
		}
		if termStopWord[brief[j].norm] || !isTermContinuation(brief[j].raw) {
			break
		}
		candidate := append(append([]termToken{}, best...), brief[j])
		if !containsTermSequence(sourceNorms, termTokenNorms(candidate)) {
			break
		}
		best = candidate
	}
	return best
}

func (c *termCollector) addTitleCaseTerms(text string, brief []termToken, sourceNorms []string) {
	for i := 0; i+1 < len(brief); i++ {
		if !isTitleCaseTerm(brief[i].raw) || !isTitleCaseTerm(brief[i+1].raw) || !onlyTermGap(text, brief[i], brief[i+1]) {
			continue
		}
		best := []termToken{brief[i], brief[i+1]}
		if !containsTermSequence(sourceNorms, termTokenNorms(best)) {
			continue
		}
		c.add(extendTitleCaseTerm(text, brief, best, i+2, sourceNorms))
	}
}

func extendTitleCaseTerm(text string, brief, best []termToken, start int, sourceNorms []string) []termToken {
	for j := start; j < len(brief) && len(best) < 4; j++ {
		if !isTitleCaseTerm(brief[j].raw) || !onlyTermGap(text, brief[j-1], brief[j]) {
			break
		}
		candidate := append(append([]termToken{}, best...), brief[j])
		if !containsTermSequence(sourceNorms, termTokenNorms(candidate)) {
			break
		}
		best = candidate
	}
	return best
}

func (r *Run) technicalTermSources() string {
	var b strings.Builder
	write := func(value string) {
		if text := strings.TrimSpace(value); text != "" {
			b.WriteString(text)
			b.WriteByte('\n')
		}
	}
	write(r.Request.Context)
	if r.Material != nil {
		for _, fact := range r.Material.Facts {
			write(fact.Content)
		}
		if o := r.Material.Opening; o != nil {
			write(o.Title)
			write(o.Company)
			write(o.Description)
			write(o.Location)
		}
	}
	if r.Evidence != nil {
		write(r.Evidence.Summary)
		for _, citation := range r.Evidence.Citations {
			write(citation.Title)
			write(citation.Excerpt)
		}
	}
	return b.String()
}

func (r *Run) missingTechnicalTerms() []string {
	terms := r.requiredTechnicalTerms()
	if len(terms) == 0 || len(r.Drafts) == 0 {
		return nil
	}
	var missing []string
	for _, term := range terms {
		for _, draft := range r.Drafts {
			if !draftContainsTerm(draft, term) {
				missing = append(missing, term)
				break
			}
		}
	}
	return missing
}

func (r *Run) missingTechnicalTermsFor(draft string) []string {
	if strings.TrimSpace(draft) == "" {
		return nil
	}
	var missing []string
	for _, term := range r.requiredTechnicalTerms() {
		if !draftContainsTerm(draft, term) {
			missing = append(missing, term)
		}
	}
	return missing
}

func draftContainsTerm(draft, term string) bool {
	have := tokenizeTermWords(draft)
	haveNorms := make([]string, len(have))
	for i, token := range have {
		haveNorms[i] = token.norm
	}
	want := tokenizeTermWords(term)
	return len(want) > 0 && containsTermSequence(haveNorms, termTokenNorms(want))
}

func tokenizeTermWords(text string) []termToken {
	locs := termWord.FindAllStringIndex(text, -1)
	out := make([]termToken, 0, len(locs))
	for _, loc := range locs {
		raw := text[loc[0]:loc[1]]
		norm := normalizeTermToken(raw)
		if norm == "" {
			continue
		}
		out = append(out, termToken{raw: raw, norm: norm, start: loc[0], end: loc[1]})
	}
	return out
}

func normalizeTermToken(raw string) string {
	norm := strings.ToLower(strings.TrimSpace(raw))
	for _, suffix := range []string{"'s", "’s"} {
		norm = strings.TrimSuffix(norm, suffix)
	}
	return strings.Trim(norm, "._-")
}

func cleanTermDisplay(raw string) string {
	text := strings.TrimSpace(raw)
	for _, suffix := range []string{"'s", "’s"} {
		text = strings.TrimSuffix(text, suffix)
	}
	return text
}

func termTokenNorms(tokens []termToken) []string {
	out := make([]string, len(tokens))
	for i, token := range tokens {
		out[i] = token.norm
	}
	return out
}

func containsTermSequence(haystack, needle []string) bool {
	if len(needle) == 0 || len(needle) > len(haystack) {
		return false
	}
	for i := 0; i+len(needle) <= len(haystack); i++ {
		match := true
		for j := range needle {
			if haystack[i+j] != needle[j] {
				match = false
				break
			}
		}
		if match {
			return true
		}
	}
	return false
}

func isTechnicalTermToken(raw string) bool {
	if len([]rune(raw)) < 2 || termUnitToken.MatchString(raw) {
		return false
	}
	return analyzeTermToken(raw).isTechnical(raw)
}

type termTokenShape struct {
	hasLetter       bool
	hasDigit        bool
	upperAfterFirst bool
	upper           int
	letters         int
}

func analyzeTermToken(raw string) termTokenShape {
	var shape termTokenShape
	for i, ch := range []rune(raw) {
		switch {
		case unicode.IsLetter(ch):
			shape.recordLetter(ch, i)
		case unicode.IsDigit(ch):
			shape.hasDigit = true
		}
	}
	return shape
}

func (s *termTokenShape) recordLetter(ch rune, index int) {
	s.hasLetter = true
	s.letters++
	if !unicode.IsUpper(ch) {
		return
	}
	s.upper++
	if index > 0 {
		s.upperAfterFirst = true
	}
}

func (s termTokenShape) isTechnical(raw string) bool {
	if !s.hasLetter {
		return false
	}
	if s.upperAfterFirst || (s.upper >= 2 && s.upper == s.letters) || s.hasDigit {
		return true
	}
	return strings.ContainsAny(raw, "+#.") && len(raw) >= 2
}

func isTitleCaseTerm(raw string) bool {
	runes := []rune(cleanTermDisplay(raw))
	if len(runes) < 2 || !unicode.IsUpper(runes[0]) {
		return false
	}
	for _, ch := range runes[1:] {
		if unicode.IsUpper(ch) {
			return false
		}
	}
	return true
}

func isTermContinuation(raw string) bool {
	runes := []rune(raw)
	if len(runes) == 0 || unicode.IsUpper(runes[0]) {
		return false
	}
	for _, ch := range runes {
		if !unicode.IsLetter(ch) && !unicode.IsDigit(ch) && ch != '-' {
			return false
		}
	}
	return true
}

func onlyTermGap(text string, previous, next termToken) bool {
	if previous.end > next.start || next.start > len(text) {
		return false
	}
	return strings.TrimSpace(text[previous.end:next.start]) == ""
}

var termStopWord = map[string]bool{
	"a": true, "an": true, "and": true, "or": true, "the": true, "to": true, "of": true,
	"in": true, "on": true, "at": true, "for": true, "from": true, "with": true, "by": true,
	"as": true, "is": true, "are": true, "be": true, "that": true, "this": true, "these": true,
	"those": true, "it": true, "its": true, "your": true, "you": true, "their": true, "they": true,
	"our": true, "we": true, "must": true, "should": true, "can": true, "will": true, "may": true,
	"stay": true, "stays": true, "remain": true, "remains": true, "keep": true, "keeps": true,
	"while": true, "when": true, "if": true, "then": true, "than": true, "but": true, "not": true,
}
