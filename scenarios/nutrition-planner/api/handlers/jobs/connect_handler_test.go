package jobs

import (
	"context"
	"net/http/httptest"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/gorilla/mux"
	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/databasetest"
	"github.com/vrooli/api-core/schedule"
	v1 "github.com/vrooli/vrooli/packages/proto/gen/go/nutrition-planner/v1/jobs"
	jobsconnect "github.com/vrooli/vrooli/packages/proto/gen/go/nutrition-planner/v1/jobs/jobs_v1connect"
	"google.golang.org/protobuf/proto"

	"nutrition-planner/internal/entitlements"
	internal "nutrition-planner/internal/jobs"
	"nutrition-planner/internal/workspace"
)

type jobsFixture struct {
	client       jobsconnect.JobsServiceClient
	store        *internal.WeeklyStore
	entitlements entitlements.Repository
	clock        *schedule.Fake
	home, demo   string
	restricted   string
}

func mountJobs(t *testing.T, withWeekly bool) jobsFixture {
	t.Helper()
	ctx := context.Background()
	db := databasetest.NewSQLite(t)
	for _, schema := range []string{workspace.Schema(), Schema(), entitlements.Schema()} {
		_, err := db.ExecContext(ctx, schema)
		require.NoError(t, err)
	}
	clock := schedule.NewFake(time.Date(2026, 11, 30, 13, 0, 0, 0, time.UTC))
	workspaces := workspace.NewService(workspace.NewSQLiteRepository(db, clock))
	createWorkspace := func(name, owner string) string {
		t.Helper()
		ws, err := workspaces.Create(ctx, workspace.CreateInput{Name: name, OwnerSubject: owner})
		require.NoError(t, err)
		return ws.ID
	}
	fixture := jobsFixture{
		clock: clock, entitlements: entitlements.NewSQLiteRepository(db),
		home: createWorkspace("Home", workspace.LocalOwnerSubject), demo: createWorkspace("Demo", workspace.LocalOwnerSubject),
		restricted: createWorkspace("Foreign", "another-owner"),
	}
	repo := internal.NewSQLiteRepository(db, clock)
	router := mux.NewRouter()
	if withWeekly {
		fixture.store = internal.NewWeeklyStore(db)
		NewConnectHandler(repo, workspaces, nil, fixture.entitlements).ModuleWithWeekly(fixture.store, clock).Mount(router)
	} else {
		Module(repo, workspaces, nil, fixture.entitlements).Mount(router)
	}
	server := httptest.NewServer(router)
	t.Cleanup(server.Close)
	fixture.client = jobsconnect.NewJobsServiceClient(server.Client(), server.URL)
	return fixture
}

