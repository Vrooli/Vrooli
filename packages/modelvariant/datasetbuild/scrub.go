package datasetbuild

import (
	"fmt"
	"regexp"
	"sort"
	"strings"
)

// Finding is one detected sensitive span. Value is the matched text; callers
// that log findings should print Kind and position, not Value, unless the
// operator explicitly asks to see it.
type Finding struct {
	Kind  string `json:"kind"`
	Value string `json:"value"`
	Start int    `json:"start"`
	End   int    `json:"end"`
}

type detectable struct {
	kind string
	re   *regexp.Regexp
}

var detectablePatterns = []detectable{
	{kind: "email", re: regexp.MustCompile(`[A-Za-z0-9._%+\-]+@[A-Za-z0-9.\-]+\.[A-Za-z]{2,}`)},
	{kind: "ssn", re: regexp.MustCompile(`\b\d{3}-\d{2}-\d{4}\b`)},
	{kind: "phone", re: regexp.MustCompile(`\b\+?1?[-. ]?\(?\d{3}\)?[-. ]?\d{3}[-. ]?\d{4}\b`)},
	{kind: "jwt", re: regexp.MustCompile(`\beyJ[A-Za-z0-9_-]{10,}\.[A-Za-z0-9_-]{10,}\.[A-Za-z0-9_-]{10,}\b`)},
	{kind: "private_key", re: regexp.MustCompile(`-----BEGIN (?:RSA |EC |OPENSSH )?PRIVATE KEY-----`)},
	{kind: "aws_access_key", re: regexp.MustCompile(`\b(?:AKIA|ASIA)[0-9A-Z]{16}\b`)},
	{kind: "github_token", re: regexp.MustCompile(`\bgh[pousr]_[A-Za-z0-9]{20,}\b`)},
	{kind: "slack_token", re: regexp.MustCompile(`\bxox[baprs]-[A-Za-z0-9-]{10,}\b`)},
	{kind: "openai_key", re: regexp.MustCompile(`\bsk-[A-Za-z0-9]{20,}\b`)},
	{kind: "generic_secret", re: regexp.MustCompile(`(?i)\b(?:api[_-]?key|secret|token|password)\s*[:=]\s*["']?[A-Za-z0-9_\-]{16,}["']?`)},
}

const defaultReplacement = "[REDACTED]"

// ScanText returns every sensitive span in text, ordered by position.
func ScanText(text string) []Finding {
	findings := make([]Finding, 0)
	for _, pattern := range detectablePatterns {
		for _, match := range pattern.re.FindAllStringIndex(text, -1) {
			findings = append(findings, Finding{Kind: pattern.kind, Value: text[match[0]:match[1]], Start: match[0], End: match[1]})
		}
	}
	findings = append(findings, scanCreditCards(text)...)
	sort.Slice(findings, func(i, j int) bool {
		if findings[i].Start == findings[j].Start {
			return findings[i].End < findings[j].End
		}
		return findings[i].Start < findings[j].Start
	})
	return findings
}

var cardLike = regexp.MustCompile(`\b(?:\d[ -]?){13,19}\b`)

func scanCreditCards(text string) []Finding {
	out := make([]Finding, 0)
	for _, match := range cardLike.FindAllStringIndex(text, -1) {
		candidate := text[match[0]:match[1]]
		if !luhnValid(candidate) {
			continue
		}
		out = append(out, Finding{Kind: "credit_card", Value: candidate, Start: match[0], End: match[1]})
	}
	return out
}

func luhnValid(value string) bool {
	digits := make([]byte, 0, len(value))
	for i := 0; i < len(value); i++ {
		if value[i] >= '0' && value[i] <= '9' {
			digits = append(digits, value[i])
		}
	}
	if len(digits) < 13 || len(digits) > 19 {
		return false
	}
	sum := 0
	double := false
	for i := len(digits) - 1; i >= 0; i-- {
		digit := int(digits[i] - '0')
		if double {
			digit *= 2
			if digit > 9 {
				digit -= 9
			}
		}
		sum += digit
		double = !double
	}
	return sum%10 == 0
}

