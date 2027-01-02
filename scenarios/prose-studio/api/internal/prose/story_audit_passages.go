package prose

import (
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"
)

const auditPassageMaxRunes = 440

type auditPassage struct {
	ID        string
	Source    string
	Field     string
	Text      string
	Start     int
	End       int
	Paragraph int
	Part      int
	Parts     int
}

const auditSchema = `{"type":"object","additionalProperties":false,"properties":{"findings":{"type":"array","maxItems":12,"items":{"type":"object","additionalProperties":false,"properties":{"kind":{"type":"string"},"severity":{"type":"string","enum":["blocking","major","minor"]},"summary":{"type":"string"},"explanation":{"type":"string"},"actualPassageId":{"type":"string","pattern":"^C[1-9][0-9]*$"},"planPassageId":{"type":"string","pattern":"^P[1-9][0-9]*$"}},"required":["kind","severity","summary","explanation","actualPassageId","planPassageId"]}}},"required":["findings"]}`

const auditInstruction = `Compare only the supplied chapter passages with the supplied plan passages. Report direct semantic contradictions only: a character acting after death, wrong age or date, impossible chronology, wrong role, identity, name or gender, wrong object, setting or place, wrong count or measurement, or a character knowing something that contradicts the plan. Report a finding only when the selected chapter passage and plan passage cannot both be true; do not flag a more precise figure that is consistent with the plan's approximation. Equal counts or matching numbers, and matching gender, identity, date, role or place, are compatible and must not be reported. Skip prose style, grammar, pacing, repetition, word count, missing anchors, missing scenes, and anything not contradicted by both texts. Do not propose rewrites or approve the work. For each finding, actualPassageId must be one bracketed ID from CHAPTER PASSAGES (for example C1); planPassageId must be one bracketed ID from PLAN PASSAGES (for example P1). Use only the passage IDs shown in the supplied tables, prefer the single passage containing the decisive contradictory statement, and never invent quotes, copy passage text into ID fields, or reference an ID that is not listed. The host will copy exact quotes, line offsets and plan fields from the selected passages; do not return quotes. Use severity blocking for a direct identity, death or chronology contradiction, major for another clear contradiction, minor for a small factual mismatch. Return only the JSON object requested by the schema.`

func buildAuditChapterPassages(window auditChapterWindow) []auditPassage {
	spans := auditParagraphSpans(window.Body)
	out := make([]auditPassage, 0, len(spans))
	for paragraph, span := range spans {
		parts := auditSplitPassageSpans(window.Body, span)
		for part, split := range parts {
			out = append(out, auditPassage{
				ID: fmt.Sprintf("C%d", len(out)+1), Source: fmt.Sprintf("chapter:%d", window.Index),
				Text: window.Body[split[0]:split[1]], Start: split[0], End: split[1],
				Paragraph: paragraph + 1, Part: part + 1, Parts: len(parts),
			})
		}
	}
	return out
}

func buildAuditPlanPassages(fields []auditPlanField, chapter int) []auditPassage {
	visible := auditVisiblePlanFields(fields, chapter)
	out := []auditPassage{}
	for _, field := range visible {
		spans := auditParagraphSpans(field.Value)
		for paragraph, span := range spans {
			parts := auditSplitPassageSpans(field.Value, span)
			for part, split := range parts {
				out = append(out, auditPassage{
					ID: fmt.Sprintf("P%d", len(out)+1), Source: "plan:" + field.Name,
					Field: field.Name, Text: field.Value[split[0]:split[1]],
					Start: split[0], End: split[1],
					Paragraph: paragraph + 1, Part: part + 1, Parts: len(parts),
				})
			}
		}
	}
	return out
}

func auditVisiblePlanFields(fields []auditPlanField, chapter int) []auditPlanField {
	prefix := fmt.Sprintf("chapters[%d]", chapter)
	allowed := map[string]bool{
		"title": true, "continuity": true,
		prefix + ".title": true, prefix + ".brief": true,
		prefix + ".carry": true, prefix + ".ending": true,
	}
	visible := make([]auditPlanField, 0, 6)
	for _, field := range fields {
		if allowed[field.Name] {
			visible = append(visible, field)
		}
	}
	return visible
}

