package readiness

import (
	"context"
	_ "embed"
	"fmt"
	"sort"
	"strings"
	"time"
)

// CandidateProvenance is the immutable candidate projection needed by the
// artifact provenance criterion. The resolver owns the candidate store; the
// readiness package only evaluates the returned facts.
type CandidateProvenance struct {
	ID                     string
	SourceRevision         string
	ArtifactManifestDigest string
	DependencyLockDigest   string
	PolicyDigest           string
	BuildInputsPresent     bool
	ArtifactCount          int
	SignedArtifactCount    int
	ArtifactTargetIDs      []string
	ArtifactPlatforms      []string
	ArtifactRefsComplete   bool
	CapabilityDeclaration  OperationsOwnership
}

// OperationsOwnership is the candidate-bound projection needed by the
// operations-ownership criterion. The candidate repository owns the
// declaration; readiness only checks that every authority is named.
type OperationsOwnership struct {
	SupportOwner          string
	IncidentOwner         string
	CustomerContact       string
	ReleaseAuthority      string
	RollbackAuthority     string
	DegradedModeAuthority string
}

type OperationsOwnershipProducer struct {
	Resolver CandidateResolver
	Now      func() time.Time
}

func (p OperationsOwnershipProducer) Collect(ctx context.Context, identity ReviewIdentity, criterion Item) (EvidenceItem, error) {
	if criterion.ID != "operations-ownership-set" || criterion.ProducerBinding() != "deployment-manager.operations.readiness" {
		return EvidenceItem{}, fmt.Errorf("operations ownership producer cannot collect criterion %q", criterion.ID)
	}
	if p.Resolver == nil {
		return EvidenceItem{}, fmt.Errorf("candidate resolver is not configured")
	}
	if strings.TrimSpace(identity.CandidateID) == "" {
		return EvidenceItem{}, fmt.Errorf("candidate identity is required for operations ownership")
	}
	candidate, err := p.Resolver.ResolveCandidate(ctx, identity.CandidateID)
	if err != nil {
		return EvidenceItem{}, fmt.Errorf("resolve candidate %q: %w", identity.CandidateID, err)
	}
	ownership := candidate.CapabilityDeclaration
	missing := make([]string, 0, 6)
	if candidate.ID != identity.CandidateID {
		missing = append(missing, "candidate id")
	}
	for name, value := range map[string]string{
		"support owner": ownership.SupportOwner, "incident owner": ownership.IncidentOwner,
		"customer contact": ownership.CustomerContact, "release authority": ownership.ReleaseAuthority,
		"rollback authority": ownership.RollbackAuthority, "degraded-mode authority": ownership.DegradedModeAuthority,
	} {
		if strings.TrimSpace(value) == "" {
			missing = append(missing, name)
		}
	}
	sort.Strings(missing)
	observedAt := time.Now().UTC()
	if p.Now != nil {
		observedAt = p.Now().UTC()
	}
	status := SignalPassed
	detail := "candidate names support, incident, customer contact, release, rollback, and degraded-mode authorities"
	if len(missing) > 0 {
		status = SignalFailed
		detail = "candidate operational ownership is incomplete: missing " + strings.Join(missing, ", ")
	}
	return EvidenceItem{
		CriterionID: criterion.ID, Status: status, Applicability: "applicable",
		Producer: "deployment-manager", ProducerVersion: "operations-ownership-v1",
		CandidateCommit: identity.CandidateCommit, ArtifactDigest: identity.ArtifactDigest,
		Target: strings.Join(identity.Targets, ","), Environment: identity.Channel,
		PolicyVersion: identity.PolicyVersion, ObservedAt: observedAt,
		Reference: "candidate-operations:" + candidate.ID, Detail: detail,
	}, nil
}

type PlatformAssetsProducer struct {
	Resolver CandidateResolver
	Now      func() time.Time
}

