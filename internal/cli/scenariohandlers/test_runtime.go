package scenariohandlers

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"github.com/vrooli/vrooli/internal/cli/rootcli"
	. "github.com/vrooli/vrooli/internal/cli/scenariocli" //nolint:revive // thin glue layer; dot-import keeps wiring readable.
	"github.com/vrooli/vrooli/internal/lifecycle"
	"github.com/vrooli/vrooli/internal/shell"
	"strings"
	"time"
)

const (
	testRuntimeFollow = "follow"
)

const (
	testRuntimeHelp = "--help"
	testRuntimeLogs = "logs"
)

// provisionGeneratedPackagesForTest is a seam for the thin CLI adapter. The
// production implementation is the lifecycle owner; keeping it here prevents
// scenario test from growing a second generated-artifact implementation while
// allowing handler tests to prove the preflight is mandatory.
var provisionGeneratedPackagesForTest = lifecycle.ProvisionGeneratedPackages

// TestHandler routes `vrooli scenario test …`.
//
// The bare form is a thin alias for `test-genie --auto-start execute <scenario>
// …`. Test Genie owns foreground/background policy, stdout/stderr, JSON/JSONL,
// exit status, and the durable run id. There is no lifecycle test phase,
// root-side run store, wrapper JSON shape, or fallback command contract here.
//
// The wait/status/follow/abort subcommands proxy to `test-genie runs …`, which
// owns the durable per-scenario run history. testRuntimeLogs is a friendly alias for the
// server's event replay (`runs follow`).
func TestHandler[C any](deps rootcli.HandlerDeps[C]) func(C, []string) error {
	return func(ctx C, args []string) error {
		if len(args) > 0 {
			switch args[0] {
			case "wait", "status", testRuntimeFollow, "abort", testRuntimeLogs:
				return proxyToTestGenieRuns(deps, ctx, args[0], args[1:])
			}
		}
		return testRunHandler(deps, ctx, args)
	}
}

// testRunHandler directly delegates to Test Genie so its run banner, JSON modes,
// and exit code are preserved exactly.
func testRunHandler[C any](deps rootcli.HandlerDeps[C], ctx C, args []string) error {
	if len(args) > 0 && args[0] == "--cohort" {
		return testExperienceCohort(deps, ctx, args[1:])
	}
	req, err := ParseTestRequest(deps.Globals(ctx).JSON, deps.Globals(ctx).Verbose, args)
	if err != nil {
		return err
	}
	if deps.HomeDir != nil && !testGenieHelpRequested(req.Args) {
		home, err := deps.HomeDir(ctx)
		if err != nil {
			return err
		}
		// Keep machine-readable test output clean: generated-owner lifecycle
		// diagnostics belong on stderr, while the verifier itself remains
		// freshness-gated and therefore cheap when outputs are current.
		if err := provisionGeneratedPackagesForTest(deps.Root(ctx), home, deps.Stderr(ctx), deps.Stderr(ctx)); err != nil {
			return rootcli.RuntimeErrorf(
				"run the owning generated-artifact lifecycle before scenario tests",
				"generated-artifact preflight failed: %v", err,
			)
		}
	}
	if deps.LocateTestGenieCLI == nil || deps.RunSubprocess == nil {
		return rootcli.RuntimeErrorf("Run `test-genie execute …` directly", "the test-genie CLI alias is not available in this context")
	}
	cliPath, err := deps.LocateTestGenieCLI(ctx)
	if err != nil {
		return err
	}

	commandArgs := []string{"--auto-start", "execute", req.Name}
	commandArgs = append(commandArgs, req.Args...)
	if deps.Globals(ctx).JSON && !rootcli.ContainsFlag(commandArgs, "--json") && !rootcli.ContainsFlag(commandArgs, "--jsonl") {
		commandArgs = append(commandArgs, "--json")
	}

	return deps.RunSubprocess(ctx, shell.Spec{
		Name:   cliPath,
		Args:   commandArgs,
		Dir:    deps.Root(ctx),
		Env:    deps.CommandEnv(ctx),
		Stdin:  nil,
		Stdout: deps.Stdout(ctx),
		Stderr: deps.Stderr(ctx),
	})
}

