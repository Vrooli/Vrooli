package pipeline

import (
	"context"
	"fmt"
	"net/url"
	"strings"
	"time"

	"scenario-to-desktop-api/build"
	"scenario-to-desktop-api/candidateartifact"
	"scenario-to-desktop-api/bundle"
	"scenario-to-desktop-api/deploy"
	"scenario-to-desktop-api/generation"
	"scenario-to-desktop-api/preflight"
	"scenario-to-desktop-api/smoketest"

	"connectrpc.com/connect"
	domainv1 "github.com/vrooli/vrooli/packages/proto/gen/go/scenario-to-desktop/v1/domain"
	pipelinev1 "github.com/vrooli/vrooli/packages/proto/gen/go/scenario-to-desktop/v1/pipeline"
	"github.com/vrooli/vrooli/packages/proto/gen/go/scenario-to-desktop/v1/pipeline/pipelineconnect"
	sharedv1 "github.com/vrooli/vrooli/packages/proto/gen/go/scenario-to-desktop/v1/shared"
	resourcedeployment "github.com/vrooli/vrooli/packages/resource-deployment"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"
)

// ConnectService exposes the existing pipeline orchestration domain through the
// generated Connect contract. It deliberately delegates to Handler's
// orchestrator instead of routing Connect requests through HTTP handlers.
type ConnectService struct {
	pipelineconnect.UnimplementedPipelineServiceHandler
	handler *Handler
	candidateArtifacts *candidateartifact.Service
}

var _ pipelineconnect.PipelineServiceHandler = (*ConnectService)(nil)

func NewConnectService(handler *Handler, candidateServices ...*candidateartifact.Service) *ConnectService {
	service := &ConnectService{handler: handler}
	if len(candidateServices) > 0 { service.candidateArtifacts = candidateServices[0] }
	return service
}

func (s *ConnectService) Run(ctx context.Context, req *connect.Request[pipelinev1.PipelineRunRequest]) (*connect.Response[pipelinev1.PipelineRunResponse], error) {
	if err := s.requireOrchestrator(); err != nil {
		return nil, err
	}
	requestConfig := req.Msg.GetConfig()
	if requestConfig == nil {
		requestConfig = &pipelinev1.PipelineConfig{}
	} else {
		requestConfig = proto.Clone(requestConfig).(*pipelinev1.PipelineConfig)
	}
	if req.Msg.GetScenarioName() != "" {
		requestConfig.ScenarioName = req.Msg.GetScenarioName()
	}
	if req.Msg.GetStrategyId() != "" {
		requestConfig.StrategyId = req.Msg.GetStrategyId()
	}
	if req.Msg.GetSharedRuntimeReadiness() || req.Msg.GetSecureCustomSchemeUi() || req.Msg.GetV8SnapshotCodeCache() || req.Msg.GetElectronFuses() {
		requestConfig.OptimizationProfile = &pipelinev1.ElectronOptimizationProfile{
			SharedRuntimeReadiness: req.Msg.GetSharedRuntimeReadiness(),
			SecureCustomSchemeUi:   req.Msg.GetSecureCustomSchemeUi(),
			V8SnapshotCodeCache:    req.Msg.GetV8SnapshotCodeCache(),
			ElectronFuses:          req.Msg.GetElectronFuses(),
		}
	}
	if req.Msg.GetSkipSmokeTest() {
		skip := true
		requestConfig.SkipSmokeTest = &skip
	}
	config, err := configFromProto(requestConfig)
	if err != nil {
		return nil, err
	}
	status, err := s.handler.orchestrator.RunPipeline(ctx, config)
	if err != nil {
		return nil, pipelineConnectError(err)
	}
	message := "Pipeline started successfully"
	return connect.NewResponse(&pipelinev1.PipelineRunResponse{
		PipelineId: status.PipelineID,
		Message:    &message,
	}), nil
}

func (s *ConnectService) Get(_ context.Context, req *connect.Request[pipelinev1.PipelineGetRequest]) (*connect.Response[pipelinev1.PipelineStatus], error) {
	if err := s.requireOrchestrator(); err != nil {
		return nil, err
	}
	status, ok := s.handler.orchestrator.GetStatus(req.Msg.GetPipelineId())
	if !ok {
		return nil, connect.NewError(connect.CodeNotFound, fmt.Errorf("pipeline %q was not found", req.Msg.GetPipelineId()))
	}
	return connect.NewResponse(statusToProto(status)), nil
}

func (s *ConnectService) Wait(ctx context.Context, req *connect.Request[pipelinev1.PipelineWaitRequest]) (*connect.Response[pipelinev1.PipelineStatus], error) {
	if err := s.requireOrchestrator(); err != nil {
		return nil, err
	}
	id := req.Msg.GetPipelineId()
	if status, ok := s.handler.orchestrator.GetStatus(id); !ok {
		return nil, connect.NewError(connect.CodeNotFound, fmt.Errorf("pipeline %q was not found", id))
	} else if status.IsComplete() {
		return connect.NewResponse(statusToProto(status)), nil
	}
	timeout := time.Duration(req.Msg.GetTimeoutSeconds()) * time.Second
	if timeout <= 0 || timeout > time.Hour {
		timeout = time.Hour
	}
	waitCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	poller := &Poller[*Status]{Config: PollerConfig{EntityType: "pipeline", Timeout: timeout, PollInterval: 500 * time.Millisecond}, GetStatus: s.handler.orchestrator.GetStatus, IsComplete: func(v *Status) bool { return v != nil && v.IsComplete() }}
	status, waitErr := poller.Wait(waitCtx, id)
	if waitErr != nil {
		if latest, ok := s.handler.orchestrator.GetStatus(id); ok {
			status = latest
		}
		// A poller can lose its transport context at the same moment the
		// orchestrator persists a terminal state. Return the terminal snapshot
		// as success; clients must not turn a completed run into "unexpected EOF".
		if status != nil && status.IsComplete() {
			return connect.NewResponse(statusToProto(status)), nil
		}
		return connect.NewResponse(statusToProto(status)), connect.NewError(connect.CodeDeadlineExceeded, waitErr)
	}
	return connect.NewResponse(statusToProto(status)), nil
}

// GetReleaseGate exposes the approval-gate view as a first-class contract.
// The gate state is derived from the authoritative pipeline status, but the
// separate RPC prevents clients from treating a generic status read as an
// approval decision and gives policy tooling a precise capability to govern.
func (s *ConnectService) GetReleaseGate(_ context.Context, req *connect.Request[pipelinev1.PipelineGetRequest]) (*connect.Response[pipelinev1.PipelineStatus], error) {
	if err := s.requireOrchestrator(); err != nil {
		return nil, err
	}
	status, ok := s.handler.orchestrator.GetStatus(req.Msg.GetPipelineId())
	if !ok {
		return nil, connect.NewError(connect.CodeNotFound, fmt.Errorf("pipeline %q was not found", req.Msg.GetPipelineId()))
	}
	return connect.NewResponse(statusToProto(status)), nil
}

