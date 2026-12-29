package deployments

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"connectrpc.com/connect"
	pipelinev1 "github.com/vrooli/vrooli/packages/proto/gen/go/scenario-to-desktop/v1/pipeline"
	"github.com/vrooli/vrooli/packages/proto/gen/go/scenario-to-desktop/v1/pipeline/pipelineconnect"
	sharedv1 "github.com/vrooli/vrooli/packages/proto/gen/go/scenario-to-desktop/v1/shared"
)

// PublishPipelineRequest is the request body for triggering a deploy-only pipeline run.
type PublishPipelineRequest struct {
	ScenarioName    string               `json:"scenario_name"`
	Platforms       []string             `json:"platforms,omitempty"`
	DeployConfig    *PublishDeployConfig `json:"deploy,omitempty"`
	ResumeFromStage string               `json:"resume_from_stage,omitempty"`
	StopAfterStage  string               `json:"stop_after_stage,omitempty"`
	Publish         bool                 `json:"publish,omitempty"`
	// ReleaseID is the DM-owned release UUID forwarded to S2D so the LPBS
	// commit payload carries it on download_artifacts.release_id.
	ReleaseID string `json:"release_id,omitempty"`
	// Channel is the release channel; S2D maps it to LPBS variant_key on apply.
	Channel                 string            `json:"channel,omitempty"`
	ReleaseVersion          string            `json:"release_version,omitempty"`
	ArtifactDigest          string            `json:"artifact_digest,omitempty"`
	ExpectedArtifactDigests map[string]string `json:"expected_artifact_digests,omitempty"`
	CandidateID             string            `json:"candidate_id,omitempty"`
	DestinationRevisionID   string            `json:"destination_revision_id,omitempty"`
	AuthorizationEpoch      uint64            `json:"authorization_epoch,omitempty"`
	ReadinessReviewKey      string            `json:"readiness_review_key,omitempty"`
}

// PublishQualificationBinding carries the exact readiness identity that was
// approved by Deployment Manager, scoped to the targets in that approval.
type PublishQualificationBinding struct {
	Scenario               string   `json:"scenario"`
	ProfileID              string   `json:"profile_id"`
	CandidateCommit        string   `json:"candidate_commit"`
	ArtifactManifestDigest string   `json:"artifact_manifest_digest"`
	Targets                []string `json:"targets"`
	Channel                string   `json:"channel"`
	PolicyVersion          int32    `json:"policy_version"`
	CandidateID            string   `json:"candidate_id"`
	DestinationRevisionID  string   `json:"destination_revision_id"`
	AuthorizationEpoch     uint64   `json:"authorization_epoch"`
}

// PublishDeployConfig mirrors scenario-to-desktop's DeployConfig for LPBS deployment.
type PublishDeployConfig struct {
	ProfileID          string                                           `json:"deployment_manager_profile_id,omitempty"`
	RetainedArtifact   *pipelinev1.CandidateArtifactRef                 `json:"-"`
	AppImageSignatures map[string]*pipelinev1.AppImageSignatureIdentity `json:"-"`
	TargetName         string                                           `json:"target_name,omitempty"`
	ScenarioName       string                                           `json:"scenario_name,omitempty"`
	RemoteProfile      string                                           `json:"remote_profile,omitempty"`
	AppKey             string                                           `json:"app_key"`
	UpdateURL          string                                           `json:"update_url,omitempty"`
	// ReleaseID + Channel ride on the deploy config so S2D's pipeline Config
	// decoder forwards them to lpbs_client.go.
	ReleaseID               string                       `json:"release_id,omitempty"`
	Channel                 string                       `json:"channel,omitempty"`
	ArtifactDigest          string                       `json:"artifact_digest,omitempty"`
	ExpectedArtifactDigests map[string]string            `json:"expected_artifact_digests,omitempty"`
	CandidateID             string                       `json:"candidate_id,omitempty"`
	DestinationRevisionID   string                       `json:"destination_revision_id,omitempty"`
	AuthorizationEpoch      uint64                       `json:"authorization_epoch,omitempty"`
	ReadinessReviewKey      string                       `json:"readiness_review_key,omitempty"`
	CandidateQualification  *PublishQualificationBinding `json:"candidate_qualification,omitempty"`
}

// PublishPipelineResponse is the response from triggering a pipeline run.
type PublishPipelineResponse struct {
	PipelineID string `json:"pipeline_id"`
	StatusURL  string `json:"status_url"`
	Message    string `json:"message,omitempty"`
}

