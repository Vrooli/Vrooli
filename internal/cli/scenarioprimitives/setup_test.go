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

func TestSetupPrimitiveForwardsVariantToControlPlane(t *testing.T) {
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
	ctx, err := cliapp.NewTestRunContextFromArgs(setup.Args, []string{"fixture", "--path", "/tmp/fixture", "--variant", "lab"}, nil, io.Discard, io.Discard)
	if err != nil {
		t.Fatalf("parse setup arguments: %v", err)
	}
	if err := setup.RunCtx(ctx); err != nil {
		t.Fatalf("run setup command: %v", err)
	}
	if client.request == nil || client.request.GetName() != "fixture" || client.request.GetPath() != "/tmp/fixture" || client.request.GetVariant() != "lab" {
		t.Fatalf("setup RPC request = %+v, want name/path/lab variant", client.request)
	}
}
