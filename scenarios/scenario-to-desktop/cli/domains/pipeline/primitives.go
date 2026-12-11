package pipeline

import (
	"context"
	"fmt"
	"io"
	"net/url"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"

	"connectrpc.com/connect"
	"github.com/vrooli/cli-core/cliapp"
	domainv1 "github.com/vrooli/vrooli/packages/proto/gen/go/scenario-to-desktop/v1/domain"
	pipelinev1 "github.com/vrooli/vrooli/packages/proto/gen/go/scenario-to-desktop/v1/pipeline"
	sharedv1 "github.com/vrooli/vrooli/packages/proto/gen/go/scenario-to-desktop/v1/shared"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/types/known/structpb"
	"google.golang.org/protobuf/types/known/timestamppb"
)

func (c *Commands) runPrimitive() cliapp.PrimitiveHandler {
	return cliapp.ProtoMutation(func(ctx cliapp.OperationContext) (*pipelinev1.PipelineRunResponse, error) {
		config, err := pipelineConfigFromContext(ctx)
		if err != nil {
			return nil, err
		}
		response, err := c.rpc.Run(context.Background(), connect.NewRequest(&pipelinev1.PipelineRunRequest{Config: config}))
		if err != nil {
			return nil, cliapp.WrapAPIError("run pipeline", err, nil)
		}
		return response.Msg, nil
	}, pipelineRunReport)
}

func (c *Commands) startPrimitive() cliapp.PrimitiveHandler {
	return cliapp.ProtoMutation(func(ctx cliapp.OperationContext) (*pipelinev1.StartActivePipelineResponse, error) {
		config, err := pipelineConfigFromContext(ctx)
		if err != nil {
			return nil, err
		}
		response, err := c.rpc.StartActive(context.Background(), connect.NewRequest(&pipelinev1.StartActivePipelineRequest{ScenarioName: strings.TrimSpace(ctx.Positional("scenario")), ConfigOverrides: config}))
		if err != nil {
			return nil, cliapp.WrapAPIError("start active pipeline", err, nil)
		}
		return response.Msg, nil
	}, func(_ cliapp.OperationContext, response *pipelinev1.StartActivePipelineResponse) cliapp.MutationReport {
		return cliapp.MutationReport{Result: []string{"Pipeline started: " + response.GetPipeline().GetPipelineId()}, NextCommand: []string{"scenario-to-desktop pipeline status " + response.GetPipeline().GetPipelineId()}}
	})
}

func pipelineRunReport(_ cliapp.OperationContext, response *pipelinev1.PipelineRunResponse) cliapp.MutationReport {
	return cliapp.MutationReport{Result: []string{"Pipeline started: " + response.GetPipelineId()}, NextCommand: []string{"scenario-to-desktop pipeline status " + response.GetPipelineId()}}
}

func (c *Commands) statusPrimitive() cliapp.PrimitiveHandler {
	return c.statusCall("get pipeline status", c.rpc.Get)
}

func (c *Commands) logsPrimitive() cliapp.PrimitiveHandler {
	return cliapp.ProtoList(func(ctx cliapp.OperationContext) (*pipelinev1.PipelineStatus, error) {
		response, err := c.rpc.Get(context.Background(), connect.NewRequest(&pipelinev1.PipelineGetRequest{PipelineId: strings.TrimSpace(ctx.Positional("pipeline-id"))}))
		if err != nil {
			return nil, cliapp.WrapAPIError("get pipeline diagnostics", err, nil)
		}
		return response.Msg, nil
	}, pipelineDiagnosticsReport)
}

func (c *Commands) waitPrimitive() cliapp.PrimitiveHandler {
	return cliapp.ProtoList(func(ctx cliapp.OperationContext) (*pipelinev1.PipelineStatus, error) {
		seconds, err := positiveInt32(ctx.Flag("timeout"), "timeout")
		if err != nil {
			return nil, err
		}
		response, err := c.rpc.Wait(context.Background(), connect.NewRequest(&pipelinev1.PipelineWaitRequest{PipelineId: strings.TrimSpace(ctx.Positional("pipeline-id")), TimeoutSeconds: seconds}))
		if err != nil {
			// Some older Connect servers close the unary response after persisting
			// the terminal state. Recover the durable state once so the operator
			// loop remains usable across a lifecycle restart.
			if latest, recovered := c.recoverTerminalWait(strings.TrimSpace(ctx.Positional("pipeline-id")), err); recovered {
				return latest, nil
			}
			return nil, cliapp.WrapAPIError("wait for pipeline", err, nil)
		}
		return response.Msg, nil
	}, pipelineStatusReport)
}

