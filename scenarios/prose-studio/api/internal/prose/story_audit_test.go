package prose

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

type auditFixtureGateway struct {
	request GatewayRequest
	reply   string
	err     error
	calls   int
}

func (g *auditFixtureGateway) Generate(_ context.Context, req GatewayRequest) ([]GatewayCandidate, error) {
	g.calls++
	g.request = req
	if g.err != nil {
		return nil, g.err
	}
	return []GatewayCandidate{{Text: g.reply, Provider: "fixture-local", Model: "fixture-model"}}, nil
}

const auditFixturePlan = `{
  "title": "Synthetic Clock",
  "situation": "novel-chapter",
  "audience": "Readers",
  "purpose": "Exercise continuity checks",
  "continuity": "The clock struck noon. Mira died in 2019 and cannot act.",
  "chapters": [
    {"title": "First", "brief": "Mira opens the clock.", "carry": "The clock is open.", "minWords": 1, "maxWords": 500, "anchors": ["clock"]},
    {"title": "Second", "brief": "Mira checks the clock at noon.", "carry": "Night falls.", "minWords": 1, "maxWords": 500, "anchors": ["clock"]}
  ]
}`

const auditFixtureCopy = `# Synthetic Clock

## First

The clock struck noon. Mira opened the case.

## Second

The clock was cold. Mira smiled at noon.
`

func TestManuscriptAuditValidatesQuotesAndPointers(t *testing.T) {
	gateway := &auditSequenceGateway{replies: []auditSequenceReply{
		{text: `{"findings":[
		{"kind":"death","severity":"blocking","summary":"A dead character acts","explanation":"Mira died in 2019 but acts in this chapter.","actualQuote":"Mira smiled at noon.","planQuote":"Mira died in 2019 and cannot act."},
		{"kind":"setting","severity":"major","summary":"Bad quote","explanation":"This quote is absent.","actualQuote":"not present anywhere","planQuote":"The clock struck noon."},
		{"kind":"setting","severity":"minor","summary":"Bad plan quote","explanation":"The plan quote is absent.","actualQuote":"The clock was cold.","planQuote":"not present in the plan"}
	]}`},
		{text: `{"verdicts":[{"id":1,"verdict":"contradiction"}]}`},
	}}
	studio := NewStudio(NewWithGateway(nil, gateway))
	resp, err := studio.AuditManuscriptContinuity(t.Context(), ManuscriptAuditRequest{Plan: auditFixturePlan, Manuscript: auditFixtureCopy, Chapter: 2})
	require.NoError(t, err)
	require.Equal(t, "complete", resp.Status)
	require.Equal(t, "manuscript-continuity-audit", resp.Workflow)
	require.True(t, resp.LocalOnly)
	require.False(t, resp.CPUOnly)
	require.False(t, resp.Uploaded)
	require.False(t, resp.Stored)
	require.False(t, resp.AutomaticApproval)
	require.Equal(t, "required", resp.HumanReview)
	require.Equal(t, "none", resp.Decision)
	require.Equal(t, "none", resp.Guarantee)
	require.NotEmpty(t, resp.PlanSHA256)
	require.NotEmpty(t, resp.ManuscriptSHA256)
	request := gateway.requests[0]
	require.Equal(t, "write.default", request.Role)
	require.Equal(t, "local_only", request.Locality)
	require.False(t, request.CPUOnly)
	require.Equal(t, prosePrivacyClass, request.PrivacyClass)
	require.Equal(t, prosePrivacySource, request.PrivacySource)
	require.Equal(t, samplerDirect, request.Strategy)
	require.Equal(t, 1, request.K)
	require.NotEmpty(t, request.SchemaJSON)
	require.Contains(t, request.Query, "Mira died in 2019")
	require.Contains(t, request.Query, "Mira smiled at noon.")
	require.NotContains(t, request.Query, "Mira opened the case.")

	require.Len(t, resp.Chapters, 1)
	chapter := resp.Chapters[0]
	require.Equal(t, 2, chapter.Chapter)
	require.Equal(t, "Second", chapter.Title)
	require.Equal(t, "complete", chapter.Status)
	require.Equal(t, "fixture-local", chapter.Provider)
	require.Equal(t, []ManuscriptAuditSkip{
		{Reason: "actualQuote is not present in this chapter"},
		{Reason: "planQuote is not present in the plan"},
	}, chapter.Skipped)
	require.Len(t, chapter.Findings, 1)
	finding := chapter.Findings[0]
	require.Equal(t, "death", finding.Kind)
	require.Equal(t, "blocking", finding.Severity)
	require.Equal(t, "Mira smiled at noon.", finding.ActualQuote)
	require.Equal(t, "Mira died in 2019 and cannot act.", finding.PlanQuote)
	require.Equal(t, 2, finding.Chapter)
	require.Equal(t, "Second", finding.ChapterTitle)
	require.Equal(t, auditLineAt(auditFixtureCopy, strings.Index(auditFixtureCopy, finding.ActualQuote)), finding.Line)
	require.Equal(t, 9, finding.Line)
	require.Equal(t, 9, finding.EndLine)
	require.Equal(t, 3, finding.ChapterLine)
	require.Equal(t, "continuity", finding.PlanField)
	require.Equal(t, 6, finding.PlanLine)
	require.Equal(t, 1, resp.Summary.Assertions)
	require.Equal(t, 2, resp.Summary.Skipped)
}

