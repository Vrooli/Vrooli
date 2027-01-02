package runtimehandlers

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"

	"github.com/vrooli/vrooli/internal/agentscope"
	runtimeapp "github.com/vrooli/vrooli/internal/app/runtime"
	"github.com/vrooli/vrooli/internal/buildinfo"
	"github.com/vrooli/vrooli/internal/cliinstall"
	"github.com/vrooli/vrooli/internal/config"
	"github.com/vrooli/vrooli/internal/coreactivation"
)

func interactiveTerminal(stdin *os.File) bool {
	if stdin == nil {
		return false
	}
	info, err := stdin.Stat()
	return err == nil && info.Mode()&os.ModeCharDevice != 0
}

// refuseAgentSession refuses an operator-only root update verb from a
// coding-agent session before anything else happens.
func refuseAgentSession(verb string, stderr io.Writer) bool {
	evidence := agentscope.SessionEvidence(callerKindFn(), callerCgroupFn())
	if evidence == "" {
		return false
	}
	what := map[string]string{
		"rebaseline": "Root rebaseline",
		"enroll":     "Changing automatic root update enrollment",
		"disable":    "Changing automatic root update enrollment",
		"retry":      "Overriding a failed root release's suppression",
		"go-back":    "Going back to an older vrooli",
	}[verb]
	remedy := "`vrooli runtime update " + verb + "`"
	if verb == "rebaseline" {
		remedy = "`make rebaseline`"
		_, _ = fmt.Fprintf(stderr, "%s is an operator decision and cannot run in terminal mode from a coding-agent session (%s). Ask the operator to run %s from their own terminal or approve a `root-state-transition` grant for `--force`.\n", what, evidence, remedy)
		return true
	}
	_, _ = fmt.Fprintf(stderr, "%s is an operator decision and cannot run from a coding-agent session (%s). Ask the operator to run %s from their own terminal.\n", what, evidence, remedy)
	return true
}

func writeRebaselinePlan(out io.Writer, plan runtimeapp.RebaselinePlan, preview bool) {
	if plan.Continuation {
		_, _ = fmt.Fprintln(out, "Continue interrupted root control-plane rebaseline")
	} else {
		_, _ = fmt.Fprintln(out, "Root control-plane rebaseline")
	}
	_, _ = fmt.Fprintf(out, "  serving:   build %.12s  persistent-state contract %.12s\n", plan.ServingBuild, plan.ServingContract)
	_, _ = fmt.Fprintf(out, "  candidate: build %.12s  persistent-state contract %.12s\n", plan.CandidateBuild, plan.CandidateContract)
	if plan.RuntimeHomeChanged {
		_, _ = fmt.Fprintf(out, "  runtime-home contract: serving %.12s -> candidate %.12s\n", plan.ServingRuntimeHomeContract, plan.CandidateRuntimeHomeContract)
		_, _ = fmt.Fprintln(out, "  Review the runtime-home contract in source before approving. The serving image supplies only its digest.")
		_, _ = fmt.Fprintln(out, "  Runtime paths or ownership rules changed. Recovery requires manual intervention.")
	}
	if len(plan.Changes) > 0 {
		_, _ = fmt.Fprintln(out, "  Stored-state changes:")
	}
	for _, change := range plan.Changes {
		_, _ = fmt.Fprintf(out, "    - %s\n", change)
	}
	if plan.Continuation {
		_, _ = fmt.Fprintln(out, "  Automatic rollback remains unavailable while the interrupted transition is completed.")
	} else {
		_, _ = fmt.Fprintln(out, "  This transition has no automatic rollback.")
	}
	if preview {
		fmt.Fprintln(out, "  This rehearsal tests recovery copies in temporary storage and removes them on exit.")
	} else if plan.RetainedDir != "" {
		_, _ = fmt.Fprintf(out, "  The serving root CLI, watchdog and supervisor unit will be retained in %s.\n", plan.RetainedDir)
	} else {
		_, _ = fmt.Fprintln(out, "  This continues the interrupted transition; inspect the earlier retained baseline for recovery.")
	}
}

