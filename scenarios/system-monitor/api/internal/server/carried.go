package server

// DOC: docs/reference/configuration.md#calls-from-another-computer

import (
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"

	"github.com/vrooli/api-core/authn"
	"github.com/vrooli/api-core/identity"
	"github.com/vrooli/api-core/nodecaller"
	"github.com/vrooli/platform-go/nodestate"
	"github.com/vrooli/vrooli/packages/proto/gen/go/system-monitor/v1/capacity/capacityconnect"
	tasksconnect "github.com/vrooli/vrooli/packages/proto/gen/go/system-monitor/v1/tasks/tasks_v1connect"
)

const (
	systemMonitorScenario = "system-monitor"
	// An app that asks on its own, with no person there, is named like this.
	otherSystemMonitor = nodecaller.FromApp + systemMonitorScenario
)

// taskCalls are what System Monitor on another computer asks while nobody is
// there: whether a task fits, to run it, and how it went.
var taskCalls = []string{
	tasksconnect.TaskServiceListKindsProcedure,
	capacityconnect.CapacityServiceCheckJobFitProcedure,
	capacityconnect.CapacityServiceGetCapacityQueueProcedure,
	capacityconnect.CapacityServiceQueueJobProcedure,
	capacityconnect.CapacityServiceQueueKindJobProcedure,
	capacityconnect.CapacityServiceControlJobProcedure,
}

// newCarriedCallers knows who asks from the computer that this one joined.
func newCarriedCallers(stateDir string) authn.Provider {
	return &nodecaller.Provider{Scenario: systemMonitorScenario, StateDir: stateDir, Scopes: carriedScopes}
}

// carriedScopes is what a level holds here. Joining gives the other computer
// full control, and only a person here can limit that. A level this app does not
// know is no more than looking.
func carriedScopes(level string) []string {
	switch level {
	case nodestate.LevelFull:
		return []string{systemMonitorRead, systemMonitorWrite, systemMonitorDestructive}
	case nodestate.LevelOperate:
		return []string{systemMonitorRead, systemMonitorWrite}
	}
	return []string{systemMonitorRead}
}

// carriedEffect is what a call from another computer needs here. To operate is
// to run the ready-made kinds and to steer the queue. Every other change needs
// full control, because some of them can run any command: a script takes its
// text from the caller.
func carriedEffect(path string, effect apiAuthEffect) apiAuthEffect {
	switch path {
	case tasksconnect.TaskServiceFindPlacesProcedure, tasksconnect.TaskServiceFindRentalChangeProcedure:
		// These ask Compute Manager with the session of this computer's owner.
		return authEffectDestructive
	case capacityconnect.CapacityServiceQueueKindJobProcedure, capacityconnect.CapacityServiceControlJobProcedure:
		return authEffectWrite
	}
	if effect == authEffectRead {
		return effect
	}
	return authEffectDestructive
}

// carried decides about a call that Vrooli Bridge brought from another
// computer. It arrives from this computer's own address, so nothing that trusts
// that address, or a missing sign-in, may decide about it.
func (p *apiAuthPolicy) carried(next http.Handler) http.Handler {
	checked := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		principal, ok := identity.PrincipalFromContext(r.Context())
		if !ok || !principal.IsVerified() || principal.Source != identity.SourceOtherComputer || showsAgent(r) {
			writeAPIAuthFailure(w, r, p.log, http.StatusUnauthorized, "This call from another computer does not prove who asks.")
			return
		}
		route := classifyAPIAuthRoute(r)
		foreign := strings.HasPrefix(r.URL.Path, "/vrooli.") && !strings.HasPrefix(r.URL.Path, "/vrooli.system_monitor.")
		unattended := principal.Kind == identity.ActorService
		// The proof is for this app only, so it opens neither a way to sign in
		// here nor the other apps behind this one.
		if route.public || route.here || foreign || unattended && (principal.Subject != otherSystemMonitor || !slices.Contains(taskCalls, r.URL.Path)) {
			writeAPIAuthFailure(w, r, p.log, http.StatusForbidden, "This cannot be asked from another computer.")
			return
		}
		if effect := carriedEffect(r.URL.Path, route.effect); !principalAllowsEffect(principal, effect) {
			level := nodestate.LevelFull
			if effect == authEffectWrite {
				level = nodestate.LevelOperate
			}
			// Read on the computer that asked.
			writeAPIAuthFailure(w, r, p.log, http.StatusForbidden, nodestate.LimitedHere+`this needs the level "`+level+`". The limit can be lifted there`)
			return
		}
		next.ServeHTTP(w, r)
	})
	// A sign-in that this computer accepts from its own people counts for
	// nothing here, so this is the only provider.
	return authn.Middleware(authn.Config{Providers: []authn.Provider{p.callers}})(checked)
}

// agentStateDir is where the part of Vrooli Bridge that runs here keeps what it
// knows. Without a home it is a place that does not exist, and no proof counts.
func agentStateDir() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return filepath.Join(os.DevNull, "none")
	}
	return nodestate.DefaultStateDir(runtime.GOOS, home, os.Getenv)
}
