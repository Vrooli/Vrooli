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
	"sync"
	"time"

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
	stopStageHeartbeat := keepLocalCLIStageFresh(stageDir)
	defer stopStageHeartbeat()
	buildEnv, err := freezeGoBuildEnvironment(root, stageDir)
	if err != nil {
		return fmt.Errorf("capture Go build environment: %w", err)
	}
	goFlags, err := localCLIBuildFlags(root)
	if err != nil {
		return err
	}

	gitCommit := "unknown"
	if output, cmdErr := shell.Output(shell.Spec{Context: ctx, Dir: root, Name: "git", Args: []string{"rev-parse", "HEAD"}}); cmdErr == nil {
		if value := strings.TrimSpace(string(output)); value != "" {
			gitCommit = value
		}
	}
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
	if err := buildEnv.verifyPersistentGoEnvironment(root); err != nil {
		return fmt.Errorf("verify persistent Go configuration after compilation: %w", err)
	}
	// The receipt describes the immutable compiler-input snapshot used above.
	// Workspace edits made after that snapshot belong to the next refresh; they
	// must not invalidate a build that is already internally consistent.
	if err := buildEnv.verifyWorkspaces(); err != nil {
		return fmt.Errorf("verify local CLI workspaces after compilation: %w", err)
	}
	if err := buildEnv.verifyNoVendor(); err != nil {
		return fmt.Errorf("verify local CLI vendor inputs after compilation: %w", err)
	}
	if err := buildinfo.PublishExecutableBuildBundleContext(ctx, stagedPath, outputPath); err != nil {
		return fmt.Errorf("publish local CLI artifact bundle: %w", err)
	}
	return nil
}

// removeStaleLocalCLIStages reclaims scratch left by an interrupted CLI build.
// Active builds refresh their stage directory periodically, so a slow compiler
// remains distinguishable from a stage abandoned by a killed process.
func removeStaleLocalCLIStages(buildDir string, now time.Time) error {
	// The caller holds the shared refresh lock. Draining a backlog here
	// can exhaust every other caller's lock timeout.
	return pruneLocalCLIStages(buildDir, now, 1, false, nil)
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
	return pruneLocalCLIStages(root, time.Now().Add(-time.Hour), -1, true, report)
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
		if now.Before(info.ModTime()) || now.Sub(info.ModTime()) <= localCLIStageStaleAfter {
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
		return buildLocalCLIProjectBinary(ctx, buildRoot, outputPath, "./cmd/vrooli", receipt, gitCommit, buildTime, capturedEnvironment.root, capturedEnvironment.goCommand, flags, out, errOut)
	}
	if streamSuccess {
		if err := build(stdout, stderr); err != nil {
			return buildinfo.ExecutableBuildReceipt{}, fmt.Errorf("build local CLI: %w", err)
		}
	} else if err := runLocalCLICompiler(build); err != nil {
		return buildinfo.ExecutableBuildReceipt{}, err
	}
	if err := environment.verifyNoVendor(); err != nil {
		return buildinfo.ExecutableBuildReceipt{}, err
	}
	return receipt, nil
}

// ComputeLocalCLIReceipt computes the receipt that a local root CLI build
// would stamp using the current checkout and local development build policy.
// Legacy source-only sidecars intentionally fail context matching once, after which
// the rebuilt local image carries the compiler context.
func ComputeLocalCLIReceipt(root string) (buildinfo.ExecutableBuildReceipt, error) {
	root, err := filepath.Abs(root)
	if err != nil {
		return buildinfo.ExecutableBuildReceipt{}, fmt.Errorf("resolve local CLI source root: %w", err)
	}
	stageDir, err := os.MkdirTemp("", "vrooli-local-cli-context-*")
	if err != nil {
		return buildinfo.ExecutableBuildReceipt{}, fmt.Errorf("create local CLI context stage: %w", err)
	}
	defer os.RemoveAll(stageDir)
	buildEnv, err := freezeGoBuildEnvironment(root, stageDir)
	if err != nil {
		return buildinfo.ExecutableBuildReceipt{}, fmt.Errorf("capture local CLI build environment: %w", err)
	}
	flags, err := localCLIBuildFlags(root)
	if err != nil {
		return buildinfo.ExecutableBuildReceipt{}, err
	}
	receipt, err := localCLIReceipt(context.Background(), root, buildEnv, flags)
	if err != nil {
		return buildinfo.ExecutableBuildReceipt{}, err
	}
	if err := buildEnv.verifyWorkspaces(); err != nil {
		return buildinfo.ExecutableBuildReceipt{}, err
	}
	if err := buildEnv.verifyNoVendor(); err != nil {
		return buildinfo.ExecutableBuildReceipt{}, err
	}
	return receipt, nil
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
	if err := ctx.Err(); err != nil {
		return buildinfo.GoBuildContext{}, err
	}
	root, err := filepath.Abs(root)
	if err != nil {
		return buildinfo.GoBuildContext{}, fmt.Errorf("resolve local CLI source root: %w", err)
	}
	stageDir, err := os.MkdirTemp("", "vrooli-local-cli-context-*")
	if err != nil {
		return buildinfo.GoBuildContext{}, fmt.Errorf("create local CLI context stage: %w", err)
	}
	defer os.RemoveAll(stageDir)
	buildEnv, err := freezeGoBuildEnvironment(root, stageDir)
	if err != nil {
		return buildinfo.GoBuildContext{}, fmt.Errorf("capture local CLI build environment: %w", err)
	}
	flags, err := localCLIBuildFlags(root)
	if err != nil {
		return buildinfo.GoBuildContext{}, err
	}
	context, err := resolveLocalCLIContext(ctx, root, buildEnv, flags)
	if err != nil {
		return buildinfo.GoBuildContext{}, err
	}
	if err := buildEnv.verifyWorkspaces(); err != nil {
		return buildinfo.GoBuildContext{}, err
	}
	if err := buildEnv.verifyNoVendor(); err != nil {
		return buildinfo.GoBuildContext{}, err
	}
	return context, nil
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

type boundedTailBuffer struct {
	mu    sync.Mutex
	data  []byte
	limit int
}

func (b *boundedTailBuffer) Write(data []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.limit <= 0 {
		return len(data), nil
	}
	if len(data) >= b.limit {
		b.data = append(b.data[:0], data[len(data)-b.limit:]...)
		return len(data), nil
	}
	if overflow := len(b.data) + len(data) - b.limit; overflow > 0 {
		copy(b.data, b.data[overflow:])
		b.data = b.data[:len(b.data)-overflow]
	}
	b.data = append(b.data, data...)
	return len(data), nil
}

func (b *boundedTailBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return string(b.data)
}

// runLocalCLICompiler suppresses successful compiler output and returns a
// concise, bounded diagnostic when compilation fails. The tail is retained
// because Go's final error lines usually name the failing source and cause.
func runLocalCLICompiler(build func(stdout, stderr io.Writer) error) error {
	diagnostics := &boundedTailBuffer{limit: localCLICompilerDiagnosticLimit}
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
