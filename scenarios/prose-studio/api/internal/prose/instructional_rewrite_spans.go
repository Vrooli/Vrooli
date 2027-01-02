package prose

import (
	"errors"
	"fmt"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"unicode"
)

func fencedBlocks(text string) []string {
	var blocks []string
	var current []string
	inFence := false
	for _, line := range strings.Split(text, "\n") {
		if strings.HasPrefix(strings.TrimSpace(line), "```") {
			if !inFence {
				inFence = true
				current = []string{line}
				continue
			}
			current = append(current, line)
			blocks = append(blocks, strings.Join(current, "\n"))
			current, inFence = nil, false
			continue
		}
		if inFence {
			current = append(current, line)
		}
	}
	if inFence && len(current) > 0 {
		blocks = append(blocks, strings.Join(current, "\n"))
	}
	return blocks
}

func rewritePaths(text string) []string {
	stripped := rewriteURL.ReplaceAllString(text, " ")
	return rewritePath.FindAllString(stripped, -1)
}

func appendRewriteSpans(spans []rewriteSpanRange, text string, re *regexp.Regexp) []rewriteSpanRange {
	for _, loc := range re.FindAllStringIndex(text, -1) {
		end := loc[1]
		for end > loc[0] && strings.ContainsRune(".,;:!?", rune(text[end-1])) {
			end--
		}
		if end > loc[0] {
			spans = append(spans, rewriteSpanRange{loc[0], end})
		}
	}
	return spans
}

func sortRewriteSpanRanges(spans []rewriteSpanRange) {
	sort.Slice(spans, func(i, j int) bool {
		if spans[i].start != spans[j].start {
			return spans[i].start < spans[j].start
		}
		return spans[i].end > spans[j].end
	})
}

func mergeRewriteSpans(spans []rewriteSpanRange, includeBoundary bool) []rewriteSpanRange {
	var merged []rewriteSpanRange
	for _, span := range spans {
		if span.start >= span.end {
			continue
		}
		if len(merged) > 0 && (span.start < merged[len(merged)-1].end || (includeBoundary && span.start <= merged[len(merged)-1].end)) {
			if span.end > merged[len(merged)-1].end {
				merged[len(merged)-1].end = span.end
			}
			continue
		}
		merged = append(merged, span)
	}
	return merged
}

func rewriteProtectedSpans(text string) []rewriteSpanRange {
	var spans []rewriteSpanRange
	for _, re := range []*regexp.Regexp{rewriteInstructionSpan, rewriteQuoted, rewriteURL, rewritePath, rewriteNumberAnchor} {
		spans = appendRewriteSpans(spans, text, re)
	}
	sortRewriteSpanRanges(spans)
	return mergeRewriteSpans(spans, false)
}

func maskInstructionalSentence(sentence string) (string, []string) {
	spans := rewriteProtectedSpans(sentence)
	if len(spans) == 0 {
		return sentence, nil
	}
	var b strings.Builder
	originals := make([]string, 0, len(spans))
	pos := 0
	for _, span := range spans {
		b.WriteString(sentence[pos:span.start])
		originals = append(originals, sentence[span.start:span.end])
		fmt.Fprintf(&b, "@@P%d@@", len(originals))
		pos = span.end
	}
	b.WriteString(sentence[pos:])
	return b.String(), originals
}

func restoreInstructionalSentence(edited string, originals []string) (string, error) {
	matches := rewritePlaceholder.FindAllStringSubmatchIndex(edited, -1)
	if len(matches) != len(originals) || strings.Count(edited, "@@P") != len(originals) {
		return "", errors.New("protected item placeholder changed")
	}
	for i, match := range matches {
		number, err := strconv.Atoi(edited[match[2]:match[3]])
		if err != nil || number != i+1 {
			return "", errors.New("protected items changed order")
		}
	}
	restored := edited
	for i, original := range originals {
		restored = strings.ReplaceAll(restored, fmt.Sprintf("@@P%d@@", i+1), original)
	}
	return restored, nil
}

