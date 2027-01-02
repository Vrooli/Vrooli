package prose

import (
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/stretchr/testify/require"
)

const passagePrettyPlan = `{
  "title": "Tides",
  "continuity": "The tide turns.\n\nMira died in 2019 and cannot act.",
  "chapters": [
    {"title": "Harbor", "brief": "Mira opens the lock.", "carry": "The harbor is quiet.", "ending": "Night falls."}
  ]
}`

const passagePrettyCopy = `# Tides

## Harbor

The harbor was cold.

Mira smiled at noon.
`

func TestAuditQueryNumbersParagraphsWithClearSourceLabels(t *testing.T) {
	plan := mustAuditPlan(t, passagePrettyPlan)
	window, err := extractAuditChapter(passagePrettyCopy, plan, 1)
	require.NoError(t, err)
	query := auditQuery(plan, window)
	require.Contains(t, query, "PLAN PASSAGES")
	require.Contains(t, query, "CHAPTER PASSAGES")
	require.Contains(t, query, "[P3] source=plan:continuity")
	require.Contains(t, query, `label="PLAN CONTINUITY AND LEDGER"`)
	require.Contains(t, query, "paragraph=2 part=1/1")
	require.Contains(t, query, "Mira died in 2019 and cannot act.")
	require.Contains(t, query, "[P6] source=plan:chapters[1].carry")
	require.Contains(t, query, `label="PLANNED CHAPTER 1 CARRY"`)
	require.Contains(t, query, "[C2] source=chapter:1")
	require.Contains(t, query, "chapter=1 paragraph=2 part=1/1")
	require.Contains(t, query, "Mira smiled at noon.")

	require.Contains(t, auditSchema, `"actualPassageId"`)
	require.Contains(t, auditSchema, `"planPassageId"`)
	require.NotContains(t, auditSchema, "actualQuote")
	require.NotContains(t, auditSchema, "planQuote")
	require.Contains(t, auditInstruction, "CHAPTER PASSAGES")
	require.Contains(t, auditInstruction, "PLAN PASSAGES")
	require.NotContains(t, auditInstruction, "actualQuote")
}

func TestManuscriptAuditMaterializesPassageIDsWithoutExtraInference(t *testing.T) {
	gateway := &auditSequenceGateway{replies: []auditSequenceReply{
		{text: `{"findings":[
			{"kind":"death","severity":"blocking","summary":"A dead character acts","explanation":"Mira appears alive after her recorded death.","actualPassageId":"C2","planPassageId":"P3"}
		]}`},
		{text: `{"verdicts":[{"id":1,"verdict":"contradiction"}]}`},
	}}
	studio := NewStudio(NewWithGateway(nil, gateway))
	resp, err := studio.AuditManuscriptContinuity(t.Context(), ManuscriptAuditRequest{
		Plan: passagePrettyPlan, Manuscript: passagePrettyCopy, Chapter: 1,
	})
	require.NoError(t, err)
	require.Equal(t, "complete", resp.Status)
	require.Len(t, gateway.requests, 2)
	require.Equal(t, auditSchema, gateway.requests[0].SchemaJSON)
	require.Equal(t, "local_only", gateway.requests[0].Locality)
	require.Equal(t, 1, gateway.requests[0].K)
	require.Contains(t, gateway.requests[0].Query, "C2")
	require.Contains(t, gateway.requests[0].Query, "P3")
	require.Len(t, resp.Chapters[0].Findings, 1)
	finding := resp.Chapters[0].Findings[0]
	require.Equal(t, "Mira smiled at noon.", finding.ActualQuote)
	require.Equal(t, "Mira died in 2019 and cannot act.", finding.PlanQuote)
	require.Equal(t, "continuity", finding.PlanField)
	require.Equal(t, 3, finding.PlanLine)
	require.Equal(t, 7, finding.Line)
	require.Equal(t, 7, finding.EndLine)
	require.Equal(t, 5, finding.ChapterLine)
	require.NotContains(t, gateway.requests[1].Query, "A dead character acts")
	require.NotContains(t, gateway.requests[1].Query, "Mira appears alive")
	require.Empty(t, resp.Chapters[0].Skipped)
}

func TestManuscriptAuditRejectsInvalidPassageEvidence(t *testing.T) {
	gateway := &auditSequenceGateway{replies: []auditSequenceReply{
		{text: `{"findings":[
			{"kind":"death","severity":"major","summary":"Out of range actual","explanation":"First conflict.","actualPassageId":"C99","planPassageId":"P3"},
			{"kind":"death","severity":"major","summary":"Out of range plan","explanation":"Second conflict.","actualPassageId":"C2","planPassageId":"P99"},
			{"kind":"death","severity":"major","summary":"Missing plan id","explanation":"Third conflict.","actualPassageId":"C2"},
			{"kind":"death","severity":"major","summary":"Mixed evidence","explanation":"Fourth conflict.","actualPassageId":"C2","planPassageId":"P3","actualQuote":"Mira smiled at noon."},
			{"kind":"death","severity":"major","summary":"Short plan passage","explanation":"Fifth conflict.","actualPassageId":"C2","planPassageId":"P1"},
			{"kind":"death","severity":"major","summary":"Swapped source ids","explanation":"Sixth conflict.","actualPassageId":"P3","planPassageId":"C2"}
		]}`},
	}}
	studio := NewStudio(NewWithGateway(nil, gateway))
	resp, err := studio.AuditManuscriptContinuity(t.Context(), ManuscriptAuditRequest{
		Plan: passagePrettyPlan, Manuscript: passagePrettyCopy, Chapter: 1,
	})
	require.NoError(t, err)
	require.Equal(t, "complete", resp.Status)
	require.Len(t, gateway.requests, 1, "rejected evidence must not trigger a countercheck call")
	require.Empty(t, resp.Chapters[0].Findings)
	require.Equal(t, []ManuscriptAuditSkip{
		{Reason: "actualPassageId is out of range or not present in the chapter"},
		{Reason: "planPassageId is out of range or not present in the plan"},
		{Reason: "both actualPassageId and planPassageId are required"},
		{Reason: "ambiguous evidence: provide passage IDs or quote fields, not both"},
		{Reason: "plan passage is not usable evidence"},
		{Reason: "actualPassageId is out of range or not present in the chapter"},
	}, resp.Chapters[0].Skipped)
	require.Equal(t, 0, resp.Summary.Assertions)
	require.Equal(t, 6, resp.Summary.Skipped)
}