func (c *Commands) recoverTerminalWait(id string, waitErr error) (*pipelinev1.PipelineStatus, bool) {
	if !strings.Contains(waitErr.Error(), "unexpected EOF") {
		return nil, false
	}
	latest, getErr := c.rpc.Get(context.Background(), connect.NewRequest(&pipelinev1.PipelineGetRequest{PipelineId: id}))
	if getErr != nil || latest == nil || latest.Msg == nil {
		return nil, false
	}
	status := latest.Msg.GetStatus()
	if status == sharedv1.StageStatus_STAGE_STATUS_RUNNING || status == sharedv1.StageStatus_STAGE_STATUS_UNSPECIFIED {
		return nil, false
	}
	return latest.Msg, true
}

func (c *Commands) gatePrimitive() cliapp.PrimitiveHandler {
	return cliapp.ProtoList(func(ctx cliapp.OperationContext) (*structpb.Struct, error) {
		id := strings.TrimSpace(ctx.Positional("pipeline-id"))
		status, err := c.rpc.GetReleaseGate(context.Background(), connect.NewRequest(&pipelinev1.PipelineGetRequest{PipelineId: id}))
		if err != nil {
			return nil, cliapp.WrapAPIError("get release gate", err, nil)
		}
		if c.http == nil {
			return &structpb.Struct{Fields: map[string]*structpb.Value{"gates": structpb.NewListValue(&structpb.ListValue{})}}, nil
		}
		path := strings.TrimRight(c.apiPrefix, "/") + "/captures/" + url.PathEscape(status.Msg.GetScenarioName()) + "/manifest"
		raw, err := c.http.DoWithContext(context.Background(), "GET", path, url.Values{"pipeline": []string{id}}, nil)
		if err != nil {
			return nil, cliapp.WrapAPIError("retrieve release-gate manifest", err, nil)
		}
		value := &structpb.Struct{}
		if err := protojson.Unmarshal(raw, value); err != nil {
			return nil, fmt.Errorf("decode release-gate manifest: %w", err)
		}
		return value, nil
	}, func(_ cliapp.OperationContext, value *structpb.Struct) cliapp.ListReport {
		gates, _ := value.AsMap()["gates"].([]any)
		results := make([]string, 0, len(gates))
		for _, item := range gates {
			gate, _ := item.(map[string]any)
			results = append(results, fmt.Sprintf("%s: %s — %s", gate["name"], gate["disposition"], gate["reason"]))
		}
		if len(results) == 0 {
			results = []string{"No evidence gates recorded"}
		}
		return cliapp.ListReport{Summary: []string{"Evidence release gates"}, ResultsHeading: "Gates", Results: results, ListShaped: true, ResultCount: len(results)}
	})
}

func (c *Commands) statusCall(operation string, call func(context.Context, *connect.Request[pipelinev1.PipelineGetRequest]) (*connect.Response[pipelinev1.PipelineStatus], error)) cliapp.PrimitiveHandler {
	return cliapp.ProtoList(func(ctx cliapp.OperationContext) (*pipelinev1.PipelineStatus, error) {
		response, err := call(context.Background(), connect.NewRequest(&pipelinev1.PipelineGetRequest{PipelineId: strings.TrimSpace(ctx.Positional("pipeline-id"))}))
		if err != nil {
			return nil, cliapp.WrapAPIError(operation, err, nil)
		}
		return response.Msg, nil
	}, pipelineStatusReport)
}

