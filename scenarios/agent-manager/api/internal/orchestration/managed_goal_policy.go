// Reads the host policy for requiring the OpenCode goal loop at dispatch.
package orchestration

import (
	"os"
	"strings"
)

// managedOpenCodeGoalLoopRequiredEnv restores the hard requirement that a
// managed OpenCode research dispatch have the engine goal loop on. It is OFF by
// default and is expected to stay off: the operator's policy is that the
// goal-loop presence must not, by itself, block a managed launch. It exists so
// the requirement is configurable, not so it is enabled. Set it to a truthy
// value only on a host that deliberately wants the old hard gate back.
const managedOpenCodeGoalLoopRequiredEnv = "AGENT_MANAGER_REQUIRE_MANAGED_OPENCODE_GOAL_LOOP"

// managedOpenCodeGoalLoopRequired reports the operator's policy switch. Off
// unless explicitly turned on with 1, true, yes or on.
func managedOpenCodeGoalLoopRequired() bool {
	switch strings.ToLower(strings.TrimSpace(os.Getenv(managedOpenCodeGoalLoopRequiredEnv))) {
	case "1", "true", "yes", "on":
		return true
	}
	return false
}
