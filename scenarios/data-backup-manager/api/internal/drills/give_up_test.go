package drills_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"data-backup-manager/internal/drills"
	"data-backup-manager/internal/restores"
	restoresmocks "data-backup-manager/internal/restores/mocks"
	"data-backup-manager/internal/sources"
	sourcesmocks "data-backup-manager/internal/sources/mocks"
	"data-backup-manager/internal/testutil/mocks"

	apidb "github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/databasetest"
	"github.com/vrooli/api-core/scheduletest"
)

// realRestores runs the restores service as the server wires it, with a limit
// that the drill sees and the restore does not keep.
type realRestores struct {
	svc   restores.Service
	kopia *mocks.StuckKopia
	limit time.Duration
	// unreadable makes every look at the restore fail.
	unreadable bool
}

func (r realRestores) LongestVerify() time.Duration { return r.limit }

func (r realRestores) VerifyTarget(ctx context.Context, targetID, destinationID, snapshotID string) (drills.Restore, error) {
	return r.seen(r.svc.VerifyTarget(ctx, targetID, destinationID, snapshotID))
}

func (r realRestores) GetRestore(ctx context.Context, id string) (drills.Restore, error) {
	if r.unreadable {
		if r.kopia.Runs("snapshot-1") {
			return drills.Restore{}, errors.New("database is locked")
		}
		return drills.Restore{ID: id, Status: "verifying"}, nil
	}
	return r.seen(r.svc.GetRestore(ctx, id))
}

func (r realRestores) CancelVerify(ctx context.Context, id, reason string) (drills.Restore, error) {
	return r.seen(r.svc.CancelVerify(ctx, id, reason))
}

func (r realRestores) seen(got restores.Restore, err error) (drills.Restore, error) {
	return drills.Restore{ID: got.ID, Status: string(got.Status), Error: got.Error, Limit: r.limit}, err
}

// stuckRestores answers with a kopia that never ends by itself.
func stuckRestores(t *testing.T) (restores.Service, *mocks.StuckKopia, string) {
	t.Helper()
	dir := t.TempDir()
	db := databasetest.NewSQLite(t)
	if err := apidb.EnsureSchemas(t.Context(), db, apidb.SchemaProviderFunc(restores.Schema)); err != nil {
		t.Fatal(err)
	}
	kopia := mocks.NewStuckKopia()
	scratch := filepath.Join(dir, "scratch")
	clock := scheduletest.New(time.Time{})
	svc := restores.NewService(restores.Deps{
		Repo:              restores.NewSQLiteRepository(db, clock),
		Targets:           &restoresmocks.FakeTargetLookup{Targets: map[string]restores.TargetForRestore{"target-1": {ID: "target-1", Kind: sources.KindFilesystem, Locator: "loc"}}},
		Destinations:      &restoresmocks.FakeDestinationLookup{Destinations: map[string]restores.DestinationForRestore{"dest-1": {ID: "dest-1", Name: "elements"}}},
		Engine:            kopia,
		Sources:           sources.NewRegistry(&sourcesmocks.FakeCapturer{SourceKind: sources.KindFilesystem}),
		Clock:             clock,
		VerifyScratchRoot: scratch,
	})
	t.Cleanup(func() { _ = svc.Shutdown(context.Background()) })
	return svc, kopia, scratch
}

