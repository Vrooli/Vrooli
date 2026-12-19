package legacyadoption

import (
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/identity"
	"github.com/vrooli/api-core/schedule"
	"github.com/vrooli/api-core/storage"

	"personal-planner/internal/calendar"
	"personal-planner/internal/goals"
	"personal-planner/internal/modules"
	"personal-planner/internal/workspace"
	"personal-planner/internal/workspaceaccess"
)

const fixedTime = "2026-12-02T10:00:00Z"

var owner = Owner{Source: "bound", Subject: "fixture-owner"}

func TestAdoptCopiesAndAssignsLegacyPlannerData(t *testing.T) {
	path, source := newLegacyDB(t)
	runSQL(t, source, `
		INSERT INTO work_items(id,title,created_at,updated_at) VALUES ('work','Synthetic work',?,?);
		INSERT INTO goals(id,title,status,progress_method,created_at,updated_at,revision) VALUES ('goal','Synthetic goal','active','manual',1,2,8);
		INSERT INTO planning_profiles(id,timezone,week_start,daily_capacity_minutes,reserve_minutes,focus_session_minutes,revision,updated_at) VALUES ('default','America/New_York','monday',450,70,40,9,10);
		INSERT INTO availability_rules(id,weekday,start_minute,end_minute,timezone,revision) VALUES ('window',2,510,750,'America/New_York',4);
		INSERT INTO availability_exceptions(id,date,start_minute,end_minute,kind,reason,revision) VALUES ('exception','2026-12-02',520,600,'unavailable','Synthetic exception',5);
		INSERT INTO provider_connections(id,provider,display_name,source_kind,status) VALUES ('fixture','google','Synthetic calendar','fixture','synced');
		INSERT INTO imported_events(id,connection_id,remote_event_id,local_date,start_minutes,duration_minutes,title,updated_at) VALUES ('cached','fixture','remote-event','2026-12-02',600,30,'Synthetic cache',?);
	`, fixedTime, fixedTime, fixedTime)
	seedEvent(t, source, "event")
	runSQL(t, source, `
		INSERT INTO calendar_event_commands VALUES ('event-replay','fingerprint','event',?);
		INSERT INTO calendar_event_commands VALUES ('nooch.legacy-linked','fingerprint','event',?);
		INSERT INTO calendar_event_cancellations VALUES ('event');
		DROP TABLE calendar_event_owners;
		DROP TABLE goal_owners;
		DROP TABLE actor_planning_profiles;
		DROP TABLE actor_availability_rules;
		DROP TABLE actor_availability_exceptions;
	`, fixedTime, fixedTime)
	require.NoError(t, source.Close())
	original := readFile(t, path)
	ctx := t.Context()
	receipt, err := Adopt(ctx, path, owner)
	require.NoError(t, err)
	ownerContext := principalContext(ctx, owner)
	runtimeKey, err := workspaceaccess.OwnerKey(ownerContext)
	require.NoError(t, err)
	require.Equal(t, runtimeKey, receipt.WorkspaceKey)
	require.Equal(t, map[string]int64{
		"calendar_event_owners": 1, "goal_owners": 1, "actor_planning_profiles": 1,
		"actor_availability_rules": 1, "actor_availability_exceptions": 1,
	}, receipt.AssignedRows)
	target := targetPath(path, receipt.WorkspaceKey)
	info, err := os.Stat(target)
	require.NoError(t, err)
	require.EqualValues(t, 0600, info.Mode().Perm())
	require.Equal(t, original, readFile(t, path))
	entries, err := os.ReadDir(filepath.Dir(target))
	require.NoError(t, err)
	require.Len(t, entries, 1)
	installed := readFile(t, target)
	_, err = Adopt(ctx, path, owner)
	require.ErrorContains(t, err, "already exists")
	require.Equal(t, installed, readFile(t, target))

	adopted := openDB(t, target)
	require.Equal(t, "Synthetic work", queryString(t, adopted, `SELECT title FROM work_items WHERE id='work'`))
	require.Equal(t, "Synthetic cache", queryString(t, adopted, `SELECT title FROM imported_events WHERE id='cached'`))
	clock := schedule.System()
	repo := calendar.NewSQLiteRepository(adopted, clock).(calendar.EventRepository)
	for _, key := range []string{"event-replay", "nooch.legacy-linked"} {
		event, err := repo.GetEventByIdempotencyKey(ownerContext, key)
		require.NoError(t, err)
		require.Equal(t, "event", event.ID)
		require.True(t, event.Canceled)
		require.EqualValues(t, 3, event.Revision)
	}
	profileRepo := workspace.NewSQLiteRepository(adopted, clock)
	profile, err := profileRepo.Get(ownerContext)
	require.NoError(t, err)
	require.Equal(t, "America/New_York", profile.Timezone)
	require.EqualValues(t, 9, profile.Revision)
	availability, err := profileRepo.ListAvailability(ownerContext)
	require.NoError(t, err)
	require.Len(t, availability.Windows, 1)
	require.Len(t, availability.Exceptions, 1)
	require.EqualValues(t, 5, availability.Exceptions[0].Revision)
	goalRepo := goals.NewSQLiteRepository(adopted, clock)
	ownedGoals, err := goalRepo.List(ownerContext)
	require.NoError(t, err)
	require.Len(t, ownedGoals, 1)
	require.EqualValues(t, 8, ownedGoals[0].Revision)

	other := principalContext(ctx, Owner{Source: "bound", Subject: "fixture-other"})
	otherKey, err := workspaceaccess.OwnerKey(other)
	require.NoError(t, err)
	require.NoFileExists(t, targetPath(path, otherKey))
	_, err = repo.GetEvent(other, "event")
	require.Error(t, err)
	otherGoals, err := goalRepo.List(other)
	require.NoError(t, err)
	require.Empty(t, otherGoals)
}