func (s *ConnectService) Resume(ctx context.Context, req *connect.Request[pipelinev1.PipelineResumeRequest]) (*connect.Response[pipelinev1.PipelineResumeResponse], error) {
	if err := s.requireOrchestrator(); err != nil {
		return nil, err
	}
	var config *PipelineConfig
	if req.Msg.Config != nil {
		var err error
		config, err = configFromProto(req.Msg.Config)
		if err != nil {
			return nil, err
		}
	}
	status, err := s.handler.orchestrator.ResumePipeline(ctx, req.Msg.GetPipelineId(), config)
	if err != nil {
		return nil, pipelineConnectError(err)
	}
	message := fmt.Sprintf("Pipeline resumed from stage: %s", status.Config.ResumeFromStage)
	stage := stageNameToProto(status.Config.ResumeFromStage)
	return connect.NewResponse(&pipelinev1.PipelineResumeResponse{
		PipelineId:       status.PipelineID,
		ParentPipelineId: req.Msg.GetPipelineId(),
		ResumeFromStage:  stage,
		Message:          &message,
	}), nil
}

func (s *ConnectService) Cancel(_ context.Context, req *connect.Request[pipelinev1.PipelineCancelRequest]) (*connect.Response[pipelinev1.PipelineCancelResponse], error) {
	if err := s.requireOrchestrator(); err != nil {
		return nil, err
	}
	if s.handler.orchestrator.CancelPipeline(req.Msg.GetPipelineId()) {
		message := "Pipeline cancellation requested"
		return connect.NewResponse(&pipelinev1.PipelineCancelResponse{Status: "cancelling", Message: &message}), nil
	}
	status, ok := s.handler.orchestrator.GetStatus(req.Msg.GetPipelineId())
	if !ok {
		return nil, connect.NewError(connect.CodeNotFound, fmt.Errorf("pipeline %q was not found", req.Msg.GetPipelineId()))
	}
	if status.IsComplete() {
		message := "Pipeline has already completed"
		return connect.NewResponse(&pipelinev1.PipelineCancelResponse{Status: string(status.Status), Message: &message}), nil
	}
	return nil, connect.NewError(connect.CodeFailedPrecondition, fmt.Errorf("pipeline %q cannot be cancelled", req.Msg.GetPipelineId()))
}

func (s *ConnectService) List(_ context.Context, req *connect.Request[pipelinev1.PipelineListRequest]) (*connect.Response[pipelinev1.PipelineListResponse], error) {
	if err := s.requireOrchestrator(); err != nil {
		return nil, err
	}
	items := make([]*pipelinev1.PipelineListItem, 0)
	limit := int(req.Msg.GetLimit())
	if limit <= 0 {
		limit = 100
	}
	for _, status := range s.handler.orchestrator.ListPipelines() {
		if scenario := req.Msg.GetScenarioName(); scenario != "" && status.ScenarioName != scenario {
			continue
		}
		if requested := strings.TrimSpace(strings.ToLower(req.Msg.GetStatus())); requested != "" && !strings.Contains(strings.ToLower(string(status.Status)), requested) {
			continue
		}
		if since := req.Msg.GetSince(); since != nil && status.StartedAt < since.AsTime().Unix() {
			continue
		}
		item := &pipelinev1.PipelineListItem{
			PipelineId:      status.PipelineID,
			ScenarioName:    status.ScenarioName,
			Status:          stageStatusToProto(string(status.Status)),
			ProgressPercent: int32(status.ProgressPercent),
			CreatedAt:       unixTimestamp(status.StartedAt),
			CanResume:       status.CanResume(),
		}
		if status.CurrentStage != "" {
			stage := stageNameToProto(status.CurrentStage)
			item.CurrentStage = &stage
		}
		if status.CompletedAt != 0 {
			item.CompletedAt = unixTimestamp(status.CompletedAt)
		}
		items = append(items, item)
		if len(items) >= limit {
			break
		}
	}
	total := int32(len(items))
	return connect.NewResponse(&pipelinev1.PipelineListResponse{Pipelines: items, Total: &total}), nil
}

func (s *ConnectService) GetActive(ctx context.Context, req *connect.Request[pipelinev1.GetActivePipelineRequest]) (*connect.Response[pipelinev1.ActivePipelineResponse], error) {
	if err := s.requireManager(); err != nil {
		return nil, err
	}
	if !req.Msg.GetAutoCreate() {
		status, ok := s.handler.manager.GetActivePipelineStatus(req.Msg.GetScenarioName())
		if !ok {
			return connect.NewResponse(&pipelinev1.ActivePipelineResponse{}), nil
		}
		return connect.NewResponse(&pipelinev1.ActivePipelineResponse{Pipeline: statusToProto(status)}), nil
	}
	status, created, err := s.handler.manager.GetOrCreateActivePipeline(ctx, req.Msg.GetScenarioName(), nil)
	if err != nil {
		return nil, pipelineConnectError(err)
	}
	return connect.NewResponse(&pipelinev1.ActivePipelineResponse{Pipeline: statusToProto(status), Created: created}), nil
}

func (s *ConnectService) CreateActive(ctx context.Context, req *connect.Request[pipelinev1.CreatePipelineRequest]) (*connect.Response[pipelinev1.CreatePipelineResponse], error) {
	if err := s.requireManager(); err != nil {
		return nil, err
	}
	config, err := scenarioConfigFromProto(req.Msg.GetConfig(), req.Msg.GetScenarioName())
	if err != nil {
		return nil, err
	}
	status, archivedID, err := s.handler.manager.CreateNewPipeline(ctx, req.Msg.GetScenarioName(), config)
	if err != nil {
		return nil, pipelineConnectError(err)
	}
	response := &pipelinev1.CreatePipelineResponse{Pipeline: statusToProto(status)}
	if archivedID != "" {
		response.ArchivedPipelineId = stringPtr(archivedID)
	}
	return connect.NewResponse(response), nil
}

func (s *ConnectService) ResetActive(_ context.Context, req *connect.Request[pipelinev1.ScenarioPipelineRequest]) (*connect.Response[pipelinev1.ResetPipelineResponse], error) {
	if err := s.requireManager(); err != nil {
		return nil, err
	}
	archivedID, err := s.handler.manager.ResetActivePipeline(req.Msg.GetScenarioName())
	if err != nil {
		return nil, pipelineConnectError(err)
	}
	response := &pipelinev1.ResetPipelineResponse{Cleared: true}
	if archivedID != "" {
		response.ArchivedPipelineId = stringPtr(archivedID)
	}
	return connect.NewResponse(response), nil
}

