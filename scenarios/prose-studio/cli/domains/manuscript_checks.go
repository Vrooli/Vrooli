package domains

import (
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"unicode"
)

var citation = regexp.MustCompile(`\[([0-9]+)\]`)
var rawLink = regexp.MustCompile(`(?i)https?://|\]\(`)

// Check the raw candidate before accepting even a single hunk. The marker
// separates a completed section from output stopped at the provider cap.
func (p manuscriptPlan) checkedBody(index int, raw string, seen map[string]bool) (string, error) {
	body, err := p.Chapters[index].completeBody(index, raw)
	if err != nil {
		return "", err
	}
	return p.reviewBody(index, body, seen)
}
func (p manuscriptPlan) reviewBody(index int, body string, seen map[string]bool) (string, error) {
	c := p.Chapters[index]
	if err := c.checkShape(body); err != nil {
		return "", err
	}
	if repeatedPassage(body, seen) {
		return "", errors.New("repeated passage within or across chapters")
	}
	if p.Situation != "novel-chapter" {
		if err := checkCitations(c, body); err != nil {
			return "", err
		}
		if index == len(p.Chapters)-1 {
			body += p.publicReferences()
		}
	}
	return body, nil
}

func checkCitations(c chapterPlan, body string) error {
	if rawLink.MatchString(body) {
		return errors.New("unexpected link; check references against the source packet")
	}
	needed := make(map[string]bool, len(c.Sources))
	for _, n := range c.Sources {
		needed[strconv.Itoa(n)] = true
	}
	for _, m := range citation.FindAllStringSubmatch(body, -1) {
		if _, ok := needed[m[1]]; !ok {
			return fmt.Errorf("unassigned citation [%s]", m[1])
		}
		needed[m[1]] = false
	}
	for id, missing := range needed {
		if missing {
			return fmt.Errorf("missing citation [%s]", id)
		}
	}
	return nil
}

// Normalize punctuation for comparison only. Retain original bytes for apply.
func repeatedPassage(text string, seen map[string]bool) bool {
	normalized := strings.ToLower(text)
	tokens := strings.FieldsFunc(normalized, func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsNumber(r) })
	const width = 24
	for i := width; i <= len(tokens); i++ {
		span := strings.Join(tokens[i-width:i], " ")
		if seen[span] {
			return true
		}
		seen[span] = true
	}
	lines := map[string]int{}
	for _, line := range strings.Split(normalized, "\n") {
		line = strings.TrimSpace(line)
		if len(strings.Fields(line)) < 4 {
			continue
		}
		lines[line]++
		if lines[line] >= 3 {
			return true
		}
	}
	return false
}

func previousEnding(body string) string {
	ending := []rune(body)
	if len(ending) > 1600 {
		ending = ending[len(ending)-1600:]
	}
	return string(ending)
}

const (
	manuscriptOpeningMemoryCount = 6
	manuscriptOpeningMemoryRunes = 240
)

// chapterOpening returns the first sentence of a chapter body, bounded for the
// cross-chapter style memory. Truncation happens at a word boundary.
func chapterOpening(body string) string {
	paragraph := firstNonEmptyLine(body)
	if paragraph == "" {
		return ""
	}
	runes := []rune(paragraph)
	end := openingEnd(runes)
	opening := strings.TrimSpace(string(runes[:end]))
	return manuscriptTruncateOpening(opening, manuscriptOpeningMemoryRunes)
}

func firstNonEmptyLine(body string) string {
	body = strings.ReplaceAll(body, "\r\n", "\n")
	for _, raw := range strings.Split(body, "\n") {
		if line := strings.TrimSpace(raw); line != "" {
			return line
		}
	}
	return ""
}

func openingEnd(runes []rune) int {
	for i := 0; i < len(runes); i++ {
		if !isOpeningSentenceEnd(runes, i) {
			continue
		}
		j := afterClosingPunctuation(runes, i+1)
		if j == len(runes) || runes[j] == ' ' || runes[j] == '\t' {
			return j
		}
	}
	return len(runes)
}

func isOpeningSentenceEnd(runes []rune, i int) bool {
	r := runes[i]
	if !isTerminalPunctuation(r) {
		return false
	}
	if r != '.' {
		return true
	}
	if isDecimalPoint(runes, i) {
		return false
	}
	return !manuscriptAbbreviation(runes, i)
}

func isTerminalPunctuation(r rune) bool {
	return r == '.' || r == '!' || r == '?'
}

func isDecimalPoint(runes []rune, i int) bool {
	if i <= 0 || i+1 >= len(runes) {
		return false
	}
	return isDigit(runes[i-1]) && isDigit(runes[i+1])
}

func isDigit(r rune) bool {
	return r >= '0' && r <= '9'
}