func auditPlanFieldLabel(name string, chapter int) string {
	prefix := fmt.Sprintf("chapters[%d].", chapter)
	switch {
	case name == "title":
		return "PLAN TITLE"
	case name == "continuity":
		return "PLAN CONTINUITY AND LEDGER"
	case name == prefix+"title":
		return fmt.Sprintf("PLANNED CHAPTER %d TITLE", chapter)
	case name == prefix+"brief":
		return fmt.Sprintf("PLANNED CHAPTER %d BRIEF", chapter)
	case name == prefix+"carry":
		return fmt.Sprintf("PLANNED CHAPTER %d CARRY", chapter)
	case name == prefix+"ending":
		return fmt.Sprintf("PLANNED CHAPTER %d ENDING", chapter)
	default:
		return "PLAN FIELD " + name
	}
}

func auditQuery(plan manuscriptAuditPlan, window auditChapterWindow) string {
	fields := manuscriptPlanFields(plan)
	var b strings.Builder
	b.WriteString("PLAN PASSAGES (select planPassageId from these bracketed IDs):\n")
	for _, p := range buildAuditPlanPassages(fields, window.Index) {
		fmt.Fprintf(&b, "\n[%s] source=%s label=%q field=%s paragraph=%d part=%d/%d\n%s\n",
			p.ID, p.Source, auditPlanFieldLabel(p.Field, window.Index), p.Field, p.Paragraph, p.Part, p.Parts, p.Text)
	}
	fmt.Fprintf(&b, "\nCHAPTER PASSAGES (select actualPassageId from these bracketed IDs):\nCHAPTER %d source=chapter:%d\n", window.Index, window.Index)
	for _, p := range buildAuditChapterPassages(window) {
		fmt.Fprintf(&b, "\n[%s] source=%s chapter=%d paragraph=%d part=%d/%d\n%s\n",
			p.ID, p.Source, window.Index, p.Paragraph, p.Part, p.Parts, p.Text)
	}
	return b.String()
}

func auditSplitPassageSpans(text string, span [2]int) [][2]int {
	part := text[span[0]:span[1]]
	if utf8.RuneCountInString(part) <= auditPassageMaxRunes {
		return [][2]int{span}
	}
	runes := []rune(part)
	offsets := auditRuneOffsets(part)
	out := [][2]int{}
	from := 0
	for len(runes)-from > auditPassageMaxRunes {
		cut := auditPassageCut(runes, from, from+auditPassageMaxRunes)
		if cut <= from {
			cut = from + auditPassageMaxRunes
		}
		out = appendAuditPassageSpan(out, text, span[0]+offsets[from], span[0]+offsets[cut])
		from = auditSkipPassageSpace(runes, cut)
	}
	if from < len(runes) {
		out = appendAuditPassageSpan(out, text, span[0]+offsets[from], span[0]+offsets[len(runes)])
	}
	return out
}

func auditRuneOffsets(text string) []int {
	offsets := make([]int, 0, utf8.RuneCountInString(text)+1)
	for offset := range text {
		offsets = append(offsets, offset)
	}
	return append(offsets, len(text))
}

func auditPassageCut(runes []rune, from, limit int) int {
	if limit > len(runes) {
		limit = len(runes)
	}
	minCut := from + auditPassageMaxRunes/2
	for cut := limit; cut > minCut; cut-- {
		if auditPassageSentenceEnd(runes, cut) {
			return cut
		}
	}
	for cut := limit; cut > minCut; cut-- {
		if cut < len(runes) && unicode.IsSpace(runes[cut]) {
			return cut
		}
	}
	for cut := limit; cut > minCut; cut-- {
		if unicode.IsSpace(runes[cut-1]) {
			return cut - 1
		}
	}
	return limit
}

func auditPassageSentenceEnd(runes []rune, cut int) bool {
	if cut <= 0 || cut > len(runes) {
		return false
	}
	end := cut - 1
	for end >= 0 && auditPassageClosing(runes[end]) {
		end--
	}
	if end < 0 || !auditPassageTerminal(runes[end]) {
		return false
	}
	if !auditPassageBoundary(runes, cut, runes[end]) {
		return false
	}
	if runes[end] == '.' {
		return auditPassagePeriodStops(runes, end)
	}
	return true
}

func auditPassageBoundary(runes []rune, cut int, terminal rune) bool {
	if cut >= len(runes) || unicode.IsSpace(runes[cut]) {
		return true
	}
	return terminal == '。' || terminal == '！' || terminal == '？'
}

func auditPassageTerminal(r rune) bool {
	return r == '.' || r == '!' || r == '?' || r == ';' || r == '。' || r == '！' || r == '？'
}