func (s *ConnectService) GetHistory(_ context.Context, req *connect.Request[pipelinev1.PipelineHistoryRequest]) (*connect.Response[pipelinev1.PipelineHistoryResponse], error) {
	if err := s.requireManager(); err != nil {
		return nil, err
	}
	limit := int(req.Msg.GetLimit())
	if limit <= 0 {
		limit = 10
	}
	statuses, total, err := s.handler.manager.GetPipelineHistory(req.Msg.GetScenarioName(), limit)
	if err != nil {
		return nil, pipelineConnectError(err)
	}
	response := &pipelinev1.PipelineHistoryResponse{Total: int32(total)}
	for _, status := range statuses {
		response.Pipelines = append(response.Pipelines, statusToProto(status))
	}
	return connect.NewResponse(response), nil
}

func (s *ConnectService) StartActive(ctx context.Context, req *connect.Request[pipelinev1.StartActivePipelineRequest]) (*connect.Response[pipelinev1.StartActivePipelineResponse], error) {
	if err := s.requireManager(); err != nil {
		return nil, err
	}
	config, err := scenarioConfigFromProto(req.Msg.GetConfigOverrides(), req.Msg.GetScenarioName())
	if err != nil {
		return nil, err
	}
	status, err := s.handler.manager.StartActivePipeline(ctx, req.Msg.GetScenarioName(), config)
	if err != nil {
		return nil, pipelineConnectError(err)
	}
	message := "Active pipeline started"
	return connect.NewResponse(&pipelinev1.StartActivePipelineResponse{
		Pipeline: statusToProto(status),
		Message:  &message,
	}), nil
}

func (s *ConnectService) CleanBundle(_ context.Context, req *connect.Request[pipelinev1.BundleCleanRequest]) (*connect.Response[pipelinev1.BundleCleanResponse], error) {
	if s.handler == nil {
		return nil, connect.NewError(connect.CodeFailedPrecondition, fmt.Errorf("pipeline handler is not configured"))
	}
	result, err := s.handler.cleanBundle(req.Msg.GetScenarioName(), generation.DefaultStrategyID, req.Msg.GetLocationMode(), req.Msg.GetPipelineId())
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err)
	}
	response := &pipelinev1.BundleCleanResponse{ScenarioName: result.ScenarioName, LocationMode: result.LocationMode, Path: result.Path, Removed: result.Removed}
	if result.PipelineID != "" {
		response.PipelineId = stringPtr(result.PipelineID)
	}
	return connect.NewResponse(response), nil
}

func (s *ConnectService) requireOrchestrator() error {
	if s.handler == nil || s.handler.orchestrator == nil {
		return connect.NewError(connect.CodeFailedPrecondition, fmt.Errorf("pipeline orchestrator is not configured"))
	}
	return nil
}

func (s *ConnectService) requireManager() error {
	if s.handler == nil || s.handler.manager == nil {
		return connect.NewError(connect.CodeFailedPrecondition, fmt.Errorf("pipeline manager is not configured"))
	}
	return nil
}

func scenarioConfigFromProto(value *pipelinev1.PipelineConfig, scenarioName string) (*PipelineConfig, error) {
	if value == nil {
		return nil, nil
	}
	copy := proto.Clone(value).(*pipelinev1.PipelineConfig)
	copy.ScenarioName = scenarioName
	return configFromProto(copy)
}

func pipelineConnectError(err error) error {
	message := err.Error()
	switch {
	case strings.Contains(message, "required"), strings.Contains(message, "invalid"), strings.Contains(message, "unsupported"):
		return connect.NewError(connect.CodeInvalidArgument, err)
	case strings.Contains(message, "not found"):
		return connect.NewError(connect.CodeNotFound, err)
	case strings.Contains(message, "not resumable"), strings.Contains(message, "already"):
		return connect.NewError(connect.CodeFailedPrecondition, err)
	default:
		return connect.NewError(connect.CodeInternal, err)
	}
}

func configFromProto(value *pipelinev1.PipelineConfig) (*PipelineConfig, error) {
	if value == nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, fmt.Errorf("config is required"))
	}
	rendererProfiles, err := normalizeRendererToolProfiles(value.GetRendererToolProfiles())
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err)
	}
	if value.GetFramework() != sharedv1.Framework_FRAMEWORK_UNSPECIFIED {
		framework := frameworkFromProto(value.GetFramework())
		if _, ok := generation.StrategyForShell(framework); !ok {
			return nil, connect.NewError(connect.CodeInvalidArgument, fmt.Errorf("unsupported framework %q; no registered strategy provides that shell", value.GetFramework()))
		}
	}
	for _, platform := range value.GetPlatforms() {
		if platformFromProto(platform) == "" {
			return nil, connect.NewError(connect.CodeInvalidArgument, fmt.Errorf("unsupported platform %q", platform))
		}
	}
	for _, stage := range value.GetStages() {
		if stageNameFromProto(stage) == "" {
			return nil, connect.NewError(connect.CodeInvalidArgument, fmt.Errorf("unsupported stage %q", stage))
		}
	}
	updateConfig, err := updateConfigFromProto(value.GetUpdateConfig(), resourcedeployment.ArtifactTrustMode(value.GetArtifactTrustMode()))
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err)
	}
	config := &PipelineConfig{
		ScenarioName:            value.GetScenarioName(),
		StrategyID:              value.GetStrategyId(),
		OptimizationProfile:     optimizationProfileFromProto(value.GetOptimizationProfile()),
		JourneyID:               value.GetJourneyId(),
		Platforms:               platformsFromProto(value.GetPlatforms()),
		DeploymentMode:          deploymentModeFromProto(value.GetDeploymentMode()),
		Framework:               frameworkFromProto(value.GetFramework()),
		TemplateType:            templateTypeFromProto(value.GetTemplateType()),
		PreflightSecrets:        value.GetPreflightSecrets(),
		ResourceArtifactRoot:    value.GetResourceArtifactRoot(),
		ToolArtifactRoot:        value.GetToolArtifactRoot(),
		RendererToolProfiles:    rendererProfiles,
		ArtifactTrustMode:       resourcedeployment.ArtifactTrustMode(value.GetArtifactTrustMode()),
		LocationMode:            value.GetLocationMode(),
		Stages:                  stagesFromProto(value.GetStages()),
		UpdateConfig:            updateConfig,
		ExpectedArtifactDigests: copyStringMap(value.GetExpectedArtifactDigests()),
		ArtifactManifestDigest:  value.GetArtifactManifestDigest(),
	}
	if deploy := value.GetDeploy(); deploy != nil {
		config.DeployConfig = &DeployConfig{
			CandidateQualification: candidateQualificationFromProto(deploy.GetCandidateQualification()),
			AppImageSignatures:     appImageSignaturesFromProto(deploy.GetAppimageSignatures()),
			TargetName:             deploy.GetTargetName(), ScenarioName: deploy.GetScenarioName(), RemoteProfile: deploy.GetRemoteProfile(),
			AppKey: deploy.GetAppKey(), UpdateURL: deploy.GetUpdateUrl(), ReleaseID: deploy.GetReleaseId(), Channel: deploy.GetChannel(),
			CandidateID: deploy.GetCandidateId(), DestinationRevisionID: deploy.GetDestinationRevisionId(), AuthorizationEpoch: deploy.GetAuthorizationEpoch(), ReadinessReviewKey: deploy.GetReadinessReviewKey(),
			DeploymentManagerProfileID: deploy.GetDeploymentManagerProfileId(), GateTimeout: deploy.GetGateTimeout(), GatePollInterval: deploy.GetGatePollInterval(),
		}
	}
	if targets := value.GetPlatformTargets(); len(targets) > 0 {
		config.Platforms = append([]string(nil), targets...)
	}
	if ext := value.GetNativeExtension(); ext != nil {
		config.NativeExtension = &generation.NativeExtension{Version: ext.Version, Module: ext.Module, Permissions: ext.Permissions, Platforms: ext.Platforms, ActivationShortcut: ext.ActivationShortcut}
		for _, provider := range ext.HelperProviders {
			if provider != nil {
				config.NativeExtension.HelperProviders = append(config.NativeExtension.HelperProviders, generation.HelperProvider{Owner: provider.Owner, Capability: provider.Capability})
			}
		}
		validation := generation.DesktopConfig{Framework: "electron", Platforms: config.Platforms, NativeExtension: config.NativeExtension}
		if err := validation.ValidateNativeExtension(); err != nil {
			return nil, connect.NewError(connect.CodeInvalidArgument, err)
		}
	}
	applyOptionalConfigFromProto(config, value)
	if config.ScenarioName == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, fmt.Errorf("scenario_name is required"))
	}
	if err := validateCandidateQualification(config); err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err)
	}
	return config, nil
}

