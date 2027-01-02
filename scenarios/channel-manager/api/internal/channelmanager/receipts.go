package channelmanager

import (
	"errors"
	"fmt"
	"slices"
	"time"
)

// ReleaseReceipt is the durable publication ledger owned by Channel Manager.
// A receipt is created when an approved draft is accepted into the unified
// queue and is updated only by the executor that completes that queued action.
// Content Desk receives this projection; it never receives identity state.
type ReleaseReceipt struct {
	Package              *ReleasePackage          `json:"package,omitempty"`
	Attempt              *ReleaseAttempt          `json:"attempt,omitempty"`
	Evidence             []PublicationObservation `json:"evidence,omitempty"`
	ID                   string                   `json:"id"`
	DraftID              string                   `json:"draft_id"`
	DraftRevisionID      string                   `json:"draft_revision_id"`
	ActionID             string                   `json:"action_id"`
	IdentityID           string                   `json:"identity_id"`
	Lane                 string                   `json:"lane"`
	IdempotencyKey       string                   `json:"idempotency_key"`
	Status               string                   `json:"status"`
	OutcomeSource        string                   `json:"outcome_source"`
	ProviderState        string                   `json:"provider_state"`
	ProviderScheduleID   string                   `json:"provider_schedule_id"`
	ProviderScheduledFor time.Time                `json:"provider_scheduled_for"`
	ProviderObservedAt   time.Time                `json:"provider_observed_at"`
	ProviderStateHistory []ProviderReleaseState   `json:"provider_state_history"`
	PlatformPostID       string                   `json:"platform_post_id"`
	PublishedURL         string                   `json:"published_url"`
	FirstCommentStatus   string                   `json:"first_comment_status"`
	FirstCommentEvidence string                   `json:"first_comment_evidence"`
	AssetIDs             []string                 `json:"asset_ids"`
	DisclosureVisible    bool                     `json:"disclosure_visible"`
	DeliveryStatus       string                   `json:"delivery_status"`
	DeliveryError        string                   `json:"delivery_error"`
	CreatedAt            time.Time                `json:"created_at"`
	CompletedAt          time.Time                `json:"completed_at"`
}

type ReleaseOptions struct {
	AssetIDs          []string
	DisclosureVisible bool
	DraftRevisionID   string
}

// ProviderReleaseState is an append-only source-owned observation of a
// provider's release lifecycle. The queue's Action status remains Channel
// Manager dispatch state and is never rewritten by this record.
type ProviderReleaseState struct {
	State        string    `json:"state"`
	Reference    string    `json:"reference,omitempty"`
	ScheduledFor time.Time `json:"scheduled_for"`
	ObservedAt   time.Time `json:"observed_at"`
}

// MetricSample is an append-only observation attributed to one release. The
// delivery state is separate from collection so a temporary Content Desk
// outage cannot lose or duplicate the measurement.
type MetricSample struct {
	ID             string    `json:"id"`
	ReleaseID      string    `json:"release_id"`
	DraftID        string    `json:"draft_id"`
	Metric         string    `json:"metric"`
	Value          float64   `json:"value"`
	ObservedAt     time.Time `json:"observed_at"`
	DeliveryStatus string    `json:"delivery_status"`
}

func (r ReleaseReceipt) Complete() bool {
	return r.Status == "published" || r.Status == "partial"
}

// CompleteRelease records the outcome of the already-queued publish action.
// It is deliberately separate from Complete because a warming action has no
// post receipt and a release must never be inferred from arbitrary evidence.
func (s *Service) CompleteRelease(actionID, platformPostID, publishedURL, firstCommentStatus, firstCommentEvidence string, at time.Time) (*ReleaseReceipt, error) {
	return s.completeRelease(actionID, platformPostID, publishedURL, firstCommentStatus, firstCommentEvidence, at, "manual_owner_report", "operator")
}

func (s *Service) completeRelease(actionID, platformPostID, publishedURL, firstCommentStatus, firstCommentEvidence string, at time.Time, source, actorType string) (*ReleaseReceipt, error) {
	a := s.Actions[actionID]
	if a == nil || a.Kind != "publish" {
		return nil, errors.New("publish action not found")
	}
	if platformPostID == "" || publishedURL == "" {
		return nil, errors.New("published release requires platform post id and URL")
	}
	receipt := s.byAction(actionID)
	if receipt == nil {
		return nil, errors.New("release receipt not found for action")
	}
	if receipt.Complete() {
		if !receipt.matchesOutcome(platformPostID, publishedURL, firstCommentStatus, firstCommentEvidence) {
			return nil, errors.New("conflicting publication evidence")
		}
		return receipt, nil
	}
	if err := s.checkCompletion(a, receipt, platformPostID, publishedURL); err != nil {
		return nil, err
	}
	return s.commitOutcome(a, receipt, platformPostID, publishedURL, firstCommentStatus, firstCommentEvidence, at, source, actorType)
}