// RedactText replaces detected spans with replacement, skipping allowed kinds.
func RedactText(text, replacement string, allowed map[string]bool) (string, map[string]int) {
	if replacement == "" {
		replacement = defaultReplacement
	}
	counts := map[string]int{}
	for _, pattern := range detectablePatterns {
		if allowed[pattern.kind] {
			continue
		}
		matches := pattern.re.FindAllStringIndex(text, -1)
		if len(matches) == 0 {
			continue
		}
		counts[pattern.kind] += len(matches)
		token := redactionToken(replacement, pattern.kind)
		text = pattern.re.ReplaceAllStringFunc(text, func(string) string { return token })
	}
	if !allowed["credit_card"] {
		text = replaceCreditCards(text, replacement, counts)
	}
	return text, counts
}

func redactionToken(replacement, kind string) string {
	replacement = strings.TrimSuffix(replacement, "]")
	if replacement == "" {
		replacement = strings.TrimSuffix(defaultReplacement, "]")
	}
	return replacement + ":" + kind + "]"
}

func replaceCreditCards(text, replacement string, counts map[string]int) string {
	matches := cardLike.FindAllStringIndex(text, -1)
	if len(matches) == 0 {
		return text
	}
	var builder strings.Builder
	last := 0
	for _, match := range matches {
		candidate := text[match[0]:match[1]]
		if !luhnValid(candidate) {
			continue
		}
		builder.WriteString(text[last:match[0]])
		builder.WriteString(redactionToken(replacement, "credit_card"))
		last = match[1]
		counts["credit_card"]++
	}
	if last == 0 {
		return text
	}
	builder.WriteString(text[last:])
	return builder.String()
}

// ScanValue walks a decoded JSON value and collects sensitive spans.
func ScanValue(value any) []Finding {
	findings := make([]Finding, 0)
	scanValue(value, &findings)
	sort.Slice(findings, func(i, j int) bool {
		if findings[i].Start == findings[j].Start {
			return findings[i].End < findings[j].End
		}
		return findings[i].Start < findings[j].Start
	})
	return findings
}

func scanValue(value any, findings *[]Finding) {
	switch typed := value.(type) {
	case string:
		*findings = append(*findings, ScanText(typed)...)
	case map[string]any:
		for _, item := range typed {
			scanValue(item, findings)
		}
	case []any:
		for _, item := range typed {
			scanValue(item, findings)
		}
	}
}

// ScrubValue walks a decoded JSON value and redacts string fields.
func ScrubValue(value any, spec ScrubSpec) (any, map[string]int) {
	allowed := map[string]bool{}
	for _, kind := range spec.AllowKinds {
		allowed[strings.TrimSpace(kind)] = true
	}
	counts := map[string]int{}
	scrubbed := scrubValue(value, spec, allowed, counts)
	return scrubbed, counts
}

func scrubValue(value any, spec ScrubSpec, allowed map[string]bool, counts map[string]int) any {
	switch typed := value.(type) {
	case string:
		redacted, found := RedactText(typed, spec.Replacement, allowed)
		for kind, count := range found {
			counts[kind] += count
		}
		return redacted
	case map[string]any:
		out := make(map[string]any, len(typed))
		for key, item := range typed {
			out[key] = scrubValue(item, spec, allowed, counts)
		}
		return out
	case []any:
		out := make([]any, len(typed))
		for index, item := range typed {
			out[index] = scrubValue(item, spec, allowed, counts)
		}
		return out
	default:
		return value
	}
}

// CountFindings summarizes findings by kind.
func CountFindings(findings []Finding) map[string]int {
	counts := map[string]int{}
	for _, finding := range findings {
		counts[finding.Kind]++
	}
	return counts
}

// DescribeFindings is a safe human summary that never prints the matched value.
func DescribeFindings(findings []Finding) string {
	if len(findings) == 0 {
		return "no sensitive spans detected"
	}
	counts := CountFindings(findings)
	parts := make([]string, 0, len(counts))
	for _, kind := range sortedKeys(counts) {
		parts = append(parts, fmt.Sprintf("%s=%d", kind, counts[kind]))
	}
	return strings.Join(parts, ", ")
}

func sortedKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for key := range m {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}
