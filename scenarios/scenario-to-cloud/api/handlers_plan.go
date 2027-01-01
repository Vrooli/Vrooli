package main

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/gorilla/mux"

	credentialauthority "github.com/vrooli/vrooli/packages/credential-authority-go"
	credentialclient "github.com/vrooli/vrooli/packages/credentialclient-go"
	deploymentsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/scenario-to-cloud/v1/deployments"
	setupv1 "github.com/vrooli/vrooli/packages/proto/gen/go/setup/v1"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
	"scenario-to-cloud/apierrors"
	"scenario-to-cloud/bundle"
	"scenario-to-cloud/closure"
	"scenario-to-cloud/credentials"
	"scenario-to-cloud/domain"
	"scenario-to-cloud/execplan"
	"scenario-to-cloud/identity"
	"scenario-to-cloud/internal/filedigest"
	"scenario-to-cloud/internal/httputil"
	"scenario-to-cloud/manifest"
	"scenario-to-cloud/onboarding"
	"scenario-to-cloud/operations"
	"scenario-to-cloud/plansvc"
	"scenario-to-cloud/release"
	"scenario-to-cloud/releasesvc"
	"scenario-to-cloud/vps"
)

// planAdapter exposes the server's compile/apply path to the Connect
// PlansService so REST and Connect share one implementation.
type planAdapter struct{ s *Server }

// PlansService returns the Connect service over this server.
func (s *Server) PlansService() *plansvc.Service { return plansvc.New(planAdapter{s: s}) }

func (a planAdapter) CompilePlan(ctx context.Context, deploymentID, scope string, forceBundleBuild bool) (*plansvc.Compiled, error) {
	compiled, err := a.s.compileDeploymentPlanRequest(ctx, deploymentID, PlanCompileRequest{Scope: scope, ForceBundleBuild: forceBundleBuild})
	if err != nil {
		return nil, err
	}
	return &plansvc.Compiled{Plan: compiled.Plan, PlanDigest: compiled.PlanDigest, Preview: compiled.Preview, ClosureStatus: compiled.ClosureStatus}, nil
}

type candidateUpdateCompilation struct {
	Preview         *deploymentsv1.DeploymentUpdatePreview
	Plan            *execplan.Plan
	Deployment      *domain.Deployment
	Manifest        domain.CloudManifest
	ManifestJSON    json.RawMessage
	BundlePath      *string
	BundleSHA256    string
	BundleSizeBytes int64
}

