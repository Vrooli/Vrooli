package setup

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	platform "github.com/vrooli/platform-go"
	"github.com/vrooli/vrooli/internal/buildflags"
	"github.com/vrooli/vrooli/internal/buildinfo"
	"github.com/vrooli/vrooli/internal/buildrepair"
	"github.com/vrooli/vrooli/internal/shell"
	"github.com/vrooli/vrooli/internal/tuning"
	"github.com/vrooli/vrooli/internal/values"
)

const localCLICompilerDiagnosticLimit = 12 << 10

const (
	localCLIStageStaleAfter = 30 * time.Minute
	localCLIStageHeartbeat  = 5 * time.Minute
	// localCLIStageOwner is locked by the build that owns a stage. The system
	// drops the lock with the process, however it ends.
	localCLIStageOwner = ".owner.lock"
	// localCLIStageSettle is how long a new stage has to take its lock.
	localCLIStageSettle = 10 * time.Second
	// localCLIStagesPerRefresh bounds the clean-up one refresh does for others.
	localCLIStagesPerRefresh = 4
)

var writeLocalCLIReceipt = buildinfo.WriteExecutableBuildReceipt
var buildLocalCLIProjectBinary = buildProjectBinaryWithReceipt

// BuildLocalCLI builds ./cmd/vrooli from root's current compiler inputs and
// publishes it atomically at outputPath.
//
// It is a development build, not an activation: the managed image in the
// runtime home is owned by root activation and is the rollback target, so it is
// never written here. The published binary carries the same build identity,
// runtime-home pin and persistent-state descriptor as a governed build, because
// it is compiled by the same function.
func BuildLocalCLI(ctx context.Context, root, outputPath string) (buildErr error) {
	var err error
	root, outputPath, err = resolveLocalCLIBuildPaths(root, outputPath)
	if err != nil {
		return err
	}
	buildDir := filepath.Dir(outputPath)
	if err := os.MkdirAll(buildDir, tuning.PermDir); err != nil {
		return fmt.Errorf("prepare the local CLI directory: %w", err)
	}
	if err := removeStaleLocalCLIStages(buildDir, time.Now()); err != nil {
		return fmt.Errorf("remove abandoned local CLI stages: %w", err)
	}
	stageDir, err := os.MkdirTemp(buildDir, ".local-cli-*")
	if err != nil {
		return fmt.Errorf("create the local CLI stage: %w", err)
	}
	defer func() {
		if err := os.RemoveAll(stageDir); err != nil {
			buildErr = errors.Join(buildErr, fmt.Errorf("remove local CLI stage %q: %w", stageDir, err))
		}
	}()
	disown, err := platform.AcquireFileLock(filepath.Join(stageDir, localCLIStageOwner))
	if err != nil {
		return fmt.Errorf("own the local CLI stage: %w", err)
	}
	defer disown()
	stopStageHeartbeat := keepLocalCLIStageFresh(stageDir)
	defer stopStageHeartbeat()
	buildEnv, err := freezeGoBuildEnvironment(ctx, root, stageDir)
	if err != nil {
		return fmt.Errorf("capture Go build environment: %w", err)
	}
	goFlags, err := localCLIBuildFlags(root)
	if err != nil {
		return err
	}

	gitCommit := buildCommit(ctx, root)
	stagedPath := filepath.Join(stageDir, "vrooli")
	buildTime := time.Now().UTC().Format(time.RFC3339)
	receipt, err := buildLocalCLIBinary(ctx, root, stageDir, stagedPath, buildEnv, goFlags, gitCommit, buildTime, io.Discard, io.Discard, false)
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if err != nil {
		repair, repairErr := buildrepair.RecoverWithGo(ctx, root, root, err.Error(), buildEnv.goCommand, buildEnv.root)
		if repairErr != nil {
			return fmt.Errorf("%w; automatic repair %s failed: %v", err, repair.Action, repairErr)
		}
		if repair.Changed {
			receipt, err = buildLocalCLIBinary(ctx, root, stageDir, stagedPath, buildEnv, goFlags, gitCommit, buildTime, io.Discard, io.Discard, false)
			if err != nil {
				return fmt.Errorf("local CLI build still failed after automatic repair %s: %w", repair.Action, err)
			}
		}
	}
	if err != nil {
		return err
	}
	if err := writeLocalCLIReceipt(stagedPath, receipt); err != nil {
		return fmt.Errorf("stage local CLI build receipt: %w", err)
	}
	if err := buildEnv.verifyAfterBuild(ctx); err != nil {
		return fmt.Errorf("verify local CLI compiler inputs: %w", err)
	}
	if err := buildinfo.PublishExecutableBuildBundleContext(ctx, stagedPath, outputPath); err != nil {
		return fmt.Errorf("publish local CLI artifact bundle: %w", err)
	}
	// Publication has released its lock. Opportunistically reclaim interrupted
	// copies without making a successful refresh depend on maintenance.
	localBuild := filepath.Join(root, ".vrooli", "build")
	if filepath.Base(outputPath) == "vrooli" && (buildDir == localBuild || filepath.Dir(buildDir) == localBuild) {
		_ = buildinfo.SweepLocalCLIPublicationCopies(buildDir, time.Now(), nil)
	}
	return nil
}

