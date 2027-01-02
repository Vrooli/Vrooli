package prose

import (
	"context"
	"fmt"
	"regexp"
	"strings"
)

// A sourced technical article that is short is developed by appending small,
// validated explanations to its existing sections. This replaces whole-document
// rewrites, which lose facts and rarely converge on the requested length.
const (
	technicalSectionMaxIncrement  = 80
	maxTechnicalSectionIncrements = 8
	technicalExpansionCallBudget  = 12
	minTechnicalSectionProseWords = 8
	minTechnicalParagraphWords    = 12
)

type technicalTarget struct {
	Key   string
	Label string
	Point int
	Words int
}

type technicalHeadingMark struct {
	Start   int
	LineEnd int
	Title   string
	Closing bool
}

type technicalBlock struct {
	Start int
	Text  string
	Prose bool
}

var technicalClosingParagraph = regexp.MustCompile(`(?i)\b(?:before (?:you )?(?:tell|notify|share|publish|ship)|checklist|final check|what to check)\b`)

func technicalTargetedExpansion(r *Run, body string) bool {
	if !technicalExpansionApplies(r) || !technicalTargetedSource(r) {
		return false
	}
	return len(technicalSectionTargets(body)) > 0
}

// Targeted repair needs real supplied material. The request message alone is
// the brief, not a source, so do not spend local calls developing from it.
func technicalTargetedSource(r *Run) bool {
	if strings.TrimSpace(r.Request.Context) != "" {
		return true
	}
	return r.Evidence != nil || r.Material != nil
}

func (s *Studio) fitTechnicalArticleLength(ctx context.Context, r *Run, prompt writingPrompt, body string, w wordRange, count int) (string, error) {
	var err error
	body, count, err = s.developTechnicalSections(ctx, r, prompt, body, w, count)
	if err != nil {
		return body, err
	}
	if w.distance(count) > 0 {
		return body, lengthFailureError(r, w, count)
	}
	if !r.novelContractOK(body) {
		return body, fmt.Errorf("the chapter is missing its planned ending or required terms. The incomplete attempt is saved in this run")
	}
	return body, nil
}

func technicalIncrementAim(remaining int) int {
	if remaining <= technicalSectionMaxIncrement {
		return remaining
	}
	chunks := (remaining + technicalSectionMaxIncrement - 1) / technicalSectionMaxIncrement
	return (remaining + chunks - 1) / chunks
}

func (s *Studio) developTechnicalSections(ctx context.Context, r *Run, prompt writingPrompt, body string, w wordRange, count int) (string, int, error) {
	used := map[string]int{}
	allowed := technicalAllowedTargets(body)
	callsLeft := technicalExpansionCallBudget
	increments := 0
	for increments < maxTechnicalSectionIncrements && callsLeft > 0 && count < w.low {
		target, ok := technicalNextTarget(body, used, allowed)
		if !ok {
			break
		}
		aim := technicalIncrementAim((w.low+w.high)/2 - count)
		if aim < minTechnicalExpansionAim {
			break
		}
		next, n, accepted, calls, err := s.technicalTargetPass(ctx, r, prompt, body, w, count, target, aim, callsLeft)
		callsLeft -= calls
		if err != nil {
			return body, count, err
		}
		if !accepted {
			break
		}
		body, count = next, n
		used[target.Key]++
		increments++
	}
	return body, count, nil
}

// technicalTargetPass makes at most two attempts at one small insertion. The
// second attempt receives the validator's reason, matching the older repair.
func (s *Studio) technicalTargetPass(ctx context.Context, r *Run, prompt writingPrompt, body string, w wordRange, count int, target technicalTarget, aim, callsLeft int) (string, int, bool, int, error) {
	problem := ""
	calls := 0
	for attempt := 0; attempt < 2 && calls < callsLeft; attempt++ {
		addition, reason, err := s.technicalAddition(ctx, r, prompt, body, target.Point, aim, target.Label, problem)
		calls++
		if err != nil {
			return body, count, false, calls, err
		}
		if reason != "" {
			problem = reason
			r.recordLengthRepair(LengthRepairEvent{Kind: "expand", Outcome: "rejected", Reason: reason, Words: len(strings.Fields(addition))})
			continue
		}
		candidate := insertTechnicalPassage(body, target.Point, addition)
		n := r.draftWordCount(candidate)
		if w.distance(n) >= w.distance(count) {
			r.recordLengthRepair(LengthRepairEvent{Kind: "expand", Outcome: "rejected", Reason: "no local progress", Words: n - count})
			return body, count, false, calls, nil
		}
		r.recordLengthRepair(LengthRepairEvent{Kind: "expand", Outcome: "accepted", Words: n - count})
		return candidate, n, true, calls, nil
	}
	return body, count, false, calls, nil
}

