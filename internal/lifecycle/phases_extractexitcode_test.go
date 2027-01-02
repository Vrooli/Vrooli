package lifecycle

import (
	"errors"
	"fmt"
	"testing"
)

type codedError int

func (e codedError) Error() string { return "it stopped" }
func (e codedError) ExitCode() int { return int(e) }

func TestAFailureNeverReportsSuccess(t *testing.T) {
	for name, test := range map[string]struct {
		err  error
		want int
	}{
		"no failure":                   {nil, 0},
		"a failure without a code":     {errors.New("unknown driver"), 1},
		"a failure that says zero":     {codedError(0), 1},
		"a failure with its own code":  {fmt.Errorf("start: %w", codedError(7)), 7},
		"a step that failed at launch": {newPhaseStepError("notes", "develop", "start-api", "", errors.New("unknown driver")), 1},
	} {
		if got := extractExitCode(test.err); got != test.want {
			t.Errorf("%s: exit code %d, want %d", name, got, test.want)
		}
	}
}