func pipelineStatusReport(_ cliapp.OperationContext, response *pipelinev1.PipelineStatus) cliapp.ListReport {
	stage := response.GetCurrentStage().String()
	if response.GetCurrentStage() == sharedv1.StageName_STAGE_NAME_UNSPECIFIED {
		if response.GetStoppedAfterStage() != sharedv1.StageName_STAGE_NAME_UNSPECIFIED {
			stage = "stopped after " + response.GetStoppedAfterStage().String()
		} else if len(response.GetStageOrder()) > 0 {
			stage = "stage unspecified (last configured stage: " + response.GetStageOrder()[len(response.GetStageOrder())-1].String() + ")"
		} else {
			stage = "stage unspecified"
		}
	}
	results := []string{fmt.Sprintf("Scenario: %s", response.GetScenarioName()), "Stage: " + stage}
	if response.GetProgressMessage() != "" {
		results = append(results, "Progress: "+response.GetProgressMessage())
	}
	if response.GetCurrentState() != "" {
		results = append(results, "State: "+response.GetCurrentState())
	}
	if response.GetError() != "" {
		results = append(results, "Pipeline error: "+strings.Split(response.GetError(), "\n")[0])
	}
	for _, name := range response.GetStageOrder() {
		result := response.GetStages()[stageMapKey(name)]
		if result == nil {
			results = append(results, fmt.Sprintf("%s: not started", name))
			continue
		}
		line := fmt.Sprintf("%s: %s", name, result.GetStatus())
		if result.GetError() != "" {
			line += " error=" + strings.Split(result.GetError(), "\n")[0]
		}
		results = append(results, line)
	}
	for name, result := range response.GetStages() {
		if result == nil || slices.ContainsFunc(response.GetStageOrder(), func(stage sharedv1.StageName) bool { return stageMapKey(stage) == name }) {
			continue
		}
		line := fmt.Sprintf("%s: %s", name, result.GetStatus())
		if result.GetError() != "" {
			line += " error=" + strings.Split(result.GetError(), "\n")[0]
		}
		results = append(results, line)
	}
	if len(results) > 2 {
		slices.Sort(results[2:])
	}
	return cliapp.ListReport{Summary: []string{fmt.Sprintf("Pipeline %s is %s (%d%%)", response.GetPipelineId(), response.GetStatus().String(), response.GetProgressPercent())}, Results: results, ListShaped: true, ResultCount: len(results)}
}

const maxPipelineDiagnosticRunes = 3000

// pipelineDiagnosticsReport exposes only the owner's retained StageResult.Error
// values. It deliberately omits raw build logs/details, which may contain local
// paths or untrusted tool output; StageResult.Error is redacted at the owner.
func pipelineDiagnosticsReport(ctx cliapp.OperationContext, response *pipelinev1.PipelineStatus) cliapp.ListReport {
	selectedStage := ""
	if ctx != nil {
		selectedStage = strings.ToLower(strings.TrimSpace(ctx.Flag("stage")))
	}
	if selectedStage == "smoketest" {
		selectedStage = "smoke-test"
	}
	results := make([]string, 0, len(response.GetStages()))
	stageNames := append([]sharedv1.StageName(nil), response.GetStageOrder()...)
	if len(stageNames) == 0 {
		for key := range response.GetStages() {
			stageNames = append(stageNames, stageNameFromMapKey(key))
		}
		slices.SortFunc(stageNames, func(a, b sharedv1.StageName) int { return strings.Compare(a.String(), b.String()) })
	}
	seen := make(map[string]bool, len(stageNames))
	for _, stageName := range stageNames {
		key := stageMapKey(stageName)
		seen[key] = true
		if selectedStage != "" && selectedStage != key {
			continue
		}
		stage := response.GetStages()[key]
		if stage == nil || strings.TrimSpace(stage.GetError()) == "" {
			continue
		}
		results = append(results, fmt.Sprintf("%s (%s):\n%s", key, stage.GetStatus(), truncatePipelineDiagnostic(stage.GetError())))
	}
	for key, stage := range response.GetStages() {
		if seen[key] || selectedStage != "" && selectedStage != key || stage == nil || strings.TrimSpace(stage.GetError()) == "" {
			continue
		}
		results = append(results, fmt.Sprintf("%s (%s):\n%s", key, stage.GetStatus(), truncatePipelineDiagnostic(stage.GetError())))
	}
	slices.Sort(results)
	if len(results) == 0 {
		results = []string{"No retained stage error diagnostics for this pipeline selection"}
	}
	return cliapp.ListReport{
		Summary:        []string{fmt.Sprintf("Retained errors for pipeline %s (%s)", response.GetPipelineId(), response.GetScenarioName())},
		ResultsHeading: "Stage errors",
		Results:        results,
		ListShaped:     true,
		ResultCount:    len(results),
	}
}

