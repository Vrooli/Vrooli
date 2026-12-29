package sources

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"time"

	"data-backup-manager/internal/effectguard"
)

// CommandRunner is the process-exec boundary for source resource CLIs.
// Production wires ExecRunner; tests wire mocks.FakeCommandRunner to record
// calls and assert argv shape (notably: no secret ever appears in argv).
//
// seam: CommandRunner is the process-exec boundary for source resource CLIs.
type CommandRunner interface {
	Run(ctx context.Context, name string, args ...string) ([]byte, error)
}

// ExecRunner is the production CommandRunner. It shells out to the named
// binary via os/exec and returns stdout. A non-zero exit code surfaces as
// an error that wraps stderr so callers can record a failed run without
// losing context.
type ExecRunner struct{}

// grace is how long a command that is to stop has for ending its own work.
const grace = 15 * time.Second

// Compile-time guarantee.
var _ CommandRunner = ExecRunner{}

// Run executes name with args and returns stdout. On a non-zero exit the
// stderr is appended to the error message for diagnostics.
func (r ExecRunner) Run(ctx context.Context, name string, args ...string) ([]byte, error) {
	if err := effectguard.Check(ctx); err != nil {
		return nil, err
	}
	return runCommand(ctx, grace, name, args...)
}

func runCommand(ctx context.Context, grace time.Duration, name string, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, name, args...)
	// These commands have others work for them. Killed at once, such a command
	// leaves that work running for nobody; asked first, it ends it. Windows can't
	// ask.
	cmd.Cancel = func() error {
		if err := cmd.Process.Signal(os.Interrupt); err != nil {
			return cmd.Process.Kill()
		}
		return nil
	}
	cmd.WaitDelay = grace
	out, err := cmd.Output()
	if stopped := ctx.Err(); stopped != nil && err != nil {
		return nil, fmt.Errorf("%s was stopped: %w", name, stopped)
	}
	if err != nil {
		var exitErr *exec.ExitError
		if ee, ok := err.(*exec.ExitError); ok {
			exitErr = ee
			return nil, fmt.Errorf("%s %v: %w: %s", name, args, err, string(exitErr.Stderr))
		}
		return nil, fmt.Errorf("%s %v: %w", name, args, err)
	}
	return out, nil
}