func (p PlatformAssetsProducer) Collect(ctx context.Context, identity ReviewIdentity, criterion Item) (EvidenceItem, error) {
	if criterion.ID != "platform-assets-set" || criterion.ProducerBinding() != "deployment-manager.assets.readiness" {
		return EvidenceItem{}, fmt.Errorf("platform assets producer cannot collect criterion %q", criterion.ID)
	}
	if p.Resolver == nil {
		return EvidenceItem{}, fmt.Errorf("candidate resolver is not configured")
	}
	if strings.TrimSpace(identity.CandidateID) == "" {
		return EvidenceItem{}, fmt.Errorf("candidate identity is required for platform assets")
	}
	candidate, err := p.Resolver.ResolveCandidate(ctx, identity.CandidateID)
	if err != nil {
		return EvidenceItem{}, fmt.Errorf("resolve candidate %q: %w", identity.CandidateID, err)
	}
	ids := make(map[string]struct{}, len(candidate.ArtifactTargetIDs))
	platforms := make(map[string]struct{}, len(candidate.ArtifactPlatforms))
	for _, value := range candidate.ArtifactTargetIDs {
		ids[strings.TrimSpace(value)] = struct{}{}
	}
	for _, value := range candidate.ArtifactPlatforms {
		platforms[strings.TrimSpace(value)] = struct{}{}
	}
	missing := make([]string, 0)
	if candidate.ID != identity.CandidateID {
		missing = append(missing, "candidate id")
	}
	for _, target := range identity.Targets {
		if _, ok := ids[target]; ok {
			continue
		}
		if _, ok := platforms[target]; ok {
			continue
		}
		missing = append(missing, target)
	}
	observedAt := time.Now().UTC()
	if p.Now != nil {
		observedAt = p.Now().UTC()
	}
	status := SignalPassed
	detail := fmt.Sprintf("candidate assets cover %d declared target(s)", len(identity.Targets))
	if !candidate.ArtifactRefsComplete || len(missing) > 0 {
		status = SignalFailed
		parts := make([]string, 0, 2)
		if len(missing) > 0 {
			parts = append(parts, "missing="+strings.Join(missing, ","))
		}
		if !candidate.ArtifactRefsComplete {
			parts = append(parts, "incomplete artifact identity")
		}
		detail = "candidate platform assets are incomplete: " + strings.Join(parts, "; ")
	}
	return EvidenceItem{
		CriterionID: criterion.ID, Status: status, Applicability: "applicable",
		Producer: "deployment-manager", ProducerVersion: "platform-assets-v1",
		CandidateCommit: identity.CandidateCommit, ArtifactDigest: identity.ArtifactDigest,
		Target: strings.Join(identity.Targets, ","), Environment: identity.Channel,
		PolicyVersion: identity.PolicyVersion, ObservedAt: observedAt,
		Reference: "candidate-assets:" + candidate.ID + ":" + identity.ArtifactDigest, Detail: detail,
	}, nil
}

type RecoveryReadiness struct {
	ExecutorConfigured      bool
	AuthorizationConfigured bool
	TargetIdentityBound     bool
}

type RecoveryReadinessResolver interface {
	CheckRecovery(context.Context, ReviewIdentity) (RecoveryReadiness, error)
}

type RecoveryProducer struct {
	Resolver RecoveryReadinessResolver
	Now      func() time.Time
}

func (p RecoveryProducer) Collect(ctx context.Context, identity ReviewIdentity, criterion Item) (EvidenceItem, error) {
	if criterion.ID != "recovery-proven" || criterion.ProducerBinding() != "deployment-manager.recovery.preflight" {
		return EvidenceItem{}, fmt.Errorf("recovery producer cannot collect criterion %q", criterion.ID)
	}
	if p.Resolver == nil {
		return EvidenceItem{}, fmt.Errorf("recovery readiness resolver is not configured")
	}
	readiness, err := p.Resolver.CheckRecovery(ctx, identity)
	if err != nil {
		return EvidenceItem{}, fmt.Errorf("check recovery readiness: %w", err)
	}
	observedAt := time.Now().UTC()
	if p.Now != nil {
		observedAt = p.Now().UTC()
	}
	missing := make([]string, 0, 3)
	if !readiness.ExecutorConfigured {
		missing = append(missing, "recovery executor")
	}
	if !readiness.AuthorizationConfigured {
		missing = append(missing, "destructive authorization")
	}
	if !readiness.TargetIdentityBound {
		missing = append(missing, "candidate, destination, and authorization epoch")
	}
	status := SignalPassed
	detail := "recovery executor, destructive authorization, and target identity are configured"
	if len(missing) > 0 {
		status = SignalFailed
		detail = "recovery preflight is incomplete: " + strings.Join(missing, ", ")
	}
	return EvidenceItem{
		CriterionID: criterion.ID, Status: status, Applicability: "applicable",
		Producer: "deployment-manager", ProducerVersion: "recovery-preflight-v1",
		CandidateCommit: identity.CandidateCommit, ArtifactDigest: identity.ArtifactDigest,
		Target: strings.Join(identity.Targets, ","), Environment: identity.Channel,
		PolicyVersion: identity.PolicyVersion, ObservedAt: observedAt,
		Reference: "recovery-preflight:" + identity.ProfileID + ":" + identity.CandidateCommit + ":" + identity.DestinationRevisionID, Detail: detail,
	}, nil
}

