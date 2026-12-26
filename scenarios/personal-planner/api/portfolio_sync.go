package main

import (
	"context"
	"errors"
	"log"
	"time"

	"github.com/vrooli/api-core/database"

	"personal-planner/internal/portfoliosync"
	"personal-planner/internal/workspaceaccess"
)

// portfolioSyncTick is the background cadence, the same as the reminder
// dispatcher's; each pass reads Portfolio only when the saved observation is
// portfoliosync.BackgroundEvery old.
const portfolioSyncTick = 20 * time.Second

// startPortfolioSync keeps the installation owner's Portfolio observation
// fresh without any page asking. Reminders read the saved observation, so
// they need no reader of their own.
func startPortfolioSync(parent context.Context, workspaces *workspaceaccess.Store, sync *portfoliosync.Sync, ownerKey string, logger *log.Logger) func() {
	if !sync.Configured() || ownerKey == "" {
		return func() {}
	}
	ctx, cancel := context.WithCancel(parent)
	done := make(chan struct{})
	go func() {
		defer close(done)
		ticker := time.NewTicker(portfolioSyncTick)
		defer ticker.Stop()
		for {
			err := workspaces.WithBackgroundWorkspace(ctx, ownerKey, func(db *database.RoutedDB) error {
				return sync.RefreshInBackground(ctx, db)
			})
			// The owner's workspace appears on their first visit.
			if err != nil && !errors.Is(err, workspaceaccess.ErrWorkspaceMissing) && ctx.Err() == nil {
				logger.Printf("portfolio sync: the owner's workspace pass will retry: %v", err)
			}
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
			}
		}
	}()
	return func() {
		cancel()
		<-done
	}
}