func TestAdoptRecoversCommittedOfflineWALWithoutTouchingSource(t *testing.T) {
	writerPath, writer := newLegacyDB(t)
	runSQL(t, writer, `PRAGMA wal_autocheckpoint=0`)
	runSQL(t, writer, `INSERT INTO work_items(id,title,created_at,updated_at) VALUES ('wal','Committed in WAL',?,?)`, fixedTime, fixedTime)
	// Reproduce the files a stopped process leaves after an unclean exit,
	// while keeping the test writer on a separate database path.
	path := filepath.Join(t.TempDir(), "personal-planner.db")
	for _, suffix := range []string{"", "-wal"} {
		require.NoError(t, os.WriteFile(path+suffix, readFile(t, writerPath+suffix), 0600))
	}
	require.NoError(t, writer.Close())
	original := readFile(t, path)
	wal := readFile(t, path+"-wal")
	receipt, err := Adopt(t.Context(), path, owner)
	require.NoError(t, err)
	target := targetPath(path, receipt.WorkspaceKey)
	require.NoFileExists(t, target+"-wal")
	require.NoFileExists(t, target+"-shm")
	require.Equal(t, "Committed in WAL", queryString(t, openDB(t, target), `SELECT title FROM work_items WHERE id='wal'`))
	require.Equal(t, original, readFile(t, path))
	require.Equal(t, wal, readFile(t, path+"-wal"))
	require.NoFileExists(t, path+"-shm")
}