func truncatePipelineDiagnostic(value string) string {
	value = strings.TrimSpace(value)
	runes := []rune(value)
	if len(runes) <= maxPipelineDiagnosticRunes {
		return value
	}
	return string(runes[:maxPipelineDiagnosticRunes]) + "\n[diagnostic truncated]"
}

func stageNameFromMapKey(key string) sharedv1.StageName {
	switch strings.ToLower(strings.TrimSpace(key)) {
	case "bundle":
		return sharedv1.StageName_STAGE_NAME_BUNDLE
	case "preflight":
		return sharedv1.StageName_STAGE_NAME_PREFLIGHT
	case "generate":
		return sharedv1.StageName_STAGE_NAME_GENERATE
	case "build":
		return sharedv1.StageName_STAGE_NAME_BUILD
	case "smoketest", "smoke-test":
		return sharedv1.StageName_STAGE_NAME_SMOKE_TEST
	case "deploy":
		return sharedv1.StageName_STAGE_NAME_DEPLOY
	default:
		return sharedv1.StageName_STAGE_NAME_UNSPECIFIED
	}
}

func stageMapKey(name sharedv1.StageName) string {
	return strings.ReplaceAll(strings.ToLower(strings.TrimPrefix(name.String(), "STAGE_NAME_")), "_", "-")
}

func (c *Commands) resumePrimitive() cliapp.PrimitiveHandler {
	return cliapp.ProtoMutation(func(ctx cliapp.OperationContext) (*pipelinev1.PipelineResumeResponse, error) {
		response, err := c.rpc.Resume(context.Background(), connect.NewRequest(&pipelinev1.PipelineResumeRequest{PipelineId: strings.TrimSpace(ctx.Positional("pipeline-id"))}))
		if err != nil {
			return nil, cliapp.WrapAPIError("resume pipeline", err, nil)
		}
		return response.Msg, nil
	}, func(_ cliapp.OperationContext, response *pipelinev1.PipelineResumeResponse) cliapp.MutationReport {
		return cliapp.MutationReport{Result: []string{"Pipeline resumed: " + response.GetPipelineId()}}
	})
}

func (c *Commands) cancelPrimitive() cliapp.PrimitiveHandler {
	return cliapp.ProtoMutation(func(ctx cliapp.OperationContext) (*pipelinev1.PipelineCancelResponse, error) {
		response, err := c.rpc.Cancel(context.Background(), connect.NewRequest(&pipelinev1.PipelineCancelRequest{PipelineId: strings.TrimSpace(ctx.Positional("pipeline-id"))}))
		if err != nil {
			return nil, cliapp.WrapAPIError("cancel pipeline", err, nil)
		}
		return response.Msg, nil
	}, func(_ cliapp.OperationContext, response *pipelinev1.PipelineCancelResponse) cliapp.MutationReport {
		return cliapp.MutationReport{Result: []string{"Pipeline cancellation: " + response.GetStatus()}}
	})
}

