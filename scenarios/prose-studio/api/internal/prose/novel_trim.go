package prose

import "strings"

// novelSplitTransport separates an explicitly requested CLI delimiter from the
// prose. Only a terminal delimiter requested by the brief is transport.
func novelSplitTransport(body string, contract novelContract) (content, suffix string) {
	trimmed := strings.TrimSpace(body)
	if contract.delimiter == "" {
		return trimmed, ""
	}
	if strings.HasSuffix(trimmed, contract.delimiter) {
		return strings.TrimSpace(strings.TrimSuffix(trimmed, contract.delimiter)), "\n" + contract.delimiter
	}
	return trimmed, ""
}

// novelEnsureTransport attaches the exact requested terminal delimiter when a
// complete chapter is otherwise valid. It validates the full contract after
// attachment and never repairs incomplete prose.
func novelEnsureTransport(body string, contract novelContract) (string, bool) {
	if contract.delimiter == "" || strings.Contains(body, "[[END ") {
		return body, false
	}
	trimmed := strings.TrimSpace(body)
	if contract.ending != "" {
		if !strings.HasSuffix(trimmed, contract.ending) || strings.Count(trimmed, contract.ending) != 1 {
			return body, false
		}
	} else if novelIncompleteTailReason(trimmed) != "" {
		return body, false
	}
	candidate := trimmed + "\n" + contract.delimiter
	if !contract.ok(candidate) {
		return body, false
	}
	return candidate, true
}

// trimNovelChapter shortens an overlong chapter by removing whole paragraphs
// or complete trailing sentences. It preserves the opening, the closing
// outcome, the exact closing line, required terms and transport delimiter. It
// never cuts inside a sentence or drops below the requested minimum.
func (r *Run) trimNovelChapter(body string, contract novelContract, w wordRange, count int) (string, bool) {
	content, suffix := novelSplitTransport(body, contract)
	if strings.TrimSpace(content) == "" {
		return body, false
	}
	paras := novelTrimParagraphs(content)
	if len(paras) == 0 {
		return body, false
	}
	state := novelTrimState{r: r, contract: contract, w: w, suffix: suffix}
	paras, current, changed := state.shrink(paras, count, novelTrimProtected(contract, len(paras)))
	if !changed {
		return body, false
	}
	candidate := state.assemble(paras)
	if current <= 0 {
		current = r.draftWordCount(candidate)
	}
	if current >= count || current > w.high || !contract.ok(candidate) {
		return body, false
	}
	return candidate, true
}

func novelTrimParagraphs(content string) []string {
	rawParas := novelParagraphBreak.Split(content, -1)
	paras := make([]string, 0, len(rawParas))
	for _, p := range rawParas {
		if p = strings.TrimSpace(p); p != "" {
			paras = append(paras, p)
		}
	}
	return paras
}

func novelTrimProtected(contract novelContract, paraCount int) int {
	if contract.ending != "" && paraCount >= 3 {
		return 2
	}
	return 1
}

type novelTrimState struct {
	r        *Run
	contract novelContract
	w        wordRange
	suffix   string
}

func (t novelTrimState) assemble(paras []string) string {
	return strings.Join(paras, "\n\n") + t.suffix
}

func (t novelTrimState) shrink(paras []string, current, protected int) ([]string, int, bool) {
	changed := false
	for current > t.w.high {
		if next, n, ok := t.removeParagraph(paras, current, protected); ok {
			paras, current, changed = next, n, true
			continue
		}
		next, n, ok := t.trimTrailingSentence(paras, protected)
		if !ok {
			break
		}
		paras, current, changed = next, n, true
	}
	return paras, current, changed
}

func (t novelTrimState) removeParagraph(paras []string, current, protected int) ([]string, int, bool) {
	for i := len(paras) - 1; i >= 1; i-- {
		if i >= len(paras)-protected {
			continue
		}
		next := append(append([]string{}, paras[:i]...), paras[i+1:]...)
		candidate := t.assemble(next)
		n := t.r.draftWordCount(candidate)
		if n < t.w.low || n >= current || !t.contract.ok(candidate) {
			continue
		}
		return next, n, true
	}
	return nil, 0, false
}

func (t novelTrimState) trimTrailingSentence(paras []string, protected int) ([]string, int, bool) {
	for i := len(paras) - 1; i >= 0; i-- {
		if i >= len(paras)-protected {
			continue
		}
		if next, n, ok := t.trimParagraph(paras, i); ok {
			return next, n, true
		}
	}
	return nil, 0, false
}

func (t novelTrimState) trimParagraph(paras []string, i int) ([]string, int, bool) {
	p := paras[i]
	bounds := novelSentenceBoundaries(p)
	if len(bounds) == 0 {
		return nil, 0, false
	}
	for b := len(bounds) - 1; b >= 0; b-- {
		prefix := strings.TrimSpace(p[:bounds[b]])
		if prefix == "" || prefix == strings.TrimSpace(p) {
			continue
		}
		if !novelEndsWithPunctuation(prefix) || !novelQuotesBalanced(prefix) {
			continue
		}
		next := append([]string{}, paras...)
		next[i] = prefix
		candidate := t.assemble(next)
		n := t.r.draftWordCount(candidate)
		if n > t.w.high {
			continue
		}
		if n < t.w.low {
			break
		}
		if !t.contract.ok(candidate) {
			continue
		}
		return next, n, true
	}
	return nil, 0, false
}
