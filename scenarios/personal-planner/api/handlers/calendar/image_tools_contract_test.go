//go:build image_tools_contract

package calendar

import (
	"context"
	"encoding/json"
	"os"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	dbtest "github.com/vrooli/api-core/databasetest"
	"github.com/vrooli/api-core/discovery"
	"github.com/vrooli/api-core/machineactivity"
	"github.com/vrooli/api-core/schedule"

	"personal-planner/internal/sourceintake"
)

// Consume the serialized activity built by Image Tools using the real intake
// store and calendar projection. No running planner or event broker is needed.
func TestImageToolsContract(t *testing.T) {
	var event machineactivity.Activity
	require.NoError(t, json.Unmarshal([]byte(os.Getenv("IMAGE_TOOLS_CONTRACT_ACTIVITY")), &event))
	require.Equal(t, os.Getenv("IMAGE_TOOLS_CONTRACT_JOB"), event.JobID)
	db := dbtest.NewSQLite(t)
	_, err := db.ExecContext(t.Context(), sourceintake.Schema())
	require.NoError(t, err)
	clock := schedule.NewFake(event.ObservedAt)
	delivery, err := sourceintake.ActivityDelivery("image-tools", "contract-"+event.JobID, event)
	require.NoError(t, err)
	_, err = sourceintake.NewStore(db, clock).Deliver(t.Context(), delivery)
	require.NoError(t, err)
	ctx := discovery.ContextWithExternalHost(t.Context(), "planner.example.net")
	resolve := func(_ context.Context, scenario, host string) (string, error) {
		require.Equal(t, "image-tools", scenario)
		require.Equal(t, "planner.example.net", host)
		return "https://image-tools.example.net", nil
	}
	day := event.ObservedAt.Format(time.DateOnly)
	items, err := machineActivity(db, clock, resolve)(ctx, day, day, time.UTC)
	require.NoError(t, err)
	require.Len(t, items, 1)
	require.Equal(t, "/activity", items[0].Link)
	require.Equal(t, "https://image-tools.example.net/activity", items[0].OpenURL)
}