func TestManuscriptAuditMarksGatewayUnavailable(t *testing.T) {
	gateway := &auditFixtureGateway{err: errors.New("local model refused")}
	studio := NewStudio(NewWithGateway(nil, gateway))
	resp, err := studio.AuditManuscriptContinuity(t.Context(), ManuscriptAuditRequest{Plan: auditFixturePlan, Manuscript: auditFixtureCopy, Chapter: 2})
	require.NoError(t, err)
	require.Equal(t, "unavailable", resp.Status)
	require.Contains(t, resp.UnavailableReason, "local AI Gateway audit unavailable")
	require.Equal(t, "none", resp.Guarantee)
	require.Equal(t, "none", resp.Decision)
	require.False(t, resp.AutomaticApproval)
	require.False(t, resp.Uploaded)
	require.False(t, resp.Stored)
	require.Equal(t, 0, resp.Summary.Assertions)
	require.Len(t, resp.Chapters, 1)
	require.Equal(t, "unavailable", resp.Chapters[0].Status)
	require.Empty(t, resp.Chapters[0].Findings)
	require.Contains(t, resp.Chapters[0].UnavailableReason, "local AI Gateway audit unavailable")
}

func TestManuscriptAuditRejectsMissingHeadingsAndButAllowsNormalizedQuotes(t *testing.T) {
	start, end, ok := locateAuditQuote("First line.\nSecond\tline here.", "line. Second line")
	require.True(t, ok)
	require.Equal(t, "line.\nSecond\tline", "First line.\nSecond\tline here."[start:end])
	_, _, ok = locateAuditQuote("short", "short")
	require.False(t, ok)

	gateway := &auditFixtureGateway{reply: `{"findings":[]}`}
	studio := NewStudio(NewWithGateway(nil, gateway))
	_, err := studio.AuditManuscriptContinuity(t.Context(), ManuscriptAuditRequest{Plan: auditFixturePlan, Manuscript: "# Synthetic Clock\n\n## Other\n\nText.", Chapter: 2})
	require.ErrorContains(t, err, "heading")
	require.Equal(t, 0, gateway.calls)
	_, err = studio.AuditManuscriptContinuity(t.Context(), ManuscriptAuditRequest{Plan: auditFixturePlan, Manuscript: auditFixtureCopy, Chapter: 9})
	require.ErrorContains(t, err, "choose chapter")
	_, err = studio.AuditManuscriptContinuity(t.Context(), ManuscriptAuditRequest{Plan: "{", Manuscript: auditFixtureCopy})
	require.ErrorContains(t, err, "manuscript plan")
}

