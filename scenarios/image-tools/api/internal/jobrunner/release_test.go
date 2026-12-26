package jobrunner

import (
	"context"
	"errors"
	"testing"
	"time"

	"image-tools/internal/jobs"
	"image-tools/internal/safety"
)

func TestReleasedComputeStillFinishesOnTheOwnerJob(t *testing.T) {
	d := New(func(ctx context.Context, _ jobs.Job) (jobs.Admission, error) {
		lease, release := context.WithCancel(ctx)
		return jobs.Admission{Context: lease, Release: func(context.Context) error {
			release()
			return nil
		}}, nil
	})
	d.Decisions = &safety.Decisions{}
	job, cancel := context.WithCancel(t.Context())
	defer cancel()
	admission, err := d.Admit(job, jobs.Job{Operation: "maintenance"})
	if err != nil {
		t.Fatal(err)
	}
	run, stop := context.WithTimeout(admission.Context, time.Minute)
	defer stop()
	if err := admission.Release(job); err != nil {
		t.Fatal(err)
	}
	finish, end := releaseContext(run)
	defer end()
	deadline, _ := run.Deadline()
	if got, ok := finish.Deadline(); !ok || !got.Equal(deadline) {
		t.Fatal("execution limit did not reach output review")
	}
	if finish.Err() != nil || safety.FromContext(finish) != d.Decisions {
		t.Fatal("releasing compute claims canceled or detached the output check")
	}
	cancel()
	if !errors.Is(finish.Err(), context.Canceled) {
		t.Fatal("the owner must still be able to cancel output checks")
	}
}

func TestLeaseLossStillStopsRelease(t *testing.T) {
	job := t.Context()
	lease, lose := context.WithCancelCause(context.WithValue(job, releaseContextKey{}, job))
	lost := errors.New("reservation expired")
	lose(lost)
	finish, end := releaseContext(lease)
	defer end()
	if !errors.Is(context.Cause(finish), lost) {
		t.Fatal("lease loss was mistaken for voluntary release")
	}
}
