package review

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

	v "github.com/vrooli/vrooli/packages/proto/gen/go/personal-planner/v1/review"
	gc "github.com/vrooli/vrooli/packages/proto/gen/go/personal-planner/v1/review/review_v1connect"
)

// The generated review commands carry their flags into the typed request.
func TestGeneratedReviewCommandsFillTheirRequests(t *testing.T) {
	wire := make(chan proto.Message, 1)
	observer := connect.UnaryInterceptorFunc(func(_ connect.UnaryFunc) connect.UnaryFunc {
		return func(_ context.Context, request connect.AnyRequest) (connect.AnyResponse, error) {
			wire <- request.Any().(proto.Message)
			return nil, connect.NewError(connect.CodeUnavailable, nil)
		}
	})
	_, handler := gc.NewReviewServiceHandler(&gc.UnimplementedReviewServiceHandler{}, connect.WithInterceptors(observer))
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	t.Setenv("PLANNER_BINDINGS_TEST_CONFIG", t.TempDir())
	core, err := cliapp.NewScenarioApp(cliapp.ScenarioOptions{Name: "review-bindings-fixture", DefaultAPIBase: server.URL,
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
		t.Fatalf("unknown review command %q", name)
		return nil
	}
	for _, tc := range []struct {
		args []string
		want proto.Message
	}{
		{[]string{"close-day", "--date=2026-12-18", "--text=Good day."}, &v.CloseDayRequest{LocalDate: "2026-12-18", ReflectionText: "Good day."}},
		{[]string{"estimate-ratios", "--weeks=8"}, &v.ListEstimateRatiosRequest{Weeks: 8}},
		{[]string{"set-estimate-padding", `--choices-json=[{"kind":"errand","enabled":true},{"kind":"deep","dismissOffer":true}]`, "--revision=2"},
			&v.SetEstimatePaddingRequest{Choices: []*v.EstimatePaddingChoice{{Kind: "errand", Enabled: true}, {Kind: "deep", DismissOffer: true}}, ExpectedRevision: 2}},
		{[]string{"set-priorities", "--date=2026-12-14", `--items-json=[{"kind":"goal","id":"g1"}]`, "--revision=0"},
			&v.SetWeeklyPrioritiesRequest{LocalDate: "2026-12-14", Items: []*v.WeeklyPriority{{Kind: "goal", Id: "g1"}}}},
		{[]string{"set-reminders", `--settings-json={"enabled":true,"choices":[{"category":"weekly-review","on":true,"weekday":7,"minute":1080}],"mutedAppIds":["nutrition-planner"]}`, "--revision=1"},
			&v.SetReminderSettingsRequest{Settings: &v.ReminderSettings{Enabled: true, Choices: []*v.ReminderChoice{{Category: "weekly-review", On: true, Weekday: 7, Minute: 1080}},
				MutedAppIds: []string{"nutrition-planner"}}, ExpectedRevision: 1}},
		{[]string{"reminders"}, &v.GetReminderSettingsRequest{}},
		{[]string{"due-reminders"}, &v.ListDueRemindersRequest{}},
	} {
		got := sent(tc.args[0], tc.args[1:]...)
		require.True(t, proto.Equal(tc.want, got), "%s sent %v", tc.args[0], got)
	}
}
