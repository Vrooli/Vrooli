package readiness

import (
	"context"
	"errors"
	"fmt"
	"time"
)

func (e *reviewEvaluation) collect(ctx context.Context) ([]EvidenceItem, []Signal, error) {
	provided := make(map[string]EvidenceItem, len(e.request.ProvidedEvidence))
	for _, item := range e.request.ProvidedEvidence {
		if _, exists := provided[item.CriterionID]; exists {
			return nil, nil, fmt.Errorf("duplicate provided evidence for %q", item.CriterionID)
		}
		provided[item.CriterionID] = item
	}
	active, err := e.preparer.Repository.ListActiveWaivers(ctx, e.review.Key, e.now)
	if err != nil {
		return nil, nil, err
	}
	// Compile the owner preview once, before either comparison producer.
	// Keep the owner's observation even when it contradicts local history.
	e.request.ResolvedPredecessor = nil
	var preview []EvidenceItem
	if criterion, ok := e.policy.ByID()["existing-cloud-update-preview"]; ok {
		item, err := e.evaluateItem(ctx, criterion, EvidenceItem{})
		if err != nil {
			return nil, nil, err
		}
		preview = []EvidenceItem{item}
	}
	e.resolveComparison(ctx, preview)
	waivers := waiversByCriterion(active)
	evidence := make([]EvidenceItem, 0, len(e.policy.Items))
	signals := make([]Signal, 0, len(e.policy.Items))
	for _, criterion := range e.policy.Items {
		var item EvidenceItem
		if criterion.ID == "existing-cloud-update-preview" {
			item = preview[0]
		} else {
			item, err = e.evaluateItem(ctx, criterion, provided[criterion.ID])
			if err != nil {
				return nil, nil, err
			}
		}
		if waiver, ok := waivers[criterion.ID]; ok {
			item.applyWaiver(criterion, waiver)
		}
		evidence = append(evidence, item)
		signals = append(signals, item.signal())
	}
	return evidence, signals, nil
}

func (item *EvidenceItem) applyWaiver(criterion Item, waiver ReviewWaiver) {
	if !criterion.Waiver.Eligible || item.Status == SignalPassed || item.Status == SignalNotApplicable {
		return
	}
	item.Status = SignalWaived
	item.Detail = fmt.Sprintf("waived by %s until %s: %s", waiver.Actor, waiver.ExpiresAt.UTC().Format(time.RFC3339), waiver.Reason)
}

func (item EvidenceItem) signal() Signal {
	return Signal{
		ItemID: item.CriterionID, Status: item.Status, Source: item.Producer, Commit: item.CandidateCommit,
		ObservedAt: item.ObservedAt, Detail: item.Detail, ProducerVersion: item.ProducerVersion, ArtifactDigest: item.ArtifactDigest,
		Target: item.Target, Environment: item.Environment, PolicyVersion: item.PolicyVersion, Reference: item.Reference,
		Applicability: item.Applicability, ApplicabilityReason: item.ApplicabilityReason,
	}
}

func (e *reviewEvaluation) evaluateItem(ctx context.Context, criterion Item, provided EvidenceItem) (EvidenceItem, error) {
	id := e.review.Identity
	rule := criterion.Applicability
	applicability, reason := resolveApplicability(rule, e.request.Facts, e.review.ComparisonMode, id.Scenario)
	knownFact := scopeFact(rule) && applicability != "unknown"
	if knownFact {
		reason = e.declarationReason(rule)
	}
	if applicability == "not_applicable" {
		return notApplicableEvidence(e.review.Key, id, criterion, e.target, e.now, reason), nil
	}
	if e.review.ComparisonMode == ComparisonUnavailable && (rule == "deployed_predecessor" || rule == "deployed_predecessor_with_schema_change") {
		// Never attach an old comparison or run an owner without a baseline.
		if e.comparisonIssue != "" {
			reason = e.comparisonIssue
		}
		item := unavailableEvidence(e.review.Key, id, criterion, e.target, e.now, reason)
		item.Status, item.Detail = SignalUnknown, reason
		return item, nil
	}
	item, migrationOwner, err := e.observe(ctx, criterion, provided)
	if err != nil {
		item = unavailableEvidence(e.review.Key, id, criterion, e.target, e.now, err.Error())
	}
	if err := e.bindEvidence(&item, criterion); err != nil {
		return EvidenceItem{}, err
	}
	if knownFact {
		item.Applicability, item.ApplicabilityReason = applicability, reason
	}
	if applicability == "unknown" && !item.ownerResolved(criterion, migrationOwner) {
		item.Status = SignalUnknown
		item.Applicability = "unknown"
		item.Detail = reason
		if scopeFact(rule) {
			item.Detail += ". Choose the release details for this candidate and prepare again"
		}
	}
	return item, nil
}

