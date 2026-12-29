package runtimehandlers

import (
	"bufio"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/vrooli/cli-core/cliutil"
	repocontract "github.com/vrooli/repo-contract-go"
	"github.com/vrooli/vrooli/internal/agentscope"
	runtimeapp "github.com/vrooli/vrooli/internal/app/runtime"
	"github.com/vrooli/vrooli/internal/buildinfo"
	"github.com/vrooli/vrooli/internal/cliinstall"
	"github.com/vrooli/vrooli/internal/config"
	"github.com/vrooli/vrooli/internal/coreactivation"
	"github.com/vrooli/vrooli/internal/operatorstate"
	"github.com/vrooli/vrooli/internal/rootauthority"
	"github.com/vrooli/vrooli/internal/rootmetrics"
	"github.com/vrooli/vrooli/internal/updatelog"
)

const rootUpdateUsage = "Usage: vrooli runtime update <status|observations|preflight|apply CANDIDATE|retry CANDIDATE|enroll|disable|reconcile|resume|go-back [--dry-run|--yes [--tasks-unknown]]|rebaseline CANDIDATE [--dry-run|--force --reason=TEXT]> [--json]\npreflight reads the local registry, mode proposals and task queue without installing. Run from this checkout.\nUpdates retain and qualify the serving image, activate under bounded native ownership, and restore independently on failure. Enrollment controls automatic installer/self-rebuild handoff; apply/retry are explicit one-shot requests.\nrebaseline crosses a persistent-state contract change without automatic rollback. Run `make rebaseline-dry-run` to qualify the bundle and fix blockers first. Use `make rebaseline` in an operator terminal; --force is the same transition with explicit compensating controls and may be run by an agent. A forced run requires a non-empty reason and refuses unless it can snapshot state, retain the prior image and write a receipt; a `root-state-transition` grant, when present, records a named human approver.\ngo-back returns to the vrooli and the runtime registry from before the last registry upgrade. It refuses while a task of the queue is open; --tasks-unknown accepts a queue that can't be read. --dry-run shows what goes back and what is lost."

func rootUpdateCommand(args []string) bool {
	return len(args) >= 2 && args[0] == "runtime" && args[1] == "update"
}

// rootUpdateHelpRequested reports whether a root update invocation asks for
// help anywhere after `runtime update`. A help flag must never reach the
// effect path, where apply/retry would read it as the candidate path and
// submit a real root update request.
func rootUpdateHelpRequested(args []string) bool {
	if len(args) == 2 || args[2] == "help" {
		return true
	}
	for _, arg := range args[2:] {
		if arg == "--help" || arg == "-h" {
			return true
		}
	}
	return false
}

// Status/help remain available before the provisional candidate's ordinary
// command fence. They resolve the compiled state authority without init writes.
func RunRootUpdateReadCommand(args []string, stdout, stderr io.Writer) (bool, int) {
	if !rootUpdateCommand(args) {
		return false, 0
	}
	if rootUpdateHelpRequested(args) {
		_, _ = fmt.Fprintln(stdout, rootUpdateUsage)
		return true, 0
	}
	if args[2] != "status" && args[2] != "observations" && args[2] != "preflight" {
		return false, 0
	}
	if buildinfo.RuntimeHomeSnapshotBase64 != "" {
		if err := buildinfo.PinCompiledRuntimeHome(); err != nil {
			_, _ = fmt.Fprintln(stderr, "Root update authority is invalid.")
			return true, 1
		}
	}
	if len(args) > 4 || len(args) == 4 && args[3] != "--json" {
		_, _ = fmt.Fprintln(stderr, rootUpdateUsage)
		return true, 2
	}
	home, err := config.HomeDir()
	if err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		return true, 1
	}
	if args[2] == "preflight" {
		return true, runUpgradePreflight(home, len(args) == 4, stdout, stderr)
	}
	if args[2] == "observations" {
		state, err := repocontract.RuntimeHomeEntryPath(home, repocontract.HomeKeyState)
		if err == nil {
			var summary rootmetrics.Summary
			summary, err = rootmetrics.Summarize(filepath.Join(state, "root-rebaseline", "attempts"))
			if err == nil {
				err = json.NewEncoder(stdout).Encode(summary)
			}
		}
		if err != nil {
			_, _ = fmt.Fprintln(stderr, err)
			return true, 1
		}
		return true, 0
	}
	enrollment, enrolled, record, exists, err := readRootUpdateStatus(home)
	if err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		return true, 1
	}
	result := struct {
		Enrollment *coreactivation.Enrollment `json:"enrollment"`
		Operation  *coreactivation.Record     `json:"operation"`
		LastRun    *updatelog.Run             `json:"last_run"`
	}{}
	if result.LastRun, err = updatelog.Last(home); err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		return true, 1
	}
	if enrolled {
		result.Enrollment = &enrollment
	}
	if exists {
		result.Operation = &record
	}
	if err := json.NewEncoder(stdout).Encode(result); err != nil {
		return true, 1
	}
	return true, 0
}

