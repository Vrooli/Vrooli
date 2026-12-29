package readinesshandler

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"deployment-manager/readiness"

	"connectrpc.com/connect"
	readinessv1 "github.com/vrooli/vrooli/packages/proto/gen/go/deployment-manager/v1/readiness"
)

const maxOwnerObservationFutureSkew = 5 * time.Minute

// WithEvidenceAuthorization installs the service boundary for owner-reported
// readiness observations. Direct domain tests may omit it; production wiring
// must provide the shared verified-identity check.
func (h *ConnectHandler) WithEvidenceAuthorization(authorize func(context.Context) error) *ConnectHandler {
	h.evidenceAuthorize = authorize
	return h
}

// WithEvidenceBindingAuthorization installs the owner-specific authorization
// boundary for readiness observations. The binding is policy-derived after
// criterion validation; callers cannot use it to select an arbitrary owner.
func (h *ConnectHandler) WithEvidenceBindingAuthorization(authorize func(context.Context, string) error) *ConnectHandler {
	h.evidenceBindingAuthorize = authorize
	return h
}

func (h *ConnectHandler) ReportEvidence(ctx context.Context, req *connect.Request[readinessv1.ReportEvidenceRequest]) (*connect.Response[readinessv1.ReportEvidenceResponse], error) {
	if !validObservation(req) {
		return nil, invalid(errors.New("identity, criterion, producer binding, status, observation time, and evidence reference are required"))
	}
	observedAt, err := h.observationTime(req)
	if err != nil {
		return nil, err
	}
	identity, key, err := (readiness.ReviewIdentity{Scenario: req.Msg.Scenario, ProfileID: req.Msg.ProfileId, CandidateCommit: req.Msg.CandidateCommit, ArtifactDigest: req.Msg.ArtifactDigest, Targets: req.Msg.Targets, Channel: req.Msg.Channel, PolicyVersion: int(req.Msg.PolicyVersion), CandidateID: req.Msg.CandidateId, DestinationRevisionID: req.Msg.DestinationRevisionId, AuthorizationEpoch: req.Msg.AuthorizationEpoch}).CanonicalWithKey()
	if err != nil {
		return nil, invalid(err)
	}
	criterion, ok := policyItem(h.policy, req.Msg.CriterionId)
	if !ok || criterion.ProducerBinding() == "" || criterion.ProducerBinding() != req.Msg.ProducerBinding {
		return nil, failed(errors.New("criterion and producer binding do not match the active readiness policy"))
	}

	if err := h.authorizeObservation(ctx, criterion); err != nil {
		return nil, err
	}
	if criterion.ID == readiness.DesktopDeliveryCriterion && readiness.WindowsDeliveryRequired(identity) {
		return nil, failed(errors.New("Windows installation evidence must come from the measured delivery matrix for this candidate and scope"))
	}
	observation := readiness.EvidenceObservation{
		Identity: identity, CriterionID: criterion.ID, ProducerBinding: req.Msg.ProducerBinding,
		Evidence: readiness.EvidenceItem{
			CriterionID: criterion.ID, Status: readiness.SignalStatus(req.Msg.Status),
			Producer: criterion.Owner, ProducerVersion: req.Msg.ProducerVersion,
			CandidateCommit: identity.CandidateCommit, ArtifactDigest: identity.ArtifactDigest,
			Target: strings.Join(identity.Targets, ","), Environment: identity.Channel,
			PolicyVersion: identity.PolicyVersion, ObservedAt: observedAt,
			Reference: req.Msg.EvidenceReference, Detail: req.Msg.Detail,
		},
	}
	if err := h.repo.SaveObservation(ctx, observation); err != nil {
		return nil, failed(err)
	}
	return connect.NewResponse(&readinessv1.ReportEvidenceResponse{IdentityKey: key, CriterionId: criterion.ID, ProducerBinding: req.Msg.ProducerBinding, Accepted: true}), nil
}

func validObservation(req *connect.Request[readinessv1.ReportEvidenceRequest]) bool {
	return req != nil &&
		req.Msg != nil &&
		req.Msg.ObservedAt != nil &&
		req.Msg.ObservedAt.IsValid() &&
		strings.TrimSpace(req.Msg.Status) != "" &&
		strings.TrimSpace(req.Msg.EvidenceReference) != ""
}

func (h *ConnectHandler) authorizeObservation(ctx context.Context, criterion readiness.Item) error {
	if h.evidenceBindingAuthorize == nil && h.evidenceAuthorize == nil {
		return connect.NewError(connect.CodeUnauthenticated, errors.New("readiness evidence authorization is not configured"))
	}
	if h.evidenceBindingAuthorize != nil {
		if err := h.evidenceBindingAuthorize(ctx, criterion.ProducerBinding()); err != nil {
			return connect.NewError(connect.CodePermissionDenied, errors.New("verified readiness evidence owner service is required for the declared producer binding"))
		}
	} else if h.evidenceAuthorize != nil {
		if err := h.evidenceAuthorize(ctx); err != nil {
			return connect.NewError(connect.CodePermissionDenied, errors.New("verified readiness evidence owner service is required"))
		}
	}

	return nil
}

func (h *ConnectHandler) observationTime(req *connect.Request[readinessv1.ReportEvidenceRequest]) (time.Time, error) {
	now := time.Now().UTC()
	if h.now != nil {
		now = h.now().UTC()
	}
	observedAt := req.Msg.ObservedAt.AsTime().UTC()
	if observedAt.After(now.Add(maxOwnerObservationFutureSkew)) {
		return time.Time{}, invalid(errors.New("observation time is too far in the future"))
	}
	switch readiness.SignalStatus(strings.TrimSpace(req.Msg.Status)) {
	case readiness.SignalPassed, readiness.SignalFailed, readiness.SignalUnknown, readiness.SignalUnavailable:
	default:
		return time.Time{}, invalid(fmt.Errorf("producer observation status %q is not supported", req.Msg.Status))
	}

	return observedAt, nil
}
