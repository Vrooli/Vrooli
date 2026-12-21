package main

import (
	"context"
	"time"

	"landing-page-business-suite-api/internal/logx"
)

// The rehearsal composition alone installs the evidence sweeper. A pass only
// expires private archives and retries unacknowledged worker removals.
func (s *Server) startVerificationCleanup() func() {
	sweep := s.sweepVerifications
	if sweep == nil {
		return nil
	}
	stores := runtimeCommerceStoreContexts(s.routedDB)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		ticker := time.NewTicker(time.Minute)
		defer ticker.Stop()
		for {
			routes, err := stores(ctx)
			if err != nil {
				logx.Error("verification_cleanup_route_unavailable", nil)
			}
			for _, route := range routes {
				tick, stop := context.WithTimeout(route, 25*time.Second)
				counts, err := sweep(tick)
				stop()
				if err != nil && ctx.Err() == nil {
					logx.Error("verification_cleanup_incomplete", map[string]interface{}{"counts": counts})
				} else if counts.Examined > 0 {
					logx.Info("verification_cleanup", map[string]interface{}{"counts": counts})
				}
			}
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
			}
		}
	}()
	return func() { cancel(); <-done }
}
