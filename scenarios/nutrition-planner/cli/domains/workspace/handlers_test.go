package workspace

import (
	"context"
	"errors"
	"strings"
	"testing"

	"connectrpc.com/connect"
	"github.com/vrooli/cli-core/cliapp"
	"github.com/vrooli/cli-core/cliapptest"
	v1 "github.com/vrooli/vrooli/packages/proto/gen/go/nutrition-planner/v1/workspace"
	rpc "github.com/vrooli/vrooli/packages/proto/gen/go/nutrition-planner/v1/workspace/workspace_v1connect"
)

type workspaceServer struct {
	rpc.UnimplementedWorkspaceServiceHandler
	unavailable bool
}

func (s workspaceServer) ListWorkspaces(context.Context, *connect.Request[v1.ListWorkspacesRequest]) (*connect.Response[v1.ListWorkspacesResponse], error) {
	if s.unavailable {
		return nil, connect.NewError(connect.CodeUnavailable, errors.New("workspace storage unavailable"))
	}
	return connect.NewResponse(&v1.ListWorkspacesResponse{Workspaces: []*v1.Workspace{{Id: "trial-kitchen", Name: "Demo kitchen", Revision: 1}}}), nil
}

func TestRegisteredWorkspaceListReportsResultsAndServiceErrors(t *testing.T) {
	for _, item := range []struct {
		name        string
		unavailable bool
	}{
		{name: "available"},
		{name: "unavailable", unavailable: true},
	} {
		t.Run(item.name, func(t *testing.T) {
			_, handler := rpc.NewWorkspaceServiceHandler(workspaceServer{unavailable: item.unavailable})
			core := cliapptest.NewTestApp(t, handler)
			group, err := Register(core, cliapptest.ReadManifest(t))
			if err != nil {
				t.Fatal(err)
			}
			list := cliapptest.FindCommand(t, []cliapp.SubcommandGroup{group}, "workspace", "list")
			out, err := cliapptest.RunCommand(t, list, core)
			if item.unavailable {
				if err == nil || !strings.Contains(err.Error(), "workspace storage unavailable") || strings.Contains(out, "Found") {
					t.Fatalf("workspace unavailable output = %q, %v", out, err)
				}
				return
			}
			if err != nil || !strings.Contains(out, "trial-kitchen — Demo kitchen [revision=1]") {
				t.Fatalf("workspace list = %q, %v", out, err)
			}
			out, err = cliapptest.RunCommand(t, list, core, "--json")
			if err != nil || !strings.Contains(out, "\"workspaces\"") || !strings.Contains(out, "trial-kitchen") {
				t.Fatalf("workspace list JSON = %q, %v", out, err)
			}
		})
	}
}