func technicalAllowedTargets(body string) map[string]bool {
	allowed := map[string]bool{}
	for _, target := range technicalSectionTargets(body) {
		allowed[target.Key] = true
	}
	return allowed
}

func technicalNextTarget(body string, used map[string]int, allowed map[string]bool) (technicalTarget, bool) {
	var best technicalTarget
	found := false
	for _, target := range technicalSectionTargets(body) {
		if !allowed[target.Key] {
			continue
		}
		if !found || technicalTargetBetter(target, used[target.Key], best, used[best.Key]) {
			best, found = target, true
		}
	}
	return best, found
}

func technicalTargetBetter(a technicalTarget, aUsed int, b technicalTarget, bUsed int) bool {
	if aUsed != bUsed {
		return aUsed < bUsed
	}
	if a.Words != b.Words {
		return a.Words < b.Words
	}
	return a.Point < b.Point
}

func technicalSectionTargets(body string) []technicalTarget {
	headings, balanced := technicalHeadingMarks(body)
	if !balanced {
		return nil
	}
	if len(headings) <= 1 {
		return technicalParagraphTargets(body, headings)
	}
	return technicalHeadingTargets(body, headings)
}

func technicalHeadingMarks(body string) ([]technicalHeadingMark, bool) {
	var marks []technicalHeadingMark
	inFence, offset := false, 0
	for offset < len(body) {
		line := body[offset:]
		if nl := strings.IndexByte(line, '\n'); nl >= 0 {
			line = line[:nl+1]
		}
		clean := strings.TrimRight(line, "\r\n")
		if technicalFenceLine.MatchString(clean) {
			inFence = !inFence
		} else if !inFence && (technicalHeadingLine.MatchString(clean) || technicalBoldHeading.MatchString(clean)) {
			marks = append(marks, technicalHeadingMark{
				Start:   offset,
				LineEnd: offset + len(line),
				Title:   strings.TrimSpace(strings.TrimLeft(strings.TrimSpace(clean), "#* ")),
				Closing: technicalClosingHeading.MatchString(clean),
			})
		}
		offset += len(line)
	}
	return marks, !inFence
}

func technicalHeadingTargets(body string, headings []technicalHeadingMark) []technicalTarget {
	var targets []technicalTarget
	if headings[0].Start > 0 {
		if target, ok := technicalPreambleTarget(body, headings[0].Start); ok {
			targets = append(targets, target)
		}
	}
	for i, heading := range headings {
		if heading.Closing {
			continue
		}
		end := len(body)
		if i+1 < len(headings) {
			end = headings[i+1].Start
		}
		content := body[heading.LineEnd:end]
		if technicalProseWordCount(content) < minTechnicalSectionProseWords {
			continue
		}
		targets = append(targets, technicalTarget{
			Key:   "section:" + strings.ToLower(heading.Title),
			Label: heading.Title,
			Point: end,
			Words: technicalProseWordCount(content),
		})
	}
	return targets
}

func technicalPreambleTarget(body string, end int) (technicalTarget, bool) {
	content := body[:end]
	if technicalProseWordCount(content) < minTechnicalParagraphWords {
		return technicalTarget{}, false
	}
	return technicalTarget{
		Key:   "preamble",
		Label: "opening section",
		Point: end,
		Words: technicalProseWordCount(content),
	}, true
}

