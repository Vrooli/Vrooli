package runreport

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"agent-manager/internal/adapters/sandbox"
	"agent-manager/internal/domain"
	"agent-manager/internal/researchbudget"
	"agent-manager/internal/runsignal"

	"github.com/google/uuid"
)

type reportSource struct {
	run    *domain.Run
	events []*domain.RunEvent
	diff   *sandbox.DiffResult
}

type receiptReportSource struct {
	reportSource
	receipts ReceiptSummary
}

type durableReportSource struct {
	reportSource
	facts      []runsignal.InvocationFact
	accounting runsignal.TimeAccounting
}

type durableUsageReportSource struct {
	reportSource
	usage []*domain.RunEvent
}

func (s durableUsageReportSource) DurableUsage(context.Context, *domain.Run) ([]*domain.RunEvent, error) {
	return s.usage, nil
}

type researchBudgetReportSource struct {
	reportSource
	budget  researchbudget.Summary
	present bool
	err     error
}

func (s researchBudgetReportSource) ResearchBudget(context.Context, uuid.UUID) (researchbudget.Summary, bool, error) {
	return s.budget, s.present, s.err
}

func TestBuildIncludesRunBoundResearchSpendAndBenefit(t *testing.T) {
	id := uuid.New()
	benefit := "Paid response: 3 current records. Free alternative: checked-in no-signup sample (format only; no current catalog data)."
	free := &researchbudget.FreeAlternative{RunID: id.String(), SettlementID: "settlement-1", SourceID: "offer-desk:free-sample", Label: "no-signup sample", ResultRef: "free-result", SHA256: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", ResponseBytes: 81, Limitation: "format only; no current catalog data", ObservedAt: time.Date(2026, 11, 13, 12, 0, 0, 0, time.UTC)}
	budget := researchbudget.Summary{RunID: id.String(), TreasuryBudgetID: "tb-1", MandateID: "mandate-1", Currency: "USDC", UnitCode: "USDC_ATOMS", CapMinor: 500, SpendMinor: 125, RemainingMinor: 375, SpendCount: 1, Spend: []researchbudget.Spend{{RunID: id.String(), SettlementID: "settlement-1", Category: "x402_call", IntegrationID: "x402:mock", AmountMinor: 125, UnitCode: "USDC_ATOMS", BenefitState: "measured", BenefitSummary: benefit, FreeAlternative: free}}}
	report, err := Build(context.Background(), researchBudgetReportSource{reportSource: reportSource{run: &domain.Run{ID: id}}, budget: budget, present: true}, id)
	if err != nil {
		t.Fatal(err)
	}
	got := report.ResearchBudget
	if got.Availability.State != AvailabilityAvailable || got.SpendAvailability.State != AvailabilityAvailable || got.Summary == nil || got.Summary.RunID != id.String() || got.Summary.SpendMinor != 125 || got.Summary.RemainingMinor != 375 || len(got.Summary.Spend) != 1 || got.Summary.Spend[0].BenefitSummary != benefit || got.Summary.Spend[0].FreeAlternative == nil || got.Summary.Spend[0].FreeAlternative.SettlementID != "settlement-1" {
		t.Fatalf("research budget projection lost run/spend/benefit: %+v", got)
	}
	text := Text(report)
	if !strings.Contains(text, "Free alternative: checked-in no-signup sample") || !strings.Contains(text, "Paid response: 3 current records") || !strings.Contains(text, "no-signup sample (offer-desk:free-sample)") || !strings.Contains(text, "not independently verified") {
		t.Fatalf("human run report omitted the paid/free comparison: %s", text)
	}
}

func TestBuildMarksMissingResearchBudgetAsUnobserved(t *testing.T) {
	id := uuid.New()
	report, err := Build(context.Background(), researchBudgetReportSource{reportSource: reportSource{run: &domain.Run{ID: id}}}, id)
	if err != nil {
		t.Fatal(err)
	}
	if report.ResearchBudget.Availability.State != AvailabilityUnobserved || report.ResearchBudget.Summary != nil || report.ResearchBudget.SpendAvailability.State != AvailabilityUnobserved {
		t.Fatalf("missing run budget availability = %+v", report.ResearchBudget.Availability)
	}
}

func TestBuildDoesNotTreatBudgetWithoutSettlementRowsAsZeroSpend(t *testing.T) {
	id := uuid.New()
	budget := researchbudget.Summary{RunID: id.String(), TreasuryBudgetID: "tb-1", CapMinor: 500}
	report, err := Build(context.Background(), researchBudgetReportSource{reportSource: reportSource{run: &domain.Run{ID: id}}, budget: budget, present: true}, id)
	if err != nil {
		t.Fatal(err)
	}
	if report.ResearchBudget.Summary == nil || report.ResearchBudget.SpendAvailability.State != AvailabilityUnobserved || !strings.Contains(report.ResearchBudget.SpendAvailability.Reason, "zero spend cannot be inferred") {
		t.Fatalf("empty settlement rows must not imply free run: %+v", report.ResearchBudget)
	}
}

func (s durableReportSource) DurableInvocationFacts(context.Context, uuid.UUID) ([]runsignal.InvocationFact, bool, error) {
	return s.facts, true, nil
}

func (s durableReportSource) DurableTimeAccounting(context.Context, uuid.UUID) (runsignal.TimeAccounting, bool, error) {
	return s.accounting, true, nil
}

func (s receiptReportSource) Receipts(context.Context, uuid.UUID) (ReceiptSummary, error) {
	return s.receipts, nil
}

func TestBuildPrefersDurableTimeAccountingAfterEventRetention(t *testing.T) {
	id := uuid.New()
	start, end := time.Now().Add(-10*time.Minute), time.Now()
	want := runsignal.TimeAccounting{ToolExecutingMS: 2 * time.Minute.Milliseconds(), UnattributableMS: 8 * time.Minute.Milliseconds(), ToolTokens: 12}
	report, err := Build(context.Background(), durableReportSource{reportSource: reportSource{run: &domain.Run{ID: id, StartedAt: &start, EndedAt: &end}}, accounting: want}, id)
	if err != nil {
		t.Fatal(err)
	}
	if report.TimeAccounting != want {
		t.Fatalf("accounting=%+v want %+v", report.TimeAccounting, want)
	}
}

func TestImportedRunReportSurfacesPerUsageModelsWithoutInventingRunModel(t *testing.T) {
	id := uuid.New()
	run := &domain.Run{ID: id, ExecutionMode: domain.ExecutionModeImported}
	usage := []*domain.RunEvent{
		{Data: &domain.UsageEventData{Model: "gpt-6.2-sol", InputTokens: 10}},
		{Data: &domain.UsageEventData{Model: "gpt-6.2-sol", OutputTokens: 4}},
		{Data: &domain.UsageEventData{Model: "  ", InputTokens: 3}},
		{Data: &domain.UsageEventData{PayloadKind: domain.PayloadKindCharge, Model: "ignored"}},
	}
	report, err := Build(context.Background(), durableUsageReportSource{
		reportSource: reportSource{run: run},
		usage:        usage,
	}, id)
	if err != nil {
		t.Fatal(err)
	}
	if report.RequestedModel != "" || report.ActualModel != "" {
		t.Fatalf("run-level model must remain unknown when only per-usage observations exist: requested=%q actual=%q", report.RequestedModel, report.ActualModel)
	}
	want := []UsageModelObservation{{Model: "gpt-6.2-sol", UsageReports: 2}, {Model: "unknown", UsageReports: 1}}
	if fmt.Sprint(report.UsageModelObservations) != fmt.Sprint(want) {
		t.Fatalf("usage model observations = %+v, want %+v", report.UsageModelObservations, want)
	}
	if report.Tokens != 17 {
		t.Fatalf("tokens = %d, want 17", report.Tokens)
	}
	if report.CostUSD != 0 || report.CostSource != "" || report.ChargeReason != "" {
		t.Fatalf("model/token observations must not synthesize a charge: cost=%f source=%q reason=%q", report.CostUSD, report.CostSource, report.ChargeReason)
	}
	text := Text(report)
	if !strings.Contains(text, "Model: requested=unavailable actual=unavailable") || !strings.Contains(text, "Usage model reports: gpt-6.2-sol=2 unknown=1") {
		t.Fatalf("text report lost distinction between run model and usage observations: %s", text)
	}
}

func (s reportSource) Run(context.Context, uuid.UUID) (*domain.Run, error) { return s.run, nil }
func (s reportSource) Events(context.Context, uuid.UUID) ([]*domain.RunEvent, error) {
	return s.events, nil
}

func (s reportSource) Diff(context.Context, uuid.UUID) (*sandbox.DiffResult, error) {
	return s.diff, nil
}

func TestBuildIncludesInvestigationDiscriminators(t *testing.T) {
	id := uuid.New()
	start := time.Now().Add(-time.Minute)
	end := time.Now()
	exit := 1
	run := &domain.Run{ID: id, Status: domain.RunStatusFailed, StartedAt: &start, EndedAt: &end, LastHeartbeat: &start, ExitCode: &exit, ErrorMsg: "tool failed", RequestedModel: "primary", ActualModel: "fallback", Result: &domain.RunResult{Selection: domain.FinalOutputSelection{Status: domain.FinalOutputSelectionAmbiguous, Rule: "multiple"}, Candidates: []domain.FinalOutputCandidate{{}, {}}, Structured: &domain.StructuredResult{Status: domain.StructuredResultInvalid, Method: "deterministic", Diagnostics: []domain.StructuredDiagnostic{{Code: "schema_invalid"}}}}}
	events := []*domain.RunEvent{
		domain.NewToolCallEvent(id, "read_file", "read-1", map[string]interface{}{"path": "README.md"}),
		domain.NewToolCallEvent(id, "read_file", "read-2", map[string]interface{}{"path": "README.md"}),
		domain.NewToolCallEvent(id, "shell", "1", map[string]interface{}{"command": "agent-manager"}),
		domain.NewToolCallEvent(id, "shell", "2", map[string]interface{}{"command": "agent-manager"}),
		domain.NewToolResultEvent(id, "shell", "1", "", assertErr{}),
		{ID: uuid.New(), RunID: id, EventType: domain.EventTypeModelFallbackAttempted, Timestamp: end},
		{ID: uuid.New(), RunID: id, EventType: domain.EventTypeMetric, Timestamp: end, Data: &domain.UsageEventData{InputTokens: 10, OutputTokens: 5}},
		{ID: uuid.New(), RunID: id, EventType: domain.EventTypeMetric, Timestamp: end, Data: &domain.ChargeEventData{Basis: domain.ChargeBasisMetered, AmountMicroUSD: func() *int64 { v := int64(1250000); return &v }()}},
	}
	report, err := Build(context.Background(), reportSource{run: run, events: events, diff: &sandbox.DiffResult{}}, id)
	if err != nil {
		t.Fatal(err)
	}
	if report.Result.SelectionStatus != domain.FinalOutputSelectionAmbiguous || report.Result.StructuredStatus != domain.StructuredResultInvalid {
		t.Fatalf("result discriminators missing: %#v", report.Result)
	}
	if report.Tools[1].Failures != 1 || report.ProjectOwnedToolCalls != 2 || report.ExternalToolCalls != 2 || report.FallbackCount != 1 {
		t.Fatalf("tool/fallback discriminators missing: %#v", report)
	}
	if report.Tokens != 15 || report.CostUSD != 1.25 {
		t.Fatalf("cost discriminators = %d/%f", report.Tokens, report.CostUSD)
	}
	if report.RepeatedToolCalls != 1 {
		t.Fatalf("repeated calls = %d, want one repeated command signature", report.RepeatedToolCalls)
	}
	if report.FilesReadMoreThanOnce != 1 {
		t.Fatalf("files reread = %d, want 1", report.FilesReadMoreThanOnce)
	}
}

func TestBuildCountsRepeatedCommandSignaturesNotToolNames(t *testing.T) {
	id := uuid.New()
	first := domain.NewToolCallEvent(id, "shell", "shell-1", map[string]any{"command": "agent-manager run report run-1"})
	second := domain.NewToolCallEvent(id, "shell", "shell-2", map[string]any{"command": "agent-manager run report run-1"})
	events := []*domain.RunEvent{first, second}
	for i := 0; i < 30; i++ {
		events = append(events, domain.NewToolCallEvent(id, "exec", fmt.Sprintf("exec-%d", i), map[string]any{"input": fmt.Sprintf("const value = %d; text(value)", i)}))
	}
	report, err := Build(context.Background(), reportSource{
		run:    &domain.Run{ID: id},
		events: events,
	}, id)
	if err != nil {
		t.Fatal(err)
	}
	if report.RepeatedToolCalls != 1 {
		t.Fatalf("repeated calls = %d, want only the repeated command signature", report.RepeatedToolCalls)
	}
}

func TestBuildCountsQuotaObservationsApartFromErrors(t *testing.T) {
	id := uuid.New()
	quota := domain.NewRateLimitEvent(id, "10080m", "Codex provider quota observation", nil, 0)
	events := []*domain.RunEvent{domain.NewErrorEvent(id, "provider_failure", "request failed", false), quota}
	report, err := Build(context.Background(), reportSource{run: &domain.Run{ID: id}, events: events}, id)
	if err != nil {
		t.Fatal(err)
	}
	if report.Events[string(domain.EventTypeError)] != 1 || report.Events[string(domain.EventTypeQuota)] != 1 {
		t.Fatalf("event counts = %v, want one error and one quota", report.Events)
	}
	text := Text(report)
	for _, want := range []string{"error=1", "quota=1"} {
		if !strings.Contains(text, want) {
			t.Fatalf("report text missing %q: %s", want, text)
		}
	}
}

func TestTextDoesNotPresentUnmeasuredEventCountsAsZero(t *testing.T) {
	report := &RunReport{EventsAvailability: Availability{State: AvailabilityUnavailable, Reason: "event store unavailable"}}
	text := Text(report)
	if !strings.Contains(text, "Events: unavailable (unavailable)") {
		t.Fatalf("unavailable events were shown as measured counts:\n%s", text)
	}
}

func TestBuildPrefersDetailedCostEventsOverSummary(t *testing.T) {
	id := uuid.New()
	run := &domain.Run{ID: id, Summary: &domain.RunSummary{TokensUsed: 999, CostEstimate: 9.99}}
	amount := int64(120000)
	events := []*domain.RunEvent{{ID: uuid.New(), RunID: id, EventType: domain.EventTypeMetric, Data: &domain.UsageEventData{InputTokens: 4, OutputTokens: 6, ReconciliationAuthority: true}}, {ID: uuid.New(), RunID: id, EventType: domain.EventTypeMetric, Data: &domain.ChargeEventData{Basis: domain.ChargeBasisMetered, AmountMicroUSD: &amount}}}
	report, err := Build(context.Background(), reportSource{run: run, events: events}, id)
	if err != nil {
		t.Fatal(err)
	}
	if report.Tokens != 10 || report.CostUSD != 0.12 {
		t.Fatalf("event cost should replace summary, got tokens=%d cost=%f", report.Tokens, report.CostUSD)
	}
}

// The report reads the run's one usage account over the complete stream; the
// summary (written from the same account at the terminal transition) is only
// the fallback when the stream retains no usage or cannot be read.
func TestBuildTokensComeFromTheUsageAccount(t *testing.T) {
	id := uuid.New()
	events := []*domain.RunEvent{
		{ID: uuid.New(), RunID: id, EventType: domain.EventTypeMetric, Data: &domain.UsageEventData{InputTokens: 10, OutputTokens: 1}},
		{ID: uuid.New(), RunID: id, EventType: domain.EventTypeMetric, Data: &domain.UsageEventData{InputTokens: 20, OutputTokens: 2, ReconciliationAuthority: true}},
		{ID: uuid.New(), RunID: id, EventType: domain.EventTypeMetric, Data: &domain.UsageEventData{InputTokens: 20, OutputTokens: 2, ReconciliationAuthority: true}},
	}
	staleSummary := &domain.Run{ID: id, Summary: &domain.RunSummary{TokensUsed: 999}}
	for name, tc := range map[string]struct {
		events []*domain.RunEvent
		want   int64
	}{
		"receipt replaces interim and replays count once": {events: events, want: 22},
		"interim only":      {events: events[:1], want: 11},
		"no usage retained": {events: []*domain.RunEvent{}, want: 999},
	} {
		report, err := Build(context.Background(), reportSource{run: staleSummary, events: tc.events}, id)
		if err != nil {
			t.Fatal(err)
		}
		if report.Tokens != tc.want {
			t.Fatalf("%s: tokens=%d, want %d", name, report.Tokens, tc.want)
		}
	}
}

func TestBuildRetainsSummaryWhenEventReadIsUnavailable(t *testing.T) {
	id := uuid.New()
	knownSummary := &domain.Run{ID: id, Summary: &domain.RunSummary{TokensUsed: 999}}
	source := eventErrorReportSource{reportSource: reportSource{run: knownSummary}}
	report, err := Build(context.Background(), source, id)
	if err != nil {
		t.Fatal(err)
	}
	if report.Tokens != 999 || report.EventsAvailability.State != AvailabilityUnavailable {
		t.Fatalf("event read failure replaced the known summary: tokens=%d availability=%+v", report.Tokens, report.EventsAvailability)
	}
}

type eventErrorReportSource struct{ reportSource }

func (s eventErrorReportSource) Events(context.Context, uuid.UUID) ([]*domain.RunEvent, error) {
	return nil, context.DeadlineExceeded
}

func TestTextLabelsNonMeteredAndUnpricedCostHonestly(t *testing.T) {
	for _, test := range []struct {
		name   string
		source string
		reason string
		want   string
	}{
		{name: "subscription", source: "subscription", want: "cost: subscription"},
		{name: "local", source: "local", want: "cost: local"},
		{name: "unpriced", source: "unpriced", reason: "model_unpriced", want: "cost: unpriced (model_unpriced)"},
	} {
		t.Run(test.name, func(t *testing.T) {
			text := Text(&RunReport{CostUSD: 0, CostSource: test.source, ChargeReason: test.reason})
			if !strings.Contains(text, test.want) {
				t.Fatalf("report=%q want %q", text, test.want)
			}
			if test.source != "metered" && strings.Contains(text, "cost: $0.00") {
				t.Fatalf("non-metered report presented zero as a dollar charge: %q", text)
			}
		})
	}
}

func TestBoundProjectionReportsOversizedAvailability(t *testing.T) {
	availability := projectionAvailability([]CrossScenarioCall{{ProjectionDropCount: 1, PolicyVersion: "v1"}})
	if availability.State != AvailabilityOversized {
		t.Fatalf("projection availability = %#v, want oversized", availability)
	}
}

func TestProjectionAvailabilityDistinguishesUnobservedPolicy(t *testing.T) {
	availability := projectionAvailability(nil)
	if availability.State != AvailabilityPolicyAbsent {
		t.Fatalf("empty receipts availability = %#v, want policy_absent", availability)
	}
}

func TestBuildKeepsUnverifiedReceiptWhenLedgerIsUnobserved(t *testing.T) {
	id := uuid.New()
	report, err := Build(context.Background(), receiptReportSource{
		reportSource: reportSource{run: &domain.Run{ID: id}, events: []*domain.RunEvent{}},
		receipts:     ReceiptSummary{Availability: Availability{State: AvailabilityUnobserved, Reason: "no verified receipts"}, Calls: []CrossScenarioCall{{ReceiptEventID: "receipt-unverified", TargetScenario: "search-hub", Verified: false, DurationMS: 42}}},
	}, id)
	if err != nil {
		t.Fatal(err)
	}
	if report.LedgerAvailability.State != "unobserved" || report.LedgerAvailability.Reason == "" || len(report.CrossScenarioCalls) != 1 || report.CrossScenarioCalls[0].Verified {
		t.Fatalf("unverified receipt evidence was not retained honestly: %+v", report)
	}
}

func TestBuildRendersDurableEvidenceAfterRawEventsAreSwept(t *testing.T) {
	id := uuid.New()
	fact := runsignal.InvocationFact{CallEventID: "swept-call", ToolName: "shell", Ownership: "project", Outcome: "failure", Availability: "available"}
	report, err := Build(context.Background(), durableReportSource{
		reportSource: reportSource{run: &domain.Run{ID: id, Status: domain.RunStatusFailed}, events: nil},
		facts:        []runsignal.InvocationFact{fact},
	}, id)
	if err != nil {
		t.Fatal(err)
	}
	if len(report.InvocationFacts) != 1 || report.InvocationFacts[0].CallEventID != fact.CallEventID {
		t.Fatalf("report durable evidence = %+v, want swept run's projected fact", report.InvocationFacts)
	}
	if len(report.Events) != 0 {
		t.Fatalf("report raw events = %+v, want none after the retention sweep", report.Events)
	}
}

type assertErr struct{}

func (assertErr) Error() string { return "failed" }

func TestBuildCorrelatesUnnamedReturnsAndDistinguishesUnknownFromMissing(t *testing.T) {
	runID := uuid.New()
	unknown := false
	zero := 0
	nonzero := 7
	calls := []*domain.RunEvent{
		domain.NewToolCallEvent(runID, "exec", "unknown", nil), domain.NewToolCallEvent(runID, "exec", "zero", nil), domain.NewToolCallEvent(runID, "exec", "failure", nil),
	}
	for _, tc := range []struct {
		id   string
		exit *int
	}{{"unknown", nil}, {"zero", &zero}, {"failure", &nonzero}} {
		evt := domain.NewToolResultEvent(runID, "", tc.id, "", nil)
		data := evt.Data.(*domain.ToolResultEventData)
		data.ExitCode = tc.exit
		if tc.exit == nil {
			data.OutcomeKnown = &unknown
		}
		calls = append(calls, evt)
	}
	report, err := Build(context.Background(), reportSource{run: &domain.Run{ID: runID}, events: calls}, runID)
	if err != nil {
		t.Fatal(err)
	}
	if len(report.Tools) != 1 || report.Tools[0].Name != "exec" || report.Tools[0].Calls != 3 || report.Tools[0].Successes != 1 || report.Tools[0].Failures != 1 || report.Tools[0].Unresolved != 0 || report.Tools[0].Returned != 3 || report.Tools[0].UnknownOutcome != 1 {
		t.Fatalf("tools=%+v", report.Tools)
	}
	if !strings.Contains(Text(report), "calls=3 returned=3 success=1 failed=1 unknown=1 unresolved=0") {
		t.Fatalf("text lost independent counts: %s", Text(report))
	}
}

func TestBuildOversizedHistoricalExitCountsReturnedUnknown(t *testing.T) {
	id := uuid.New()
	code := int(4294967296)
	call := domain.NewToolCallEvent(id, "exec", "original", nil)
	result := &domain.RunEvent{ID: uuid.New(), RunID: id, EventType: domain.EventTypeToolResult, Data: &domain.ToolResultEventData{ToolCallID: "original", ExitCode: &code, Success: true}}
	report, err := Build(t.Context(), reportSource{run: &domain.Run{ID: id}, events: []*domain.RunEvent{call, result}}, id)
	if err != nil || len(report.Tools) != 1 {
		t.Fatalf("report=%+v err=%v", report, err)
	}
	tool := report.Tools[0]
	if tool.Returned != 1 || tool.UnknownOutcome != 1 || tool.Unresolved != 0 || tool.Successes != 0 || tool.Failures != 0 {
		t.Fatalf("tool=%+v", tool)
	}
}
