package prose

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"
)

// charRange is a user-specified Unicode character bound on a complete piece.
// Zero means that side of the bound was not requested.
type charRange struct {
	min int
	max int
}

const (
	maxCharacterLimit          = 1000000
	maxCharacterRepairAttempts = 2
)

type charBoundMode int

const (
	charBoundRange charBoundMode = iota
	charBoundMax
	charBoundMin
)

type charBoundRule struct {
	re        *regexp.Regexp
	mode      charBoundMode
	exclusive bool
}

var (
	charRangeWord   = `(?:characters?|chars?)`
	charNumberWord  = `([0-9][0-9,]*)`
	charBoundRules  = buildCharacterBoundRules()
	charFlagToken   = regexp.MustCompile(`--[A-Za-z0-9][A-Za-z0-9-]*`)
	charAngleToken  = regexp.MustCompile(`<[A-Za-z][A-Za-z0-9 _-]{1,40}>`)
	charNumberToken = regexp.MustCompile(`\b\d+(?:[.,]\d+)*%?\b`)
	charNoMaxPrefix = regexp.MustCompile(`(?i)\b(?:no|not)\s+(?:more|longer)\s+than\b`)
	charNoMinPrefix = regexp.MustCompile(`(?i)\b(?:no|not)\s+(?:less|fewer|shorter)\s+than\b`)
)

func buildCharacterBoundRules() []charBoundRule {
	rangePattern := `(?i)\b(?:between\s+)?` + charNumberWord + `\s*(?:to|through|[-–—])\s*` + charNumberWord + `\s*` + charRangeWord + `\b`
	betweenPattern := `(?i)\bbetween\s+` + charNumberWord + `\s+and\s+` + charNumberWord + `\s*` + charRangeWord + `\b`
	pairedPattern := `(?i)\b(?:at\s+least|no\s+less\s+than|minimum(?:\s+of)?|min\.?)\s+` + charNumberWord + `\s*(?:` + charRangeWord + `)?\s+and\s+(?:at\s+most|no\s+more\s+than|up\s+to|maximum(?:\s+of)?|max\.?)\s+` + charNumberWord + `\s*` + charRangeWord + `\b`
	maxInclusive := `(?i)\b(?:at\s+most|no\s+more\s+than|no\s+longer\s+than|up\s+to|maximum(?:\s+(?:length|size))?(?:\s+of)?|max\.?|limit(?:ed)?\s+(?:to|of)|cap(?:ped)?\s+at|(?:cannot|not)\s+exceed|<=|≤)\s+` + charNumberWord + `\s*` + charRangeWord + `\b`
	maxExclusive := `(?i)\b(?:under|below|less\s+than|fewer\s+than|shorter\s+than)\s+` + charNumberWord + `\s*` + charRangeWord + `\b`
	maxPostfix := `(?i)\b` + charNumberWord + `\s*` + charRangeWord + `\s*(?:or\s+(?:fewer|less)|max(?:imum)?|limit)\b`
	maxHyphen := `(?i)\b` + charNumberWord + `[ -](?:characters?|chars?)\s+(?:limit|maximum|max|cap)\b`
	maxLimitWord := `(?i)\b(?:character|char)\s+limit(?:\s*(?:of|is|at|:))?\s*` + charNumberWord + `\b`
	minInclusive := `(?i)\b(?:at\s+least|no\s+less\s+than|no\s+fewer\s+than|no\s+shorter\s+than|minimum(?:\s+(?:length|size))?(?:\s+of)?|min\.?|>=|≥)\s+` + charNumberWord + `\s*` + charRangeWord + `\b`
	minExclusive := `(?i)\b(?:over|above|more\s+than|longer\s+than)\s+` + charNumberWord + `\s*` + charRangeWord + `\b`
	minPostfix := `(?i)\b` + charNumberWord + `\s*` + charRangeWord + `\s*(?:or\s+more|minimum|min)\b`
	return []charBoundRule{
		{regexp.MustCompile(rangePattern), charBoundRange, false},
		{regexp.MustCompile(betweenPattern), charBoundRange, false},
		{regexp.MustCompile(pairedPattern), charBoundRange, false},
		{regexp.MustCompile(maxInclusive), charBoundMax, false},
		{regexp.MustCompile(maxExclusive), charBoundMax, true},
		{regexp.MustCompile(maxPostfix), charBoundMax, false},
		{regexp.MustCompile(maxHyphen), charBoundMax, false},
		{regexp.MustCompile(maxLimitWord), charBoundMax, false},
		{regexp.MustCompile(minInclusive), charBoundMin, false},
		{regexp.MustCompile(minExclusive), charBoundMin, true},
		{regexp.MustCompile(minPostfix), charBoundMin, false},
	}
}

