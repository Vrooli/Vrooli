package workspace_test

import (
	"io"
	"log"
	"math"
	"net/http"
	"net/http/httptest"
	"testing"

	"connectrpc.com/connect"
	"github.com/gorilla/mux"
	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/databasetest"
	"github.com/vrooli/api-core/identity"
	"github.com/vrooli/api-core/schedule"
	v "github.com/vrooli/vrooli/packages/proto/gen/go/personal-planner/v1/workspace"
	c "github.com/vrooli/vrooli/packages/proto/gen/go/personal-planner/v1/workspace/workspace_v1connect"

	"personal-planner/handlers/workspace"
)

func TestWorkspaceWireBoundsPreserveSignedPrioritiesAndRefuseUnrepresentableRows(t *testing.T) {
	ctx := t.Context()
	db := databasetest.NewSQLite(t)
	require.NoError(t, database.EnsureSchemas(ctx, db, database.SchemaProviderFunc(workspace.Schema)))
	const owner = "synthetic-owner"
	router := mux.NewRouter()
	workspace.Module(database.NewFromPrimary(db), schedule.System(), log.New(io.Discard, "", 0)).Mount(router)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p := identity.Principal{Kind: identity.ActorHuman, Source: identity.SourceScenarioAuthenticator, Subject: owner, Verified: true}
		router.ServeHTTP(w, r.WithContext(identity.WithPrincipal(r.Context(), p)))
	}))
	t.Cleanup(server.Close)
	client := c.NewWorkspaceServiceClient(server.Client(), server.URL)
	profile, err := client.GetProfile(ctx, connect.NewRequest(&v.GetProfileRequest{}))
	require.NoError(t, err)

	input := &v.ReplaceAvailabilityRequest{
		ExpectedRevision: profile.Msg.GetProfile().GetRevision(),
		Windows: []*v.AvailabilityWindow{
			{Id: "early", Weekday: 1, StartMinute: 120, EndMinute: 180, Timezone: "UTC", Priority: math.MinInt32},
			{Id: "late", Weekday: 1, StartMinute: 180, EndMinute: 240, Timezone: "UTC", Priority: math.MaxInt32},
		},
		Exceptions: []*v.AvailabilityException{{Id: "day", Date: "2026-12-02", Kind: "protected", StartMinute: 0, EndMinute: 1440}},
	}
	availability, err := client.ReplaceAvailability(ctx, connect.NewRequest(input))
	require.NoError(t, err)
	require.EqualValues(t, math.MinInt32, availability.Msg.GetWindows()[0].GetPriority())
	require.EqualValues(t, math.MaxInt32, availability.Msg.GetWindows()[1].GetPriority())
	listed, err := client.ListAvailability(ctx, connect.NewRequest(&v.ListAvailabilityRequest{}))
	require.NoError(t, err)
	require.EqualValues(t, math.MinInt32, listed.Msg.GetWindows()[0].GetPriority())
	require.EqualValues(t, math.MaxInt32, listed.Msg.GetWindows()[1].GetPriority())
	require.EqualValues(t, 1440, listed.Msg.GetExceptions()[0].GetEndMinute())

	_, err = db.ExecContext(ctx, `UPDATE actor_availability_rules SET priority=? WHERE owner_subject=? AND id='late'`, int64(math.MaxInt32)+1, owner)
	require.NoError(t, err)
	_, err = client.ListAvailability(ctx, connect.NewRequest(&v.ListAvailabilityRequest{}))
	require.Equal(t, connect.CodeDataLoss, connect.CodeOf(err))

	input.ExpectedRevision = availability.Msg.GetRevision()
	_, err = client.ReplaceAvailability(ctx, connect.NewRequest(input))
	require.NoError(t, err)

	_, err = db.ExecContext(ctx, `UPDATE actor_availability_exceptions SET end_minute=? WHERE owner_subject=? AND id='day'`, int64(math.MaxInt32)+1, owner)
	require.NoError(t, err)
	_, err = client.ListAvailability(ctx, connect.NewRequest(&v.ListAvailabilityRequest{}))
	require.Equal(t, connect.CodeDataLoss, connect.CodeOf(err))

	// D2: the stored capacity is never read; it is the longest day (Monday 02:00-04:00).
	_, err = db.ExecContext(ctx, `UPDATE actor_planning_profiles SET daily_capacity_minutes=? WHERE owner_subject=?`, int64(math.MaxInt32)+1, owner)
	require.NoError(t, err)
	current, err := client.GetProfile(ctx, connect.NewRequest(&v.GetProfileRequest{}))
	require.NoError(t, err)
	require.EqualValues(t, 120, current.Msg.GetProfile().GetDailyCapacityMinutes())

	updated, err := client.UpdateProfile(ctx, connect.NewRequest(&v.UpdateProfileRequest{
		ExpectedRevision: input.ExpectedRevision + 1, Timezone: "UTC", WeekStart: "monday",
		DailyCapacityMinutes: 450, ReserveMinutes: 45, FocusSessionMinutes: 30,
	}))
	require.NoError(t, err)
	require.EqualValues(t, 120, updated.Msg.GetProfile().GetDailyCapacityMinutes(), "a sent capacity is ignored")
	var stored int
	require.NoError(t, db.QueryRowContext(ctx, `SELECT daily_capacity_minutes FROM actor_planning_profiles WHERE owner_subject=?`, owner).Scan(&stored))
	require.Equal(t, 120, stored, "the compatibility column follows the hours")

	_, err = client.UpdateProfile(ctx, connect.NewRequest(&v.UpdateProfileRequest{
		ExpectedRevision: updated.Msg.GetProfile().GetRevision(), Timezone: "UTC", WeekStart: "monday", ReserveMinutes: 121, FocusSessionMinutes: 30,
	}))
	require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err), "the reserve cannot exceed the longest day")
}