func RunRootUpdateEffectCommand(parent context.Context, args []string, stdout, stderr io.Writer, resolveSourceRoot func() (string, error)) (bool, int) {
	if !rootUpdateCommand(args) {
		return false, 0
	}
	if rootUpdateHelpRequested(args) {
		_, _ = fmt.Fprintln(stdout, rootUpdateUsage)
		return true, 0
	}
	if len(args) > 2 && args[len(args)-1] == "--json" {
		args = args[:len(args)-1]
	}
	if len(args) < 3 {
		_, _ = fmt.Fprintln(stderr, rootUpdateUsage)
		return true, 2
	}
	if args[2] == "rebaseline" {
		return true, runRootRebaseline(parent, args, os.Stdin, stdout, stderr, resolveSourceRoot)
	}
	if args[2] == "go-back" {
		return true, runRootGoBack(parent, args[3:], os.Stdin, stdout, stderr, resolveSourceRoot)
	}
	if args[2] == "resume" {
		return true, runRootResume(parent, args[3:], stdout, stderr)
	}
	mode := map[string]string{"apply": "--submit-core-update", "retry": "--retry-core-update", "enroll": "--enroll-core-updates", "disable": "--disable-core-updates", "reconcile": "--reconcile-core-updates"}[args[2]]
	if mode == "" || (args[2] == "apply" || args[2] == "retry") && len(args) != 4 || args[2] != "apply" && args[2] != "retry" && len(args) != 3 {
		_, _ = fmt.Fprintln(stderr, rootUpdateUsage)
		return true, 2
	}
	// The installed watchdog refuses these modes from an agent session too;
	// refusing here first keeps the reason in this process's own words.
	if (args[2] == "enroll" || args[2] == "disable" || args[2] == "retry") && refuseAgentSession(args[2], stderr) {
		return true, 1
	}
	if buildinfo.RuntimeHomeSnapshotBase64 != "" {
		if err := buildinfo.PinCompiledRuntimeHome(); err != nil {
			_, _ = fmt.Fprintln(stderr, "Root update authority is invalid.")
			return true, 1
		}
	}
	home, err := config.HomeDir()
	if err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		return true, 1
	}
	worker, err := coreactivation.InstalledWatchdogPath(home)
	if err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		return true, 1
	}
	workerArgs := []string{mode}
	if args[2] == "apply" || args[2] == "retry" {
		candidate, err := filepath.Abs(args[3])
		if err != nil {
			_, _ = fmt.Fprintln(stderr, err)
			return true, 1
		}
		root, err := resolveSourceRoot()
		if err != nil {
			_, _ = fmt.Fprintln(stderr, err)
			return true, 1
		}
		workerArgs = append(workerArgs, candidate, root)
	}
	ctx, stop := signal.NotifyContext(parent, os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := runRootUpdateWorker(ctx, worker, workerArgs, stdout, stderr); err != nil {
		_, _ = fmt.Fprintln(stderr, "Root update did not complete; inspect `vrooli runtime update status --json` for the retained request.")
		return true, 1
	}
	return true, 0
}

