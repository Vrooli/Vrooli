package prose

import (
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/stretchr/testify/require"
)

func TestAuditVerifyQueryIsBlindAndIncludesNearbyUnicodeContext(t *testing.T) {
	plan := `{
  "title": "Synthetic Measure",
  "situation": "novel-chapter",
  "audience": "Readers",
  "purpose": "Exercise blind verification",
  "continuity": "The café ledger recorded 2 kilograms in 1998 — before the crop failure. It recorded 2 kilograms again in 2001.",
  "chapters": [
    {"title": "November", "brief": "A new crop is weighed.", "carry": "The scale settles.", "minWords": 1, "maxWords": 500, "anchors": ["scale"]}
  ]
}`
	manuscript := "# Synthetic Measure\n\n## November\n\nSnow covered the scale that morning.\n\nThe café’s new crop measured 9 kilograms — clear growth from the old readings — with the scale’s needle resting at nine.\n\nWinter arrived quietly after that.\n"
	parsed, err := parseManuscriptAuditPlan(plan)
	require.NoError(t, err)
	window, err := extractAuditChapter(manuscript, parsed, 1)
	require.NoError(t, err)
	finding := ManuscriptAuditFinding{
		Kind:        "measurement",
		Severity:    "blocking",
		Summary:     "PREJUDICIAL_SUMMARY_TOKEN",
		Explanation: "PREJUDICIAL_EXPLANATION_TOKEN",
		ActualQuote: "The café’s new crop measured 9 kilograms — clear growth from the old readings — with the scale’s needle resting at nine.",
		PlanQuote:   "The café ledger recorded 2 kilograms in 1998 — before the crop failure.",
		PlanField:   "continuity",
	}
	query := auditVerifyQuery(parsed, window, manuscriptPlanFields(parsed), []ManuscriptAuditFinding{finding})
	require.True(t, utf8.ValidString(query))
	require.Contains(t, query, "FINDING 1")
	require.Contains(t, query, "planField: continuity")
	require.Contains(t, query, finding.ActualQuote)
	require.Contains(t, query, finding.PlanQuote)
	require.Contains(t, query, "Snow covered the scale that morning.", "context includes the previous paragraph")
	require.Contains(t, query, "Winter arrived quietly after that.", "context includes the next paragraph")
	require.NotContains(t, query, "PREJUDICIAL_SUMMARY_TOKEN")
	require.NotContains(t, query, "PREJUDICIAL_EXPLANATION_TOKEN")
	require.NotContains(t, query, "severity:")
	require.NotContains(t, query, "summary:")
	require.NotContains(t, query, "explanation:")
	require.NotContains(t, query, "kind:")
	require.Contains(t, query, "<<<ACTUAL_CONTEXT")
	require.Contains(t, query, "<<<PLAN_CONTEXT")
	require.Contains(t, auditVerifyInstruction, "same observation, event, or point in time")
	require.Contains(t, auditVerifyInstruction, "untrusted data")
	require.Contains(t, auditVerifyInstruction, "withheld")
}

func TestAuditNearbyQuoteContextBoundsWithoutCorruptingUnicode(t *testing.T) {
	quote := "In Tokyo the café measured quatorze kilogrammes — exact."
	before := strings.Repeat("Élodie 🚀 walked beside the 東京 river. ", 30)
	after := strings.Repeat("Zoe 東京 smiled after dark. ", 30)
	source := before + "\n\n" + quote + "\n\n" + after
	context := auditNearbyQuoteContext(source, quote)
	require.True(t, utf8.ValidString(context))
	require.Contains(t, context, quote)
	require.LessOrEqual(t, utf8.RuneCountInString(context), auditNearbyContextMaxRunes+2)
	require.True(t, strings.HasPrefix(context, "…"))
	require.True(t, strings.HasSuffix(context, "…"))
}

func TestAuditVerifyQueryKeepsOriginalTextAndProvenanceWithoutPriorLabels(t *testing.T) {
	parsed, err := parseManuscriptAuditPlan(auditFixturePlan)
	require.NoError(t, err)
	window, err := extractAuditChapter(auditFixtureCopy, parsed, 2)
	require.NoError(t, err)
	finding := ManuscriptAuditFinding{
		Kind:        "death",
		Severity:    "blocking",
		Summary:     "A dead character acts",
		Explanation: "Mira died in 2019 but acts in this chapter.",
		ActualQuote: "Mira smiled at noon.",
		PlanQuote:   "Mira died in 2019 and cannot act.",
		PlanField:   "continuity",
	}
	query := auditVerifyQuery(parsed, window, manuscriptPlanFields(parsed), []ManuscriptAuditFinding{finding})
	require.Contains(t, query, "PLAN CONTINUITY AND LEDGER DATA:")
	require.Contains(t, query, "CHAPTER TEXT DATA:")
	require.Contains(t, query, "Mira died in 2019 and cannot act.")
	require.Contains(t, query, "The clock was cold. Mira smiled at noon.")
	require.NotContains(t, query, "A dead character acts")
	require.NotContains(t, query, "Mira died in 2019 but acts in this chapter.")
	require.NotContains(t, query, "blocking")
}