func validateCandidateQualification(config *PipelineConfig) error {
	if config == nil || config.DeployConfig == nil || strings.TrimSpace(config.DeployConfig.ReleaseID) == "" {
		return nil
	}
	q := config.DeployConfig.CandidateQualification
	if q == nil || strings.TrimSpace(q.Scenario) == "" || strings.TrimSpace(q.ProfileID) == "" || strings.TrimSpace(q.CandidateCommit) == "" || strings.TrimSpace(q.ArtifactManifestDigest) == "" || q.PolicyVersion <= 0 || strings.TrimSpace(q.CandidateID) == "" || strings.TrimSpace(q.DestinationRevisionID) == "" || q.AuthorizationEpoch == 0 || strings.TrimSpace(q.Channel) == "" {
		return fmt.Errorf("release-bound publish requires a complete candidate qualification binding")
	}
	if q.Scenario != config.ScenarioName || q.ArtifactManifestDigest != config.ArtifactManifestDigest || q.Channel != config.DeployConfig.Channel || q.CandidateID != config.DeployConfig.CandidateID || q.DestinationRevisionID != config.DeployConfig.DestinationRevisionID || q.AuthorizationEpoch != config.DeployConfig.AuthorizationEpoch {
		return fmt.Errorf("candidate qualification binding does not match the release pipeline identity")
	}
	if len(q.Targets) != len(config.Platforms) {
		return fmt.Errorf("candidate qualification targets do not match the release pipeline targets")
	}
	for i, target := range q.Targets {
		if target != config.Platforms[i] {
			return fmt.Errorf("candidate qualification targets do not match the release pipeline targets")
		}
	}
	return nil
}

func candidateQualificationFromProto(value *pipelinev1.CandidateQualificationBinding) *CandidateQualificationBinding {
	if value == nil {
		return nil
	}
	return &CandidateQualificationBinding{
		Scenario: value.GetScenario(), ProfileID: value.GetProfileId(), CandidateCommit: value.GetCandidateCommit(),
		ArtifactManifestDigest: value.GetArtifactManifestDigest(), Targets: append([]string(nil), value.GetTargets()...),
		Channel: value.GetChannel(), PolicyVersion: value.GetPolicyVersion(), CandidateID: value.GetCandidateId(),
		DestinationRevisionID: value.GetDestinationRevisionId(), AuthorizationEpoch: value.GetAuthorizationEpoch(),
	}
}

func optimizationProfileFromProto(value *pipelinev1.ElectronOptimizationProfile) *generation.ElectronOptimizationProfile {
	if value == nil {
		return nil
	}
	return &generation.ElectronOptimizationProfile{
		SharedRuntimeReadiness: value.GetSharedRuntimeReadiness(),
		SecureCustomSchemeUI:   value.GetSecureCustomSchemeUi(),
		V8SnapshotCodeCache:    value.GetV8SnapshotCodeCache(),
		ElectronFuses:          value.GetElectronFuses(),
	}
}

func applyOptionalConfigFromProto(config *PipelineConfig, value *pipelinev1.PipelineConfig) {
	if value.SkipPreflight != nil {
		config.SkipPreflight = value.GetSkipPreflight()
	}
	if value.SkipSmokeTest != nil {
		config.SkipSmokeTest = value.GetSkipSmokeTest()
	}
	if value.StopOnFailure != nil {
		config.StopOnFailure = boolPtr(value.GetStopOnFailure())
	}
	if value.WebhookUrl != nil {
		config.WebhookURL = value.GetWebhookUrl()
	}
	if value.ProxyUrl != nil {
		config.ProxyURL = value.GetProxyUrl()
	}
	if value.BundleManifestPath != nil {
		config.BundleManifestPath = value.GetBundleManifestPath()
	}
	applyOptionalConfigExecutionFromProto(config, value)
}

func applyOptionalConfigExecutionFromProto(config *PipelineConfig, value *pipelinev1.PipelineConfig) {
	if value.Clean != nil {
		config.Clean = value.GetClean()
	}
	if value.Sign != nil {
		config.Sign = boolPtr(value.GetSign())
	}
	if value.Publish != nil {
		config.Publish = value.GetPublish()
	}
	if value.Version != nil {
		config.Version = value.GetVersion()
	}
	if value.PreflightTimeoutSeconds != nil {
		config.PreflightTimeoutSeconds = int(value.GetPreflightTimeoutSeconds())
	}
	if value.StopAfterStage != nil {
		config.StopAfterStage = stageNameFromProto(value.GetStopAfterStage())
	}
	if value.ResumeFromStage != nil {
		config.ResumeFromStage = stageNameFromProto(value.GetResumeFromStage())
	}
	if value.ParentPipelineId != nil {
		config.ParentPipelineID = value.GetParentPipelineId()
	}
	if value.IdempotencyKey != nil {
		config.IdempotencyKey = value.GetIdempotencyKey()
	}
	if value.ArtifactTrustMode != nil {
		config.ArtifactTrustMode = resourcedeployment.ArtifactTrustMode(value.GetArtifactTrustMode())
	}
}

