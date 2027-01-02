package pipeline

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"connectrpc.com/connect"
	"github.com/vrooli/cli-core/cliapp"
	"github.com/vrooli/cli-core/cliapptest"
	pipelinev1 "github.com/vrooli/vrooli/packages/proto/gen/go/scenario-to-desktop/v1/pipeline"
	sharedv1 "github.com/vrooli/vrooli/packages/proto/gen/go/scenario-to-desktop/v1/shared"
)

type fakePipelineRPC struct {
	runConfig *pipelinev1.PipelineConfig
	waitErr   error
	getStatus *pipelinev1.PipelineStatus
}

func pipelineStatusFixture() *pipelinev1.PipelineStatus {
	stage := sharedv1.StageName_STAGE_NAME_BUILD
	return &pipelinev1.PipelineStatus{PipelineId: "pipe-1", ScenarioName: "calculator", Status: sharedv1.StageStatus_STAGE_STATUS_RUNNING, CurrentStage: &stage, ProgressPercent: 50}
}

func (f *fakePipelineRPC) Run(_ context.Context, r *connect.Request[pipelinev1.PipelineRunRequest]) (*connect.Response[pipelinev1.PipelineRunResponse], error) {
	f.runConfig = r.Msg.GetConfig()
	return connect.NewResponse(&pipelinev1.PipelineRunResponse{PipelineId: "pipe-1"}), nil
}

func (*fakePipelineRPC) StartActive(context.Context, *connect.Request[pipelinev1.StartActivePipelineRequest]) (*connect.Response[pipelinev1.StartActivePipelineResponse], error) {
	return connect.NewResponse(&pipelinev1.StartActivePipelineResponse{Pipeline: pipelineStatusFixture()}), nil
}

func (f *fakePipelineRPC) Get(context.Context, *connect.Request[pipelinev1.PipelineGetRequest]) (*connect.Response[pipelinev1.PipelineStatus], error) {
	if f.getStatus != nil {
		return connect.NewResponse(f.getStatus), nil
	}
	return connect.NewResponse(pipelineStatusFixture()), nil
}

func (f *fakePipelineRPC) Wait(context.Context, *connect.Request[pipelinev1.PipelineWaitRequest]) (*connect.Response[pipelinev1.PipelineStatus], error) {
	if f.waitErr != nil {
		return nil, f.waitErr
	}
	return connect.NewResponse(pipelineStatusFixture()), nil
}

func (*fakePipelineRPC) GetReleaseGate(context.Context, *connect.Request[pipelinev1.PipelineGetRequest]) (*connect.Response[pipelinev1.PipelineStatus], error) {
	return connect.NewResponse(pipelineStatusFixture()), nil
}

func (*fakePipelineRPC) Resume(context.Context, *connect.Request[pipelinev1.PipelineResumeRequest]) (*connect.Response[pipelinev1.PipelineResumeResponse], error) {
	return connect.NewResponse(&pipelinev1.PipelineResumeResponse{PipelineId: "pipe-1"}), nil
}

func (*fakePipelineRPC) Cancel(context.Context, *connect.Request[pipelinev1.PipelineCancelRequest]) (*connect.Response[pipelinev1.PipelineCancelResponse], error) {
	return connect.NewResponse(&pipelinev1.PipelineCancelResponse{Status: "cancelled"}), nil
}

func (*fakePipelineRPC) List(context.Context, *connect.Request[pipelinev1.PipelineListRequest]) (*connect.Response[pipelinev1.PipelineListResponse], error) {
	return connect.NewResponse(&pipelinev1.PipelineListResponse{Pipelines: []*pipelinev1.PipelineListItem{{PipelineId: "pipe-1", ScenarioName: "calculator"}}}), nil
}

func (*fakePipelineRPC) GetActive(context.Context, *connect.Request[pipelinev1.GetActivePipelineRequest]) (*connect.Response[pipelinev1.ActivePipelineResponse], error) {
	return connect.NewResponse(&pipelinev1.ActivePipelineResponse{Pipeline: pipelineStatusFixture()}), nil
}

func (*fakePipelineRPC) CreateActive(context.Context, *connect.Request[pipelinev1.CreatePipelineRequest]) (*connect.Response[pipelinev1.CreatePipelineResponse], error) {
	return connect.NewResponse(&pipelinev1.CreatePipelineResponse{Pipeline: pipelineStatusFixture()}), nil
}

func (*fakePipelineRPC) ResetActive(context.Context, *connect.Request[pipelinev1.ScenarioPipelineRequest]) (*connect.Response[pipelinev1.ResetPipelineResponse], error) {
	return connect.NewResponse(&pipelinev1.ResetPipelineResponse{Cleared: true}), nil
}

