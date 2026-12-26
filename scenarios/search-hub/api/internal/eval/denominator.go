package eval

import (
	"context"
	"fmt"
	"net/url"
	"slices"
	"sort"
	"strings"
	"time"

	aisearch "github.com/vrooli/ai-go/search"
	evalv1 "github.com/vrooli/vrooli/packages/proto/gen/go/search-hub/v1/eval"
	"google.golang.org/protobuf/proto"
)

// NewFixedDenominatorSnapshot creates a typed, owner-persistable snapshot from
// exactly the currently reviewed positive cases. The reviewer and evidence URI
// are explicit; provider validation is separate evidence and is not accepted as
// a substitute for this independent review.
func NewFixedDenominatorSnapshot(suite *evalv1.EvalSuite, reviewerID, evidenceURI string, reviewedAt time.Time) (*evalv1.FixedDenominatorSnapshot, error) {
	if suite == nil {
		return nil, fmt.Errorf("suite is required")
	}
	if strings.TrimSpace(reviewerID) == "" || strings.EqualFold(strings.TrimSpace(reviewerID), strings.TrimSpace(suite.GetProviderId())) {
		return nil, fmt.Errorf("reviewer_id must identify a reviewer independent of provider %q", suite.GetProviderId())
	}
	if err := validateReviewEvidenceURI(evidenceURI); err != nil {
		return nil, err
	}
	if reviewedAt.IsZero() {
		return nil, fmt.Errorf("review timestamp is required")
	}
	ids := reviewedPositiveCaseIDs(suite)
	if len(ids) == 0 {
		return nil, fmt.Errorf("suite has no reviewed positive cases to freeze")
	}
	byID := make(map[string]*evalv1.EvalCase, len(suite.GetCases()))
	for _, c := range suite.GetCases() {
		if c != nil {
			byID[c.GetCaseId()] = c
		}
	}
	caseSnapshots := make([]*evalv1.EvalCase, 0, len(ids))
	searchCases := make([]aisearch.TestCase, 0, len(ids))
	for _, id := range ids {
		c := byID[id]
		if c == nil {
			return nil, fmt.Errorf("reviewed positive case %q is missing from suite", id)
		}
		copy := proto.Clone(c).(*evalv1.EvalCase)
		caseSnapshots = append(caseSnapshots, copy)
		searchCases = append(searchCases, protoCaseToSearchCase(copy))
	}
	sealed, err := aisearch.NewFixedDenominator(suite.GetSuiteId(), searchCases, strings.TrimSpace(reviewerID), strings.TrimSpace(evidenceURI))
	if err != nil {
		return nil, fmt.Errorf("seal fixed denominator: %w", err)
	}
	return &evalv1.FixedDenominatorSnapshot{
		SuiteId: suite.GetSuiteId(), ProviderId: suite.GetProviderId(), CorpusSha256: corpusDigest(suite),
		ReviewerId: strings.TrimSpace(reviewerID), ReviewEvidenceUri: strings.TrimSpace(evidenceURI),
		ReviewedAt: reviewedAt.UTC().Format(timeFormat), CaseIds: ids, Cases: caseSnapshots,
		DenominatorSha256: sealed.SHA256,
	}, nil
}

