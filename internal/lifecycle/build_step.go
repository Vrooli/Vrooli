package lifecycle

import (
	"context"
	"fmt"
	"io"

	"github.com/vrooli/vrooli/internal/scenario"
	"github.com/vrooli/vrooli/internal/shell"
)

const (
	buildStepTail  = 2 << 10 // of its output, kept for the error
	buildStepLines = 3
)

// runBuildStep runs one step of building a component. Its error carries what
// the step said last: "exit status 1" alone tells nobody what to mend, and the
// output itself is in a log that the reader of the error may not have.
func (r *Runner) runBuildStep(ctx context.Context, item scenario.Scenario, component string, step scenario.PhaseStep, env map[string]string, output io.Writer) error {
	said := &shell.Tail{Limit: buildStepTail}
	err := r.runForegroundStep(ctx, item, phasesSetup, step, env, io.MultiWriter(output, said))
	if err == nil {
		return nil
	}
	if reason := said.LastLines(buildStepLines); reason != "" {
		return fmt.Errorf("build component %s: %w: %s", component, err, reason)
	}
	return fmt.Errorf("build component %s: %w", component, err)
}