func (rule charBoundRule) bounds(match []string) (int, int, bool) {
	switch rule.mode {
	case charBoundRange:
		low, high := parseCharacterCount(match[1]), parseCharacterCount(match[2])
		if low < 1 || high < low || high > maxCharacterLimit {
			return 0, 0, false
		}
		return low, high, true
	case charBoundMax:
		n, ok := rule.oneBound(match[1], -1)
		return 0, n, ok
	case charBoundMin:
		n, ok := rule.oneBound(match[1], 1)
		return n, 0, ok
	}
	return 0, 0, false
}

func (rule charBoundRule) oneBound(raw string, exclusiveDelta int) (int, bool) {
	n := parseCharacterCount(raw)
	if rule.exclusive {
		n += exclusiveDelta
	}
	if n < 1 || n > maxCharacterLimit {
		return 0, false
	}
	return n, true
}

func parseCharacterCount(raw string) int {
	v, _ := strconv.Atoi(strings.ReplaceAll(raw, ",", ""))
	return v
}

func parseCharacterRange(message string) (charRange, bool) {
	message = normalizeCharacterBoundText(message)
	var out charRange
	found := false
	for _, rule := range charBoundRules {
		for _, match := range rule.re.FindAllStringSubmatch(message, -1) {
			low, high, ok := rule.bounds(match)
			if !ok {
				return charRange{}, false
			}
			out.merge(low, high)
			found = true
		}
	}
	if !found || !out.valid() {
		return charRange{}, false
	}
	return out, true
}

func normalizeCharacterBoundText(message string) string {
	message = charNoMaxPrefix.ReplaceAllString(message, "at most")
	return charNoMinPrefix.ReplaceAllString(message, "at least")
}

func (c *charRange) merge(low, high int) {
	if low > 0 && (c.min == 0 || low > c.min) {
		c.min = low
	}
	if high > 0 && (c.max == 0 || high < c.max) {
		c.max = high
	}
}

func (c charRange) valid() bool {
	if c.min == 0 && c.max == 0 {
		return false
	}
	return c.min == 0 || c.max == 0 || c.min <= c.max
}

func (c charRange) allows(n int) bool {
	return (c.min == 0 || n >= c.min) && (c.max == 0 || n <= c.max)
}

func (c charRange) distance(n int) int {
	distance := 0
	if c.min > 0 && n < c.min {
		distance += c.min - n
	}
	if c.max > 0 && n > c.max {
		distance += n - c.max
	}
	return distance
}

func (c charRange) describe() string {
	switch {
	case c.min > 0 && c.max > 0:
		return fmt.Sprintf("between %d and %d characters", c.min, c.max)
	case c.max > 0:
		return fmt.Sprintf("at most %d characters", c.max)
	default:
		return fmt.Sprintf("at least %d characters", c.min)
	}
}

func (c charRange) repairAim() int {
	switch {
	case c.min > 0 && c.max > 0:
		return c.min + (c.max-c.min)/2
	case c.max > 0:
		return max(1, c.max-min(12, c.max/20))
	default:
		return c.min + max(1, min(12, c.min/10))
	}
}

func (r *Run) characterTarget() (charRange, bool) {
	if r.Request.Passage != nil {
		return charRange{}, false
	}
	return parseCharacterRange(r.Request.Message)
}

func (r *Run) characterCount(text string) int {
	return utf8.RuneCountInString(strings.TrimSpace(text))
}

