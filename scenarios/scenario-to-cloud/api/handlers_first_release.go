package main

import (
	"context"
	"encoding/json"
	"scenario-to-cloud/apierrors"
	"scenario-to-cloud/domain"
	"scenario-to-cloud/manifest"
	"scenario-to-cloud/release"
	"scenario-to-cloud/releasesvc"
	"strings"
)

// A release built before acquisition has no host or server. The locator is
// deliberately excluded from the release configuration digest. Fill only a
// missing binding, retaining the signed preserve paths and configuration.
func bindUnassignedManager(source *domain.CloudManifest, approved domain.CloudManifest) {
	vps := source.Target.VPS
	target := approved.Target.VPS
	if vps == nil || target == nil || target.ComputeManagerInstanceID == "" || vps.Host != "" || vps.ComputeManagerInstanceID != "" || source.Scenario.ID != approved.Scenario.ID || source.Environment != approved.Environment || source.Edge.Domain != approved.Edge.Domain {
		return
	}
	copy := *target
	copy.PreservePaths = vps.PreservePaths
	source.Target.VPS = &copy
}

// preserveDeploymentSecretBindings keeps the deployment's runtime secret
// bindings when the candidate carries none. The candidate manifest of a
// release-based update is the bundle's manifest, and a bundle never carries
// secret material by design (miniBundleBaseFiles sets Secrets = nil; the
// first-release path states the same rule). Taking that manifest wholesale
// would replace the deployment record's credential plan with nothing, so the
// reviewed plan would drop credentials.provision and the record would lose its
// bindings. Secrets are excluded from the configuration digest, so preserving
// them changes no identity. A candidate that does declare bindings keeps them.
func preserveDeploymentSecretBindings(proposed *domain.CloudManifest, bound domain.CloudManifest) {
	if proposed == nil || proposed.Secrets != nil {
		return
	}
	proposed.Secrets = bound.Secrets
}

// Resolve the checkout-bound release inside its owner. No bundle path from
// the caller participates and execute cannot silently rebuild from HEAD.
func (s *Server) bindFirstRelease(ctx context.Context, req *domain.CreateDeploymentRequest, approved *domain.CloudManifest) error {
	if req.BundlePath != "" || req.CandidateReleaseDigest == "" || req.CandidateSourceRevision == "" || req.BundleSHA256 == "" {
		return apierrors.New(apierrors.CodeInvalidRequest, "Supply the exact pinned release, source revision and bundle checksum without a local path")
	}
	svc, err := s.releaseService()
	if err != nil || svc == nil {
		return apierrors.Internal("Release service unavailable", err)
	}
	report, err := svc.Verify(ctx, req.CandidateReleaseDigest, releasesvc.VerifyRequest{})
	if err != nil {
		return err
	}
	if !report.Verified {
		return apierrors.New(apierrors.CodeReleaseVerificationFailed, "Candidate release did not pass verification")
	}
	rel, err := svc.Get(req.CandidateReleaseDigest)
	if err != nil {
		return err
	}
	if rel.Digest != req.CandidateReleaseDigest || rel.Inputs.Source.Dirty || rel.Inputs.Source.Commit != req.CandidateSourceRevision || strings.TrimPrefix(req.BundleSHA256, "sha256:") != strings.TrimPrefix(rel.Manifest.BundleSHA256, "sha256:") || rel.Inputs.Bundle.SizeBytes <= 0 || req.BundleSizeBytes != 0 && rel.Inputs.Bundle.SizeBytes != req.BundleSizeBytes {
		return apierrors.New(apierrors.CodeReleaseVerificationFailed, "Candidate release and bundle differ from the requested source")
	}
	raw, err := release.ReadBundleCloudManifest(rel.BundlePath())
	if err != nil {
		return apierrors.New(apierrors.CodeReleaseVerificationFailed, "Candidate release has no readable cloud manifest")
	}
	normalized, err := firstReleaseManifest(*approved, raw, rel.Manifest.ConfigurationDigest)
	if err != nil {
		return err
	}
	*approved = normalized
	req.BundlePath = rel.BundlePath()
	req.BundleSHA256 = rel.Manifest.BundleSHA256
	req.BundleSizeBytes = rel.Inputs.Bundle.SizeBytes
	return nil
}

func firstReleaseManifest(approved domain.CloudManifest, raw, digest string) (domain.CloudManifest, error) {
	var source domain.CloudManifest
	if json.Unmarshal([]byte(raw), &source) != nil {
		return source, apierrors.New(apierrors.CodeManifestInvalid, "Invalid candidate manifest")
	}
	bindUnassignedManager(&source, approved)
	source, issues := manifest.ValidateAndNormalize(source)
	if manifest.HasBlockingIssues(issues) || domain.TargetRefFromManifest(source) != domain.TargetRefFromManifest(approved) {
		return source, apierrors.New(apierrors.CodeDeploymentIdentityConflict, "The release does not match the approved server")
	}
	if approved.Dependencies.ClosureDigest == "" {
		approved.Dependencies.ClosureDigest = source.Dependencies.ClosureDigest
	}
	approvedDigest, err := release.ConfigurationDigest(approved)
	sourceDigest, sourceErr := release.ConfigurationDigest(source)
	if err != nil || sourceErr != nil || approvedDigest != digest || sourceDigest != digest {
		return source, apierrors.New(apierrors.CodeReleaseVerificationFailed, "Candidate configuration differs from the approved manifest")
	}
	// The release cannot provide runtime secret bindings.
	return approved, nil
}