func (r *ReleaseReceipt) matchesOutcome(id, link, comment, evidence string) bool {
	return r.PlatformPostID == id && r.PublishedURL == link && r.FirstCommentStatus == comment && r.FirstCommentEvidence == evidence
}

func (s *Service) checkCompletion(a *Action, r *ReleaseReceipt, id, link string) error {
	if r.Package != nil && (r.Attempt == nil || a.Status != Executing) {
		return errors.New("release has no committed handoff")
	}
	for _, prior := range s.Releases {
		if prior.Complete() && (prior.PublishedURL == link || prior.IdentityID == a.IdentityID && prior.PlatformPostID == id) {
			return errors.New("publication already credited to another release")
		}
	}
	return nil
}

func (s *Service) commitOutcome(a *Action, receipt *ReleaseReceipt, platformPostID, publishedURL, firstCommentStatus, firstCommentEvidence string, at time.Time, source, actorType string) (*ReleaseReceipt, error) {
	if err := s.completeAction(a, publishedURL, at); err != nil {
		return nil, err
	}
	receipt.PlatformPostID = platformPostID
	receipt.PublishedURL = publishedURL
	receipt.FirstCommentStatus = firstCommentStatus
	receipt.FirstCommentEvidence = firstCommentEvidence
	receipt.CompletedAt = at
	receipt.OutcomeSource = source
	if firstCommentStatus == "failed" {
		receipt.Status = "partial"
	} else {
		receipt.Status = "published"
	}
	receipt.DeliveryStatus = "pending"
	receipt.DeliveryError = ""
	for _, assetID := range receipt.AssetIDs {
		s.AssetPublications[assetID] = receipt.IdentityID
	}
	s.appendActivity(ActivityEvent{EventType: "release.completed", OccurredAt: at, IdentityID: a.IdentityID, ActionID: a.ID, ReleaseID: receipt.ID, ExecutionID: a.ExecutionID, ActorType: actorType, ExecutorType: a.Executor, CorrelationID: receipt.IdempotencyKey, ArtifactRefs: []string{publishedURL}, Details: map[string]string{"status": receipt.Status, "first_comment_status": firstCommentStatus, "outcome_source": source}})
	return receipt, nil
}

// RecordProviderReleaseState records a provider-held/scheduled state reported
// by an injected provider adapter or owner reconciliation. It makes no network
// call and does not change the local action queue. A provider schedule requires
// an exact approved draft revision so projections cannot imply a revision that
// was never admitted.
func (s *Service) RecordProviderReleaseState(releaseID, state, reference string, scheduledFor, at time.Time) (*ReleaseReceipt, error) {
	if err := validProviderState(state, reference, scheduledFor, at); err != nil {
		return nil, err
	}
	receipt := s.FindRelease(releaseID)
	if receipt == nil {
		return nil, errors.New("release receipt not found")
	}
	if receipt.DraftRevisionID == "" {
		return nil, errors.New("release has no approved draft revision binding")
	}
	if receipt.Complete() {
		return nil, errors.New("completed release cannot accept a provider-held or provider-scheduled state")
	}
	if repeat, err := receipt.replayedState(state, reference, scheduledFor, at); err != nil || repeat {
		return receipt, err
	}
	receipt.ProviderState = state
	receipt.ProviderScheduleID = reference
	receipt.ProviderScheduledFor = scheduledFor.UTC()
	receipt.ProviderObservedAt = at.UTC()
	receipt.ProviderStateHistory = append(receipt.ProviderStateHistory, ProviderReleaseState{State: state, Reference: reference, ScheduledFor: scheduledFor.UTC(), ObservedAt: at.UTC()})
	s.appendActivity(ActivityEvent{EventType: "release.provider_state_observed", OccurredAt: at.UTC(), IdentityID: receipt.IdentityID, ReleaseID: receipt.ID, ActorType: "system", CorrelationID: receipt.IdempotencyKey, Details: map[string]string{"provider_state": state}})
	return receipt, nil
}

