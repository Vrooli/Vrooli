package runtimeapp

import (
	"bytes"
	"database/sql"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/vrooli/vrooli/internal/scenarioruntime"
	"github.com/vrooli/vrooli/packages/capacity"
	"github.com/vrooli/vrooli/packages/capacity/schedule"
)

func TestOpenTasksReadsOlderQueueThroughTheCutoffWithoutWriting(t *testing.T) {
	t.Setenv("VROOLI_HOME", "")
	ctx := t.Context()
	home := t.TempDir()
	store, err := schedule.NewStore(ctx, schedule.Config{HomeDir: home})
	if err != nil {
		t.Fatal(err)
	}
	path := store.Path()
	until := time.Now().UTC().Add(time.Hour)
	for id, after := range map[string]time.Time{"due": until, "later": until.Add(time.Nanosecond)} {
		_, _, err := store.Submit(ctx, schedule.Job{ID: id, Kind: "embed", Owner: "notes", NotBefore: after, Demand: capacity.Demand{CPUMilli: 1}})
		if err != nil {
			t.Fatal(err)
		}
	}
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}
	// An older v2 writer did not know this column. A normal store open
	// would add it, which preflight must never do.
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec("ALTER TABLE schedule_jobs DROP COLUMN start_mode"); err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	want := []OpenTask{{ID: "due", Owner: "notes", NotBefore: until}}
	if got, err := OpenTasks(ctx, home, until); err != nil || !slices.Equal(got, want) {
		t.Errorf("at cutoff: got %+v, %v, want %+v", got, err, want)
	}
	if after, err := os.ReadFile(path); err != nil || !bytes.Equal(before, after) {
		t.Errorf("preflight changed the queue: %v", err)
	}
	if entries, err := os.ReadDir(filepath.Dir(path)); err != nil || len(entries) != 1 {
		t.Errorf("preflight created files beside the queue: %v, %v", entries, err)
	}
}

func TestOpenTasksAreThoseThatRunOrMayStart(t *testing.T) {
	home := t.TempDir()
	t.Setenv("VROOLI_HOME", "")
	soon := time.Now().Add(time.Hour)
	if tasks, err := OpenTasks(t.Context(), home, soon); err != nil || len(tasks) != 0 {
		t.Fatalf("no queue: %v, %v", tasks, err)
	}
	path, err := schedule.DefaultPath(home)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); err == nil {
		t.Fatal("looking made a queue")
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	store, err := schedule.NewStore(t.Context(), schedule.Config{Path: path})
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	later := soon.Add(-10 * time.Minute).UTC().Truncate(0)
	for id, after := range map[string]time.Time{"runs": {}, "waits": later, "tomorrow": soon.Add(23 * time.Hour), "ended": {}} {
		if _, _, err := store.Submit(t.Context(), schedule.Job{ID: id, Kind: "command", Owner: "notes", Tier: schedule.TierBatch, NotBefore: after, Demand: capacity.Demand{RAMBytes: 64 << 20}, Estimate: schedule.Estimate{Seconds: 1}}); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := store.Cancel(t.Context(), "ended", "test"); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Lease(t.Context(), schedule.LeaseOptions{JobIDs: []string{"runs"}, Owner: "tester", TTL: time.Minute}); err != nil {
		t.Fatal(err)
	}
	want := []OpenTask{{ID: "runs", Owner: "notes", Running: true}, {ID: "waits", Owner: "notes", NotBefore: later}}
	if tasks, err := OpenTasks(t.Context(), home, soon); err != nil || !slices.Equal(tasks, want) {
		t.Errorf("open: %+v, %v; want %+v", tasks, err, want)
	}
	broken := t.TempDir()
	path, _ = schedule.DefaultPath(broken)
	_ = os.MkdirAll(filepath.Dir(path), 0o700)
	if err := os.WriteFile(path, []byte("this is no database, whatever its name says"), 0o600); err != nil {
		t.Fatal(err)
	}
	if tasks, err := OpenTasks(t.Context(), broken, soon); err == nil {
		t.Errorf("an unreadable queue counts as empty: %v", tasks)
	}
}

// A forced transition restores its snapshot on failed verification. The
// queue may have advanced since then, independently of the root installer.
func TestForcedRestoreKeepsTheCurrentQueue(t *testing.T) {
	t.Setenv("VROOLI_HOME", "")
	ctx := t.Context()
	home := t.TempDir()
	cfg := schedule.Config{HomeDir: home}
	queue, err := schedule.NewStore(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer queue.Close()
	job := schedule.Job{ID: "original", Kind: "embed", Owner: "notes", Demand: capacity.Demand{CPUMilli: 1}}
	if _, _, err := queue.Submit(ctx, job); err != nil {
		t.Fatal(err)
	}

	manifest, err := NativeStateFormatManifest()
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, store := range manifest.Stores {
		if store.Name == "capacity-schedule" {
			found = store.External && store.Write == schedule.SchemaVersion
		}
	}
	if !found {
		t.Fatal("root manifest omits the independent queue or misclassifies it")
	}

	// Give the transition a real, restorable file, then advance the queue.
	registry, err := scenarioruntime.NewSQLiteStore(ctx, scenarioruntime.Config{HomeDir: home})
	if err != nil {
		t.Fatal(err)
	}
	if err := registry.Close(); err != nil {
		t.Fatal(err)
	}
	controls, err := PrepareForceControls(ctx, home, ForceRequest{Authority: forceDecision(), Reason: "exercise failed verification"})
	if err != nil {
		t.Fatal(err)
	}
	if files := controls.Receipt.SnapshotFiles; len(files) != 1 || files[0].Path != "state/runtime.db" {
		t.Fatalf("expected a registry snapshot only: %+v", files)
	}
	leases, err := queue.Lease(ctx, schedule.LeaseOptions{JobIDs: []string{job.ID}, Owner: "runner"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := queue.Complete(ctx, schedule.Completion{JobID: job.ID, Lease: leases[0].Job.LeaseClaim(), Outcome: schedule.StateCompleted}); err != nil {
		t.Fatal(err)
	}
	next := job
	next.ID = "arrived"
	if _, _, err := queue.Submit(ctx, next); err != nil {
		t.Fatal(err)
	}
	if err := queue.Close(); err != nil {
		t.Fatal(err)
	}
	if err := RestoreForceControls(ctx, home, controls); err != nil {
		t.Fatal(err)
	}
	reopened, err := schedule.NewStore(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	if got, created, err := reopened.Submit(ctx, job); err != nil || created || got.State != schedule.StateCompleted {
		t.Errorf("rollback revived completed work: %+v, created=%t, %v", got, created, err)
	}
	if got, err := reopened.Get(ctx, next.ID); err != nil || got.State != schedule.StateQueued {
		t.Errorf("rollback lost a new submission: %+v, %v", got, err)
	}
}