// compileCandidateUpdate compiles a proposed manifest and bundle identity
// against current owner state. It causes no persistence or target effects.
func (s *Server) compileCandidateUpdate(ctx context.Context, in *deploymentsv1.PreviewDeploymentUpdateRequest) (*candidateUpdateCompilation, *apierrors.Error) {
	dep, err := s.repo.GetDeployment(ctx, strings.TrimSpace(in.GetDeploymentId()))
	if err != nil {
		return nil, apierrors.Internal("Failed to read deployment", err)
	}
	if dep == nil {
		return nil, apierrors.New(apierrors.CodeDeploymentNotFound, "Deployment not found").WithDetail("id", in.GetDeploymentId())
	}
	if in.GetTargetId() != dep.Target.Key() {
		return nil, apierrors.New(apierrors.CodeDeploymentIdentityConflict, "Candidate target does not match the existing deployment").WithDetail("requested_target_id", in.GetTargetId()).WithDetail("deployment_target_id", dep.Target.Key())
	}
	if dep.BundleSHA256 == nil || strings.TrimSpace(*dep.BundleSHA256) == "" {
		return nil, apierrors.New(apierrors.CodeReceiptInvalid, "Current serving bundle identity is unavailable")
	}
	if dep.LastDeployedAt == nil {
		return nil, apierrors.New(apierrors.CodeReceiptInvalid, "Current deployment serving observation is unavailable")
	}
	// A reviewed candidate update is how a serving target changes release. A
	// deployment whose last update failed still serves its previous release, so
	// it must be recoverable by re-running the reviewed update; the review is
	// bound to the target-observed active release below, not to the record's
	// transient status. A target that never deployed has no serving baseline and
	// must use the initial install path; in-flight and stopped records are
	// refused so a concurrent operation is never raced.
	if dep.Status != domain.StatusDeployed && dep.Status != domain.StatusFailed {
		return nil, apierrors.New(apierrors.CodeReceiptInvalid, "Current deployment serving observation is unavailable")
	}
	// Bind the review to the target owner's active pointer and its release
	// inventory. The deployment record is desired-state bookkeeping only; a
	// stale record bundle identity must not masquerade as the serving
	// baseline or block a reviewed update. The target is the authority.
	runtime := s.executionRuntime(domain.CloudManifest{}, dep.ID, "")
	listing, observeErr := bundle.ListTargetReleases(ctx, runtime.Reach, runtime.Target, dep.ID)
	if observeErr != nil {
		return nil, apierrors.New(apierrors.CodeReachUnavailable, "Current target release could not be observed")
	}
	targetRelease, targetBundleSHA, consistent := observedActiveTargetRelease(listing)
	if !consistent {
		active := ""
		if listing.Active != nil {
			active = listing.Active.ActiveRelease
		}
		return nil, apierrors.New(apierrors.CodeReceiptInvalid, "Target active release identity is unavailable").WithDetail("target_active_release", active)
	}
	targetRelease = "sha256:" + strings.TrimPrefix(targetRelease, "sha256:")
	releaseDigest := strings.TrimSpace(in.GetCandidateReleaseDigest())
	var candidateRelease *release.Release
	if releaseDigest != "" {
		if strings.TrimSpace(in.GetCandidateBundlePath()) != "" {
			return nil, apierrors.New(apierrors.CodeInvalidRequest, "provide candidate_release_digest or candidate_bundle_path, not both")
		}
		svc, svcErr := s.releaseService()
		if svcErr != nil || svc == nil {
			return nil, apierrors.Internal("Release service unavailable", svcErr)
		}
		report, verifyErr := svc.Verify(ctx, releaseDigest, releasesvc.VerifyRequest{})
		if verifyErr != nil || !report.Verified {
			if verifyErr != nil {
				return nil, apierrors.As(verifyErr)
			}
			return nil, apierrors.New(apierrors.CodeReleaseVerificationFailed, "Candidate release did not pass verification")
		}
		rel, loadErr := svc.Get(releaseDigest)
		if loadErr != nil {
			return nil, apierrors.As(loadErr)
		}
		if rel.Digest != releaseDigest || rel.Inputs.Source.Dirty || strings.TrimSpace(rel.Inputs.Source.Commit) == "" || strings.TrimSpace(in.GetCandidateSourceRevision()) != rel.Inputs.Source.Commit {
			return nil, apierrors.New(apierrors.CodeReleaseVerificationFailed, "Candidate release must be clean and match candidate_source_revision").WithDetail("release_source_commit", rel.Inputs.Source.Commit).WithDetail("candidate_source_revision", in.GetCandidateSourceRevision()).WithDetail("release_source_dirty", rel.Inputs.Source.Dirty)
		}
		in = proto.CloneOf(in)
		in.CandidateBundleSha256 = rel.Manifest.BundleSHA256
		in.CandidateBundleSizeBytes = rel.Inputs.Bundle.SizeBytes
		candidateRelease = &rel
	}
	manifestJSONInput := strings.TrimSpace(in.GetManifestJson())
	if candidateRelease != nil {
		bundleManifestJSON, readErr := release.ReadBundleCloudManifest(candidateRelease.BundlePath())
		if readErr != nil {
			return nil, apierrors.New(apierrors.CodeReleaseVerificationFailed, "Verified release does not contain a readable cloud manifest").WithDetail("cause", readErr.Error())
		}
		if manifestJSONInput != "" {
			var callerManifest domain.CloudManifest
			if err := json.Unmarshal([]byte(manifestJSONInput), &callerManifest); err != nil {
				return nil, apierrors.New(apierrors.CodeManifestInvalid, "Candidate manifest is invalid JSON").WithDetail("cause", err.Error())
			}
			callerManifest, _ = manifest.ValidateAndNormalize(callerManifest)
			callerDigest, digestErr := release.ConfigurationDigest(callerManifest)
			if digestErr != nil || callerDigest != candidateRelease.Manifest.ConfigurationDigest {
				return nil, apierrors.New(apierrors.CodeReleaseVerificationFailed, "Caller manifest does not match the referenced release configuration")
			}
		}
		manifestJSONInput = bundleManifestJSON
	}
	var proposed domain.CloudManifest
	if err := json.Unmarshal([]byte(manifestJSONInput), &proposed); err != nil {
		return nil, apierrors.New(apierrors.CodeManifestInvalid, "Candidate manifest is invalid JSON").WithDetail("cause", err.Error())
	}
	if candidateRelease != nil {
		var bound domain.CloudManifest
		if err := json.Unmarshal(dep.Manifest, &bound); err != nil {
			return nil, apierrors.Internal("Stored deployment manifest is invalid", err)
		}
		bindUnassignedManager(&proposed, bound)
		preserveDeploymentSecretBindings(&proposed, bound)
	}
	proposed, issues := manifest.ValidateAndNormalize(proposed)
	for _, issue := range issues {
		if issue.Severity == domain.SeverityError {
			return nil, apierrors.New(apierrors.CodeManifestInvalid, "Candidate manifest is invalid").WithDetail("path", issue.Path).WithDetail("cause", issue.Message)
		}
	}
	if proposed.Scenario.ID != dep.ScenarioID || identity.NormalizeEnvironment(proposed.Environment) != identity.NormalizeEnvironment(dep.Environment) {
		return nil, apierrors.New(apierrors.CodeDeploymentIdentityConflict, "Candidate scenario or environment does not match the existing deployment")
	}
	var stored domain.CloudManifest
	if err := json.Unmarshal(dep.Manifest, &stored); err != nil {
		return nil, apierrors.Internal("Stored deployment manifest is invalid", err)
	}
	if domain.TargetRefFromManifest(proposed) != domain.TargetRefFromManifest(stored) {
		return nil, apierrors.New(apierrors.CodeDeploymentIdentityConflict, "Candidate manifest changes the existing deployment target")
	}
	sha := strings.TrimPrefix(strings.TrimSpace(in.GetCandidateBundleSha256()), "sha256:")
	if len(sha) != 64 {
		return nil, apierrors.New(apierrors.CodeInvalidRequest, "candidate_bundle_sha256 must be a SHA-256 digest")
	}
	if _, err := hex.DecodeString(sha); err != nil {
		return nil, apierrors.New(apierrors.CodeInvalidRequest, "candidate_bundle_sha256 must be hexadecimal")
	}
	path := strings.TrimSpace(in.GetCandidateBundlePath())
	if releaseDigest != "" {
		if candidateRelease == nil || !strings.EqualFold(strings.TrimPrefix(candidateRelease.Manifest.BundleSHA256, "sha256:"), sha) || candidateRelease.Inputs.Bundle.SizeBytes != in.GetCandidateBundleSizeBytes() {
			return nil, apierrors.New(apierrors.CodeReleaseVerificationFailed, "Candidate release identity does not match the declared bundle identity").WithDetail("release_digest", releaseDigest)
		}
		configDigest, digestErr := release.ConfigurationDigest(proposed)
		if digestErr != nil || configDigest != candidateRelease.Manifest.ConfigurationDigest {
			return nil, apierrors.New(apierrors.CodeReleaseVerificationFailed, "Candidate manifest configuration does not match the referenced release")
		}
		path = candidateRelease.BundlePath()
	} else {
		if path == "" {
			return nil, apierrors.New(apierrors.CodeInvalidRequest, "candidate_bundle_path or candidate_release_digest is required")
		}
		observedSHA, observedSize, digestErr := filedigest.SHA256File(path)
		if digestErr != nil {
			return nil, apierrors.New(apierrors.CodeReleaseVerificationFailed, "Candidate bundle cannot be read").WithDetail("cause", digestErr.Error())
		}
		if !strings.EqualFold(strings.TrimPrefix(observedSHA, "sha256:"), sha) || observedSize != in.GetCandidateBundleSizeBytes() {
			return nil, apierrors.New(apierrors.CodeReleaseVerificationFailed, "Candidate bundle bytes do not match the declared identity").WithDetail("observed_sha256", observedSHA).WithDetail("observed_size_bytes", observedSize)
		}
	}
	manifestRaw, err := json.Marshal(proposed)
	if err != nil {
		return nil, apierrors.Internal("Failed to normalize candidate manifest", err)
	}
	manifestHash := sha256.Sum256(manifestRaw)
	clone := *dep
	clone.Manifest = manifestRaw
	clone.BundleSHA256 = &sha
	clone.BundlePath = nil
	n := in.GetCandidateBundleSizeBytes()
	clone.BundleSizeBytes = &n
	if path != "" {
		p := path
		clone.BundlePath = &p
	}
	req := vps.PlanRequest{Manifest: proposed, Deployment: &clone, Scope: execplan.ScopeFull, BundleSHA256: sha}
	if clone.BundlePath != nil {
		req.BundlePath = *clone.BundlePath
	}
	if svc, svcErr := s.closureService(); svcErr == nil && svc != nil {
		derived, derr := svc.Derive(ctx, closure.Request{
			ScenarioID:  proposed.Scenario.ID,
			Environment: dep.Environment,
			OS:          svc.DefaultPlatform.OS,
			Arch:        svc.DefaultPlatform.Arch,
			Scope:       string(closure.ScopeBundle),
			Overrides:   closure.RequestOverride{DeselectOptional: append([]string(nil), proposed.Dependencies.DeselectOptional...)},
		})
		if derr == nil {
			req.Closure = &derived
		}
	}
	obs, err := planObserver(s).Observe(ctx, dep, proposed, req.Closure)
	if err != nil {
		return nil, apierrors.Internal("Failed to observe deployment", err)
	}
	req.Observations = obs
	plan, err := vps.CompilePlan(ctx, req)
	if err != nil {
		return nil, apierrors.New(apierrors.CodeManifestInvalid, "Unable to compile candidate update plan").WithDetail("cause", err.Error())
	}
	targetFingerprint := deploymentTargetFingerprint(dep)
	plan.CandidateUpdateBindingDigest = candidateUpdateBindingDigest(dep.ID, targetFingerprint, dep.Fence, targetBundleSHA, targetRelease, in.GetCandidateId(), releaseDigest, in.GetCandidateSourceRevision(), "sha256:"+hex.EncodeToString(manifestHash[:]), "sha256:"+sha, in.GetCandidateBundleSizeBytes(), in.GetDataCompatibility())
	preview := vps.RenderPreview(plan, proposed)
	previewRaw, err := json.Marshal(preview)
	if err != nil {
		return nil, apierrors.Internal("Failed to encode candidate preview", err)
	}
	var changeSummary, dataEffects []string
	if !strings.EqualFold(strings.TrimPrefix(strings.TrimSpace(*dep.BundleSHA256), "sha256:"), strings.TrimPrefix(strings.TrimSpace(targetBundleSHA), "sha256:")) {
		changeSummary = append(changeSummary, fmt.Sprintf("record drift: deployment record bundle %s differs from target active bundle %s; this review binds the target-observed baseline", strings.TrimSpace(*dep.BundleSHA256), strings.TrimSpace(targetBundleSHA)))
	}
	for _, change := range preview.Changes {
		changeSummary = append(changeSummary, change.Summary)
	}
	for _, effect := range preview.DataEffects {
		raw, _ := json.Marshal(effect)
		dataEffects = append(dataEffects, string(raw))
	}
	downtime := fmt.Sprintf("%d seconds: %s", preview.Downtime.ExpectedSeconds, preview.Downtime.Reason)
	previewMessage := &deploymentsv1.DeploymentUpdatePreview{SchemaVersion: "1", DeploymentId: dep.ID, TargetId: dep.Target.Key(), TargetFingerprint: targetFingerprint, DeploymentFence: dep.Fence, CurrentBundleSha256: targetBundleSHA, CurrentReleaseDigest: targetRelease, CandidateId: in.GetCandidateId(), CandidateManifestDigest: "sha256:" + hex.EncodeToString(manifestHash[:]), CandidateBundleSha256: "sha256:" + sha, CandidateBundleSizeBytes: in.GetCandidateBundleSizeBytes(), PlanDigest: plan.MustDigest(), PreviewJson: string(previewRaw), ChangeSummary: strings.Join(changeSummary, "\n"), DataEffects: dataEffects, DowntimeSummary: downtime, RecoverySummary: preview.RecoveryStrategy, DataCompatibility: in.GetDataCompatibility(), DataCompatibilityEvidence: "unknown: caller declaration only; compiler produces no independent compatibility evidence", CurrentDeploymentObservedAt: time.Now().UTC().Format("2006-01-02T15:04:05.999999999Z07:00"), CandidateReleaseDigest: releaseDigest}
	if candidateRelease != nil {
		previewMessage.CandidateSourceRevision = candidateRelease.Inputs.Source.Commit
		previewMessage.CandidateSourceDirty = candidateRelease.Inputs.Source.Dirty
		previewMessage.CandidateReleaseTrustMode = candidateRelease.Inputs.Provenance.TrustMode
		previewMessage.CandidateReleaseSignerKeyId = candidateRelease.Inputs.Provenance.SignerKeyID
	}
	return &candidateUpdateCompilation{Preview: previewMessage, Plan: plan, Deployment: dep, Manifest: proposed, ManifestJSON: manifestRaw, BundlePath: clone.BundlePath, BundleSHA256: "sha256:" + sha, BundleSizeBytes: in.GetCandidateBundleSizeBytes()}, nil
}

