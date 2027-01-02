package portability_test

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/schedule"

	"personal-planner/internal/portability"
	"personal-planner/internal/workspace"
)

const (
	freshOwner   = "personal-planner:local-owner"
	fixtureZone  = "America/New_York"
	sourceOwner  = "fixture-source"
	fixtureDocAt = int64(1798637985)
)

func preferencesJSON(t *testing.T, mutate func(*workspace.Preferences)) string {
	t.Helper()
	p := workspace.DefaultPreferences()
	p.Navigation.SettingsPane = "data"
	if mutate != nil {
		mutate(&p)
	}
	raw, err := json.Marshal(struct {
		Version    int                             `json:"version"`
		Appearance workspace.AppearancePreferences `json:"appearance"`
		Navigation workspace.NavigationPreferences `json:"navigation"`
		Calendar   workspace.CalendarPreferences   `json:"calendar"`
		Planning   workspace.PlanningPreferences   `json:"planning"`
	}{1, p.Appearance, p.Navigation, p.Calendar, p.Planning})
	require.NoError(t, err)
	return string(raw)
}

func freshDestination(t *testing.T, zone string) *database.RoutedDB {
	t.Helper()
	db := boundaryDB(t)
	execute(t, db, `INSERT INTO actor_planning_profiles
		(owner_subject,id,timezone,week_start,daily_capacity_minutes,reserve_minutes,focus_session_minutes,revision,updated_at)
		VALUES (?,? ,?,'monday',540,60,45,2,1798637982)`, freshOwner, "default", zone)
	execute(t, db, `INSERT INTO workspace_preferences(owner_subject,id,document,revision,updated_at) VALUES (?,?,?,2,?)`,
		freshOwner, "default", preferencesJSON(t, nil), fixtureDocAt)
	execute(t, db, `INSERT INTO calendar_placement_state(id,owner_subject,fingerprint,placed_day,placed_at) VALUES ('default',?,'','','')`, freshOwner)
	execute(t, db, `CREATE TABLE IF NOT EXISTS livechange_state
		(id INTEGER PRIMARY KEY CHECK (id=1), generation TEXT NOT NULL, revision INTEGER NOT NULL DEFAULT 0)`)
	execute(t, db, `INSERT INTO livechange_state(id,generation,revision) VALUES (1,'fixture',0)`)
	return db
}

func sourceBackup(t *testing.T) []byte {
	t.Helper()
	source := boundaryDB(t)
	execute(t, source, `INSERT INTO actor_planning_profiles
		(owner_subject,id,timezone,week_start,daily_capacity_minutes,reserve_minutes,focus_session_minutes,revision,updated_at)
		VALUES (?,? ,?,'monday',540,60,45,2,1798637839)`, sourceOwner, "default", fixtureZone)
	execute(t, source, `INSERT INTO workspace_preferences(owner_subject,id,document,revision,updated_at) VALUES (?,?,?,2,?)`,
		sourceOwner, "default", preferencesJSON(t, nil), fixtureDocAt)
	execute(t, source, `UPDATE calendar_schedule_state SET revision=2 WHERE id='default'`)
	execute(t, source, `INSERT INTO work_items(id,title,created_at,updated_at)
		VALUES ('item','Restored item','2030-01-01T10:00:00Z','2030-01-01T10:00:00Z')`)
	execute(t, source, `INSERT INTO calendar_allocations(id,work_item_id,local_date,start_minutes,duration_minutes,state,created_at)
		VALUES ('allocation','item','2030-01-01',540,60,'accepted','2030-01-01T10:00:00Z')`)
	backup, err := portability.NewStore(source, schedule.System()).Export(t.Context(), sourceOwner)
	require.NoError(t, err)
	return backup
}

