package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"fmt"
	"net/http"

	"scenario-to-cloud/apierrors"
	"scenario-to-cloud/authz"
	"scenario-to-cloud/computemanager"
	"scenario-to-cloud/domain"
	"scenario-to-cloud/identity"

	"github.com/vrooli/api-core/discovery"
	releasesv1 "github.com/vrooli/vrooli/packages/proto/gen/go/deployment-manager/v1/releases"
	releasesconnect "github.com/vrooli/vrooli/packages/proto/gen/go/deployment-manager/v1/releases/releasesv1connect"
)

// A staging order belongs to Deployment Manager. Only that owner can
// re-read its own enrollment, and only for the active, approved deployment.
func (s *Server) deploymentTarget(r *http.Request, req domain.CreateDeploymentRequest, manifest domain.CloudManifest) (identity.TargetRef, error) {
	if req.StagingOperationID == "" && req.StagingTargetID == "" {
		return s.resolveComputeManagerManifestTarget(computemanager.WithLocalSession(r.Context(), r.Header), manifest)
	}
	if !stagingHandoff(req, manifest) {
		return identity.TargetRef{}, apierrors.New(apierrors.CodeInvalidRequest, "The staging handoff must identify the approved candidate and enrolled server")
	}
	ctx, err := s.stagingTargetContext(r, &releasesv1.ResolveStagingTargetRequest{
		OperationId: req.StagingOperationID, TargetId: req.StagingTargetID, InstanceId: manifest.Target.VPS.ComputeManagerInstanceID,
		ManifestSha256:         fmt.Sprintf("sha256:%x", sha256.Sum256(bytes.TrimSpace(req.Manifest))),
		CandidateReleaseDigest: req.CandidateReleaseDigest, CandidateSourceRevision: req.CandidateSourceRevision, BundleSha256: req.BundleSHA256,
	})
	if err != nil {
		return identity.TargetRef{}, err
	}
	target, err := s.resolveComputeManagerManifestTarget(ctx, manifest)
	if err != nil {
		return identity.TargetRef{}, err
	}
	if target.Transport != identity.TransportBridge || target.Key() != req.StagingTargetID {
		return identity.TargetRef{}, apierrors.New(apierrors.CodeInvalidRequest, "The staging server differs from the enrolled Bridge machine")
	}
	return target, nil
}

func stagingHandoff(req domain.CreateDeploymentRequest, manifest domain.CloudManifest) bool {
	return req.StagingOperationID != "" && req.StagingTargetID != "" &&
		req.CandidateReleaseDigest != "" && req.CandidateSourceRevision != "" && req.BundleSHA256 != "" &&
		manifest.Scenario.ID == "web-console" && manifest.Environment == "staging" && manifest.Edge.Domain == "staging.vrooli.com" &&
		manifest.Target.VPS != nil && manifest.Target.VPS.ComputeManagerInstanceID != ""
}

func (s *Server) stagingTargetContext(r *http.Request, req *releasesv1.ResolveStagingTargetRequest) (context.Context, error) {
	decision, ok := authz.DecisionFromContext(r.Context())
	if !ok || s.authz == nil || !decision.Principal.IsHuman() {
		return nil, apierrors.New(apierrors.CodeForbiddenRevoked, "A verified staging operator is required")
	}
	if denied := s.authz.Recheck(r.Context(), decision.Principal); denied != nil {
		return nil, denied
	}
	resolve := s.resolveStagingOwner
	if resolve == nil {
		resolve = func(ctx context.Context, name string) (string, error) {
			return discovery.ResolveScenarioURLDefault(ctx, name)
		}
	}
	local, err := s.authz.Config().Authn.LocalClientFor(r, "deployment-manager", releasesconnect.ReleasesServiceResolveStagingTargetProcedure, "deployment-manager:write", resolve)
	if err != nil {
		return nil, apierrors.New(apierrors.CodeReachUnavailable, "The staging operator could not be verified with Deployment Manager")
	}
	client := releasesconnect.NewReleasesServiceClient(local, local.BaseURL())
	return computemanager.WithStagingTarget(r.Context(), client, req), nil
}
