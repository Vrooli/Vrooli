package server

import (
	"context"
	"fmt"
	"slices"
	"strings"

	internalEvidence "deployment-manager/internal/evidence"
	"deployment-manager/internal/evidence/conformance"
	"deployment-manager/readiness"
	"deployment-manager/releases"

	commonv1 "github.com/vrooli/vrooli/packages/proto/gen/go/common/v1"
)

type rampEvidenceResolver struct {
	repository internalEvidence.Repository
	candidates releases.IdentityRepository
	intents    releases.CandidateIntentRepository
	targets    interface {
		GetRequiredTargets(context.Context, string) ([]internalEvidence.RequiredTarget, error)
	}
}

func (r rampEvidenceResolver) ListRampEvidence(ctx context.Context, id readiness.ReviewIdentity) ([]readiness.RampEvidence, error) {
	if r.repository == nil {
		return nil, fmt.Errorf("evidence repository is not configured")
	}
	verdicts, err := r.repository.List(ctx, id.ProfileID, id.CandidateCommit, 1000)
	if err != nil {
		return nil, err
	}
	if id.CandidateID == "" {
		return unboundRampEvidence(verdicts), nil
	}
	if r.candidates == nil {
		return nil, fmt.Errorf("release candidate repository is not configured")
	}
	candidate, err := reviewCandidate(ctx, r.candidates, id)
	if err != nil {
		return nil, err
	}
	if err := internalEvidence.CheckCandidate(candidate, id.CandidateCommit, id.ArtifactDigest); err != nil {
		return nil, err
	}
	artifacts := candidate.Candidate.Artifacts
	if len(artifacts) == 1 && artifacts[0].Target.Format == "tar.gz" {
		intent, err := reviewSourceIntent(ctx, r.intents, id)
		if err != nil {
			return nil, err
		}
		if intent == nil {
			return nil, fmt.Errorf("cloud evidence requires the finalized source release")
		}
		return cloudRampEvidence(id, intent, verdicts), nil
	}
	if r.targets == nil {
		return nil, fmt.Errorf("profile target repository is not configured")
	}
	required, err := r.targets.GetRequiredTargets(ctx, id.ProfileID)
	if err != nil {
		return nil, err
	}
	return desktopRampEvidence(id, candidate, required, verdicts)
}

func desktopRampEvidence(id readiness.ReviewIdentity, candidate *releases.CandidateRecord, required []internalEvidence.RequiredTarget, verdicts []*commonv1.TargetVerdict) ([]readiness.RampEvidence, error) {
	artifacts, err := internalEvidence.DesktopRequirements(candidate, required)
	if err != nil {
		return nil, err
	}
	if len(artifacts) != len(id.Targets) {
		return nil, fmt.Errorf("review omitted a required desktop target")
	}
	var result []readiness.RampEvidence
	for _, deliveryID := range id.Targets {
		artifact, ok := artifacts[deliveryID]
		if !ok {
			return nil, fmt.Errorf("review target %q is absent from the candidate", deliveryID)
		}
		row := readiness.RampEvidence{Target: deliveryID, Disposition: "passed", CandidateID: candidate.ID, ArtifactManifestDigest: candidate.ArtifactManifestDigest}
		for _, target := range required {
			if target.Ramp != internalEvidence.DesktopRamp || target.DeliveryTargetID != deliveryID {
				continue
			}
			observation := internalEvidence.CurrentDesktop(candidate, artifact, target, verdicts)
			verdict := observation.Verdict
			if verdict.GetRunId() != "" {
				row.RunIDs = append(row.RunIDs, verdict.GetRunId())
			}
			if completed := verdict.GetCompletedAt(); completed != nil && (row.ObservedAt.IsZero() || completed.AsTime().Before(row.ObservedAt)) {
				row.ObservedAt = completed.AsTime()
			}
			if observation.Reason != "" {
				row.Disposition = "failed"
				if row.Reason == "" {
					row.Reason = observation.Reason
					if target.InstallationScope != "" {
						row.Reason += " " + target.InstallationScope
					}
				}
			}
		}
		result = append(result, row)
	}
	return result, nil
}

func cloudRampEvidence(id readiness.ReviewIdentity, intent *releases.CandidateIntentRecord, verdicts []*commonv1.TargetVerdict) []readiness.RampEvidence {
	var rows []readiness.RampEvidence
	for _, v := range verdicts {
		t := v.GetTarget()
		if t.GetRamp() != "scenario-to-cloud" || !slices.Contains(id.Targets, t.GetPlatform()) {
			continue
		}
		row := readiness.RampEvidence{Target: t.GetPlatform(), RunID: v.GetRunId(), CandidateID: v.GetCandidateId(), ArtifactManifestDigest: v.GetArtifactManifestDigest(), Disposition: "passed"}
		if v.GetCompletedAt() != nil {
			row.ObservedAt = v.GetCompletedAt().AsTime()
		}
		if v.GetDisposition() != commonv1.Disposition_DISPOSITION_PASSED || v.GetEvidenceClass() != "cloud-capability-profile" || len(conformance.Validate(v)) != 0 {
			row.Reason = "cloud_coverage_failed"
		}
		for _, ref := range v.GetRefs() {
			if ref.GetProducer() != t.GetRamp() || ref.GetChecksum() != "sha256:"+strings.TrimPrefix(intent.SourceReleaseDigest, "sha256:") {
				row.Reason = "cloud_source_mismatch"
			}
		}
		rows = append(rows, row)
	}
	return rows
}

// Retain the existing exact platform key for ordinary, unbound reviews.
// An advisory desktop launch can never satisfy release coverage.
func unboundRampEvidence(verdicts []*commonv1.TargetVerdict) []readiness.RampEvidence {
	var rows []readiness.RampEvidence
	for _, v := range verdicts {
		t := v.GetTarget()
		if t == nil || t.GetRamp() == internalEvidence.DesktopRamp {
			continue
		}
		row := readiness.RampEvidence{Target: t.GetPlatform(), RunID: v.GetRunId(), Disposition: "failed"}
		if v.GetDisposition() == commonv1.Disposition_DISPOSITION_PASSED && len(conformance.Validate(v)) == 0 &&
			conformance.ReleaseClass(v) {
			row.Disposition = "passed"
		}
		if v.GetCompletedAt() != nil {
			row.ObservedAt = v.GetCompletedAt().AsTime()
		}
		rows = append(rows, row)
	}
	return rows
}