// runRootRebaseline runs the operator state transition in this process: the
// installed coordinator may predate the candidate's contract format, so it
// cannot be the one to cross it. The decision is taken at an interactive
// terminal and is never implied by flags.
func runRootRebaseline(parent context.Context, args []string, stdin *os.File, stdout, stderr io.Writer, resolveSourceRoot func() (string, error)) (code int) {
	// Flags may be combined (`--force --reason=...`), so each one is parsed
	// independently. A bare `rebaseline CANDIDATE` is the operator's path.
	dryRun := len(args) == 5 && args[4] == "--dry-run"
	forced := false
	forceReason := ""
	if len(args) > 4 && !dryRun {
		for _, argument := range args[4:] {
			switch {
			case argument == "--force":
				forced = true
			case strings.HasPrefix(argument, "--reason="):
				forceReason = strings.TrimPrefix(argument, "--reason=")
			default:
				_, _ = fmt.Fprintln(stderr, rootUpdateUsage)
				return 2
			}
		}
	}
	if len(args) < 4 || args[3] == "--dry-run" || (len(args) > 4 && !forced && !dryRun) {
		_, _ = fmt.Fprintln(stderr, rootUpdateUsage)
		return 2
	}
	if forced && strings.TrimSpace(forceReason) == "" {
		_, _ = fmt.Fprintln(stderr, "root rebaseline --force requires a non-empty --reason=TEXT")
		return 2
	}
	home, err := config.HomeDir()
	if err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		return 1
	}
	var authority rootauthority.Decision
	// A verified standing grant and an operator's own terminal are two forms of
	// the same authority: the operator either delegated this transition in
	// advance or is performing it now. An agent without a grant has neither.
	operatorSupplied := false
	if forced {
		host, hostErr := os.Hostname()
		if hostErr != nil {
			_, _ = fmt.Fprintln(stderr, fmt.Errorf("root transition needs the host identity: %w", hostErr))
			return 1
		}
		target := rootauthority.Target(host, home)
		authority, err = verifyRootTransitionAuthorityFn(parent, target)
		switch {
		case err == nil:
			_, _ = fmt.Fprintf(stdout, "Forced root transition authorized by grant %s (approved by %s, run %s).\n", authority.GrantID, authority.ApprovedBy, authority.RunID)
		case operatorAuthorityFn(stdin):
			authority = rootauthority.OperatorDecision(target)
			operatorSupplied = true
			_, _ = fmt.Fprintf(stdout, "Root transition authorized by this operator terminal.\n")
		default:
			// No grant and no operator terminal: the agent may still force the
			// transition, because the compensating controls — not a signature —
			// are what make it reversible. The receipt names the agent session.
			authority = rootauthority.AgentDecision(target, os.Getenv(cliutil.AgentSessionEnv), agentRunIdentity())
			_, _ = fmt.Fprintf(stdout, "Forced root transition authorized by agent session %s; the state snapshot and receipt are mandatory.\n", authority.ApprovedBy)
		}
	}
	candidate, err := filepath.Abs(args[3])
	if err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		return 1
	}
	// A prepared bundle carries a SHA256SUMS manifest next to its root image.
	// The flag that used to say so was removed; detection is the only signal.
	prepared := preparedBundleCandidate(candidate)
	if dryRun && !prepared {
		fmt.Fprintln(stderr, "Dry run requires a prepared bundle. Run make rebaseline-dry-run.")
		return 1
	}
	transitionCaller := func() error {
		if forced {
			return nil
		}
		if refuseAgentSession("rebaseline", stderr) {
			return fmt.Errorf("root transition requires an operator")
		}
		if !interactiveTerminal(stdin) {
			return fmt.Errorf("root rebaseline needs an interactive terminal owned by the operator or a verified `root-state-transition` grant for `--force`")
		}
		return nil
	}
	if !prepared && !forced {
		if err := transitionCaller(); err != nil {
			_, _ = fmt.Fprintln(stderr, err)
			return 1
		}
	}
	source, recovery, err := retainedRebaselineSource(home, candidate)
	var checkBuild func(string) error
	if err == nil && !recovery && prepared {
		source, checkBuild, err = pinnedRuntimeSnapshotSource(home, candidate, resolveSourceRoot, func(message string) { _, _ = fmt.Fprintln(stderr, message) })
	}
	if err == nil && !recovery && checkBuild == nil {
		source, err = pinnedRebaselineSource(resolveSourceRoot, candidate)
	}
	if err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		return 1
	}
	ctx, stop := signal.NotifyContext(parent, os.Interrupt, syscall.SIGTERM)
	defer stop()
	ctx, cancel := context.WithTimeout(ctx, 30*time.Minute)
	defer cancel()
	var bundleSHA, expectedCandidateSHA string
	if prepared {
		bundle, err := readPreparedRootBundle(candidate)
		if err != nil {
			_, _ = fmt.Fprintln(stderr, err)
			return 1
		}
		bundleSHA = bundle.manifestSHA
		expectedCandidateSHA = bundle.rootSHA
	}
	if dryRun {
		return previewRootRebaseline(ctx, home, runtimeapp.RebaselineRequest{
			Candidate: candidate, Source: source, ExpectedCandidateSHA: expectedCandidateSHA,
			BundleSHA: bundleSHA, Progress: stdout, CheckBuild: checkBuild,
		}, stdout, stderr)
	}
	// Resolve the API settings before any new transition. Existing recovery
	// must still work with an incomplete checkout, so it opens the API later.
	var api ownAPI
	if !recovery {
		api, err = apiOf(source, home)
		if err != nil {
			fmt.Fprintln(stderr, "Cannot prepare the project API before installation:", err)
			return 1
		}
	}
	// A forced transition must show its compensating controls before it touches
	// the serving image: a consistent state snapshot, a retained prior image and
	// a receipt. If the snapshot cannot be taken the transition does not run.
	var controls *runtimeapp.ForceControls
	if forced {
		preparedControls, err := prepareForceControlsFn(ctx, home, runtimeapp.ForceRequest{
			Authority:    authority,
			Reason:       forceReason,
			CandidateSHA: expectedCandidateSHA,
		})
		if err != nil {
			_, _ = fmt.Fprintln(stderr, err)
			return 1
		}
		controls = &preparedControls
		_, _ = fmt.Fprintf(stdout, "Pre-transition state snapshot: %s (%d file(s), digest %.12s).\nReceipt: %s\n", preparedControls.Dir, len(preparedControls.Receipt.SnapshotFiles), preparedControls.Receipt.SnapshotSHA, preparedControls.ReceiptAt)
		if len(preparedControls.Receipt.UnreadableStateFiles) > 0 {
			_, _ = fmt.Fprintf(stdout, "Snapshot skipped %d declared file(s) this user cannot read (for example %s); they are named in the receipt and would not be restored.\n", len(preparedControls.Receipt.UnreadableStateFiles), preparedControls.Receipt.UnreadableStateFiles[0])
		}
		if preparedControls.Receipt.StoresWithState < preparedControls.Receipt.StoresTotal {
			_, _ = fmt.Fprintf(stdout, "The snapshot covers %d of %d stores. %d own no bytes by contract, %d hold only derived data and %d are managed independently. Any unclassified stores remain outside the snapshot.\n", preparedControls.Receipt.StoresWithState, preparedControls.Receipt.StoresTotal, preparedControls.Receipt.StoresContractOnly, preparedControls.Receipt.StoresDiscardable, preparedControls.Receipt.StoresExternal)
		}
	}
	log := updatelog.New(home)
	defer func() { log.End(code == 0) }()
	defer outliveTheWindow()()
	stdout, stderr = log.Both(stdout), log.Both(stderr)
	recoveryOwner := newPreparedRootRecovery(home, bundleSHA)
	reader := bufio.NewReader(stdin)
	tasksUnknown := false
	goOnAnyway := func(why string) bool {
		if tasksUnknown || (forced && !operatorSupplied) {
			return tasksUnknown
		}
		_, _ = fmt.Fprint(stdout, why+"Go on all the same? Type yes: ")
		answer, err := reader.ReadString('\n')
		tasksUnknown = err == nil && strings.TrimSpace(answer) == "yes"
		return tasksUnknown
	}
	if err := noTaskOpen(ctx, home, goOnAnyway); err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		return 1
	}
	var afterActivation func(context.Context, runtimeapp.RebaselineRecovery) error
	if prepared {
		afterActivation = func(ctx context.Context, recovery runtimeapp.RebaselineRecovery) error {
			return recoveryOwner.afterActivation(ctx, recovery, source)
		}
	}
	// Check the actual settings and the old registry before renewing the
	// administrator helper. The read-only preview and the final review share
	// one planner. Recovery must still work if newer files are incomplete.
	helper := helperOf(candidate, source, stderr)
	lastLook := func() error { return noTaskOpen(ctx, home, goOnAnyway) }
	beforeEffects := func(ctx context.Context, admission runtimeapp.RebaselineAdmission) error {
		log.Begin("install")
		if prepared && !recovery && !forced {
			if _, err := movesOf(source, home).PlanMove(ctx); err != nil {
				return fmt.Errorf("cannot prepare the app settings before installation: %w", err)
			}
		}
		// A task may have started while somebody was reading or typing.
		qualified := helperOf(admission.PrivateCandidate, source, stderr)
		return renewHelperBefore(ctx, qualified, forced && !operatorSupplied, func() error {
			if err := lastLook(); err != nil {
				return err
			}
			// The password prompt can outlast the original qualification.
			actual, err := coreactivation.ImageDigest(ctx, admission.PrivateCandidate)
			if err != nil {
				return fmt.Errorf("check candidate before helper renewal: %w", err)
			}
			if actual != admission.CandidateSHA {
				return errors.New("private candidate changed before helper renewal")
			}
			return nil
		})
	}
	result, err := rebaselineRootFn(ctx, home, runtimeapp.RebaselineRequest{
		Candidate:               candidate,
		Source:                  source,
		CheckBuild:              checkBuild,
		RequireTransitionCaller: transitionCaller,
		Progress:                stdout,
		AfterActivation:         afterActivation,
		BeforeEffects:           beforeEffects,
		ExpectedCandidateSHA:    expectedCandidateSHA,
		BundleSHA:               bundleSHA,
		Forced:                  forced,
		Confirm: func(plan runtimeapp.RebaselinePlan) (bool, error) {
			writeRebaselinePlan(stdout, plan, false)
			// A verified standing grant is the consent. Asking again on a TTY
			// would make `--force` unusable from an agent and would imply the
			// verified grant is advisory. An operator acting at their own
			// terminal is asked, because that prompt is where they see the
			// plan and the retained snapshot before it happens.
			if forced && !operatorSupplied {
				// A grant and an agent-forced transition are non-interactive by
				// design; the operator's own terminal still sees the plan and
				// answers for itself.
				return true, nil
			}
			log.Begin("install")
			_, _ = fmt.Fprint(stdout, whatInstallEnds)
			if needed, err := helper.Needed(); err == nil && needed {
				_, _ = fmt.Fprint(stdout, asksForPassword)
			}
			log.SayWhere(stdout)
			prompt := "Make this build the new baseline? [y/N] "
			if plan.RuntimeHomeChanged {
				prompt = "Approve this runtime-home contract change and make this build the new baseline? [y/N] "
			}
			_, _ = fmt.Fprint(stdout, prompt)
			answer, err := reader.ReadString('\n')
			if err != nil && answer == "" {
				return false, nil
			}
			answer = strings.ToLower(strings.TrimSpace(answer))
			return answer == "y" || answer == "yes", nil
		},
	})
	if handled, code := installSameContractBundle(err, prepared, home, candidate, bundleSHA, stdout, stderr, func(bundle, bin, manifest string) error {
		return installPreparedSameContractBundleFn(bundle, bin, manifest, source, lastLook)
	}); handled {
		if code == 0 {
			if renewAPI(ctx, api, source, home, stdout, stderr) != nil {
				code = 1
			}
			writeMoveNotice(ctx, stdout, source, home)
		}
		return code
	}
	if err != nil {
		if controls != nil && result.ActivationStarted {
			if restoreErr := restoreForceControlsFn(context.Background(), home, *controls); restoreErr != nil {
				_, _ = fmt.Fprintf(stderr, "State restore from %s failed: %v\nRestore it by hand before serving again.\n", controls.Dir, restoreErr)
			} else {
				_, _ = fmt.Fprintf(stdout, "State restored from the pre-transition snapshot %s.\n", controls.Dir)
			}
		}
		_, _ = fmt.Fprintln(stderr, err)
		afterFailure(ctx, home, helper, stdout)
		return 1
	}
	_, _ = fmt.Fprintf(stdout, "Root control plane rebaselined: build %.12s, persistent-state contract %.12s.\n", result.Build, result.Contract)
	if controls != nil {
		_, _ = fmt.Fprintf(stdout, "Forced transition recorded in %s; the snapshot is retained at %s for recovery.\n", controls.ReceiptAt, controls.Dir)
	}
	if result.Enrolled {
		_, _ = fmt.Fprintln(stdout, "Automatic root updates are enrolled; behaviour-only changes now activate through `make install`.")
	} else {
		_, _ = fmt.Fprintln(stdout, "Automatic root updates are not enrolled (`vrooli runtime update enroll` enables them).")
	}
	if result.RetainedDir != "" {
		_, _ = fmt.Fprintf(stdout, "Prior baseline retained in %s.\n", result.RetainedDir)
	}
	if renewAPI(ctx, api, source, home, stdout, stderr) != nil {
		writeMoveNotice(ctx, stdout, source, home)
		return 1
	}
	if !forced && operatorstate.New(operatorstate.ConfigForOperator(source, home)).MoveNotice(ctx) != "" {
		return max(code, finishWithMove(ctx, source, home, reader, stdin, stdout, stderr))
	}
	writeMoveNotice(ctx, stdout, source, home)
	return code
}