func afterClosingPunctuation(runes []rune, j int) int {
	for j < len(runes) && isClosingQuoteOrParen(runes[j]) {
		j++
	}
	return j
}

func isClosingQuoteOrParen(r rune) bool {
	return r == '"' || r == '\'' || r == '”' || r == '’' || r == ')'
}

var manuscriptAbbreviations = map[string]bool{
	"mr": true, "mrs": true, "ms": true, "dr": true, "st": true,
	"jr": true, "sr": true, "vs": true, "etc": true,
}

func manuscriptAbbreviation(runes []rune, period int) bool {
	start := abbreviationStart(runes, period)
	token := strings.ToLower(strings.Trim(string(runes[start:period]), "."))
	return manuscriptAbbreviations[token] || strings.Contains(token, ".") || isInitialWithLeadingDot(token, runes, start)
}

func abbreviationStart(runes []rune, period int) int {
	start := period
	for start > 0 && isAbbreviationRune(runes[start-1]) {
		start--
	}
	return start
}

func isAbbreviationRune(r rune) bool {
	return isASCIILetter(r) || r == '.'
}

func isASCIILetter(r rune) bool {
	return (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z')
}

func isInitialWithLeadingDot(token string, runes []rune, start int) bool {
	return len(token) == 1 && start >= 2 && runes[start-1] == '.'
}

func manuscriptTruncateOpening(text string, limit int) string {
	text = strings.Join(strings.Fields(text), " ")
	runes := []rune(text)
	if limit <= 0 || len(runes) <= limit {
		return text
	}
	cut := runes[:limit]
	for i := len(cut) - 1; i > 0; i-- {
		if cut[i] == ' ' || cut[i] == '\t' {
			return strings.TrimSpace(string(cut[:i]))
		}
	}
	return strings.TrimSpace(string(cut))
}

func (s *manuscriptSession) rememberOpening(body string) {
	opening := chapterOpening(body)
	if opening == "" {
		return
	}
	s.openings = append(s.openings, opening)
	if len(s.openings) > manuscriptOpeningMemoryCount {
		s.openings = s.openings[len(s.openings)-manuscriptOpeningMemoryCount:]
	}
}

func openingMemoryBlock(openings []string) string {
	var lines []string
	seen := map[string]bool{}
	start := 0
	if len(openings) > manuscriptOpeningMemoryCount {
		start = len(openings) - manuscriptOpeningMemoryCount
	}
	for _, raw := range openings[start:] {
		opening := manuscriptTruncateOpening(strings.ReplaceAll(raw, "\n", " "), manuscriptOpeningMemoryRunes)
		if opening == "" || seen[opening] {
			continue
		}
		seen[opening] = true
		lines = append(lines, "- "+opening)
	}
	if len(lines) == 0 {
		return ""
	}
	return "Earlier chapter openings (style memory only; do not copy or continue them):\n" + strings.Join(lines, "\n") + "\n"
}

// The final piece carries only approved URLs used by the outline. Source
// notes remain private in each version and never enter the handback payload.
func (p manuscriptPlan) publicReferences() string {
	used := map[int]bool{}
	for _, c := range p.Chapters {
		for _, id := range c.Sources {
			used[id] = true
		}
	}
	var text strings.Builder
	text.WriteString("\n\n## Sources")
	for i, source := range p.Sources {
		if used[i+1] {
			fmt.Fprintf(&text, "\n\n[%d] <%s>", i+1, source.URL)
		}
	}
	return text.String()
}

func (c chapterPlan) checkShape(body string) error {
	if strings.Contains(body, "[[END ") {
		return errors.New("remove the generation marker from the corrected body")
	}
	if c.Ending != "" {
		if _, err := c.completeBody(0, body); err != nil {
			return err
		}
	}
	words := len(strings.Fields(body))
	if words < c.MinWords || words > c.MaxWords {
		return fmt.Errorf("got %d words, expected %d to %d", words, c.MinWords, c.MaxWords)
	}
	if strings.Count(body, "```")%2 != 0 {
		return errors.New("unclosed code fence")
	}
	for _, term := range c.Anchors {
		if !strings.Contains(body, term) {
			return errors.New("missing required term; compare the chapter plan")
		}
	}
	return nil
}

func (c chapterPlan) completeBody(index int, raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if c.Ending != "" {
		if !strings.HasSuffix(trimmed, c.Ending) || strings.Count(trimmed, c.Ending) != 1 {
			return "", errors.New("missing or repeated planned ending; check for truncation")
		}
		return trimmed, nil
	}
	marker := endMarker(index)
	if !strings.HasSuffix(trimmed, "\n"+marker) || strings.Count(trimmed, "[[END ") != 1 {
		return "", errors.New("missing or repeated closing marker; check for truncation")
	}
	return strings.TrimSpace(strings.TrimSuffix(trimmed, marker)), nil
}