func (c *Commands) listPrimitive() cliapp.PrimitiveHandler {
	return cliapp.ProtoList(func(ctx cliapp.OperationContext) (*pipelinev1.PipelineListResponse, error) {
		var scenario *string
		if ctx.FlagProvided("scenario") {
			scenario = optionalScenario(ctx.Flag("scenario"))
		}
		request := &pipelinev1.PipelineListRequest{ScenarioName: scenario}
		if ctx.FlagProvided("status") {
			request.Status = optionalScenario(ctx.Flag("status"))
		}
		if ctx.FlagProvided("since") {
			parsed, err := time.Parse(time.RFC3339, strings.TrimSpace(ctx.Flag("since")))
			if err != nil {
				return nil, fmt.Errorf("--since must be RFC3339: %w", err)
			}
			request.Since = timestamppb.New(parsed)
		}
		if ctx.FlagProvided("limit") {
			limit, err := positiveInt32(ctx.Flag("limit"), "limit")
			if err != nil {
				return nil, err
			}
			request.Limit = &limit
		}
		response, err := c.rpc.List(context.Background(), connect.NewRequest(request))
		if err != nil {
			return nil, cliapp.WrapAPIError("list pipelines", err, nil)
		}
		return response.Msg, nil
	}, func(_ cliapp.OperationContext, response *pipelinev1.PipelineListResponse) cliapp.ListReport {
		results := make([]string, 0, len(response.GetPipelines()))
		for _, item := range response.GetPipelines() {
			results = append(results, fmt.Sprintf("%s  %s  %s  %d%%", item.GetPipelineId(), item.GetScenarioName(), item.GetStatus().String(), item.GetProgressPercent()))
		}
		return cliapp.ListReport{Summary: []string{fmt.Sprintf("%d pipeline(s)", len(results))}, ResultsHeading: "Pipelines", Results: results, ListShaped: true, ResultCount: len(results)}
	})
}

func optionalScenario(value string) *string {
	value = strings.TrimSpace(value)
	if value == "" {
		return nil
	}
	return &value
}

func (c *Commands) activePrimitive() cliapp.PrimitiveHandler {
	return cliapp.ProtoList(func(ctx cliapp.OperationContext) (*pipelinev1.ActivePipelineResponse, error) {
		response, err := c.rpc.GetActive(context.Background(), connect.NewRequest(&pipelinev1.GetActivePipelineRequest{ScenarioName: strings.TrimSpace(ctx.Positional("scenario")), AutoCreate: false}))
		if err != nil {
			return nil, cliapp.WrapAPIError("get active pipeline", err, nil)
		}
		return response.Msg, nil
	}, func(_ cliapp.OperationContext, response *pipelinev1.ActivePipelineResponse) cliapp.ListReport {
		return cliapp.ListReport{Summary: []string{"Active pipeline: " + response.GetPipeline().GetPipelineId()}, Results: []string{response.GetPipeline().GetPipelineId()}, ListShaped: true, ResultCount: 1}
	})
}

func (c *Commands) createPrimitive() cliapp.PrimitiveHandler {
	return cliapp.ProtoMutation(func(ctx cliapp.OperationContext) (*pipelinev1.CreatePipelineResponse, error) {
		response, err := c.rpc.CreateActive(context.Background(), connect.NewRequest(&pipelinev1.CreatePipelineRequest{ScenarioName: strings.TrimSpace(ctx.Positional("scenario"))}))
		if err != nil {
			return nil, cliapp.WrapAPIError("create active pipeline", err, nil)
		}
		return response.Msg, nil
	}, func(_ cliapp.OperationContext, response *pipelinev1.CreatePipelineResponse) cliapp.MutationReport {
		return cliapp.MutationReport{Result: []string{"Pipeline created: " + response.GetPipeline().GetPipelineId()}}
	})
}

func (c *Commands) resetPrimitive() cliapp.PrimitiveHandler {
	return cliapp.ProtoMutation(func(ctx cliapp.OperationContext) (*pipelinev1.ResetPipelineResponse, error) {
		response, err := c.rpc.ResetActive(context.Background(), connect.NewRequest(&pipelinev1.ScenarioPipelineRequest{ScenarioName: strings.TrimSpace(ctx.Positional("scenario"))}))
		if err != nil {
			return nil, cliapp.WrapAPIError("reset active pipeline", err, nil)
		}
		return response.Msg, nil
	}, func(_ cliapp.OperationContext, response *pipelinev1.ResetPipelineResponse) cliapp.MutationReport {
		return cliapp.MutationReport{Result: []string{fmt.Sprintf("Pipeline reset (cleared=%t)", response.GetCleared())}}
	})
}

