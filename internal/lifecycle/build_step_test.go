package lifecycle

import (
	"bytes"
	"context"
	"errors"
	"io"
	"testing"

	"github.com/vrooli/vrooli/internal/scenario"
)

// "exit status 1" alone tells nobody what to mend.
func TestABuildErrorSaysWhatTheCompilerSaidLast(t *testing.T) {
	exit := errors.New("exit status 1")
	for name, tc := range map[string]struct{ said, want string }{
		"a compiler":   {"go: downloading x\n# app\n./main.go:5:2: undefined: foo\n\n", "build component api: exit status 1: go: downloading x; # app; ./main.go:5:2: undefined: foo"},
		"a silent one": {"\n", "build component api: exit status 1"},
	} {
		runner := &Runner{}
		runner.deps.runForegroundStep = func(_ context.Context, _ scenario.Scenario, _ string, _ scenario.PhaseStep, _ map[string]string, out io.Writer) error {
			_, _ = io.WriteString(out, tc.said)
			return exit
		}
		var log bytes.Buffer
		err := runner.runBuildStep(t.Context(), scenario.Scenario{}, "api", scenario.PhaseStep{}, nil, &log)
		if !errors.Is(err, exit) || err.Error() != tc.want {
			t.Errorf("%s: %v", name, err)
		}
		if log.String() != tc.said {
			t.Errorf("%s: the log holds %q", name, log.String())
		}
	}
}
