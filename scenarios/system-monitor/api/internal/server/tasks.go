package server

import (
	"context"
	"net/http"

	"github.com/vrooli/api-core/authn"
	"github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/folders/carrier"
	"github.com/vrooli/api-core/nodereach"
	"github.com/vrooli/api-core/operatorsession"
	capacityapp "github.com/vrooli/vrooli/internal/app/capacity"
	"github.com/vrooli/vrooli/packages/proto/gen/go/system-monitor/v1/capacity/capacityconnect"

	"github.com/vrooli/vrooli/scenarios/system-monitor/api/internal/config"
	"github.com/vrooli/vrooli/scenarios/system-monitor/api/internal/handlers"
	"github.com/vrooli/vrooli/scenarios/system-monitor/api/internal/tasks"
)

// newTaskService joins the task record with the queues of this computer and
// the others, with Compute Manager, and with the other apps that own work.
func newTaskService(cfg *config.Config, db *database.RoutedDB, capacity *handlers.CapacityHandler, auth authn.Config, resolve func(context.Context, string) (string, error)) *tasks.Service {
	session := operatorsession.LocalOwnerTokenProvider()
	here := http.NewServeMux()
	here.Handle(capacityconnect.NewCapacityServiceHandler(capacity))
	bridge := nodereach.New(nodereach.Config{Token: cfg.Server.BridgeToken, TokenProvider: session})
	return tasks.New(tasks.Options{
		DB:        db,
		Fleet:     &tasks.Reach{Bridge: bridge, Here: here},
		Compute:   &tasks.ComputeManager{Auth: auth, Resolve: resolve, Session: session},
		Sources:   tasks.Sources(tasks.Local{Resolve: resolve, Session: session}),
		Installed: tasks.InstalledHere,
		Kinds:     capacityapp.Service{},
		Folders:   &carrier.Carrier{Bridge: bridge},
	})
}