func (c *Commands) historyPrimitive() cliapp.PrimitiveHandler {
	return cliapp.ProtoList(func(ctx cliapp.OperationContext) (*pipelinev1.PipelineHistoryResponse, error) {
		limit, err := positiveInt32(ctx.Flag("limit"), "limit")
		if err != nil {
			return nil, err
		}
		response, err := c.rpc.GetHistory(context.Background(), connect.NewRequest(&pipelinev1.PipelineHistoryRequest{ScenarioName: strings.TrimSpace(ctx.Positional("scenario")), Limit: &limit}))
		if err != nil {
			return nil, cliapp.WrapAPIError("get pipeline history", err, nil)
		}
		return response.Msg, nil
	}, func(_ cliapp.OperationContext, response *pipelinev1.PipelineHistoryResponse) cliapp.ListReport {
		results := make([]string, 0, len(response.GetPipelines()))
		for _, item := range response.GetPipelines() {
			results = append(results, fmt.Sprintf("%s  %s  %s  %d%%", item.GetPipelineId(), item.GetScenarioName(), item.GetStatus().String(), item.GetProgressPercent()))
		}
		return cliapp.ListReport{Summary: []string{fmt.Sprintf("%d historical pipeline(s)", response.GetTotal())}, ResultsHeading: "Pipelines", Results: results, ResultCount: int(response.GetTotal()), ListShaped: true}
	})
}

func positiveInt32(value, name string) (int32, error) {
	parsed, err := strconv.ParseInt(strings.TrimSpace(value), 10, 32)
	if err != nil || parsed <= 0 {
		return 0, fmt.Errorf("--%s must be a positive integer", name)
	}
	return int32(parsed), nil
}