// observedActiveTargetRelease reads the target owner's active pointer and
// resolves its owned release row to the bundle identity it is serving.
func observedActiveTargetRelease(listing bundle.TargetReleaseListing) (string, string, bool) {
	if listing.Active == nil || strings.TrimSpace(listing.Active.ActiveRelease) == "" {
		return "", "", false
	}
	active := strings.TrimSpace(listing.Active.ActiveRelease)
	want := strings.TrimPrefix(active, "sha256:")
	for _, release := range listing.Releases {
		if !strings.EqualFold(strings.TrimPrefix(strings.TrimSpace(release.Digest), "sha256:"), want) {
			continue
		}
		bundleSHA := strings.TrimSpace(release.BundleSHA256)
		if len(strings.TrimPrefix(bundleSHA, "sha256:")) != 64 {
			return "", "", false
		}
		return active, bundleSHA, true
	}
	return "", "", false
}

func observedTargetRelease(listing bundle.TargetReleaseListing, expectedRelease, expectedBundle string) (string, string, bool) {
	if listing.Active == nil || strings.TrimSpace(listing.Active.ActiveRelease) == "" {
		return "", "", false
	}
	active := strings.TrimSpace(listing.Active.ActiveRelease)
	if !strings.EqualFold(strings.TrimPrefix(active, "sha256:"), strings.TrimPrefix(strings.TrimSpace(expectedRelease), "sha256:")) {
		return "", "", false
	}
	for _, release := range listing.Releases {
		if !strings.EqualFold(strings.TrimPrefix(strings.TrimSpace(release.Digest), "sha256:"), strings.TrimPrefix(active, "sha256:")) {
			continue
		}
		bundleSHA := strings.TrimSpace(release.BundleSHA256)
		if len(strings.TrimPrefix(bundleSHA, "sha256:")) != 64 || !strings.EqualFold(strings.TrimPrefix(bundleSHA, "sha256:"), strings.TrimPrefix(strings.TrimSpace(expectedBundle), "sha256:")) {
			return "", "", false
		}
		// Keep the deployment's serialized digest spelling for compatibility
		// with existing candidate-update binding digests after proving the
		// target's normalized digest is identical.
		return active, strings.TrimSpace(expectedBundle), true
	}
	return "", "", false
}

func deploymentTargetFingerprint(dep *domain.Deployment) string {
	targetRaw, _ := json.Marshal(dep.Ref())
	targetHash := sha256.Sum256(targetRaw)
	return "sha256:" + hex.EncodeToString(targetHash[:])
}

func candidateUpdateBindingDigest(deploymentID, targetFingerprint string, expectedFence uint64, currentBundleSHA256, currentReleaseDigest, candidateID, candidateReleaseDigest, candidateSourceRevision, manifestDigest, bundleSHA256 string, bundleSize int64, dataCompatibility string) string {
	raw, _ := json.Marshal(struct {
		DeploymentID            string `json:"deployment_id"`
		TargetFingerprint       string `json:"target_fingerprint"`
		ExpectedFence           uint64 `json:"expected_deployment_fence"`
		CurrentBundleSHA256     string `json:"current_bundle_sha256"`
		CurrentReleaseDigest    string `json:"current_release_digest"`
		CandidateID             string `json:"candidate_id"`
		CandidateReleaseDigest  string `json:"candidate_release_digest,omitempty"`
		CandidateSourceRevision string `json:"candidate_source_revision,omitempty"`
		ManifestDigest          string `json:"manifest_digest"`
		BundleSHA256            string `json:"bundle_sha256"`
		BundleSizeBytes         int64  `json:"bundle_size_bytes"`
		DataCompatibility       string `json:"data_compatibility"`
	}{deploymentID, targetFingerprint, expectedFence, currentBundleSHA256, currentReleaseDigest, candidateID, candidateReleaseDigest, candidateSourceRevision, manifestDigest, bundleSHA256, bundleSize, dataCompatibility})
	sum := sha256.Sum256(raw)
	return "sha256:" + hex.EncodeToString(sum[:])
}

