package buildinfo

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/vrooli/vrooli/internal/coreactivation"

	"github.com/vrooli/vrooli/internal/config"
	"github.com/vrooli/vrooli/internal/scenarioruntime"
	"github.com/vrooli/vrooli/internal/shell"
	"github.com/vrooli/vrooli/internal/values"
)

// RebuildAndReexec rebuilds the current binary from source and re-execs it.
//
// Concurrency: a host-wide flock at <executable>.lock serializes concurrent
// rebuilders so two sibling processes (e.g. autoheal subprocesses, or any two
// `vrooli` invocations on a stale tree) cannot race on `go build -o
// <executable>`. The install is atomic via a temp file and replacement, so an
// in-flight exec on the executable always sees a complete binary.
func RebuildAndReexec(argv []string) (resultErr error) {
	root, err := ResolveSourceRoot()
	if err != nil {
		return err
	}

	executable, err := executablePathFn()
	if err != nil {
		return fmt.Errorf("resolve executable: %w", err)
	}
	attempt := beginRebuildObservation(executable)
	attempt.Async()
	finished := false
	defer func() {
		if !finished {
			if resultErr != nil {
				attempt.Event("terminal", "failed")
			} else {
				attempt.Event("terminal", "skipped")
			}
		}
		attempt.Flush()
	}()
	attempt.Event("self_rebuild", "started")

	buildTarget, err := buildTargetForExecutable(executable)
	if err != nil {
		return err
	}

	var buildReceipt *ExecutableBuildReceipt
	isRootCLI := strings.TrimSuffix(filepath.Base(executable), ".exe") == "vrooli"
	buildRoot := root
	buildEnv := os.Environ()
	goCommand := "go"
	goCommandAuthorityPath := ""
	goRoot := ""
	var report FingerprintReport
	var cleanupCapturedRootInputs func() error
	defer func() {
		if cleanupCapturedRootInputs != nil {
			_ = cleanupCapturedRootInputs()
		}
	}()
	if isRootCLI {
		sourceTargets, targetsErr := fingerprintTargets()
		if targetsErr != nil {
			return fmt.Errorf("resolve root CLI source targets: %w", targetsErr)
		}
		resolvedGoCommand, lookErr := exec.LookPath(goCommand)
		if lookErr != nil {
			return fmt.Errorf("resolve Go compiler command: %w", lookErr)
		}
		invocation, invocationErr := ResolveGoToolchainInvocation(resolvedGoCommand, buildEnv)
		if invocationErr != nil {
			return fmt.Errorf("resolve Go launcher contract: %w", invocationErr)
		}
		goCommand = invocation.Command
		goCommandAuthorityPath = invocation.AuthorityPath
		goRoot = invocation.GOROOT
		buildEnv = invocation.Environment
		buildEnv = shell.ToolchainEnvironment(goCommand, buildEnv)
		goEnvDir, pinDirErr := os.MkdirTemp("", "vrooli-self-rebuild-goenv-*")
		if pinDirErr != nil {
			return fmt.Errorf("stage persistent Go configuration: %w", pinDirErr)
		}
		cleanupCapturedRootInputs = func() error { return os.RemoveAll(goEnvDir) }
		buildEnv, err = PinGoEnvironmentConfig(context.Background(), root, goCommand, goEnvDir, buildEnv)
		if err != nil {
			return fmt.Errorf("pin persistent Go configuration: %w", err)
		}
		if goRoot == "" {
			settings, settingsErr := effectiveGoSettings(context.Background(), root, goCommand, buildEnv, true)
			if settingsErr != nil {
				return fmt.Errorf("resolve selected GOROOT: %w", settingsErr)
			}
			goRoot = settings["GOROOT"]
		}
		buildFlags := []string{"-trimpath"}
		fmt.Fprintln(os.Stderr, "Resolving and capturing root CLI compiler inputs...")
		captureStarted := time.Now()
		snapshot, snapshotErr := CaptureExecutableCompilerInputSnapshot(context.Background(), root, "vrooli", GoCompilerInputOptions{
			Context:                     context.Background(),
			Root:                        root,
			GoCommand:                   goCommand,
			GoCommandAuthorityPath:      goCommandAuthorityPath,
			Environment:                 buildEnv,
			IncludeRuntimeHomeAuthority: true,
			Target:                      buildTarget,
			BuildFlags:                  buildFlags,
		}, "", sourceTargets...)
		if snapshotErr != nil {
			return fmt.Errorf("capture root CLI compiler inputs: %w", snapshotErr)
		}
		fmt.Fprintf(os.Stderr, "Captured compiler inputs: %d files, %d bytes, %s.\n", snapshot.Files, snapshot.Bytes, time.Since(captureStarted).Round(time.Millisecond))
		cleanupCapturedRootInputs = func() error {
			return errors.Join(snapshot.Remove(context.Background()), os.RemoveAll(goEnvDir))
		}
		buildRoot = snapshot.Dir
		goCommand = CompilerSnapshotGoCommand(snapshot.Dir)
		buildEnv = values.SetEnv(buildEnv, "GOROOT", filepath.Join(snapshot.Dir, CapturedGoRootDir))
		buildEnv = values.SetEnv(buildEnv, "GOMODCACHE", filepath.Join(snapshot.Dir, CapturedModuleCacheDir))
		buildEnv = RebindGoToolchainEnvironment(buildEnv, goRoot, snapshot.Dir)
		if selectedGOENV := explicitEnvironmentValue(buildEnv, true, "GOENV"); selectedGOENV != "" && selectedGOENV != "off" {
			capturedGOENV := filepath.Join(snapshot.Dir, ".go-env", "go.env")
			info, statErr := os.Stat(capturedGOENV)
			if statErr != nil {
				return fmt.Errorf("verify captured persistent Go configuration: %w", statErr)
			}
			if !info.Mode().IsRegular() {
				return errors.New("captured persistent Go configuration is not a regular file")
			}
			buildEnv = values.SetEnv(buildEnv, "GOENV", capturedGOENV)
		}
		if goCommandAuthorityPath != "" {
			goCommandAuthorityPath = CapturedGoLauncherPath(snapshot.Dir)
		}
		buildEnv = shell.ToolchainEnvironment(goCommand, buildEnv)
		report, err = ComputeSourceFingerprintReport(buildRoot, FingerprintOptions{
			RequireGoFiles: true,
		}, sourceTargets...)
		if err != nil {
			return fmt.Errorf("compute captured root CLI fingerprint: %w", err)
		}
		buildContext, contextErr := ResolveGoBuildContext(GoBuildContextOptions{
			Context: context.Background(),
			Root:    buildRoot, GoCommand: goCommand, GoCommandAuthorityPath: goCommandAuthorityPath, Environment: buildEnv,
			Target: buildTarget, BuildFlags: buildFlags, IncludeRuntimeHomeAuthority: true,
		})
		if contextErr != nil {
			return fmt.Errorf("compute captured root CLI build context: %w", contextErr)
		}
		sourceReceipt, receiptErr := NewExecutableFingerprintReceipt("vrooli", report.Fingerprint)
		if receiptErr != nil {
			return receiptErr
		}
		receipt, receiptErr := NewExecutableBuildReceipt(sourceReceipt, buildContext)
		if receiptErr != nil {
			return receiptErr
		}
		buildReceipt = &receipt
		buildEnv = SnapshotCompileEnvironment(buildEnv)
	} else {
		report, err = CurrentFingerprintReport()
		if err != nil {
			return fmt.Errorf("compute current fingerprint: %w", err)
		}
	}
	currentFingerprint := report.Fingerprint
	if previousFingerprint := strings.TrimSpace(os.Getenv(RebuildLoopEnvVar)); previousFingerprint == currentFingerprint {
		return fmt.Errorf("rebuild loop detected for fingerprint %s", currentFingerprint)
	}
	if suppressed, err := RetainSuppressedRootBuild(executable, currentFingerprint); err != nil {
		return err
	} else if suppressed {
		return nil
	}

	releaseWorkflow, release, err := acquireSelfRebuildLocks(context.Background(), executable, isRootCLI)
	if err != nil {
		return fmt.Errorf("acquire root workflow and rebuild locks: %w", err)
	}
	defer releaseWorkflow()
	defer release()
	if isRootCLI {
		if _, canonicalRoot, canonicalErr := canonicalRootTarget(executable); canonicalErr != nil {
			return fmt.Errorf("resolve canonical root bundle before restore-intent reconciliation: %w", canonicalErr)
		} else if canonicalRoot {
			if err := ResolvePendingEnrolledBundleRestoreIntent(context.Background(), executable); err != nil {
				return fmt.Errorf("reconcile pre-handoff root bundle restore before freshness check: %w", err)
			}
		}
		var coordinatorUpdate *RootUpdateResult
		enrolled, enrollmentErr := EnrolledRootUpdate(executable)
		if enrollmentErr != nil {
			return fmt.Errorf("inspect root enrollment before bundle recovery: %w", enrollmentErr)
		}
		if enrolled {
			home, _, homeErr := canonicalRootTarget(executable)
			if homeErr != nil {
				return fmt.Errorf("resolve enrolled root home before bundle recovery: %w", homeErr)
			}
			store, storeErr := coreactivation.NewStore(home)
			if storeErr != nil {
				return fmt.Errorf("resolve enrolled root activation before bundle recovery: %w", storeErr)
			}
			current, exists, currentErr := store.Current()
			if currentErr != nil {
				return fmt.Errorf("read enrolled root activation before bundle recovery: %w", currentErr)
			}
			if exists && (current.Phase == coreactivation.Verified || current.Phase == coreactivation.FailedRestored) {
				coordinatorUpdate = &RootUpdateResult{ID: current.ID, CandidateSHA: current.CandidateSHA}
			}
		}
		var recoveredRollback bool
		if coordinatorUpdate != nil {
			recoveredRollback, err = RecoverExecutableBuildBundleContext(context.Background(), executable, *coordinatorUpdate)
		} else {
			recoveredRollback, err = RecoverExecutableBuildBundleContext(context.Background(), executable)
		}
		if err != nil {
			return fmt.Errorf("recover interrupted root executable bundle before freshness check: %w", err)
		}
		if recoveredRollback {
			if coordinatorUpdate != nil {
				release()
				releaseWorkflow()
				home, _, homeErr := canonicalRootTarget(executable)
				if homeErr != nil {
					return fmt.Errorf("resolve enrolled root home for prior-bundle recovery: %w", homeErr)
				}
				releaseWorkflow, workflowErr := AcquireRootBundleWorkflow(context.Background(), home)
				if workflowErr != nil {
					return fmt.Errorf("lock enrolled root bundle workflow for prior-bundle recovery: %w", workflowErr)
				}
				rollbackErr := resumeEnrolledBundleRestoreForCurrent(context.Background(), home, executable, *coordinatorUpdate, requestVerifiedRootRollbackFn)
				releaseWorkflow()
				if rollbackErr != nil {
					return rollbackErr
				}
			}
			return errors.New("recovered an interrupted root executable bundle and restored the prior artifact; rerun the command to refresh")
		}
	}
	if err := GuardRootActivation(context.Background(), executable); err != nil {
		return err
	}

	buildDir, err := prepareRebuildDirectory(executable)
	if err != nil {
		return err
	}

	// After acquiring the lock, re-check whether a sibling rebuilder already
	// landed a fresh binary at the same fingerprint. The sidecar is the shared
	// on-disk signal; this process's embedded fingerprint may still be stale.
	// If either signal proves freshness, skip the rebuild and exec straight into
	// the installed binary.
	freshEmbedded := strings.TrimSpace(Fingerprint) == currentFingerprint
	freshSidecar := SidecarMatches(executable, currentFingerprint)
	if buildReceipt != nil {
		freshEmbedded = freshEmbedded && strings.TrimSpace(BuildContextFingerprint) == buildReceipt.ContextFingerprint
		freshSidecar = SidecarMatchesExecutableBuildReceipt(executable, *buildReceipt)
		if freshEmbedded && !freshSidecar {
			// A coordinator can install the exact candidate before either receipt
			// is written. If this process is that candidate, its embedded identity
			// and the freshly resolved context prove which compatible receipts to
			// restore after a crash in the enrolled publication gap.
			if err := repairExecutableBuildBundle(executable, *buildReceipt); err != nil {
				return fmt.Errorf("repair receipts for fresh root executable: %w", err)
			}
			freshSidecar = SidecarMatchesExecutableBuildReceipt(executable, *buildReceipt)
			if !freshSidecar {
				return errors.New("fresh root executable receipts did not match after atomic repair")
			}
		}
	}
	if freshEmbedded || freshSidecar {
		if cleanupCapturedRootInputs != nil {
			if err := cleanupCapturedRootInputs(); err != nil {
				return fmt.Errorf("clean captured root CLI build inputs before exec: %w", err)
			}
		}
		attempt.Event("terminal", "skipped")
		finished = true
		release()
		releaseWorkflow()
		attempt.Flush()
		execArgs := append([]string{executable}, argv...)
		return execFn(executable, execArgs, values.SetEnv(os.Environ(), RebuildLoopEnvVar, currentFingerprint))
	}

	gitCommit := strings.TrimSpace(GitCommit)
	if gitCommit == "" || gitCommit == scenarioruntime.HealthStatusUnknown {
		if output, cmdErr := commandOutputFn(root, "git", "rev-parse", "HEAD"); cmdErr == nil {
			gitCommit = strings.TrimSpace(string(output))
		}
	}
	if gitCommit == "" {
		gitCommit = scenarioruntime.HealthStatusUnknown
	}

	buildTime := nowFunc().Format(time.RFC3339)
	ldflags := fmt.Sprintf(
		"-s -w -X %s=%s -X %s=%s -X %s=%s",
		"github.com/vrooli/vrooli/internal/buildinfo.Fingerprint", currentFingerprint,
		"github.com/vrooli/vrooli/internal/buildinfo.GitCommit", gitCommit,
		"github.com/vrooli/vrooli/internal/buildinfo.BuildTime", buildTime,
	)
	if buildReceipt != nil {
		ldflags += " -X github.com/vrooli/vrooli/internal/buildinfo.BuildContextFingerprint=" + buildReceipt.ContextFingerprint
	}
	runtimeHomeFlag, err := RuntimeHomeBuildFlag(buildRoot)
	if err != nil {
		return fmt.Errorf("freeze self-rebuild runtime-home authority: %w", err)
	}
	ldflags += " " + runtimeHomeFlag

	tempFile, err := os.CreateTemp(buildDir, rebuildTempPrefix)
	if err != nil {
		return fmt.Errorf("create rebuild output: %w", err)
	}
	tempPath := tempFile.Name()
	defer os.Remove(tempPath + ".fp")
	defer os.Remove(VersionedBuildReceiptPath(tempPath))
	if err := tempFile.Close(); err != nil {
		_ = os.Remove(tempPath)
		return fmt.Errorf("close rebuild output: %w", err)
	}
	buildArgs := []string{"build", "-trimpath", "-ldflags", ldflags, "-o", tempPath, buildTarget}
	if err := goBuildFn(shell.Spec{
		Context: context.Background(), Name: goCommand, Args: buildArgs, Dir: buildRoot,
		Env: buildEnv, Stdout: os.Stdout, Stderr: os.Stderr, Stdin: os.Stdin,
	}); err != nil {
		_ = os.Remove(tempPath)
		return fmt.Errorf("rebuild %s: %w", buildTarget, err)
	}
	if cleanupCapturedRootInputs != nil {
		if err := cleanupCapturedRootInputs(); err != nil {
			_ = os.Remove(tempPath)
			return fmt.Errorf("clean captured root CLI build inputs after compile: %w", err)
		}
	}
	if buildReceipt != nil {
		if err := WriteExecutableBuildReceipt(tempPath, *buildReceipt); err != nil {
			_ = os.Remove(tempPath)
			return fmt.Errorf("stage rebuilt executable receipt: %w", err)
		}
	} else if err := WriteSidecarFingerprint(tempPath, currentFingerprint); err != nil {
		_ = os.Remove(tempPath)
		return fmt.Errorf("stage rebuilt executable fingerprint: %w", err)
	}
	if enrolled, err := EnrolledRootUpdate(executable); err != nil {
		_ = os.Remove(tempPath)
		return err
	} else if enrolled {
		// The coordinator reacquires installation under the operation lock.
		// Waiting for it while holding this lock would deadlock its worker.
		priorBundleDir, priorBundleFiles, err := captureExecutableBuildBundle(executable)
		if err != nil {
			_ = os.Remove(tempPath)
			return fmt.Errorf("capture prior root executable bundle before coordinator update: %w", err)
		}
		retainPriorBundle := false
		defer func() {
			if !retainPriorBundle {
				_ = os.RemoveAll(priorBundleDir)
			}
		}()
		candidateSHA, err := fileSHA256(tempPath)
		if err != nil {
			return fmt.Errorf("fingerprint enrolled root candidate before coordinator handoff: %w", err)
		}
		if err := BeginEnrolledBundleRestoreCandidateIntent(context.Background(), executable, priorBundleDir, priorBundleFiles, candidateSHA); err != nil {
			return fmt.Errorf("persist prior-bundle restore intent before coordinator handoff: %w (snapshot %s)", err, priorBundleDir)
		}
		retainPriorBundle = true
		release()
		releaseWorkflow()
		defer os.Remove(tempPath)
		attempt.Event("route", "coordinator")
		update, err := requestRootUpdateDetailedFn(context.Background(), tempPath, root)
		if err != nil {
			reconcileErr := reconcileFailedRootUpdateHandoff(context.Background(), executable)
			if reconcileErr != nil {
				return fmt.Errorf("root update did not verify: %w (pre-handoff restore reconciliation remains pending at %s: %v)", err, priorBundleDir, reconcileErr)
			}
			return fmt.Errorf("root update did not verify; reconciled its durable pre-handoff restore intent: %w", err)
		}
		if update.CandidateSHA != candidateSHA {
			return fmt.Errorf("coordinator verified candidate %s but self-rebuild expected %s; retained prior bundle snapshot at %s", update.CandidateSHA, candidateSHA, priorBundleDir)
		}
		if err := distributionPublishCheckpoint("enrolled-root-update-verified-before-restore-bind"); err != nil {
			return fmt.Errorf("coordinator verified root update %s before restore binding; retained prior bundle snapshot at %s: %w", update.ID, priorBundleDir, err)
		}
		home, canonical, homeErr := canonicalRootTarget(executable)
		if homeErr != nil || !canonical {
			retainPriorBundle = true
			if homeErr != nil {
				return fmt.Errorf("resolve enrolled root bundle home after coordinator handoff: %w", homeErr)
			}
			return errors.New("coordinator handoff no longer targets the canonical enrolled root bundle")
		}
		releaseWorkflow, workflowErr := acquireRootBundleWorkflowForUpdate(context.Background(), home, executable, update, verifyEnrolledRootUpdateFn)
		if workflowErr != nil {
			retainPriorBundle = true
			return fmt.Errorf("coordinator candidate changed before companion publication; retained prior bundle snapshot at %s: %w", priorBundleDir, workflowErr)
		}
		workflowHeld := true
		defer func() {
			if workflowHeld {
				releaseWorkflow()
			}
		}()
		if err := BindEnrolledBundleRestoreIntent(context.Background(), executable, update); err != nil {
			retainPriorBundle = true
			return fmt.Errorf("bind durable prior-bundle restore intent before publishing coordinator receipts: %w (snapshot retained at %s)", err, priorBundleDir)
		}
		receiptErr := publishEnrolledCandidateReceipts(context.Background(), tempPath, executable, update)
		if receiptErr != nil {
			if rollbackErr := completeEnrolledBundleRestore(context.Background(), executable, update, requestVerifiedRootRollbackFn); rollbackErr != nil {
				retainPriorBundle = true
				return fmt.Errorf("publish verified root executable receipts: %w (saved prior-bundle restoration remains pending: %v; snapshot %s)", receiptErr, rollbackErr, priorBundleDir)
			}
			retainPriorBundle = false
			return fmt.Errorf("publish verified root executable receipts: %w (restored prior executable bundle)", receiptErr)
		}
		if err := commitEnrolledBundleRestoreIntent(context.Background(), executable, update, tempPath); err != nil {
			retainPriorBundle = true
			return fmt.Errorf("commit coordinator executable and companion bundle: %w (saved prior bundle retained at %s)", err, priorBundleDir)
		}
		retainPriorBundle = false
		attempt.Event("terminal", "delegated")
		finished = true
		attempt.Flush()
		releaseWorkflow()
		workflowHeld = false
		execArgs := append([]string{executable}, argv...)
		return execFn(executable, execArgs, values.SetEnv(os.Environ(), RebuildLoopEnvVar, currentFingerprint))
	}
	attempt.Event("direct_route", "")
	if err := PreserveRootBinaryFallback(executable); err != nil {
		_ = os.Remove(tempPath)
		return fmt.Errorf("retain root fallback before self-rebuild publication: %w", err)
	}
	if buildReceipt != nil {
		if err := PublishExecutableBuildBundleContext(context.Background(), tempPath, executable); err != nil {
			_ = os.Remove(tempPath)
			return fmt.Errorf("publish rebuilt root executable bundle %s: %w", executable, err)
		}
	} else if err := config.InstallExecutableAtomic(tempPath, executable); err != nil {
		_ = os.Remove(tempPath)
		return fmt.Errorf("install rebuilt binary %s: %w", executable, err)
	} else if err := WriteSidecarFingerprint(executable, currentFingerprint); err != nil {
		return fmt.Errorf("publish rebuilt executable fingerprint: %w", err)
	}
	if err := os.Remove(tempPath); err != nil && !os.IsNotExist(err) {
		return fmt.Errorf("remove rebuild output %s: %w", tempPath, err)
	}
	attempt.Event("published", "")
	attempt.Event("terminal", "succeeded")
	finished = true
	// Sidecar is a strict optimization for sibling processes whose embedded
	// symbol still reflects the pre-rebuild fingerprint. Failures are
	// non-fatal: the embedded-fingerprint compare remains authoritative.
	release()
	releaseWorkflow()
	attempt.Flush()

	execArgs := append([]string{executable}, argv...)
	return execFn(executable, execArgs, values.SetEnv(os.Environ(), RebuildLoopEnvVar, currentFingerprint))
}
