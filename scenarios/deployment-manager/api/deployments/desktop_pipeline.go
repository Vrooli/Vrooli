package deployments

import (
	"context"
	"fmt"

	"connectrpc.com/connect"
	pipeline "github.com/vrooli/vrooli/packages/proto/gen/go/scenario-to-desktop/v1/pipeline"
	"github.com/vrooli/vrooli/packages/proto/gen/go/scenario-to-desktop/v1/pipeline/pipelineconnect"
	shared "github.com/vrooli/vrooli/packages/proto/gen/go/scenario-to-desktop/v1/shared"
)

// The explicit manifest carries the distribution and peer policy. Stop at
// generation because this orchestrator owns installer creation and signing.
func (c *DesktopPackagerClient) generateBundle(ctx context.Context, req *QuickGenerateRequest) (string, string, error) {
	if req.BundleManifestPath == "" {
		return "", "", fmt.Errorf("bundled generation requires a manifest")
	}
	base, err := c.endpoint(ctx, "")
	if err != nil {
		return "", "", err
	}
	client := pipelineconnect.NewPipelineServiceClient(c.httpClient, base)
	stop := shared.StageName_STAGE_NAME_GENERATE
	cfg := &pipeline.PipelineConfig{
		ScenarioName: req.ScenarioName, StrategyId: req.StrategyID, BundleManifestPath: &req.BundleManifestPath,
		DeploymentMode: shared.DeploymentMode_DEPLOYMENT_MODE_BUNDLED, Framework: shared.Framework_FRAMEWORK_ELECTRON, StopAfterStage: &stop,
	}
	for _, target := range req.Platforms {
		switch target {
		case "win":
			cfg.Platforms = append(cfg.Platforms, shared.Platform_PLATFORM_WIN)
		case "linux":
			cfg.Platforms = append(cfg.Platforms, shared.Platform_PLATFORM_LINUX)
		case "mac":
			cfg.Platforms = append(cfg.Platforms, shared.Platform_PLATFORM_MAC)
		default:
			return "", "", fmt.Errorf("unknown installer platform %q", target)
		}
	}
	run, err := client.Run(ctx, connect.NewRequest(&pipeline.PipelineRunRequest{Config: cfg}))
	if err != nil {
		return "", "", err
	}
	id := run.Msg.GetPipelineId()
	if id == "" {
		return "", "", fmt.Errorf("generation returned no pipeline ID")
	}
	wait, err := client.Wait(ctx, connect.NewRequest(&pipeline.PipelineWaitRequest{PipelineId: id}))
	if err != nil {
		return id, "", err
	}
	status := wait.Msg
	if status.GetPipelineId() != id || status.GetScenarioName() != req.ScenarioName || status.GetStatus() != shared.StageStatus_STAGE_STATUS_COMPLETED {
		return id, "", fmt.Errorf("pipeline %s did not complete for %s (%s): %s", id, req.ScenarioName, status.GetStatus(), status.GetError())
	}
	for _, stage := range status.GetStages() {
		if stage.GetStage() == stop && stage.GetStatus() == shared.StageStatus_STAGE_STATUS_COMPLETED {
			path := stage.GetDetails().GetGenerate().GetDesktopPath()
			if path != "" {
				return id, path, nil
			}
		}
	}
	return id, "", fmt.Errorf("pipeline %s returned no generated desktop wrapper", id)
}
