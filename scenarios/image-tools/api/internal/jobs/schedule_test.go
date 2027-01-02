package jobs

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"image-tools/internal/access"
)

func TestOwnerCanPauseAndRescheduleARestartableDownload(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	var runs atomic.Int32
	m := startManager(t, Config{Restartable: always, Resumable: always, Runner: func(ctx context.Context, _ Job, emit func(int, string)) (Result, error) {
		if runs.Add(1) == 1 {
			emit(18, "fetching")
			<-ctx.Done()
			return Result{}, ctx.Err()
		}
		return Result{Ref: "done"}, nil
	}})
	j, err := m.Submit(ctx, Spec{Operation: "get", Payload: []byte("{}")})
	if err != nil {
		t.Fatal(err)
	}
	waitFor(t, "download started", func() bool { return state(t, m, j.ID).Progress == 18 })
	if err := m.Schedule(access.WithOwner(ctx, "another"), j.ID, "pause"); !errors.Is(err, ErrNotFound) {
		t.Fatal("another owner changed the download")
	}
	if err := m.Schedule(ctx, j.ID, "pause"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "resources released", func() bool { return state(t, m, j.ID).State == StateQueued })
	if !scheduledLater(state(t, m, j.ID), time.Now()) {
		t.Fatal("queue forgot the pause")
	}
	if err := m.Schedule(ctx, j.ID, "tonight"); err != nil {
		t.Fatal(err)
	}
	stored, err := m.st.get(ctx, j.ID)
	if err != nil || !scheduledLater(stored, time.Now()) || scheduledLater(stored, time.Now().Add(26*time.Hour)) {
		t.Fatalf("defer state = %#v %v", stored, err)
	}
	if err := m.Schedule(ctx, j.ID, "resume"); err != nil {
		t.Fatal(err)
	}
	got, err := m.Wait(ctx, j.ID)
	if err != nil || got.State != StateSucceeded || runs.Load() != 2 {
		t.Fatalf("got %+v after %d starts, %v", got, runs.Load(), err)
	}
}
