package prose

import (
	"encoding/json"
	"errors"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestAuditSkipEvidenceCarriesOnlyHostVerifiedAnchors(t *testing.T) {
	finding := ManuscriptAuditFinding{
		Kind: "death", Severity: "blocking",
		Summary: "SECRET_SUMMARY_TOKEN", Explanation: "SECRET_EXPLANATION_TOKEN",
		ActualQuote: "Mira smiled at noon.", PlanQuote: "Mira died in 2019 and cannot act.",
		Chapter: 2, ChapterTitle: "Second", Line: 9, EndLine: 9, ChapterLine: 3,
		PlanField: "continuity", PlanLine: 6,
	}
	withoutPlanLine := ManuscriptAuditFinding{
		ActualQuote: "The clock was cold.", PlanQuote: "The clock struck noon.",
		Line: 9, PlanField: "continuity",
	}
	outcome := auditVerifyOutcome{verdicts: map[int]string{1: "abstain", 2: "abstain"}, ambiguous: map[int]bool{}}
	confirmed, skipped := partitionAuditVerdicts(outcome, []ManuscriptAuditFinding{finding, withoutPlanLine})
	require.Empty(t, confirmed)
	require.Len(t, skipped, 2)
	require.Equal(t, "independent countercheck abstained because compatibility is possible", skipped[0].Reason)
	require.Equal(t, &ManuscriptAuditSkipEvidence{
		ActualQuote: "Mira smiled at noon.", PlanQuote: "Mira died in 2019 and cannot act.",
		Line: 9, PlanField: "continuity", PlanLine: 6,
	}, skipped[0].Evidence)
	require.Equal(t, &ManuscriptAuditSkipEvidence{
		ActualQuote: "The clock was cold.", PlanQuote: "The clock struck noon.",
		Line: 9, PlanField: "continuity",
	}, skipped[1].Evidence)

	raw, err := json.Marshal(skipped[0])
	require.NoError(t, err)
	require.JSONEq(t, `{
		"reason": "independent countercheck abstained because compatibility is possible",
		"evidence": {
			"actualQuote": "Mira smiled at noon.",
			"planQuote": "Mira died in 2019 and cannot act.",
			"line": 9,
			"planField": "continuity",
			"planLine": 6
		}
	}`, string(raw))
	require.NotContains(t, string(raw), "SECRET_SUMMARY_TOKEN")
	require.NotContains(t, string(raw), "SECRET_EXPLANATION_TOKEN")

	raw, err = json.Marshal(skipped[1])
	require.NoError(t, err)
	require.NotContains(t, string(raw), "planLine")
	require.JSONEq(t, `{
		"reason": "independent countercheck abstained because compatibility is possible",
		"evidence": {
			"actualQuote": "The clock was cold.",
			"planQuote": "The clock struck noon.",
			"line": 9,
			"planField": "continuity"
		}
	}`, string(raw))
}

func TestAuditSkipEvidenceOmittedUnlessVerdictIsExplicitAbstain(t *testing.T) {
	outcome := auditVerifyOutcome{
		verdicts:  map[int]string{1: "compatible", 2: "maybe", 3: "", 5: "abstain"},
		ambiguous: map[int]bool{4: true},
	}
	findings := make([]ManuscriptAuditFinding, 5)
	for i := range findings {
		findings[i] = ManuscriptAuditFinding{ActualQuote: "quote here", PlanQuote: "plan quote", Line: i + 1, PlanField: "brief"}
	}
	confirmed, skipped := partitionAuditVerdicts(outcome, findings)
	require.Empty(t, confirmed)
	require.Len(t, skipped, 5)
	for i := 0; i < 4; i++ {
		require.Nil(t, skipped[i].Evidence, "no evidence for non-abstain verdict at index %d", i)
	}
	require.NotNil(t, skipped[4].Evidence, "evidence for explicit abstain")
	require.Equal(t, 5, skipped[4].Evidence.Line)
}

func TestAuditSkipEvidenceNeverAttachedToInvalidOrFailedChecks(t *testing.T) {
	cases := []struct {
		name  string
		reply auditSequenceReply
	}{
		{name: "malformed", reply: auditSequenceReply{text: `{"verdicts":[`}},
		{name: "missing verdict", reply: auditSequenceReply{text: `{"verdicts":[]}`}},
		{name: "invalid verdict", reply: auditSequenceReply{text: `{"verdicts":[{"id":1,"verdict":"maybe"}]}`}},
		{name: "compatible", reply: auditSequenceReply{text: `{"verdicts":[{"id":1,"verdict":"compatible"}]}`}},
		{name: "conflicting", reply: auditSequenceReply{text: `{"verdicts":[{"id":1,"verdict":"contradiction"},{"id":1,"verdict":"abstain"}]}`}},
		{name: "failed", reply: auditSequenceReply{err: errors.New("local verifier refused")}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			gateway := &auditSequenceGateway{replies: []auditSequenceReply{{text: auditDeadFindingReply}, tc.reply}}
			studio := NewStudio(NewWithGateway(nil, gateway))
			resp, err := studio.AuditManuscriptContinuity(t.Context(), ManuscriptAuditRequest{Plan: auditFixturePlan, Manuscript: auditFixtureCopy, Chapter: 2})
			require.NoError(t, err)
			require.Equal(t, "complete", resp.Status)
			require.Empty(t, resp.Chapters[0].Findings)
			require.Len(t, resp.Chapters[0].Skipped, 1)
			require.Nil(t, resp.Chapters[0].Skipped[0].Evidence)
			require.Equal(t, 0, resp.Summary.Assertions)
			require.Equal(t, 1, resp.Summary.Skipped)
		})
	}
}
