package drills_test

import (
	"context"
	"fmt"
	"sync/atomic"
	"testing"
	"time"

	"data-backup-manager/internal/drills"
)

// running is a clock that never says the same time twice.
type running struct{ said atomic.Int64 }

func (c *running) Now() time.Time {
	return time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC).Add(time.Duration(c.said.Add(1)) * time.Second)
}

// endings gives restores their ends, one after the other, and then verifies.
type endings struct {
	asked atomic.Int32
	ends  []drills.Restore
}

func (e *endings) VerifyTarget(context.Context, string, string, string) (drills.Restore, error) {
	return drills.Restore{ID: fmt.Sprint(e.asked.Add(1)), Status: "requested"}, nil
}

func (e *endings) GetRestore(_ context.Context, id string) (drills.Restore, error) {
	var n int
	if _, err := fmt.Sscan(id, &n); err != nil {
		return drills.Restore{}, err
	}
	if n <= len(e.ends) {
		return e.ends[n-1], nil
	}
	return drills.Restore{ID: id, Status: "verified"}, nil
}

func (*endings) LongestVerify() time.Duration { return time.Hour }

func (*endings) CancelVerify(context.Context, string, string) (drills.Restore, error) {
	return drills.Restore{Status: "failed"}, nil
}

func (e *endings) service(t *testing.T, repo drills.Repository, notices *fakeNotificationPublisher, work traffic, targets ...string) drills.Service {
	t.Helper()
	service := drills.NewService(drills.Deps{
		Repo: repo, Clock: &running{}, Notifications: notices, Restores: e, Traffic: work, PollInterval: time.Millisecond, Workers: 2,
		Plans:     fakePlans{plan: drills.Plan{ID: "plan-1", TargetIDs: targets, DestinationIDs: []string{"usb"}, Enabled: true, DrillSchedule: "168h"}},
		Snapshots: fakeSnapshots{snapshot: drills.Snapshot{ID: "snapshot-1"}, ok: true},
	})
	t.Cleanup(func() { _ = service.Shutdown(context.Background()) })
	return service
}

// round lets everything end that is due now, and returns the newest drill of
// each target.
func round(t *testing.T, service drills.Service, repo drills.Repository, targets ...string) map[string]drills.Drill {
	t.Helper()
	if err := service.RunDue(t.Context()); err != nil {
		t.Fatal(err)
	}
	newest := map[string]drills.Drill{}
	for deadline := time.Now().Add(20 * time.Second); ; time.Sleep(time.Millisecond) {
		over := true
		for _, target := range targets {
			drill, found, err := repo.LatestForUnit(t.Context(), "plan-1", target, "usb")
			if err != nil || time.Now().After(deadline) {
				t.Fatalf("drill = %+v, %v", drill, err)
			}
			newest[target] = drill
			over = over && (!found || drills.IsTerminal(drill.Status))
		}
		if over {
			return newest
		}
	}
}

func TestADrillThatGaveWayIsTriedAgainWhenTheDiskIsFree(t *testing.T) {
	const says = "The test was stopped because a backup needed the drive."
	gaveWay := drills.Restore{Status: "failed", Error: says, CutOff: true, Interrupted: true}
	restores := &endings{ends: []drills.Restore{gaveWay, gaveWay}}
	repo, notices, work := newDrillRepo(t), &fakeNotificationPublisher{}, traffic{}
	service := restores.service(t, repo, notices, work, "a")

	if got := round(t, service, repo, "a")["a"]; got.Status != drills.StatusNotTested || got.Error != says {
		t.Fatalf("drill = %+v", got)
	}
	work["usb"] = "a backup runs there"
	round(t, service, repo, "a")
	if asked := restores.asked.Load(); asked != 1 {
		t.Fatalf("asked for %d restores while the backup ran", asked)
	}
	delete(work, "usb")
	round(t, service, repo, "a")
	if got := round(t, service, repo, "a")["a"]; got.Status != drills.StatusVerified || restores.asked.Load() != 3 {
		t.Fatalf("after %d restores: %+v", restores.asked.Load(), got)
	}
	round(t, service, repo, "a")
	if asked := restores.asked.Load(); asked != 3 || len(notices.events) != 0 {
		t.Fatalf("%d restores and %d notices; the next is due in a week", asked, len(notices.events))
	}
}

// What the page then says is the drill's error.
func TestACopyThatNeverFitsBetweenBackupsWaitsForItsNextDate(t *testing.T) {
	const says = "This copy is too big to be tested between backups."
	restores := &endings{ends: []drills.Restore{{Status: "failed", Error: says, CutOff: true, NoRoom: true}}}
	repo, notices := newDrillRepo(t), &fakeNotificationPublisher{}
	service := restores.service(t, repo, notices, traffic{}, "a")
	round(t, service, repo, "a")
	got := round(t, service, repo, "a")["a"]
	if got.Status != drills.StatusNotTested || got.Error != says || got.NextAction == "" || restores.asked.Load() != 1 || len(notices.events) != 0 {
		t.Fatalf("after %d restores and %d notices: %+v", restores.asked.Load(), len(notices.events), got)
	}
}

// An earlier server leaves a line of drills behind. None of them is lost, and
// none of them starts before the backups that are due.
func TestDrillsLeftFromBeforeARestartLetBackupsPass(t *testing.T) {
	const left = 8
	restores := &endings{ends: []drills.Restore{{ID: "1", Status: "failed", CutOff: true, Interrupted: true}}}
	restores.asked.Store(1) // The one that ran before the restart.
	repo, notices, work := newDrillRepo(t), &fakeNotificationPublisher{}, traffic{"usb": "a backup is due there"}
	targets := make([]string, left)
	before := time.Date(2026, 5, 31, 0, 0, 0, 0, time.UTC)
	for i := range targets {
		targets[i] = fmt.Sprintf("app-%d", i)
		drill, err := repo.Create(t.Context(), drills.Drill{PlanID: "plan-1", TargetID: targets[i], DestinationID: "usb", Status: drills.StatusRequested, RequestedAt: before, Scheduled: true})
		if err != nil {
			t.Fatal(err)
		}
		if i == 0 {
			if err := repo.Start(t.Context(), drill.ID, before); err != nil {
				t.Fatal(err)
			}
			if err := repo.AttachRestore(t.Context(), drill.ID, "1"); err != nil {
				t.Fatal(err)
			}
		}
	}
	service := restores.service(t, repo, notices, work, targets...)
	if err := service.Reconcile(t.Context()); err != nil {
		t.Fatal(err)
	}
	round(t, service, repo, targets...)
	if asked := restores.asked.Load(); asked != 1 {
		t.Fatalf("%d drills began before the backup", asked-1)
	}
	delete(work, "usb")
	for i := 1; i <= left; i++ {
		round(t, service, repo, targets...)
		if asked := restores.asked.Load(); asked != int32(1+i) {
			t.Fatalf("%d drills after round %d; they run one at a time on a disk", asked-1, i)
		}
	}
	for target, drill := range round(t, service, repo, targets...) {
		if drill.Status != drills.StatusVerified {
			t.Fatalf("%s = %+v", target, drill)
		}
	}
	if restores.asked.Load() != 1+left {
		t.Fatalf("%d drills for %d apps", restores.asked.Load()-1, left)
	}
}