func TestAdoptRefusesConflictingOwnershipWithoutPublishing(t *testing.T) {
	for _, tc := range []struct {
		name, seed, want string
	}{
		{"other calendar owner", `INSERT INTO calendar_event_owners VALUES ('event','fixture-other')`, "calendar_event_owners contains records for a different owner"},
		{"mixed calendar owners", `INSERT INTO calendar_event_owners VALUES ('event','fixture-owner'),('second','fixture-other')`, "calendar_event_owners contains records for a different owner"},
		{"other goal owner", `INSERT INTO goal_owners VALUES ('goal','fixture-other')`, "goal_owners contains records for a different owner"},
		{"other settings owner", `INSERT INTO actor_planning_profiles(owner_subject,id,timezone,week_start,daily_capacity_minutes,reserve_minutes,focus_session_minutes,revision,updated_at) VALUES ('fixture-other','default','UTC','monday',450,70,40,9,10)`, "actor_planning_profiles contains records for a different owner"},
		{"competing settings versions", `INSERT INTO actor_planning_profiles(owner_subject,id,timezone,week_start,daily_capacity_minutes,reserve_minutes,focus_session_minutes,revision,updated_at) VALUES ('fixture-owner','default','UTC','monday',450,70,40,9,10);
			INSERT INTO planning_profiles(id,timezone,week_start,daily_capacity_minutes,reserve_minutes,focus_session_minutes,revision,updated_at) VALUES ('default','America/New_York','monday',450,70,40,9,10)`, "planning_profiles has both legacy and owner settings"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path, db := newLegacyDB(t)
			seedEvent(t, db, "event")
			seedEvent(t, db, "second")
			runSQL(t, db, `INSERT INTO goals(id,title,status,progress_method,created_at,updated_at,revision) VALUES ('goal','Synthetic goal','active','manual',1,2,1)`)
			runSQL(t, db, tc.seed)
			require.NoError(t, db.Close())
			original := readFile(t, path)
			_, err := Adopt(t.Context(), path, owner)
			require.ErrorContains(t, err, tc.want)
			key, err := owner.partitionKey()
			require.NoError(t, err)
			target := targetPath(path, key)
			require.NoFileExists(t, target)
			stages, err := os.ReadDir(filepath.Dir(target))
			require.NoError(t, err)
			require.Empty(t, stages)
			require.Equal(t, original, readFile(t, path))
		})
	}
}

func TestAdoptPreservesMatchingPreownedRowsAndRejectsExistingSidecar(t *testing.T) {
	path, db := newLegacyDB(t)
	seedEvent(t, db, "event")
	runSQL(t, db, `INSERT INTO calendar_event_owners VALUES ('event','fixture-owner')`)
	require.NoError(t, db.Close())
	key, err := owner.partitionKey()
	require.NoError(t, err)
	target := targetPath(path, key)
	require.NoError(t, os.Mkdir(filepath.Dir(target), 0700))
	require.NoError(t, os.WriteFile(target+"-wal", []byte("orphan"), 0600))
	_, err = Adopt(t.Context(), path, owner)
	require.ErrorContains(t, err, "already exists")
	require.NoFileExists(t, target)
	require.Equal(t, "orphan", string(readFile(t, target+"-wal")))
	require.NoError(t, os.Remove(target+"-wal"))
	receipt, err := Adopt(t.Context(), path, owner)
	require.NoError(t, err)
	require.Zero(t, receipt.AssignedRows["calendar_event_owners"])
	require.Equal(t, owner.Subject, queryString(t, openDB(t, target), `SELECT owner_subject FROM calendar_event_owners WHERE event_id='event'`))
}

func TestAdoptPublishesAtMostOneWorkspaceForConcurrentAttempts(t *testing.T) {
	path, db := newLegacyDB(t)
	require.NoError(t, db.Close())
	start := make(chan struct{})
	results := make(chan error, 2)
	for range 2 {
		go func() {
			<-start
			_, err := Adopt(t.Context(), path, owner)
			results <- err
		}()
	}
	close(start)
	failures := 0
	for range 2 {
		if err := <-results; err != nil {
			require.ErrorContains(t, err, "exist")
			failures++
		}
	}
	require.Equal(t, 1, failures)
	key, err := owner.partitionKey()
	require.NoError(t, err)
	target := targetPath(path, key)
	entries, err := os.ReadDir(filepath.Dir(target))
	require.NoError(t, err)
	require.Len(t, entries, 1)
	require.Equal(t, "ok", queryString(t, openDB(t, target), `PRAGMA integrity_check`))
}

func newLegacyDB(t *testing.T) (string, *sql.DB) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "personal-planner.db")
	db := openDB(t, path)
	require.NoError(t, database.EnsureSchemas(t.Context(), db, modules.AllSchemas()...))
	return path, db
}

func openDB(t *testing.T, path string) *sql.DB {
	t.Helper()
	dsn, err := storage.SQLiteDSNAt(path, storage.SQLiteTuning{})
	require.NoError(t, err)
	db, err := sql.Open("sqlite", dsn)
	require.NoError(t, err)
	db.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = db.Close() })
	return db
}

