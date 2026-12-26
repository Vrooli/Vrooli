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
	v "github.com/vrooli/vrooli/packages/proto/gen/go/personal-planner/v1/calendar"
	vc "github.com/vrooli/vrooli/packages/proto/gen/go/personal-planner/v1/calendar/calendar_v1connect"
)

func TestCalendarNumericFlagsAtCommandBoundary(t *testing.T) {
	wire := make(chan any, 16)
	observer := connect.UnaryInterceptorFunc(func(_ connect.UnaryFunc) connect.UnaryFunc {
		return func(_ context.Context, request connect.AnyRequest) (connect.AnyResponse, error) {
			wire <- request.Any()
			return nil, connect.NewError(connect.CodeInvalidArgument, nil)
		}
	})
	_, handler := vc.NewCalendarServiceHandler(&vc.UnimplementedCalendarServiceHandler{}, connect.WithInterceptors(observer))
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	t.Setenv("PLANNER_NUMERIC_TEST_CONFIG", t.TempDir())
	core, err := cliapp.NewScenarioApp(cliapp.ScenarioOptions{
		Name: "calendar-numeric-fixture", DefaultAPIBase: server.URL,
		ConfigDirEnvVars: []string{"PLANNER_NUMERIC_TEST_CONFIG"}, TokenEnvVars: []string{"PLANNER_NUMERIC_TEST_TOKEN"},
	})
	require.NoError(t, err)
	manifest, err := os.ReadFile("../../manifest.json")
	require.NoError(t, err)
	group, err := Register(core, manifest)
	require.NoError(t, err)
	call := func(t *testing.T, name string, args ...string) error {
		t.Helper()
		for _, command := range group.Subcommands {
			if command.Name == name {
				ctx, err := cliapp.NewTestRunContextFromArgs(command.Args, args, core, io.Discard, io.Discard)
				require.NoError(t, err)
				return command.RunCtx(ctx)
			}
		}
		t.Fatalf("unknown calendar command %q", name)
		return nil
	}

	for _, test := range []struct {
		command string
		flags   []string
		invalid string
	}{
		{"assign-day", []string{"--work-item-id=work", "--date=2026-12-04", "--duration-minutes=4294967326", "--idempotency-key=retry"}, "duration-minutes"},
		{"carry-forward", []string{"--allocation-id=allocation", "--target-date=2026-12-04", "--start-minute=4294967295"}, "start-minute"},
		{"preview-placement", []string{"--work-item-id=work", "--date=2026-12-04", "--start-minute=-2147483649", "--duration-minutes=30"}, "start-minute"},
		{"preview-placement", []string{"--work-item-id=work", "--date=2026-12-04", "--start-minute=0", "--duration-minutes=2147483648"}, "duration-minutes"},
		{"create-routine", []string{"--title=Check", "--kind=fixed", "--timezone=UTC", "--start-date=2026-12-04", "--weekdays-json=[5]", "--start-minute=0", "--duration-minutes=30", "--frequency-per-week=4294967297"}, "frequency-per-week"},
		{"reschedule-routine-occurrence", []string{"--routine-id=routine", "--date=2026-12-04", "--start-minute=4294967296", "--revision=2"}, "start-minute"},
		{"preview-schedule", []string{"--date=2026-12-04", "--start-minute=0", "--work-items-json=[\"work\"]", "--horizon-days=0"}, "horizon-days"},
		{"start-schedule-preview", []string{"--request-key=key", "--date=2026-12-04", "--start-minute=0", "--work-items-json=[\"work\"]", "--horizon-days=4294967297"}, "horizon-days"},
		{"apply-placement", []string{"--proposal-id=proposal", "--revision=9223372036854775808", "--idempotency-key=retry"}, "revision"},
	} {
		t.Run(test.command+"/"+test.invalid, func(t *testing.T) {
			require.ErrorContains(t, call(t, test.command, test.flags...), test.invalid)
			require.Empty(t, wire, "invalid input must stop before the Calendar RPC")
		})
	}
	require.ErrorContains(t, call(t, "carry-forward", "--allocation-id=allocation", "--target-date=2026-12-04", "--start-minute=-1"), "invalid_argument")
	require.Len(t, wire, 1)
	require.EqualValues(t, -1, (<-wire).(*v.CarryForwardAllocationRequest).GetStartMinutes())

	require.ErrorContains(t, call(t, "create-routine", "--title=Check", "--kind=fixed", "--timezone=UTC", "--start-date=2026-12-04",
		"--weekdays-json=[5]", "--start-minute=0", "--duration-minutes=30"), "invalid_argument")
	require.Len(t, wire, 1)
	routine := (<-wire).(*v.CreateRoutineRequest)
	require.EqualValues(t, 1, routine.FrequencyPerWeek)
	require.Zero(t, routine.StartMinute)

	require.ErrorContains(t, call(t, "preview-schedule", "--date=2026-12-04", "--start-minute=0", "--work-items-json=[\"work\"]"), "invalid_argument")
	require.Len(t, wire, 1)
	require.Zero(t, (<-wire).(*v.PreviewScheduleRequest).HorizonDays)

	require.ErrorContains(t, call(t, "preview-placement", "--work-item-id=work", "--date=2026-12-04", "--start-minute=2147483647", "--duration-minutes=30"), "invalid_argument")
	require.Len(t, wire, 1)
	require.EqualValues(t, 2147483647, (<-wire).(*v.PreviewAllocationRequest).StartMinutes, "the API retains range validation")

	require.ErrorContains(t, call(t, "apply-placement", "--proposal-id=proposal", "--revision=9223372036854775807", "--idempotency-key=retry"), "invalid_argument")
	require.Len(t, wire, 1)
	apply := (<-wire).(*v.ApplyAllocationProposalRequest)
	require.EqualValues(t, int64(9223372036854775807), apply.ExpectedRevision)
	require.Equal(t, "retry", apply.IdempotencyKey)
}
