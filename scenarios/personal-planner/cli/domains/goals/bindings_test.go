package goals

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

	v "github.com/vrooli/vrooli/packages/proto/gen/go/personal-planner/v1/goals"
	gc "github.com/vrooli/vrooli/packages/proto/gen/go/personal-planner/v1/goals/goals_v1connect"
)

// The generated goals commands carry their flags into the typed request.
func TestGeneratedGoalsCommandsFillTheirRequests(t *testing.T) {
	wire := make(chan proto.Message, 1)
	observer := connect.UnaryInterceptorFunc(func(_ connect.UnaryFunc) connect.UnaryFunc {
		return func(_ context.Context, request connect.AnyRequest) (connect.AnyResponse, error) {
			wire <- request.Any().(proto.Message)
			return nil, connect.NewError(connect.CodeUnavailable, nil)
		}
	})
	_, handler := gc.NewGoalsServiceHandler(&gc.UnimplementedGoalsServiceHandler{}, connect.WithInterceptors(observer))
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	t.Setenv("PLANNER_BINDINGS_TEST_CONFIG", t.TempDir())
	core, err := cliapp.NewScenarioApp(cliapp.ScenarioOptions{Name: "goals-bindings-fixture", DefaultAPIBase: server.URL,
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
		t.Fatalf("unknown goals command %q", name)
		return nil
	}
	for _, tc := range []struct {
		args []string
		want proto.Message
	}{
		{[]string{"update", "g1", "--revision=3", "--pace-minutes-per-week=240"}, &v.UpdateGoalRequest{Id: "g1", ExpectedRevision: 3, PaceMinutesPerWeek: proto.Int64(240)}},
		{[]string{"complete", "g1", "--revision=4", "--lesson=Short sessions."}, &v.CompleteGoalRequest{Id: "g1", ExpectedRevision: 4, Lesson: "Short sessions."}},
		{[]string{"set-target-date", "g1", "--revision=4", "--target-date=2027-03-01", "--reason=Scope grew"}, &v.SetGoalTargetDateRequest{Id: "g1", ExpectedRevision: 4, TargetDate: "2027-03-01", Reason: "Scope grew"}},
		{[]string{"target-history", "g1"}, &v.ListGoalTargetDateHistoryRequest{GoalId: "g1"}},
		{[]string{"outlooks"}, &v.ListGoalOutlooksRequest{}},
		{[]string{"outlook", "g1"}, &v.GetGoalOutlookRequest{GoalId: "g1"}},
		{[]string{"outlook", "g1", "--pace=480"}, &v.GetGoalOutlookRequest{GoalId: "g1", PaceMinutesPerWeek: proto.Int64(480)}},
	} {
		got := sent(tc.args[0], tc.args[1:]...)
		require.True(t, proto.Equal(tc.want, got), "%s sent %v", tc.args[0], got)
	}
}