func (*fakePipelineRPC) GetHistory(context.Context, *connect.Request[pipelinev1.PipelineHistoryRequest]) (*connect.Response[pipelinev1.PipelineHistoryResponse], error) {
	return connect.NewResponse(&pipelinev1.PipelineHistoryResponse{Pipelines: []*pipelinev1.PipelineStatus{pipelineStatusFixture()}, Total: 1}), nil
}

func TestPipelineConfigFromContext_BuildsTypedReleaseRequest(t *testing.T) {
	ctx := cliapp.NewTestRunContext(cliapp.TestRunContextOptions{
		Schema: pipelineRunArgs(),
		Positionals: map[string]string{
			"scenario": " calculator ",
		},
		Flags: map[string]string{
			"platforms":              "windows-x64, macos-arm64, linux",
			"stages":                 "bundle, preflight, smoketest",
			"deployment-mode":        "proxy",
			"strategy":               "electron-sidecar",
			"proxy-url":              "http://127.0.0.1:24965",
			"location-mode":          "staging",
			"resource-artifact-root": "/verified/artifacts",
			"artifact-trust-mode":    "development-local",
			"renderer-tool-profiles": "ffmpeg-video,blender",
			"update-provider":        "generic",
			"update-url":             "http://127.0.0.1:8765/updates",
			"update-channel":         "stable",
			"version":                "1.2.3",
		},
		BoolFlags: map[string]bool{"clean": true, "update-auto-check": true, "sign": true},
	})

	config, err := pipelineConfigFromContext(ctx)
	if err != nil {
		t.Fatalf("pipelineConfigFromContext() error: %v", err)
	}
	if config.GetProxyUrl() != "http://127.0.0.1:24965" {
		t.Fatal("proxy URL omitted")
	}
	if config.GetScenarioName() != "calculator" {
		t.Errorf("scenarioName = %q, want calculator", config.GetScenarioName())
	}
	if !config.GetSign() {
		t.Fatal("explicit signing selection was lost")
	}
	if config.GetStrategyId() != "electron-sidecar" {
		t.Fatalf("strategy_id=%q", config.GetStrategyId())
	}
	if got, want := config.GetPlatforms(), []sharedv1.Platform{sharedv1.Platform_PLATFORM_WIN, sharedv1.Platform_PLATFORM_MAC, sharedv1.Platform_PLATFORM_LINUX}; !equalPlatforms(got, want) {
		t.Errorf("platforms = %v, want %v", got, want)
	}
	if got, want := config.GetStages(), []sharedv1.StageName{sharedv1.StageName_STAGE_NAME_BUNDLE, sharedv1.StageName_STAGE_NAME_PREFLIGHT, sharedv1.StageName_STAGE_NAME_SMOKE_TEST}; !equalStages(got, want) {
		t.Errorf("stages = %v, want %v", got, want)
	}
	if config.GetDeploymentMode() != sharedv1.DeploymentMode_DEPLOYMENT_MODE_PROXY || config.GetLocationMode() != "staging" || config.GetResourceArtifactRoot() != "/verified/artifacts" || config.GetArtifactTrustMode() != "development-local" || !config.GetClean() || config.GetVersion() != "1.2.3" {
		t.Errorf("unexpected config: %+v", config)
	}
	if got := strings.Join(config.GetRendererToolProfiles(), ","); got != "ffmpeg-video,blender" {
		t.Errorf("renderer profiles = %q", got)
	}
	if got := strings.Join(config.GetPlatformTargets(), ","); got != "windows-x64,macos-arm64" {
		t.Errorf("architecture targets lost: %q", got)
	}
	if config.GetUpdateConfig().GetProvider() != "generic" || config.GetUpdateConfig().GetGeneric().GetUrl() != "http://127.0.0.1:8765/updates" || config.GetUpdateConfig().GetChannel() != "stable" || !config.GetUpdateConfig().GetAutoCheck() {
		t.Errorf("unexpected update config: %+v", config.GetUpdateConfig())
	}
}

func TestPipelineConfigFromContext_RejectsUnsupportedOperatorInput(t *testing.T) {
	for _, tc := range []struct {
		name  string
		flags map[string]string
		want  string
	}{
		{name: "platform", flags: map[string]string{"platforms": "ios"}, want: "unsupported platform"},
		{name: "stage", flags: map[string]string{"stages": "ship"}, want: "unsupported stage"},
		{name: "mode", flags: map[string]string{"deployment-mode": "cloud"}, want: "unsupported deployment mode"},
		{name: "renderer profile", flags: map[string]string{"renderer-tool-profiles": "blender,unknown"}, want: "unsupported renderer tool profile"},
		{name: "duplicate renderer profile", flags: map[string]string{"renderer-tool-profiles": "blender,blender"}, want: "selected more than once"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := cliapp.NewTestRunContext(cliapp.TestRunContextOptions{
				Schema:      pipelineRunArgs(),
				Positionals: map[string]string{"scenario": "calculator"},
				Flags:       tc.flags,
			})
			_, err := pipelineConfigFromContext(ctx)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("pipelineConfigFromContext() error = %v, want %q", err, tc.want)
			}
		})
	}
}