// RunPublishPipelineConnect starts the canonical owner pipeline. The legacy
// JSON endpoint is retired; release publication must use the typed service.
func (c *DesktopPackagerClient) RunPublishPipelineConnect(ctx context.Context, req *PublishPipelineRequest) (*PublishPipelineResponse, error) {
	if req == nil || strings.TrimSpace(req.ScenarioName) == "" {
		return nil, fmt.Errorf("publish pipeline request requires a scenario")
	}
	if req.DeployConfig == nil {
		return nil, fmt.Errorf("publish pipeline requires deploy config")
	}
	deploy := req.DeployConfig
	release := strings.TrimSpace(deploy.ReleaseID) != ""
	if release {
		if err := validatePublishQualification(req, deploy); err != nil {
			return nil, err
		}
	}
	config := &pipelinev1.PipelineConfig{
		ScenarioName:            req.ScenarioName,
		Platforms:               platformEnums(req.Platforms),
		PlatformTargets:         append([]string(nil), req.Platforms...),
		Stages:                  []sharedv1.StageName{sharedv1.StageName_STAGE_NAME_DEPLOY},
		Publish:                 boolPtr(req.Publish),
		Sign:                    boolPtr(!release),
		ArtifactTrustMode:       stringPtr("production"),
		ExpectedArtifactDigests: copyStringMap(req.ExpectedArtifactDigests),
		ArtifactManifestDigest:  req.ArtifactDigest,
		Version:                 optionalStringPtr(req.ReleaseVersion),
		Deploy: &pipelinev1.DeployConfig{
			AppimageSignatures:         deploy.AppImageSignatures,
			RetainedArtifact:           deploy.RetainedArtifact,
			DeploymentManagerProfileId: deploy.ProfileID,
			TargetName:                 deploy.TargetName, ScenarioName: deploy.ScenarioName,
			RemoteProfile: deploy.RemoteProfile, AppKey: deploy.AppKey,
			UpdateUrl: deploy.UpdateURL, ReleaseId: deploy.ReleaseID,
			Channel:     deploy.Channel,
			CandidateId: deploy.CandidateID, DestinationRevisionId: deploy.DestinationRevisionID,
			AuthorizationEpoch: deploy.AuthorizationEpoch, ReadinessReviewKey: deploy.ReadinessReviewKey,
			CandidateQualification: qualificationBindingToProto(deploy.CandidateQualification),
		},
	}
	baseURL, err := c.endpoint(ctx, "")
	if err != nil {
		return nil, err
	}
	client := pipelineconnect.NewPipelineServiceClient(c.httpClient, baseURL)
	call := connect.NewRequest(&pipelinev1.PipelineRunRequest{Config: config})
	if release {
		if c.stageAuthorization == nil {
			return nil, fmt.Errorf("release staging requires a distinct service identity")
		}
		header, err := c.stageAuthorization(ctx)
		if err != nil {
			return nil, fmt.Errorf("release staging service identity: %w", err)
		}
		if strings.TrimSpace(header) == "" {
			return nil, fmt.Errorf("release staging identity unavailable")
		}
		call.Header().Set("Authorization", header)
	}
	response, err := client.Run(ctx, call)
	if err != nil {
		return nil, fmt.Errorf("run typed publish pipeline: %w", err)
	}
	if response == nil || response.Msg == nil || response.Msg.GetPipelineId() == "" {
		return nil, fmt.Errorf("typed publish pipeline returned no operation id")
	}
	return &PublishPipelineResponse{PipelineID: response.Msg.GetPipelineId(), Message: response.Msg.GetMessage()}, nil
}

func validatePublishQualification(req *PublishPipelineRequest, deploy *PublishDeployConfig) error {
	q := deploy.CandidateQualification
	if q == nil || strings.TrimSpace(q.ProfileID) == "" || strings.TrimSpace(q.CandidateCommit) == "" || q.PolicyVersion <= 0 || strings.TrimSpace(q.Scenario) == "" {
		return fmt.Errorf("release-bound publish requires a complete candidate qualification binding")
	}
	a := deploy.RetainedArtifact
	if !req.Publish || req.ReleaseID != deploy.ReleaseID || req.Channel != deploy.Channel || req.CandidateID != deploy.CandidateID || req.DestinationRevisionID != deploy.DestinationRevisionID ||
		req.AuthorizationEpoch != deploy.AuthorizationEpoch || req.ReadinessReviewKey == "" || req.ReadinessReviewKey != deploy.ReadinessReviewKey ||
		q.ProfileID != deploy.ProfileID || len(q.Targets) != 1 || a.GetObjectId() == "" || a.GetTargetIdentity().GetId() != q.Targets[0] ||
		a.GetSize() <= 0 || a.GetSignatureDigest() == "" || a.GetSignerRef() == "" || a.GetSha256() == "" ||
		len(req.ExpectedArtifactDigests) != 1 || a.GetSha256() != req.ExpectedArtifactDigests[q.Targets[0]] {
		return fmt.Errorf("release staging requires the exact retained object, approved review and destination")
	}
	if q.Scenario != req.ScenarioName || q.ArtifactManifestDigest != req.ArtifactDigest || q.Channel != deploy.Channel || q.CandidateID != deploy.CandidateID || q.DestinationRevisionID != deploy.DestinationRevisionID || q.AuthorizationEpoch != deploy.AuthorizationEpoch || !sameOrderedStrings(q.Targets, req.Platforms) {
		return fmt.Errorf("candidate qualification binding does not match the release pipeline identity")
	}
	return nil
}

