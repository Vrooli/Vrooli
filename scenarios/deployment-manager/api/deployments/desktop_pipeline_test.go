package deployments

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"connectrpc.com/connect"
	pipeline "github.com/vrooli/vrooli/packages/proto/gen/go/scenario-to-desktop/v1/pipeline"
	"github.com/vrooli/vrooli/packages/proto/gen/go/scenario-to-desktop/v1/pipeline/pipelineconnect"
	shared "github.com/vrooli/vrooli/packages/proto/gen/go/scenario-to-desktop/v1/shared"
)

func TestBundledPhoneWrapperUsesGeneratedPipeline(t *testing.T) {
	for _, path := range []string{"/fixture/wrapper", ""} {
		mux := http.NewServeMux()
		const run = pipelineconnect.PipelineServiceRunProcedure
		const wait = pipelineconnect.PipelineServiceWaitProcedure
		mux.Handle(run, connect.NewUnaryHandler(run, func(_ context.Context, r *connect.Request[pipeline.PipelineRunRequest]) (*connect.Response[pipeline.PipelineRunResponse], error) {
			cfg := r.Msg.GetConfig()
			if cfg.GetScenarioName() != "web-console" || cfg.GetBundleManifestPath() != "/fixture/bundle.json" || cfg.GetStopAfterStage() != shared.StageName_STAGE_NAME_GENERATE || cfg.GetDeploymentMode() != shared.DeploymentMode_DEPLOYMENT_MODE_BUNDLED || len(cfg.Platforms) != 1 || cfg.Platforms[0] != shared.Platform_PLATFORM_WIN {
				t.Errorf("wrong generation request: %v", cfg)
			}
			return connect.NewResponse(&pipeline.PipelineRunResponse{PipelineId: "test"}), nil
		}))
		mux.Handle(wait, connect.NewUnaryHandler(wait, func(_ context.Context, r *connect.Request[pipeline.PipelineWaitRequest]) (*connect.Response[pipeline.PipelineStatus], error) {
			if r.Msg.PipelineId != "test" {
				t.Errorf("wrong pipeline %s", r.Msg.PipelineId)
			}
			const done = shared.StageStatus_STAGE_STATUS_COMPLETED
			result := &pipeline.StageResult{Stage: shared.StageName_STAGE_NAME_GENERATE, Status: done, Details: &pipeline.StageDetails{Kind: &pipeline.StageDetails_Generate{Generate: &pipeline.GenerateResponse{DesktopPath: &path}}}}
			return connect.NewResponse(&pipeline.PipelineStatus{ScenarioName: "web-console", PipelineId: "test", Status: done, Stages: map[string]*pipeline.StageResult{"generate": result}}), nil
		}))
		server := httptest.NewServer(mux)
		client := DesktopPackagerClient{httpClient: server.Client(), baseURL: server.URL}
		id, out, err := client.generateBundle(context.Background(), &QuickGenerateRequest{ScenarioName: "web-console", BundleManifestPath: "/fixture/bundle.json", Platforms: []string{"win"}})
		server.Close()
		if id != "test" || out != path || (err == nil) != (path != "") {
			t.Fatalf("%q: got %q %q %v", path, id, out, err)
		}
	}
}