func TestManuscriptAuditRepairsWhitespaceQuoteToSourceText(t *testing.T) {
	gateway := &auditSequenceGateway{replies: []auditSequenceReply{
		{text: `{"findings":[
		{"kind":"chronology","severity":"major","summary":"Wrapped quote","explanation":"The model wrapped the evidence.","actualQuote":"Mira opened\nthe case.","planQuote":"The clock struck\nnoon. Mira died"}
	]}`},
		{text: `{"verdicts":[{"id":1,"verdict":"contradiction"}]}`},
	}}
	studio := NewStudio(NewWithGateway(nil, gateway))
	resp, err := studio.AuditManuscriptContinuity(t.Context(), ManuscriptAuditRequest{Plan: auditFixturePlan, Manuscript: auditFixtureCopy, Chapter: 1})
	require.NoError(t, err)
	require.Equal(t, "complete", resp.Status)
	require.Empty(t, resp.Chapters[0].Skipped)
	require.Len(t, resp.Chapters[0].Findings, 1)
	require.Equal(t, "Mira opened the case.", resp.Chapters[0].Findings[0].ActualQuote)
	require.Equal(t, "The clock struck noon. Mira died", resp.Chapters[0].Findings[0].PlanQuote)
}

type auditSequenceReply struct {
	text string
	err  error
}

type auditSequenceGateway struct {
	replies  []auditSequenceReply
	requests []GatewayRequest
}

func (g *auditSequenceGateway) Generate(ctx context.Context, req GatewayRequest) ([]GatewayCandidate, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	g.requests = append(g.requests, req)
	index := len(g.requests) - 1
	if index >= len(g.replies) {
		return nil, errors.New("unexpected extra audit gateway call")
	}
	reply := g.replies[index]
	if reply.err != nil {
		return nil, reply.err
	}
	return []GatewayCandidate{{Text: reply.text, Provider: "fixture-local", Model: "fixture-model"}}, nil
}

const auditDeadFindingReply = `{"findings":[
	{"kind":"death","severity":"blocking","summary":"A dead character acts","explanation":"Mira died in 2019 but acts in this chapter.","actualQuote":"Mira smiled at noon.","planQuote":"Mira died in 2019 and cannot act."}
]}`

func TestManuscriptAuditCountercheckConfirmsDeadCharacterAndPreservesAnchors(t *testing.T) {
	gateway := &auditSequenceGateway{replies: []auditSequenceReply{
		{text: auditDeadFindingReply},
		{text: `{"verdicts":[{"id":1,"verdict":"contradiction"}]}`},
	}}
	studio := NewStudio(NewWithGateway(nil, gateway))
	resp, err := studio.AuditManuscriptContinuity(t.Context(), ManuscriptAuditRequest{Plan: auditFixturePlan, Manuscript: auditFixtureCopy, Chapter: 2})
	require.NoError(t, err)
	require.Equal(t, "complete", resp.Status)
	require.Len(t, gateway.requests, 2)
	verify := gateway.requests[1]
	require.Equal(t, "write.default", verify.Role)
	require.Equal(t, "local_only", verify.Locality)
	require.Equal(t, prosePrivacyClass, verify.PrivacyClass)
	require.Equal(t, prosePrivacySource, verify.PrivacySource)
	require.Equal(t, samplerDirect, verify.Strategy)
	require.Equal(t, 1, verify.K)
	require.Equal(t, auditVerifySchema, verify.SchemaJSON)
	require.Equal(t, "0.0", verify.TemperatureStance)
	require.Contains(t, verify.Query, "Mira died in 2019")
	require.Contains(t, verify.Query, "Mira smiled at noon.")
	require.Contains(t, verify.Query, "FINDING 1")
	require.Contains(t, verify.Query, "planField: continuity")
	require.NotContains(t, verify.Query, "Mira opened the case.")
	require.Len(t, resp.Chapters[0].Skipped, 0)
	require.Len(t, resp.Chapters[0].Findings, 1)
	finding := resp.Chapters[0].Findings[0]
	require.Equal(t, "death", finding.Kind)
	require.Equal(t, "blocking", finding.Severity)
	require.Equal(t, "Mira smiled at noon.", finding.ActualQuote)
	require.Equal(t, "Mira died in 2019 and cannot act.", finding.PlanQuote)
	require.Equal(t, 9, finding.Line)
	require.Equal(t, 9, finding.EndLine)
	require.Equal(t, 3, finding.ChapterLine)
	require.Equal(t, "continuity", finding.PlanField)
	require.Equal(t, 6, finding.PlanLine)
	require.Equal(t, 1, resp.Summary.Assertions)
	require.Equal(t, 0, resp.Summary.Skipped)
}