func sameOrderedStrings(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func qualificationBindingToProto(value *PublishQualificationBinding) *pipelinev1.CandidateQualificationBinding {
	if value == nil {
		return nil
	}
	return &pipelinev1.CandidateQualificationBinding{
		Scenario: value.Scenario, ProfileId: value.ProfileID, CandidateCommit: value.CandidateCommit,
		ArtifactManifestDigest: value.ArtifactManifestDigest, Targets: append([]string(nil), value.Targets...),
		Channel: value.Channel, PolicyVersion: value.PolicyVersion, CandidateId: value.CandidateID,
		DestinationRevisionId: value.DestinationRevisionID, AuthorizationEpoch: value.AuthorizationEpoch,
	}
}

func (c *DesktopPackagerClient) WaitForPipelineConnect(ctx context.Context, pipelineID string) (*PipelineStatus, error) {
	ticker := time.NewTicker(3 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-ticker.C:
			baseURL, err := c.endpoint(ctx, "")
			if err != nil {
				c.log("warn", map[string]interface{}{"msg": "resolve scenario-to-desktop pipeline status", "pipeline_id": pipelineID, "error": err.Error()})
				continue
			}
			client := pipelineconnect.NewPipelineServiceClient(c.httpClient, baseURL)
			response, err := client.Get(ctx, connect.NewRequest(&pipelinev1.PipelineGetRequest{PipelineId: pipelineID}))
			if err != nil {
				if connect.CodeOf(err) == connect.CodeUnavailable {
					c.log("warn", map[string]interface{}{"msg": "scenario-to-desktop pipeline status unavailable", "pipeline_id": pipelineID, "error": err.Error()})
					continue
				}
				return nil, fmt.Errorf("get typed pipeline status: %w", err)
			}
			status := pipelineStatusFromProto(response.Msg)
			switch status.CurrentState {
			case "completed":
				return status, nil
			case "failed", "cancelled":
				return status, fmt.Errorf("pipeline %s ended with state: %s", pipelineID, status.CurrentState)
			}
		}
	}
}

func platformEnums(platforms []string) []sharedv1.Platform {
	result := make([]sharedv1.Platform, 0, len(platforms))
	for _, platform := range platforms {
		switch strings.ToLower(strings.SplitN(platform, "-", 2)[0]) {
		case "win", "windows":
			result = append(result, sharedv1.Platform_PLATFORM_WIN)
		case "mac", "darwin", "macos":
			result = append(result, sharedv1.Platform_PLATFORM_MAC)
		default:
			result = append(result, sharedv1.Platform_PLATFORM_LINUX)
		}
	}
	return result
}

func pipelineStatusFromProto(value *pipelinev1.PipelineStatus) *PipelineStatus {
	status := &PipelineStatus{CurrentState: value.GetCurrentState(), Stages: make(map[string]*PipelineStageResult)}
	for name, stage := range value.GetStages() {
		converted := &PipelineStageResult{}
		if details := stage.GetDetails(); details != nil && details.GetDeploy() != nil {
			deploy := details.GetDeploy()
			if name == "deploy" {
				status.Provenance = &PipelineBuildProvenance{GitCommitHash: deploy.GetSourceCommit(), Version: deploy.GetReleaseVersion()}
			}
			artifacts := make([]interface{}, 0, len(deploy.GetArtifacts()))
			for _, artifact := range deploy.GetArtifacts() {
				platform := artifact.GetTargetId()
				if platform == "" {
					platform = platformName(artifact.GetPlatform())
				}
				artifacts = append(artifacts, map[string]interface{}{
					"artifact_id": artifact.GetArtifactId(), "platform": platform,
					"sha512": artifact.GetSha512(), "destination_object": artifact.GetDestinationObject(),
					"custody_object_id": artifact.GetCustodyObjectId(), "sha256": artifact.GetSha256(),
				})
			}
			converted.Details = map[string]interface{}{"artifacts": artifacts, "update_url": deploy.GetUpdateUrl(), "release_id": deploy.GetReleaseId(), "readiness_review_key": deploy.GetReadinessReviewKey()}
		}
		status.Stages[name] = converted
	}
	return status
}

func platformName(value sharedv1.Platform) string {
	switch value {
	case sharedv1.Platform_PLATFORM_WIN:
		return "win"
	case sharedv1.Platform_PLATFORM_MAC:
		return "mac"
	default:
		return "linux"
	}
}

