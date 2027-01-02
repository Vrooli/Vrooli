package calendar

import (
	"path/filepath"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/schedule"
	v "github.com/vrooli/vrooli/packages/proto/gen/go/personal-planner/v1/calendar"

	d "personal-planner/internal/calendar"
	"personal-planner/internal/work"
	"personal-planner/internal/workspace"
)

func TestCalendarLegacyNumericBoundsOnRead(t *testing.T) {
	ctx := t.Context()
	db, err := database.Open(ctx, database.Config{
		Driver: database.DriverSQLite, Scenario: "personal-planner",
		DSN: filepath.Join(t.TempDir(), "calendar-legacy.sqlite"),
	})
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, db.Close()) })
	require.NoError(t, database.EnsureSchemas(ctx, db.Primary(),
		database.SchemaProviderFunc(d.Schema), database.SchemaProviderFunc(work.Schema), database.SchemaProviderFunc(workspace.Schema)))
	_, err = db.Primary().ExecContext(ctx, `INSERT INTO work_items(id,title,remaining_minutes,created_at,updated_at)
		VALUES('legacy-work','Synthetic task',1440,'2026-12-01T00:00:00Z','2026-12-01T00:00:00Z');
		INSERT INTO calendar_allocations(id,work_item_id,local_date,start_minutes,duration_minutes,created_at)
		VALUES('legacy-date','legacy-work','2026-12-03',-1,1440,'2026-12-01T00:00:00Z'),
		('legacy-wrap','legacy-work','2026-12-04',500,4294967326,'2026-12-01T00:00:00Z');
		INSERT INTO planning_profiles(id,timezone,week_start,daily_capacity_minutes,reserve_minutes,focus_session_minutes,revision,updated_at)
		VALUES('default','UTC','monday',4294967776,60,25,1,1);`)
	require.NoError(t, err)

	clock := schedule.NewFake(time.Date(2026, 12, 1, 8, 0, 0, 0, time.UTC))
	handler := NewConnectHandler(Deps{Service: d.NewService(d.NewSQLiteRepository(db.Primary(), clock)), Clock: clock})
	rangeFor := func(date string) (*connect.Response[v.ListAllocationsResponse], error) {
		return handler.ListAllocations(ctx, connect.NewRequest(&v.ListAllocationsRequest{StartLocalDate: date, EndLocalDate: date}))
	}
	valid, err := rangeFor("2026-12-03")
	require.NoError(t, err)
	require.Len(t, valid.Msg.Allocations, 1)
	require.True(t, valid.Msg.Allocations[0].Dated)
	require.Zero(t, valid.Msg.Allocations[0].StartMinutes)
	require.EqualValues(t, 1440, valid.Msg.Allocations[0].DurationMinutes)

	t.Run("legacy allocation duration", func(t *testing.T) {
		result, err := rangeFor("2026-12-04")
		if result != nil {
			t.Fatalf("invalid stored duration projected as %d", result.Msg.Allocations[0].DurationMinutes)
		}
		require.Equal(t, connect.CodeDataLoss, connect.CodeOf(err))
	})
	t.Run("legacy profile capacity no longer participates", func(t *testing.T) {
		// Capacity follows working hours (D2); the stored number is ignored
		// and this Thursday uses the default 09:00-18:00 day.
		result, err := handler.ListTodayAllocations(ctx, connect.NewRequest(&v.ListTodayAllocationsRequest{LocalDate: "2026-12-03"}))
		require.NoError(t, err)
		require.EqualValues(t, 540, result.Msg.WholeDay.AvailabilityMinutes)
	})
}
