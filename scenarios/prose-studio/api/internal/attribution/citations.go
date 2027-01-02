package attribution

import (
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

const (
	issueMalformed = "Malformed citation reference"
	issueOverflow  = "Citation reference number is too large"
	issueRepeated  = "Repeated citation reference"
	issueOutside   = "Reference number outside the supplied source list"
)

type citationGroup struct {
	start, end int
	nums       []int
	issue      string
}

// CitationNumbers returns every positive integer cited in explicit citation
// groups, in occurrence order. References missing from the source list are
// included. Code spans, markdown links and array indexing are ignored.
func CitationNumbers(text string) []int {
	var out []int
	for _, g := range scanCitations(text) {
		for _, n := range g.nums {
			if n > 0 {
				out = append(out, n)
			}
		}
	}
	return out
}

// StripCitations removes explicit citation groups and preserves all other text.
func StripCitations(text string) string {
	groups := scanCitations(text)
	if len(groups) == 0 {
		return text
	}
	var b strings.Builder
	last := 0
	for _, g := range groups {
		b.WriteString(text[last:g.start])
		last = g.end
	}
	b.WriteString(text[last:])
	return b.String()
}

func scanCitations(text string) []citationGroup {
	var out []citationGroup
	for i := 0; i < len(text); {
		switch text[i] {
		case '`':
			if end, ok := codeSpanEnd(text, i); ok {
				i = end
				continue
			}
			i++
		case '[':
			if end := markdownLinkEnd(text, i); end > i {
				i = end
				continue
			}
			if g, ok := parseCitationAt(text, i); ok {
				out = append(out, g)
				i = g.end
				continue
			}
			i++
		default:
			i++
		}
	}
	return out
}

func codeSpanEnd(text string, start int) (int, bool) {
	n := 0
	for start+n < len(text) && text[start+n] == '`' {
		n++
	}
	for j := start + n; j < len(text) && text[j] != '\n'; {
		if text[j] != '`' {
			j++
			continue
		}
		m := 0
		for j+m < len(text) && text[j+m] == '`' {
			m++
		}
		if m == n {
			return j + m, true
		}
		j += m
	}
	return 0, false
}

func markdownLinkEnd(text string, start int) int {
	depth := 0
	for j := start; j < len(text) && text[j] != '\n'; j++ {
		switch text[j] {
		case '[':
			depth++
		case ']':
			depth--
			if depth == 0 {
				if j+1 < len(text) && text[j+1] == '(' {
					return markdownParenEnd(text, j+1)
				}
				return 0
			}
		}
	}
	return 0
}

func markdownParenEnd(text string, start int) int {
	depth := 0
	for j := start; j < len(text) && text[j] != '\n'; j++ {
		if text[j] == '(' {
			depth++
		} else if text[j] == ')' {
			depth--
			if depth == 0 {
				return j + 1
			}
		}
	}
	return start + 1
}

func parseCitationAt(text string, start int) (citationGroup, bool) {
	end := -1
	for j := start + 1; j < len(text) && text[j] != '\n'; j++ {
		if text[j] == '[' {
			return citationGroup{}, false
		}
		if text[j] == ']' {
			end = j
			break
		}
	}
	if end < 0 || !citationBoundariesOK(text, start, end+1) {
		return citationGroup{}, false
	}
	nums, issue, candidate := parseCitationContent(text[start+1 : end])
	if !candidate {
		return citationGroup{}, false
	}
	return citationGroup{start: start, end: end + 1, nums: nums, issue: issue}, true
}

func citationBoundariesOK(text string, start, end int) bool {
	return !invalidCitationPrev(text, start) && !invalidCitationNext(text, end)
}

func isIdentRune(r rune) bool {
	return unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_'
}

func invalidCitationPrev(text string, start int) bool {
	if start == 0 {
		return false
	}
	r, _ := utf8.DecodeLastRuneInString(text[:start])
	return isIdentRune(r) || r == '!' || r == '['
}

func invalidCitationNext(text string, end int) bool {
	if end >= len(text) {
		return false
	}
	r, _ := utf8.DecodeRuneInString(text[end:])
	return isIdentRune(r) || r == '(' || r == '='
}

func parseCitationContent(content string) ([]int, string, bool) {
	raw := strings.TrimSpace(content)
	if raw == "" {
		return nil, "", false
	}
	parts := strings.Split(raw, ",")
	if !looksNumericCitation(parts) {
		return nil, "", false
	}
	var nums []int
	issue := ""
	for _, part := range parts {
		part = strings.TrimSpace(part)
		if !allDigits(part) {
			if issue == "" {
				issue = issueMalformed
			}
			continue
		}
		n, err := strconv.Atoi(part)
		if err != nil {
			issue = issueOverflow
			continue
		}
		nums = append(nums, n)
	}
	return nums, issue, true
}

func looksNumericCitation(parts []string) bool {
	if len(parts) == 1 {
		return allDigits(strings.TrimSpace(parts[0]))
	}
	hasNumber := false
	for _, part := range parts {
		if allDigits(strings.TrimSpace(part)) {
			hasNumber = true
		}
	}
	return hasNumber
}

func allDigits(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}

func citedSources(sentence string, count int) ([]int, string) {
	groups := scanCitations(sentence)
	issue := firstCitationIssue(groups)
	refs, repeated, outside := citationRefs(groups, count)
	if issue != "" {
		return refs, issue
	}
	if repeated {
		return refs, issueRepeated
	}
	if outside {
		return refs, issueOutside
	}
	return refs, ""
}

func firstCitationIssue(groups []citationGroup) string {
	for _, g := range groups {
		if g.issue != "" {
			return g.issue
		}
	}
	return ""
}

func citationRefs(groups []citationGroup, count int) ([]int, bool, bool) {
	var refs []int
	seen := map[int]bool{}
	repeated, outside := false, false
	for _, g := range groups {
		for _, n := range g.nums {
			if n < 1 || n > count {
				outside = true
			} else if seen[n] {
				repeated = true
			} else {
				seen[n] = true
				refs = append(refs, n)
			}
		}
	}
	return refs, repeated, outside
}