type CandidateResolver interface {
	ResolveCandidate(context.Context, string) (CandidateProvenance, error)
}

type CandidateProvenanceProducer struct {
	Resolver             CandidateResolver
	ExpectedPolicyDigest string
	Now                  func() time.Time
}

func (p CandidateProvenanceProducer) Collect(ctx context.Context, identity ReviewIdentity, criterion Item) (EvidenceItem, error) {
	if criterion.ID != "artifact-provenance-complete" || criterion.ProducerBinding() != "deployment-manager.artifacts.provenance" {
		return EvidenceItem{}, fmt.Errorf("candidate provenance producer cannot collect criterion %q", criterion.ID)
	}
	if p.Resolver == nil {
		return EvidenceItem{}, fmt.Errorf("candidate provenance resolver is not configured")
	}
	if strings.TrimSpace(identity.CandidateID) == "" {
		return EvidenceItem{}, fmt.Errorf("candidate identity is required for artifact provenance")
	}
	candidate, err := p.Resolver.ResolveCandidate(ctx, identity.CandidateID)
	if err != nil {
		return EvidenceItem{}, fmt.Errorf("resolve candidate %q: %w", identity.CandidateID, err)
	}
	observedAt := time.Now().UTC()
	if p.Now != nil {
		observedAt = p.Now().UTC()
	}
	checks := []string{}
	if candidate.ID != identity.CandidateID {
		checks = append(checks, "candidate id")
	}
	if candidate.SourceRevision != identity.CandidateCommit {
		checks = append(checks, "source revision")
	}
	if candidate.ArtifactManifestDigest != identity.ArtifactDigest {
		checks = append(checks, "artifact manifest digest")
	}
	if candidate.DependencyLockDigest == "" {
		checks = append(checks, "dependency lock digest")
	}
	if candidate.PolicyDigest == "" {
		checks = append(checks, "policy digest")
	} else if strings.TrimSpace(p.ExpectedPolicyDigest) != "" && candidate.PolicyDigest != strings.TrimSpace(p.ExpectedPolicyDigest) {
		checks = append(checks, "active policy digest")
	}
	if !candidate.BuildInputsPresent {
		checks = append(checks, "build inputs")
	}
	if candidate.ArtifactCount == 0 || candidate.SignedArtifactCount != candidate.ArtifactCount {
		checks = append(checks, "signed artifact coverage")
	}
	status := SignalPassed
	detail := fmt.Sprintf("candidate %s matches source, artifact, build-input, dependency-lock, and signature identity", candidate.ID)
	if len(checks) > 0 {
		status = SignalFailed
		detail = "candidate provenance mismatch: " + strings.Join(checks, ", ")
	}
	return EvidenceItem{
		CriterionID: criterion.ID, Status: status, Applicability: "applicable",
		Producer: "deployment-manager", ProducerVersion: "candidate-provenance-v1",
		CandidateCommit: identity.CandidateCommit, ArtifactDigest: identity.ArtifactDigest,
		Target: strings.Join(identity.Targets, ","), Environment: identity.Channel,
		PolicyVersion: identity.PolicyVersion, ObservedAt: observedAt,
		Reference: "candidate:" + candidate.ID + ":" + candidate.ArtifactManifestDigest, Detail: detail,
	}, nil
}