// RecordVerifiedReleaseOutcome is the adapter/reconciliation seam for a
// provider-originated receipt. The caller must provide the actual receipt
// facts; this method does not contact a provider or infer success.
func (s *Service) RecordVerifiedReleaseOutcome(actionID, platformPostID, publishedURL, firstCommentStatus, firstCommentEvidence string, at time.Time) (*ReleaseReceipt, error) {
	receipt, err := s.completeRelease(actionID, platformPostID, publishedURL, firstCommentStatus, firstCommentEvidence, at, "verified_provider_receipt", "system")
	if err != nil {
		return nil, err
	}
	if receipt.OutcomeSource == "verified_provider_receipt" {
		return receipt, nil
	}
	receipt.OutcomeSource = "verified_provider_receipt"
	s.appendActivity(ActivityEvent{EventType: "release.provider_receipt_reconciled", OccurredAt: at.UTC(), IdentityID: receipt.IdentityID, ActionID: actionID, ReleaseID: receipt.ID, ActorType: "system", CorrelationID: receipt.IdempotencyKey})
	return receipt, nil
}

func (s *Service) RecordMetric(releaseID, sampleID, metric string, value float64, observedAt time.Time) (*MetricSample, error) {
	if sampleID == "" || metric == "" {
		return nil, errors.New("metric sample requires id and metric")
	}
	if prior := s.MetricSamples[sampleID]; prior != nil {
		return prior, nil
	}
	receipt := s.FindRelease(releaseID)
	if receipt == nil || !receipt.Complete() {
		return nil, errors.New("metrics require completed release receipt")
	}
	sample := &MetricSample{ID: sampleID, ReleaseID: releaseID, DraftID: receipt.DraftID, Metric: metric, Value: value, ObservedAt: observedAt, DeliveryStatus: "pending"}
	s.MetricSamples[sampleID] = sample
	s.appendActivity(ActivityEvent{EventType: "metric.recorded", OccurredAt: observedAt, IdentityID: receipt.IdentityID, ReleaseID: releaseID, ActorType: "operator", CorrelationID: sampleID, Details: map[string]string{"metric": metric}})
	return sample, nil
}

func (s *Service) AcknowledgeMetric(sampleID string) error {
	sample := s.MetricSamples[sampleID]
	if sample == nil {
		return errors.New("metric sample not found")
	}
	sample.DeliveryStatus = "acknowledged"
	s.appendActivity(ActivityEvent{EventType: "metric.acknowledged", OccurredAt: s.clock.Now().UTC(), IdentityID: "", ReleaseID: sample.ReleaseID, ActorType: "system", CorrelationID: sampleID})
	return nil
}

// MarkReleaseDelivery records the Content Desk inbox acknowledgement without
// mutating the immutable platform outcome. Failed delivery stays retryable.
func (s *Service) MarkReleaseDelivery(releaseID string, delivered bool, deliveryErr string) error {
	receipt := s.FindRelease(releaseID)
	if receipt == nil || !receipt.Complete() {
		return fmt.Errorf("completed release %q not found", releaseID)
	}
	// Concurrent deliveries can finish in either order. Acknowledgement
	// makes this outbox entry terminal, even when an earlier attempt fails.
	if receipt.DeliveryStatus == "delivered" {
		return nil
	}
	if delivered {
		receipt.DeliveryStatus, receipt.DeliveryError = "delivered", ""
		s.appendActivity(ActivityEvent{EventType: "release.delivery_acknowledged", OccurredAt: s.clock.Now().UTC(), IdentityID: receipt.IdentityID, ReleaseID: receipt.ID, ActorType: "system", CorrelationID: receipt.IdempotencyKey})
		return nil
	}
	receipt.DeliveryStatus, receipt.DeliveryError = "pending", deliveryErr
	s.appendActivity(ActivityEvent{EventType: "release.delivery_pending", OccurredAt: s.clock.Now().UTC(), IdentityID: receipt.IdentityID, ReleaseID: receipt.ID, ActorType: "system", CorrelationID: receipt.IdempotencyKey})
	return nil
}

func (s *Service) Release(identityID, lane, draftID, key string, at time.Time) (*ReleaseReceipt, error) {
	return s.ReleaseWithOptions(identityID, lane, draftID, key, ReleaseOptions{}, at)
}

