package main

import (
	"context"
	"errors"
	"log"
	"time"

	"github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/schedule"

	integrationsH "personal-planner/handlers/integrations"
	"personal-planner/internal/workspaceaccess"
)

func startCalendarRefresh(parent context.Context, workspaces *workspaceaccess.Store, clock schedule.Clock, logger *log.Logger, google integrationsH.GoogleCalendar) func() {
	owner := google.OwnerKey()
	if owner == "" {
		return func() {}
	}
	ctx, cancel := context.WithCancel(parent)
	done := make(chan struct{})
	go func() {
		defer close(done)
		ticker := clock.NewTicker(time.Minute)
		defer ticker.Stop()
		for ctx.Err() == nil {
			err := workspaces.WithBackgroundWorkspace(ctx, owner, func(db *database.RoutedDB) error {
				return google.Refresh(ctx, db, clock, owner)
			})
			if err != nil && ctx.Err() == nil && !errors.Is(err, workspaceaccess.ErrWorkspaceMissing) {
				logger.Print("planner calendar: the configured workspace refresh will retry")
			}
			select {
			case <-ctx.Done():
				return
			case <-ticker.C():
			}
		}
	}()
	return func() {
		cancel()
		<-done
	}
}
