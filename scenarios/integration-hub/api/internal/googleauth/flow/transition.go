package flow

import "github.com/vrooli/vrooli/scenarios/integration-hub/api/internal/googleauth/flow/generated"

// TransitionAttempt delegates the formal topology to generated state names.
func TransitionAttempt(status generated.Status, event generated.Event) (generated.Status, error) {
	return generated.TransitionAttemptStatus(status, event)
}
