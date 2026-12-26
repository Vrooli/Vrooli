package workspace

import (
	"context"
	"io"
	"net/http/httptest"
	"os"
	"testing"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/require"
	"github.com/vrooli/cli-core/cliapp"
	"google.golang.org/protobuf/proto"

	v "github.com/vrooli/vrooli/packages/proto/gen/go/personal-planner/v1/workspace"
	vc "github.com/vrooli/vrooli/packages/proto/gen/go/personal-planner/v1/workspace/workspace_v1connect"
)

// The generated workspace commands carry their flags into the typed request.
func TestGeneratedWorkspaceCommandsFillTheirRequests(t *testing.T) {
	wire := make(chan proto.Message, 1)
	observer := connect.UnaryInterceptorFunc(func(_ connect.UnaryFunc) connect.UnaryFunc {
		return func(_ context.Context, request connect.AnyRequest) (connect.AnyResponse, error) {
			wire <- request.Any().(proto.Message)
			return nil, connect.NewError(connect.CodeUnavailable, nil)
		}
	})
	_, handler := vc.NewWorkspaceServiceHandler(&vc.UnimplementedWorkspaceServiceHandler{}, connect.WithInterceptors(observer))
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	t.Setenv("PLANNER_BINDINGS_TEST_CONFIG", t.TempDir())
	core, err := cliapp.NewScenarioApp(cliapp.ScenarioOptions{Name: "workspace-bindings-fixture", DefaultAPIBase: server.URL,
		ConfigDirEnvVars: []string{"PLANNER_BINDINGS_TEST_CONFIG"}, TokenEnvVars: []string{"PLANNER_BINDINGS_TEST_TOKEN"}})
	require.NoError(t, err)
	manifest, err := os.ReadFile("../../manifest.json")
	require.NoError(t, err)
	group, err := Register(core, manifest)
	require.NoError(t, err)
	sent := func(name string, args ...string) proto.Message {
		t.Helper()
		for _, command := range group.Subcommands {
			if command.Name == name {
				ctx, err := cliapp.NewTestRunContextFromArgs(command.Args, args, core, io.Discard, io.Discard)
				require.NoError(t, err)
				require.Error(t, command.RunCtx(ctx))
				return <-wire
			}
		}
		t.Fatalf("unknown workspace command %q", name)
		return nil
	}
	for _, tc := range []struct {
		args []string
		want proto.Message
	}{
		{[]string{"preferences"}, &v.GetPreferencesRequest{}},
		{[]string{"update-preferences", `--preferences-json={"calendar":{"showWeekends":true}}`, `--sections-json=["calendar"]`, "--revision=4"},
			&v.UpdatePreferencesRequest{Preferences: &v.WorkspacePreferences{Calendar: &v.CalendarPreferences{ShowWeekends: true}}, Sections: []string{"calendar"}, ExpectedRevision: 4}},
	} {
		got := sent(tc.args[0], tc.args[1:]...)
		require.True(t, proto.Equal(tc.want, got), "%s sent %v", tc.args[0], got)
	}
}