func TestPipelineParsingAndReports(t *testing.T) {
	if got := splitValues(" WIN, ,macOS , linux "); strings.Join(got, ",") != "win,macos,linux" {
		t.Errorf("splitValues() = %v", got)
	}
	if _, err := positiveInt32("0", "limit"); err == nil {
		t.Fatal("positiveInt32 accepted zero")
	}
	if got, err := positiveInt32("20", "limit"); err != nil || got != 20 {
		t.Errorf("positiveInt32() = %d, %v", got, err)
	}

	run := pipelineRunReport(nil, &pipelinev1.PipelineRunResponse{PipelineId: "pipe-1"})
	if run.Result[0] != "Pipeline started: pipe-1" {
		t.Errorf("run report = %+v", run)
	}
	status := pipelineStatusReport(nil, &pipelinev1.PipelineStatus{PipelineId: "pipe-1", ScenarioName: "calculator", Status: sharedv1.StageStatus_STAGE_STATUS_RUNNING, CurrentStage: sharedv1.StageName_STAGE_NAME_BUILD.Enum(), ProgressPercent: 50})
	if status.Summary[0] != "Pipeline pipe-1 is STAGE_STATUS_RUNNING (50%)" {
		t.Errorf("status report = %+v", status)
	}
}

func TestPipelineLogsShowsRetainedStageFailureAndFiltersStage(t *testing.T) {
	build := sharedv1.StageName_STAGE_NAME_BUILD
	smoke := sharedv1.StageName_STAGE_NAME_SMOKE_TEST
	buildError := "build failed: electron-builder exited\n⨯ spawn fpm ENOENT"
	smokeError := "smoke test could not launch"
	status := &pipelinev1.PipelineStatus{
		PipelineId:   "pipe-42",
		ScenarioName: "calculator",
		StageOrder:   []sharedv1.StageName{build, smoke},
		Stages: map[string]*pipelinev1.StageResult{
			"build":      {Stage: build, Status: sharedv1.StageStatus_STAGE_STATUS_FAILED, Error: &buildError},
			"smoke-test": {Stage: smoke, Status: sharedv1.StageStatus_STAGE_STATUS_FAILED, Error: &smokeError},
		},
	}
	commands := &Commands{rpc: &fakePipelineRPC{getStatus: status}}
	schema := pipelineIDArgs(cliapp.Flag{Name: "stage", Values: []string{"build", "smoketest"}})
	modes := cliapptest.RunPrimitiveHandlerModes(t, commands.logsPrimitive(), schema, []string{"pipe-42", "--stage", "build"}, nil)
	if modes.HumanErr != nil || modes.JSONErr != nil {
		t.Fatalf("pipeline logs errors: human=%v json=%v", modes.HumanErr, modes.JSONErr)
	}
	if !strings.Contains(modes.Human, "electron-builder exited") || !strings.Contains(modes.Human, "⨯ spawn fpm ENOENT") {
		t.Fatalf("human diagnostics omit retained root cause: %q", modes.Human)
	}
	if strings.Contains(modes.Human, smokeError) {
		t.Fatalf("stage filter leaked smoke diagnostics: %q", modes.Human)
	}
	if !strings.Contains(modes.JSON, "pipe-42") || !strings.Contains(modes.JSON, "fpm ENOENT") {
		t.Fatalf("JSON diagnostics omit pipeline or cause: %q", modes.JSON)
	}
}

func TestPipelineDiagnosticsBoundLongStageError(t *testing.T) {
	build := sharedv1.StageName_STAGE_NAME_BUILD
	message := strings.Repeat("x", maxPipelineDiagnosticRunes+50)
	status := &pipelinev1.PipelineStatus{
		PipelineId: "pipe-43",
		Stages: map[string]*pipelinev1.StageResult{
			"build": {Stage: build, Status: sharedv1.StageStatus_STAGE_STATUS_FAILED, Error: &message},
		},
	}
	report := pipelineDiagnosticsReport(nil, status)
	if len(report.Results) != 1 || !strings.Contains(report.Results[0], "[diagnostic truncated]") || len([]rune(report.Results[0])) > maxPipelineDiagnosticRunes+100 {
		t.Fatalf("diagnostic report is not bounded: resultCount=%d chars=%d", len(report.Results), len([]rune(report.Results[0])))
	}
}