// PreviewDeploymentUpdate compiles a proposed manifest and bundle identity
// against an existing deployment. It deliberately avoids bundle building,
// onboarding issuance, persistence, and operation admission.
func (s *Server) PreviewDeploymentUpdate(ctx context.Context, in *deploymentsv1.PreviewDeploymentUpdateRequest) (*deploymentsv1.DeploymentUpdatePreview, error) {
	if denied := s.authz.AuthorizeTarget(ctx, in.GetDeploymentId()); denied != nil {
		return nil, denied
	}
	compiled, err := s.compileCandidateUpdate(ctx, in)
	if err != nil {
		return nil, err
	}
	return compiled.Preview, nil
}

// ApplyDeploymentUpdate recomputes the reviewed candidate against current
// owner state, then atomically stages it with durable operation admission.
func (s *Server) ApplyDeploymentUpdate(ctx context.Context, request *deploymentsv1.ApplyDeploymentUpdateRequest) (*deploymentsv1.DeploymentUpdateAdmission, error) {
	if request == nil || request.GetCandidate() == nil {
		return nil, apierrors.New(apierrors.CodeInvalidRequest, "candidate is required")
	}
	candidate := request.GetCandidate()
	if denied := s.authz.AuthorizeTarget(ctx, candidate.GetDeploymentId()); denied != nil {
		return nil, denied
	}
	if strings.TrimSpace(candidate.GetCandidateBundlePath()) == "" && strings.TrimSpace(candidate.GetCandidateReleaseDigest()) == "" {
		return nil, apierrors.New(apierrors.CodeInvalidRequest, "candidate_bundle_path or candidate_release_digest is required")
	}
	if replay, found, err := s.replayCandidateUpdate(ctx, request); found || err != nil {
		if err != nil {
			return nil, err
		}
		return replay, nil
	}
	compiled, err := s.compileCandidateUpdate(ctx, candidate)
	if err != nil {
		return nil, err
	}
	preview := compiled.Preview
	if request.GetExpectedTargetFingerprint() != preview.GetTargetFingerprint() || request.GetExpectedDeploymentFence() != preview.GetDeploymentFence() || request.GetExpectedCurrentBundleSha256() != preview.GetCurrentBundleSha256() || request.GetExpectedCurrentReleaseDigest() != preview.GetCurrentReleaseDigest() {
		return nil, apierrors.New(apierrors.CodePlanStale, "Deployment baseline changed after candidate review; preview it again").
			WithDetail("reviewed_fence", request.GetExpectedDeploymentFence()).
			WithDetail("current_fence", preview.GetDeploymentFence()).
			WithDetail("reviewed_target_fingerprint", request.GetExpectedTargetFingerprint()).
			WithDetail("current_target_fingerprint", preview.GetTargetFingerprint())
	}
	if strings.TrimSpace(request.GetReviewedPlanDigest()) != preview.GetPlanDigest() {
		return nil, apierrors.New(apierrors.CodePlanStale, "Candidate plan changed after review; preview it again").
			WithDetail("reviewed_plan_digest", request.GetReviewedPlanDigest()).
			WithDetail("current_plan_digest", preview.GetPlanDigest())
	}
	switch compiled.Plan.Outcome {
	case execplan.OutcomeNeedsInput:
		return nil, execplan.NeedsInputError(compiled.Plan.Handoff)
	case execplan.OutcomeNoOp:
		return nil, apierrors.New(apierrors.CodeInvalidRequest, "Candidate update plan has no effects to admit")
	}
	op, created, err := operations.AdmitCandidateDeploymentUpdate(ctx, s.repo, compiled.Deployment, compiled.ManifestJSON, compiled.BundlePath, compiled.BundleSHA256, compiled.BundleSizeBytes, request.GetRequestKey(), compiled.Plan)
	if err != nil {
		return nil, err
	}
	if s.operations != nil && op.State == domain.OperationAdmitted {
		runPreflight := request.GetRunPreflight() || (compiled.Plan.Scope == execplan.ScopeFull && strings.EqualFold(compiled.Plan.Environment, "production"))
		s.operations.Submit(ctx, op.ID, operations.ExecuteOptions{RunPreflight: runPreflight})
	}
	return updateAdmissionProto(op, candidate, preview.GetTargetFingerprint(), preview.GetDeploymentFence(), !created), nil
}

func updateAdmissionProto(op *domain.CloudOperation, candidate *deploymentsv1.PreviewDeploymentUpdateRequest, targetFingerprint string, fence uint64, replayed bool) *deploymentsv1.DeploymentUpdateAdmission {
	if op == nil || candidate == nil {
		return nil
	}
	return &deploymentsv1.DeploymentUpdateAdmission{SchemaVersion: "1", DeploymentId: candidate.GetDeploymentId(), OperationId: op.ID, CandidateId: candidate.GetCandidateId(), TargetId: candidate.GetTargetId(), TargetFingerprint: targetFingerprint, DeploymentFence: fence, PlanDigest: op.PlanDigest, RequestKey: op.RequestKey, State: string(op.State), Replayed: replayed, CandidateReleaseDigest: candidate.GetCandidateReleaseDigest()}
}

