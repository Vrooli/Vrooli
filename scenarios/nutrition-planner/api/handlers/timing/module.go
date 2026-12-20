package timing

import (
	"github.com/gorilla/mux"
	"github.com/vrooli/api-core/connectx"
	connect "github.com/vrooli/vrooli/packages/proto/gen/go/nutrition-planner/v1/timing/timing_v1connect"

	"nutrition-planner/internal/module"
	"nutrition-planner/internal/plannerlink"
	"nutrition-planner/internal/reminders"
	internal "nutrition-planner/internal/timing"
	"nutrition-planner/internal/workspace"
)

// Module mounts the timing contract. The service also runs the background
// planner sync and reminder pass started from main.
func Module(service *Service, workspaces workspace.Service) module.Module {
	path, handler := connect.NewTimingServiceHandler(NewConnectHandler(service, workspaces))
	return module.Module{Name: "timing", Mount: func(r *mux.Router) {
		connectx.RegisterServices(r, connectx.ServiceMount{Path: path, Handler: handler})
	}, Endpoints: Endpoints}
}

// Schema returns the learning, planner request and reminder tables.
func Schema() string {
	return internal.Schema() + "\n" + plannerlink.Schema() + "\n" + reminders.Schema()
}
