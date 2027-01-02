package eval

import (
	"context"
	"fmt"
	"time"

	evalv1 "github.com/vrooli/vrooli/packages/proto/gen/go/search-hub/v1/eval"
)

const (
	routingBaselineVersion = "search-hub-eval/automated-routing/v1"
	// Keep the automated routing path scoped to the current Memory corpus.
	// Suite registration cannot opt additional or revised cases into it.
	memoryRoutingCorpus = "cd7e9dc15f72665c144e464ee63528f69c3aad937a96de95de3835909fc4e4cf"
)

func approvedRoutingBaseline(suite *evalv1.EvalSuite) bool {
	return routingBaselineMatches(suite, memoryRoutingCorpus)
}

func routingBaselineMatches(suite *evalv1.EvalSuite, approvedCorpus string) bool {
	return suite.GetProviderId() == "source-ledger.scopes" &&
		suite.GetSuiteId() == "source-ledger.scopes.primary" && corpusDigest(suite) == approvedCorpus
}

func routingBaselineValidation(ctx context.Context, reader CorpusValidationReader, suite *evalv1.EvalSuite, now time.Time) (*CorpusValidationRecord, error) {
	if reader == nil {
		return nil, fmt.Errorf("routing baseline requires corpus validation")
	}
	record, err := reader.LatestCorpusValidation(ctx, suite.GetSuiteId())
	if err != nil {
		return nil, fmt.Errorf("load routing baseline corpus validation: %w", err)
	}
	ids := reviewedPositiveCaseIDs(suite)
	if len(ids) == 0 || !validationReceiptMatchesSuite(suite, ids, record, now) ||
		int(record.Result.GetRollup().GetLive()) != len(ids) {
		return nil, fmt.Errorf("routing baseline requires fresh validation of all labels for suite %q", suite.GetSuiteId())
	}
	return record, nil
}

// AutomaticRoutingEvidence checks the automated lane against the current
// suite and validation receipt. All cases and the stricter latency budget
// must pass. Other provider-direct evidence retains its established policy.
func AutomaticRoutingEvidence(suite *evalv1.EvalSuite, run *evalv1.EvalRun, record *CorpusValidationRecord, now time.Time) bool {
	return automaticRoutingEvidence(suite, run, record, now, memoryRoutingCorpus)
}

func automaticRoutingEvidence(suite *evalv1.EvalSuite, run *evalv1.EvalRun, record *CorpusValidationRecord, now time.Time, approvedCorpus string) bool {
	identity := run.GetComparisonIdentity()
	if identity.GetEvaluationVersion() != routingBaselineVersion {
		return true
	}
	if !routingBaselineMatches(suite, approvedCorpus) || run.GetSuiteId() != suite.GetSuiteId() ||
		run.GetTier() != "provider_direct" || identity.GetCorpusId() != suite.GetSuiteId() ||
		identity.GetCorpusSha256() != approvedCorpus || identity.GetCorpusProviderId() != suite.GetProviderId() {
		return false
	}
	created, err := time.Parse(timeFormat, run.GetCreatedAt())
	if err != nil || created.After(now) || now.Sub(created) > providerValidationFreshnessWindow {
		return false
	}
	validatedAt, err := time.Parse(timeFormat, identity.GetProviderValidationAt())
	if err != nil || validatedAt.After(created) || created.Sub(validatedAt) > providerValidationFreshnessWindow {
		return false
	}
	ids := reviewedPositiveCaseIDs(suite)
	if len(ids) == 0 || !isSHA256(identity.GetProviderValidationSha256()) ||
		!validationReceiptMatchesSuite(suite, ids, record, now) ||
		int(record.Result.GetRollup().GetLive()) != len(ids) || record.CreatedAt.Before(validatedAt) {
		return false
	}
	if record.CreatedAt.Equal(validatedAt) && identity.GetProviderValidationSha256() != CorpusValidationReceiptDigest(record.Result) {
		return false
	}
	agg := run.GetAggregate()
	return !run.GetDegraded() && agg.GetGradedCases() == int32(len(suite.GetCases())) &&
		agg.GetMet() == agg.GetGradedCases() && agg.GetUnavailableCases() == 0 &&
		agg.GetLatencyP95Ms() <= 1500
}