func (e *reviewEvaluation) declarationReason(rule string) string {
	source := "release declaration"
	if _, ok := e.resolved[rule]; ok {
		id := e.review.Identity
		source = "signed candidate " + id.CandidateID + " at " + id.CandidateCommit
	} else if e.request.DeclaredBy != "" {
		source = "declared by " + e.request.DeclaredBy
	}
	return fmt.Sprintf("%s=%s (%s)", rule, e.request.Facts[rule], source)
}

// Only an unbound mechanical check can use caller-provided observations.
// A configured producer owns the result even when its current run fails.
func (e *reviewEvaluation) observe(ctx context.Context, criterion Item, provided EvidenceItem) (EvidenceItem, bool, error) {
	id := e.review.Identity
	binding := criterion.ProducerBinding()
	if binding == "" && criterion.HumanReview == nil && provided.CriterionID != "" {
		return provided, false, nil
	}
	migration := criterion.Applicability == "deployed_predecessor_with_schema_change" && e.review.ComparisonMode == ComparisonComparable
	producer := e.preparer.Producers[binding]
	if typed, ok := producer.(PrepareInputEvidenceProducer); ok {
		item, err := typed.CollectForPrepare(ctx, id, criterion, &e.request)
		return item, migration, err
	}
	if migration {
		return EvidenceItem{}, false, errors.New("predecessor-dependent evidence requires current owner execution with the exact resolved predecessor")
	}
	if producer != nil {
		item, err := producer.Collect(ctx, id, criterion)
		return item, false, err
	}
	item, err := e.storedObservation(ctx, criterion)
	return item, false, err
}

func (e *reviewEvaluation) storedObservation(ctx context.Context, criterion Item) (EvidenceItem, error) {
	binding := criterion.ProducerBinding()
	if binding == "" {
		if criterion.HumanReview == nil {
			return EvidenceItem{}, errors.New("producer binding is unavailable")
		}
		return pendingHumanEvidence(e.review.Key, e.review.Identity, criterion, e.target, e.now), nil
	}
	observed, err := e.preparer.Repository.FindObservation(ctx, e.review.Identity, criterion.ID, binding)
	if err != nil {
		return EvidenceItem{}, fmt.Errorf("read %s observation: %w", binding, err)
	}
	if observed == nil {
		return EvidenceItem{}, fmt.Errorf("read %s observation: owner returned no observation", binding)
	}
	return *observed, nil
}

func (e *reviewEvaluation) bindEvidence(item *EvidenceItem, criterion Item) error {
	item.ReviewKey = e.review.Key
	if item.CriterionID != criterion.ID {
		return fmt.Errorf("producer returned criterion %q for %q", item.CriterionID, criterion.ID)
	}
	if !item.matches(e.review.Identity) {
		item.Status = SignalStale
		item.Detail = "evidence identity does not match the candidate review"
	}
	if item.Target == "" {
		item.Target = e.target
	}
	if item.Environment == "" {
		item.Environment = e.review.Identity.Channel
	}
	if item.Applicability == "" {
		item.Applicability = "applicable"
	}
	if item.ObservedAt.IsZero() {
		item.ObservedAt = e.now
	}
	if item.Reference == "" {
		return fmt.Errorf("evidence for %q has no external reference", criterion.ID)
	}
	return nil
}

// Only the destination owner or the producer that inspected this exact
// predecessor can resolve an otherwise unknown applicability.
func (item EvidenceItem) ownerResolved(criterion Item, migrationOwner bool) bool {
	exempt := item.Applicability == "not_applicable" && item.Status == SignalNotApplicable
	if criterion.ID == "existing-cloud-update-preview" && exempt {
		return true
	}
	if !migrationOwner || item.Producer != criterion.Owner {
		return false
	}
	return exempt || (item.Applicability == "applicable" && item.Status != SignalNotApplicable)
}