func TestManuscriptAuditCountercheckDefaultsToAbstainAndAccountsDrops(t *testing.T) {
	reply := `{"findings":[
		{"kind":"death","severity":"blocking","summary":"First","explanation":"First conflict.","actualQuote":"The clock was cold.","planQuote":"The clock struck noon."},
		{"kind":"count","severity":"minor","summary":"Second","explanation":"Second conflict.","actualQuote":"The clock was cold.","planQuote":"The clock struck noon."},
		{"kind":"identity","severity":"major","summary":"Third","explanation":"Third conflict.","actualQuote":"The clock was cold.","planQuote":"The clock struck noon."},
		{"kind":"setting","severity":"major","summary":"Fourth","explanation":"Fourth conflict.","actualQuote":"The clock was cold.","planQuote":"The clock struck noon."}
	]}`
	gateway := &auditSequenceGateway{replies: []auditSequenceReply{
		{text: reply},
		{text: `{"verdicts":[
			{"id":1,"verdict":"contradiction"},
			{"id":2,"verdict":"abstain"},
			{"id":3,"verdict":"compatible"},
			{"id":99,"verdict":"contradiction"}
		]}`},
	}}
	studio := NewStudio(NewWithGateway(nil, gateway))
	resp, err := studio.AuditManuscriptContinuity(t.Context(), ManuscriptAuditRequest{Plan: auditFixturePlan, Manuscript: auditFixtureCopy, Chapter: 2})
	require.NoError(t, err)
	require.Equal(t, "complete", resp.Status)
	require.Len(t, gateway.requests, 2)
	require.Len(t, resp.Chapters[0].Findings, 1)
	require.Equal(t, "First", resp.Chapters[0].Findings[0].Summary)
	require.Equal(t, "The clock was cold.", resp.Chapters[0].Findings[0].ActualQuote)
	require.Equal(t, []ManuscriptAuditSkip{
		{
			Reason: "independent countercheck abstained because compatibility is possible",
			Evidence: &ManuscriptAuditSkipEvidence{
				ActualQuote: "The clock was cold.", PlanQuote: "The clock struck noon.",
				Line: 9, PlanField: "continuity", PlanLine: 6,
			},
		},
		{Reason: "independent countercheck found the statements compatible"},
		{Reason: "independent countercheck returned no verdict for this finding; treated as abstain"},
	}, resp.Chapters[0].Skipped)
	require.Equal(t, 1, resp.Summary.Assertions)
	require.Equal(t, 3, resp.Summary.Skipped)
}

func TestManuscriptAuditCountercheckDropsConflictingVerdictsAndUnreadableReplies(t *testing.T) {
	gateway := &auditSequenceGateway{replies: []auditSequenceReply{
		{text: auditDeadFindingReply},
		{text: `{"verdicts":[{"id":1,"verdict":"contradiction"},{"id":1,"verdict":"abstain"},{"id":2,"verdict":"contradiction"}]}`},
	}}
	studio := NewStudio(NewWithGateway(nil, gateway))
	resp, err := studio.AuditManuscriptContinuity(t.Context(), ManuscriptAuditRequest{Plan: auditFixturePlan, Manuscript: auditFixtureCopy, Chapter: 2})
	require.NoError(t, err)
	require.Empty(t, resp.Chapters[0].Findings)
	require.Contains(t, resp.Chapters[0].Skipped[0].Reason, "conflicting verdicts")
	require.Equal(t, 0, resp.Summary.Assertions)
	require.Equal(t, 1, resp.Summary.Skipped)

	gateway = &auditSequenceGateway{replies: []auditSequenceReply{
		{text: auditDeadFindingReply},
		{text: `{"verdicts":[`},
	}}
	studio = NewStudio(NewWithGateway(nil, gateway))
	resp, err = studio.AuditManuscriptContinuity(t.Context(), ManuscriptAuditRequest{Plan: auditFixturePlan, Manuscript: auditFixtureCopy, Chapter: 2})
	require.NoError(t, err)
	require.Equal(t, "complete", resp.Status)
	require.Empty(t, resp.Chapters[0].Findings)
	require.Equal(t, []ManuscriptAuditSkip{{Reason: "independent countercheck reply was unreadable; treated as abstain"}}, resp.Chapters[0].Skipped)
	require.Equal(t, 0, resp.Summary.Assertions)
	require.Equal(t, 1, resp.Summary.Skipped)
}