func updateConfigFromProto(value *sharedv1.UpdateConfig, trustMode resourcedeployment.ArtifactTrustMode) (*generation.UpdateConfig, error) {
	if value == nil {
		return nil, nil
	}
	provider := strings.TrimSpace(value.GetProvider())
	if provider == "" {
		provider = "generic"
	}
	if provider != "generic" && provider != "none" && provider != "github" {
		return nil, fmt.Errorf("unsupported update provider %q", provider)
	}
	config := &generation.UpdateConfig{Provider: provider, Channel: strings.TrimSpace(value.GetChannel()), AutoCheck: value.GetAutoCheck()}
	if value.Generic != nil {
		feedURL := strings.TrimSpace(value.GetGeneric().GetUrl())
		parsed, err := url.Parse(feedURL)
		if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
			return nil, fmt.Errorf("generic update URL must be an absolute http(s) URL")
		}
		if trustMode == resourcedeployment.ArtifactTrustProduction && parsed.Scheme != "https" {
			return nil, fmt.Errorf("production update URL must use HTTPS")
		}
		config.Generic = &generation.GenericUpdateConfig{URL: feedURL, ChannelPath: strings.TrimSpace(value.GetGeneric().GetChannelPath())}
	}
	if provider == "generic" && config.Generic == nil {
		return nil, fmt.Errorf("generic update provider requires update_config.generic.url")
	}
	if provider == "github" && value.Github != nil {
		config.GitHub = &generation.GitHubUpdateConfig{Owner: value.GetGithub().GetOwner(), Repo: value.GetGithub().GetRepo(), Private: value.GetGithub().GetPrivate()}
	}
	return config, nil
}

func statusToProto(status *Status) *pipelinev1.PipelineStatus {
	result := &pipelinev1.PipelineStatus{
		PipelineId:      status.PipelineID,
		ScenarioName:    status.ScenarioName,
		Status:          stageStatusToProto(string(status.Status)),
		ProgressPercent: int32(status.ProgressPercent),
		Config:          configToProto(status.Config),
		StartedAt:       unixTimestamp(status.StartedAt),
		FinalArtifacts:  status.FinalArtifacts,
		Stages:          make(map[string]*pipelinev1.StageResult, len(status.Stages)),
	}
	if status.CurrentStage != "" {
		stage := stageNameToProto(status.CurrentStage)
		result.CurrentStage = &stage
	}
	if status.ProgressMessage != "" {
		result.ProgressMessage = stringPtr(status.ProgressMessage)
	}
	if status.CurrentState != "" {
		result.CurrentState = stringPtr(string(status.CurrentState))
	}
	if status.CompletedAt != 0 {
		result.CompletedAt = unixTimestamp(status.CompletedAt)
	}
	if status.Error != "" {
		result.Error = stringPtr(status.Error)
	}
	if status.StoppedAfterStage != "" {
		stage := stageNameToProto(status.StoppedAfterStage)
		result.StoppedAfterStage = &stage
	}
	if status.ParentPipelineID != "" {
		result.ParentPipelineId = stringPtr(status.ParentPipelineID)
	}
	if status.IdempotencyKey != "" {
		result.IdempotencyKey = stringPtr(status.IdempotencyKey)
	}
	for _, stage := range status.StageOrder {
		result.StageOrder = append(result.StageOrder, stageNameToProto(stage))
	}
	for name, stage := range status.Stages {
		if stage == nil {
			continue
		}
		result.Stages[name] = stageResultToProto(stage)
	}
	return result
}

func stageResultToProto(value *StageResult) *pipelinev1.StageResult {
	result := &pipelinev1.StageResult{
		Stage:     stageNameToProto(value.Stage),
		Status:    stageStatusToProto(value.Status),
		StartedAt: unixTimestamp(value.StartedAt),
		Logs:      append([]string(nil), value.Logs...),
	}
	if value.CompletedAt != 0 {
		result.CompletedAt = unixTimestamp(value.CompletedAt)
	}
	if value.Error != "" {
		result.Error = stringPtr(value.Error)
	}
	if details := stageDetailsToProto(value.Details); details != nil {
		result.Details = details
	}
	return result
}

func stageDetailsToProto(value any) *pipelinev1.StageDetails {
	switch details := value.(type) {
	case *ResourceDeploymentPlan:
		return &pipelinev1.StageDetails{Kind: &pipelinev1.StageDetails_ResolveDeployment{ResolveDeployment: resourceDeploymentPlanToProto(details)}}
	case *bundle.PackageResult:
		return &pipelinev1.StageDetails{Kind: &pipelinev1.StageDetails_Bundle{Bundle: bundleStageDetailsToProto(details)}}
	case *preflight.Response:
		return &pipelinev1.StageDetails{Kind: &pipelinev1.StageDetails_Preflight{Preflight: preflight.ResponseToProto(details)}}
	case *generation.GenerateResponse:
		return &pipelinev1.StageDetails{Kind: &pipelinev1.StageDetails_Generate{Generate: generateResponseToProto(details)}}
	case *build.Status:
		return &pipelinev1.StageDetails{Kind: &pipelinev1.StageDetails_Build{Build: build.StatusToProto(details)}}
	case *smoketest.Status:
		return &pipelinev1.StageDetails{Kind: &pipelinev1.StageDetails_SmokeTest{SmokeTest: smoketest.StatusToProto(details)}}
	case *DeployResult:
		return &pipelinev1.StageDetails{Kind: &pipelinev1.StageDetails_Deploy{Deploy: deployStageDetailsToProto(details)}}
	default:
		return nil
	}
}

