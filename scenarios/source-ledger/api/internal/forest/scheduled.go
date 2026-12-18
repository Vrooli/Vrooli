package forest

import (
	"context"
	"log/slog"
	"time"

	"source-ledger/internal/policy"

	"github.com/vrooli/api-core/schedule"
)

const (
	scheduledInterval   = time.Minute
	scheduledDuration   = 6 * time.Minute
	scheduledPairWindow = 256
)

// RunScheduled visits eligible corpora in order and wraps after the last one.
// It shares the explicit compaction lock and yields to an active operator run.
func (s *Service) RunScheduled(ctx context.Context, clock schedule.Clock, logger *slog.Logger, nextScope func(context.Context, string) (string, error)) {
	timer := clock.NewTimer(scheduledInterval)
	defer timer.Stop()
	var after string
	for {
		select {
		case <-ctx.Done():
			return
		case <-timer.C():
			scope, err := nextScope(ctx, after)
			if err == nil && scope != "" {
				after = scope
				if s.runMu.TryLock() {
					err = s.runScheduledScope(policy.WithScope(ctx, scope))
					s.runMu.Unlock()
				}
			}
			if err != nil && ctx.Err() == nil {
				logger.WarnContext(ctx, "scheduled corpus compaction deferred", "scope", scope, "error", err)
			}
			timer.Reset(scheduledInterval)
		}
	}
}

func (s *Service) runScheduledScope(ctx context.Context) error {
	pass, cancel := context.WithTimeout(ctx, scheduledDuration)
	defer cancel()
	config, err := s.configFor(pass)
	if err != nil {
		return err
	}
	_, err = s.runLocked(pass, config, 1, scheduledPairWindow)
	return err
}