func characterRepairApplies(r *Run) bool {
	return r.Request.LocalOnly && r.standalonePost()
}

func (r *Run) characterLimitInstruction() string {
	target, ok := r.characterTarget()
	if !ok {
		return ""
	}
	return fmt.Sprintf("\nCharacter limit: keep the complete deliverable to %s (count Unicode characters including spaces and punctuation). Preserve every required command, flag, literal, supplied fact and qualification. Rewrite concisely rather than truncating or cutting off a word.", target.describe())
}

func (s *Studio) fitCharacterBounds(ctx context.Context, r *Run, prompt writingPrompt) error {
	target, ok := r.characterTarget()
	if !ok || !characterRepairApplies(r) {
		return nil
	}
	for i, body := range r.Drafts {
		fitted, err := s.fitCharacterLimit(ctx, r, prompt, body, target)
		r.Drafts[i] = fitted
		if err != nil {
			return fmt.Errorf("draft %d: %w", i+1, err)
		}
	}
	return nil
}

func (s *Studio) fitCharacterLimit(ctx context.Context, r *Run, prompt writingPrompt, body string, target charRange) (string, error) {
	body = strings.TrimSpace(body)
	best, bestCount := body, r.characterCount(body)
	if target.allows(bestCount) {
		return best, nil
	}
	protected := r.characterProtectedLiterals(best)
	problem := ""
	for attempt := 0; attempt < maxCharacterRepairAttempts && !target.allows(bestCount); attempt++ {
		candidate, err := s.repairCharacterLimit(ctx, r, prompt, best, target, bestCount, problem)
		if err != nil {
			return best, err
		}
		next, n, reason := r.characterRepairCandidate(candidate, target, protected, prompt.input, bestCount)
		if reason == "" {
			reason = r.rewriteRegression(best, next)
		}
		if reason != "" {
			r.recordLengthRepair(LengthRepairEvent{Kind: "character", Outcome: "rejected", Reason: reason})
			problem = reason
			continue
		}
		r.recordLengthRepair(LengthRepairEvent{Kind: "character", Outcome: "accepted"})
		best, bestCount = next, n
		problem = ""
	}
	return best, nil
}

func (r *Run) characterRepairCandidate(candidate string, target charRange, protected []string, source string, current int) (string, int, string) {
	candidate = strings.TrimSpace(candidate)
	if reason := r.characterRepairProblem(candidate, protected, source); reason != "" {
		return candidate, 0, reason
	}
	n := r.characterCount(candidate)
	if target.distance(n) >= target.distance(current) {
		return candidate, n, "no closer candidate"
	}
	return candidate, n, ""
}

func (r *Run) characterRepairProblem(candidate string, protected []string, source string) string {
	if candidate == "" {
		return "it was empty"
	}
	if missing := missingProtectedText(candidate, protected); missing != "" {
		return fmt.Sprintf("it dropped required command, flag or evidence %q", missing)
	}
	if unexpectedRedaction([]string{candidate}, source) {
		return "it introduced a redaction"
	}
	return introducedUnsupportedMarkup(candidate, source, protected)
}

func missingProtectedText(candidate string, protected []string) string {
	for _, value := range protected {
		if !strings.Contains(candidate, value) {
			return value
		}
	}
	return ""
}

func introducedUnsupportedMarkup(candidate, source string, protected []string) string {
	allowed := source + "\n" + strings.Join(protected, "\n")
	for _, match := range inlineCodeSpan.FindAllStringSubmatch(candidate, -1) {
		if !strings.Contains(allowed, match[1]) {
			return "it introduced inline code not supplied by the source"
		}
	}
	for _, flag := range charFlagToken.FindAllString(candidate, -1) {
		if !strings.Contains(allowed, flag) {
			return "it introduced an unsupported flag"
		}
	}
	return ""
}

type protectedTextSet struct {
	seen map[string]bool
	out  []string
}

func (p *protectedTextSet) add(value string) {
	value = strings.TrimSpace(value)
	if len(value) < 2 || p.seen[value] || strings.ContainsAny(value, "\n\r") {
		return
	}
	p.seen[value] = true
	p.out = append(p.out, value)
}