func resourceDeploymentPlanToProto(value *ResourceDeploymentPlan) *pipelinev1.ResourceDeploymentPlan {
	if value == nil {
		return nil
	}
	result := &pipelinev1.ResourceDeploymentPlan{SchemaVersion: value.SchemaVersion, ArtifactTrustMode: string(value.ArtifactTrustMode), Promotable: value.Promotable}
	for _, resource := range value.Resources {
		item := &pipelinev1.ResourceDeploymentPlanItem{
			RequestedResource: resource.RequestedResource,
			Resource:          resource.Resource,
			Os:                resource.OS,
			Architecture:      resource.Architecture,
			Mode:              resource.Mode,
			Support:           resource.Support,
			Privilege:         resource.Privilege,
			Bundling:          resource.Bundling,
			Eligibility:       resource.Eligibility,
			EligibilityReason: resource.EligibilityReason,
			Requires:          append([]string(nil), resource.Requires...),
			Limitations:       append([]string(nil), resource.Limitations...),
			Evidence:          append([]string(nil), resource.Evidence...),
			Artifact:          optionalString(resource.Artifact),
		}
		if resource.SelectedFallback != nil {
			item.SelectedFallback = &pipelinev1.ResourceDeploymentFallback{Resource: resource.SelectedFallback.Resource, Reason: resource.SelectedFallback.Reason}
		}
		for _, file := range resource.Files {
			item.Files = append(item.Files, &pipelinev1.ResourceDeploymentArtifact{Name: file.Name, Sha256: file.SHA256})
		}
		if resource.Service != nil {
			service := resource.Service
			item.Service = &pipelinev1.ResourceDeploymentService{
				ProviderPolicy: &pipelinev1.ResourceProviderPolicy{
					DefaultMode:                string(service.ProviderPolicy.DefaultMode),
					AllowedModes:               stringSlice(service.ProviderPolicy.AllowedModes),
					SharedReuseRequiresConsent: service.ProviderPolicy.SharedReuseRequiresConsent,
					ExternalManagement:         service.ProviderPolicy.ExternalManagement,
					ExternalAccessCapabilities: stringSlice(service.ProviderPolicy.ExternalAccessCapabilities),
					TargetDefaults:             map[string]string{},
				},
				Artifact:    service.Artifact,
				Layout:      service.Layout,
				EntryPath:   optionalString(service.EntryPath),
				Version:     service.Version,
				Sha256:      service.SHA256,
				Arguments:   append([]string(nil), service.Arguments...),
				Environment: copyStringMap(service.Environment),
			}
			for target, mode := range service.ProviderPolicy.TargetDefaults {
				item.Service.ProviderPolicy.TargetDefaults[string(target)] = string(mode)
			}
			if service.Config != nil {
				item.Service.Config = &pipelinev1.ResourceDeploymentServiceConfig{Path: service.Config.Path, Content: service.Config.Content}
			}
			for _, port := range service.Ports {
				item.Service.Ports = append(item.Service.Ports, &pipelinev1.ResourceDeploymentServicePort{Name: port.Name, Host: int32(port.Host)})
			}
			for _, check := range service.HealthChecks {
				expected := make([]int32, 0, len(check.ExpectedStatus))
				for _, status := range check.ExpectedStatus {
					expected = append(expected, int32(status))
				}
				item.Service.HealthChecks = append(item.Service.HealthChecks, &pipelinev1.ResourceDeploymentHealthCheck{Type: check.Type, Target: check.Target, ExpectedStatus: expected, TimeoutSeconds: int32(check.TimeoutSeconds)})
			}
			for _, file := range service.Files {
				item.Service.Files = append(item.Service.Files, &pipelinev1.ResourceDeploymentArtifact{Name: file.Name, Sha256: file.SHA256})
			}
		}
		result.Resources = append(result.Resources, item)
	}
	for _, requirement := range value.HostRequirements {
		result.HostRequirements = append(result.HostRequirements, &pipelinev1.HostRequirementPlanItem{
			Name:         requirement.Name,
			Kind:         requirement.Kind,
			Os:           requirement.OS,
			Architecture: requirement.Architecture,
			Privilege:    requirement.Privilege,
			Bundling:     requirement.Bundling,
			Required:     requirement.Required,
			Verdict:      requirement.Verdict,
			Reason:       requirement.Reason,
			Artifact:     optionalString(requirement.Artifact),
			Provenance:   append([]string(nil), requirement.Provenance...),
		})
	}
	return result
}

func bundleStageDetailsToProto(value *bundle.PackageResult) *pipelinev1.BundleStageDetails {
	if value == nil {
		return nil
	}
	result := &pipelinev1.BundleStageDetails{BundleDir: value.BundleDir, ManifestPath: value.ManifestPath, RuntimeBinaries: copyStringMap(value.RuntimeBinaries), CopiedArtifacts: append([]string(nil), value.CopiedArtifacts...), TotalSizeBytes: value.TotalSizeBytes, TotalSizeHuman: value.TotalSizeHuman}
	if value.SizeWarning != nil {
		result.SizeWarning = &pipelinev1.BundleSizeWarning{Level: value.SizeWarning.Level, Message: value.SizeWarning.Message, TotalBytes: value.SizeWarning.TotalBytes, TotalHuman: value.SizeWarning.TotalHuman}
		for _, file := range value.SizeWarning.LargeFiles {
			result.SizeWarning.LargeFiles = append(result.SizeWarning.LargeFiles, &pipelinev1.BundleLargeFile{Path: file.Path, SizeBytes: file.SizeBytes, SizeHuman: file.SizeHuman})
		}
	}
	return result
}

func generateResponseToProto(value *generation.GenerateResponse) *pipelinev1.GenerateResponse {
	if value == nil {
		return nil
	}
	result := &pipelinev1.GenerateResponse{PipelineId: value.PipelineID, Status: value.Status, ScenarioName: value.ScenarioName, DesktopPath: optionalString(value.DesktopPath), InstallInstructions: optionalString(value.InstallInstructions), TestCommand: optionalString(value.TestCommand)}
	if metadata := value.DetectedMetadata; metadata != nil {
		result.DetectedMetadata = &sharedv1.ScenarioMetadata{Name: metadata.Name, DisplayName: optionalString(metadata.DisplayName), Description: optionalString(metadata.Description), Version: optionalString(metadata.Version), Author: optionalString(metadata.Author), License: optionalString(metadata.License), AppId: optionalString(metadata.AppID), HasUi: metadata.HasUI, UiDistPath: optionalString(metadata.UIDistPath), ScenarioPath: metadata.ScenarioPath, Category: optionalString(metadata.Category), Tags: append([]string(nil), metadata.Tags...), ServiceJsonPath: optionalString(metadata.ServiceJSONPath), PackageJsonPath: optionalString(metadata.PackageJSONPath)}
	}
	return result
}

func deployStageDetailsToProto(value *DeployResult) *pipelinev1.DeployStageDetails {
	if value == nil {
		return nil
	}
	result := &pipelinev1.DeployStageDetails{UpdateUrl: optionalString(value.UpdateURL)}
	for _, artifact := range value.Artifacts {
		result.Artifacts = append(result.Artifacts, &pipelinev1.DeployArtifactResult{ArtifactId: artifact.ArtifactID, Platform: platformToProto(artifact.Platform), Sha512: artifact.SHA512, DestinationObject: artifact.DestinationObject, TargetId: artifact.Platform, CustodyObjectId: artifact.CustodyObjectID})
	}
	return result
}