func TestFindAuditPassageRejectsAmbiguousCatalogEntry(t *testing.T) {
	_, issue := findAuditPassage([]auditPassage{{ID: "C1"}, {ID: "C1"}}, "C1")
	require.Equal(t, "ambiguous", issue)
	_, issue = findAuditPassage([]auditPassage{{ID: "C1"}}, " C1")
	require.Equal(t, "out_of_range", issue)
}

func TestAuditPassagesSplitLongUnicodeParagraphsWithinBound(t *testing.T) {
	text := strings.Repeat("Élodie 🚀 walked beside the 東京 river. ", 40)
	window := auditChapterWindow{Index: 1, Body: text}
	passages := buildAuditChapterPassages(window)
	require.Greater(t, len(passages), 1)
	joined := ""
	for i, p := range passages {
		require.Equal(t, 1, p.Paragraph)
		require.Equal(t, i+1, p.Part)
		require.Equal(t, len(passages), p.Parts)
		require.LessOrEqual(t, utf8.RuneCountInString(p.Text), auditPassageMaxRunes)
		require.True(t, utf8.ValidString(p.Text))
		require.Equal(t, p.Text, window.Body[p.Start:p.End])
		joined += p.Text
	}
	require.Equal(t, strings.Join(strings.Fields(text), ""), strings.Join(strings.Fields(joined), ""))

	hard := strings.Repeat("東京🚀é", 200)
	chunks := auditSplitPassageSpans(hard, [2]int{0, len(hard)})
	require.Equal(t, hard, joinAuditPassageTexts(hard, chunks))
	for _, chunk := range chunks {
		require.LessOrEqual(t, utf8.RuneCountInString(hard[chunk[0]:chunk[1]]), auditPassageMaxRunes)
		require.True(t, utf8.ValidString(hard[chunk[0]:chunk[1]]))
	}
}

func TestAuditPassagesPreferSentenceBoundariesAndKeepOffsetsExact(t *testing.T) {
	sentence := `Mira met Dr. A. Vale at 3.14 p.m. on 14.12.2019; she left before dusk. `
	text := strings.Repeat(sentence, 12)
	chunks := auditSplitPassageSpans(text, [2]int{0, len(text)})
	require.Greater(t, len(chunks), 1)
	for i, chunk := range chunks {
		part := text[chunk[0]:chunk[1]]
		require.LessOrEqual(t, utf8.RuneCountInString(part), auditPassageMaxRunes)
		require.True(t, strings.HasSuffix(part, "."), "chunk %d must end at a sentence boundary: %q", i, part)
		require.True(t, strings.HasPrefix(part, "Mira "), "chunk %d must start at a sentence start: %q", i, part)
	}
	require.Contains(t, strings.Join(chunkTexts(text, chunks), " "), "3.14 p.m. on 14.12.2019;")
}

func TestAuditPassageCutIgnoresNonTerminalPeriods(t *testing.T) {
	text := strings.Repeat("ledger ", 34) + "At 3.14 p.m. Dr. A. Vale agreed. Final."
	runes := []rune(text)
	endAfter := func(token string) int {
		idx := strings.Index(text, token)
		require.GreaterOrEqual(t, idx, 0)
		return utf8.RuneCountInString(text[:idx+len(token)])
	}
	require.False(t, auditPassageSentenceEnd(runes, endAfter("3.14")))
	require.False(t, auditPassageSentenceEnd(runes, endAfter("p.m.")))
	require.False(t, auditPassageSentenceEnd(runes, endAfter("Dr.")))
	require.False(t, auditPassageSentenceEnd(runes, endAfter("A.")))
	require.True(t, auditPassageSentenceEnd(runes, endAfter("agreed.")))

	limit := strings.LastIndex(text, "Final.")
	require.Equal(t, endAfter("agreed."), auditPassageCut(runes, 0, limit))
}

func TestAuditPassagesKeepLongLedgerProseCoherent(t *testing.T) {
	ledger := strings.Repeat("Fact: Mira died on 14.12.2019 at 3.14 p.m. She cannot act. ", 9)
	chunks := auditSplitPassageSpans(ledger, [2]int{0, len(ledger)})
	require.Greater(t, len(chunks), 1)
	joined := chunkTexts(ledger, chunks)
	require.Equal(t, strings.Join(strings.Fields(ledger), ""), strings.Join(strings.Fields(strings.Join(joined, " ")), ""))
	for _, part := range joined {
		require.True(t, strings.HasPrefix(part, "Fact: "), "ledger chunk must start at a sentence start: %q", part)
		require.True(t, strings.HasSuffix(part, "."), "ledger chunk must end at a sentence end: %q", part)
	}
}

func chunkTexts(text string, spans [][2]int) []string {
	out := make([]string, 0, len(spans))
	for _, span := range spans {
		out = append(out, text[span[0]:span[1]])
	}
	return out
}

func joinAuditPassageTexts(text string, spans [][2]int) string {
	var b strings.Builder
	for _, span := range spans {
		b.WriteString(text[span[0]:span[1]])
	}
	return b.String()
}
