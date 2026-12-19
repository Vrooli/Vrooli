package main

import (
	"os"
	"os/exec"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/require"
	calv1 "github.com/vrooli/vrooli/packages/proto/gen/go/personal-planner/v1/calendar"
	calconnect "github.com/vrooli/vrooli/packages/proto/gen/go/personal-planner/v1/calendar/calendar_v1connect"
	workv1 "github.com/vrooli/vrooli/packages/proto/gen/go/personal-planner/v1/work"
	workconnect "github.com/vrooli/vrooli/packages/proto/gen/go/personal-planner/v1/work/work_v1connect"
	"google.golang.org/protobuf/proto"
)

func TestWorkSessionPolicyPrivateWorkspace(t *testing.T) {
	key, config := workspaceJWTConfiguration(t)
	expires := time.Now().Add(time.Hour)
	owner := workspaceJWT(t, key, "session-policy-owner", testAudience, expires)
	other := workspaceJWT(t, key, "session-policy-other", testAudience, expires)
	root := t.TempDir()
	server, stop := openWorkspaceRuntime(t, root, config)
	t.Cleanup(stop)
	ctx := t.Context()
	client := workconnect.NewWorkServiceClient(server.Client(), server.URL)
	created, err := client.CreateWorkItem(ctx, workspaceRequest(&workv1.CreateWorkItemRequest{Title: "Prepare the review", RemainingMinutes: 110}, owner))
	require.NoError(t, err)
	id := created.Msg.WorkItem.Id
	get := &workv1.GetWorkSessionPolicyRequest{WorkItemId: id}
	legacy, err := client.GetWorkSessionPolicy(ctx, workspaceRequest(get, owner))
	require.NoError(t, err)
	require.Zero(t, legacy.Msg.Revision)
	require.Nil(t, legacy.Msg.Policy)

	set := &workv1.SetWorkSessionPolicyRequest{WorkItemId: id, Change: &workv1.SetWorkSessionPolicyRequest_Policy{Policy: &workv1.SessionPolicy{
		AllowSplit: true, MinimumMinutes: 25, PreferredMinutes: 60, SetupMinutes: 5, AllowShortFinal: true,
	}}}
	_, err = client.SetWorkSessionPolicy(ctx, workspaceRequest(set, owner))
	require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err), "missing revision must differ from zero")
	set.ExpectedRevision = proto.Int64(0)
	_, err = client.GetWorkSessionPolicy(ctx, workspaceRequest(get, other))
	require.Equal(t, connect.CodeNotFound, connect.CodeOf(err))
	_, err = client.SetWorkSessionPolicy(ctx, workspaceRequest(set, other))
	require.Equal(t, connect.CodeNotFound, connect.CodeOf(err))
	invalid := proto.CloneOf(set)
	invalid.GetPolicy().MaximumMinutes = 59
	_, err = client.SetWorkSessionPolicy(ctx, workspaceRequest(invalid, owner))
	require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))

	results := make(chan error, 2)
	for range 2 {
		go func() {
			_, err := client.SetWorkSessionPolicy(ctx, workspaceRequest(proto.CloneOf(set), owner))
			results <- err
		}()
	}
	var conflicts int
	for range 2 {
		if err := <-results; err != nil {
			require.Equal(t, connect.CodeAborted, connect.CodeOf(err))
			conflicts++
		}
	}
	require.Equal(t, 1, conflicts)

	stop()
	reopened, cleanup := openWorkspaceRuntime(t, root, config)
	t.Cleanup(cleanup)
	client = workconnect.NewWorkServiceClient(reopened.Client(), reopened.URL)
	current, err := client.GetWorkSessionPolicy(ctx, workspaceRequest(get, owner))
	require.NoError(t, err)
	require.EqualValues(t, 1, current.Msg.Revision)
	require.True(t, proto.Equal(set.GetPolicy(), current.Msg.Policy))

	clear := &workv1.SetWorkSessionPolicyRequest{WorkItemId: id, ExpectedRevision: proto.Int64(1), Change: &workv1.SetWorkSessionPolicyRequest_Clear{Clear: false}}
	_, err = client.SetWorkSessionPolicy(ctx, workspaceRequest(clear, owner))
	require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))
	if cli := os.Getenv("PLANNER_PRIVATE_TEST_CLI"); cli != "" {
		run := func(args ...string) string {
			t.Helper()
			cmd := exec.CommandContext(ctx, cli, append([]string{"--api-base", reopened.URL, "work"}, args...)...)
			cmd.Env = []string{"PATH=" + os.Getenv("PATH"), "PERSONAL_PLANNER_CONFIG_DIR=" + t.TempDir(), "PERSONAL_PLANNER_API_TOKEN=" + owner}
			out, err := cmd.CombinedOutput()
			require.NoError(t, err, "%s", out)
			return string(out)
		}
		require.Contains(t, run("session-policy", id), "revision 1")
		require.Contains(t, run("set-session-policy", id, "--revision", "1", "--policy-json", `{"minimumMinutes":20,"preferredMinutes":25,"maximumMinutes":30}`), "revision 2")
		require.Contains(t, run("set-session-policy", id, "--revision", "2", "--clear"), "revision 3")
	} else {
		clear.Change = &workv1.SetWorkSessionPolicyRequest_Clear{Clear: true}
		cleared, err := client.SetWorkSessionPolicy(ctx, workspaceRequest(clear, owner))
		require.NoError(t, err)
		require.EqualValues(t, 2, cleared.Msg.Revision)
		require.Nil(t, cleared.Msg.Policy)
	}
	cleared, err := client.GetWorkSessionPolicy(ctx, workspaceRequest(get, owner))
	require.NoError(t, err)
	require.GreaterOrEqual(t, cleared.Msg.Revision, int64(2))
	require.Nil(t, cleared.Msg.Policy)
	_, err = client.SetWorkSessionPolicy(ctx, workspaceRequest(set, owner))
	require.Equal(t, connect.CodeAborted, connect.CodeOf(err), "clear must not reuse revision zero")
}