// replayCandidateUpdate returns the existing durable operation before normal
// compilation, because successful admission has already staged a non-deployed
// manifest and a repeated request must not be mistaken for a stale preview.
func (s *Server) replayCandidateUpdate(ctx context.Context, request *deploymentsv1.ApplyDeploymentUpdateRequest) (*deploymentsv1.DeploymentUpdateAdmission, bool, error) {
	candidate := request.GetCandidate()
	op, err := s.repo.GetOperationByRequestKey(ctx, candidate.GetDeploymentId(), request.GetRequestKey())
	if err != nil {
		return nil, false, apierrors.Internal("Failed to read candidate operation key", err)
	}
	if op == nil {
		return nil, false, nil
	}
	if op.PlanDigest != request.GetReviewedPlanDigest() {
		return nil, true, apierrors.New(apierrors.CodeRequestKeyConflict, "Request key was already used with a different reviewed plan").WithDetail("existing_operation_id", op.ID).WithDetail("existing_plan_digest", op.PlanDigest)
	}
	var storedPlan execplan.Plan
	if err := json.Unmarshal(op.Plan, &storedPlan); err != nil {
		return nil, true, apierrors.Internal("Stored candidate operation plan is invalid", err)
	}
	if storedPlan.CandidateUpdateBindingDigest == "" {
		return nil, true, apierrors.New(apierrors.CodeRequestKeyConflict, "Request key belongs to an operation without candidate update binding")
	}
	dep, err := s.repo.GetDeployment(ctx, candidate.GetDeploymentId())
	if err != nil {
		return nil, true, apierrors.Internal("Failed to read deployment for candidate replay", err)
	}
	if dep == nil || dep.Target.Key() != candidate.GetTargetId() {
		return nil, true, apierrors.New(apierrors.CodeDeploymentIdentityConflict, "Candidate replay target does not match the operation deployment")
	}
	var proposed domain.CloudManifest
	raw := []byte(candidate.GetManifestJson())
	// Successful admission staged the exact normalized manifest. On a digest-only
	// replay, recheck those bytes against both the owner release and stored plan.
	if candidate.GetCandidateReleaseDigest() != "" && len(raw) == 0 {
		raw = dep.Manifest
	}
	if err := json.Unmarshal(raw, &proposed); err != nil {
		return nil, true, apierrors.New(apierrors.CodeManifestInvalid, "Candidate manifest is invalid JSON").WithDetail("cause", err.Error())
	}
	proposed, issues := manifest.ValidateAndNormalize(proposed)
	for _, issue := range issues {
		if issue.Severity == domain.SeverityError {
			return nil, true, apierrors.New(apierrors.CodeManifestInvalid, "Candidate manifest is invalid").WithDetail("path", issue.Path).WithDetail("cause", issue.Message)
		}
	}
	manifestJSON, err := json.Marshal(proposed)
	if err != nil {
		return nil, true, apierrors.Internal("Failed to normalize candidate manifest", err)
	}
	manifestHash := sha256.Sum256(manifestJSON)
	sha := strings.TrimPrefix(strings.TrimSpace(candidate.GetCandidateBundleSha256()), "sha256:")
	if len(sha) != 64 {
		return nil, true, apierrors.New(apierrors.CodeInvalidRequest, "candidate_bundle_sha256 must be a SHA-256 digest")
	}
	if _, err := hex.DecodeString(sha); err != nil {
		return nil, true, apierrors.New(apierrors.CodeInvalidRequest, "candidate_bundle_sha256 must be hexadecimal")
	}
	releaseDigest := strings.TrimSpace(candidate.GetCandidateReleaseDigest())
	if releaseDigest != "" {
		if strings.TrimSpace(candidate.GetCandidateBundlePath()) != "" {
			return nil, true, apierrors.New(apierrors.CodeRequestKeyConflict, "Candidate replay supplied both a release digest and bundle path")
		}
		svc, svcErr := s.releaseService()
		if svcErr != nil || svc == nil {
			return nil, true, apierrors.Internal("Release service unavailable", svcErr)
		}
		report, verifyErr := svc.Verify(ctx, releaseDigest, releasesvc.VerifyRequest{})
		if verifyErr != nil || !report.Verified {
			if verifyErr != nil {
				return nil, true, verifyErr
			}
			return nil, true, apierrors.New(apierrors.CodeReleaseVerificationFailed, "Candidate release did not pass verification")
		}
		rel, loadErr := svc.Get(releaseDigest)
		if loadErr != nil {
			return nil, true, loadErr
		}
		configDigest, digestErr := release.ConfigurationDigest(proposed)
		if digestErr != nil || rel.Digest != releaseDigest || rel.Inputs.Source.Dirty || rel.Inputs.Source.Commit == "" || rel.Inputs.Source.Commit != candidate.GetCandidateSourceRevision() || !strings.EqualFold(strings.TrimPrefix(rel.Manifest.BundleSHA256, "sha256:"), sha) || rel.Inputs.Bundle.SizeBytes != candidate.GetCandidateBundleSizeBytes() || configDigest != rel.Manifest.ConfigurationDigest {
			return nil, true, apierrors.New(apierrors.CodeReleaseVerificationFailed, "Candidate release identity does not match the replayed candidate")
		}
	} else if path := strings.TrimSpace(candidate.GetCandidateBundlePath()); path != "" {
		observedSHA, observedSize, err := filedigest.SHA256File(path)
		if err != nil || !strings.EqualFold(strings.TrimPrefix(observedSHA, "sha256:"), sha) || observedSize != candidate.GetCandidateBundleSizeBytes() {
			return nil, true, apierrors.New(apierrors.CodeReleaseVerificationFailed, "Candidate bundle bytes do not match the declared identity")
		}
	}
	if storedPlan.DesiredRevision != request.GetExpectedDeploymentFence()+1 {
		return nil, true, apierrors.New(apierrors.CodeRequestKeyConflict, "Request key was replayed with a different deployment fence")
	}
	binding := candidateUpdateBindingDigest(dep.ID, request.GetExpectedTargetFingerprint(), request.GetExpectedDeploymentFence(), request.GetExpectedCurrentBundleSha256(), request.GetExpectedCurrentReleaseDigest(), candidate.GetCandidateId(), releaseDigest, candidate.GetCandidateSourceRevision(), "sha256:"+hex.EncodeToString(manifestHash[:]), "sha256:"+sha, candidate.GetCandidateBundleSizeBytes(), candidate.GetDataCompatibility())
	if binding != storedPlan.CandidateUpdateBindingDigest {
		return nil, true, apierrors.New(apierrors.CodeRequestKeyConflict, "Request key was replayed with a different candidate binding")
	}
	if s.operations != nil && op.State == domain.OperationAdmitted {
		s.operations.Submit(ctx, op.ID, operations.ExecuteOptions{RunPreflight: request.GetRunPreflight()})
	}
	return updateAdmissionProto(op, candidate, request.GetExpectedTargetFingerprint(), request.GetExpectedDeploymentFence(), true), true, nil
}

func (a planAdapter) ApplyPlan(ctx context.Context, deploymentID, planDigest, requestKey, scope string, runPreflight bool) (*plansvc.Applied, error) {
	result, err := a.s.applyDeploymentPlan(ctx, deploymentID, PlanApplyRequest{PlanDigest: planDigest, RequestKey: requestKey, Scope: scope, RunPreflight: runPreflight})
	if err != nil {
		return nil, err
	}
	return &plansvc.Applied{OperationID: result.OperationID, PlanDigest: result.PlanDigest, State: result.State}, nil
}

// PlanObserver supplies the target observations a deployment plan binds to.
// The default knows nothing about the target (every digest unobserved), so a
// plan is never a no-op until the health observation (P16) is wired in.
type PlanObserver interface {
	Observe(ctx context.Context, dep *domain.Deployment, manifest domain.CloudManifest, closure *domain.Closure) (execplan.Observations, error)
}

// planObserverOverride lets tests substitute an observer. Production uses
// recordObserver until the health projection owns observations.
var planObserverOverride PlanObserver

// recordObserver reads only the deployment record: revision (fence), target
// enrollment and the manifest's legacy preserve paths. Closure credential
// descriptors count as satisfied unless the manifest's secrets plan declares
// them as required operator prompts: the secrets plan is the authority on
// which inputs an operator must supply; generated and infrastructure
// credentials are provisioned by credentials.provision.
type recordObserver struct {
	listBindings func(context.Context, string) ([]credentials.BindingView, error)
}

