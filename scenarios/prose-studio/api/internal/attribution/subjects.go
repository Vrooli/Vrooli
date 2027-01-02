package attribution

import (
	"regexp"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

// subjectSwapReason is intentionally generic so no source text is echoed back.
const subjectSwapReason = "numeric values appear assigned to the wrong subjects"

type subjectToken struct {
	raw    string
	lower  string
	number bool
	title  bool
}

type subjectNameSpan struct {
	start int
	end   int
}

var (
	subjectLexeme      = regexp.MustCompile(`[+−-]?[$€£¥]?\p{Nd}+(?:[.,]\p{Nd}+)*(?:[%٪％])?|[\p{L}][\p{L}\p{N}'’]*(?:[-.][\p{L}\p{N}'’]+)*|[;,]|&`)
	subjectNumberStart = regexp.MustCompile(`^[+−-]?[$€£¥]?\p{Nd}`)
	subjectNumberClean = strings.NewReplacer(",", "", "−", "-", "%", "", "٪", "", "％", "", "$", "", "€", "", "£", "", "¥", "")
	subjectSplitWords  = map[string]bool{"while": true, "whereas": true, "but": true, "and": true, "yet": true}
	subjectLinkWords   = map[string]bool{"to": true, "and": true, "down": true, "up": true, "vs": true, "versus": true}
	subjectPhraseBad   = map[string]bool{"and": true, "or": true, "&": true, "vs": true, "versus": true, "while": true, "whereas": true, "but": true, "yet": true}
	subjectNameStop    = makeSubjectNameStop()
	subjectDateWord    = makeSubjectDateWords()
	subjectNameConnect = map[string]bool{"of": true, "the": true, "and": true, "&": true, "de": true, "la": true, "von": true, "van": true, "del": true, "di": true, "da": true}
	subjectLeadingSkip = map[string]bool{
		"the": true, "a": true, "an": true, "in": true, "on": true, "at": true, "by": true,
		"for": true, "from": true, "to": true, "as": true, "its": true, "their": true,
		"this": true, "that": true, "these": true, "those": true, "both": true, "it": true,
		"they": true, "we": true, "he": true, "she": true, "you": true, "there": true,
		"which": true, "who": true, "what": true, "where": true, "when": true, "meanwhile": true,
		"however": true, "overall": true, "compared": true, "between": true, "while": true,
		"whereas": true, "but": true, "and": true, "yet": true, "then": true, "still": true,
		"if": true, "after": true, "before": true, "during": true, "since": true, "across": true,
		"among": true, "within": true, "over": true, "under": true, "into": true, "onto": true,
		"of": true, "with": true, "without": true, "per": true, "than": true, "also": true,
		"only": true, "just": true, "so": true, "such": true, "thus": true, "about": true,
	}
	subjectVerbBoundary = map[string]bool{
		"from": true, "to": true, "at": true, "by": true, "in": true, "of": true, "for": true,
		"on": true, "over": true, "during": true, "since": true, "after": true, "before": true,
		"versus": true, "vs": true, "compared": true, "with": true, "than": true,
		"is": true, "are": true, "was": true, "were": true, "be": true, "been": true, "being": true,
		"has": true, "have": true, "had": true, "goes": true, "go": true, "went": true, "gone": true,
		"rose": true, "rise": true, "rises": true, "rising": true, "fell": true, "fall": true,
		"falls": true, "falling": true, "dropped": true, "drop": true, "drops": true, "dropping": true,
		"increased": true, "increase": true, "increases": true, "grew": true, "grow": true,
		"grows": true, "grown": true, "declined": true, "decline": true, "declines": true,
		"climbed": true, "climb": true, "climbs": true, "slipped": true, "slip": true, "slips": true,
		"surged": true, "surge": true, "surges": true, "plunged": true, "plunge": true,
		"plunges": true, "jumped": true, "jump": true, "jumps": true, "gained": true, "gain": true,
		"gains": true, "lost": true, "lose": true, "loses": true, "cut": true, "cuts": true,
		"moved": true, "move": true, "moves": true, "changed": true, "change": true,
		"changes": true, "reached": true, "reach": true, "reaches": true, "hit": true, "hits": true,
		"stood": true, "stand": true, "stands": true, "stayed": true, "stay": true, "remained": true,
		"remain": true, "remains": true, "held": true, "hold": true, "holds": true, "posted": true,
		"post": true, "recorded": true, "record": true, "reported": true, "report": true,
		"saw": true, "see": true, "sees": true, "totaled": true, "total": true, "totals": true,
		"averaged": true, "average": true, "averages": true, "sat": true, "sit": true, "sits": true,
		"accounts": true, "account": true, "accounted": true, "represents": true, "represent": true,
		"represented": true, "makes": true, "make": true, "made": true, "shows": true, "show": true,
		"showed": true, "logged": true, "contains": true, "contained": true, "occupies": true,
		"occupied": true, "took": true, "take": true, "takes": true,
	}
)

func makeSubjectNameStop() map[string]bool {
	m := map[string]bool{}
	for word := range subjectLeadingSkip {
		m[word] = true
	}
	for _, word := range []string{"compared", "between", "overall", "meanwhile", "however", "first", "second", "third", "last", "next", "some", "many", "most", "more", "less", "all", "each", "one", "two", "three"} {
		m[word] = true
	}
	return m
}

func makeSubjectDateWords() map[string]bool {
	m := map[string]bool{}
	for _, word := range []string{
		"january", "february", "march", "april", "may", "june", "july", "august", "september",
		"october", "november", "december", "jan", "feb", "mar", "apr", "jun", "jul", "aug",
		"sep", "sept", "oct", "nov", "dec", "monday", "tuesday", "wednesday", "thursday",
		"friday", "saturday", "sunday", "q1", "q2", "q3", "q4",
	} {
		m[word] = true
	}
	return m
}

// reviewSubjects compares two plain sentences and returns a short reason when
// matching named subjects have clearly exchanged their numeric values.
func reviewSubjects(claim, source string) string {
	claimValues := subjectAssociations(claim)
	sourceValues := subjectAssociations(source)
	if len(claimValues) < 2 || len(sourceValues) < 2 {
		return ""
	}
	for name, claimValue := range claimValues {
		sourceValue, ok := sourceValues[name]
		if !ok || claimValue == sourceValue {
			continue
		}
		if subjectSwapPair(name, claimValue, claimValues, sourceValues) {
			return subjectSwapReason
		}
	}
	return ""
}

func subjectSwapPair(name, claimValue string, claimValues, sourceValues map[string]string) bool {
	for other, otherClaim := range claimValues {
		if other == name || sourceValues[other] != claimValue {
			continue
		}
		if otherClaim == sourceValues[name] {
			return true
		}
	}
	return false
}

func subjectAssociations(text string) map[string]string {
	out := map[string]string{}
	conflicts := map[string]bool{}
	for _, clause := range subjectClauses(subjectTokens(text)) {
		name, value, ok := subjectClauseValue(clause)
		if !ok {
			continue
		}
		if previous, exists := out[name]; exists && previous != value {
			conflicts[name] = true
		}
		out[name] = value
	}
	for name := range conflicts {
		delete(out, name)
	}
	return out
}

func subjectTokens(text string) []subjectToken {
	spans := subjectLexeme.FindAllStringIndex(text, -1)
	out := make([]subjectToken, 0, len(spans))
	for _, span := range spans {
		raw := text[span[0]:span[1]]
		tok := subjectToken{raw: raw, lower: strings.ToLower(raw), number: subjectNumberStart.MatchString(raw)}
		if !tok.number && raw != "" {
			r, _ := utf8.DecodeRuneInString(raw)
			tok.title = unicode.IsUpper(r)
		}
		out = append(out, tok)
	}
	return out
}

func subjectClauses(tokens []subjectToken) [][]subjectToken {
	var out [][]subjectToken
	start := 0
	for i, tok := range tokens {
		if !subjectClauseBreak(tok, tokens[start:i]) {
			continue
		}
		if i > start {
			out = append(out, tokens[start:i])
		}
		start = i + 1
	}
	if start < len(tokens) {
		out = append(out, tokens[start:])
	}
	return out
}

func subjectClauseBreak(tok subjectToken, current []subjectToken) bool {
	if tok.raw == ";" {
		return len(current) > 0
	}
	if tok.raw != "," && !subjectSplitWords[tok.lower] {
		return false
	}
	if !subjectHasNumber(current) {
		return false
	}
	if tok.lower == "and" && subjectBetweenPair(current) {
		return false
	}
	_, _, ok := subjectClauseValue(current)
	return ok
}

func subjectBetweenPair(tokens []subjectToken) bool {
	for _, tok := range tokens {
		if tok.lower == "between" {
			return true
		}
	}
	return false
}

func subjectHasNumber(tokens []subjectToken) bool {
	for _, tok := range tokens {
		if tok.number {
			return true
		}
	}
	return false
}

func subjectClauseValue(tokens []subjectToken) (string, string, bool) {
	start, end, value, ok := subjectClauseRange(tokens)
	if !ok {
		return "", "", false
	}
	name, ok := subjectClauseName(tokens, start, end)
	if !ok {
		return "", "", false
	}
	return name, value, true
}

func subjectClauseRange(tokens []subjectToken) (int, int, string, bool) {
	numbers := make([]int, 0, 2)
	for i, tok := range tokens {
		if tok.number {
			numbers = append(numbers, i)
		}
	}
	if len(numbers) == 0 {
		return 0, 0, "", false
	}
	if a, b, ok := subjectWordPair(tokens, numbers, "from", "to"); ok {
		return subjectPairValue(tokens, a, b)
	}
	if a, b, ok := subjectWordPair(tokens, numbers, "between", "and"); ok {
		return subjectPairValue(tokens, a, b)
	}
	if len(numbers) == 2 {
		return subjectPairValue(tokens, numbers[0], numbers[1])
	}
	if a, b, ok := subjectLinkedPair(tokens, numbers); ok {
		return subjectPairValue(tokens, a, b)
	}
	if len(numbers) == 1 {
		value := subjectNormalizeNumber(tokens[numbers[0]].raw)
		if value == "" {
			return 0, 0, "", false
		}
		return numbers[0], numbers[0], "1:" + value, true
	}
	return 0, 0, "", false
}

func subjectWordPair(tokens []subjectToken, numbers []int, startWord, endWord string) (int, int, bool) {
	for i, tok := range tokens {
		if tok.lower != startWord {
			continue
		}
		a := subjectNextNumber(numbers, i)
		if a < 0 {
			continue
		}
		end := subjectNextWord(tokens, endWord, a+1)
		if end < 0 {
			continue
		}
		b := subjectNextNumber(numbers, end)
		if b < 0 {
			continue
		}
		return a, b, true
	}
	return 0, 0, false
}

func subjectNextNumber(numbers []int, after int) int {
	for _, n := range numbers {
		if n > after {
			return n
		}
	}
	return -1
}

func subjectNextWord(tokens []subjectToken, word string, after int) int {
	for i := after; i < len(tokens); i++ {
		if tokens[i].lower == word {
			return i
		}
	}
	return -1
}

func subjectLinkedPair(tokens []subjectToken, numbers []int) (int, int, bool) {
	for i := 0; i+1 < len(numbers); i++ {
		a, b := numbers[i], numbers[i+1]
		if b-a > 3 {
			continue
		}
		for _, tok := range tokens[a+1 : b] {
			if subjectLinkWords[tok.lower] {
				return a, b, true
			}
		}
	}
	return 0, 0, false
}

func subjectPairValue(tokens []subjectToken, a, b int) (int, int, string, bool) {
	first := subjectNormalizeNumber(tokens[a].raw)
	second := subjectNormalizeNumber(tokens[b].raw)
	if first == "" || second == "" {
		return 0, 0, "", false
	}
	if first > second {
		first, second = second, first
	}
	return a, b, "2:" + first + ":" + second, true
}

func subjectNormalizeNumber(raw string) string {
	s := subjectNumberClean.Replace(strings.ToLower(strings.TrimSpace(raw)))
	if s == "" {
		return ""
	}
	value, err := strconv.ParseFloat(s, 64)
	if err != nil {
		return ""
	}
	return strconv.FormatFloat(value, 'f', -1, 64)
}

func subjectClauseName(tokens []subjectToken, rangeStart, rangeEnd int) (string, bool) {
	spans := subjectNameSpans(tokens)
	var before []subjectNameSpan
	for _, span := range spans {
		if span.end <= rangeStart {
			before = append(before, span)
		}
	}
	if len(before) == 1 {
		return subjectSpanName(tokens, before[0]), true
	}
	if len(before) > 1 {
		return "", false
	}
	for _, span := range spans {
		if span.start > rangeEnd {
			return subjectSpanName(tokens, span), true
		}
	}
	return subjectPhraseName(tokens, rangeStart, rangeEnd)
}

func subjectNameSpans(tokens []subjectToken) []subjectNameSpan {
	var spans []subjectNameSpan
	for i := 0; i < len(tokens); {
		if !subjectNameStart(tokens[i]) {
			i++
			continue
		}
		start := i
		i++
		for i < len(tokens) {
			if subjectNameStart(tokens[i]) {
				i++
				continue
			}
			if subjectNameConnect[tokens[i].lower] && i+1 < len(tokens) && subjectNameStart(tokens[i+1]) {
				i += 2
				continue
			}
			break
		}
		spans = append(spans, subjectNameSpan{start: start, end: i})
	}
	return spans
}

func subjectNameStart(tok subjectToken) bool {
	if tok.number || !tok.title {
		return false
	}
	return !subjectNameStop[tok.lower] && !subjectDateWord[tok.lower]
}

func subjectSpanName(tokens []subjectToken, span subjectNameSpan) string {
	words := make([]string, 0, span.end-span.start)
	for _, tok := range tokens[span.start:span.end] {
		words = append(words, tok.lower)
	}
	return strings.Join(words, " ")
}

func subjectPhraseName(tokens []subjectToken, rangeStart, rangeEnd int) (string, bool) {
	if rangeStart > 0 {
		if name, ok := subjectPhraseBefore(tokens[:rangeStart]); ok {
			return name, true
		}
	}
	if rangeEnd+1 < len(tokens) {
		return subjectPhraseAfter(tokens[rangeEnd+1:])
	}
	return "", false
}

const (
	subjectTake = iota
	subjectSkip
	subjectStop
)

func subjectPhraseBefore(tokens []subjectToken) (string, bool) {
	return subjectPhraseWords(tokens, true)
}

func subjectPhraseAfter(tokens []subjectToken) (string, bool) {
	return subjectPhraseWords(tokens, false)
}

func subjectPhraseWords(tokens []subjectToken, resetOnComma bool) (string, bool) {
	words := make([]string, 0, 4)
	for _, tok := range tokens {
		if tok.raw == "," || tok.raw == ";" {
			if resetOnComma {
				words = words[:0]
				continue
			}
			if len(words) > 0 {
				break
			}
			continue
		}
		if tok.number {
			continue
		}
		step := subjectPhraseStep(tok, len(words) > 0)
		if step == subjectStop {
			break
		}
		if step == subjectSkip {
			continue
		}
		words = append(words, tok.lower)
		if len(words) >= 5 {
			break
		}
	}
	return subjectValidPhrase(words)
}

func subjectPhraseStep(tok subjectToken, active bool) int {
	if subjectVerbBoundary[tok.lower] {
		if active || !subjectLeadingSkip[tok.lower] {
			return subjectStop
		}
		return subjectSkip
	}
	if !active && subjectLeadingSkip[tok.lower] {
		return subjectSkip
	}
	return subjectTake
}

func subjectValidPhrase(words []string) (string, bool) {
	if len(words) == 0 || len(words) > 5 {
		return "", false
	}
	for _, word := range words {
		if subjectPhraseBad[word] {
			return "", false
		}
	}
	return strings.Join(words, " "), true
}
