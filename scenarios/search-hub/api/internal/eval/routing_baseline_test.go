package eval

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/scheduletest"
	evalv1 "github.com/vrooli/vrooli/packages/proto/gen/go/search-hub/v1/eval"
	registryv1 "github.com/vrooli/vrooli/packages/proto/gen/go/search-hub/v1/registry"
	routingv1 "github.com/vrooli/vrooli/packages/proto/gen/go/search-hub/v1/routing"
	"google.golang.org/protobuf/proto"
)

func TestAutomatedRoutingRunCannotQualifyModelComparison(t *testing.T) {
	now := time.Date(2026, 11, 27, 18, 0, 0, 0, time.UTC)
	suite := routingTestSuite()
	receipt := completeValidation(suite, now.Add(-time.Hour))
	runner := NewRunner(identityTestResolver{}, routingTestClient{}, scheduletest.New(now), func() string { return "routing-run" }, IdentityEvidenceReaders{
		Caller:     identityTestCaller{identity: CallerIdentity{ID: "trusted-caller", Version: "trusted-build"}},
		Validation: identityTestValidation{record: receipt},
	})

	run, err := runner.run(context.Background(), suite, "test", 5, SearchCallOptions{}, true)
	require.NoError(t, err)
	require.True(t, automaticRoutingEvidence(suite, run, receipt, now, corpusDigest(suite)))
	require.False(t, AutomaticRoutingEvidence(suite, run, receipt, now), "the production pin does not approve the synthetic corpus")
	require.Equal(t, int32(2), run.GetAggregate().GetMet())
	require.Nil(t, run.GetAggregate().FixedDenominatorRecall)
	identity := run.GetComparisonIdentity()
	require.Equal(t, routingBaselineVersion, identity.GetEvaluationVersion())
	require.Equal(t, CorpusValidationReceiptDigest(receipt.Result), identity.GetProviderValidationSha256())
	require.Empty(t, identity.GetDenominatorCaseIds())
	require.Empty(t, identity.GetDenominatorSha256())
	require.Empty(t, identity.GetCallerId())
	require.ErrorContains(t, ValidatePromotionIdentity(identity), "denominator_sha256 is unbound")
}

func TestAutomatedRoutingRunRequiresProviderDegradationEvidence(t *testing.T) {
	now := time.Date(2026, 11, 27, 18, 0, 0, 0, time.UTC)
	suite := routingTestSuite()
	receipt := completeValidation(suite, now)
	for _, tc := range []struct {
		name   string
		client routingTestClient
		reason string
	}{
		{"missing telemetry", routingTestClient{omitTelemetry: true}, "missing provider degradation evidence"},
		{"too many degraded cases", routingTestClient{degradePositive: true}, "degradation exceeded 10% (1/2 cases)"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			runner := NewRunner(identityTestResolver{}, tc.client, scheduletest.New(now), func() string { return "routing-run" }, IdentityEvidenceReaders{
				Validation: identityTestValidation{record: receipt},
			})
			run, err := runner.run(context.Background(), suite, "test", 5, SearchCallOptions{}, true)
			require.NoError(t, err)
			require.Equal(t, int32(2), run.GetAggregate().GetMet())
			require.True(t, run.GetDegraded())
			require.Contains(t, run.GetDegradedReason(), tc.reason)
			require.False(t, automaticRoutingEvidence(suite, run, receipt, now, corpusDigest(suite)))
		})
	}
}