func (o recordObserver) Observe(ctx context.Context, dep *domain.Deployment, manifest domain.CloudManifest, closure *domain.Closure) (execplan.Observations, error) {
	obs := execplan.Observations{}
	if dep != nil {
		obs.DeploymentRevision = dep.Fence
		obs.TargetEnrollment = dep.Target.EnrollmentGeneration
	}
	if manifest.Target.VPS != nil {
		obs.LegacyDataInventory = append(obs.LegacyDataInventory, manifest.Target.VPS.PreservePaths...)
	}
	obs.PersistentDataBindings = persistentDataBindings(dep)
	prompted := map[string]bool{}
	if manifest.Secrets != nil {
		for _, secret := range manifest.Secrets.BundleSecrets {
			if secret.Class == "user_prompt" && secret.Required && secret.Descriptor != nil {
				prompted[strings.TrimSpace(secret.Descriptor.LogicalID)+":"+strings.TrimSpace(secret.Descriptor.Field)] = true
			}
		}
	}
	if dep != nil && o.listBindings != nil {
		if bindings, err := o.listBindings(ctx, dep.ID); err == nil {
			for _, view := range bindings {
				binding := view.Binding
				if binding.State != domain.CredentialBindingMaterialized || binding.Version.Number <= 0 {
					continue
				}
				address := strings.TrimSpace(binding.Descriptor.LogicalID) + ":" + strings.TrimSpace(binding.Descriptor.Field)
				if address != ":" {
					prompted[address] = false
				}
			}
		}
	}
	// A secret that declares a capability is only satisfied when a value
	// actually exists. "Satisfied" here otherwise means "not an operator
	// blocker", which is the right answer for the handoff and the wrong one
	// for a capability warning: without this, an optional credential nothing
	// has ever provisioned still counted as satisfied and the warning could
	// never fire.
	for _, address := range unconfiguredCapabilityCredentials(manifest) {
		prompted[address] = true
	}
	if closure != nil {
		for _, component := range closure.ComponentsOfKind(domain.ClosureKindCredentialDescriptor) {
			if component.Credential == nil {
				continue
			}
			address := strings.TrimSpace(component.Credential.LogicalID) + ":" + strings.TrimSpace(component.Credential.Field)
			if !prompted[address] {
				obs.SatisfiedInputs = append(obs.SatisfiedInputs, address)
			}
		}
	}
	return obs, nil
}

// unconfiguredCapabilityCredentials asks the local credential authority which
// capability-bearing manifest secrets have no value. Only presence is read;
// no credential is ever materialised into this process.
//
// An unreachable authority returns nothing: a warning must rest on evidence,
// and "the authority could not be asked" is not evidence that a credential is
// missing. Preflight reports authority availability separately.
func unconfiguredCapabilityCredentials(manifest domain.CloudManifest) []string {
	if manifest.Secrets == nil {
		return nil
	}
	var capabilityBearing []domain.BundleSecretPlan
	for _, secret := range manifest.Secrets.BundleSecrets {
		if strings.TrimSpace(secret.Capability) != "" && !secret.Required && secret.Descriptor != nil {
			capabilityBearing = append(capabilityBearing, secret)
		}
	}
	if len(capabilityBearing) == 0 {
		return nil
	}
	client, err := capabilityCredentialClient()
	if err != nil || client == nil {
		return nil
	}
	var unconfigured []string
	for _, secret := range capabilityBearing {
		logicalID := strings.TrimSpace(secret.Descriptor.LogicalID)
		field := strings.TrimSpace(secret.Descriptor.Field)
		status, statusErr := client.Status(context.Background(), logicalID, field)
		if statusErr != nil {
			continue
		}
		if !status.Configured {
			unconfigured = append(unconfigured, logicalID+":"+field)
		}
	}
	return unconfigured
}

// capabilityCredentialClient is the local authority seam; tests replace it.
var capabilityCredentialClient = func() (credentialclient.Client, error) {
	authority, err := credentialauthority.Default()
	if err != nil {
		return nil, err
	}
	return credentialclient.NewClient(credentialclient.ClientOptions{Authority: authority})
}

// targetObserver extends the record observer with the target owner's durable
// active-release pointer. The deployment record describes desired state; only
// the target establishes what is actually serving, so update planning,
// backup/predecessor retention and no-op detection depend on this read.
type targetObserver struct {
	base    PlanObserver
	runtime func(domain.CloudManifest, string) vps.Runtime
}

func (o targetObserver) Observe(ctx context.Context, dep *domain.Deployment, manifest domain.CloudManifest, closure *domain.Closure) (execplan.Observations, error) {
	obs, err := o.base.Observe(ctx, dep, manifest, closure)
	if err != nil {
		return obs, err
	}
	if dep == nil || dep.Target.IsZero() || o.runtime == nil {
		return obs, nil
	}
	rt := o.runtime(manifest, dep.ID)
	if rt.Reach == nil {
		if dep.Status == domain.StatusDeployed {
			return obs, fmt.Errorf("target active release cannot be observed: reach transport is unavailable")
		}
		return obs, nil
	}
	listing, observeErr := bundle.ListTargetReleases(ctx, rt.Reach, rt.Target, dep.ID)
	if observeErr != nil {
		if dep.Status == domain.StatusDeployed {
			return obs, fmt.Errorf("observe target active release: %w", observeErr)
		}
		return obs, nil
	}
	if listing.Active != nil && strings.TrimSpace(listing.Active.ActiveRelease) != "" {
		obs.ActiveReleaseDigest = strings.TrimSpace(listing.Active.ActiveRelease)
	}
	return obs, nil
}

func planObserver(s *Server) PlanObserver {
	if planObserverOverride != nil {
		return planObserverOverride
	}
	base := recordObserver{listBindings: func(ctx context.Context, deploymentID string) ([]credentials.BindingView, error) {
		return s.credentialLifecycle().ListBindings(ctx, deploymentID)
	}}
	return targetObserver{base: base, runtime: func(manifest domain.CloudManifest, deploymentID string) vps.Runtime {
		return s.executionRuntime(manifest, deploymentID, "")
	}}
}

// CompiledPlan is what the plan endpoint and the Connect service return.
type CompiledPlan struct {
	SchemaVersion string               `json:"schema_version"`
	Plan          *execplan.Plan       `json:"plan"`
	PlanDigest    string               `json:"plan_digest"`
	Preview       execplan.Preview     `json:"preview"`
	Steps         []domain.VPSPlanStep `json:"steps"`
	ClosureStatus string               `json:"closure_status"`
}

// PlanCompileRequest is the preview body. ForceBundleBuild rebuilds the
// release archive before compiling; a deployment without a recorded bundle
// is built regardless, so the compiled plan pins a real release digest
// exactly as the execute path does.
type PlanCompileRequest struct {
	Scope            string `json:"scope,omitempty"`
	ForceBundleBuild bool   `json:"force_bundle_build,omitempty"`
}

