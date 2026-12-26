package scenarioprimitives

import (
	"context"
	"io"
	"testing"

	"connectrpc.com/connect"
	"github.com/vrooli/cli-core/cliapp"
	manifest "github.com/vrooli/vrooli/cli"
	cliv1 "github.com/vrooli/vrooli/packages/proto/gen/go/cli/v1"
	cliv1connect "github.com/vrooli/vrooli/packages/proto/gen/go/cli/v1/cliv1connect"
)

type setupScenarioClient struct {
	cliv1connect.ScenarioControlPlaneServiceClient
	request *cliv1.SetupScenarioRequest
}

func (c *setupScenarioClient) SetupScenario(_ context.Context, request *connect.Request[cliv1.SetupScenarioRequest]) (*connect.Response[cliv1.ScenarioSetupResponse], error) {
	c.request = request.Msg
	return connect.NewResponse(&cliv1.ScenarioSetupResponse{
		Success: true,
		Phase:   "setup",
		Status:  "completed",
	}), nil
}

func TestSetupPrimitiveReportsControlPlaneDispatch(t *testing.T) {
	client := &setupScenarioClient{}
	group, err := BuildScenarioPrimitiveGroup(manifest.Bytes(), client)
	if err != nil {
		t.Fatalf("BuildScenarioPrimitiveGroup: %v", err)
	}
	var setup *cliapp.Command
	for i := range group.Subcommands {
		if group.Subcommands[i].Name == "setup" {
			setup = &group.Subcommands[i]
			break
		}
	}
	if setup == nil {
		t.Fatal("setup command missing")
	}
	ctx, err := cliapp.NewTestRunContextFromArgs(setup.Args, []string{"fixture", "--path", "/tmp/fixture"}, nil, io.Discard, io.Discard)
	if err != nil {
		t.Fatalf("parse setup arguments: %v", err)
	}
	err = setup.RunCtx(ctx)
	if err == nil || err.Error() != `scenario primitive "setup" is dispatched by the control-plane handler` {
		t.Fatalf("run setup command error = %v, want control-plane dispatch message", err)
	}
	if client.request != nil {
		t.Fatalf("setup RPC request = %+v, want no local RPC dispatch", client.request)
	}
}
