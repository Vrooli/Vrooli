package event_test

import (
	"context"
	"database/sql/driver"
	"strings"
	"sync"
	"testing"
	"time"

	"agent-manager/internal/adapters/event"
	"agent-manager/internal/domain"

	"github.com/google/uuid"
	"github.com/jmoiron/sqlx"
	"modernc.org/sqlite"
)

func TestSQLiteStore_DeleteBeforeIsBounded(t *testing.T) {
	db, cleanup := setupTestDB(t)
	defer cleanup()
	ensureProjectionWatermarksTable(t, db)
	store := event.NewSQLiteStore(db, newTestLogger())
	ctx := context.Background()
	runID := uuid.New()
	old := time.Now().Add(-48 * time.Hour)
	for range 3 {
		evt := domain.NewLogEvent(runID, "info", "expired")
		evt.Timestamp = old
		if err := store.Append(ctx, runID, evt); err != nil {
			t.Fatalf("append expired: %v", err)
		}
	}
	if _, err := db.Exec(`INSERT INTO invocation_read_model_watermarks (run_id,last_event_id,last_event_at,classifier_version,projection_complete,projected_at) VALUES (?, 'event-3', ?, 'test', 1, ?)`, runID.String(), old, old); err != nil {
		t.Fatalf("mark projection complete: %v", err)
	}
	fresh := domain.NewLogEvent(runID, "info", "fresh")
	fresh.Timestamp = time.Now()
	if err := store.Append(ctx, runID, fresh); err != nil {
		t.Fatalf("append fresh: %v", err)
	}

	deleted, err := store.DeleteBefore(ctx, time.Now().Add(-24*time.Hour), 2)
	if err != nil || deleted != 2 {
		t.Fatalf("first bounded delete = %d, %v", deleted, err)
	}
	deleted, err = store.DeleteBefore(ctx, time.Now().Add(-24*time.Hour), 2)
	if err != nil || deleted != 1 {
		t.Fatalf("second bounded delete = %d, %v", deleted, err)
	}
	count, err := store.Count(ctx, runID)
	if err != nil || count != 1 {
		t.Fatalf("retained events = %d, %v", count, err)
	}
	var generation int64
	if err := db.Get(&generation, `SELECT generation FROM event_retention_state WHERE singleton=1`); err != nil || generation != 3 {
		t.Fatalf("retention generation = %d, %v", generation, err)
	}
}

