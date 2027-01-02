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
	v "github.com/vrooli/vrooli/packages/proto/gen/go/personal-planner/v1/review"
	gc "github.com/vrooli/vrooli/packages/proto/gen/go/personal-planner/v1/review/review_v1connect"
)

func TestReviewNumericFlagsAtCommandBoundary(t *testing.T) {
	wire := make(chan any, 16)
	observer := connect.UnaryInterceptorFunc(func(_ connect.UnaryFunc) connect.UnaryFunc {
		return func(_ context.Context, request connect.AnyRequest) (connect.AnyResponse, error) {
			wire <- request.Any()
			return nil, connect.NewError(connect.CodeInvalidArgument, nil)
		}
	})
	_, handler := gc.NewReviewServiceHandler(&gc.UnimplementedReviewServiceHandler{}, connect.WithInterceptors(observer))
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	t.Setenv("PLANNER_NUMERIC_TEST_CONFIG", t.TempDir())
	core, err := cliapp.NewScenarioApp(cliapp.ScenarioOptions{
		Name: "review-numeric-fixture", DefaultAPIBase: server.URL,
		ConfigDirEnvVars: []string{"PLANNER_NUMERIC_TEST_CONFIG"}, TokenEnvVars: []string{"PLANNER_NUMERIC_TEST_TOKEN"},
	})
	require.NoError(t, err)
	manifest, err := os.ReadFile("../../manifest.json")
	require.NoError(t, err)
	group, err := Register(core, manifest)
	require.NoError(t, err)
	call := func(name string, args ...string) error {
		t.Helper()
		for _, command := range group.Subcommands {
			if command.Name == name {
				ctx, err := cliapp.NewTestRunContextFromArgs(command.Args, args, core, io.Discard, io.Discard)
				require.NoError(t, err)
				return command.RunCtx(ctx)
			}
		}
		t.Fatalf("unknown review command %q", name)
		return nil
	}
	require.ErrorContains(t, call("learning", "--window-days=4294967296"), "window-days")
	require.ErrorContains(t, call("decide-learning", "--offer-id=offer", "--choice=accept", "--window-days=-2147483649",
		"--expected-profile-revision=2", "--idempotency-key=retry"), "window-days")
	require.ErrorContains(t, call("confirm-learning", "--work-item-id=work", "--expected-actual-revision=9223372036854775808"), "expected-actual-revision")
	require.Empty(t, wire, "invalid input must stop before the Review RPC")

	require.ErrorContains(t, call("learning"), "invalid_argument")
	require.Len(t, wire, 1)
	require.Zero(t, (<-wire).(*v.GetLearningReviewRequest).WindowDays)

	require.ErrorContains(t, call("decide-learning", "--offer-id=offer", "--choice=accept", "--window-days=0",
		"--expected-profile-revision=9223372036854775807", "--idempotency-key=retry"), "invalid_argument")
	require.Len(t, wire, 1)
	decide := (<-wire).(*v.DecideLearningAdjustmentRequest)
	require.Zero(t, decide.WindowDays)
	require.EqualValues(t, int64(9223372036854775807), decide.ExpectedProfileRevision)
	require.Equal(t, "retry", decide.IdempotencyKey)

	require.ErrorContains(t, call("confirm-learning", "--work-item-id=work", "--changed-scope"), "invalid_argument")
	require.Len(t, wire, 1)
	confirm := (<-wire).(*v.RecordLearningEvidenceRequest)
	require.True(t, confirm.ChangedScope)
	require.Zero(t, confirm.ExpectedActualRevision)
	require.Zero(t, confirm.ExpectedEvidenceRevision)
}