func pipelineConfigFromContext(ctx cliapp.OperationContext) (*pipelinev1.PipelineConfig, error) {
	config := &pipelinev1.PipelineConfig{ScenarioName: strings.TrimSpace(ctx.Positional("scenario"))}
	if value := strings.TrimSpace(ctx.Flag("strategy")); value != "" {
		config.StrategyId = value
	}
	profile := &pipelinev1.ElectronOptimizationProfile{
		SharedRuntimeReadiness: ctx.BoolFlag("shared-runtime-readiness"),
		SecureCustomSchemeUi:   ctx.BoolFlag("secure-custom-scheme-ui"),
		V8SnapshotCodeCache:    ctx.BoolFlag("v8-snapshot-code-cache"),
		ElectronFuses:          ctx.BoolFlag("electron-fuses"),
	}
	if profile.GetSharedRuntimeReadiness() || profile.GetSecureCustomSchemeUi() || profile.GetV8SnapshotCodeCache() || profile.GetElectronFuses() {
		config.OptimizationProfile = profile
	}
	if ctx.BoolFlag("skip-smoke-test") {
		skip := true
		config.SkipSmokeTest = &skip
	}
	if ctx.BoolFlag("sign") {
		sign := true
		config.Sign = &sign
	}
	if value := strings.TrimSpace(ctx.Flag("journey")); value != "" {
		config.JourneyId = value
	}
	if path := strings.TrimSpace(ctx.Flag("native-extension-file")); path != "" {
		info, err := os.Lstat(path)
		if err != nil {
			return nil, err
		}
		if !info.Mode().IsRegular() || info.Size() > 16*1024 {
			return nil, fmt.Errorf("native extension must be a regular JSON file of at most 16 KiB")
		}
		file, err := os.Open(path)
		if err != nil {
			return nil, err
		}
		defer file.Close()
		raw, err := io.ReadAll(io.LimitReader(file, 16*1024+1))
		if err != nil {
			return nil, err
		}
		if len(raw) > 16*1024 {
			return nil, fmt.Errorf("native extension exceeds 16 KiB")
		}
		config.NativeExtension = &domainv1.NativeExtension{}
		if err := protojson.Unmarshal(raw, config.NativeExtension); err != nil {
			return nil, fmt.Errorf("invalid native extension: %w", err)
		}
	}
	for _, value := range splitValues(ctx.Flag("platforms")) {
		if strings.Contains(value, "-") {
			config.PlatformTargets = append(config.PlatformTargets, value)
		}
		value = strings.SplitN(value, "-", 2)[0]
		platform, ok := map[string]sharedv1.Platform{"win": sharedv1.Platform_PLATFORM_WIN, "windows": sharedv1.Platform_PLATFORM_WIN, "mac": sharedv1.Platform_PLATFORM_MAC, "macos": sharedv1.Platform_PLATFORM_MAC, "darwin": sharedv1.Platform_PLATFORM_MAC, "linux": sharedv1.Platform_PLATFORM_LINUX}[value]
		if !ok {
			return nil, fmt.Errorf("unsupported platform %q (expected win, mac, or linux)", value)
		}
		config.Platforms = append(config.Platforms, platform)
	}
	for _, value := range splitValues(ctx.Flag("stages")) {
		stage, ok := map[string]sharedv1.StageName{"bundle": sharedv1.StageName_STAGE_NAME_BUNDLE, "preflight": sharedv1.StageName_STAGE_NAME_PREFLIGHT, "generate": sharedv1.StageName_STAGE_NAME_GENERATE, "build": sharedv1.StageName_STAGE_NAME_BUILD, "smoketest": sharedv1.StageName_STAGE_NAME_SMOKE_TEST, "smoke_test": sharedv1.StageName_STAGE_NAME_SMOKE_TEST, "deploy": sharedv1.StageName_STAGE_NAME_DEPLOY}[value]
		if !ok {
			return nil, fmt.Errorf("unsupported stage %q", value)
		}
		config.Stages = append(config.Stages, stage)
	}
	switch ctx.Flag("deployment-mode") {
	case "bundled":
		config.DeploymentMode = sharedv1.DeploymentMode_DEPLOYMENT_MODE_BUNDLED
	case "proxy":
		config.DeploymentMode = sharedv1.DeploymentMode_DEPLOYMENT_MODE_PROXY
	default:
		return nil, fmt.Errorf("unsupported deployment mode %q", ctx.Flag("deployment-mode"))
	}
	if value := strings.TrimSpace(ctx.Flag("proxy-url")); value != "" {
		config.ProxyUrl = &value
	}
	if value := strings.TrimSpace(ctx.Flag("location-mode")); value != "" {
		config.LocationMode = &value
	}
	if value := strings.TrimSpace(ctx.Flag("resource-artifact-root")); value != "" {
		config.ResourceArtifactRoot = &value
	}
	if value := strings.TrimSpace(ctx.Flag("tool-artifact-root")); value != "" {
		config.ToolArtifactRoot = &value
	}
	seenRendererProfiles := make(map[string]bool)
	for _, profile := range splitValues(ctx.Flag("renderer-tool-profiles")) {
		if profile != "blender" && profile != "ffmpeg-video" {
			return nil, fmt.Errorf("unsupported renderer tool profile %q (expected blender or ffmpeg-video)", profile)
		}
		if seenRendererProfiles[profile] {
			return nil, fmt.Errorf("renderer tool profile %q was selected more than once", profile)
		}
		seenRendererProfiles[profile] = true
		config.RendererToolProfiles = append(config.RendererToolProfiles, profile)
	}
	if value := strings.TrimSpace(ctx.Flag("artifact-trust-mode")); value != "" {
		config.ArtifactTrustMode = &value
	}
	if provider, updateURL, channel := strings.TrimSpace(ctx.Flag("update-provider")), strings.TrimSpace(ctx.Flag("update-url")), strings.TrimSpace(ctx.Flag("update-channel")); provider != "" || updateURL != "" || channel != "" || ctx.BoolFlag("update-auto-check") {
		if provider == "" {
			provider = "generic"
		}
		update := &sharedv1.UpdateConfig{Provider: &provider}
		if channel != "" {
			update.Channel = &channel
		}
		if ctx.BoolFlag("update-auto-check") {
			autoCheck := true
			update.AutoCheck = &autoCheck
		}
		if updateURL != "" {
			update.Generic = &sharedv1.GenericUpdateConfig{Url: updateURL}
		}
		config.UpdateConfig = update
	}
	if ctx.BoolFlag("clean") {
		clean := true
		config.Clean = &clean
	}
	if value := strings.TrimSpace(ctx.Flag("version")); value != "" {
		config.Version = &value
	}
	return config, nil
}