func TestAutomatedRoutingEvidenceRequiresCurrentSuiteAndValidationAndPassingRun(t *testing.T) {
	now := time.Date(2026, 11, 27, 18, 0, 0, 0, time.UTC)
	suite := routingTestSuite()
	approvedCorpus := corpusDigest(suite)
	receipt := completeValidation(suite, now.Add(-time.Hour))
	run := &evalv1.EvalRun{
		SuiteId: suite.GetSuiteId(), Tier: "provider_direct", CreatedAt: now.Add(-time.Minute).Format(timeFormat),
		ComparisonIdentity: &evalv1.EvaluationIdentity{
			EvaluationVersion: routingBaselineVersion, CorpusId: suite.GetSuiteId(), CorpusProviderId: suite.GetProviderId(), CorpusSha256: approvedCorpus,
			ProviderValidationSha256: CorpusValidationReceiptDigest(receipt.Result), ProviderValidationAt: receipt.CreatedAt.Format(timeFormat),
		},
		Aggregate: &evalv1.EvalAggregate{GradedCases: 2, Met: 2, PassRate: 1, LatencyP95Ms: 1500},
	}
	require.True(t, automaticRoutingEvidence(suite, run, receipt, now, approvedCorpus))
	require.True(t, automaticRoutingEvidence(suite, run, completeValidation(suite, now), now, approvedCorpus), "subsequent valid receipts can refresh live label evidence")

	for _, tc := range []struct {
		name   string
		mutate func(*evalv1.EvalSuite, *evalv1.EvalRun, *CorpusValidationRecord)
	}{
		{"changed query", func(s *evalv1.EvalSuite, _ *evalv1.EvalRun, _ *CorpusValidationRecord) { s.Cases[0].Query = "changed" }},
		{"changed scope", func(s *evalv1.EvalSuite, _ *evalv1.EvalRun, _ *CorpusValidationRecord) {
			s.Cases[0].Scope = "scenario:changed"
		}},
		{"stale validation", func(_ *evalv1.EvalSuite, _ *evalv1.EvalRun, v *CorpusValidationRecord) {
			v.CreatedAt = now.Add(-providerValidationFreshnessWindow - time.Second)
		}},
		{"older receipt", func(_ *evalv1.EvalSuite, _ *evalv1.EvalRun, v *CorpusValidationRecord) {
			v.CreatedAt = receipt.CreatedAt.Add(-time.Second)
		}},
		{"mismatched receipt digest", func(_ *evalv1.EvalSuite, r *evalv1.EvalRun, _ *CorpusValidationRecord) {
			r.ComparisonIdentity.ProviderValidationSha256 = strings.Repeat("f", 64)
		}},
		{"missing bound receipt time", func(_ *evalv1.EvalSuite, r *evalv1.EvalRun, _ *CorpusValidationRecord) {
			r.ComparisonIdentity.ProviderValidationAt = ""
		}},
		{"bound receipt postdates run", func(_ *evalv1.EvalSuite, r *evalv1.EvalRun, _ *CorpusValidationRecord) {
			r.ComparisonIdentity.ProviderValidationAt = now.Format(timeFormat)
		}},
		{"label no longer live", func(_ *evalv1.EvalSuite, _ *evalv1.EvalRun, v *CorpusValidationRecord) {
			v.Result.Rollup.Live = 0
			v.Result.Rollup.Hard = 1
			v.Result.Cases[0].Referential = evalv1.ReferentialOutcome_REFERENTIAL_OUTCOME_HARD
		}},
		{"wrong tier", func(_ *evalv1.EvalSuite, r *evalv1.EvalRun, _ *CorpusValidationRecord) { r.Tier = "federated" }},
		{"stale run", func(_ *evalv1.EvalSuite, r *evalv1.EvalRun, _ *CorpusValidationRecord) {
			r.CreatedAt = now.Add(-providerValidationFreshnessWindow - time.Second).Format(timeFormat)
		}},
		{"degraded run", func(_ *evalv1.EvalSuite, r *evalv1.EvalRun, _ *CorpusValidationRecord) { r.Degraded = true }},
		{"unavailable case", func(_ *evalv1.EvalSuite, r *evalv1.EvalRun, _ *CorpusValidationRecord) {
			r.Aggregate.UnavailableCases++
		}},
		{"missed case", func(_ *evalv1.EvalSuite, r *evalv1.EvalRun, _ *CorpusValidationRecord) { r.Aggregate.Met-- }},
		{"omitted case", func(_ *evalv1.EvalSuite, r *evalv1.EvalRun, _ *CorpusValidationRecord) {
			r.Aggregate.Met--
			r.Aggregate.GradedCases--
		}},
		{"over latency budget", func(_ *evalv1.EvalSuite, r *evalv1.EvalRun, _ *CorpusValidationRecord) { r.Aggregate.LatencyP95Ms++ }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			changedSuite := proto.Clone(suite).(*evalv1.EvalSuite)
			changedRun := proto.Clone(run).(*evalv1.EvalRun)
			changedReceipt := cloneValidation(receipt)
			tc.mutate(changedSuite, changedRun, changedReceipt)
			require.False(t, automaticRoutingEvidence(changedSuite, changedRun, changedReceipt, now, approvedCorpus))
		})
	}
}

func routingTestSuite() *evalv1.EvalSuite {
	return &evalv1.EvalSuite{
		SuiteId: "source-ledger.scopes.primary", ProviderId: "source-ledger.scopes",
		Cases: []*evalv1.EvalCase{
			{CaseId: "positive", Query: "test positive", Scope: "scenario:fixture", ExpectIds: []string{"doc"}, ExpectWithinTopK: 1},
			{CaseId: "negative", Query: "test negative", ExpectNoStrongHit: true},
		},
	}
}

type routingTestClient struct {
	omitTelemetry   bool
	degradePositive bool
}

func (c routingTestClient) Search(_ context.Context, _ *registryv1.ProviderDescriptor, query string, _ int32, opts SearchCallOptions) ([]*routingv1.SearchHit, error) {
	if !c.omitTelemetry && opts.ReportDegradation != nil {
		opts.ReportDegradation(c.degradePositive && query == "test positive")
	}
	if query == "test negative" {
		return nil, nil
	}
	if opts.Scope != "scenario:fixture" {
		return nil, errors.New("incorrect provider scope")
	}
	return []*routingv1.SearchHit{{Id: "doc", Score: 0.9}}, nil
}

func (routingTestClient) Snapshot(context.Context, *registryv1.ProviderDescriptor) *evalv1.ConfigSnapshot {
	return completeSnapshot()
}