// PlanApplyRequest is the apply body: the reviewed digest and the caller's
// idempotency key. RunPreflight runs the target preflight before the first
// effectful step of the admitted operation.
type PlanApplyRequest struct {
	PlanDigest   string `json:"plan_digest"`
	RequestKey   string `json:"request_key"`
	Scope        string `json:"scope,omitempty"`
	RunPreflight bool   `json:"run_preflight,omitempty"`
	// Plan is the reviewed envelope (optional). When present, a mismatch is
	// classified: material precondition drift is plan_stale.
	Plan *execplan.Plan `json:"plan,omitempty"`
}

// PlanApplyResult is the apply response.
type PlanApplyResult struct {
	SchemaVersion string `json:"schema_version"`
	OperationID   string `json:"operation_id,omitempty"`
	PlanDigest    string `json:"plan_digest"`
	State         string `json:"state"`
}

// registerPlanRoutes mounts the deployment plan endpoints. Preview creates no
// records and no target effects; apply admits an operation for the exact
// reviewed digest.
func (s *Server) registerPlanRoutes(api *mux.Router) {
	api.HandleFunc("/deployments/{id}/plan", s.handleCompileDeploymentPlan).Methods("POST")
	api.HandleFunc("/deployments/{id}/plan/apply", s.handleApplyDeploymentPlan).Methods("POST")
}

// compileDeploymentPlan compiles the plan for a stored deployment. It is the
// single compile path shared by preview, apply and the Connect service.
func (s *Server) compileDeploymentPlan(ctx context.Context, deploymentID, scope string) (*CompiledPlan, *apierrors.Error) {
	return s.compileDeploymentPlanWith(ctx, deploymentID, scope, execplan.Policy{})
}

// compileDeploymentPlanRequest is the preview entry point: it makes sure the
// release archive exists (building or rebuilding it through the
// orchestrator) and then compiles. The archive is a cloud-local input of the
// plan, not a target effect, so preview and execute pin the same digest.
func (s *Server) compileDeploymentPlanRequest(ctx context.Context, deploymentID string, req PlanCompileRequest) (*CompiledPlan, *apierrors.Error) {
	if err := s.ensureReleaseBundle(ctx, deploymentID, req.ForceBundleBuild); err != nil {
		return nil, err
	}
	return s.compileDeploymentPlan(ctx, deploymentID, req.Scope)
}

// ensureReleaseBundle builds the release archive when the record has none or
// when a rebuild is forced. Without an orchestrator a forced rebuild is
// refused rather than silently skipped; a missing bundle is left for compile
// to report as a pending release digest.
func (s *Server) ensureReleaseBundle(ctx context.Context, deploymentID string, force bool) *apierrors.Error {
	dctx, err := s.loadDeploymentContext(ctx, deploymentID)
	if err != nil {
		return err
	}
	missing := dctx.Deployment.BundlePath == nil || strings.TrimSpace(*dctx.Deployment.BundlePath) == ""
	if !force && !missing {
		return nil
	}
	if s.orchestrator == nil {
		if force {
			return apierrors.New(apierrors.CodeInvalidRequest, "force_bundle_build requires the release builder, which is not configured").WithDetail("step", "bundle_build")
		}
		return nil
	}
	if _, berr := s.orchestrator.EnsureBundle(ctx, deploymentID, dctx.Manifest, dctx.Deployment.BundlePath, force); berr != nil {
		return apierrors.New(apierrors.CodeInvalidRequest, "Bundle build failed").WithDetail("cause", berr.Error()).WithDetail("step", "bundle_build")
	}
	return nil
}

// compileDeploymentPlanWith compiles under an explicit policy (retention
// for the retire scope, a pinned activation strategy).
func (s *Server) compileDeploymentPlanWith(ctx context.Context, deploymentID, scope string, policy execplan.Policy) (*CompiledPlan, *apierrors.Error) {
	dctx, err := s.loadDeploymentContext(ctx, deploymentID)
	if err != nil {
		return nil, err
	}
	if scope == "" {
		scope = execplan.ScopeFull
	}
	req := vps.PlanRequest{
		Manifest:   dctx.Manifest,
		Deployment: dctx.Deployment,
		Scope:      scope,
		Policy:     policy,
	}
	if dctx.Deployment.BundlePath != nil {
		req.BundlePath = *dctx.Deployment.BundlePath
	}
	closureStatus := "derived"
	if svc, svcErr := s.closureService(); svcErr == nil && svc != nil {
		derived, derr := svc.Derive(ctx, closure.Request{
			ScenarioID:  dctx.Manifest.Scenario.ID,
			Environment: dctx.Deployment.Environment,
			OS:          svc.DefaultPlatform.OS,
			Arch:        svc.DefaultPlatform.Arch,
			Scope:       string(closure.ScopeBundle),
			Overrides:   closure.RequestOverride{DeselectOptional: append([]string(nil), dctx.Manifest.Dependencies.DeselectOptional...)},
		})
		if derr != nil {
			closureStatus = "unavailable: " + derr.Error()
		} else {
			req.Closure = &derived
		}
	} else {
		closureStatus = "unavailable: closure service not configured"
	}
	obs, oerr := planObserver(s).Observe(ctx, dctx.Deployment, dctx.Manifest, req.Closure)
	if oerr != nil {
		return nil, apierrors.Internal("Failed to observe deployment", oerr)
	}
	req.Observations = obs
	plan, cerr := vps.CompilePlan(ctx, req)
	if cerr != nil {
		if typed := apierrors.As(cerr); typed != nil {
			return nil, typed
		}
		return nil, apierrors.New(apierrors.CodeManifestInvalid, "Unable to compile the deployment plan").WithDetail("cause", cerr.Error())
	}
	if plan.Outcome == execplan.OutcomeNeedsInput && s.onboardingHandoff != nil {
		if err := s.issueOnboardingHandoff(ctx, dctx, plan); err != nil {
			return nil, err
		}
	}
	return &CompiledPlan{
		SchemaVersion: execplan.SchemaVersion,
		Plan:          plan,
		PlanDigest:    plan.MustDigest(),
		Preview:       vps.RenderPreview(plan, dctx.Manifest),
		Steps:         vps.RenderSteps(plan, dctx.Manifest),
		ClosureStatus: closureStatus,
	}, nil
}