// [REQ:PLAN-P0-004] Saved Work rules are a revisioned input to signed Calendar commands.
func TestSavedWorkSessionRulesDriveCalendarAcrossRestart(t *testing.T) {
	key, config := workspaceJWTConfiguration(t)
	owner := workspaceJWT(t, key, "calendar-session-rules-owner", testAudience, time.Now().Add(time.Hour))
	root := t.TempDir()
	server, stop := openWorkspaceRuntime(t, root, config)
	t.Cleanup(stop)
	ctx := t.Context()
	work := workconnect.NewWorkServiceClient(server.Client(), server.URL)
	created, err := work.CreateWorkItem(ctx, workspaceRequest(&workv1.CreateWorkItemRequest{Title: "Prepare the signed fixture", RemainingMinutes: 90}, owner))
	require.NoError(t, err)
	id := created.Msg.GetWorkItem().GetId()
	policy := &workv1.SetWorkSessionPolicyRequest{WorkItemId: id, ExpectedRevision: proto.Int64(0), Change: &workv1.SetWorkSessionPolicyRequest_Policy{
		Policy: &workv1.SessionPolicy{AllowSplit: true, MinimumMinutes: 25, PreferredMinutes: 25, MaximumMinutes: 35, SetupMinutes: 5, AllowShortFinal: true},
	}}
	_, err = work.SetWorkSessionPolicy(ctx, workspaceRequest(policy, owner))
	require.NoError(t, err)
	workEveryDay(t, server, owner)
	stop()
	reopened, stopped := openWorkspaceRuntime(t, root, config)
	t.Cleanup(stopped)
	work = workconnect.NewWorkServiceClient(reopened.Client(), reopened.URL)
	calendar := calconnect.NewCalendarServiceClient(reopened.Client(), reopened.URL)
	date := time.Now().UTC().AddDate(0, 0, 1).Format(time.DateOnly)
	request := &calv1.PreviewScheduleRequest{LocalDate: date, StartMinutes: 540, WorkItemIds: []string{id}}
	first, err := calendar.PreviewSchedule(ctx, workspaceRequest(request, owner))
	require.NoError(t, err)
	require.Len(t, first.Msg.GetProposal().GetPlacements(), 4)
	require.EqualValues(t, 15, first.Msg.GetProposal().GetPlacements()[3].GetDurationMinutes())
	policy.ExpectedRevision = proto.Int64(1)
	policy.GetPolicy().AllowShortFinal = false
	_, err = work.SetWorkSessionPolicy(ctx, workspaceRequest(policy, owner))
	require.NoError(t, err)
	apply := &calv1.ApplyScheduleProposalRequest{ProposalId: first.Msg.GetProposal().GetId(), ExpectedRevision: first.Msg.GetProposal().GetBaseRevision(), IdempotencyKey: "signed-policy-apply"}
	_, err = calendar.ApplyScheduleProposal(ctx, workspaceRequest(apply, owner))
	require.Equal(t, connect.CodeAborted, connect.CodeOf(err))
	require.Contains(t, err.Error(), "Session rules changed")
	before, err := calendar.ListTodayAllocations(ctx, workspaceRequest(&calv1.ListTodayAllocationsRequest{LocalDate: date}, owner))
	require.NoError(t, err)
	require.Empty(t, before.Msg.GetAllocations())
	refreshed, err := calendar.PreviewSchedule(ctx, workspaceRequest(request, owner))
	require.NoError(t, err)
	require.Len(t, refreshed.Msg.GetProposal().GetPlacements(), 3)
	apply.ProposalId, apply.ExpectedRevision = refreshed.Msg.GetProposal().GetId(), refreshed.Msg.GetProposal().GetBaseRevision()
	accepted, err := calendar.ApplyScheduleProposal(ctx, workspaceRequest(apply, owner))
	require.NoError(t, err)
	require.Len(t, accepted.Msg.GetAllocations(), 3)
	day, err := calendar.ListTodayAllocations(ctx, workspaceRequest(&calv1.ListTodayAllocationsRequest{LocalDate: date}, owner))
	require.NoError(t, err)
	require.EqualValues(t, 90, day.Msg.GetPlannedMinutes())
	require.EqualValues(t, 105, day.Msg.GetTimedOccupancyMinutes())
	t.Log("Signed runtime reload used the saved rule by default; changing final-short permission rejected old apply and accepted 90 work / 105 occupied from the refreshed plan")
}