func TestADrillThatStopsWaitingEndsItsRestoreFirst(t *testing.T) {
	for name, runner := range map[string]realRestores{
		"out of patience":           {limit: 200 * time.Millisecond},
		"restore can't be read":     {limit: time.Hour, unreadable: true},
		"already short of patience": {limit: time.Nanosecond},
	} {
		t.Run(name, func(t *testing.T) {
			svc, kopia, scratch := stuckRestores(t)
			runner.svc, runner.kopia = svc, kopia
			repo := newDrillRepo(t)
			finished := &finishOrder{Repository: repo, kopia: kopia}
			service := drills.NewService(drills.Deps{
				Repo:      finished,
				Plans:     fakePlans{plan: drills.Plan{ID: "plan-1", TargetIDs: []string{"target-1"}, DestinationIDs: []string{"dest-1"}, Enabled: true}},
				Snapshots: fakeSnapshots{snapshot: drills.Snapshot{ID: "snapshot-1"}, ok: true}, Restores: runner,
				PollInterval: 10 * time.Millisecond, Grace: 300 * time.Millisecond,
			})
			t.Cleanup(func() { _ = service.Shutdown(context.Background()) })
			drill, err := service.Run(t.Context(), "plan-1", "", "", "key", true)
			if err != nil {
				t.Fatal(err)
			}
			deadline := time.Now().Add(20 * time.Second)
			want := drills.StatusNotTested
			if runner.unreadable {
				want = drills.StatusFailed
			}
			for !drills.IsTerminal(drill.Status) {
				if time.Now().After(deadline) {
					t.Fatalf("the drill never ended: %+v", drill)
				}
				time.Sleep(10 * time.Millisecond)
				if drill, err = repo.Get(t.Context(), drill.ID); err != nil {
					t.Fatal(err)
				}
			}
			if drill.Status != want || drill.NotificationState != drills.NotificationPending {
				t.Fatalf("drill = %+v, want it %s and a notification due", drill, want)
			}
			if finished.whileRunning() {
				t.Fatal("the drill was over while its kopia still ran")
			}
			if kopia.Runs("snapshot-1") {
				t.Fatal("kopia still runs")
			}
			restore, err := svc.GetRestore(t.Context(), drill.RestoreID)
			if err != nil || restore.Status != restores.RestoreFailed || restore.CancelRequestedAt.IsZero() {
				t.Fatalf("restore = %+v, %v; want it failed, with the cancellation on record", restore, err)
			}
			if left, _ := os.ReadDir(scratch); len(left) != 0 {
				t.Fatalf("scratch folder left: %v", left)
			}
		})
	}
}

type finishOrder struct {
	drills.Repository
	kopia   *mocks.StuckKopia
	mu      sync.Mutex
	running bool
}

func (f *finishOrder) Finish(ctx context.Context, id string, event drills.Event, errMsg, next string, at time.Time) error {
	f.mu.Lock()
	f.running = f.kopia.Runs("snapshot-1")
	f.mu.Unlock()
	return f.Repository.Finish(ctx, id, event, errMsg, next, at)
}

func (f *finishOrder) whileRunning() bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.running
}

type traffic map[string]string

func (t traffic) InUse(_ context.Context, id string) (string, error) {
	if t[id] == "unknown" {
		return "", errors.New("run history can't be read")
	}
	return t[id], nil
}

func TestScheduledDrillsWaitForOtherWorkOnTheDestination(t *testing.T) {
	repo := newDrillRepo(t)
	work := traffic{"usb": "a backup runs there", "nas": "unknown"}
	service := drills.NewService(drills.Deps{
		Repo: repo,
		Plans: fakePlans{plan: drills.Plan{
			ID: "plan-1", TargetIDs: []string{"a", "b"}, DestinationIDs: []string{"usb", "nas", "cloud"}, Enabled: true, DrillSchedule: "168h",
		}},
		Snapshots: fakeSnapshots{snapshot: drills.Snapshot{ID: "snapshot-1"}, ok: true},
		Restores:  blockedRestores{started: make(chan string, 8), release: make(chan struct{})},
		Traffic:   work, Workers: 8,
	})
	t.Cleanup(func() { _ = service.Shutdown(context.Background()) })
	drilled := func() string {
		t.Helper()
		if err := service.RunDue(t.Context()); err != nil {
			t.Fatal(err)
		}
		rows, err := repo.List(t.Context(), "", "", 100)
		if err != nil {
			t.Fatal(err)
		}
		count := map[string]int{}
		for _, row := range rows {
			count[row.DestinationID]++
		}
		return strings.Join([]string{strconv.Itoa(count["usb"]), strconv.Itoa(count["nas"]), strconv.Itoa(count["cloud"])}, " ")
	}
	if got := drilled(); got != "0 0 1" {
		t.Fatalf("drills on usb, nas, cloud = %s; want one on the free destination and none elsewhere", got)
	}
	delete(work, "usb")
	delete(work, "nas")
	if got := drilled(); got != "1 1 1" {
		t.Fatalf("drills on usb, nas, cloud = %s; want one on each once they are free", got)
	}
}