func boolPtr(value bool) *bool { return &value }

func stringPtr(value string) *string { return &value }

func optionalStringPtr(value string) *string {
	if strings.TrimSpace(value) == "" {
		return nil
	}
	return &value
}

func copyStringMap(value map[string]string) map[string]string {
	if value == nil {
		return nil
	}
	result := make(map[string]string, len(value))
	for key, item := range value {
		result[key] = item
	}
	return result
}

// SetSigningConfig sets the signing configuration for a scenario via scenario-to-desktop.
func (c *DesktopPackagerClient) SetSigningConfig(ctx context.Context, scenarioName string, config map[string]interface{}) error {
	c.log("info", map[string]interface{}{
		"msg":      "applying signing configuration",
		"scenario": scenarioName,
	})

	body, err := json.Marshal(config)
	if err != nil {
		return fmt.Errorf("marshal config: %w", err)
	}

	endpoint, err := c.endpoint(ctx, "/api/v1/signing/"+scenarioName)
	if err != nil {
		return err
	}
	httpReq, err := http.NewRequestWithContext(ctx, "PUT", endpoint, bytes.NewReader(body))
	if err != nil {
		return fmt.Errorf("create request: %w", err)
	}
	httpReq.Header.Set("Content-Type", "application/json")

	resp, err := c.httpClient.Do(httpReq)
	if err != nil {
		return fmt.Errorf("request failed: %w", err)
	}
	defer resp.Body.Close()

	respBody, err := io.ReadAll(resp.Body)
	if err != nil {
		return fmt.Errorf("read response: %w", err)
	}

	if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusCreated {
		return fmt.Errorf("signing API returned %d: %s", resp.StatusCode, string(respBody))
	}

	c.log("info", map[string]interface{}{
		"msg":      "signing configuration applied successfully",
		"scenario": scenarioName,
	})

	return nil
}

// Pack starts only the local build stages. Publishing is a separate human
// decision and cannot be selected by scenario configuration.
func (c *DesktopPackagerClient) Pack(ctx context.Context, app, platform, key string) (string, error) {
	if platform == "linux" || platform == "windows" {
		return c.PackVersion(ctx, app, platform+"-amd64", key, "")
	}
	return c.PackVersion(ctx, app, platform, key, "")
}

// PackVersion labels the isolated development build without editing the source manifest.
func (c *DesktopPackagerClient) PackVersion(ctx context.Context, app, platform, key, version string) (string, error) {
	base, err := c.endpoint(ctx, "")
	if err != nil {
		return "", err
	}
	config := &pipelinev1.PipelineConfig{
		ScenarioName: app, Platforms: platformEnums([]string{platform}), Version: optionalStringPtr(version),
		DeploymentMode: sharedv1.DeploymentMode_DEPLOYMENT_MODE_BUNDLED,
		LocationMode:   stringPtr("staging"), ArtifactTrustMode: stringPtr("development-local"),
		IdempotencyKey: stringPtr(privateBuildKey(key)),
		// Match the installed runtime's startup gate to private preflight:
		// optional peers can start in parallel and report their own status.
		StrategyId:          "electron-optimized",
		OptimizationProfile: &pipelinev1.ElectronOptimizationProfile{SharedRuntimeReadiness: true},
		Sign:                boolPtr(false), Publish: boolPtr(false), Distribute: boolPtr(false),
		Stages: []sharedv1.StageName{sharedv1.StageName_STAGE_NAME_BUNDLE, sharedv1.StageName_STAGE_NAME_PREFLIGHT, sharedv1.StageName_STAGE_NAME_GENERATE, sharedv1.StageName_STAGE_NAME_BUILD},
	}
	if desktopTarget.MatchString(platform) {
		config.PlatformTargets = []string{platform}
	}
	result, err := pipelineconnect.NewPipelineServiceClient(c.httpClient, base).Run(ctx, connect.NewRequest(&pipelinev1.PipelineRunRequest{Config: config}))
	if err != nil {
		return "", err
	}
	if result.Msg.GetPipelineId() == "" {
		return "", fmt.Errorf("missing build operation id")
	}
	return result.Msg.GetPipelineId(), nil
}
func privateBuildKey(key string) string { return "deployment-manager/private/" + key }

func (c *DesktopPackagerClient) CancelInstaller(ctx context.Context, id string) error {
	if !jobID.MatchString(id) {
		return fmt.Errorf("invalid build id")
	}
	base, err := c.endpoint(ctx, "")
	if err != nil {
		return err
	}
	_, err = pipelineconnect.NewPipelineServiceClient(c.httpClient, base).Cancel(ctx, connect.NewRequest(&pipelinev1.PipelineCancelRequest{PipelineId: id}))
	return err
}