func rewriteEndsWithAbbreviation(text string, dot int) bool {
	start := dot
	for start > 0 {
		c := text[start-1]
		if (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || c == '.' {
			start--
			continue
		}
		break
	}
	token := strings.ToLower(text[start:dot])
	if token == "" {
		return false
	}
	switch token {
	case "e.g", "i.e", "etc", "vs", "mr", "mrs", "ms", "dr", "prof", "sr", "jr", "st", "no", "fig", "dept", "inc", "ltd", "approx", "eg", "ie":
		return true
	}
	return strings.Contains(token, ".") && len(strings.Trim(token, ".")) <= 3
}

func isRewriteSentenceTerminator(c byte) bool {
	return c == '.' || c == '!' || c == '?'
}

func isRewriteClosingDelimiter(c byte) bool {
	return c == '"' || c == '\'' || c == ')' || c == ']'
}

func rewriteSentenceEnd(text string, i int) (int, bool) {
	j := i + 1
	for j < len(text) && isRewriteSentenceTerminator(text[j]) {
		j++
	}
	for j < len(text) && isRewriteClosingDelimiter(text[j]) {
		j++
	}
	return j, j == len(text) || text[j] == ' ' || text[j] == '\t'
}

func appendRewriteSentenceSpan(out []rewriteSpanRange, text string, start, end int) []rewriteSpanRange {
	for start < end && (text[start] == ' ' || text[start] == '\t') {
		start++
	}
	for end > start && (text[end-1] == ' ' || text[end-1] == '\t') {
		end--
	}
	if start < end {
		out = append(out, rewriteSpanRange{start, end})
	}
	return out
}

func splitRewriteSentences(text string) []rewriteSpanRange {
	var out []rewriteSpanRange
	start := 0
	for i := 0; i < len(text); {
		c := text[i]
		if !isRewriteSentenceTerminator(c) {
			i++
			continue
		}
		j, boundary := rewriteSentenceEnd(text, i)
		if !boundary {
			i = j
			continue
		}
		if c == '.' && rewriteEndsWithAbbreviation(text, i) {
			i = j
			continue
		}
		out = appendRewriteSentenceSpan(out, text, start, j)
		start = j
		i = j
	}
	return appendRewriteSentenceSpan(out, text, start, len(text))
}

func rewriteSentenceEditable(sentence string) bool {
	if strings.ContainsAny(sentence, "\r\n") {
		return false
	}
	masked, _ := maskInstructionalSentence(sentence)
	if rewritePrivacyTerm.MatchString(masked) {
		return false
	}
	words := rewriteWord.FindAllString(rewritePlaceholder.ReplaceAllString(masked, " "), -1)
	if len(words) < 1 || len(rewriteWord.FindAllString(sentence, -1)) < 2 {
		return false
	}
	for _, word := range words {
		for _, r := range word {
			if unicode.IsLetter(r) {
				return true
			}
		}
	}
	return false
}

func consumeRewriteInstructionalMarker(rest string) (int, string) {
	if strings.HasPrefix(rest, ">") {
		consumed := 1
		if len(rest) > 1 && (rest[1] == ' ' || rest[1] == '\t') {
			consumed++
		}
		return consumed, rest[consumed:]
	}
	if loc := rewriteListMarker.FindStringIndex(rest); loc != nil && loc[0] == 0 {
		return loc[1], rest[loc[1]:]
	}
	return 0, rest
}

func instructionalLinePrefix(line string) (int, string, bool) {
	trimmedLeft := strings.TrimLeft(line, " \t")
	if strings.HasPrefix(trimmedLeft, "#") || strings.HasPrefix(trimmedLeft, "|") || rewriteHorizontalRule.MatchString(trimmedLeft) {
		return 0, "", false
	}
	prefix := len(line) - len(trimmedLeft)
	rest := trimmedLeft
	for {
		consumed, next := consumeRewriteInstructionalMarker(rest)
		if consumed == 0 {
			break
		}
		prefix += consumed
		rest = next
	}
	if strings.TrimSpace(rest) == "" {
		return 0, "", false
	}
	return prefix, rest, true
}

func instructionalEditCandidates(source string) []rewriteSentence {
	var out []rewriteSentence
	inFence := false
	offset := 0
	for _, line := range strings.Split(source, "\n") {
		lineStart := offset
		offset += len(line) + 1
		analysis := strings.TrimSuffix(line, "\r")
		trimmedLeft := strings.TrimLeft(analysis, " \t")
		if strings.HasPrefix(trimmedLeft, "```") {
			inFence = !inFence
			continue
		}
		if inFence || trimmedLeft == "" {
			continue
		}
		prefix, rest, ok := instructionalLinePrefix(analysis)
		if !ok {
			continue
		}
		for _, span := range splitRewriteSentences(rest) {
			text := rest[span.start:span.end]
			if !rewriteSentenceEditable(text) {
				continue
			}
			masked, originals := maskInstructionalSentence(text)
			out = append(out, rewriteSentence{
				ID:        fmt.Sprintf("s%d", len(out)+1),
				Start:     lineStart + prefix + span.start,
				End:       lineStart + prefix + span.end,
				Text:      text,
				Masked:    masked,
				Originals: originals,
			})
		}
	}
	return out
}

func formatInstructionalEditsQuery(candidates []rewriteSentence) string {
	var b strings.Builder
	b.WriteString("Editable sentences:\n")
	added := 0
	for _, candidate := range candidates {
		line := fmt.Sprintf("[%s] %s\n", candidate.ID, candidate.Masked)
		if added > 0 && (added >= 60 || b.Len()+len(line) > 8000) {
			break
		}
		b.WriteString(line)
		added++
	}
	return strings.TrimRight(b.String(), "\n")
}

func appendFencedBlockSpans(spans []rewriteSpanRange, text string) []rewriteSpanRange {
	inFence, fenceStart, offset := false, 0, 0
	for _, line := range strings.Split(text, "\n") {
		if strings.HasPrefix(strings.TrimSpace(line), "```") {
			if !inFence {
				inFence, fenceStart = true, offset
			} else {
				spans = append(spans, rewriteSpanRange{fenceStart, offset + len(line)})
				inFence = false
			}
		}
		offset += len(line) + 1
	}
	if inFence {
		spans = append(spans, rewriteSpanRange{fenceStart, len(text)})
	}
	return spans
}

func rewriteGradeSpans(text string) []rewriteSpanRange {
	var spans []rewriteSpanRange
	for _, re := range []*regexp.Regexp{rewriteInstructionSpan, rewriteQuoted, rewriteURL, rewritePath} {
		spans = appendRewriteSpans(spans, text, re)
	}
	spans = appendFencedBlockSpans(spans, text)
	sortRewriteSpanRanges(spans)
	return mergeRewriteSpans(spans, true)
}

// instructionalGradeText masks spans that are compared exactly by this file
// before handing text to the frozen rewrite_v2 grader. This keeps the grader's
// anchored-qualifier and label checks from matching underscores inside code
// identifiers across sentence boundaries, and makes sentence-start capitalization
// after a split orthographic rather than a qualifier change.
func instructionalGradeText(text string) string {
	spans := rewriteGradeSpans(text)
	var b strings.Builder
	pos := 0
	for _, span := range spans {
		b.WriteString(strings.ToLower(text[pos:span.start]))
		b.WriteString(" x ")
		pos = span.end
	}
	b.WriteString(strings.ToLower(text[pos:]))
	return b.String()
}

func rewriteIsSubstantiveSplit(original, edited string) bool {
	return original != edited && len(splitRewriteSentences(edited)) > len(splitRewriteSentences(original))
}

func rewriteWordsEqual(original, edited string) bool {
	return slices.Equal(
		rewriteWord.FindAllString(strings.ToLower(original), -1),
		rewriteWord.FindAllString(strings.ToLower(edited), -1),
	)
}

func structureMarkers(text string) []string {
	var markers []string
	for _, line := range strings.Split(text, "\n") {
		trimmed := strings.TrimLeft(line, " \t")
		if strings.HasPrefix(trimmed, "```") {
			markers = append(markers, "```")
			continue
		}
		if match := rewriteLineStart.FindString(trimmed); match != "" {
			markers = append(markers, match)
		}
	}
	return markers
}
