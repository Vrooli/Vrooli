// Package observations provides the control plane's health results to tests.
package observations

import (
	"context"
	"testing"
	"time"

	"github.com/vrooli/vrooli/internal/controlplane"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/doors"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/testutil"
)

// New puts the setup markers in a private home and lets a test change the
// last observation of a resource without changing settings or restarting.
func New(t *testing.T) func(string, bool) {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	t.Setenv("SUDO_USER", "")
	t.Setenv("VROOLI_SOURCE_ROOT", testutil.Checkout())
	seen := map[string]controlplane.ResourceHealth{}
	testutil.Swap(t, &doors.ResourceHealth, func(context.Context) (map[string]controlplane.ResourceHealth, error) {
		return seen, nil
	})
	return func(name string, ok bool) {
		state := controlplane.StateTrouble
		if ok {
			state = controlplane.StateRunning
		}
		seen[name] = controlplane.ResourceHealth{State: state, ObservedAt: time.Now()}
	}
}