// removeStaleLocalCLIStages reclaims scratch left by an interrupted CLI build.
// A stage whose build is gone can go at once. Builds of older programs hold no
// lock; they refresh their stage directory periodically, and age decides.
func removeStaleLocalCLIStages(buildDir string, now time.Time) error {
	// The caller holds the shared refresh lock. Draining a backlog here
	// can exhaust every other caller's lock timeout.
	return pruneLocalCLIStages(buildDir, now, localCLIStagesPerRefresh, false, nil)
}

// SweepLocalCLIStages drains abandoned numeric scratch stages independently
// of a CLI refresh. Older launchers did not heartbeat, so allow an extra hour.
func SweepLocalCLIStages(root string, report func(string)) error {
	for _, name := range []string{".vrooli", "build"} {
		root = filepath.Join(root, name)
		info, err := os.Lstat(root)
		if err != nil {
			return err
		}
		if !info.IsDir() {
			return fmt.Errorf("not a real directory: %s", root)
		}
	}
	// clifreshness also builds beside alternate executables in .cli-env-N.
	// Inspect just those direct children. The executable and receipt stay put.
	now := time.Now().Add(-time.Hour)
	sweep := func(dir string) error {
		return errors.Join(pruneLocalCLIStages(dir, now, -1, true, report),
			buildinfo.SweepLocalCLIPublicationCopies(dir, time.Now(), report))
	}
	result := sweep(root)
	slots, err := os.ReadDir(root)
	if err != nil {
		return errors.Join(result, err)
	}
	for _, slot := range slots {
		suffix, ok := strings.CutPrefix(slot.Name(), ".cli-env-")
		if !ok || !slot.IsDir() || suffix == "" || strings.Trim(suffix, "0123456789") != "" {
			continue
		}
		result = errors.Join(result, sweep(filepath.Join(root, slot.Name())))
	}
	return result
}

func pruneLocalCLIStages(buildDir string, now time.Time, limit int, numericOnly bool, report func(string)) error {
	entries, err := os.ReadDir(buildDir)
	if err != nil {
		return err
	}
	var cleanupErr error
	for _, entry := range entries {
		if !entry.IsDir() || !strings.HasPrefix(entry.Name(), ".local-cli-") {
			continue
		}
		suffix := strings.TrimPrefix(entry.Name(), ".local-cli-")
		if numericOnly && (suffix == "" || strings.Trim(suffix, "0123456789") != "") {
			continue
		}
		path := filepath.Join(buildDir, entry.Name())
		info, err := entry.Info()
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			cleanupErr = errors.Join(cleanupErr, fmt.Errorf("inspect local CLI stage %q: %w", path, err))
			continue
		}
		abandoned, owned := localCLIStageAbandoned(path)
		if !owned {
			abandoned = now.Sub(info.ModTime()) > localCLIStageStaleAfter
		}
		if !abandoned {
			continue
		}
		if err := os.RemoveAll(path); err != nil {
			cleanupErr = errors.Join(cleanupErr, fmt.Errorf("remove stale local CLI stage %q: %w", path, err))
		} else if report != nil {
			report(path)
		}
		if limit > 0 {
			limit--
			if limit == 0 {
				break
			}
		}
	}
	return cleanupErr
}

// localCLIStageAbandoned reports whether the build that owns a stage is gone.
// owned is false for a stage of a program that takes no lock.
func localCLIStageAbandoned(stageDir string) (abandoned, owned bool) {
	lock := filepath.Join(stageDir, localCLIStageOwner)
	info, err := os.Lstat(lock)
	if err != nil {
		return false, false
	}
	if time.Since(info.ModTime()) < localCLIStageSettle {
		return false, true
	}
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	release, err := platform.AcquireFileLockContext(ctx, lock)
	if err != nil {
		return false, true
	}
	release()
	return true, true
}

func keepLocalCLIStageFresh(stageDir string) func() {
	done := make(chan struct{})
	go func() {
		ticker := time.NewTicker(localCLIStageHeartbeat)
		defer ticker.Stop()
		for {
			select {
			case <-done:
				return
			case now := <-ticker.C:
				_ = os.Chtimes(stageDir, now, now)
			}
		}
	}()
	return func() { close(done) }
}

