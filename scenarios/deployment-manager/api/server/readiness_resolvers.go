package server

import (
	"context"
	"fmt"
	"strings"
	"time"

	"deployment-manager/deployments"
	internalEvidence "deployment-manager/internal/evidence"
	"deployment-manager/readiness"
	"deployment-manager/releases"

	commonv1 "github.com/vrooli/vrooli/packages/proto/gen/go/common/v1"
	_ "modernc.org/sqlite"
)

type candidateProvenanceResolver struct {
	repository releases.IdentityRepository
}

type cloudObservabilityResolver struct {
	repository releases.IdentityRepository
	client     deployments.CloudHealthClient
}

func (r cloudObservabilityResolver) CheckObservability(ctx context.Context, identity readiness.ReviewIdentity) (readiness.ObservabilityReadiness, error) {
	if r.repository == nil {
		return readiness.ObservabilityReadiness{}, fmt.Errorf("release identity repository is not configured")
	}
	if r.client == nil {
		return readiness.ObservabilityReadiness{}, fmt.Errorf("cloud health owner is not configured")
	}
	if strings.TrimSpace(identity.DestinationRevisionID) == "" {
		return readiness.ObservabilityReadiness{}, fmt.Errorf("destination revision identity is required")
	}
	destination, err := r.repository.GetDestinationRevision(ctx, identity.DestinationRevisionID)
	if err != nil {
		return readiness.ObservabilityReadiness{}, err
	}
	if destination == nil || destination.ID != identity.DestinationRevisionID {
		return readiness.ObservabilityReadiness{}, fmt.Errorf("destination revision %q is unavailable", identity.DestinationRevisionID)
	}
	if !strings.EqualFold(destination.Revision.Kind, "cloud") {
		return readiness.ObservabilityReadiness{}, fmt.Errorf("observability owner does not support destination kind %q", destination.Revision.Kind)
	}
	deploymentID := strings.TrimSpace(destination.Revision.DestinationID)
	if deploymentID == "" {
		return readiness.ObservabilityReadiness{}, fmt.Errorf("cloud destination has no deployment identity")
	}

	return r.checkDeployment(ctx, deploymentID)
}

func (r cloudObservabilityResolver) checkDeployment(ctx context.Context, deploymentID string) (readiness.ObservabilityReadiness, error) {
	result, err := r.client.CheckDeploymentHealth(ctx, deployments.DeploymentHealthRequest{DeploymentID: deploymentID})
	if err != nil {
		return readiness.ObservabilityReadiness{}, err
	}
	if result == nil || result.ObservedAt.IsZero() || strings.TrimSpace(result.DeploymentID) != deploymentID {
		return readiness.ObservabilityReadiness{}, fmt.Errorf("cloud health owner returned incomplete deployment observation")
	}
	return readiness.ObservabilityReadiness{
		Healthy: result.Healthy, Target: "cloud:" + deploymentID,
		Reference:  "scenario-to-cloud:health:" + deploymentID + ":" + result.ObservedAt.UTC().Format(time.RFC3339Nano),
		ObservedAt: result.ObservedAt, Detail: result.Explain(),
	}, nil
}

func (r candidateProvenanceResolver) ResolveCandidate(ctx context.Context, id string) (readiness.CandidateProvenance, error) {
	if r.repository == nil {
		return readiness.CandidateProvenance{}, fmt.Errorf("candidate identity repository is not configured")
	}
	record, err := r.repository.GetCandidate(ctx, id)
	if err != nil {
		return readiness.CandidateProvenance{}, err
	}
	if record == nil {
		return readiness.CandidateProvenance{}, fmt.Errorf("candidate %q was not found", id)
	}

	return provenanceOf(record), nil
}

func provenanceOf(record *releases.CandidateRecord) readiness.CandidateProvenance {
	signed := 0
	targetIDs := make([]string, 0, len(record.Candidate.Artifacts))
	platforms := make([]string, 0, len(record.Candidate.Artifacts))
	refsComplete := true
	for _, artifact := range record.Candidate.Artifacts {
		targetIDs = append(targetIDs, artifact.Target.ID)
		platforms = append(platforms, artifact.Target.Platform)
		if strings.TrimSpace(artifact.ImmutableRef) == "" || strings.TrimSpace(artifact.Digest) == "" || artifact.SizeBytes < 0 {
			refsComplete = false
		}
		if strings.TrimSpace(artifact.SignatureDigest) != "" && strings.TrimSpace(artifact.SignerRef) != "" {
			signed++
		}
	}
	ownership := readiness.OperationsOwnership{}
	if declaration := record.Candidate.CapabilityDeclaration; declaration != nil {
		ownership = readiness.OperationsOwnership{
			SupportOwner: declaration.SupportOwner, IncidentOwner: declaration.IncidentOwner,
			CustomerContact: declaration.CustomerContact, ReleaseAuthority: declaration.ReleaseAuthority,
			RollbackAuthority: declaration.RollbackAuthority, DegradedModeAuthority: declaration.DegradedModeAuthority,
		}
	}
	return readiness.CandidateProvenance{
		ID: record.ID, SourceRevision: record.Candidate.SourceRevision,
		ArtifactManifestDigest: record.ArtifactManifestDigest,
		DependencyLockDigest:   record.Candidate.DependencyLockDigest,
		PolicyDigest:           record.Candidate.PolicyDigest,
		BuildInputsPresent:     len(record.Candidate.BuildInputs) > 0,
		ArtifactCount:          len(record.Candidate.Artifacts), SignedArtifactCount: signed,
		ArtifactTargetIDs: targetIDs, ArtifactPlatforms: platforms, ArtifactRefsComplete: refsComplete,
		CapabilityDeclaration: ownership,
	}
}

type rampEvidenceResolver struct {
	repository internalEvidence.Repository
}

func (r rampEvidenceResolver) ListRampEvidence(ctx context.Context, profileID, commit string) ([]readiness.RampEvidence, error) {
	if r.repository == nil {
		return nil, fmt.Errorf("evidence repository is not configured")
	}
	verdicts, err := r.repository.List(ctx, profileID, commit, 1000)
	if err != nil {
		return nil, err
	}
	rows := make([]readiness.RampEvidence, 0, len(verdicts))
	for _, verdict := range verdicts {
		if verdict == nil || verdict.Target == nil {
			continue
		}
		disposition := "unknown"
		if verdict.Disposition == commonv1.Disposition_DISPOSITION_PASSED {
			disposition = "passed"
		} else if verdict.Disposition == commonv1.Disposition_DISPOSITION_FAILED {
			disposition = "failed"
		}
		rows = append(rows, readiness.RampEvidence{
			Target: verdict.Target.Platform, Platform: verdict.Target.Platform, OS: verdict.Target.Os,
			Ramp: verdict.Target.Ramp, Disposition: disposition, RunID: verdict.RunId,
			Reference: "run:" + verdict.RunId,
		})
	}
	return rows, nil
}

type recoveryReadinessResolver struct {
	executor                releases.RecoveryExecutor
	authorizationConfigured bool
}

func (r recoveryReadinessResolver) CheckRecovery(_ context.Context, identity readiness.ReviewIdentity) (readiness.RecoveryReadiness, error) {
	return readiness.RecoveryReadiness{
		ExecutorConfigured:      r.executor != nil,
		AuthorizationConfigured: r.authorizationConfigured,
		TargetIdentityBound:     strings.TrimSpace(identity.CandidateID) != "" && strings.TrimSpace(identity.DestinationRevisionID) != "" && identity.AuthorizationEpoch > 0,
	}, nil
}
