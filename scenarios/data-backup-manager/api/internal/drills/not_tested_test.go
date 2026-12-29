package drills_test

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"data-backup-manager/internal/drills"
)

const (
	tooBig  = "Never tested, because reading back its 900 GB could take 38 hours, and a test may take at most 24 hours."
	stalled = "The test was stopped because less than 1 GB was read in 30 minutes. That says nothing about whether the backup is good."
)

// answers gives every restore the same end.
type answers struct {
	refuse error
	ended  drills.Restore
	asked  *int
}

func (a answers) VerifyTarget(context.Context, string, string, string) (drills.Restore, error) {
	*a.asked++
	return drills.Restore{ID: "restore-1", Status: "requested"}, a.refuse
}
func (a answers) GetRestore(context.Context, string) (drills.Restore, error) { return a.ended, nil }
func (answers) LongestVerify() time.Duration                                 { return time.Hour }
func (a answers) CancelVerify(context.Context, string, string) (drills.Restore, error) {
	return a.ended, nil
}

func TestACopyThatWasNotTestedIsNotCalledFailed(t *testing.T) {
	for name, c := range map[string]struct {
		restores answers
		says     string
		notified bool
	}{
		"too big to test": {restores: answers{refuse: fmt.Errorf("verify: %w", drills.ErrNotTestable{Why: tooBig})}, says: tooBig},
		"cut off":         {restores: answers{ended: drills.Restore{ID: "restore-1", Status: "failed", Error: stalled, CutOff: true}}, says: stalled, notified: true},
	} {
		t.Run(name, func(t *testing.T) {
			asked := 0
			c.restores.asked = &asked
			repo := newDrillRepo(t)
			// Long ago, so that the notice's collecting window is over.
			clock := fixedClock{now: time.Now().Add(-time.Hour)}
			notices := &fakeNotificationPublisher{}
			service := drills.NewService(drills.Deps{
				Repo: repo, Clock: clock, Notifications: notices, Restores: c.restores, PollInterval: time.Millisecond,
				Plans:     fakePlans{plan: drills.Plan{ID: "plan-1", TargetIDs: []string{"a"}, DestinationIDs: []string{"usb"}, Enabled: true, DrillSchedule: "168h"}},
				Snapshots: fakeSnapshots{snapshot: drills.Snapshot{ID: "snapshot-1"}, ok: true},
			})
			if err := service.RunDue(t.Context()); err != nil {
				t.Fatal(err)
			}
			var got drills.Drill
			for deadline := time.Now().Add(20 * time.Second); !drills.IsTerminal(got.Status); time.Sleep(5 * time.Millisecond) {
				if time.Now().After(deadline) {
					t.Fatalf("the drill never ended: %+v", got)
				}
				got, _, _ = repo.LatestForUnit(t.Context(), "plan-1", "a", "usb")
			}
			// A second round, with the first one's worker gone.
			if err := service.RunDue(t.Context()); err != nil {
				t.Fatal(err)
			}
			if err := service.Shutdown(t.Context()); err != nil {
				t.Fatal(err)
			}
			if got.Status != drills.StatusNotTested || got.Error != c.says || got.NextAction == "" {
				t.Fatalf("drill = %+v", got)
			}
			if asked != 1 {
				t.Fatalf("asked for %d restores; the next one is due in a week", asked)
			}
			if !c.notified {
				if len(notices.events) != 0 {
					t.Fatalf("an alarm for a copy nothing is wrong with: %+v", notices.events)
				}
				return
			}
			if len(notices.events) != 1 {
				t.Fatalf("notices = %+v, want one", notices.events)
			}
			title, body := fmt.Sprint(notices.events[0].Payload["title"]), fmt.Sprint(notices.events[0].Payload["body"])
			if strings.Contains(title+body, "failed") || !strings.Contains(title, "did not finish") || !strings.Contains(body, strings.TrimSuffix(stalled, ".")) {
				t.Fatalf("notice = %q, %q", title, body)
			}
			if again, err := repo.ListPendingNotifications(t.Context(), 10); err != nil || len(again) != 0 {
				t.Fatalf("still to be sent: %+v, %v", again, err)
			}
			if _, err := service.Retire(t.Context(), got.ID, "seen"); err != nil {
				t.Fatalf("a drill without a result can't be retired: %v", err)
			}
		})
	}
}

func TestARestartLeavesADrillWithoutAResultAndWithoutAnAlarm(t *testing.T) {
	repo := newDrillRepo(t)
	long := time.Now().Add(-time.Hour)
	ids := map[string]string{}
	for _, state := range []string{"waiting", "running"} {
		drill, err := repo.Create(t.Context(), drills.Drill{PlanID: "plan-1", TargetID: state, DestinationID: "usb", Status: drills.StatusRequested, RequestedAt: long})
		if err != nil {
			t.Fatal(err)
		}
		ids[state] = drill.ID
	}
	if err := repo.Start(t.Context(), ids["running"], long); err != nil {
		t.Fatal(err)
	}
	// One that failed before the restart keeps its result.
	failed, err := repo.Create(t.Context(), drills.Drill{PlanID: "plan-1", TargetID: "failed", DestinationID: "usb", Status: drills.StatusFailed, Error: "content mismatch", RequestedAt: long, FinishedAt: long})
	if err != nil {
		t.Fatal(err)
	}
	notices := &fakeNotificationPublisher{}
	service := drills.NewService(drills.Deps{Repo: repo, Clock: fixedClock{now: long}, Notifications: notices, Restores: answers{}})
	t.Cleanup(func() { _ = service.Shutdown(context.Background()) })
	if err := service.Reconcile(t.Context()); err != nil {
		t.Fatal(err)
	}
	for state, id := range ids {
		got, err := repo.Get(t.Context(), id)
		if err != nil || got.Status != drills.StatusNotTested || got.NotificationState != drills.NotificationNone || !strings.Contains(got.Error, "restarted") {
			t.Fatalf("the drill that was %s = %+v, %v", state, got, err)
		}
	}
	if got, err := repo.Get(t.Context(), failed.ID); err != nil || got.Status != drills.StatusFailed || got.Error != "content mismatch" {
		t.Fatalf("the failed drill = %+v, %v", got, err)
	}
	if len(notices.events) != 1 || strings.Contains(fmt.Sprint(notices.events[0].Payload["body"]), "restarted") {
		t.Fatalf("notices = %+v, want only that of the failed drill", notices.events)
	}
}
