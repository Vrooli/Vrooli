package main

import (
	"context"
	"log/slog"
	"time"

	"github.com/vrooli/api-core/retention"
	"github.com/vrooli/api-core/retention/sqlitemaintenance"
	"github.com/vrooli/api-core/schedule"
)

const sqliteDatabaseFilename = "react-component-library.db"

// startSQLiteMaintenance reclaims pages released by domain retention. Wait one
// interval before the first pass to let the serving pools finish startup work.
func startSQLiteMaintenance(ctx context.Context, db sqlitemaintenance.Handle, clock schedule.Clock, logger *slog.Logger) <-chan struct{} {
	policy := sqlitemaintenance.DefaultPolicy()
	policy.BatchPages = 256
	policy.TickBudget = time.Second
	timer := clock.NewTimer(retention.DefaultInterval)
	done := make(chan struct{})
	go func() {
		defer close(done)
		runSQLiteMaintenance(ctx, db, timer, policy, logger)
	}()
	return done
}

func runSQLiteMaintenance(ctx context.Context, db sqlitemaintenance.Handle, timer schedule.Timer, policy sqlitemaintenance.Policy, logger *slog.Logger) {
	defer timer.Stop()
	var lastDeferral string
	for {
		select {
		case <-ctx.Done():
			return
		case <-timer.C():
			result, err := sqlitemaintenance.Maintain(ctx, db, sqlitemaintenance.Options{Policy: policy, Logger: logger})
			if ctx.Err() != nil {
				return
			}
			if err != nil {
				logger.WarnContext(ctx, "SQLite page maintenance failed", "error", err)
			} else if result.Deferred != "" && result.Deferred != lastDeferral {
				logger.WarnContext(ctx, "SQLite page maintenance deferred", "reason", result.Deferred, "free_bytes", result.Before.FreeBytes)
			}
			if result.ReturnedPages > 0 || result.ReclaimedBytes > 0 {
				logger.InfoContext(ctx, "SQLite page maintenance complete", "returned_pages", result.ReturnedPages, "reclaimed_bytes", result.ReclaimedBytes)
			}
			lastDeferral = result.Deferred
			timer.Reset(retention.DefaultInterval)
		}
	}
}
