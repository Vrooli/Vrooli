package schedule

import (
	"strings"
	"testing"
	"time"
)

func TestSchedulerRefusesUnsafeSchemaBeforeAddingColumns(t *testing.T) {
	for name, tc := range map[string]struct{ change, refusal string }{
		"future":         {"PRAGMA user_version = 99", "version 99"},
		"unstamped":      {"PRAGMA user_version = 0", "unversioned"},
		"missing table":  {"DROP TABLE schedule_runs", "schedule_runs."},
		"missing column": {"ALTER TABLE schedule_jobs DROP COLUMN deadline_at", "schedule_jobs.deadline_at"},
		"wrong type":     {"ALTER TABLE schedule_jobs DROP COLUMN checkpoint; ALTER TABLE schedule_jobs ADD COLUMN checkpoint INTEGER NOT NULL DEFAULT 0", "schedule_jobs.checkpoint"},
		"wrong default":  {"ALTER TABLE schedule_jobs DROP COLUMN start_mode; ALTER TABLE schedule_jobs ADD COLUMN start_mode TEXT NOT NULL DEFAULT 'now'", "schedule_jobs.start_mode"},
		"extra required": {"ALTER TABLE schedule_runs ADD COLUMN required TEXT NOT NULL", "schedule_runs.required"},
		"unique index":   {"CREATE UNIQUE INDEX only_one_job ON schedule_jobs(owner)", "constraint"},
		"trigger":        {"CREATE TRIGGER skip BEFORE INSERT ON schedule_jobs BEGIN SELECT RAISE(IGNORE); END", "trigger"},
		"foreign key":    {"ALTER TABLE schedule_jobs ADD COLUMN other TEXT REFERENCES schedule_runs(run_id)", "constraint"},
	} {
		t.Run(name, func(t *testing.T) {
			store, _ := newTestStore(t)
			ctx := t.Context()
			if err := submitAll(store, jobSpec("kept", "embed", "owner")); err != nil {
				t.Fatal(err)
			}
			if _, err := store.db.Exec("ALTER TABLE schedule_jobs DROP COLUMN asked_by; " + tc.change); err != nil {
				t.Fatal(err)
			}
			cfg := Config{Path: store.Path()}
			if tasks, err := OpenTasks(ctx, cfg, testEpoch.Add(time.Hour)); err == nil || len(tasks) != 0 {
				t.Fatalf("preflight trusted an unknown format: %+v, %v", tasks, err)
			}
			if other, err := NewStore(ctx, cfg); err == nil || !strings.Contains(err.Error(), tc.refusal) {
				other.Close()
				t.Fatalf("writer open = %v, want refusal naming %s", err, tc.refusal)
			}
			var count, added int
			if err := store.db.QueryRow(`SELECT COUNT(*), (SELECT COUNT(*) FROM pragma_table_info('schedule_jobs') WHERE name='asked_by')
				FROM schedule_jobs WHERE job_id='kept' AND state='queued'`).Scan(&count, &added); err != nil || count != 1 || added != 0 {
				t.Fatalf("unsafe open changed the queue: count=%d added=%d err=%v", count, added, err)
			}
		})
	}
}

func TestSchedulerSharesForwardAdditions(t *testing.T) {
	store, _ := newTestStore(t)
	if _, err := store.db.Exec(`ALTER TABLE schedule_jobs ADD COLUMN future TEXT NOT NULL DEFAULT 'kept';
		ALTER TABLE schedule_runs ADD COLUMN future_time TEXT;
		CREATE INDEX future_idx ON schedule_jobs(future)`); err != nil {
		t.Fatal(err)
	}
	ctx := t.Context()
	cfg := Config{Path: store.Path(), Clock: store.clock}
	other, err := NewStore(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer other.Close()
	if err := submitAll(other, jobSpec("shared", "embed", "owner")); err != nil {
		t.Fatal(err)
	}
	if _, err := other.Lease(ctx, LeaseOptions{Owner: "other", JobIDs: []string{"shared"}}); err != nil {
		t.Fatal(err)
	}
	tasks, err := OpenTasks(ctx, cfg, testEpoch)
	if err != nil || len(tasks) != 1 || !tasks[0].Running || tasks[0].ID != "shared" {
		t.Fatalf("preflight did not see the WAL commit: %+v, %v", tasks, err)
	}
	var value string
	if err := store.db.QueryRow("SELECT future FROM schedule_jobs WHERE job_id = 'shared'").Scan(&value); err != nil || value != "kept" {
		t.Fatalf("lost a newer writer's default: %q, %v", value, err)
	}
}

func TestOpenTasksRefusesUnknownWork(t *testing.T) {
	for _, change := range []string{"state = 'pausing'", "not_before_at = 'unparseable'"} {
		store, _ := newTestStore(t)
		if err := submitAll(store, jobSpec("unsafe", "embed", "owner")); err != nil {
			t.Fatal(err)
		}
		if _, err := store.db.Exec("UPDATE schedule_jobs SET " + change); err != nil {
			t.Fatal(err)
		}
		if tasks, err := OpenTasks(t.Context(), Config{Path: store.Path()}, testEpoch.Add(time.Hour)); err == nil {
			t.Fatalf("%s: preflight reported %+v without detecting unknown work", change, tasks)
		}
	}
}