func TestManuscriptAuditCountercheckFailureAndNoFindingsAreSafe(t *testing.T) {
	gateway := &auditSequenceGateway{replies: []auditSequenceReply{
		{text: auditDeadFindingReply},
		{err: errors.New("local verifier refused")},
	}}
	studio := NewStudio(NewWithGateway(nil, gateway))
	resp, err := studio.AuditManuscriptContinuity(t.Context(), ManuscriptAuditRequest{Plan: auditFixturePlan, Manuscript: auditFixtureCopy, Chapter: 2})
	require.NoError(t, err)
	require.Equal(t, "complete", resp.Status)
	require.Empty(t, resp.Chapters[0].Findings)
	require.Contains(t, resp.Chapters[0].Skipped[0].Reason, "independent countercheck unavailable")
	require.Equal(t, 0, resp.Summary.Assertions)
	require.Equal(t, 1, resp.Summary.Skipped)

	gateway = &auditSequenceGateway{replies: []auditSequenceReply{{text: `{"findings":[]}`}}}
	studio = NewStudio(NewWithGateway(nil, gateway))
	resp, err = studio.AuditManuscriptContinuity(t.Context(), ManuscriptAuditRequest{Plan: auditFixturePlan, Manuscript: auditFixtureCopy, Chapter: 2})
	require.NoError(t, err)
	require.Equal(t, "complete", resp.Status)
	require.Len(t, gateway.requests, 1, "no countercheck call is made without proposed findings")
	require.Empty(t, resp.Chapters[0].Findings)
	require.Empty(t, resp.Chapters[0].Skipped)
}

func TestManuscriptAuditCountercheckReplayedInitialReplyKeepsAnchoredFinding(t *testing.T) {
	gateway := &auditSequenceGateway{replies: []auditSequenceReply{
		{text: auditDeadFindingReply},
		{text: auditDeadFindingReply},
	}}
	studio := NewStudio(NewWithGateway(nil, gateway))
	resp, err := studio.AuditManuscriptContinuity(t.Context(), ManuscriptAuditRequest{Plan: auditFixturePlan, Manuscript: auditFixtureCopy, Chapter: 2})
	require.NoError(t, err)
	require.Len(t, gateway.requests, 2)
	require.Len(t, resp.Chapters[0].Findings, 1)
	require.Equal(t, "Mira smiled at noon.", resp.Chapters[0].Findings[0].ActualQuote)
	require.Empty(t, resp.Chapters[0].Skipped)
}

func TestParseAuditVerificationHandlesMalformedEntriesSafely(t *testing.T) {
	out := parseAuditVerification(`{"verdicts":[{"id":"1","verdict":"contradiction"},{"id":2,"verdict":"contradiction"},{"id":3,"verdict":"maybe"},{"id":0,"verdict":"contradiction"},{"id":4,"verdict":"contradiction"}]}`, 4)
	require.False(t, out.malformed)
	require.False(t, out.replayedInitial)
	require.Equal(t, map[int]string{2: "contradiction", 3: "maybe", 4: "contradiction"}, out.verdicts)
	require.False(t, out.ambiguous[1])
	require.False(t, out.ambiguous[2])

	out = parseAuditVerification(`{"verdicts":null}`, 1)
	require.True(t, out.malformed)
	out = parseAuditVerification(`{}`, 1)
	require.True(t, out.malformed)
	out = parseAuditVerification(`{"findings":[]}`, 1)
	require.True(t, out.malformed)
	out = parseAuditVerification(`{"verdicts":[]}`, 1)
	require.False(t, out.malformed)
	require.Empty(t, out.verdicts)
}

