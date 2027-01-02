package commitments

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

	v "github.com/vrooli/vrooli/packages/proto/gen/go/personal-planner/v1/commitments"
	gc "github.com/vrooli/vrooli/packages/proto/gen/go/personal-planner/v1/commitments/commitments_v1connect"
)

// The generated commitments commands carry their flags into the typed request.
func TestGeneratedCommitmentsCommandsFillTheirRequests(t *testing.T) {
	wire := make(chan proto.Message, 1)
	observer := connect.UnaryInterceptorFunc(func(_ connect.UnaryFunc) connect.UnaryFunc {
		return func(_ context.Context, request connect.AnyRequest) (connect.AnyResponse, error) {
			wire <- request.Any().(proto.Message)
			return nil, connect.NewError(connect.CodeUnavailable, nil)
		}
	})
	_, handler := gc.NewCommitmentsServiceHandler(&gc.UnimplementedCommitmentsServiceHandler{}, connect.WithInterceptors(observer))
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	t.Setenv("PLANNER_BINDINGS_TEST_CONFIG", t.TempDir())
	core, err := cliapp.NewScenarioApp(cliapp.ScenarioOptions{Name: "commitments-bindings-fixture", DefaultAPIBase: server.URL,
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
		t.Fatalf("unknown commitments command %q", name)
		return nil
	}
	for _, tc := range []struct {
		args []string
		want proto.Message
	}{
		{[]string{"link", "c1", "--revision=2", "--goal-id=g1", "--portfolio-ref=step:O10:M3"}, &v.LinkCommitmentRequest{Id: "c1", ExpectedRevision: 2, GoalId: "g1", PortfolioRef: "step:O10:M3"}},
		{[]string{"resolve-upstream", "c1", "--choice=keep", "--revision=3"}, &v.ResolveUpstreamChangeRequest{Id: "c1", Choice: "keep", ExpectedRevision: 3}},
		{[]string{"for-work", "w1"}, &v.ListCommitmentsForWorkRequest{WorkItemId: "w1"}},
		{[]string{"work-links", "c1"}, &v.GetCommitmentWorkLinksRequest{CommitmentId: "c1"}},
		{[]string{"set-work-links", "c1", "--work-item-id=w1", "--work-item-id=w2", "--revision=0"}, &v.ReplaceCommitmentWorkLinksRequest{CommitmentId: "c1", WorkItemIds: []string{"w1", "w2"}}},
	} {
		got := sent(tc.args[0], tc.args[1:]...)
		require.True(t, proto.Equal(tc.want, got), "%s sent %v", tc.args[0], got)
	}
}