func TestRestoreAcceptsFreshLaunchDefaultsAndRoundTrips(t *testing.T) {
	ctx := t.Context()
	backup := sourceBackup(t)
	dst := freshDestination(t, fixtureZone)
	restore := portability.NewStore(dst, schedule.System())

	preview, err := restore.Restore(ctx, freshOwner, backup, "")
	require.NoError(t, err)
	require.True(t, preview.CanRestore)
	require.False(t, preview.AlreadyRestored)

	_, err = restore.Restore(ctx, freshOwner, backup, preview.Digest)
	require.NoError(t, err)

	var title, zone, document, placement, generation string
	var profileRevision, scheduleRevision int64
	require.NoError(t, dst.QueryRowContext(ctx, `SELECT title FROM work_items WHERE id='item'`).Scan(&title))
	require.Equal(t, "Restored item", title)
	require.NoError(t, dst.QueryRowContext(ctx, `SELECT timezone,revision FROM actor_planning_profiles WHERE owner_subject=? AND id='default'`, freshOwner).Scan(&zone, &profileRevision))
	require.Equal(t, fixtureZone, zone)
	require.EqualValues(t, 2, profileRevision)
	require.NoError(t, dst.QueryRowContext(ctx, `SELECT document FROM workspace_preferences WHERE owner_subject=? AND id='default'`, freshOwner).Scan(&document))
	require.Equal(t, preferencesJSON(t, nil), document)
	require.NoError(t, dst.QueryRowContext(ctx, `SELECT revision FROM calendar_schedule_state WHERE id='default'`).Scan(&scheduleRevision))
	require.EqualValues(t, 2, scheduleRevision)
	require.NoError(t, dst.QueryRowContext(ctx, `SELECT fingerprint FROM calendar_placement_state WHERE id='default'`).Scan(&placement))
	require.Equal(t, "", placement)
	require.NoError(t, dst.QueryRowContext(ctx, `SELECT generation FROM livechange_state WHERE id=1`).Scan(&generation))
	require.Equal(t, "fixture", generation)

	roundTrip, err := restore.Export(ctx, freshOwner)
	require.NoError(t, err)
	second := freshDestination(t, fixtureZone)
	secondRestore := portability.NewStore(second, schedule.System())
	preview, err = secondRestore.Restore(ctx, freshOwner, roundTrip, "")
	require.NoError(t, err)
	require.True(t, preview.CanRestore)
	_, err = secondRestore.Restore(ctx, freshOwner, roundTrip, preview.Digest)
	require.NoError(t, err)
	var restoredTitle string
	require.NoError(t, second.QueryRowContext(ctx, `SELECT title FROM work_items WHERE id='item'`).Scan(&restoredTitle))
	require.Equal(t, "Restored item", restoredTitle)
}

func TestRestoreAcceptsFreshDestinationWithDefaultProfileTimezone(t *testing.T) {
	backup := sourceBackup(t)
	dst := freshDestination(t, "UTC")
	restore := portability.NewStore(dst, schedule.System())
	preview, err := restore.Restore(t.Context(), freshOwner, backup, "")
	require.NoError(t, err)
	require.True(t, preview.CanRestore)
}

