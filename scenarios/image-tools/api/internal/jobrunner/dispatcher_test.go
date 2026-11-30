package jobrunner

import (
	"context"
	"errors"
	"strings"
	"testing"

	internaljobs "image-tools/internal/jobs"
)

func TestDispatcherUnregisteredOperationFailsCleanly(t *testing.T) {
	d := New()
	_, err := d.Run(context.Background(), internaljobs.Job{Operation: "upscale"}, func(int, string) {})
	if !errors.Is(err, ErrNoRunner) {
		t.Fatalf("expected ErrNoRunner, got %v", err)
	}
}

func TestDispatcherRoutesToRegisteredHandler(t *testing.T) {
	d := New()
	d.Register("resize", func(_ context.Context, job internaljobs.Job, emit func(int, string)) (internaljobs.Result, error) {
		emit(50, "halfway")
		return internaljobs.Result{Ref: "out/" + job.ID}, nil
	})

	var gotProgress int
	result, err := d.Run(context.Background(), internaljobs.Job{ID: "j1", Operation: "resize"}, func(p int, _ string) {
		gotProgress = p
	})
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	if ref := result.Ref; ref != "out/j1" {
		t.Fatalf("ref = %q, want out/j1", ref)
	}
	if gotProgress != 50 {
		t.Fatalf("progress = %d, want 50", gotProgress)
	}
}

func TestDispatcherDuplicateRegistrationPanics(t *testing.T) {
	d := New()
	d.Register("resize", func(context.Context, internaljobs.Job, func(int, string)) (internaljobs.Result, error) {
		return internaljobs.Result{}, nil
	})
	defer func() {
		if recover() == nil {
			t.Fatal("expected panic on duplicate registration")
		}
	}()
	d.Register("resize", func(context.Context, internaljobs.Job, func(int, string)) (internaljobs.Result, error) {
		return internaljobs.Result{}, nil
	})
}

func TestWrapAdmissionPreservesDefaultAndReleasesBothOnPartialFailure(t *testing.T) {
	var events []string
	failure := errors.New("CPU admission refused")
	d := New(func(ctx context.Context, _ internaljobs.Job) (internaljobs.Admission, error) {
		events = append(events, "cpu")
		return internaljobs.Admission{Context: ctx, ReleaseRetryable: true, Release: func(context.Context) error { events = append(events, "release-cpu"); return nil }}, failure
	})
	d.WrapAdmission("video", func(ctx context.Context, _ internaljobs.Job) (internaljobs.Admission, error) {
		events = append(events, "review")
		return internaljobs.Admission{Context: ctx, ReleaseRetryable: true, Release: func(context.Context) error { events = append(events, "release-review"); return nil }}, nil
	})
	a, err := d.Admit(context.Background(), internaljobs.Job{Operation: "video"})
	if !errors.Is(err, failure) || a.Release == nil || !a.ReleaseRetryable {
		t.Fatalf("admission=%+v err=%v", a, err)
	}
	if err := a.Release(context.Background()); err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(events, ","); got != "review,cpu,release-cpu,release-review" {
		t.Fatalf("order=%s", got)
	}
}
