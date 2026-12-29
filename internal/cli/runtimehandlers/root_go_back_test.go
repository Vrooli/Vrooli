package runtimehandlers

import (
	"strings"
	"testing"

	"github.com/vrooli/cli-core/cliutil"
)

func TestAnAgentMayLookAtTheWayBackAndNotTakeIt(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("VROOLI_HOME", "")
	previous := callerKindFn
	callerKindFn = func() cliutil.CallerKind { return cliutil.CallerKindVrooliAgent }
	t.Cleanup(func() { callerKindFn = previous })
	root := func() (string, error) { return t.TempDir(), nil }
	for _, args := range [][]string{nil, {"--yes"}} {
		var out, problem strings.Builder
		if code := runRootGoBack(t.Context(), args, nil, &out, &problem, root); code != 1 || !strings.Contains(problem.String(), "operator decision") {
			t.Errorf("%v: code %d, %q", args, code, problem.String())
		}
	}
	var out, problem strings.Builder
	runRootGoBack(t.Context(), []string{"--dry-run"}, nil, &out, &problem, root)
	if strings.Contains(problem.String(), "operator decision") {
		t.Errorf("a look was refused: %q", problem.String())
	}
}