// writeMoveNotice ends an install with what is left to do.
func writeMoveNotice(ctx context.Context, stdout io.Writer, root, home string) {
	if notice := operatorstate.New(operatorstate.ConfigForOperator(root, home)).MoveNotice(ctx); notice != "" {
		_, _ = fmt.Fprintln(stdout, notice)
	}
}

// installSameContractBundle routes only a qualified same-contract prepared
// bundle through ordinary activation, which rechecks the live image and manifest.
func installSameContractBundle(rebaselineErr error, prepared bool, home, candidate, manifest string, stdout, stderr io.Writer, install func(string, string, string) error) (bool, int) {
	if !prepared || !errors.Is(rebaselineErr, runtimeapp.ErrRebaselineNotRequired) {
		return false, 0
	}
	binDir, err := repocontract.RuntimeHomeEntryPath(home, repocontract.HomeKeyBin)
	if err == nil {
		_, _ = fmt.Fprintln(stdout, "Persistent-state formats are compatible; activating the prepared bundle through the normal installer.")
		err = install(filepath.Dir(candidate), binDir, manifest)
	}
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "Normal activation of the prepared bundle failed: %v\n", err)
		return true, 1
	}
	_, _ = fmt.Fprintln(stdout, "Prepared bundle installed; no rebaseline was needed.")
	return true, 0
}