func (s *Server) issueOnboardingHandoff(ctx context.Context, dctx *DeploymentContext, plan *execplan.Plan) *apierrors.Error {
	if plan == nil || plan.Handoff == nil || len(plan.Actions) == 0 || s.onboardingHandoff == nil {
		return nil
	}
	encoded := strings.TrimSpace(plan.Actions[0].Inputs["selection_json_b64"])
	if encoded == "" {
		return apierrors.New(apierrors.CodeReachUnavailable, "Onboarding handoff owner cannot receive the reviewed selection").WithDetail("cause", "selection_json_b64 is absent from the typed plan")
	}
	raw, err := base64.RawURLEncoding.DecodeString(encoded)
	if err != nil {
		return apierrors.New(apierrors.CodeReachUnavailable, "Onboarding handoff owner cannot decode the reviewed selection").WithDetail("cause", err.Error())
	}
	selection := &setupv1.Selection{}
	if err := (protojson.UnmarshalOptions{DiscardUnknown: false}).Unmarshal(raw, selection); err != nil {
		return apierrors.New(apierrors.CodeReachUnavailable, "Onboarding handoff owner rejected the reviewed selection").WithDetail("cause", err.Error())
	}
	target := dctx.Deployment.Target
	targetName := plan.Target.NodeID
	if strings.TrimSpace(targetName) == "" {
		targetName = target.Key()
	}
	owner, err := s.onboardingHandoff.Issue(ctx, onboarding.Request{
		Target: targetName, MachineID: plan.Target.MachineID, NodeID: plan.Target.NodeID, NodeKind: plan.Target.Transport,
		DeploymentID: plan.DeploymentID, EnrollmentGeneration: plan.Target.EnrollmentGeneration, DesiredRevision: plan.DesiredRevision,
		SelectionDigest: plan.Handoff.SelectionDigest,
		RequestKey:      plan.Handoff.Reference, Missing: plan.Handoff.Missing, Selection: selection,
	})
	if err != nil {
		return apierrors.New(apierrors.CodeReachUnavailable, "Onboarding handoff owner is unavailable").WithDetail("cause", err.Error())
	}
	plan.Handoff.Reference = owner.GetReference()
	plan.Handoff.DeploymentID = owner.GetDeploymentId()
	plan.Handoff.Target = execplan.Target{MachineID: owner.GetMachineId(), ComputeManagerID: target.ComputeManagerID, NodeID: owner.GetNodeId(), EnrollmentGeneration: owner.GetEnrollmentGeneration(), Transport: target.Transport}
	plan.Handoff.DesiredRevision = owner.GetDesiredRevision()
	plan.Handoff.SelectionDigest = owner.GetSelectionDigest()
	return nil
}

// applyDeploymentPlan recompiles, compares the reviewed digest, validates
// material preconditions and admits a durable operation. It returns before
// any target effect; the pipeline runs asynchronously.
func (s *Server) applyDeploymentPlan(ctx context.Context, deploymentID string, req PlanApplyRequest) (*PlanApplyResult, *apierrors.Error) {
	reviewed := strings.TrimSpace(req.PlanDigest)
	if reviewed == "" {
		return nil, apierrors.New(apierrors.CodeInvalidRequest, "plan_digest is required: review the plan first and submit its digest")
	}
	if strings.TrimSpace(req.RequestKey) == "" {
		return nil, apierrors.New(apierrors.CodeInvalidRequest, "request_key is required")
	}
	if s.repo == nil {
		return nil, apierrors.New(apierrors.CodeInternal, "Operation store is not configured")
	}
	current, readErr := s.repo.GetDeployment(ctx, deploymentID)
	if readErr != nil {
		return nil, apierrors.Internal("Failed to read deployment", readErr)
	}
	if current == nil {
		return nil, apierrors.New(apierrors.CodeDeploymentNotFound, "Deployment not found").WithDetail("id", deploymentID)
	}
	if requiresReviewedCandidateUpdate(current) {
		return nil, apierrors.New(apierrors.CodePreviewRequired, "Existing deployed targets require the reviewed candidate update operation").WithDetail("deployment_id", deploymentID)
	}
	compiled, err := s.compileDeploymentPlan(ctx, deploymentID, req.Scope)
	if err != nil {
		return nil, err
	}
	if req.Plan != nil && req.Plan.MustDigest() != reviewed {
		return nil, apierrors.New(apierrors.CodeInvalidRequest, "The submitted plan does not match plan_digest")
	}
	if compiled.PlanDigest != reviewed {
		// With the reviewed envelope in hand the difference can be classified:
		// a changed material precondition is plan_stale (replan required); any
		// other difference is a digest mismatch.
		if req.Plan != nil {
			if reasons := execplan.Compare(req.Plan, compiled.Plan); execplan.Material(reasons) {
				return nil, execplan.StaleError(reasons)
			}
		}
		return nil, execplan.DigestMismatchError(reviewed, compiled.PlanDigest)
	}
	switch compiled.Plan.Outcome {
	case execplan.OutcomeNeedsInput:
		return nil, execplan.NeedsInputError(compiled.Plan.Handoff)
	case execplan.OutcomeNoOp:
		return &PlanApplyResult{SchemaVersion: execplan.SchemaVersion, PlanDigest: compiled.PlanDigest, State: "no_op"}, nil
	}
	if s.repo == nil {
		return nil, apierrors.New(apierrors.CodeInternal, "Operation store is not configured")
	}
	op, created, aerr := operations.Admit(ctx, s.repo, deploymentID, req.RequestKey, compiled.Plan)
	if aerr != nil {
		return nil, aerr
	}
	result := &PlanApplyResult{SchemaVersion: execplan.SchemaVersion, OperationID: op.ID, PlanDigest: op.PlanDigest, State: string(op.State)}
	if !created {
		// Replay: the same request key already admitted this digest.
		return result, nil
	}
	if s.operations == nil {
		// No owner wired (tests of the pure plan path): the record stays
		// admitted for reconciliation by whichever owner starts next.
		return result, nil
	}
	// Production full applies always observe capacity and host readiness before
	// the first target mutation. The CLI flag remains useful for development
	// and test deployments, but production safety cannot depend on a caller
	// remembering --preflight.
	runPreflight := req.RunPreflight || (compiled.Plan.Scope == execplan.ScopeFull && strings.EqualFold(compiled.Plan.Environment, "production"))
	s.operations.Submit(ctx, op.ID, operations.ExecuteOptions{RunPreflight: runPreflight})
	return result, nil
}

// handleCompileDeploymentPlan compiles and previews the plan.
// POST /api/v1/deployments/{id}/plan
func (s *Server) handleCompileDeploymentPlan(w http.ResponseWriter, r *http.Request) {
	var body PlanCompileRequest
	if r.Body != nil && r.ContentLength != 0 {
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			apierrors.Write(w, apierrors.New(apierrors.CodeInvalidJSON, "Request body must be valid JSON").WithDetail("cause", err.Error()))
			return
		}
	}
	compiled, err := s.compileDeploymentPlanRequest(r.Context(), mux.Vars(r)["id"], body)
	if err != nil {
		apierrors.Write(w, err)
		return
	}
	httputil.WriteJSON(w, http.StatusOK, compiled)
}

// handleApplyDeploymentPlan admits the reviewed plan.
// POST /api/v1/deployments/{id}/plan/apply
func (s *Server) handleApplyDeploymentPlan(w http.ResponseWriter, r *http.Request) {
	req, err := httputil.DecodeJSON[PlanApplyRequest](r.Body, 1<<20)
	if err != nil {
		apierrors.Write(w, apierrors.New(apierrors.CodeInvalidJSON, "Request body must be valid JSON").WithDetail("cause", err.Error()))
		return
	}
	result, aerr := s.applyDeploymentPlan(r.Context(), mux.Vars(r)["id"], req)
	if aerr != nil {
		apierrors.Write(w, aerr)
		return
	}
	httputil.WriteJSON(w, http.StatusAccepted, result)
}
