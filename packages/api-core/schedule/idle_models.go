package schedule

import (
	"context"
	"time"
)

// WatchIdleModelReleases checks the shared window for this resource. Busy or
// unavailable models are retried inside the window. The owner's callback must
// fence active use and report success for a model that is already absent.
func WatchIdleModelReleases(ctx context.Context, path, resource string, interval time.Duration, release func(context.Context, string) error) {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	var start, end time.Time
	var done map[string]bool
	for ctx.Err() == nil {
		window, err := ReadMaintenance(path, time.Now())
		if err == nil && window != nil && window.Active {
			if !start.Equal(window.Start) || !end.Equal(window.End) {
				start, end = window.Start, window.End
				done = make(map[string]bool)
			}
			for _, target := range window.IdleModels {
				if target.Resource != resource || done[target.Model] {
					continue
				}
				deadline := time.Now().Add(10 * time.Second)
				if end.Before(deadline) {
					deadline = end
				}
				attempt, cancel := context.WithDeadline(ctx, deadline)
				if attempt.Err() == nil && release(attempt, target.Model) == nil {
					done[target.Model] = true
				}
				cancel()
			}
		} else if err == nil {
			start, end = time.Time{}, time.Time{}
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}