func equalPlatforms(got, want []sharedv1.Platform) bool {
	if len(got) != len(want) {
		return false
	}
	for i := range want {
		if got[i] != want[i] {
			return false
		}
	}
	return true
}

func equalStages(got, want []sharedv1.StageName) bool {
	if len(got) != len(want) {
		return false
	}
	for i := range want {
		if got[i] != want[i] {
			return false
		}
	}
	return true
}

func TestPipelinePrimitivesUseTypedConnectContract(t *testing.T) {
	rpc := &fakePipelineRPC{}
	commands := &Commands{rpc: rpc}
	tests := []struct {
		name    string
		handler cliapp.PrimitiveHandler
		schema  cliapp.ArgSchema
		args    []string
	}{
		{"run", commands.runPrimitive(), pipelineRunArgs(), []string{"calculator", "--platforms", "linux", "--stages", "build"}},
		{"start", commands.startPrimitive(), pipelineRunArgs(), []string{"calculator"}},
		{"status", commands.statusPrimitive(), pipelineIDArgs(), []string{"pipe-1"}},
		{"gate", commands.gatePrimitive(), pipelineIDArgs(), []string{"pipe-1"}},
		{"resume", commands.resumePrimitive(), pipelineIDArgs(), []string{"pipe-1"}},
		{"cancel", commands.cancelPrimitive(), pipelineIDArgs(), []string{"pipe-1"}},
		{"list", commands.listPrimitive(), cliapp.ArgSchema{Flags: []cliapp.Flag{{Name: "scenario"}, {Name: "status"}, {Name: "since"}, {Name: "limit", Default: "100"}}}, nil},
		{"active", commands.activePrimitive(), pipelineScenarioArgs(), []string{"calculator"}},
		{"create", commands.createPrimitive(), pipelineScenarioArgs(), []string{"calculator"}},
		{"reset", commands.resetPrimitive(), pipelineScenarioArgs(), []string{"calculator"}},
		{"history", commands.historyPrimitive(), pipelineScenarioArgs(cliapp.Flag{Name: "limit", Default: "10"}), []string{"calculator", "--limit", "3"}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			modes := cliapptest.RunPrimitiveHandlerModes(t, test.handler, test.schema, test.args, nil)
			if modes.HumanErr != nil || modes.JSONErr != nil {
				t.Fatalf("primitive errors: human=%v json=%v", modes.HumanErr, modes.JSONErr)
			}
		})
	}
	if rpc.runConfig.GetScenarioName() != "calculator" || rpc.runConfig.GetPlatforms()[0] != sharedv1.Platform_PLATFORM_LINUX || rpc.runConfig.GetStages()[0] != sharedv1.StageName_STAGE_NAME_BUILD {
		t.Fatalf("run config = %#v", rpc.runConfig)
	}
}

func TestPipelineWaitRecoversTerminalStateAfterUnexpectedEOF(t *testing.T) {
	terminal := pipelineStatusFixture()
	terminal.Status = sharedv1.StageStatus_STAGE_STATUS_COMPLETED
	rpc := &fakePipelineRPC{waitErr: errors.New("unavailable: unexpected EOF"), getStatus: terminal}
	commands := &Commands{rpc: rpc}
	got, recovered := commands.recoverTerminalWait("pipe-1", rpc.waitErr)
	if !recovered || got.GetStatus() != sharedv1.StageStatus_STAGE_STATUS_COMPLETED {
		t.Fatalf("recovered = %v, status = %v", recovered, got.GetStatus())
	}
}

func TestPipelineNativeExtensionFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "native.json")
	for _, tc := range []struct {
		raw   string
		valid bool
	}{
		{`{"version":1,"module":"presentation","permissions":["window.presentation"],"platforms":["linux"]}`, true},
		{`{"version":1,"module":"presentation","entrypoint":"/tmp/code.js"}`, false},
	} {
		if err := os.WriteFile(path, []byte(tc.raw), 0o600); err != nil {
			t.Fatal(err)
		}
		ctx := cliapp.NewTestRunContext(cliapp.TestRunContextOptions{Schema: pipelineRunArgs(), Positionals: map[string]string{"scenario": "portal"}, Flags: map[string]string{"native-extension-file": path, "deployment-mode": "proxy"}})
		config, err := pipelineConfigFromContext(ctx)
		if (err == nil) != tc.valid {
			t.Fatalf("valid=%v err=%v", tc.valid, err)
		}
		if tc.valid && (config.NativeExtension == nil || config.NativeExtension.Module != "presentation") {
			t.Fatal("extension missing from typed request")
		}
	}
}
