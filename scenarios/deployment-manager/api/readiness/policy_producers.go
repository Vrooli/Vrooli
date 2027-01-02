package readiness

import (
	"context"
	_ "embed"
	"fmt"
	"strings"
	"time"
)

// PolicyProducer records the deployment-manager-owned policy declaration as
// evidence. The policy version is part of the candidate identity, so this
// producer can prove the update-policy criterion without treating producer
// registration or a stored observation as proof.
type PolicyProducer struct {
	Policy Checklist
	Now    func() time.Time
}

// UnavailableProducer is an explicit fail-closed adapter for a declared
// producer binding whose owner has not supplied a live execution seam yet.
// It is deliberately an error-producing adapter: Prepare converts the error
// into unavailable evidence, and therefore cannot mistake registration or a
// stale stored observation for current owner execution.
type UnavailableProducer struct {
	Binding string
	Reason  string
}

func (p UnavailableProducer) Collect(_ context.Context, _ ReviewIdentity, criterion Item) (EvidenceItem, error) {
	binding := strings.TrimSpace(p.Binding)
	if binding == "" || criterion.ProducerBinding() != binding {
		return EvidenceItem{}, fmt.Errorf("unavailable producer cannot collect criterion %q", criterion.ID)
	}
	reason := strings.TrimSpace(p.Reason)
	if reason == "" {
		reason = "owner execution is not configured"
	}
	return EvidenceItem{}, fmt.Errorf("producer %s unavailable: %s", binding, reason)
}

// ObservabilityReadiness is the owner observation needed by the target
// observability criterion. The resolver owns the transport and health
// interpretation; this package only binds the result to the review identity.
type ObservabilityReadiness struct {
	Healthy    bool
	Target     string
	Reference  string
	ObservedAt time.Time
	Detail     string
}

type ObservabilityResolver interface {
	CheckObservability(context.Context, ReviewIdentity) (ObservabilityReadiness, error)
}

type ObservabilityProducer struct {
	Resolver ObservabilityResolver
}

func (p ObservabilityProducer) Collect(ctx context.Context, identity ReviewIdentity, criterion Item) (EvidenceItem, error) {
	if criterion.ID != "observability-reachable" || criterion.ProducerBinding() != "deployment-manager.observability.readiness" {
		return EvidenceItem{}, fmt.Errorf("observability producer cannot collect criterion %q", criterion.ID)
	}
	if p.Resolver == nil {
		return EvidenceItem{}, fmt.Errorf("observability resolver is not configured")
	}
	observation, err := p.Resolver.CheckObservability(ctx, identity)
	if err != nil {
		return EvidenceItem{}, fmt.Errorf("check target observability: %w", err)
	}
	if strings.TrimSpace(observation.Target) == "" || strings.TrimSpace(observation.Reference) == "" || observation.ObservedAt.IsZero() {
		return EvidenceItem{}, fmt.Errorf("target observability owner returned incomplete evidence")
	}
	observedAt := observation.ObservedAt.UTC()
	status := SignalFailed
	if observation.Healthy {
		status = SignalPassed
	}
	detail := strings.TrimSpace(observation.Detail)
	if detail == "" {
		if observation.Healthy {
			detail = "owner health observation proves target observability is reachable"
		} else {
			detail = "owner health observation did not prove target observability"
		}
	}
	return EvidenceItem{
		CriterionID: criterion.ID, Status: status, Applicability: "applicable",
		Producer: "deployment-manager", ProducerVersion: "cloud-observability-v1",
		CandidateCommit: identity.CandidateCommit, ArtifactDigest: identity.ArtifactDigest,
		Target: observation.Target, Environment: identity.Channel,
		PolicyVersion: identity.PolicyVersion, ObservedAt: observedAt,
		Reference: observation.Reference, Detail: detail,
	}, nil
}

func (p PolicyProducer) Collect(_ context.Context, identity ReviewIdentity, criterion Item) (EvidenceItem, error) {
	policy := p.Policy
	if len(policy.Items) == 0 {
		policy = DefaultChecklist()
	}
	if err := policy.Validate(); err != nil {
		return EvidenceItem{}, fmt.Errorf("validate readiness policy: %w", err)
	}
	if criterion.ID != "update-policy-set" || criterion.ProducerBinding() != "deployment-manager.policy.update" {
		return EvidenceItem{}, fmt.Errorf("policy producer cannot collect criterion %q", criterion.ID)
	}
	observedAt := time.Now().UTC()
	if p.Now != nil {
		observedAt = p.Now().UTC()
	}
	digest, err := PolicyDigest(policy)
	if err != nil {
		return EvidenceItem{}, fmt.Errorf("digest readiness policy: %w", err)
	}
	status := SignalPassed
	detail := fmt.Sprintf("active readiness policy version %d is bound to the candidate", policy.Version)
	if identity.PolicyVersion != policy.Version {
		status = SignalFailed
		detail = fmt.Sprintf("candidate policy version %d does not match active version %d", identity.PolicyVersion, policy.Version)
	}
	return EvidenceItem{
		CriterionID: criterion.ID, Status: status, Applicability: "applicable",
		Producer: "deployment-manager", ProducerVersion: fmt.Sprintf("policy-v%d", policy.Version),
		CandidateCommit: identity.CandidateCommit, ArtifactDigest: identity.ArtifactDigest,
		Target: strings.Join(identity.Targets, ","), Environment: identity.Channel,
		PolicyVersion: identity.PolicyVersion, ObservedAt: observedAt,
		Reference: "readiness-policy:" + digest, Detail: detail,
	}, nil
}
