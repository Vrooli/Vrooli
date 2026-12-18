package clock

import (
	"context"
	"errors"
	"fmt"
	"runtime"

	"github.com/vrooli/vrooli/internal/hostreqkit"
)

// ApplyForSetupPrivilegeWorker runs one fixed clock command selected by the
// safeguard. The worker protocol carries only the closed method enum; command
// names and arguments remain owned by syncMethods.
func ApplyForSetupPrivilegeWorker(ctx context.Context, method hostreqkit.ClockSyncMethod) error {
	if runtime.GOOS != "linux" {
		return fmt.Errorf("automatic clock sync is unsupported on %s", runtime.GOOS)
	}
	if !method.Valid() {
		return errors.New("unsupported clock synchronization method")
	}
	for _, candidate := range syncMethods {
		if candidate.Name == string(method) {
			return hostreqkit.RunCommandFn(candidate.Command, candidate.Args, hostreqkit.EnsureOptions{Context: ctx})
		}
	}
	return errors.New("unsupported clock synchronization method")
}