// buildLocalCLIBinary captures the resolved compiler closure and legacy source
// targets together, computes the receipt from that snapshot, and invokes Go
// against the captured GOROOT and module-cache bytes. Both the local CLI path
// and the root executable in the setup cohort use this boundary.
func buildLocalCLIBinary(ctx context.Context, sourceRoot, parentDir, outputPath string, environment *goBuildEnvironment, flags []string, gitCommit, buildTime string, stdout, stderr io.Writer, streamSuccess bool) (buildinfo.ExecutableBuildReceipt, error) {
	captureStarted := time.Now()
	_, _ = fmt.Fprintln(stdout, "Capturing the root CLI compiler closure...")
	snapshot, err := buildinfo.CaptureExecutableCompilerInputSnapshot(ctx, sourceRoot, "vrooli", buildinfo.GoCompilerInputOptions{
		Context: ctx, Root: sourceRoot, GoCommand: environment.goCommand, GoCommandAuthorityPath: environment.goCommandAuthorityPath, Environment: environment.root,
		IncludeRuntimeHomeAuthority: true, Target: "./cmd/vrooli", BuildFlags: flags,
	}, parentDir)
	if err != nil {
		return buildinfo.ExecutableBuildReceipt{}, fmt.Errorf("capture local CLI compiler inputs: %w", err)
	}
	_, _ = fmt.Fprintf(stdout, "Captured root CLI compiler inputs: %d files, %d bytes, %s.\n", snapshot.Files, snapshot.Bytes, time.Since(captureStarted).Round(time.Millisecond))
	defer func() { _ = snapshot.Remove(context.WithoutCancel(ctx)) }()
	buildRoot := snapshot.Dir
	capturedEnvironment := *environment
	capturedEnvironment.goCommand = buildinfo.CompilerSnapshotGoCommand(snapshot.Dir)
	capturedEnvironment.root = values.SetEnv(capturedEnvironment.root, "GOROOT", filepath.Join(snapshot.Dir, buildinfo.CapturedGoRootDir))
	capturedEnvironment.root = values.SetEnv(capturedEnvironment.root, "GOMODCACHE", filepath.Join(snapshot.Dir, buildinfo.CapturedModuleCacheDir))
	capturedEnvironment.root = buildinfo.RebindGoToolchainEnvironment(capturedEnvironment.root, environment.goRoot, snapshot.Dir)
	if environment.goCommandAuthorityPath != "" {
		capturedEnvironment.goCommandAuthorityPath = buildinfo.CapturedGoLauncherPath(snapshot.Dir)
	}
	capturedEnvironment.root = shell.ToolchainEnvironment(capturedEnvironment.goCommand, capturedEnvironment.root)
	capturedFlags, err := localCLIBuildFlags(buildRoot)
	if err != nil {
		return buildinfo.ExecutableBuildReceipt{}, err
	}
	if !slices.Equal(capturedFlags, flags) {
		return buildinfo.ExecutableBuildReceipt{}, errors.New("local CLI build-flag policy changed while compiler inputs were captured")
	}
	receipt, err := localCLIReceipt(ctx, buildRoot, &capturedEnvironment, flags)
	if err != nil {
		return buildinfo.ExecutableBuildReceipt{}, fmt.Errorf("compute root CLI build receipt: %w", err)
	}
	build := func(out, errOut io.Writer) error {
		return buildLocalCLIProjectBinary(ctx, buildRoot, outputPath, "./cmd/vrooli", receipt, gitCommit, buildTime, buildinfo.SnapshotCompileEnvironment(capturedEnvironment.root), capturedEnvironment.goCommand, flags, out, errOut)
	}
	if streamSuccess {
		if err := build(stdout, stderr); err != nil {
			return buildinfo.ExecutableBuildReceipt{}, fmt.Errorf("build local CLI: %w", err)
		}
	} else if err := runLocalCLICompiler(build); err != nil {
		return buildinfo.ExecutableBuildReceipt{}, err
	}
	return receipt, nil
}

// ComputeLocalCLIReceipt computes the receipt that a local root CLI build
// would stamp using the current checkout and local development build policy.
// Legacy source-only sidecars intentionally fail context matching once, after which
// the rebuilt local image carries the compiler context.
func ComputeLocalCLIReceipt(root string) (buildinfo.ExecutableBuildReceipt, error) {
	var receipt buildinfo.ExecutableBuildReceipt
	err := withLocalCLIContextInputs(context.Background(), root, func(root string, buildEnv *goBuildEnvironment, flags []string) (err error) {
		receipt, err = localCLIReceipt(context.Background(), root, buildEnv, flags)
		return err
	})
	return receipt, err
}

