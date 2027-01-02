package prose

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"unicode/utf16"
)

// Browser offsets are UTF-16 code units. Apply always uses the original bytes.
type Hunk struct {
	ID     string `json:"id"`
	Before string `json:"before"`
	After  string `json:"after"`
	Start  int    `json:"start"`
	End    int    `json:"end"`
}

type Comparison struct {
	BaseText    string `json:"baseText"`
	CurrentText string `json:"currentText"`
	Candidate   string `json:"candidate"`
	Stale       bool   `json:"stale"`
	Hunks       []Hunk `json:"hunks"`
	Preview     string `json:"preview"`
	Token       string `json:"token"`
}

func editorialDigest(values ...any) string {
	b, _ := json.Marshal(values)
	return fmt.Sprintf("%x", sha256.Sum256(b))
}

// Keep link destinations, markdown emphasis runs and combining characters intact.
var wordTokens = regexp.MustCompile(`\]\([^\r\n)]*\)|[\p{L}\p{N}\p{M}_]+|[ \t]+|\*+|\r\n|(?s:.)`)

// Align unchanged paragraphs first, then refine changed blocks into words. A
// shared cell budget bounds even a manuscript made of many short replacements.
// Long, unrelated blocks stay together so their internal order cannot drift.
func alignText(a, b []string, budget *int, match func(string), change func(string, string)) {
	for len(a) > 0 && len(b) > 0 && a[0] == b[0] {
		match(a[0])
		a, b = a[1:], b[1:]
	}
	a, b, tail := splitMatchingSuffix(a, b)
	n, m := len(a), len(b)
	if n == 0 || m == 0 || n+1 > *budget/(m+1) {
		if n+m != 0 {
			change(strings.Join(a, ""), strings.Join(b, ""))
		}
	} else {
		cells := (n + 1) * (m + 1)
		*budget -= cells
		alignMiddle(a, b, match, change)
	}
	for _, line := range tail {
		match(line)
	}
}

func splitMatchingSuffix(a, b []string) ([]string, []string, []string) {
	end := len(a)
	for end > 0 && len(b) > 0 && a[end-1] == b[len(b)-1] {
		end--
		b = b[:len(b)-1]
	}
	return a[:end], b, a[end:]
}

// Each cell counts the longest common subsequence of the two suffixes.
func suffixMatches(a, b []string) []int32 {
	width := len(b) + 1
	lcs := make([]int32, (len(a)+1)*width)
	for i := len(a) - 1; i >= 0; i-- {
		for j := len(b) - 1; j >= 0; j-- {
			k := i*width + j
			if a[i] == b[j] {
				lcs[k] = lcs[k+width+1] + 1
			} else {
				lcs[k] = max(lcs[k+1], lcs[k+width])
			}
		}
	}
	return lcs
}

// On equal scores consume the original token first. Existing selections
// depend on the resulting hunk boundaries and their stable order.
func alignMiddle(a, b []string, match func(string), change func(string, string)) {
	lcs := suffixMatches(a, b)
	width := len(b) + 1
	x, y := 0, 0
	flush := func(i, j int) {
		if i != x || j != y {
			change(strings.Join(a[x:i], ""), strings.Join(b[y:j], ""))
		}
	}
	for i, j := 0, 0; i < len(a) && j < len(b); {
		switch {
		case a[i] == b[j]:
			flush(i, j)
			match(a[i])
			i++
			j++
			x, y = i, j
		case lcs[(i+1)*width+j] >= lcs[i*width+j+1]:
			i++
		default:
			j++
		}
	}
	flush(len(a), len(b))
}

func refineWords(a, b string, hunks int) bool {
	return a != "" && b != "" && len(a)+len(b) <= 256<<10 && hunks <= 4096
}

func compareText(base, current, candidate, identity string, selected []string) (Comparison, error) {
	c := Comparison{BaseText: base, CurrentText: current, Candidate: candidate, Stale: base != current, Hunks: []Hunk{}, Token: editorialDigest("paragraph-word-v1", identity, base, current, candidate)}
	choices := make(map[string]bool, len(selected))
	for _, id := range selected {
		if choices[id] {
			return c, errors.New("duplicate change")
		}
		choices[id] = true
	}
	var result strings.Builder
	pos := 0
	advance := func(s string) {
		for _, r := range s {
			pos += utf16.RuneLen(r)
		}
	}
	keep := func(s string) { advance(s); result.WriteString(s) }
	emit := func(old, new string) {
		if old == new {
			keep(old)
			return
		}
		start := pos
		advance(old)
		id := editorialDigest(c.Token, start, pos, len(c.Hunks))[:24]
		c.Hunks = append(c.Hunks, Hunk{id, old, new, start, pos})
		if selected == nil || choices[id] {
			result.WriteString(new)
			delete(choices, id)
		} else {
			result.WriteString(old)
		}
	}
	budget := 2_000_000
	alignText(strings.SplitAfter(current, "\n"), strings.SplitAfter(candidate, "\n"), &budget, keep, func(a, b string) {
		if !refineWords(a, b, len(c.Hunks)) {
			emit(a, b)
			return
		}
		alignText(wordTokens.FindAllString(a, -1), wordTokens.FindAllString(b, -1), &budget, keep, emit)
	})
	if len(choices) > 0 {
		return c, errors.New("unknown change. Compare the latest draft again")
	}
	c.Preview = result.String()
	return c, nil
}
