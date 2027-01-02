package runtimehandlers

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/vrooli/cli-core/cliutil"
	runtimeapp "github.com/vrooli/vrooli/internal/app/runtime"
	"github.com/vrooli/vrooli/internal/controlplane"
	"github.com/vrooli/vrooli/internal/coreactivation"
	"github.com/vrooli/vrooli/internal/operatorstate"
	"github.com/vrooli/vrooli/internal/setupprivilege"
)

type fakeHelper struct {
	old      bool
	problem  error
	asked    int
	afterAsk func()
	runs     int
}

// Ask is where a password that isn't given stops it all.
func (h *fakeHelper) Ask(context.Context) error {
	h.asked++
	if h.afterAsk != nil {
		h.afterAsk()
	}
	return h.problem
}

func (h *fakeHelper) Installed() bool       { return true }
func (h *fakeHelper) Needed() (bool, error) { return h.old, nil }
func (h *fakeHelper) Run(context.Context) error {
	h.runs++
	if h.problem == nil {
		h.old = false
	}
	return h.problem
}

func withHelper(t *testing.T, helper *fakeHelper) {
	t.Helper()
	previous := helperOf
	helperOf = func(string, string, io.Writer) helperRenewal { return helper }
	t.Cleanup(func() { helperOf = previous })
}

func helperAdmission(t *testing.T) runtimeapp.RebaselineAdmission {
	t.Helper()
	path := filepath.Join(t.TempDir(), "vrooli")
	if err := os.WriteFile(path, []byte("qualified"), 0700); err != nil {
		t.Fatal(err)
	}
	sha, err := coreactivation.ImageDigest(t.Context(), path)
	if err != nil {
		t.Fatal(err)
	}
	return runtimeapp.RebaselineAdmission{PrivateCandidate: path, CandidateSHA: sha}
}

func TestTheHelperIsRenewedBeforeAnythingChanges(t *testing.T) {
	for name, tc := range map[string]struct {
		helper  *fakeHelper
		runs    int
		changed bool
	}{
		"old helper":        {helper: &fakeHelper{old: true}, runs: 1, changed: true},
		"no or same helper": {helper: &fakeHelper{}, changed: true},
		"password refused":  {helper: &fakeHelper{old: true, problem: errors.New("no password")}},
	} {
		t.Run(name, func(t *testing.T) {
			_, source := withForceSeams(t)
			checkout, _ := source()
			withCaller(t, cliutil.CallerKindUnknown, operatorPaneCgroup)
			withHelper(t, tc.helper)
			changed := false
			rebaselineRootFn = func(ctx context.Context, _ string, request runtimeapp.RebaselineRequest) (runtimeapp.RebaselineResult, error) {
				if err := request.BeforeEffects(ctx, helperAdmission(t)); err != nil {
					return runtimeapp.RebaselineResult{}, err
				}
				changed = true
				return runtimeapp.RebaselineResult{}, nil
			}
			terminal, err := os.Open(os.DevNull) // a character device, as a terminal is
			if err != nil {
				t.Fatal(err)
			}
			defer terminal.Close()
			var out, problem bytes.Buffer
			code := runRootRebaseline(t.Context(), []string{"runtime", "update", "rebaseline", checkout + "/candidate"}, terminal, &out, &problem, source)
			if changed != tc.changed || (code == 0) != tc.changed || tc.helper.runs != tc.runs {
				t.Errorf("changed %v, code %d, helper asked %d times; %s", changed, code, tc.helper.runs, problem.String())
			}
		})
	}
}

func TestRebaselineHelperUsesOnlyTheReviewedCandidate(t *testing.T) {
	candidate, source := withForceSeams(t)
	withCaller(t, cliutil.CallerKindUnknown, operatorPaneCgroup)
	admission := helperAdmission(t)
	qualified := &fakeHelper{old: true, afterAsk: func() {
		if err := os.WriteFile(admission.PrivateCandidate, []byte("replacement"), 0700); err != nil {
			t.Fatal(err)
		}
	}}
	original := &fakeHelper{old: true}
	withHelper(t, original)
	helperOf = func(program, root string, out io.Writer) helperRenewal {
		if program == admission.PrivateCandidate {
			return qualified
		}
		return original
	}
	rebaselineRootFn = func(ctx context.Context, _ string, request runtimeapp.RebaselineRequest) (runtimeapp.RebaselineResult, error) {
		return runtimeapp.RebaselineResult{}, request.BeforeEffects(ctx, admission)
	}
	terminal, err := os.Open(os.DevNull)
	if err != nil {
		t.Fatal(err)
	}
	defer terminal.Close()
	var out bytes.Buffer
	code := runRootRebaseline(t.Context(), []string{"runtime", "update", "rebaseline", candidate}, terminal, &out, &out, source)
	if code != 1 || !strings.Contains(out.String(), "private candidate changed") || qualified.asked != 1 || original.asked+original.runs+qualified.runs != 0 {
		t.Fatalf("code %d, qualified %+v, original %+v: %s", code, qualified, original, out.String())
	}
}

func TestAnAgentIsNotAskedForAPassword(t *testing.T) {
	helper := &fakeHelper{old: true}
	if err := renewHelperBefore(t.Context(), helper, true, func() error { return nil }); err != nil || helper.runs != 0 {
		t.Errorf("asked %d times, %v", helper.runs, err)
	}
}

type fakeMoves struct {
	planErr    error
	remembered string
	review     []string
}

func (m *fakeMoves) PlanMove(context.Context) (controlplane.Move, error) {
	if m.planErr != nil {
		return controlplane.Move{}, m.planErr
	}
	result := controlplane.Move{Plan: "plan-1", Review: m.review}
	for _, app := range m.review {
		result.Changes = append(result.Changes, operatorstate.ModeChange{App: app, Mode: operatorstate.ModeWhenNeeded, Why: "it is open"})
	}
	return result, nil
}