func auditPassageClosing(r rune) bool {
	switch r {
	case '"', '\'', ')', ']', '}', '”', '’', '»', '」', '』', '）':
		return true
	}
	return false
}

func auditPassagePeriodStops(runes []rune, end int) bool {
	prev, next := rune(0), rune(0)
	if end > 0 {
		prev = runes[end-1]
	}
	if end+1 < len(runes) {
		next = runes[end+1]
	}
	if unicode.IsDigit(prev) && unicode.IsDigit(next) {
		return false
	}
	if unicode.IsLetter(next) {
		return false
	}
	if unicode.IsLetter(prev) && (end < 2 || !unicode.IsLetter(runes[end-2])) {
		return false
	}
	return !auditPassageAbbreviation(runes, end)
}

func auditPassageAbbreviation(runes []rune, end int) bool {
	start := end
	for start > 0 && unicode.IsLetter(runes[start-1]) {
		start--
	}
	word := strings.ToLower(string(runes[start:end]))
	switch word {
	case "mr", "mrs", "ms", "dr", "prof", "sr", "jr", "st", "vs", "etc", "no", "fig", "vol", "pp", "am", "pm":
		return true
	}
	return false
}

func auditSkipPassageSpace(runes []rune, from int) int {
	for from < len(runes) && unicode.IsSpace(runes[from]) {
		from++
	}
	return from
}

func appendAuditPassageSpan(out [][2]int, text string, start, end int) [][2]int {
	start, end, ok := auditTrimPassageSpan(text, start, end)
	if ok {
		out = append(out, [2]int{start, end})
	}
	return out
}

func auditTrimPassageSpan(text string, start, end int) (int, int, bool) {
	for start < end {
		r, size := utf8.DecodeRuneInString(text[start:end])
		if !unicode.IsSpace(r) {
			break
		}
		start += size
	}
	for end > start {
		r, size := utf8.DecodeLastRuneInString(text[start:end])
		if !unicode.IsSpace(r) {
			break
		}
		end -= size
	}
	return start, end, start < end
}

func buildAuditPassageFinding(f auditGatewayReplyFinding, fields []auditPlanField, rawPlan, fullText string, window auditChapterWindow, summary, explanation string) (ManuscriptAuditFinding, string) {
	if f.ActualQuote != "" || f.PlanQuote != "" {
		return ManuscriptAuditFinding{}, "ambiguous evidence: provide passage IDs or quote fields, not both"
	}
	if f.ActualPassageID == "" || f.PlanPassageID == "" {
		return ManuscriptAuditFinding{}, "both actualPassageId and planPassageId are required"
	}
	chapterPassage, issue := findAuditPassage(buildAuditChapterPassages(window), f.ActualPassageID)
	if issue != "" {
		return ManuscriptAuditFinding{}, auditPassageIssueReason("actualPassageId", "chapter", issue)
	}
	planPassage, issue := findAuditPassage(buildAuditPlanPassages(fields, window.Index), f.PlanPassageID)
	if issue != "" {
		return ManuscriptAuditFinding{}, auditPassageIssueReason("planPassageId", "plan", issue)
	}
	if !auditQuoteUsable(chapterPassage.Text) {
		return ManuscriptAuditFinding{}, "actual passage is not usable evidence"
	}
	if !auditQuoteUsable(planPassage.Text) {
		return ManuscriptAuditFinding{}, "plan passage is not usable evidence"
	}
	planLine := 0
	if pos := strings.Index(rawPlan, planPassage.Text); pos >= 0 {
		planLine = auditLineAt(rawPlan, pos)
	}
	return auditFindingFromEvidence(f, window, fullText, summary, explanation,
		chapterPassage.Text, chapterPassage.Start, chapterPassage.End,
		planPassage.Field, planPassage.Text, planLine), ""
}

func auditPassageIssueReason(field, source, issue string) string {
	switch issue {
	case "ambiguous":
		return field + " is ambiguous in the " + source
	case "out_of_range":
		return field + " is out of range or not present in the " + source
	default:
		return field + " is required"
	}
}

func findAuditPassage(passages []auditPassage, id string) (auditPassage, string) {
	if id == "" {
		return auditPassage{}, "missing"
	}
	found := -1
	for i, p := range passages {
		if p.ID != id {
			continue
		}
		if found >= 0 {
			return auditPassage{}, "ambiguous"
		}
		found = i
	}
	if found < 0 {
		return auditPassage{}, "out_of_range"
	}
	return passages[found], ""
}
