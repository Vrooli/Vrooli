package attribution

import (
	"regexp"
	"strings"
	"unicode"
)

var reviewTokenPattern = regexp.MustCompile(`(?i)[+−-]?[$€£¥]?\p{Nd}+(?:[,.٫٬]\p{Nd}+)*(?:[%٪％]|℃|℉)?|°\s*[CF]|℃|℉|->|→|↑|↓|[\p{L}µμ]+|[%٪％]`)

func tokenIsNumber(s string) bool {
	for _, r := range s {
		if unicode.IsDigit(r) {
			return true
		}
	}
	return false
}

func parseReviewFacts(text string) reviewFacts {
	indices := reviewTokenPattern.FindAllStringIndex(text, -1)
	tokens := make([]reviewToken, 0, len(indices))
	for _, span := range indices {
		raw := text[span[0]:span[1]]
		tokens = append(tokens, reviewToken{text: raw, lower: strings.ToLower(raw), number: tokenIsNumber(raw), start: span[0], end: span[1]})
	}
	facts := reviewFacts{directions: extractDirections(tokens)}
	byToken := map[int]reviewQuantity{}
	for i := 0; i < len(tokens); i++ {
		if !tokens[i].number {
			continue
		}
		q, next := parseQuantityAt(tokens, i, text)
		q.tokenIndex = i
		facts.quantities = append(facts.quantities, q)
		byToken[i] = q
		i = next - 1
	}
	facts.pairs = extractPairs(tokens, byToken)
	return facts
}

func extractDirections(tokens []reviewToken) []reviewDirection {
	var out []reviewDirection
	for _, tok := range tokens {
		if tok.number {
			continue
		}
		if canonical, ok := directionWords[tok.lower]; ok {
			out = append(out, reviewDirection{canonical: canonical, word: tok.lower})
		}
	}
	return out
}

func parseQuantityAt(tokens []reviewToken, i int, text string) (reviewQuantity, int) {
	tok := tokens[i]
	raw := normalizeSymbols(tok.text)
	q := reviewQuantity{raw: raw, base: raw, display: strings.TrimSpace(tok.text), start: tok.start, end: tok.end}
	switch {
	case strings.HasSuffix(q.base, "%"):
		q.unit, q.base = "percent", strings.TrimSuffix(q.base, "%")
	case strings.HasSuffix(q.base, "℃"):
		q.unit, q.base = "celsius", strings.TrimSuffix(q.base, "℃")
	case strings.HasSuffix(q.base, "℉"):
		q.unit, q.base = "fahrenheit", strings.TrimSuffix(q.base, "℉")
	}
	next := i + 1
	if q.unit == "" && next < len(tokens) && unitsAdjacent(text, tok.end, tokens[next].start) {
		if canonical, after, ok := parseUnitAt(tokens, next, text); ok {
			q.unit = canonical
			q.end = tokens[after-1].end
			q.display = strings.TrimSpace(text[tok.start:q.end])
			next = after
		}
	}
	return q, next
}

func unitsAdjacent(text string, end, start int) bool {
	if start < end {
		return false
	}
	gap := strings.TrimSpace(text[end:start])
	return gap == "" || gap == "-" || gap == "‑" || gap == "–"
}

func unitWordAt(tokens []reviewToken, idx int) string {
	if idx >= len(tokens) {
		return ""
	}
	return normalizeUnitToken(tokens[idx].lower)
}

func compoundUnit(tokens []reviewToken, i int, lower string) (string, int, bool) {
	next := unitWordAt(tokens, i+1)
	if canonical, ok := degreeUnits[next]; ok && degreeWords[lower] {
		return canonical, i + 2, true
	}
	if prefix, ok := unitPrefixes[lower]; ok {
		if base, ok := unitAliases[next]; ok {
			return prefix + base, i + 2, true
		}
	}
	if lower == "per" && next == "cent" {
		return "percent", i + 2, true
	}
	if lower == "percentage" && (next == "point" || next == "points") {
		return "percentage-point", i + 2, true
	}
	return "", i, false
}

func perUnit(tokens []reviewToken, i int) (int, string, bool) {
	if unitWordAt(tokens, i+1) != "per" {
		return 0, "", false
	}
	second, ok := unitAliases[unitWordAt(tokens, i+2)]
	if !ok {
		return 0, "", false
	}
	return i + 3, second, true
}

