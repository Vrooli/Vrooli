package supplement_test

import (
	"database/sql"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/gorilla/mux"
	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/schedule"
	v1 "github.com/vrooli/vrooli/packages/proto/gen/go/nutrition-planner/v1/supplement"
	"github.com/vrooli/vrooli/packages/proto/gen/go/nutrition-planner/v1/supplement/supplement_v1connect"
	"google.golang.org/protobuf/proto"
	_ "modernc.org/sqlite"

	"nutrition-planner/handlers/supplement"
	"nutrition-planner/internal/workspace"
)

func TestSupplementConfirmationAndPauseRetainHistoricalRevisionThroughConnect(t *testing.T) {
	ctx := t.Context()
	now := time.Date(2026, 11, 30, 12, 0, 0, 0, time.UTC)
	clock := schedule.NewFake(now)
	db, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "supplements.db"))
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	for _, schema := range []string{workspace.Schema(), supplement.Schema()} {
		_, err := db.ExecContext(ctx, schema)
		require.NoError(t, err)
	}
	workspaces := workspace.NewService(workspace.NewSQLiteRepository(db, clock))
	home, err := workspaces.Create(ctx, workspace.CreateInput{Name: "Home", OwnerSubject: workspace.LocalOwnerSubject})
	require.NoError(t, err)
	demo, err := workspaces.Create(ctx, workspace.CreateInput{Name: "Demo", OwnerSubject: workspace.LocalOwnerSubject})
	require.NoError(t, err)

	router := mux.NewRouter()
	supplement.Module(database.NewFromPrimary(db), clock, nil).Mount(router)
	server := httptest.NewServer(router)
	t.Cleanup(server.Close)
	client := supplement_v1connect.NewSupplementServiceClient(server.Client(), server.URL)

	create := &v1.CreateScheduleRequest{
		WorkspaceId: home.ID, ProductRevisionId: "reviewed-b12-r1", Dose: "0.5", DoseUnit: "tablet",
		Weekdays: []int32{1, 4}, StartDate: "2026-11-30", EndDate: "2026-12-31",
		LocalTimes: []string{"20:00", "08:00"},
	}
	badDose := proto.CloneOf(create)
	badDose.Dose = "half"
	_, err = client.CreateSchedule(ctx, connect.NewRequest(badDose))
	require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))
	badDose.Dose = "-1"
	_, err = client.CreateSchedule(ctx, connect.NewRequest(badDose))
	require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))

	created, err := client.CreateSchedule(ctx, connect.NewRequest(create))
	require.NoError(t, err)
	initial := created.Msg.Schedule
	require.NotEmpty(t, initial.Id)
	require.EqualValues(t, 1, initial.Revision)
	require.False(t, initial.Confirmed)
	require.Equal(t, now.Format(time.RFC3339Nano), initial.CreatedAt)
	require.Equal(t, []string{"08:00", "20:00"}, initial.LocalTimes)

	change := &v1.UpdateScheduleRequest{
		WorkspaceId: home.ID, Id: initial.Id, ExpectedRevision: initial.Revision,
		Dose: "1.25", DoseUnit: create.DoseUnit, Weekdays: []int32{1, 3},
		StartDate: create.StartDate, EndDate: create.EndDate, Confirmed: true,
		ProductRevisionId: "reviewed-b12-r2",
		Times:             &v1.ScheduleTimes{LocalTimes: []string{"09:30", "19:30"}},
	}
	confirmed, err := client.UpdateSchedule(ctx, connect.NewRequest(change))
	require.NoError(t, err)
	require.EqualValues(t, 2, confirmed.Msg.Schedule.Revision)
	require.True(t, confirmed.Msg.Schedule.Confirmed)
	require.False(t, confirmed.Msg.Schedule.Paused)
	require.Equal(t, change.Dose, confirmed.Msg.Schedule.Dose)
	require.Equal(t, change.ProductRevisionId, confirmed.Msg.Schedule.ProductRevisionId)

	pause := proto.CloneOf(change)
	pause.ExpectedRevision = confirmed.Msg.Schedule.Revision
	pause.Paused = true
	pause.ProductRevisionId = ""
	pause.Times = nil
	paused, err := client.UpdateSchedule(ctx, connect.NewRequest(pause))
	require.NoError(t, err)
	current := paused.Msg.Schedule
	require.EqualValues(t, 3, current.Revision)
	require.True(t, current.Paused)
	require.True(t, current.Confirmed)
	require.Equal(t, change.ProductRevisionId, current.ProductRevisionId)
	require.Equal(t, change.Weekdays, current.Weekdays)
	require.Equal(t, change.Times.LocalTimes, current.LocalTimes)

	_, err = client.UpdateSchedule(ctx, connect.NewRequest(change))
	require.Equal(t, connect.CodeAborted, connect.CodeOf(err))
	res, err := client.ListSchedules(ctx, connect.NewRequest(&v1.ListSchedulesRequest{WorkspaceId: home.ID}))
	require.NoError(t, err)
	require.Len(t, res.Msg.Schedules, 1)
	require.True(t, proto.Equal(current, res.Msg.Schedules[0]))

	historical, err := client.GetSchedule(ctx, connect.NewRequest(&v1.GetScheduleRequest{WorkspaceId: home.ID, Id: initial.Id, Revision: 1}))
	require.NoError(t, err)
	require.True(t, proto.Equal(initial, historical.Msg.Schedule))
	_, err = client.GetSchedule(ctx, connect.NewRequest(&v1.GetScheduleRequest{WorkspaceId: demo.ID, Id: initial.Id, Revision: 1}))
	require.Equal(t, connect.CodeNotFound, connect.CodeOf(err))
	scoped, err := client.ListSchedules(ctx, connect.NewRequest(&v1.ListSchedulesRequest{WorkspaceId: demo.ID}))
	require.NoError(t, err)
	require.Empty(t, scoped.Msg.Schedules)
	_, err = client.ListSchedules(ctx, connect.NewRequest(&v1.ListSchedulesRequest{}))
	require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))
}
