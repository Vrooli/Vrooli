package calendar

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

	v "github.com/vrooli/vrooli/packages/proto/gen/go/personal-planner/v1/calendar"
	vc "github.com/vrooli/vrooli/packages/proto/gen/go/personal-planner/v1/calendar/calendar_v1connect"
)

// The generated calendar commands carry their flags into the typed request.
func TestGeneratedCalendarCommandsFillTheirRequests(t *testing.T) {
	wire := make(chan proto.Message, 1)
	observer := connect.UnaryInterceptorFunc(func(_ connect.UnaryFunc) connect.UnaryFunc {
		return func(_ context.Context, request connect.AnyRequest) (connect.AnyResponse, error) {
			wire <- request.Any().(proto.Message)
			return nil, connect.NewError(connect.CodeUnavailable, nil)
		}
	})
	_, handler := vc.NewCalendarServiceHandler(&vc.UnimplementedCalendarServiceHandler{}, connect.WithInterceptors(observer))
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	t.Setenv("PLANNER_BINDINGS_TEST_CONFIG", t.TempDir())
	core, err := cliapp.NewScenarioApp(cliapp.ScenarioOptions{Name: "calendar-bindings-fixture", DefaultAPIBase: server.URL,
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
		t.Fatalf("unknown calendar command %q", name)
		return nil
	}
	fyi, color, muted := v.CalendarSourceKind_CALENDAR_SOURCE_KIND_FYI, "family", true
	for _, tc := range []struct {
		args []string
		want proto.Message
	}{
		{[]string{"day-capacity", "--start-date=2026-12-01", "--end-date=2026-12-07"}, &v.ListDayCapacityRequest{StartLocalDate: "2026-12-01", EndLocalDate: "2026-12-07"}},
		{[]string{"feed", "--start-date=2026-12-01", "--end-date=2026-12-01"}, &v.ListCalendarFeedRequest{StartLocalDate: "2026-12-01", EndLocalDate: "2026-12-01"}},
		{[]string{"sources"}, &v.ListCalendarSourcesRequest{}},
		{[]string{"update-source", "--id=calendar:conn:family", "--revision=2", "--kind=fyi", "--color=family", "--muted=true"},
			&v.UpdateCalendarSourceRequest{Id: "calendar:conn:family", ExpectedRevision: 2, Kind: &fyi, ColorToken: &color, Muted: &muted}},
		{[]string{"suggest-slots", `--items-json=[{"workItemId":"w1","notAfterDate":"2026-12-04"},{"durationMinutes":30}]`, "--from-date=2026-12-01", "--limit=5"},
			&v.SuggestSlotsRequest{Items: []*v.SlotRequest{{WorkItemId: "w1", NotAfterDate: "2026-12-04"}, {DurationMinutes: 30}}, FromLocalDate: "2026-12-01", Limit: 5}},
		{[]string{"update-routine", "--routine-id=r1", "--revision=3", "--title=Run", "--kind=fixed", "--timezone=UTC", "--start-date=2026-12-01",
			"--weekdays-json=[2,4]", "--start-minute=420", "--duration-minutes=30"},
			&v.UpdateRoutineRequest{RoutineId: "r1", ExpectedRevision: 3, Title: "Run", Kind: "fixed", Timezone: "UTC", StartDate: "2026-12-01", Weekdays: []int32{2, 4}, StartMinute: 420, DurationMinutes: 30}},
		{[]string{"end-routine", "--routine-id=r1", "--revision=4", "--last-date=2026-12-31"}, &v.EndRoutineRequest{RoutineId: "r1", ExpectedRevision: 4, LastDate: "2026-12-31"}},
		{[]string{"delete-routine", "--routine-id=r1", "--revision=5"}, &v.DeleteRoutineRequest{RoutineId: "r1", ExpectedRevision: 5}},
		{[]string{"undo-delete-routine", "--undo-token=tok"}, &v.UndoDeleteRoutineRequest{UndoToken: "tok"}},
	} {
		got := sent(tc.args[0], tc.args[1:]...)
		require.True(t, proto.Equal(tc.want, got), "%s sent %v", tc.args[0], got)
	}
}
