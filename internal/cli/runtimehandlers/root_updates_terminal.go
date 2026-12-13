package runtimehandlers

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/vrooli/vrooli/internal/agentscope"
	runtimeapp "github.com/vrooli/vrooli/internal/app/runtime"
	"github.com/vrooli/vrooli/internal/config"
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
	}[verb]
	remedy := "`vrooli runtime update " + verb + "`"
	if verb == "rebaseline" {
		remedy = "`make rebaseline`"
		_, _ = fmt.Fprintf(stderr, "%s is an operator decision and cannot run in terminal mode from a coding-agent session (%s). Ask the operator to run %s, approve a `root-state-transition` grant for `--force`, or use `make rebaseline-hub` for a decision in Notification Hub.\n", what, evidence, remedy)
		return true
	}
	_, _ = fmt.Fprintf(stderr, "%s is an operator decision and cannot run from a coding-agent session (%s). Ask the operator to run %s from their own terminal.\n", what, evidence, remedy)
	return true
}

func writeRebaselinePlan(out io.Writer, plan runtimeapp.RebaselinePlan) {
	if plan.Continuation {
		_, _ = fmt.Fprintln(out, "Continue interrupted root control-plane rebaseline")
	} else {
		_, _ = fmt.Fprintln(out, "Root control-plane rebaseline")
	}
	_, _ = fmt.Fprintf(out, "  serving:   build %.12s  persistent-state contract %.12s\n", plan.ServingBuild, plan.ServingContract)
	_, _ = fmt.Fprintf(out, "  candidate: build %.12s  persistent-state contract %.12s\n", plan.CandidateBuild, plan.CandidateContract)
	if plan.RuntimeHomeChanged {
		_, _ = fmt.Fprintf(out, "  runtime-home contract: serving %.12s -> candidate %.12s\n", plan.ServingRuntimeHomeContract, plan.CandidateRuntimeHomeContract)
		_, _ = fmt.Fprintln(out, "  The serving image publishes a contract digest, not an entry-level diff; review the candidate runtime-home contract in its source before approving.")
		_, _ = fmt.Fprintln(out, "  This changes runtime-home path or ownership authority. The serving image is retained for manual recovery; automatic rollback is unavailable across this boundary.")
	}
	_, _ = fmt.Fprintln(out, "  Stored-state changes:")
	for _, change := range plan.Changes {
		_, _ = fmt.Fprintf(out, "    - %s\n", change)
	}
	if plan.Continuation {
		_, _ = fmt.Fprintln(out, "  Automatic rollback remains unavailable while the interrupted transition is completed.")
	} else {
		_, _ = fmt.Fprintln(out, "  The serving image cannot be relied on to read state the candidate writes, so this transition has no automatic rollback.")
	}
	if plan.RetainedDir != "" {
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
func runRootResume(parent context.Context, args []string, stdout, stderr io.Writer, resolveSourceRoot func() (string, error)) int {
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
	candidate, pending, err := resumePreparedCandidate(home)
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
	_, _ = fmt.Fprintf(stdout, "Resuming the interrupted root transition from %s.\n", filepath.Dir(candidate))
	return runRootRebaseline(parent, []string{"runtime", "update", "rebaseline", candidate}, os.Stdin, stdout, stderr, resolveSourceRoot)
}
