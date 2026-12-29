package prose

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"
)

func auditDigest(text string) string {
	sum := sha256.Sum256([]byte(text))
	return hex.EncodeToString(sum[:])
}

type auditHeading struct {
	title             string
	start, next, line int
}

func extractAuditChapter(text string, plan manuscriptAuditPlan, which int) (auditChapterWindow, error) {
	if which < 1 || which > len(plan.Chapters) {
		return auditChapterWindow{}, fmt.Errorf("unknown chapter %d", which)
	}
	headings := auditMarkdownHeadings(text)
	target := plan.Chapters[which-1].Title
	index := findAuditHeading(headings, target)
	if index < 0 {
		return auditChapterWindow{}, fmt.Errorf("chapter %d heading %q was not found as a Markdown '## %s' heading", which, target, target)
	}
	h := headings[index]
	end := len(text)
	if index+1 < len(headings) {
		end = headings[index+1].start
	}
	return auditChapterWindow{Index: which, Title: target, HeadingLine: h.line, BodyStartByte: h.next, Body: text[h.next:end]}, nil
}

func auditMarkdownHeadings(text string) []auditHeading {
	headings := []auditHeading{}
	pos, line := 0, 1
	for pos <= len(text) {
		offset := strings.IndexByte(text[pos:], '\n')
		end, next := len(text), len(text)
		if offset >= 0 {
			end, next = pos+offset, pos+offset+1
		}
		raw := strings.TrimSuffix(text[pos:end], "\r")
		if strings.HasPrefix(raw, "## ") {
			headings = append(headings, auditHeading{strings.TrimSpace(raw[3:]), pos, next, line})
		}
		if offset < 0 {
			break
		}
		pos, line = next, line+1
	}
	return headings
}

func findAuditHeading(headings []auditHeading, target string) int {
	for i, h := range headings {
		if h.title == target {
			return i
		}
	}
	return -1
}

func manuscriptPlanFields(plan manuscriptAuditPlan) []auditPlanField {
	fields := []auditPlanField{{"title", plan.Title}, {"situation", plan.Situation}, {"audience", plan.Audience}, {"purpose", plan.Purpose}, {"continuity", plan.Continuity}}
	for i, c := range plan.Chapters {
		prefix := fmt.Sprintf("chapters[%d]", i+1)
		fields = append(fields,
			auditPlanField{prefix + ".title", c.Title},
			auditPlanField{prefix + ".brief", c.Brief},
			auditPlanField{prefix + ".carry", c.Carry},
			auditPlanField{prefix + ".ending", c.Ending},
		)
		for j, anchor := range c.Anchors {
			fields = append(fields, auditPlanField{fmt.Sprintf("%s.anchors[%d]", prefix, j+1), anchor})
		}
	}
	return fields
}

func findAuditPlanQuote(fields []auditPlanField, rawPlan, quote string) (string, string, int, bool) {
	for _, field := range fields {
		if start, end, ok := locateAuditQuote(field.Value, quote); ok {
			original := strings.TrimSpace(field.Value[start:end])
			line := 0
			if pos := strings.Index(rawPlan, original); pos >= 0 {
				line = auditLineAt(rawPlan, pos)
			}
			return field.Name, original, line, true
		}
	}
	return "", "", 0, false
}

func locateAuditQuote(text, quote string) (int, int, bool) {
	q := strings.TrimSpace(quote)
	if !auditQuoteUsable(q) {
		return 0, 0, false
	}
	if pos := strings.Index(text, q); pos >= 0 {
		return pos, pos + len(q), true
	}
	qRunes, _, _ := auditNormalizedRunes(q)
	if len(qRunes) == 0 {
		return 0, 0, false
	}
	textRunes, starts, ends := auditNormalizedRunes(text)
	for i := 0; i+len(qRunes) <= len(textRunes); i++ {
		match := true
		for j := range qRunes {
			if textRunes[i+j] != qRunes[j] {
				match = false
				break
			}
		}
		if match {
			return starts[i], ends[i+len(qRunes)-1], true
		}
	}
	return 0, 0, false
}

func auditQuoteUsable(q string) bool {
	if len([]rune(q)) < 8 || len(strings.Fields(q)) < 2 {
		return false
	}
	return true
}

func auditNormalizedRunes(s string) ([]rune, []int, []int) {
	var out []rune
	var starts, ends []int
	pendingSpace, spaceStart := false, 0
	for i, r := range s {
		if unicode.IsSpace(r) {
			if !pendingSpace {
				spaceStart = i
			}
			pendingSpace = true
			continue
		}
		if pendingSpace && len(out) > 0 {
			out = append(out, ' ')
			starts = append(starts, spaceStart)
			ends = append(ends, spaceStart+1)
		}
		pendingSpace = false
		out = append(out, r)
		starts = append(starts, i)
		ends = append(ends, i+utf8.RuneLen(r))
	}
	return out, starts, ends
}

func auditLineAt(text string, offset int) int {
	if offset < 0 {
		offset = 0
	}
	if offset > len(text) {
		offset = len(text)
	}
	return 1 + strings.Count(text[:offset], "\n")
}