func (m *fakeMoves) RememberPlan(move controlplane.Move) error {
	m.remembered = move.Plan
	return nil
}

func TestTheMoveIsMadeByTheInstalledProgramAfterAYes(t *testing.T) {
	previousMoves, previousRun := movesOf, runInstalled
	t.Cleanup(func() { movesOf, runInstalled = previousMoves, previousRun })
	for answer, want := range map[string][]string{
		"y\n": {"scenario", "mode", "--move-over", "--plan", "plan-1"},
		"n\n": nil,
		"":    nil,
	} {
		moves := &fakeMoves{}
		movesOf = func(string, string) modeMigration {
			return moves
		}
		var ran []string
		var program string
		runInstalled = func(_ context.Context, path, _ string, _ io.Reader, _, _ io.Writer, args ...string) error {
			program, ran = path, args
			return nil
		}
		var out strings.Builder
		if err := offerMove(t.Context(), t.TempDir(), t.TempDir(), bufio.NewReader(strings.NewReader(answer)), nil, &out, &out); err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(ran, want) || (want != nil && !strings.HasSuffix(program, "/bin/vrooli")) || moves.remembered != "plan-1" {
			t.Errorf("%q: ran %s %v", answer, program, ran)
		}
	}
}

// The move is the last step. When it fails, the new version is in and says so.
func TestAMoveThatFailsLeavesTheNewVersionAndTheLineForTheRest(t *testing.T) {
	aHome(t)
	r := rehearse(t, "scenario mode --move-over --plan plan-1")
	previous := movesOf
	t.Cleanup(func() { movesOf = previous })
	movesOf = func(string, string) modeMigration {
		return &fakeMoves{}
	}
	var out, problem strings.Builder
	code := finishWithMove(t.Context(), t.TempDir(), t.TempDir(), bufio.NewReader(strings.NewReader("y\n")), nil, &out, &problem)
	if code != 1 || len(r.did) != 1 || !strings.Contains(problem.String(), "The new version is installed and works") {
		t.Errorf("code %d, did %q: %s", code, r.did, problem.String())
	}
}

// The installed vrooli does the step itself, and a window that closes doesn't
// end it.
func TestAStepIsDoneByTheInstalledVrooliItself(t *testing.T) {
	printsEnvironment, err := exec.LookPath("env")
	if err != nil {
		t.Skip("this computer has no env")
	}
	t.Setenv("VROOLI_LOCAL_REFRESH", "1")
	var out strings.Builder
	if err := runInstalled(t.Context(), printsEnvironment, t.TempDir(), nil, &out, &out); err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(out.String(), "\n")
	if !slices.Contains(lines, "VROOLI_LOCAL_REFRESH=0") || slices.Contains(lines, "VROOLI_LOCAL_REFRESH=1") {
		t.Errorf("another build could take over:\n%s", out.String())
	}
}

func TestAStepHasAProcessGroupOfItsOwn(t *testing.T) {
	ps, err := exec.LookPath("ps")
	if err != nil || runtime.GOOS == "windows" {
		t.Skip("this computer has no ps")
	}
	var out strings.Builder
	if err := runInstalled(t.Context(), ps, t.TempDir(), nil, &out, &out, "-o", "pgid=", "-p", strconv.Itoa(os.Getpid())); err != nil {
		t.Fatal(err)
	}
	mine := strings.TrimSpace(out.String())
	out.Reset()
	if err := runInstalled(t.Context(), ps, t.TempDir(), nil, &out, &out, "-e", "-o", "pgid=,comm="); err != nil {
		t.Fatal(err)
	}
	for _, line := range strings.Split(out.String(), "\n") {
		if fields := strings.Fields(line); len(fields) == 2 && fields[1] == "ps" && fields[0] == mine {
			t.Error("closing the window would end the step too")
		}
	}
}

func TestBothSidesOfThePasswordMeanTheSameSwitch(t *testing.T) {
	if setupprivilege.AsItIs != asItIs {
		t.Errorf("%q and %q", setupprivilege.AsItIs, asItIs)
	}
}

func TestReviewKeepsOnlyConfirmedChoicesAndAllowsReset(t *testing.T) {
	previousMoves, previousRun := movesOf, runInstalled
	t.Cleanup(func() { movesOf = previousMoves; runInstalled = previousRun })
	for input, keep := range map[string]string{"keep mail\ny\n": "mail", "keep all\ny\n": "desk,mail", "keep mail\nreset\ny\n": "", "keep unknown\nn\n": "stop", "keep all\n": "stop", "y": "stop"} {
		moves := &fakeMoves{review: []string{"desk", "mail"}}
		movesOf = func(string, string) modeMigration {
			return moves
		}
		var args []string
		runInstalled = func(_ context.Context, _, _ string, _ io.Reader, _, _ io.Writer, a ...string) error {
			args = a
			return nil
		}
		var out strings.Builder
		if err := offerMove(t.Context(), t.TempDir(), t.TempDir(), bufio.NewReader(strings.NewReader(input)), nil, &out, &out); err != nil {
			t.Fatal(err)
		}
		if keep == "stop" {
			if len(args) > 0 {
				t.Errorf("%q changed settings", input)
			}
			continue
		}
		expected := []string{"scenario", "mode", "--move-over", "--plan", moves.remembered}
		if keep != "" {
			expected = append(expected, "--keep-on", keep)
		}
		if !slices.Equal(args, expected) || !strings.Contains(out.String(), "timers and listeners") {
			t.Errorf("input %q issued %v, output %s", input, args, out.String())
		}
	}
}