func parseUnitAt(tokens []reviewToken, i int, text string) (string, int, bool) {
	lower := normalizeUnitToken(tokens[i].lower)
	if canonical, after, ok := compoundUnit(tokens, i, lower); ok {
		return canonical, after, true
	}
	canonical, ok := unitAliases[lower]
	if !ok {
		return "", i, false
	}
	if after, second, ok := perUnit(tokens, i); ok {
		return canonical + "/" + second, after, true
	}
	return canonical, i + 1, true
}

func nextNumberToken(tokens []reviewToken, start, maxSteps int) (int, bool) {
	for j := start; j < len(tokens) && j-start < maxSteps; j++ {
		if tokens[j].number {
			return j, true
		}
		if tokens[j].lower == "from" || tokens[j].lower == "to" {
			return 0, false
		}
	}
	return 0, false
}

func findWordToken(tokens []reviewToken, start int, word string, maxSteps int) (int, bool) {
	for j := start; j < len(tokens) && j-start < maxSteps; j++ {
		if tokens[j].lower == word {
			return j, true
		}
		if tokens[j].number || tokens[j].lower == "from" {
			return 0, false
		}
	}
	return 0, false
}

func precedingDirection(tokens []reviewToken, index, maxBack int) (string, string) {
	for j := index - 1; j >= 0 && index-j <= maxBack; j-- {
		if tokens[j].number {
			return "", ""
		}
		if canonical, ok := directionWords[tokens[j].lower]; ok {
			return canonical, tokens[j].lower
		}
		if tokens[j].lower == "from" || tokens[j].lower == "to" {
			return "", ""
		}
	}
	return "", ""
}

func newPair(q1, q2 reviewQuantity, direction, word string) reviewPair {
	return reviewPair{from: q1.base, to: q2.base, fromLabel: q1.raw, toLabel: q2.raw, direction: direction, directionWord: word}
}

func extractPairs(tokens []reviewToken, quantities map[int]reviewQuantity) []reviewPair {
	var pairs []reviewPair
	for i := 0; i < len(tokens); i++ {
		if pair, next, ok := fromPair(tokens, i, quantities); ok {
			pairs = append(pairs, pair)
			i = next
			continue
		}
		if pair, ok := arrowPair(tokens, i, quantities); ok {
			pairs = append(pairs, pair)
			i++
		}
	}
	return pairs
}

func fromPair(tokens []reviewToken, i int, quantities map[int]reviewQuantity) (reviewPair, int, bool) {
	if tokens[i].lower != "from" {
		return reviewPair{}, i, false
	}
	q1Idx, ok := nextNumberToken(tokens, i+1, 4)
	if !ok {
		return reviewPair{}, i, false
	}
	q1, ok := quantities[q1Idx]
	if !ok {
		return reviewPair{}, i, false
	}
	toIdx, ok := findWordToken(tokens, q1Idx+1, "to", 5)
	if !ok {
		return reviewPair{}, i, false
	}
	q2Idx, ok := nextNumberToken(tokens, toIdx+1, 2)
	if !ok {
		return reviewPair{}, i, false
	}
	q2, ok := quantities[q2Idx]
	if !ok {
		return reviewPair{}, i, false
	}
	direction, word := precedingDirection(tokens, i, 8)
	return newPair(q1, q2, direction, word), q2Idx, true
}

func arrowDirectionStart(tokens []reviewToken, arrow int) int {
	if arrow >= 2 && tokens[arrow-2].lower == "from" {
		return arrow - 2
	}
	return arrow - 1
}

func arrowPair(tokens []reviewToken, i int, quantities map[int]reviewQuantity) (reviewPair, bool) {
	if i == 0 || i+1 >= len(tokens) {
		return reviewPair{}, false
	}
	if tokens[i].lower != "->" && tokens[i].lower != "→" {
		return reviewPair{}, false
	}
	q1, ok1 := quantities[i-1]
	q2, ok2 := quantities[i+1]
	if !ok1 || !ok2 {
		return reviewPair{}, false
	}
	direction, word := precedingDirection(tokens, arrowDirectionStart(tokens, i), 6)
	return newPair(q1, q2, direction, word), true
}

func findSourcePair(sourcePairs []reviewPair, claim reviewPair) (bool, *reviewPair) {
	exact, reversed := false, (*reviewPair)(nil)
	for i := range sourcePairs {
		source := &sourcePairs[i]
		if claim.from == source.from && claim.to == source.to {
			exact = true
			continue
		}
		if claim.from == source.to && claim.to == source.from && reversed == nil {
			reversed = source
		}
	}
	return exact, reversed
}