func TestRestoreRejectsForeignOrSubstantiveDestinationState(t *testing.T) {
	backup := sourceBackup(t)
	cases := []struct {
		name   string
		mutate func(*testing.T, *database.RoutedDB)
	}{
		{"foreign profile user", func(t *testing.T, db *database.RoutedDB) {
			execute(t, db, `UPDATE actor_planning_profiles SET owner_subject='other-user'`)
		}},
		{"foreign preferences user", func(t *testing.T, db *database.RoutedDB) {
			execute(t, db, `UPDATE workspace_preferences SET owner_subject='other-user'`)
		}},
		{"profile week start", func(t *testing.T, db *database.RoutedDB) {
			execute(t, db, `UPDATE actor_planning_profiles SET week_start='sunday'`)
		}},
		{"profile reserve", func(t *testing.T, db *database.RoutedDB) {
			execute(t, db, `UPDATE actor_planning_profiles SET reserve_minutes=90`)
		}},
		{"profile capacity", func(t *testing.T, db *database.RoutedDB) {
			execute(t, db, `UPDATE actor_planning_profiles SET daily_capacity_minutes=600`)
		}},
		{"profile focus session", func(t *testing.T, db *database.RoutedDB) {
			execute(t, db, `UPDATE actor_planning_profiles SET focus_session_minutes=30`)
		}},
		{"placement foreign owner", func(t *testing.T, db *database.RoutedDB) {
			execute(t, db, `UPDATE calendar_placement_state SET owner_subject='someone-else'`)
		}},
		{"profile foreign timezone", func(t *testing.T, db *database.RoutedDB) {
			execute(t, db, `UPDATE actor_planning_profiles SET timezone='America/Chicago'`)
		}},
		{"preferences substantive", func(t *testing.T, db *database.RoutedDB) {
			execute(t, db, `UPDATE workspace_preferences SET document=?`, preferencesJSON(t, func(p *workspace.Preferences) {
				p.Appearance.SkyMode = "night"
			}))
		}},
		{"preferences malformed version", func(t *testing.T, db *database.RoutedDB) {
			execute(t, db, `UPDATE workspace_preferences SET document='{"version":2}'`)
		}},
		{"preferences unknown field", func(t *testing.T, db *database.RoutedDB) {
			execute(t, db, `UPDATE workspace_preferences SET document='{"version":1,"unexpected":true}'`)
		}},
		{"reminder disabled", func(t *testing.T, db *database.RoutedDB) {
			execute(t, db, `UPDATE reminder_preferences SET enabled=0 WHERE id='workspace'`)
		}},
		{"reminder saved choices", func(t *testing.T, db *database.RoutedDB) {
			execute(t, db, `UPDATE reminder_preferences SET choices_json='{"categories":{}}' WHERE id='workspace'`)
		}},
		{"schedule revision changed", func(t *testing.T, db *database.RoutedDB) {
			execute(t, db, `UPDATE calendar_schedule_state SET revision=2 WHERE id='default'`)
		}},
		{"workspace data", func(t *testing.T, db *database.RoutedDB) {
			execute(t, db, `INSERT INTO work_items(id,title,created_at,updated_at)
				VALUES ('existing','Existing item','2030-01-01T10:00:00Z','2030-01-01T10:00:00Z')`)
		}},
		{"ownership link", func(t *testing.T, db *database.RoutedDB) {
			execute(t, db, `INSERT INTO commitment_work_items(commitment_id,work_item_id) VALUES ('commitment','item')`)
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dst := freshDestination(t, fixtureZone)
			tc.mutate(t, dst)
			restore := portability.NewStore(dst, schedule.System())
			preview, err := restore.Restore(t.Context(), freshOwner, backup, "")
			require.NoError(t, err)
			require.False(t, preview.CanRestore)
			require.False(t, preview.AlreadyRestored)
			_, err = restore.Restore(t.Context(), freshOwner, backup, preview.Digest)
			require.ErrorIs(t, err, portability.ErrDestination)
			var items int
			require.NoError(t, dst.QueryRowContext(t.Context(), `SELECT COUNT(*) FROM work_items WHERE id='item'`).Scan(&items))
			require.Zero(t, items)
		})
	}
}

func TestRestoreRechecksFreshDestinationAtomicallyOnApply(t *testing.T) {
	ctx := t.Context()
	backup := sourceBackup(t)
	dst := freshDestination(t, fixtureZone)
	restore := portability.NewStore(dst, schedule.System())

	preview, err := restore.Restore(ctx, freshOwner, backup, "")
	require.NoError(t, err)
	require.True(t, preview.CanRestore)

	changed := preferencesJSON(t, func(p *workspace.Preferences) { p.Appearance.SkyMode = "night" })
	execute(t, dst, `UPDATE workspace_preferences SET document=? WHERE owner_subject=? AND id='default'`, changed, freshOwner)

	_, err = restore.Restore(ctx, freshOwner, backup, preview.Digest)
	require.ErrorIs(t, err, portability.ErrDestination)

	var items, receipts int
	var document string
	require.NoError(t, dst.QueryRowContext(ctx, `SELECT COUNT(*) FROM work_items`).Scan(&items))
	require.Zero(t, items)
	require.NoError(t, dst.QueryRowContext(ctx, `SELECT COUNT(*) FROM workspace_restore_receipts`).Scan(&receipts))
	require.Zero(t, receipts)
	require.NoError(t, dst.QueryRowContext(ctx, `SELECT document FROM workspace_preferences WHERE owner_subject=? AND id='default'`, freshOwner).Scan(&document))
	require.Equal(t, changed, document)
}

func TestRestoreRejectsUnknownSnapshotFields(t *testing.T) {
	ctx := t.Context()
	backup := sourceBackup(t)
	dst := freshDestination(t, fixtureZone)
	restore := portability.NewStore(dst, schedule.System())

	var document map[string]any
	require.NoError(t, json.Unmarshal(backup, &document))
	collections := document["collections"].(map[string]any)
	profile := collections["actor_planning_profiles"].([]any)[0].(map[string]any)
	profile["unexpected"] = true
	malformed, err := json.Marshal(document)
	require.NoError(t, err)

	preview, err := restore.Restore(ctx, freshOwner, malformed, "")
	require.Error(t, err)
	require.False(t, preview.CanRestore)
}