// ComputeLocalCLIContext resolves the exact Go package closure used by the
// local root CLI without scanning the legacy broad .fp source set. Freshness
// checks use this context; a rebuild still computes the compatibility digest
// when it stamps the output sidecar.
func ComputeLocalCLIContext(root string) (buildinfo.GoBuildContext, error) {
	return ResolveLocalCLIContext(context.Background(), root)
}

// ResolveLocalCLIContext allows a canceled refresh to stop resolving the compiler closure.
func ResolveLocalCLIContext(ctx context.Context, root string) (buildinfo.GoBuildContext, error) {
	var buildContext buildinfo.GoBuildContext
	err := withLocalCLIContextInputs(ctx, root, func(root string, buildEnv *goBuildEnvironment, flags []string) (err error) {
		buildContext, err = resolveLocalCLIContext(ctx, root, buildEnv, flags)
		return err
	})
	return buildContext, err
}

func withLocalCLIContextInputs(ctx context.Context, root string, fn func(root string, buildEnv *goBuildEnvironment, flags []string) error) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	root, err := filepath.Abs(root)
	if err != nil {
		return fmt.Errorf("resolve local CLI source root: %w", err)
	}
	stageDir, err := os.MkdirTemp("", "vrooli-local-cli-context-*")
	if err != nil {
		return fmt.Errorf("create local CLI context stage: %w", err)
	}
	defer os.RemoveAll(stageDir)
	buildEnv, err := freezeGoBuildEnvironment(ctx, root, stageDir)
	if err != nil {
		return fmt.Errorf("capture local CLI build environment: %w", err)
	}
	flags, err := localCLIBuildFlags(root)
	if err != nil {
		return err
	}
	if err := fn(root, buildEnv, flags); err != nil {
		return err
	}
	if err := buildEnv.verifyWorkspaces(); err != nil {
		return err
	}
	return buildEnv.verifyNoVendor()
}

func localCLIBuildFlags(root string) ([]string, error) {
	flags := []string{"-trimpath"}
	if policy, err := buildflags.Load(root); err == nil && len(policy.For("develop")) > 0 {
		flags = policy.For("develop")
	}
	if err := rejectUnsupportedGoFlags(flags); err != nil {
		return nil, err
	}
	// The snapshot is a temporary directory, so Go's VCS discovery would
	// otherwise walk out of it and stamp an unrelated repository.
	if !slices.Contains(flags, "-buildvcs=false") {
		flags = append(flags, "-buildvcs=false")
	}
	return flags, nil
}

func localCLIReceipt(ctx context.Context, root string, environment *goBuildEnvironment, flags []string) (buildinfo.ExecutableBuildReceipt, error) {
	source, err := buildinfo.ComputeExecutableFingerprintReceipt(root, "vrooli")
	if err != nil {
		return buildinfo.ExecutableBuildReceipt{}, err
	}
	context, err := resolveLocalCLIContext(ctx, root, environment, flags)
	if err != nil {
		return buildinfo.ExecutableBuildReceipt{}, err
	}
	return buildinfo.NewExecutableBuildReceipt(source, context)
}

func resolveLocalCLIContext(ctx context.Context, root string, environment *goBuildEnvironment, flags []string) (buildinfo.GoBuildContext, error) {
	return buildinfo.ResolveGoBuildContext(buildinfo.GoBuildContextOptions{
		Context:                     ctx,
		Root:                        root,
		GoCommand:                   environment.goCommand,
		GoCommandAuthorityPath:      environment.goCommandAuthorityPath,
		Environment:                 environment.root,
		Target:                      "./cmd/vrooli",
		BuildFlags:                  flags,
		IncludeRuntimeHomeAuthority: true,
	})
}

// runLocalCLICompiler suppresses successful compiler output and returns a
// concise, bounded diagnostic when compilation fails. The tail is retained
// because Go's final error lines usually name the failing source and cause.
func runLocalCLICompiler(build func(stdout, stderr io.Writer) error) error {
	diagnostics := &shell.Tail{Limit: localCLICompilerDiagnosticLimit}
	if err := build(diagnostics, diagnostics); err != nil {
		detail := strings.Join(strings.Fields(diagnostics.String()), " ")
		if detail == "" {
			detail = "compiler produced no diagnostic output"
		}
		return fmt.Errorf("build local CLI: %w; compiler output: %s", err, detail)
	}
	return nil
}

func resolveLocalCLIBuildPaths(root, outputPath string) (string, string, error) {
	root, err := filepath.Abs(root)
	if err != nil {
		return "", "", fmt.Errorf("resolve the local CLI source root: %w", err)
	}
	if !filepath.IsAbs(outputPath) {
		outputPath = filepath.Join(root, outputPath)
	}
	outputPath, err = filepath.Abs(outputPath)
	if err != nil {
		return "", "", fmt.Errorf("resolve the local CLI output path: %w", err)
	}
	return root, outputPath, nil
}