// Caller observations are replaced in tests.
var (
	callerKindFn                        = cliutil.DetectCallerKind
	callerCgroupFn                      = agentscope.SelfCgroup
	rebaselineRootFn                    = runtimeapp.RebaselineRoot
	checkPreparedSameContractBundleFn   = cliinstall.CheckPreparedBundleSameContractWithSource
	installPreparedSameContractBundleFn = cliinstall.InstallPreparedBundleSameContractWithSourceChecked
	// verifyRootTransitionAuthorityFn resolves and verifies the operator's
	// standing grant for a forced root transition through the canonical
	// operation evaluator.
	verifyRootTransitionAuthorityFn = func(ctx context.Context, target string) (rootauthority.Decision, error) {
		return rootauthority.NewVerifier().Verify(ctx, target)
	}
	prepareForceControlsFn = runtimeapp.PrepareForceControls
	restoreForceControlsFn = runtimeapp.RestoreForceControls
	operatorAuthorityFn    = operatorAuthorityAvailable
)

// agentRunIdentity names the managed run behind this process, when the harness
// supplied one. It is attribution for the receipt, never authority.
func agentRunIdentity() string {
	token := strings.TrimSpace(os.Getenv("VROOLI_AGENT_IDENTITY_TOKEN"))
	payload, _, _ := strings.Cut(token, ".")
	if payload == "" {
		return ""
	}
	decoded, err := base64.RawURLEncoding.DecodeString(payload)
	if err != nil {
		return ""
	}
	var claims struct {
		RunID string `json:"run_id"`
	}
	if json.Unmarshal(decoded, &claims) != nil {
		return ""
	}
	return strings.TrimSpace(claims.RunID)
}

// operatorAuthorityAvailable reports whether this process is an operator acting
// at an interactive terminal rather than an agent. It is deliberately the same
// two facts the transition gate uses, so a caller cannot be "operator" for
// authority and "agent" for the gate.
func operatorAuthorityAvailable(stdin *os.File) bool {
	return agentscope.CallerSessionEvidence() == "" && interactiveTerminal(stdin)
}