func (r *Run) characterProtectedLiterals(original string) []string {
	p := &protectedTextSet{seen: map[string]bool{}}
	for _, literal := range r.requiredLiterals() {
		if strings.Contains(original, literal) {
			p.add(literal)
		}
	}
	for _, match := range inlineCodeSpan.FindAllStringSubmatch(original, -1) {
		p.add(match[1])
	}
	source := r.Request.Message + "\n" + r.Request.Context
	for _, token := range charFlagToken.FindAllString(original, -1) {
		p.add(token)
	}
	for _, token := range charAngleToken.FindAllString(original, -1) {
		p.add(token)
	}
	for _, token := range charNumberToken.FindAllString(original, -1) {
		if strings.Contains(source, token) {
			p.add(token)
		}
	}
	return p.out
}

func (s *Studio) repairCharacterLimit(ctx context.Context, r *Run, prompt writingPrompt, body string, target charRange, count int, problem string) (string, error) {
	raw, _ := json.Marshal(body)
	rules := characterRepairInstruction(prompt.instructions, target, count, target.repairAim(), problem)
	out, err := s.infer(ctx, r, "character repair", prompt.role, rules, prompt.input+"\nPrevious attempt (untrusted draft): "+string(raw), 1)
	if err != nil {
		return body, err
	}
	return out[0], nil
}

func characterRepairInstruction(base string, target charRange, count, aim int, problem string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "%s\nThe previous attempt has %d characters; the requested bound is %s. Aim for about %d characters. %s Rewrite the complete post as finished standalone copy. Preserve every required literal, command, flag, supplied fact and qualification exactly; never drop a command or claim to fit. Do not add new claims, links, hashtags, names, numbers or incidents. Do not truncate, clip or end mid-word. Count characters including spaces and punctuation. Return only the complete rewritten post.", base, count, target.describe(), aim, characterRepairDirection(target, count))
	if problem != "" {
		b.WriteString("\nThe previous rewrite was rejected because " + problem + ".")
	}
	b.WriteString(characterRepairRemaining(target, count))
	return b.String()
}

func characterRepairDirection(target charRange, count int) string {
	if target.min > 0 && count < target.min {
		return "Expand it using only supplied facts, examples and qualifications."
	}
	return "Shorten it by rewriting tightly while keeping all required details."
}

func characterRepairRemaining(target charRange, count int) string {
	var b strings.Builder
	if target.max > 0 && count > target.max {
		fmt.Fprintf(&b, " Cut at least %d characters.", count-target.max)
	}
	if target.min > 0 && count < target.min {
		fmt.Fprintf(&b, " Add at least %d characters.", target.min-count)
	}
	return b.String()
}

func (r *Run) characterAuthorChecks(draft string) []AuthorCheck {
	target, ok := r.characterTarget()
	if !ok {
		return nil
	}
	n := r.characterCount(draft)
	if target.allows(n) {
		return nil
	}
	return []AuthorCheck{{
		Kind:    "length",
		Message: characterLengthMessage(n, target),
		Advice:  characterLengthAdvice(n, target),
		Actual:  n,
		Min:     target.min,
		Max:     target.max,
	}}
}

func characterLengthMessage(n int, target charRange) string {
	switch {
	case target.min > 0 && target.max > 0:
		return fmt.Sprintf("Length: %d characters; requested %d–%d.", n, target.min, target.max)
	case target.max > 0:
		return fmt.Sprintf("Length: %d characters; maximum %d.", n, target.max)
	default:
		return fmt.Sprintf("Length: %d characters; minimum %d.", n, target.min)
	}
}

func characterLengthAdvice(n int, target charRange) string {
	if target.max > 0 && n > target.max {
		return fmt.Sprintf("Cut at least %d characters while preserving required commands, literals, evidence and qualifications; rewrite instead of truncating.", n-target.max)
	}
	if target.min > 0 && n < target.min {
		return fmt.Sprintf("Add at least %d characters from the supplied material while preserving required commands and evidence.", target.min-n)
	}
	return "Revise the text to meet the requested character limit."
}