// testExperienceCohort runs the same canonical Test Genie experience phase
// once per caller-selected scenario and emits a versioned aggregate receipt.
// Every child run remains a normal server-owned Test Genie execution.
func testExperienceCohort[C any](deps rootcli.HandlerDeps[C], ctx C, args []string) error {
	if len(args) != 1 {
		return rootcli.RuntimeErrorf("Use `vrooli scenario test --cohort a,b,c`", "--cohort requires one comma-separated scenario list")
	}
	targets := make([]string, 0)
	seen := map[string]bool{}
	for _, target := range strings.Split(args[0], ",") {
		target = strings.TrimSpace(target)
		if target == "" || seen[target] {
			return rootcli.RuntimeErrorf("Use `vrooli scenario test --cohort a,b,c`", "cohort scenario names must be non-empty and unique")
		}
		seen[target] = true
		targets = append(targets, target)
	}
	if deps.HomeDir != nil {
		home, err := deps.HomeDir(ctx)
		if err != nil {
			return err
		}
		if err := provisionGeneratedPackagesForTest(deps.Root(ctx), home, deps.Stderr(ctx), deps.Stderr(ctx)); err != nil {
			return rootcli.RuntimeErrorf("run the owning generated-artifact lifecycle before scenario tests", "generated-artifact preflight failed: %v", err)
		}
	}
	if deps.LocateTestGenieCLI == nil || deps.RunSubprocess == nil {
		return rootcli.RuntimeErrorf("Run `test-genie execute …` directly", "the test-genie CLI alias is not available in this context")
	}
	cliPath, err := deps.LocateTestGenieCLI(ctx)
	if err != nil {
		return err
	}
	operationCtx := rootcli.ResolveOperationContext(deps, ctx)
	baseArgs := []string{"--auto-start", "execute"}
	receipt := runExperienceCohort(operationCtx, targets, func(runCtx context.Context, target string) (CohortRun, error) {
		var stdout, stderr bytes.Buffer
		callCtx := ctx
		if runCtx.Err() != nil {
			return CohortRun{}, runCtx.Err()
		}
		commandArgs := append(append([]string(nil), baseArgs...), target, "--phases", "experience", "--wait", "--json")
		err := deps.RunSubprocess(callCtx, shell.Spec{Context: runCtx, Name: cliPath, Args: commandArgs, Dir: deps.Root(ctx), Env: deps.CommandEnv(ctx), Stdout: &stdout, Stderr: &stderr})
		if runCtx.Err() != nil {
			return CohortRun{Scenario: target, Status: "cancelled"}, runCtx.Err()
		}
		result, parseErr := parseCohortResponse(target, stdout.Bytes())
		if parseErr != nil {
			if err != nil {
				return result, fmt.Errorf("Test Genie failed for %s: %v; %w", target, err, parseErr)
			}
			return result, parseErr
		}
		if result.BuildID == "" && result.RunID != "" {
			result.BuildID = readCohortBuildIdentity(runCtx, deps, ctx, cliPath, target, result.RunID)
		}
		// A completed FAIL or NOT_EVALUATED suite is expected to exit nonzero.
		// The JSON verdict is the canonical outcome; keep it instead of
		// demoting a valid phase result to an invocation error.
		if err != nil && result.Status != "fail" && result.Status != "not_evaluated" {
			return result, fmt.Errorf("Test Genie execution failed for %s: %w", target, err)
		}
		return result, nil
	})
	persistInput := struct {
		Cancelled bool `json:"cancelled,omitempty"`
		Scenarios []struct {
			Scenario      string `json:"scenario"`
			RunID         string `json:"runId,omitempty"`
			BuildIdentity string `json:"buildIdentity,omitempty"`
			InvokerStatus string `json:"invokerStatus,omitempty"`
		} `json:"scenarios"`
	}{Cancelled: receipt.Status == "cancelled"}
	for _, row := range receipt.Runs {
		persistInput.Scenarios = append(persistInput.Scenarios, struct {
			Scenario      string `json:"scenario"`
			RunID         string `json:"runId,omitempty"`
			BuildIdentity string `json:"buildIdentity,omitempty"`
			InvokerStatus string `json:"invokerStatus,omitempty"`
		}{Scenario: row.Scenario, RunID: row.RunID, BuildIdentity: row.BuildID, InvokerStatus: row.Status})
	}
	persistBytes, marshalErr := json.Marshal(persistInput)
	if marshalErr != nil {
		receipt.PersistenceStatus, receipt.PersistenceError = "failed", marshalErr.Error()
	} else {
		var stored bytes.Buffer
		storeCtx, cancelStore := context.WithTimeout(context.WithoutCancel(operationCtx), 20*time.Second)
		storeArgs := []string{"--auto-start", "runs", "store-experience-cohort", "--request-json", string(persistBytes), "--json"}
		storeErr := deps.RunSubprocess(ctx, shell.Spec{Context: storeCtx, Name: cliPath, Args: storeArgs, Dir: deps.Root(ctx), Env: deps.CommandEnv(ctx), Stdout: &stored, Stderr: deps.Stderr(ctx)})
		cancelStore()
		if storeErr != nil {
			receipt.PersistenceStatus, receipt.PersistenceError = "failed", storeErr.Error()
		} else if !json.Valid(bytes.TrimSpace(stored.Bytes())) {
			receipt.PersistenceStatus, receipt.PersistenceError = "failed", "Test Genie did not return a valid persisted cohort receipt"
		} else {
			receipt.PersistenceStatus = "stored"
			receipt.StoredReceipt = append(json.RawMessage(nil), bytes.TrimSpace(stored.Bytes())...)
		}
	}
	if err := json.NewEncoder(deps.Stdout(ctx)).Encode(receipt); err != nil {
		return err
	}
	if receipt.PersistenceStatus != "stored" {
		return fmt.Errorf("experience cohort receipt persistence failed: %s", receipt.PersistenceError)
	}
	if receipt.Status != "passed" {
		return fmt.Errorf("experience cohort %s: one or more scenarios did not pass", receipt.Status)
	}
	return nil
}