func (s *Service) ReleaseWithOptions(identityID, lane, draftID, key string, options ReleaseOptions, at time.Time) (*ReleaseReceipt, error) {
	if key == "" || draftID == "" {
		return nil, errors.New("release requires draft id and idempotency key")
	}
	if prior := s.Releases[key]; prior != nil {
		if !prior.matchesAdmission(identityID, lane, draftID, options) {
			return nil, errors.New("release idempotency key is already bound to different release details")
		}
		return prior, nil
	}
	if s.Eligibility(identityID, lane) != "eligible" {
		return nil, errors.New("identity is not eligible")
	}
	identity := s.Identities[identityID]
	platform := s.platformFor(identity)
	if platform.requiresDisclosure(identity) && !options.DisclosureVisible {
		return nil, errors.New("persona-actor release requires visible platform disclosure")
	}
	if err := s.reserveMedia(identityID, options.AssetIDs); err != nil {
		return nil, err
	}
	a, err := s.Enqueue(identityID, "publish", at, 0, key)
	if err != nil {
		return nil, err
	}
	receipt := &ReleaseReceipt{ID: "rel-" + a.ID, DraftID: draftID, DraftRevisionID: options.DraftRevisionID, ActionID: a.ID, IdentityID: identityID, Lane: lane, IdempotencyKey: key, Status: "queued", ProviderStateHistory: []ProviderReleaseState{}, FirstCommentStatus: "not_requested", AssetIDs: append([]string(nil), options.AssetIDs...), DisclosureVisible: options.DisclosureVisible, CreatedAt: at}
	s.Releases[key] = receipt
	s.appendActivity(ActivityEvent{EventType: "release.queued", OccurredAt: at, IdentityID: identityID, ActionID: a.ID, ReleaseID: receipt.ID, ActorType: "system", CorrelationID: key, Details: map[string]string{"draft_id": draftID, "lane": lane}})
	return receipt, nil
}

func validProviderState(state, reference string, scheduledFor, at time.Time) error {
	if state != "provider_held" && state != "provider_scheduled" {
		return errors.New("provider release state must be provider_held or provider_scheduled")
	}
	if reference == "" || at.IsZero() {
		return errors.New("provider state requires reference and observation time")
	}
	if state == "provider_scheduled" && scheduledFor.IsZero() {
		return errors.New("provider_scheduled state requires provider-reported scheduled time")
	}
	if state == "provider_held" && !scheduledFor.IsZero() {
		return errors.New("provider_held state cannot carry a scheduled time")
	}
	return nil
}
func (receipt *ReleaseReceipt) replayedState(state, reference string, scheduledFor, at time.Time) (bool, error) {
	if len(receipt.ProviderStateHistory) > 0 {
		last := receipt.ProviderStateHistory[len(receipt.ProviderStateHistory)-1]
		if at.Before(last.ObservedAt) {
			return false, errors.New("provider state observation predates the latest recorded observation")
		}
		if receipt.ProviderState == state && receipt.ProviderScheduleID == reference && receipt.ProviderScheduledFor.Equal(scheduledFor) && at.Equal(receipt.ProviderObservedAt) {
			return true, nil
		}
	}
	if receipt.ProviderState == "provider_scheduled" && state == "provider_held" {
		return false, errors.New("provider release state cannot move from scheduled back to held")
	}
	return false, nil
}

func (r *ReleaseReceipt) matchesAdmission(identityID, lane, draftID string, o ReleaseOptions) bool {
	return r.IdentityID == identityID && r.Lane == lane && r.DraftID == draftID && r.DraftRevisionID == o.DraftRevisionID && r.DisclosureVisible == o.DisclosureVisible && slices.Equal(r.AssetIDs, o.AssetIDs)
}
func (s *Service) reserveMedia(identityID string, ids []string) error {
	for _, assetID := range ids {
		if assetID == "" {
			return errors.New("release asset id must not be empty")
		}
		for _, held := range s.Releases {
			if !held.Complete() && held.Status != "cancelled" && slices.Contains(held.AssetIDs, assetID) {
				return errors.New("asset already reserved for another release")
			}
		}
		if publishedBy := s.AssetPublications[assetID]; publishedBy != "" && publishedBy != identityID {
			return fmt.Errorf("asset %q was already published by identity %q", assetID, publishedBy)
		}
	}
	return nil
}

func (p Platform) requiresDisclosure(i *Identity) bool {
	return i.Purpose == "persona-actor" && p.DisclosureRequired
}
