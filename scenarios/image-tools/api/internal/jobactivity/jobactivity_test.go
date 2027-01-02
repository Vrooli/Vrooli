package jobactivity

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/vrooli/api-core/eventbus"
	"github.com/vrooli/api-core/machineactivity"

	"image-tools/internal/jobs"
)

type recorder struct {
	mu   sync.Mutex
	sent []machineactivity.Activity
}

func (r *recorder) Publish(a machineactivity.Activity) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.sent = append(r.sent, a)
}

var created = time.Date(2026, 12, 18, 13, 0, 0, 0, time.UTC)

func reporterAt(now *time.Time) (*Reporter, *recorder) {
	sent := &recorder{}
	r := NewReporter(sent)
	r.Now = func() time.Time { return *now }
	return r, sent
}

func job(state jobs.State, estimate int) jobs.Job {
	return jobs.Job{ID: "job-1", Operation: "edit_instruct", State: state, EstimatedSeconds: estimate, CreatedAt: created, Message: "queued"}
}

func TestLongJobIsReportedThroughItsLifecycle(t *testing.T) {
	now := created
	r, sent := reporterAt(&now)
	queued := job(jobs.StateQueued, 600)
	r.Observe(queued)
	r.Observe(queued) // a repeated snapshot is not re-sent

	now = created.Add(time.Minute)
	started := now
	running := queued
	running.State, running.StartedAt, running.Message, running.Progress = jobs.StateRunning, &started, "denoising\nstep 3", 34
	r.Observe(running)
	running.Progress = 38 // same 10% step
	r.Observe(running)
	now = now.Add(time.Second)
	running.Progress = 64
	r.Observe(running)

	now = created.Add(9 * time.Minute)
	finished := now
	done := running
	done.State, done.FinishedAt, done.Message = jobs.StateSucceeded, &finished, "done"
	r.Observe(done)

	if len(sent.sent) != 4 {
		t.Fatalf("sent %d observations: %+v", len(sent.sent), sent.sent)
	}
	var last int64
	for i, a := range sent.sent {
		if err := a.Validate(); err != nil {
			t.Fatalf("observation %d invalid: %v", i, err)
		}
		if a.Sequence <= last {
			t.Fatalf("sequence did not increase at %d", i)
		}
		last = a.Sequence
		if a.JobID != "job-1" || a.ObjectType != ObjectType || a.Title != "Image Tools: edit instruct" || a.OwnerRoute != OwnerRoute {
			t.Fatalf("identity = %+v", a)
		}
	}
	first, second, third, fourth := sent.sent[0], sent.sent[1], sent.sent[2], sent.sent[3]
	if first.State != machineactivity.StateQueued || !first.PlannedEnd.Equal(created.Add(10*time.Minute)) || first.ActualStart != nil {
		t.Fatalf("queued = %+v", first)
	}
	if second.State != machineactivity.StateRunning || *second.ProgressPercent != 30 || second.Detail != "denoising" || !second.ActualStart.Equal(started) {
		t.Fatalf("running = %+v", second)
	}
	if *third.ProgressPercent != 60 {
		t.Fatalf("progress = %d", *third.ProgressPercent)
	}
	if fourth.State != machineactivity.StateDone || !fourth.ActualEnd.Equal(finished) {
		t.Fatalf("done = %+v", fourth)
	}
	// Terminal jobs are forgotten, so the reporter does not grow.
	if len(r.tracked) != 0 {
		t.Fatalf("tracked = %v", r.tracked)
	}
}

func TestShortAndTestJobsAreNotReported(t *testing.T) {
	now := created
	r, sent := reporterAt(&now)
	quick := job(jobs.StateQueued, 5)
	r.Observe(quick)
	end := created.Add(10 * time.Second)
	quick.State, quick.FinishedAt = jobs.StateSucceeded, &end
	r.Observe(quick)
	test := job(jobs.StateQueued, 3600)
	test.ID, test.TestMode = "test-job", true
	r.Observe(test)
	if len(sent.sent) != 0 {
		t.Fatalf("sent = %+v", sent.sent)
	}
}

func TestUnestimatedJobAppearsOnceItRunsLong(t *testing.T) {
	now := created
	r, sent := reporterAt(&now)
	started := created
	running := job(jobs.StateRunning, 0)
	running.StartedAt = &started
	r.Observe(running)
	now = created.Add(3 * time.Minute) // the 30 s progress heartbeat
	r.Observe(running)
	now = now.Add(time.Minute)
	canceled := running
	canceled.State = jobs.StateCanceled
	r.Observe(canceled)
	if len(sent.sent) != 2 || sent.sent[0].State != machineactivity.StateRunning || sent.sent[1].State != machineactivity.StateCanceled {
		t.Fatalf("sent = %+v", sent.sent)
	}
	if err := sent.sent[1].Validate(); err != nil {
		t.Fatal(err)
	}
}

type failingEvents struct{}

func (failingEvents) PublishDomainEvent(context.Context, eventbus.DomainEvent) error {
	return errors.New("vrooli-events is down")
}

// The real publisher with an unreachable bus never blocks or fails a job.
func TestBusOutageNeverAffectsJobs(t *testing.T) {
	publisher := &machineactivity.Publisher{Source: Source, Events: failingEvents{}, Timeout: time.Second, Logf: t.Logf}
	r := NewReporter(publisher)
	returned := make(chan struct{})
	go func() {
		r.Observe(job(jobs.StateQueued, 600))
		close(returned)
	}()
	select {
	case <-returned:
	case <-time.After(time.Second):
		t.Fatal("Observe blocked on the bus")
	}
	publisher.Wait()
}

func TestPlannerLinksToActivityAndNeverReceivesSharedJobs(t *testing.T) {
	r, sent := reporterAt(&created)
	work := job(jobs.StateRunning, 300)
	work.Owner = "shared-person"
	r.Observe(work)
	if len(sent.sent) != 0 {
		t.Fatal("shared job leaked to machine activity")
	}
	work.Owner = "personal-local-owner"
	r.Observe(work)
	if len(sent.sent) != 1 || sent.sent[0].OwnerRoute != "/activity" {
		t.Fatalf("planner link missing: %#v", sent.sent)
	}
}
