package orchestrator

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/vrooli/api-core/eventbus"
	"github.com/vrooli/api-core/machineactivity"
)

type activityClock struct{ now time.Time }

func (c *activityClock) Now() time.Time { return c.now }

type activityRecorder struct {
	mu   sync.Mutex
	sent []machineactivity.Activity
}

func (r *activityRecorder) Publish(a machineactivity.Activity) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.sent = append(r.sent, a)
}

var activityStart = time.Date(2026, 12, 18, 2, 0, 0, 0, time.UTC)

func activityService() (*Service, *activityClock, *activityRecorder) {
	clock := &activityClock{now: activityStart}
	sent := &activityRecorder{}
	s := &Service{clock: clock}
	s.SetActivityPublisher(sent)
	return s, clock, sent
}

func TestPressureRecoveryIsReportedFromStartToFinish(t *testing.T) {
	s, clock, sent := activityService()
	run := RecoveryRun{ID: "recovery-a-1", Status: RecoveryRunning, Trigger: "disk_pressure", Partition: "/", StartedAt: activityStart}
	s.reportRecoveryActivity(run)
	s.reportRecoveryActivity(run) // a repeated save is not re-sent
	clock.now = activityStart.Add(25 * time.Minute)
	run.Status, run.CompletedAt, run.ReclaimedBytes = RecoveryComplete, clock.now, 1503238554
	s.reportRecoveryActivity(run)
	if len(sent.sent) != 2 {
		t.Fatalf("sent %+v", sent.sent)
	}
	running, done := sent.sent[0], sent.sent[1]
	for _, a := range sent.sent {
		if err := a.Validate(); err != nil {
			t.Fatal(err)
		}
		if a.JobID != run.ID || a.ObjectType != "storage_job" || a.Title != "Disk cleanup" || a.Category != machineactivity.CategoryCleanup {
			t.Fatalf("identity %+v", a)
		}
	}
	if running.State != machineactivity.StateRunning || !running.ActualStart.Equal(activityStart) {
		t.Fatalf("running %+v", running)
	}
	if done.State != machineactivity.StateDone || done.Detail != "Freed 1.4 GB" || !done.ActualEnd.Equal(clock.now) || done.Sequence <= running.Sequence {
		t.Fatalf("done %+v", done)
	}
	if len(s.activity.reported) != 0 {
		t.Fatalf("finished run still tracked: %v", s.activity.reported)
	}
}

func TestRoutineRetentionIsReportedOnlyWhenItTakesTime(t *testing.T) {
	s, clock, sent := activityService()
	quick := RecoveryRun{ID: "recovery-a-2", Status: RecoveryRunning, Trigger: temporaryRetentionTrigger, StartedAt: activityStart}
	s.reportRecoveryActivity(quick)
	clock.now = activityStart.Add(20 * time.Second)
	quick.Status, quick.CompletedAt = RecoveryComplete, clock.now
	s.reportRecoveryActivity(quick)
	if len(sent.sent) != 0 {
		t.Fatalf("quick routine run reported: %+v", sent.sent)
	}
	slow := RecoveryRun{ID: "recovery-a-3", Status: RecoveryFailed, Trigger: temporaryRetentionTrigger, StartedAt: activityStart,
		CompletedAt: activityStart.Add(6 * time.Minute)}
	s.reportRecoveryActivity(slow)
	if len(sent.sent) != 1 || sent.sent[0].State != machineactivity.StateFailed || sent.sent[0].Title != "Temporary file cleanup" {
		t.Fatalf("slow routine run %+v", sent.sent)
	}
	if err := sent.sent[0].Validate(); err != nil {
		t.Fatal(err)
	}
}

type unreachableEvents struct{}

func (unreachableEvents) PublishDomainEvent(context.Context, eventbus.DomainEvent) error {
	return errors.New("connection refused")
}

func TestActivityOutageNeverAffectsRecovery(t *testing.T) {
	clock := &activityClock{now: activityStart}
	s := &Service{clock: clock}
	publisher := &machineactivity.Publisher{Source: activitySource, Events: unreachableEvents{}, Timeout: time.Second, Logf: t.Logf}
	s.SetActivityPublisher(publisher)
	returned := make(chan struct{})
	go func() {
		s.reportRecoveryActivity(RecoveryRun{ID: "recovery-a-4", Status: RecoveryRunning, Trigger: "manual", StartedAt: activityStart})
		close(returned)
	}()
	select {
	case <-returned:
	case <-time.After(time.Second):
		t.Fatal("recovery blocked on the bus")
	}
	publisher.Wait()
	// No publisher configured is a no-op.
	(&Service{clock: clock}).reportRecoveryActivity(RecoveryRun{ID: "x", Status: RecoveryRunning})
}