func seedEvent(t *testing.T, db *sql.DB, id string) {
	t.Helper()
	runSQL(t, db, `INSERT INTO calendar_events(id,title,availability,timezone,all_day,start_date,end_date_exclusive,range_start,range_end,revision,created_at,updated_at)
		VALUES (?,'Synthetic event','busy','UTC',1,'2026-12-02','2026-12-03','2026-12-02','2026-12-03',3,?,?)`, id, fixedTime, fixedTime)
}

func runSQL(t *testing.T, db *sql.DB, statement string, args ...any) {
	t.Helper()
	_, err := db.ExecContext(t.Context(), statement, args...)
	require.NoError(t, err)
}

func readFile(t *testing.T, path string) []byte {
	t.Helper()
	contents, err := os.ReadFile(path)
	require.NoError(t, err)
	return contents
}

func queryString(t *testing.T, db *sql.DB, query string) string {
	t.Helper()
	var value string
	require.NoError(t, db.QueryRowContext(t.Context(), query).Scan(&value))
	return value
}

func targetPath(path, key string) string {
	return filepath.Join(filepath.Dir(path), "workspaces", key+".db")
}

func principalContext(ctx context.Context, owner Owner) context.Context {
	return identity.WithPrincipal(ctx, identity.Principal{
		Kind: identity.ActorHuman, Subject: owner.Subject, Source: identity.SourceScenarioAuthenticator,
		CanonicalSubject: owner.Subject, Verified: true,
	})
}

func TestCopySnapshotRejectsReplacedSourceFile(t *testing.T) {
	sourceDir, stageDir := t.TempDir(), t.TempDir()
	const name = "personal-planner.db"
	original := filepath.Join(sourceDir, name)
	require.NoError(t, os.WriteFile(original, []byte("original snapshot"), 0600))
	source, err := os.OpenRoot(sourceDir)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, source.Close()) })
	target, err := os.OpenRoot(stageDir)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, target.Close()) })

	before, err := inspectSnapshot(source, name)
	require.NoError(t, err)
	require.NoError(t, os.Rename(original, original+".previous"))
	require.NoError(t, os.WriteFile(original, []byte("different snapshot"), 0600))
	err = copySnapshot(t.Context(), source, name, target, "stage.db", before)
	require.ErrorContains(t, err, "was replaced during the copy")
	require.NoFileExists(t, filepath.Join(stageDir, "stage.db"))
	require.Equal(t, "original snapshot", string(readFile(t, original+".previous")))
}

func TestAdoptRefusesSymbolicSQLiteSidecar(t *testing.T) {
	path, db := newLegacyDB(t)
	require.NoError(t, db.Close())
	sidecar := filepath.Join(t.TempDir(), "different-journal")
	require.NoError(t, os.WriteFile(sidecar, []byte("untouched"), 0600))
	require.NoError(t, os.Symlink(sidecar, path+"-wal"))
	_, err := Adopt(t.Context(), path, owner)
	require.ErrorContains(t, err, "must be regular files")
	key, err := owner.partitionKey()
	require.NoError(t, err)
	require.NoFileExists(t, targetPath(path, key))
	require.Equal(t, "untouched", string(readFile(t, sidecar)))
}

func TestCopySnapshotRetainsOpenedSourceDirectory(t *testing.T) {
	parent, stageDir := t.TempDir(), t.TempDir()
	const name = "personal-planner.db"
	original := filepath.Join(parent, "source")
	moved := filepath.Join(parent, "moved")
	require.NoError(t, os.Mkdir(original, 0700))
	require.NoError(t, os.WriteFile(filepath.Join(original, name), []byte("original snapshot"), 0600))
	source, err := os.OpenRoot(original)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, source.Close()) })
	target, err := os.OpenRoot(stageDir)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, target.Close()) })
	before, err := inspectSnapshot(source, name)
	require.NoError(t, err)

	require.NoError(t, os.Rename(original, moved))
	require.NoError(t, os.Mkdir(original, 0700))
	require.NoError(t, os.WriteFile(filepath.Join(original, name), []byte("different snapshot"), 0600))
	require.NoError(t, copySnapshot(t.Context(), source, name, target, "stage.db", before))
	require.Equal(t, "original snapshot", string(readFile(t, filepath.Join(stageDir, "stage.db"))))
	require.Equal(t, "different snapshot", string(readFile(t, filepath.Join(original, name))))
}