func technicalParagraphTargets(body string, headings []technicalHeadingMark) []technicalTarget {
	blocks := technicalBlocks(body)
	closing := closingHeadingAt(headings, 0)
	var targets []technicalTarget
	for i, block := range blocks {
		if heading, ok := headingBlock(headings, block.Start); ok {
			closing = heading.Closing
			continue
		}
		if closing || !block.Prose {
			continue
		}
		point := len(body)
		if i+1 < len(blocks) {
			point = blocks[i+1].Start
		}
		if !technicalEligibleParagraph(block.Text) {
			continue
		}
		targets = append(targets, technicalTarget{
			Key:   "para:" + technicalAnchor(block.Text),
			Label: technicalParagraphLabel(block.Text),
			Point: point,
			Words: technicalProseWordCount(block.Text),
		})
	}
	return targets
}

func closingHeadingAt(headings []technicalHeadingMark, index int) bool {
	return len(headings) > index && headings[index].Start == 0 && headings[index].Closing
}

func headingBlock(headings []technicalHeadingMark, start int) (technicalHeadingMark, bool) {
	for _, heading := range headings {
		if heading.Start == start {
			return heading, true
		}
	}
	return technicalHeadingMark{}, false
}

func technicalEligibleParagraph(text string) bool {
	trimmed := strings.TrimSpace(text)
	if technicalClosingParagraph.MatchString(trimmed) || strings.HasSuffix(trimmed, ":") {
		return false
	}
	return technicalProseWordCount(trimmed) >= minTechnicalParagraphWords
}

func technicalProseWordCount(text string) int {
	plain := inlineCodeSpan.ReplaceAllString(text, " ")
	plain = regexp.MustCompile("(?m)^[ \t]{0,3}(?:#{1,6}[ \t]+|[-*+][ \t]+|[0-9]+[.)][ \t]+|\\|).*$").ReplaceAllString(plain, " ")
	return len(strings.Fields(plain))
}

func technicalAnchor(text string) string {
	words := strings.Fields(strings.ToLower(text))
	if len(words) > 8 {
		words = words[:8]
	}
	return strings.Join(words, " ")
}

func technicalParagraphLabel(text string) string {
	words := strings.Fields(strings.TrimSpace(text))
	if len(words) > 10 {
		words = words[:10]
	}
	return strings.Join(words, " ")
}

func technicalBlocks(body string) []technicalBlock {
	var blocks []technicalBlock
	inFence, offset := false, 0
	var current *technicalBlock
	for offset < len(body) {
		line := technicalReadLine(body, offset)
		start := offset
		offset += len(line)
		clean := strings.TrimRight(line, "\r\n")
		if technicalFenceLine.MatchString(clean) {
			flushTechnicalBlock(&blocks, &current)
			if !inFence {
				current = &technicalBlock{Start: start, Text: line}
				inFence = true
			} else {
				blocks = append(blocks, technicalBlock{Start: start, Text: strings.TrimSpace(line)})
				inFence = false
			}
			continue
		}
		if inFence {
			if current != nil {
				current.Text += line
			}
			continue
		}
		appendTechnicalLine(&blocks, &current, start, clean, line)
	}
	flushTechnicalBlock(&blocks, &current)
	return blocks
}

func technicalReadLine(body string, offset int) string {
	line := body[offset:]
	if nl := strings.IndexByte(line, '\n'); nl >= 0 {
		return line[:nl+1]
	}
	return line
}

func appendTechnicalLine(blocks *[]technicalBlock, current **technicalBlock, start int, clean, line string) {
	trimmed := strings.TrimSpace(clean)
	if trimmed == "" {
		flushTechnicalBlock(blocks, current)
		return
	}
	if technicalHeadingLine.MatchString(clean) || technicalBoldHeading.MatchString(clean) || technicalBlockLine.MatchString(clean) {
		flushTechnicalBlock(blocks, current)
		*blocks = append(*blocks, technicalBlock{Start: start, Text: trimmed})
		return
	}
	if *current == nil {
		*current = &technicalBlock{Start: start, Prose: true}
	}
	(*current).Text += line
}

func flushTechnicalBlock(blocks *[]technicalBlock, current **technicalBlock) {
	if *current == nil {
		return
	}
	(*current).Text = strings.TrimSpace((*current).Text)
	*blocks = append(*blocks, **current)
	*current = nil
}