func TestMountedJobLifecycleRetainsInputsAndChargesRetriesOnce(t *testing.T) {
	ctx := context.Background()
	f := mountJobs(t, false)
	_, err := f.entitlements.ApplyEvent(ctx, f.home, entitlements.Event{
		ID: "budget", Version: 1, OptionalCompute: true, MonthlyLimit: 5,
	})
	require.NoError(t, err)

	input := &v1.CreateJobRequest{
		WorkspaceId: f.home, Type: "research", DedupKey: "label-review", BudgetUnits: 2,
		InputRevisions: []string{"recipe:rice:3", "catalog:rice:7"}, Provider: "review-provider",
	}
	create := func(req *v1.CreateJobRequest) *v1.Job {
		t.Helper()
		response, err := f.client.CreateJob(ctx, connect.NewRequest(req))
		require.NoError(t, err)
		return response.Msg.Job
	}
	queued := create(input)
	require.NotEmpty(t, queued.Id)
	require.Equal(t, "queued", queued.State)
	require.Equal(t, input.InputRevisions, queued.InputRevisions)
	require.True(t, proto.Equal(queued, create(input)))
	state, err := f.entitlements.Get(ctx, f.home)
	require.NoError(t, err)
	require.EqualValues(t, 2, state.Used)

	conflicting := proto.CloneOf(input)
	conflicting.InputRevisions = []string{"recipe:rice:4"}
	_, err = f.client.CreateJob(ctx, connect.NewRequest(conflicting))
	require.Equal(t, connect.CodeAlreadyExists, connect.CodeOf(err))
	unaffordable := proto.CloneOf(input)
	unaffordable.DedupKey, unaffordable.BudgetUnits = "over-budget", 4
	_, err = f.client.CreateJob(ctx, connect.NewRequest(unaffordable))
	require.Equal(t, connect.CodeResourceExhausted, connect.CodeOf(err))
	invalid := proto.CloneOf(input)
	invalid.DedupKey, invalid.BudgetUnits = "", 0
	_, err = f.client.CreateJob(ctx, connect.NewRequest(invalid))
	require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))

	transition := func(workspaceID, state string, attempts int32, ref string) (*v1.Job, error) {
		t.Helper()
		response, err := f.client.TransitionJob(ctx, connect.NewRequest(&v1.TransitionJobRequest{
			WorkspaceId: workspaceID, Id: queued.Id, NextState: state, Provider: "review-provider",
			Attempts: attempts, ResultReference: ref,
		}))
		if err != nil {
			return nil, err
		}
		return response.Msg.Job, nil
	}
	_, err = transition(f.demo, "running", 1, "")
	require.Equal(t, connect.CodeFailedPrecondition, connect.CodeOf(err))
	_, err = transition(f.home, "succeeded", 1, "")
	require.Equal(t, connect.CodeFailedPrecondition, connect.CodeOf(err))
	running, err := transition(f.home, "running", 1, "")
	require.NoError(t, err)
	require.Equal(t, "running", running.State)
	require.EqualValues(t, 1, running.Attempts)
	waiting, err := transition(f.home, "waiting_for_review", 0, "proposal:rice-label")
	require.NoError(t, err)
	require.Equal(t, "waiting_for_review", waiting.State)
	require.Equal(t, "proposal:rice-label", waiting.ResultReference)
	require.EqualValues(t, 1, waiting.Attempts)
	require.Equal(t, input.InputRevisions, waiting.InputRevisions)

	_, err = f.client.CancelJob(ctx, connect.NewRequest(&v1.CancelJobRequest{WorkspaceId: f.demo, Id: queued.Id}))
	require.Equal(t, connect.CodeFailedPrecondition, connect.CodeOf(err))
	canceled, err := f.client.CancelJob(ctx, connect.NewRequest(&v1.CancelJobRequest{WorkspaceId: f.home, Id: queued.Id}))
	require.NoError(t, err)
	require.Equal(t, "canceled", canceled.Msg.Job.State)
	list, err := f.client.ListJobs(ctx, connect.NewRequest(&v1.ListJobsRequest{WorkspaceId: f.home}))
	require.NoError(t, err)
	require.Len(t, list.Msg.Jobs, 1)
	require.True(t, proto.Equal(canceled.Msg.Job, list.Msg.Jobs[0]))
	otherJobs, err := f.client.ListJobs(ctx, connect.NewRequest(&v1.ListJobsRequest{WorkspaceId: f.demo}))
	require.NoError(t, err)
	require.Empty(t, otherJobs.Msg.Jobs)
	for _, test := range []struct {
		workspace string
		code      connect.Code
	}{{"", connect.CodeInvalidArgument}, {"missing", connect.CodeNotFound}, {f.restricted, connect.CodePermissionDenied}} {
		_, err := f.client.ListJobs(ctx, connect.NewRequest(&v1.ListJobsRequest{WorkspaceId: test.workspace}))
		require.Equal(t, test.code, connect.CodeOf(err))
	}

	_, err = f.client.GetWeeklyDraftStatus(ctx, connect.NewRequest(&v1.GetWeeklyDraftStatusRequest{WorkspaceId: f.home}))
	require.Equal(t, connect.CodeUnavailable, connect.CodeOf(err))
}