func TestManuscriptAuditCountercheckFiltersCompatibleCountAndGenderClaims(t *testing.T) {
	plan := `{
  "title": "Compatible Ledger",
  "situation": "novel-chapter",
  "audience": "Readers",
  "purpose": "Exercise false positive filtering",
  "continuity": "The bridge has three lamps. Captain Mara is a woman.",
  "chapters": [
    {"title": "Bridge", "brief": "Mara crosses the bridge.", "carry": "She crosses.", "minWords": 1, "maxWords": 500, "anchors": ["bridge"]}
  ]
}`
	copyText := "# Compatible Ledger\n\n## Bridge\n\nThree lamps lit the bridge. Mara spoke to the watch.\n"
	gateway := &auditSequenceGateway{replies: []auditSequenceReply{
		{text: `{"findings":[
			{"kind":"count","severity":"minor","summary":"Different lamp counts","explanation":"The proposed count conflicts with the plan.","actualQuote":"Three lamps lit the bridge.","planQuote":"The bridge has three lamps."},
			{"kind":"gender","severity":"major","summary":"Different gender","explanation":"The proposed gender conflicts with the plan.","actualQuote":"Mara spoke to the watch.","planQuote":"Captain Mara is a woman."}
		]}`},
		{text: `{"verdicts":[{"id":1,"verdict":"abstain"},{"id":2,"verdict":"compatible"}]}`},
	}}
	studio := NewStudio(NewWithGateway(nil, gateway))
	resp, err := studio.AuditManuscriptContinuity(t.Context(), ManuscriptAuditRequest{Plan: plan, Manuscript: copyText, Chapter: 1})
	require.NoError(t, err)
	require.Equal(t, "complete", resp.Status)
	require.Len(t, gateway.requests, 2)
	require.Empty(t, resp.Chapters[0].Findings)
	require.Equal(t, []ManuscriptAuditSkip{
		{
			Reason: "independent countercheck abstained because compatibility is possible",
			Evidence: &ManuscriptAuditSkipEvidence{
				ActualQuote: "Three lamps lit the bridge.", PlanQuote: "The bridge has three lamps.",
				Line: 5, PlanField: "continuity", PlanLine: 6,
			},
		},
		{Reason: "independent countercheck found the statements compatible"},
	}, resp.Chapters[0].Skipped)
	require.Equal(t, 0, resp.Summary.Assertions)
	require.Equal(t, 2, resp.Summary.Skipped)
}

type auditCancelSecondGateway struct {
	first  string
	cancel context.CancelFunc
	calls  int
}

func (g *auditCancelSecondGateway) Generate(ctx context.Context, _ GatewayRequest) ([]GatewayCandidate, error) {
	g.calls++
	if g.calls == 1 {
		return []GatewayCandidate{{Text: g.first, Provider: "fixture-local", Model: "fixture-model"}}, nil
	}
	g.cancel()
	return nil, ctx.Err()
}

func TestManuscriptAuditPropagatesCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	gateway := &auditCancelSecondGateway{first: auditDeadFindingReply, cancel: cancel}
	studio := NewStudio(NewWithGateway(nil, gateway))
	_, err := studio.AuditManuscriptContinuity(ctx, ManuscriptAuditRequest{Plan: auditFixturePlan, Manuscript: auditFixtureCopy, Chapter: 2})
	require.ErrorIs(t, err, context.Canceled)
	require.Equal(t, 2, gateway.calls)

	canceled, cancelNow := context.WithCancel(t.Context())
	cancelNow()
	gateway = &auditCancelSecondGateway{first: auditDeadFindingReply}
	studio = NewStudio(NewWithGateway(nil, gateway))
	_, err = studio.AuditManuscriptContinuity(canceled, ManuscriptAuditRequest{Plan: auditFixturePlan, Manuscript: auditFixtureCopy, Chapter: 2})
	require.ErrorIs(t, err, context.Canceled)
	require.Equal(t, 0, gateway.calls)
}