func optionalString(value string) *string {
	if value == "" {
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

func stringSlice[T ~string](value []T) []string {
	result := make([]string, 0, len(value))
	for _, item := range value {
		result = append(result, string(item))
	}
	return result
}

func configToProto(config *PipelineConfig) *pipelinev1.PipelineConfig {
	if config == nil {
		return nil
	}
	result := &pipelinev1.PipelineConfig{ScenarioName: config.ScenarioName, StrategyId: config.StrategyID, Platforms: platformsToProto(config.Platforms), DeploymentMode: deploymentModeToProto(config.DeploymentMode), Framework: frameworkToProto(config.Framework), TemplateType: templateTypeToProto(config.TemplateType), PreflightSecrets: config.PreflightSecrets, Stages: stagesToProto(config.Stages)}
	if ext := config.NativeExtension; ext != nil {
		result.NativeExtension = &domainv1.NativeExtension{Version: ext.Version, Module: ext.Module, Permissions: ext.Permissions, Platforms: ext.Platforms, ActivationShortcut: ext.ActivationShortcut}
		for _, provider := range ext.HelperProviders {
			result.NativeExtension.HelperProviders = append(result.NativeExtension.HelperProviders, &domainv1.HelperProvider{Owner: provider.Owner, Capability: provider.Capability})
		}
	}
	applyOptionalProtoConfig(result, config)
	return result
}

func applyOptionalProtoConfig(result *pipelinev1.PipelineConfig, config *PipelineConfig) {
	if config.JourneyID != "" {
		result.JourneyId = config.JourneyID
	}
	if config.SkipPreflight {
		result.SkipPreflight = boolPtr(true)
	}
	if config.SkipSmokeTest {
		result.SkipSmokeTest = boolPtr(true)
	}
	if config.StopOnFailure != nil {
		result.StopOnFailure = boolPtr(*config.StopOnFailure)
	}
	if config.WebhookURL != "" {
		result.WebhookUrl = stringPtr(config.WebhookURL)
	}
	if config.ProxyURL != "" {
		result.ProxyUrl = stringPtr(config.ProxyURL)
	}
	if config.BundleManifestPath != "" {
		result.BundleManifestPath = stringPtr(config.BundleManifestPath)
	}
	applyOptionalProtoExecutionConfig(result, config)
}

func applyOptionalProtoExecutionConfig(result *pipelinev1.PipelineConfig, config *PipelineConfig) {
	if len(config.RendererToolProfiles) > 0 {
		result.RendererToolProfiles = append([]string(nil), config.RendererToolProfiles...)
	}
	if len(config.Platforms) > 0 {
		result.PlatformTargets = append([]string(nil), config.Platforms...)
	}
	if len(config.ExpectedArtifactDigests) > 0 {
		result.ExpectedArtifactDigests = copyStringMap(config.ExpectedArtifactDigests)
	}
	if config.ArtifactManifestDigest != "" {
		result.ArtifactManifestDigest = config.ArtifactManifestDigest
	}
	if deploy := config.DeployConfig; deploy != nil {
		result.Deploy = &pipelinev1.DeployConfig{
			AppimageSignatures: appImageSignaturesToProto(deploy.AppImageSignatures),
			TargetName:         deploy.TargetName, ScenarioName: deploy.ScenarioName, RemoteProfile: deploy.RemoteProfile,
			AppKey: deploy.AppKey, UpdateUrl: deploy.UpdateURL, ReleaseId: deploy.ReleaseID, Channel: deploy.Channel,
			CandidateId: deploy.CandidateID, DestinationRevisionId: deploy.DestinationRevisionID, AuthorizationEpoch: deploy.AuthorizationEpoch, ReadinessReviewKey: deploy.ReadinessReviewKey,
			DeploymentManagerProfileId: deploy.DeploymentManagerProfileID, GateTimeout: deploy.GateTimeout, GatePollInterval: deploy.GatePollInterval,
			CandidateQualification: candidateQualificationToProto(deploy.CandidateQualification),
		}
	}
	if config.ResourceArtifactRoot != "" {
		result.ResourceArtifactRoot = stringPtr(config.ResourceArtifactRoot)
	}
	if config.ToolArtifactRoot != "" {
		result.ToolArtifactRoot = stringPtr(config.ToolArtifactRoot)
	}
	if config.ArtifactTrustMode != "" {
		result.ArtifactTrustMode = stringPtr(string(config.ArtifactTrustMode))
	}
	if config.LocationMode != "" {
		result.LocationMode = stringPtr(config.LocationMode)
	}
	if config.Clean {
		result.Clean = boolPtr(true)
	}
	if config.Sign != nil {
		result.Sign = boolPtr(*config.Sign)
	}
	if config.Publish {
		result.Publish = boolPtr(true)
	}
	if config.Version != "" {
		result.Version = stringPtr(config.Version)
	}
	if config.PreflightTimeoutSeconds != 0 {
		timeout := int32(config.PreflightTimeoutSeconds)
		result.PreflightTimeoutSeconds = &timeout
	}
	if config.StopAfterStage != "" {
		stage := stageNameToProto(config.StopAfterStage)
		result.StopAfterStage = &stage
	}
	if config.ResumeFromStage != "" {
		stage := stageNameToProto(config.ResumeFromStage)
		result.ResumeFromStage = &stage
	}
	if config.ParentPipelineID != "" {
		result.ParentPipelineId = stringPtr(config.ParentPipelineID)
	}
	if config.IdempotencyKey != "" {
		result.IdempotencyKey = stringPtr(config.IdempotencyKey)
	}
	if config.UpdateConfig != nil {
		result.UpdateConfig = updateConfigToProto(config.UpdateConfig)
	}
}

func candidateQualificationToProto(value *CandidateQualificationBinding) *pipelinev1.CandidateQualificationBinding {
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

func updateConfigToProto(value *generation.UpdateConfig) *sharedv1.UpdateConfig {
	if value == nil {
		return nil
	}
	result := &sharedv1.UpdateConfig{}
	if value.Channel != "" {
		result.Channel = stringPtr(value.Channel)
	}
	if value.Provider != "" {
		result.Provider = stringPtr(value.Provider)
	}
	if value.AutoCheck {
		result.AutoCheck = boolPtr(true)
	}
	if value.Generic != nil {
		result.Generic = &sharedv1.GenericUpdateConfig{Url: value.Generic.URL}
		if value.Generic.ChannelPath != "" {
			result.Generic.ChannelPath = stringPtr(value.Generic.ChannelPath)
		}
	}
	if value.GitHub != nil {
		result.Github = &sharedv1.GitHubUpdateConfig{Owner: value.GitHub.Owner, Repo: value.GitHub.Repo}
		if value.GitHub.Private {
			result.Github.Private = boolPtr(true)
		}
	}
	return result
}

func platformToProto(value string) sharedv1.Platform {
	// Internal pipeline state carries canonical OS/architecture values such as
	// linux-amd64, while the wire enum intentionally carries only the OS. Keep
	// the conversion lossless for the supported OS axis instead of returning
	// PLATFORM_UNSPECIFIED in status and artifact projections.
	normalized := strings.ToLower(strings.TrimSpace(value))
	if base, _, ok := strings.Cut(normalized, "-"); ok {
		normalized = base
	}
	switch normalized {
	case "win", "windows":
		return sharedv1.Platform_PLATFORM_WIN
	case "mac", "darwin", "macos":
		return sharedv1.Platform_PLATFORM_MAC
	case "linux":
		return sharedv1.Platform_PLATFORM_LINUX
	default:
		return sharedv1.Platform_PLATFORM_UNSPECIFIED
	}
}

func platformFromProto(value sharedv1.Platform) string {
	switch value {
	case sharedv1.Platform_PLATFORM_WIN:
		return "win"
	case sharedv1.Platform_PLATFORM_MAC:
		return "mac"
	case sharedv1.Platform_PLATFORM_LINUX:
		return "linux"
	default:
		return ""
	}
}

func platformsToProto(values []string) []sharedv1.Platform {
	result := make([]sharedv1.Platform, 0, len(values))
	for _, value := range values {
		result = append(result, platformToProto(value))
	}
	return result
}

func platformsFromProto(values []sharedv1.Platform) []string {
	result := make([]string, 0, len(values))
	for _, value := range values {
		if platform := platformFromProto(value); platform != "" {
			result = append(result, platform)
		}
	}
	return result
}

func stageNameToProto(value string) sharedv1.StageName {
	switch value {
	case StageResolveDeployment:
		return sharedv1.StageName_STAGE_NAME_RESOLVE_DEPLOYMENT
	case StageBundle:
		return sharedv1.StageName_STAGE_NAME_BUNDLE
	case StagePreflight:
		return sharedv1.StageName_STAGE_NAME_PREFLIGHT
	case StageGenerate:
		return sharedv1.StageName_STAGE_NAME_GENERATE
	case StageBuild:
		return sharedv1.StageName_STAGE_NAME_BUILD
	case StageSmokeTest:
		return sharedv1.StageName_STAGE_NAME_SMOKE_TEST
	case StageDeploy:
		return sharedv1.StageName_STAGE_NAME_DEPLOY
	default:
		return sharedv1.StageName_STAGE_NAME_UNSPECIFIED
	}
}

func stageNameFromProto(value sharedv1.StageName) string {
	switch value {
	case sharedv1.StageName_STAGE_NAME_RESOLVE_DEPLOYMENT:
		return StageResolveDeployment
	case sharedv1.StageName_STAGE_NAME_BUNDLE:
		return StageBundle
	case sharedv1.StageName_STAGE_NAME_PREFLIGHT:
		return StagePreflight
	case sharedv1.StageName_STAGE_NAME_GENERATE:
		return StageGenerate
	case sharedv1.StageName_STAGE_NAME_BUILD:
		return StageBuild
	case sharedv1.StageName_STAGE_NAME_SMOKE_TEST:
		return StageSmokeTest
	case sharedv1.StageName_STAGE_NAME_DEPLOY:
		return StageDeploy
	default:
		return ""
	}
}

func stagesToProto(values []string) []sharedv1.StageName {
	result := make([]sharedv1.StageName, 0, len(values))
	for _, value := range values {
		result = append(result, stageNameToProto(value))
	}
	return result
}

func stagesFromProto(values []sharedv1.StageName) []string {
	result := make([]string, 0, len(values))
	for _, value := range values {
		if stage := stageNameFromProto(value); stage != "" {
			result = append(result, stage)
		}
	}
	return result
}

func stageStatusToProto(value string) sharedv1.StageStatus {
	switch value {
	case StatusIdle:
		return sharedv1.StageStatus_STAGE_STATUS_IDLE
	case StatusPending:
		return sharedv1.StageStatus_STAGE_STATUS_PENDING
	case StatusRunning:
		return sharedv1.StageStatus_STAGE_STATUS_RUNNING
	case StatusCompleted:
		return sharedv1.StageStatus_STAGE_STATUS_COMPLETED
	case StatusFailed:
		return sharedv1.StageStatus_STAGE_STATUS_FAILED
	case StatusSkipped:
		return sharedv1.StageStatus_STAGE_STATUS_SKIPPED
	case StatusCancelled:
		return sharedv1.StageStatus_STAGE_STATUS_CANCELLED
	default:
		return sharedv1.StageStatus_STAGE_STATUS_UNSPECIFIED
	}
}

func deploymentModeToProto(value string) sharedv1.DeploymentMode {
	if value == DeploymentModeProxy {
		return sharedv1.DeploymentMode_DEPLOYMENT_MODE_PROXY
	}
	return sharedv1.DeploymentMode_DEPLOYMENT_MODE_BUNDLED
}

func deploymentModeFromProto(value sharedv1.DeploymentMode) string {
	if value == sharedv1.DeploymentMode_DEPLOYMENT_MODE_PROXY {
		return DeploymentModeProxy
	}
	return DeploymentModeBundled
}
func frameworkToProto(_ string) sharedv1.Framework { return sharedv1.Framework_FRAMEWORK_ELECTRON }
func frameworkFromProto(value sharedv1.Framework) string {
	if value == sharedv1.Framework_FRAMEWORK_UNSPECIFIED || value == sharedv1.Framework_FRAMEWORK_ELECTRON {
		return FrameworkElectron
	}
	return ""
}

func templateTypeToProto(value string) sharedv1.TemplateType {
	switch value {
	case "advanced":
		return sharedv1.TemplateType_TEMPLATE_TYPE_ADVANCED
	case "multi-window":
		return sharedv1.TemplateType_TEMPLATE_TYPE_MULTI_WINDOW
	case "kiosk":
		return sharedv1.TemplateType_TEMPLATE_TYPE_KIOSK
	default:
		return sharedv1.TemplateType_TEMPLATE_TYPE_BASIC
	}
}

func templateTypeFromProto(value sharedv1.TemplateType) string {
	switch value {
	case sharedv1.TemplateType_TEMPLATE_TYPE_ADVANCED:
		return "advanced"
	case sharedv1.TemplateType_TEMPLATE_TYPE_MULTI_WINDOW:
		return "multi-window"
	case sharedv1.TemplateType_TEMPLATE_TYPE_KIOSK:
		return "kiosk"
	default:
		return "basic"
	}
}

func unixTimestamp(value int64) *timestamppb.Timestamp {
	if value == 0 {
		return nil
	}
	return timestamppb.New(time.Unix(value, 0))
}
func boolPtr(value bool) *bool       { return &value }
func stringPtr(value string) *string { return &value }

func appImageSignaturesFromProto(values map[string]*pipelinev1.AppImageSignatureIdentity) map[string]deploy.AppImageSignatureIdentity {
	if len(values) == 0 {
		return nil
	}
	result := make(map[string]deploy.AppImageSignatureIdentity, len(values))
	for target, value := range values {
		result[target] = deploy.AppImageSignatureIdentity{Digest: value.GetDigest(), SignerRef: value.GetSignerRef()}
	}
	return result
}

func appImageSignaturesToProto(values map[string]deploy.AppImageSignatureIdentity) map[string]*pipelinev1.AppImageSignatureIdentity {
	if len(values) == 0 {
		return nil
	}
	result := make(map[string]*pipelinev1.AppImageSignatureIdentity, len(values))
	for target, value := range values {
		result[target] = &pipelinev1.AppImageSignatureIdentity{Digest: value.Digest, SignerRef: value.SignerRef}
	}
	return result
}
