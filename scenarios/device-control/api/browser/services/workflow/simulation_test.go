package workflow

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/actions"
	api "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/api"
	base "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/base"
	execution "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/execution"
	workflow "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/workflows"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/executor"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/services/session-profile"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/services/session-profile/persistence"
	"google.golang.org/protobuf/proto"
)

func TestSimulationRequiresOrderedDriverBoundaries(t *testing.T) {
	sim := &base.BrowserSimulation{Network: base.BrowserNetworkMode_BROWSER_NETWORK_MODE_INTERRUPT, OfflineNodeId: "submit", OnlineNodeId: "retry", CpuSlowdown: 4}
	def := &workflow.WorkflowDefinitionV2{Nodes: []*workflow.WorkflowNodeV2{
		{Id: "load", Action: &actions.ActionDefinition{Params: &actions.ActionDefinition_Navigate{Navigate: &actions.NavigateParams{}}}},
		{Id: "submit", Action: &actions.ActionDefinition{Params: &actions.ActionDefinition_Click{Click: &actions.ClickParams{}}}},
		{Id: "retry", Action: &actions.ActionDefinition{Params: &actions.ActionDefinition_Click{Click: &actions.ClickParams{}}}},
	}, Edges: []*workflow.WorkflowEdgeV2{{Source: "load", Target: "submit"}, {Source: "submit", Target: "retry"}}}
	require.NoError(t, ValidateRunSimulation(def, sim))
	for _, change := range []func(*workflow.WorkflowDefinitionV2, *base.BrowserSimulation){
		func(_ *workflow.WorkflowDefinitionV2, s *base.BrowserSimulation) { s.OfflineNodeId = "load" },
		func(_ *workflow.WorkflowDefinitionV2, s *base.BrowserSimulation) { s.OnlineNodeId = "missing" },
		func(_ *workflow.WorkflowDefinitionV2, s *base.BrowserSimulation) {
			s.OnlineNodeId, s.OfflineNodeId = s.OfflineNodeId, s.OnlineNodeId
		},
		func(_ *workflow.WorkflowDefinitionV2, s *base.BrowserSimulation) {
			s.Network = base.BrowserNetworkMode_BROWSER_NETWORK_MODE_HIGH_LATENCY
		},
		func(_ *workflow.WorkflowDefinitionV2, s *base.BrowserSimulation) { s.Network = 99 },
		func(_ *workflow.WorkflowDefinitionV2, s *base.BrowserSimulation) { s.CpuSlowdown = 5 },
		func(d *workflow.WorkflowDefinitionV2, _ *base.BrowserSimulation) {
			d.Edges[0].SourceHandle = proto.String("error")
		},
		func(d *workflow.WorkflowDefinitionV2, _ *base.BrowserSimulation) { d.Nodes[1].Action = nil },
	} {
		d, s := proto.CloneOf(def), proto.CloneOf(sim)
		change(d, s)
		require.Error(t, ValidateRunSimulation(d, s))
	}
	def.Settings = &workflow.WorkflowSettingsV2{BrowserProfile: &base.BrowserProfile{Simulation: sim}}
	require.Error(t, ValidateRunSimulation(def, nil))
}

func TestSimulationFlowsThroughExecutionOnly(t *testing.T) {
	captured := make(chan executor.Request, 1)
	service, repo, _ := newCompletionFixture(t, "saved", func(_ context.Context, req executor.Request) error { captured <- req; return nil })
	ctx := context.Background()
	p := &base.BrowserProfile{Simulation: &base.BrowserSimulation{Network: base.BrowserNetworkMode_BROWSER_NETWORK_MODE_SLOW_3G, CpuSlowdown: 6}}
	local := persistence.BrowserProfileFromProto(p)
	require.True(t, proto.Equal(p, persistence.BrowserProfileToProto(local)))
	require.Error(t, sessionprofile.ValidateBrowserProfile(local))
	for _, id := range []string{"saved", "save-as", "restore"} {
		_, err := service.resolveExecutionSessionProfile(t.Context(), nil, map[string]string{"saved": id}[id], map[string]string{"save-as": id}[id], id == "restore", local)
		require.ErrorContains(t, err, "anonymous")
	}
	_, err := service.ExecuteWorkflowAPI(ctx, &api.ExecuteWorkflowRequest{WorkflowId: repo.workflow.ID.String(), Parameters: &execution.ExecutionParameters{BrowserProfile: p}, WaitForCompletion: true})
	require.NoError(t, err)
	req := <-captured
	require.Empty(t, req.StorageState)
	require.True(t, proto.Equal(p.Simulation, req.BrowserProfile.Simulation))
}
