package calendar

import (
	"log"

	"github.com/gorilla/mux"
	"github.com/vrooli/api-core/connectx"
	"github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/discovery"
	"github.com/vrooli/api-core/schedule"
	c "github.com/vrooli/vrooli/packages/proto/gen/go/personal-planner/v1/calendar/calendar_v1connect"

	d "personal-planner/internal/calendar"
	"personal-planner/internal/module"
	"personal-planner/internal/portfoliosync"
)

// Module mounts the calendar. portfolio is this installation's Portfolio
// (nil without one); the feed refreshes it on read when due.
func Module(db *database.RoutedDB, clock schedule.Clock, logger *log.Logger, previewJobs *d.SchedulePreviewJobs, portfolio *portfoliosync.Sync) module.Module {
	repository := d.NewSQLiteRepository(db, clock)
	service := d.NewService(repository, d.WithAppRegistry(appRegistry()), d.WithFeedContributors(feedContributors(db, clock, discovery.ResolveExternalURL)...))
	events := d.NewEventService(repository.(d.EventRepository))
	path, handler := c.NewCalendarServiceHandler(NewConnectHandler(Deps{Service: service, PreviewJobs: previewJobs, Events: events, Logger: logger, Clock: clock, Portfolio: portfolioFor(portfolio, db)}))
	return module.Module{Name: "calendar", Mount: func(r *mux.Router) {
		connectx.RegisterServices(r, connectx.ServiceMount{Path: path, Handler: handler})
		mountEventRoutes(r, events)
		mountMoveRoutes(r, service)
	}, Endpoints: Endpoints}
}
func Schema() string { return d.Schema() }

func portfolioFor(portfolio *portfoliosync.Sync, db *database.RoutedDB) *portfoliosync.Workspace {
	if portfolio == nil {
		return nil
	}
	workspace := portfolio.For(db)
	return &workspace
}