// ValidateFixedDenominatorSnapshot re-creates the ai-go seal from the full
// persisted cases and rejects changed labels, omitted IDs, duplicate IDs, or
// reviewer/evidence drift.
func ValidateFixedDenominatorSnapshot(snapshot *evalv1.FixedDenominatorSnapshot) (aisearch.FixedDenominator, error) {
	if snapshot == nil || strings.TrimSpace(snapshot.GetSuiteId()) == "" || strings.TrimSpace(snapshot.GetProviderId()) == "" || strings.TrimSpace(snapshot.GetCorpusSha256()) == "" {
		return aisearch.FixedDenominator{}, fmt.Errorf("fixed denominator snapshot identity is incomplete")
	}
	if strings.TrimSpace(snapshot.GetReviewerId()) == "" || strings.EqualFold(strings.TrimSpace(snapshot.GetReviewerId()), strings.TrimSpace(snapshot.GetProviderId())) {
		return aisearch.FixedDenominator{}, fmt.Errorf("fixed denominator reviewer is missing or is the provider itself")
	}
	if err := validateReviewEvidenceURI(snapshot.GetReviewEvidenceUri()); err != nil {
		return aisearch.FixedDenominator{}, err
	}
	if _, err := time.Parse(timeFormat, snapshot.GetReviewedAt()); err != nil {
		return aisearch.FixedDenominator{}, fmt.Errorf("fixed denominator review timestamp is invalid: %w", err)
	}
	if len(snapshot.GetCases()) == 0 {
		return aisearch.FixedDenominator{}, fmt.Errorf("fixed denominator snapshot has no cases")
	}
	ids := make([]string, 0, len(snapshot.GetCases()))
	cases := make([]aisearch.TestCase, 0, len(snapshot.GetCases()))
	for _, c := range snapshot.GetCases() {
		if c == nil {
			return aisearch.FixedDenominator{}, fmt.Errorf("fixed denominator snapshot contains a nil case")
		}
		ids = append(ids, c.GetCaseId())
		cases = append(cases, protoCaseToSearchCase(c))
	}
	sort.Strings(ids)
	wantIDs := append([]string(nil), snapshot.GetCaseIds()...)
	sort.Strings(wantIDs)
	if !slices.Equal(ids, wantIDs) {
		return aisearch.FixedDenominator{}, fmt.Errorf("fixed denominator case IDs do not match its case snapshots")
	}
	sealed, err := aisearch.NewFixedDenominator(snapshot.GetSuiteId(), cases, snapshot.GetReviewerId(), snapshot.GetReviewEvidenceUri())
	if err != nil {
		return aisearch.FixedDenominator{}, err
	}
	if sealed.SHA256 != snapshot.GetDenominatorSha256() {
		return aisearch.FixedDenominator{}, fmt.Errorf("fixed denominator digest does not match its reviewed cases")
	}
	if err := sealed.Validate(); err != nil {
		return aisearch.FixedDenominator{}, err
	}
	return sealed, nil
}

// evaluationDenominator pairs the persisted review with its validated grader
// input. The zero value denotes a diagnostic run without a frozen review.
type evaluationDenominator struct {
	snapshot *evalv1.FixedDenominatorSnapshot
	sealed   aisearch.FixedDenominator
}

func prepareEvaluationSuite(ctx context.Context, suite *evalv1.EvalSuite, reader FixedDenominatorReader) (*evalv1.EvalSuite, evaluationDenominator, error) {
	if reader == nil {
		return suite, evaluationDenominator{}, nil
	}
	snapshot, err := reader.GetFixedDenominator(ctx, suite.GetSuiteId())
	if err != nil {
		return nil, evaluationDenominator{}, fmt.Errorf("load fixed denominator: %w", err)
	}
	if snapshot == nil {
		return nil, evaluationDenominator{}, fmt.Errorf("fixed denominator independent review is required for suite %q", suite.GetSuiteId())
	}
	if snapshot.GetProviderId() != suite.GetProviderId() {
		return nil, evaluationDenominator{}, fmt.Errorf("fixed denominator provider %q does not match suite provider %q", snapshot.GetProviderId(), suite.GetProviderId())
	}
	sealed, err := ValidateFixedDenominatorSnapshot(snapshot)
	if err != nil {
		return nil, evaluationDenominator{}, fmt.Errorf("validate fixed denominator: %w", err)
	}
	prepared, err := overlayFixedDenominator(suite, snapshot)
	if err != nil {
		return nil, evaluationDenominator{}, fmt.Errorf("prepare fixed denominator suite: %w", err)
	}
	return prepared, evaluationDenominator{snapshot: snapshot, sealed: sealed}, nil
}