func TestMountedWeeklyDraftPublishesAndDismissesTheScopedProposal(t *testing.T) {
	ctx := context.Background()
	f := mountJobs(t, true)
	status := func(workspaceID string) *v1.GetWeeklyDraftStatusResponse {
		t.Helper()
		response, err := f.client.GetWeeklyDraftStatus(ctx, connect.NewRequest(&v1.GetWeeklyDraftStatusRequest{WorkspaceId: workspaceID}))
		require.NoError(t, err)
		return response.Msg
	}
	initial := status(f.home)
	require.False(t, initial.Schedule.Enabled)
	require.Nil(t, initial.LatestDraft)

	update := func(cfg *v1.WeeklyDraftSchedule) (*connect.Response[v1.GetWeeklyDraftStatusResponse], error) {
		return f.client.UpdateWeeklyDraftSchedule(ctx, connect.NewRequest(&v1.UpdateWeeklyDraftScheduleRequest{WorkspaceId: f.home, Schedule: cfg}))
	}
	_, err := update(nil)
	require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))
	_, err = update(&v1.WeeklyDraftSchedule{Enabled: true, Weekday: 1, LocalTime: "09:00", Timezone: "Local"})
	require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))
	require.False(t, status(f.home).Schedule.Enabled)
	cfg := &v1.WeeklyDraftSchedule{Enabled: true, Weekday: 1, LocalTime: "09:00", Timezone: "America/New_York"}
	enabled, err := update(cfg)
	require.NoError(t, err)
	require.True(t, proto.Equal(cfg, enabled.Msg.Schedule))
	require.Nil(t, enabled.Msg.LatestDraft)

	const payload = `{"occurrences":[{"date":"2026-12-01","slotName":"dinner","recipeId":"rice","recipeRevision":3}]}`
	called := 0
	generate := func(_ context.Context, workspaceID string, dates []string) (string, int64, error) {
		called++
		require.Equal(t, f.home, workspaceID)
		require.Equal(t, []string{"2026-12-01", "2026-12-02", "2026-12-03", "2026-12-04", "2026-12-05", "2026-12-06", "2026-12-07"}, dates)
		return payload, 17, nil
	}
	require.NoError(t, f.store.RunDue(ctx, f.clock.Now(), generate))
	require.Zero(t, called)
	f.clock.Advance(time.Hour)
	require.NoError(t, f.store.RunDue(ctx, f.clock.Now(), generate))
	require.Equal(t, 1, called)
	proposal := status(f.home).LatestDraft
	want := &v1.WeeklyDraftProposal{Period: "2026-11-30", FromDate: "2026-12-01", ToDate: "2026-12-07", BaseRevision: 17, DraftJson: payload}
	require.Truef(t, proto.Equal(want, proposal), "received %v", proposal)
	require.Nil(t, status(f.demo).LatestDraft)
	require.False(t, status(f.demo).Schedule.Enabled)
	_, err = f.client.GetWeeklyDraftStatus(ctx, connect.NewRequest(&v1.GetWeeklyDraftStatusRequest{WorkspaceId: f.restricted}))
	require.Equal(t, connect.CodePermissionDenied, connect.CodeOf(err))

	dismiss := func(workspaceID, period string) (*connect.Response[v1.GetWeeklyDraftStatusResponse], error) {
		return f.client.DismissWeeklyDraft(ctx, connect.NewRequest(&v1.DismissWeeklyDraftRequest{WorkspaceId: workspaceID, Period: period}))
	}
	_, err = dismiss(f.home, "next week")
	require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))
	_, err = dismiss(f.demo, proposal.Period)
	require.NoError(t, err)
	require.True(t, proto.Equal(want, status(f.home).LatestDraft))
	_, err = dismiss(f.home, "2026-12-07")
	require.NoError(t, err)
	require.True(t, proto.Equal(want, status(f.home).LatestDraft))

	dismissed, err := dismiss(f.home, proposal.Period)
	require.NoError(t, err)
	require.Nil(t, dismissed.Msg.LatestDraft)
	require.True(t, dismissed.Msg.Schedule.Enabled)
	require.NoError(t, f.store.RunDue(ctx, f.clock.Now(), generate))
	require.Equal(t, 1, called)
	require.Nil(t, status(f.home).LatestDraft)
	cfg.Enabled = false
	disabled, err := update(cfg)
	require.NoError(t, err)
	require.False(t, disabled.Msg.Schedule.Enabled)
	require.False(t, status(f.home).Schedule.Enabled)
}
