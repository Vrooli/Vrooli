package transport

import (
	"context"
	"errors"
	"strings"

	"connectrpc.com/connect"
	"deployment-manager/deployments"
	"deployment-manager/releases"
	releasesv1 "github.com/vrooli/vrooli/packages/proto/gen/go/deployment-manager/v1/releases"
	"google.golang.org/protobuf/types/known/timestamppb"
)

func (h *Handler) WithCloudInventory(inventory deployments.CloudInventory) *Handler {
	if inventory.Reader != nil {
		h.cloudInventory = inventory
	}
	return h
}

// PrepareCloudDestination records only a revision. Re-read the owner inventory
// here because a stale open tab is never authority to select a server.
func (s releasesService) PrepareCloudDestination(ctx context.Context, req *connect.Request[releasesv1.PrepareCloudDestinationRequest]) (*connect.Response[releasesv1.PrepareCloudDestinationResponse], error) {
	if req == nil || req.Msg == nil || req.Msg.ProfileId == "" || req.Msg.ExpectedProfileVersion == 0 {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("profile and current version required"))
	}
	if err := requireReleaseAccess(ctx, s.readAuthorize, "release read"); err != nil {
		return nil, err
	}
	if err := requireReleaseAccess(ctx, s.candidateIntentAuthorize, "candidate preparation"); err != nil {
		return nil, err
	}
	current, err := s.currentCloudProfile(ctx, req.Msg)
	if err != nil {
		return nil, err
	}
	options, err := s.cloudInventory.ListScenarioDeployments(ctx, current.Scenario)
	if err != nil {
		return nil, connect.NewError(connect.CodeUnavailable, errors.New("could not check current cloud inventory"))
	}
	revision, manifest, err := cloudDestination(current, req.Msg, options)
	if err != nil {
		return nil, connect.NewError(connect.CodeFailedPrecondition, err)
	}
	return s.registerCloudDestination(ctx, revision, manifest)
}

func (s releasesService) currentCloudProfile(ctx context.Context, msg *releasesv1.PrepareCloudDestinationRequest) (releases.CandidatePreparationContext, error) {
	if s.candidatePreparationContext == nil || s.releaseIdentity == nil || s.cloudInventory == nil {
		return releases.CandidatePreparationContext{}, connect.NewError(connect.CodeFailedPrecondition, errors.New("release preparation or cloud inventory unavailable"))
	}
	current, err := s.candidatePreparationContext(ctx, msg.ProfileId)
	if err != nil {
		return releases.CandidatePreparationContext{}, connect.NewError(connect.CodeFailedPrecondition, err)
	}
	if current.ProfileVersion != msg.ExpectedProfileVersion || current.ProfileID != msg.ProfileId || current.Scenario == "" || current.ProfileRevision == "" {
		return releases.CandidatePreparationContext{}, connect.NewError(connect.CodeAborted, errors.New("the profile has changed, refresh before preparing a release"))
	}
	return current, nil
}

func (s releasesService) registerCloudDestination(ctx context.Context, revision releases.DestinationRevision, manifest string) (*connect.Response[releasesv1.PrepareCloudDestinationResponse], error) {
	record, err := s.releaseIdentity.RegisterDestinationRevision(ctx, revision)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	if record == nil || record.ID == "" || record.Revision != revision {
		return nil, connect.NewError(connect.CodeInternal, errors.New("registered destination differs from the selected target"))
	}
	value, err := record.Revision.Proto()
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	return connect.NewResponse(&releasesv1.PrepareCloudDestinationResponse{CloudManifestJson: manifest, Destination: &releasesv1.DestinationRevisionRecord{DestinationRevisionId: record.ID, Revision: value, CreatedAt: timestamppb.New(record.CreatedAt)}}), nil
}

func cloudDestination(current releases.CandidatePreparationContext, msg *releasesv1.PrepareCloudDestinationRequest, options []deployments.CloudDeploymentOption) (releases.DestinationRevision, string, error) {
	if msg.Environment == "" || (current.ProfileID == releases.CloudA2ProfileID && msg.Environment != "staging") {
		return releases.DestinationRevision{}, "", errors.New("choose an environment that matches this profile")
	}
	if msg.AcquireRegion != "" {
		return stagingDestination(current, msg, options)
	}
	return existingCloudDestination(current, msg, options)
}

func stagingDestination(current releases.CandidatePreparationContext, msg *releasesv1.PrepareCloudDestinationRequest, options []deployments.CloudDeploymentOption) (releases.DestinationRevision, string, error) {
	if msg.DeploymentId != "" || msg.TargetId != "" || current.ProfileID != releases.CloudA2ProfileID || current.Scenario != "web-console" {
		return releases.DestinationRevision{}, "", errors.New("only the Web Console staging policy may request a server")
	}
	for _, o := range options {
		if strings.EqualFold(o.Environment, "staging") {
			return releases.DestinationRevision{}, "", errors.New("staging already has a deployment, select it to prepare an update")
		}
	}
	return releases.CloudStagingDestination(current.ProfileRevision, msg.AcquireRegion)
}

func existingCloudDestination(current releases.CandidatePreparationContext, msg *releasesv1.PrepareCloudDestinationRequest, options []deployments.CloudDeploymentOption) (releases.DestinationRevision, string, error) {
	for _, o := range options {
		if o.ScenarioID != current.Scenario || !strings.EqualFold(o.Environment, msg.Environment) || o.DeploymentID == "" || o.DeploymentID != msg.DeploymentId || o.TargetID == "" || o.TargetID != msg.TargetId {
			continue
		}
		return releases.CloudDestinationRevision(current.ProfileRevision, current.Scenario, o.Environment, o.DeploymentID, o.TargetID, o.Domain), "", nil
	}
	return releases.DestinationRevision{}, "", errors.New("the selected deployment no longer matches the current target and environment")
}
