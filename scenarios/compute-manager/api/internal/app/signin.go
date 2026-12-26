package app

import (
	"compute-manager/internal/ownership"

	"github.com/vrooli/api-core/authn"
	"github.com/vrooli/api-core/browsersession"
	tasksconnect "github.com/vrooli/vrooli/packages/proto/gen/go/system-monitor/v1/tasks/tasks_v1connect"
	pairingconnect "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/pairing/pairing_v1connect"
)

// signIn mounts the owner's sign-in. It passes joining a computer on to Bridge
// and a computer's tasks on to System Monitor, with the owner's own proof.
// System Monitor owns the tasks, and it sees every call come from this computer.
// So who asks is settled here: seeing the tasks and planning a free one need no
// sign-in at this computer, and from elsewhere they need the owner. What costs
// money comes back to this app as a change to a rental, which always needs the
// owner.
func (a *App) signIn(mux mounter) {
	mux.Handle(browsersession.DoorPath, browsersession.NewDoor(a.Host.Auth, ownership.OwnerCapability))
	relay := &authn.Relay{Auth: a.Host.Auth, Resolve: a.Host.Resolve,
		MayLook:   ownership.LooksHere,
		MayChange: ownership.ChangesHere,
		Routes: []authn.RelayRoute{
			{Target: "vrooli-bridge", Procedure: pairingconnect.PairingServiceListPairingRequestsProcedure, Capability: "vrooli-bridge:read"},
			{Target: "vrooli-bridge", Procedure: pairingconnect.PairingServiceIssuePairingCodeProcedure, Capability: "vrooli-bridge:write"},
			{Target: "vrooli-bridge", Procedure: pairingconnect.PairingServiceApprovePairingProcedure, Capability: "vrooli-bridge:write"},
		}}
	for _, look := range []string{
		tasksconnect.TaskServiceListTasksProcedure, tasksconnect.TaskServiceGetTaskProcedure, tasksconnect.TaskServiceListKindsProcedure,
		tasksconnect.TaskServiceEstimateProcedure, tasksconnect.TaskServiceFindPlacesProcedure, tasksconnect.TaskServiceFindRentalChangeProcedure,
		tasksconnect.TaskServiceGetTrialProcedure,
	} {
		relay.Routes = append(relay.Routes, authn.RelayRoute{Target: "system-monitor", Procedure: look, Capability: "system-monitor:read", Look: true})
	}
	for _, change := range []string{tasksconnect.TaskServicePlanTaskProcedure, tasksconnect.TaskServiceUpdateTaskProcedure, tasksconnect.TaskServiceStartTrialProcedure} {
		relay.Routes = append(relay.Routes, authn.RelayRoute{Target: "system-monitor", Procedure: change, Capability: "system-monitor:write", Free: true})
	}
	signedIn := authn.Middleware(a.Host.Auth)(relay)
	for _, path := range relay.Paths() {
		mux.Handle(path, signedIn)
	}
}
