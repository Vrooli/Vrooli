package schedule

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"
)

func TestWatchIdleModelReleasesRetriesBusyModelAndHonorsOwner(t *testing.T) {
	path := filepath.Join(t.TempDir(), "window.json")
	now := time.Now()
	window := MaintenanceWindow{
		Start: now.Add(-time.Minute), End: now.Add(time.Minute), AllowInteractive: true,
		IdleModels: []IdleModel{{Resource: "ollama", Model: "embedding:latest"}, {Resource: "other", Model: "foreign:latest"}},
	}
	if err := WriteMaintenance(path, window); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
	defer cancel()
	done := make(chan struct{})
	calls := make(chan string, 8)
	go func() {
		defer close(done)
		count := 0
		WatchIdleModelReleases(ctx, path, "ollama", 10*time.Millisecond, func(attempt context.Context, model string) error {
			if _, ok := attempt.Deadline(); !ok {
				return errors.New("attempt has no deadline")
			}
			select {
			case calls <- model:
			case <-attempt.Done():
				return attempt.Err()
			}
			count++
			if count == 1 {
				return errors.New("busy")
			}
			return nil
		})
	}()
	for range 2 {
		select {
		case model := <-calls:
			if model != "embedding:latest" {
				t.Fatalf("released another owner’s model %q", model)
			}
		case <-ctx.Done():
			t.Fatal("scheduled request did not retry the busy model")
		}
	}
	select {
	case model := <-calls:
		t.Fatalf("successful model was selected again: %s", model)
	case <-time.After(50 * time.Millisecond):
	}
	cancel()
	<-done
}
