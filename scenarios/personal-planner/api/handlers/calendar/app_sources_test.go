package calendar

import (
	"context"
	"database/sql"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/discovery"
	"github.com/vrooli/api-core/machineactivity"
	"github.com/vrooli/api-core/schedule"
	_ "modernc.org/sqlite"

	"personal-planner/internal/sourceintake"
)

// Machine activity in the feed opens in its own app: the feed carries the
// owner route and the absolute address the server resolved for the browser.
func TestMachineActivityFeedItemsOpenInTheOwningApp(t *testing.T) {
	db, err := sql.Open("sqlite", "file:feed-open-url?mode=memory&cache=shared")
	require.NoError(t, err)
	db.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = db.Close() })
	_, err = db.Exec(sourceintake.Schema())
	require.NoError(t, err)
	now := time.Date(2026, 12, 18, 15, 0, 0, 0, time.UTC)
	clock := schedule.NewFake(now)
	started := now.Add(-time.Hour)
	for _, job := range []struct{ source, id, route string }{
		{sourceintake.ImageToolsSource, "job-1", "/jobs/job-1"},
		{sourceintake.StorageManagerSource, "cleanup-1", "/"},
	} {
		delivery, err := sourceintake.ActivityDelivery(job.source, "evt-"+job.id, machineactivity.Activity{
			SchemaVersion: machineactivity.SchemaVersion, JobID: job.id, ObjectType: map[string]string{
				sourceintake.ImageToolsSource: "image_job", sourceintake.StorageManagerSource: "storage_job"}[job.source],
			Title: "Job " + job.id, OwnerRoute: job.route, Sequence: 1, ObservedAt: now,
			Facts: machineactivity.Facts{Category: machineactivity.CategoryOther, State: machineactivity.StateRunning, ActualStart: &started},
		})
		require.NoError(t, err)
		_, err = sourceintake.NewStore(db, clock).Deliver(t.Context(), delivery)
		require.NoError(t, err)
	}
	var hosts []string
	resolve := func(_ context.Context, scenario, host string) (string, error) {
		hosts = append(hosts, host)
		if scenario == sourceintake.ImageToolsSource {
			return "https://image-tools.example.net", nil
		}
		return "", errors.New("storage-manager is not installed")
	}
	ctx := discovery.ContextWithExternalHost(t.Context(), "planner.example.net")
	items, err := machineActivity(db, clock, resolve)(ctx, "2026-12-18", "2026-12-18", time.UTC)
	require.NoError(t, err)
	require.Len(t, items, 2)
	byRef := map[string][2]string{}
	for _, item := range items {
		byRef[item.Title] = [2]string{item.Link, item.OpenURL}
	}
	require.Equal(t, [2]string{"/jobs/job-1", "https://image-tools.example.net/jobs/job-1"}, byRef["Job job-1"])
	require.Equal(t, [2]string{"/", ""}, byRef["Job cleanup-1"], "an app that cannot be resolved leaves the address empty")
	require.Equal(t, []string{"planner.example.net", "planner.example.net"}, hosts)
}