func (d evaluationDenominator) grade(ctx context.Context, searcher *preloadedSuiteSearcher, limit int32, results []*evalv1.CaseResult, federated bool) (*aisearch.SuiteReport, error) {
	if d.snapshot == nil {
		return nil, nil
	}
	suite := aisearch.TestSuite{SuiteID: d.sealed.SuiteID, Cases: d.sealed.Cases}
	policy := aisearch.DefaultScoringPolicy
	policy.GateK, policy.DeepK = int(limit), int(limit)
	report, err := aisearch.GradeSuiteOnFixedDenominator(ctx, searcher, suite, d.sealed, policy)
	if err != nil {
		return nil, fmt.Errorf("grade fixed denominator: %w", err)
	}
	byID := make(map[string]*evalv1.CaseResult, len(results))
	for _, result := range results {
		if result != nil {
			byID[result.GetCaseId()] = result
		}
	}
	for _, graded := range report.PerCase {
		result := byID[graded.CaseID]
		if result == nil {
			continue
		}
		switch result.GetOutcome() {
		case "error", "unavailable":
			continue
		case "misrouted", "answered_by_sibling":
			if federated {
				continue
			}
		}
		result.ExpectedRank = int32(graded.ExpectedRank)
		result.ObservedTopScore = graded.ObservedTopScore
		switch {
		case graded.Outcome != aisearch.CaseOutcomeHit:
			if !federated || result.GetOutcome() == "met" || result.GetOutcome() == "no_result" {
				result.Outcome = "below_expectation"
			}
			result.OutcomeReason = "fixed-denominator expected document missing"
		case !federated || result.GetOutcome() == "no_result" || result.GetOutcome() == "below_expectation":
			// A retrieval hit cannot clear a federated routing or margin failure.
			result.Outcome = "met"
			result.OutcomeReason = "fixed-denominator expected document retrieved"
		}
	}
	return &report, nil
}

// overlayFixedDenominator restores the frozen labels and marks newly added
// positives pending review. Its caller has already validated the snapshot.
func overlayFixedDenominator(live *evalv1.EvalSuite, snapshot *evalv1.FixedDenominatorSnapshot) (*evalv1.EvalSuite, error) {
	if live.GetSuiteId() != snapshot.GetSuiteId() {
		return nil, fmt.Errorf("fixed denominator suite %q does not match live suite %q", snapshot.GetSuiteId(), live.GetSuiteId())
	}
	frozen := make(map[string]struct{}, len(snapshot.GetCases()))
	for _, c := range snapshot.GetCases() {
		frozen[c.GetCaseId()] = struct{}{}
	}
	current := proto.Clone(live).(*evalv1.EvalSuite)
	merged := make([]*evalv1.EvalCase, 0, len(live.GetCases())+len(frozen))
	// Preserve the review snapshot's order at the front. The shared grader
	// consumes the cached response queue in the same order, including duplicate
	// query/scope pairs with different expected-document labels.
	for _, c := range snapshot.GetCases() {
		merged = append(merged, proto.Clone(c).(*evalv1.EvalCase))
	}
	for _, c := range current.GetCases() {
		if c == nil {
			continue
		}
		if _, ok := frozen[c.GetCaseId()]; ok {
			continue
		}
		if positiveProtoCase(c) && !IsExcludedEvaluationCase(c) {
			pending := c
			pending.Status = "candidate"
			pending.Tags = append(pending.GetTags(), "fixed-denominator-pending-review")
			merged = append(merged, pending)
			continue
		}
		merged = append(merged, c)
	}
	current.Cases = merged
	return current, nil
}

func applyFixedDenominatorMetrics(aggregate *evalv1.EvalAggregate, report *aisearch.SuiteReport) {
	if aggregate == nil || report == nil {
		return
	}
	aggregate.RetrievalDenominator = int32(report.GradeablePositives)
	aggregate.RetrievalHits = int32(report.Hits)
	if report.GradeablePositives > 0 {
		recall := report.Recall
		aggregate.FixedDenominatorRecall = &recall
	}
}

func validateReviewEvidenceURI(raw string) error {
	value := strings.TrimSpace(raw)
	parsed, err := url.Parse(value)
	if err != nil || parsed == nil || parsed.Scheme == "" || parsed.Host == "" || parsed.User != nil || parsed.Fragment != "" {
		return fmt.Errorf("review_evidence_uri must be an absolute URI with a host and no credentials or fragment")
	}
	return nil
}