// readCohortBuildIdentity reads the exact source identity from Test Genie's
// durable run record when the terminal suite JSON omits it. The run ID and
// target must match before the digest is trusted as cohort provenance.
func readCohortBuildIdentity[C any](runCtx context.Context, deps rootcli.HandlerDeps[C], callCtx C, cliPath, target, runID string) string {
	var stdout bytes.Buffer
	args := []string{"--auto-start", "runs", "show", target, runID, "--json"}
	if err := deps.RunSubprocess(callCtx, shell.Spec{
		Context: runCtx,
		Name:    cliPath,
		Args:    args,
		Dir:     deps.Root(callCtx),
		Env:     deps.CommandEnv(callCtx),
		Stdout:  &stdout,
		Stderr:  deps.Stderr(callCtx),
	}); err != nil {
		return ""
	}
	var response struct {
		Run struct {
			RunID      string `json:"run_id"`
			Target     string `json:"target"`
			GitSHA     string `json:"git_sha"`
			TreeDigest string `json:"tree_digest"`
		} `json:"run"`
	}
	if err := json.Unmarshal(stdout.Bytes(), &response); err != nil || response.Run.RunID != runID || response.Run.Target != target {
		return ""
	}
	return safeBuildID(firstCohortIdentity(response.Run.TreeDigest, response.Run.GitSHA))
}

func firstCohortIdentity(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return strings.TrimSpace(value)
		}
	}
	return ""
}

// Help is a pass-through to the Test Genie CLI, not a scenario test. Skip the
// generated-owner preflight so asking for usage cannot rebuild shared packages.
func testGenieHelpRequested(args []string) bool {
	for _, arg := range args {
		if arg == "--" {
			return false
		}
		if arg == "--help" || arg == "-h" {
			return true
		}
	}
	return false
}

// proxyToTestGenieRuns forwards a run-handle subcommand to `test-genie runs
// <verb> <scenario> <run-id> …`. The test-genie server owns durable run state,
// so the root CLI is a thin pass-through (no proto dependency, consistent with
// how the lifecycle already shells test-genie). testRuntimeLogs maps to `runs follow`.
func proxyToTestGenieRuns[C any](deps rootcli.HandlerDeps[C], ctx C, verb string, args []string) error {
	if deps.LocateTestGenieCLI == nil || deps.RunSubprocess == nil {
		return rootcli.RuntimeErrorf("Run `test-genie runs …` directly", "the test-genie CLI proxy is not available in this context")
	}
	for _, arg := range args {
		if arg == testRuntimeHelp || arg == "-h" {
			return rootcli.CommandHelpOnly(testRunHandleHelp(verb))
		}
	}

	runsVerb := verb
	if verb == testRuntimeLogs {
		runsVerb = testRuntimeFollow
	}

	cliPath, err := deps.LocateTestGenieCLI(ctx)
	if err != nil {
		return err
	}

	commandArgs := append([]string{"runs", runsVerb}, args...)
	// wait/status/abort honor --json; follow is a live stream and ignores it.
	globals := deps.Globals(ctx)
	if globals.JSON && runsVerb != testRuntimeFollow && !rootcli.ContainsFlag(commandArgs, "--json") {
		commandArgs = append(commandArgs, "--json")
	}

	return deps.RunSubprocess(ctx, shell.Spec{
		Name:   cliPath,
		Args:   commandArgs,
		Dir:    deps.Root(ctx),
		Env:    deps.CommandEnv(ctx),
		Stdout: deps.Stdout(ctx),
		Stderr: deps.Stderr(ctx),
	})
}

func testRunHandleHelp(verb string) string {
	switch verb {
	case "wait":
		return "vrooli scenario test wait <scenario> <run-id> [--timeout <seconds>] [--json]\n\n" +
			"Block until the run is terminal. Human mode streams live progress (same as follow); " +
			"--json emits one quiet snapshot for scripts. Exit 0 passed, 1 failed/aborted, 124 if --timeout elapses first."
	case "status":
		return "vrooli scenario test status <scenario> <run-id> [--json]\n\n" +
			"Live snapshot: status, active phase, elapsed, remaining-ETA, recommended next-check backoff."
	case testRuntimeFollow, testRuntimeLogs:
		return "vrooli scenario test " + verb + " <scenario> <run-id>\n\n" +
			"Stream the run's events to completion (replays history for a finished run)."
	case "abort":
		return "vrooli scenario test abort <scenario> <run-id> [--json]\n\n" +
			"Cancel a running run (transitions it to aborted)."
	default:
		return "vrooli scenario test " + verb + " <scenario> <run-id>"
	}
}