func TestSQLiteStore_RetentionSelectionDoesNotBlockWrites(t *testing.T) {
	selecting, release := make(chan struct{}), make(chan struct{})
	var once sync.Once
	functionName := "retention_gate_" + strings.ReplaceAll(uuid.NewString(), "-", "")
	if err := sqlite.RegisterScalarFunction(functionName, 1, func(_ *sqlite.FunctionContext, args []driver.Value) (driver.Value, error) {
		once.Do(func() { close(selecting); <-release })
		return args[0], nil
	}); err != nil {
		t.Fatal(err)
	}
	db, cleanup := setupTestDB(t)
	defer cleanup()
	db.SetMaxOpenConns(2)
	ensureProjectionWatermarksTable(t, db)
	store := event.NewSQLiteStore(db, newTestLogger())
	runID := uuid.New()
	// A live run row routes selection through the projection gate below; an
	// orphan would be eligible without reading it.
	if _, err := db.Exec(`INSERT INTO runs(id) VALUES (?)`, runID.String()); err != nil {
		t.Fatal(err)
	}
	old := time.Now().Add(-48 * time.Hour)
	evt := domain.NewLogEvent(runID, "info", "expired")
	evt.Timestamp = old
	if err := store.Append(t.Context(), runID, evt); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO invocation_read_model_watermarks (run_id,last_event_id,last_event_at,classifier_version,projection_complete,projected_at) VALUES (?, 'event', ?, 'test', 1, ?)`, runID.String(), old, old); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`ALTER TABLE invocation_read_model_watermarks RENAME TO test_watermarks;
CREATE VIEW invocation_read_model_watermarks AS SELECT run_id, ` + functionName + `(projection_complete) AS projection_complete FROM test_watermarks`); err != nil {
		t.Fatal(err)
	}
	finished := make(chan error, 1)
	go func() { _, err := store.DeleteBefore(t.Context(), time.Now().Add(-24*time.Hour), 1); finished <- err }()
	select {
	case <-selecting:
	case <-time.After(2 * time.Second):
		close(release)
		t.Fatal("retention did not begin selecting candidates")
	}
	writerCtx, cancel := context.WithTimeout(t.Context(), 300*time.Millisecond)
	_, writeErr := db.ExecContext(writerCtx, `INSERT INTO runs(id) VALUES (?)`, uuid.NewString())
	cancel()
	close(release)
	retentionErr := <-finished
	if writeErr != nil {
		t.Fatalf("ordinary writes blocked by retention candidate selection: %v", writeErr)
	}
	if retentionErr != nil {
		t.Fatalf("retention: %v", retentionErr)
	}
}

type retentionSelectionDB struct {
	*sqlx.DB
	afterSelection func()
}

func (db *retentionSelectionDB) SelectContext(ctx context.Context, dest any, query string, args ...any) error {
	if err := db.DB.SelectContext(ctx, dest, query, args...); err != nil {
		return err
	}
	db.afterSelection()
	return nil
}

func TestSQLiteStore_RetentionRechecksCandidateEligibility(t *testing.T) {
	for _, change := range []string{
		`UPDATE test_watermarks SET projection_complete=0`,
		`UPDATE runs SET execution_mode='imported'`,
		`UPDATE run_events SET timestamp='2099-01-01T00:00:00Z'`,
	} {
		t.Run(change, func(t *testing.T) {
			db, cleanup := setupTestDB(t)
			defer cleanup()
			ensureProjectionWatermarksTable(t, db)
			store := event.NewSQLiteStore(db, newTestLogger())
			runID := uuid.New()
			old := time.Now().Add(-48 * time.Hour)
			evt := domain.NewLogEvent(runID, "info", "expired")
			evt.Timestamp = old
			if err := store.Append(t.Context(), runID, evt); err != nil {
				t.Fatal(err)
			}
			if _, err := db.Exec(`INSERT INTO runs(id) VALUES (?)`, runID.String()); err != nil {
				t.Fatal(err)
			}
			if _, err := db.Exec(`INSERT INTO invocation_read_model_watermarks (run_id,last_event_id,last_event_at,classifier_version,projection_complete,projected_at) VALUES (?, 'event', ?, 'test', 1, ?)`, runID.String(), old, old); err != nil {
				t.Fatal(err)
			}
			if _, err := db.Exec(`ALTER TABLE invocation_read_model_watermarks RENAME TO test_watermarks;
CREATE VIEW invocation_read_model_watermarks AS SELECT * FROM test_watermarks`); err != nil {
				t.Fatal(err)
			}
			observed := event.NewSQLiteStore(&retentionSelectionDB{DB: db, afterSelection: func() {
				if _, err := db.Exec(change); err != nil {
					t.Fatal(err)
				}
			}}, newTestLogger())
			deleted, err := observed.DeleteBefore(t.Context(), time.Now().Add(-24*time.Hour), 1)
			if err != nil || deleted != 0 {
				t.Fatalf("newly ineligible event deleted: %d, %v", deleted, err)
			}
			if count, err := store.Count(t.Context(), runID); err != nil || count != 1 {
				t.Fatalf("retained count: %d, %v", count, err)
			}
			var generation int
			if err := db.Get(&generation, `SELECT generation FROM event_retention_state WHERE singleton=1`); err != nil || generation != 1 {
				t.Fatalf("empty retention advanced generation: %d, %v", generation, err)
			}
		})
	}
}

func TestSQLiteStore_DeleteBeforePreservesEventsWithoutCompletedProjection(t *testing.T) {
	db, cleanup := setupTestDB(t)
	defer cleanup()
	ensureProjectionWatermarksTable(t, db)
	if _, err := db.Exec(`CREATE TABLE invocation_read_model_facts (run_id TEXT NOT NULL, call_event_id TEXT NOT NULL, PRIMARY KEY (run_id, call_event_id))`); err != nil {
		t.Fatal(err)
	}
	store := event.NewSQLiteStore(db, newTestLogger())
	ctx := context.Background()
	old := time.Now().Add(-48 * time.Hour)
	completeRun, incompleteRun := uuid.New(), uuid.New()
	for _, runID := range []uuid.UUID{completeRun, incompleteRun} {
		if _, err := db.Exec(`INSERT INTO runs (id) VALUES (?)`, runID.String()); err != nil {
			t.Fatal(err)
		}
		evt := domain.NewLogEvent(runID, "info", "expired")
		evt.Timestamp = old
		if err := store.Append(ctx, runID, evt); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := db.Exec(`INSERT INTO invocation_read_model_watermarks (run_id,last_event_id,last_event_at,classifier_version,projection_complete,projected_at) VALUES (?, 'event', ?, 'test', 1, ?)`, completeRun.String(), old, old); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO invocation_read_model_facts (run_id, call_event_id) VALUES (?, 'event')`, completeRun.String()); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO invocation_read_model_watermarks (run_id,last_event_id,last_event_at,classifier_version,projection_complete,projected_at) VALUES (?, 'event', ?, 'test', 0, ?)`, incompleteRun.String(), old, old); err != nil {
		t.Fatal(err)
	}
	deleted, err := store.DeleteBefore(ctx, time.Now().Add(-24*time.Hour), 10)
	if err != nil || deleted != 1 {
		t.Fatalf("deleted = %d, %v", deleted, err)
	}
	if count, _ := store.Count(ctx, completeRun); count != 0 {
		t.Fatalf("completed run events = %d, want 0", count)
	}
	if count, _ := store.Count(ctx, incompleteRun); count != 1 {
		t.Fatalf("incomplete run events = %d, want 1", count)
	}
	var derivedFacts int
	if err := db.Get(&derivedFacts, `SELECT COUNT(*) FROM invocation_read_model_facts WHERE run_id = ?`, completeRun.String()); err != nil || derivedFacts != 1 {
		t.Fatalf("derived facts after completed-run sweep = %d, %v; want the projection to remain queryable", derivedFacts, err)
	}
}

func TestSQLiteStore_DeleteBeforePreservesImportedEvents(t *testing.T) {
	db, cleanup := setupTestDB(t)
	defer cleanup()
	ensureProjectionWatermarksTable(t, db)
	store := event.NewSQLiteStore(db, newTestLogger())
	ctx := context.Background()
	old := time.Now().Add(-48 * time.Hour)
	importedRun, nativeRun := uuid.New(), uuid.New()

	for _, runID := range []uuid.UUID{importedRun, nativeRun} {
		if _, err := db.Exec(`INSERT INTO runs (id) VALUES (?)`, runID.String()); err != nil {
			t.Fatal(err)
		}
		evt := domain.NewLogEvent(runID, "info", "expired")
		evt.Timestamp = old
		if err := store.Append(ctx, runID, evt); err != nil {
			t.Fatal(err)
		}
		if _, err := db.Exec(`INSERT INTO invocation_read_model_watermarks (run_id,last_event_id,last_event_at,classifier_version,projection_complete,projected_at) VALUES (?, 'event', ?, 'test', 1, ?)`, runID.String(), old, old); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := db.Exec(`UPDATE runs SET execution_mode = 'imported' WHERE id = ?`, importedRun.String()); err != nil {
		t.Fatal(err)
	}

	deleted, err := store.DeleteBefore(ctx, time.Now().Add(-24*time.Hour), 10)
	if err != nil || deleted != 1 {
		t.Fatalf("deleted = %d, %v; want only native event deleted", deleted, err)
	}
	if count, _ := store.Count(ctx, importedRun); count != 1 {
		t.Fatalf("imported run events = %d, want 1", count)
	}
	if count, _ := store.Count(ctx, nativeRun); count != 0 {
		t.Fatalf("native run events = %d, want 0", count)
	}
}

func ensureProjectionWatermarksTable(t *testing.T, db *sqlx.DB) {
	t.Helper()
	if _, err := db.Exec(`CREATE TABLE IF NOT EXISTS invocation_read_model_watermarks (run_id TEXT PRIMARY KEY, last_event_id TEXT NOT NULL, last_event_at TEXT NOT NULL, classifier_version TEXT NOT NULL, projection_complete INTEGER NOT NULL DEFAULT 0, projected_at TEXT NOT NULL)`); err != nil {
		t.Fatalf("create projection watermark fixture: %v", err)
	}
}