// runRootResume finishes a transition that was interrupted after its effects
// began. The progress record names the prepared bundle, so the operator does
// not reconstruct a path or pick a command: `make rebaseline` calls this first
// and starts a new transition only when nothing is pending.
//
// The transition runs in this process through the same operator-gated path as
// `rebaseline`; nothing here reads recovery state itself.
func runRootResume(parent context.Context, args []string, stdout, stderr io.Writer) int {
	statusOnly := len(args) == 1 && args[0] == "--status"
	if len(args) != 0 && !statusOnly {
		_, _ = fmt.Fprintln(stderr, rootUpdateUsage)
		return 2
	}
	home, err := config.HomeDir()
	if err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		return 1
	}
	candidate, pending, err := cliinstall.PendingRebaselineCandidate(home)
	if err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		return 1
	}
	if !pending {
		if statusOnly {
			// A content answer, not an exit code: `go run` flattens a child's
			// non-zero status, and the make target only needs to know whether
			// preparing a new transition is necessary.
			_, _ = fmt.Fprintln(stdout, "none")
			return 0
		}
		_, _ = fmt.Fprintln(stdout, "No interrupted root transition to resume.")
		return 0
	}
	if statusOnly {
		_, _ = fmt.Fprintln(stdout, "pending")
		return 0
	}
	if err := checkResumeSelection(parent, candidate); err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	_, _ = fmt.Fprintf(stdout, "Resuming the interrupted root transition from %s.\n", filepath.Dir(candidate))
	return leadOwnInstall(parent, candidate, stdout, stderr)
}

// Recovery uses the previously verified, content-addressed bundle. Explicit
// selections remain constraints even though no new image will be built.
func checkResumeSelection(ctx context.Context, candidate string) error {
	pin, reviewed := os.LookupEnv("VROOLI_REVIEWED_BUNDLE")
	expected, selected := os.LookupEnv("VROOLI_EXPECTED_SOURCE")
	if reviewed && selected {
		return fmt.Errorf("choose either VROOLI_EXPECTED_SOURCE or VROOLI_REVIEWED_BUNDLE")
	}
	if recorded := filepath.Base(filepath.Dir(candidate)); reviewed && pin != recorded {
		return fmt.Errorf("VROOLI_REVIEWED_BUNDLE differs from the interrupted bundle %s. Recover that bundle before selecting another", recorded)
	}
	if err := coreactivation.ValidateRootExecutableRole(candidate); err != nil {
		return fmt.Errorf("invalid retained root CLI: %w", err)
	}
	if selected {
		receipt, err := buildinfo.NewExecutableFingerprintReceipt("vrooli", expected)
		if err != nil {
			return fmt.Errorf("invalid VROOLI_EXPECTED_SOURCE: %w", err)
		}
		identity, err := coreactivation.ProbeRootIdentity(ctx, candidate)
		if err != nil {
			return err
		}
		if receipt.Fingerprint() != identity.GetBuildIdentity() {
			return fmt.Errorf("VROOLI_EXPECTED_SOURCE differs from the interrupted CLI build %s. Recover that build first", identity.GetBuildIdentity())
		}
	}
	return nil
}

// leadOwnInstall lets the retained program finish its own installation. The
// one that found it, which may be the old vrooli or a build of today's files,
// knows other formats than the one being installed.
func leadOwnInstall(ctx context.Context, candidate string, stdout, stderr io.Writer) int {
	command := exec.CommandContext(ctx, candidate, "runtime", "update", "rebaseline", candidate) // #nosec G204 -- the bundle the interrupted transition retained.
	command.Stdin, command.Stdout, command.Stderr = os.Stdin, stdout, stderr
	err := command.Run()
	var exited *exec.ExitError
	if errors.As(err, &exited) {
		return max(exited.ExitCode(), 1)
	}
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "The new vrooli couldn't be started: %v\n", err)
		return 1
	}
	return 0
}
