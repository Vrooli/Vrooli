package setup

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"

	platform "github.com/vrooli/platform-go"
	"github.com/vrooli/vrooli/internal/buildinfo"
	"github.com/vrooli/vrooli/internal/buildsnapshot"
	"github.com/vrooli/vrooli/internal/cliinstall"
	"github.com/vrooli/vrooli/internal/config"
	"github.com/vrooli/vrooli/internal/lifecycle"
	"github.com/vrooli/vrooli/internal/shell"
	"github.com/vrooli/vrooli/internal/tuning"
)

func RunBuild(root, home string, stdout, stderr io.Writer) error {
	// This command builds only the control-plane binaries. Bridge calls it
	// after pairing even on a server with no scenarios. Keep the generators
	// those binaries consume and let scenario builds own UI dependencies.
	if err := lifecycle.ProvisionControlPlanePackages(root, home, stdout, stdout); err != nil {
		return fmt.Errorf("provision generated packages: %w", err)
	}
	buildDir := filepath.Join(config.RepoConfigDir(root), "build")
	if outputDir := strings.TrimSpace(os.Getenv("VROOLI_BUILD_DIR")); outputDir != "" {
		buildDir = outputDir
	}
	// The compiler runs inside a snapshot, so -o must not be relative to it.
	buildDir, err := filepath.Abs(buildDir)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(buildDir, tuning.PermDir); err != nil {
		return err
	}

	ctx := context.Background()
	gitCommit := buildCommit(ctx, root)
	buildTime := time.Now().UTC().Format(time.RFC3339)
	stageDir, err := os.MkdirTemp(buildDir, ".build-*")
	if err != nil {
		return fmt.Errorf("create build staging directory: %w", err)
	}
	defer os.RemoveAll(stageDir)

	// Compile from an immutable capture of the compiler inputs so a concurrent
	// edit cannot split the artifact from its fingerprint, schema descriptor or
	// provenance record. This replaces the old scan-compile-rescan guard.
	_, _ = fmt.Fprintf(stdout, "Building from a snapshot of the compiler inputs (HEAD %s).\n", shortCommit(gitCommit))
	return buildFromSnapshotWithProgress(ctx, root, buildCohortSourcePaths, stdout, func(buildRoot string) error {
		buildEnv, err := freezeGoBuildEnvironment(ctx, buildRoot, stageDir)
		if err != nil {
			return fmt.Errorf("capture Go build environment: %w", err)
		}

		runnerDir := filepath.Join(buildRoot, "cmd", "vrooli-policy-runner")
		runnerEnv, err := buildEnv.pinPolicyRunner(ctx, buildRoot, runnerDir)
		if err != nil {
			return err
		}
		goFlags, err := localCLIBuildFlags(buildRoot)
		if err != nil {
			return err
		}
		if err := buildRootModuleCommands(buildRoot, stageDir, buildEnv, goFlags, gitCommit, buildTime, stdout, stderr); err != nil {
			return fmt.Errorf("build project commands: %w", err)
		}
		if err := buildNestedModuleBinary(runnerDir, filepath.Join(stageDir, "vrooli-policy-runner"), runnerEnv, buildEnv.goCommand, stdout, stderr); err != nil {
			return fmt.Errorf("build vrooli-policy-runner: %w", err)
		}
		stagedRootCLI := filepath.Join(stageDir, "vrooli")
		rootCLIReceipt, err := buildLocalCLIBinary(ctx, buildRoot, stageDir, stagedRootCLI, buildEnv, goFlags, gitCommit, buildTime, stdout, stderr, true)
		if err != nil {
			return fmt.Errorf("build vrooli: %w", err)
		}
		if err := buildEnv.verifyAfterBuild(ctx); err != nil {
			return err
		}
		if err := buildinfo.WriteExecutableBuildReceipt(stagedRootCLI, rootCLIReceipt); err != nil {
			return fmt.Errorf("stage root CLI build receipt: %w", err)
		}

		for _, name := range cliinstall.BundleNames() {
			stagedPath := filepath.Join(stageDir, name)
			finalPath := filepath.Join(buildDir, name)
			if name == "vrooli" {
				if err := buildinfo.PublishExecutableBuildBundle(stagedPath, finalPath); err != nil {
					return fmt.Errorf("publish root CLI artifact bundle: %w", err)
				}
			} else {
				if err := platform.AtomicReplace(stagedPath, finalPath); err != nil {
					return fmt.Errorf("publish built %s: %w", name, err)
				}
			}
		}
		return nil
	})
}

// buildFromSnapshot runs build against an immutable capture of root's compiler
// inputs. The live checkout is read once, for the snapshot: everything the
// build compiles and everything the artifact records then describe the same
// moment, however many agents edit the checkout meanwhile.
func buildFromSnapshot(ctx context.Context, root string, targets []string, build func(buildRoot string) error) error {
	return buildFromSnapshotWithProgress(ctx, root, targets, io.Discard, build)
}

func buildFromSnapshotWithProgress(ctx context.Context, root string, targets []string, progress io.Writer, build func(buildRoot string) error) error {
	started := time.Now()
	_, _ = fmt.Fprintln(progress, "Capturing project compiler inputs...")
	snapshot, err := buildsnapshot.Create(ctx, buildsnapshot.Options{Root: root, Targets: targets})
	if err != nil {
		return err
	}
	defer func() { _ = snapshot.Remove(context.WithoutCancel(ctx)) }()
	_, _ = fmt.Fprintf(progress, "Captured project compiler inputs: %d files, %d bytes, %s.\n", snapshot.Files, snapshot.Bytes, time.Since(started).Round(time.Millisecond))
	return build(snapshot.Dir)
}

func shortCommit(commit string) string {
	if len(commit) > 12 {
		return commit[:12]
	}
	return commit
}

func buildCommit(ctx context.Context, root string) string {
	if output, err := shell.Output(shell.Spec{Context: ctx, Dir: root, Name: "git", Args: []string{"rev-parse", "HEAD"}}); err == nil {
		if value := strings.TrimSpace(string(output)); value != "" {
			return value
		}
	}
	return "unknown"
}

// The installer owns the command list. Include their in-repository module
// replacements without pulling in unrelated scenarios.
var buildCohortSourcePaths = func() []string {
	paths := buildinfo.FingerprintTargetsForExecutable("vrooli")
	for _, name := range cliinstall.BundleNames() {
		if !slices.Contains(paths, "cmd/"+name) {
			paths = append(paths, "cmd/"+name)
		}
	}
	return paths
}()

// Go can load and compile shared dependencies once while applying distinct
// linker flags to each command. The CLI has a captured toolchain and receipt,
// and the policy runner has its own module, so both build separately.
func buildRootModuleCommands(root, stage string, env *goBuildEnvironment, flags []string, commit, timestamp string, stdout, stderr io.Writer) error {
	runtimeHome, err := buildinfo.RuntimeHomeBuildFlag(root)
	if err != nil {
		return fmt.Errorf("freeze build runtime-home authority: %w", err)
	}
	build := func(args []string) error {
		return shell.Run(shell.Spec{Name: env.goCommand, Args: args, Dir: root, Env: env.root, Stdout: stdout, Stderr: stderr, Stdin: os.Stdin})
	}
	base := append([]string{"build"}, flags...)
	args := slices.Clone(base)
	commands := slices.DeleteFunc(cliinstall.BundleNames(), func(name string) bool {
		return name == "vrooli" || name == "vrooli-policy-runner"
	})
	fingerprints, err := buildinfo.ComputeSnapshotFingerprints(root, commands)
	if err != nil {
		return err
	}
	var targets []string
	for _, name := range commands {
		fingerprint := fingerprints[name]
		target := "./cmd/" + name
		ldflags := projectLinkFlags(commit, timestamp, fingerprint, "", runtimeHome)
		if name == "vrooli-watchdog" {
			ldflags += " -X main.buildVersion=" + buildinfo.ManagedWatchdogVersion(fingerprint)
		}
		// Repeating the embedded runtime-home authority exceeds Windows'
		// command-line limit. Keep explicit extensionless output names there.
		if runtime.GOOS == "windows" || env.pinned.Settings["GOOS"] == "windows" {
			if err := build(append(base, "-ldflags", ldflags, "-o", filepath.Join(stage, name), target)); err != nil {
				return fmt.Errorf("build %s: %w", name, err)
			}
			continue
		}
		args = append(args, "-ldflags", target+"="+ldflags)
		targets = append(targets, target)
	}
	if len(targets) == 0 {
		return nil
	}
	args = append(args, "-o", stage)
	if err := build(append(args, targets...)); err != nil {
		return err
	}
	// Directory builds silently omit packages that no longer declare main.
	// Reject an incomplete batch before publishing any part of the cohort.
	for _, name := range commands {
		if _, err := os.Stat(filepath.Join(stage, name)); err != nil {
			return fmt.Errorf("missing command output for %s: %w", name, err)
		}
	}
	return nil
}

// buildProjectBinaryWithReceipt is the root CLI's typed stamping path. It
// accepts the receipt already computed from the immutable build snapshot, so
// the linker identity and sidecar cannot diverge through separate scans.
func buildProjectBinaryWithReceipt(ctx context.Context, root, outputPath, target string, receipt buildinfo.ExecutableBuildReceipt, gitCommit, buildTime string, env []string, goCommand string, goFlags []string, stdout, stderr io.Writer) error {
	if !receipt.MatchesExecutable("vrooli") || target != "./cmd/vrooli" {
		return fmt.Errorf("root CLI build requires a vrooli fingerprint receipt and ./cmd/vrooli target")
	}
	runtimeHomeFlag, err := buildinfo.RuntimeHomeBuildFlag(root)
	if err != nil {
		return fmt.Errorf("freeze build runtime-home authority: %w", err)
	}
	ldflags := projectLinkFlags(gitCommit, buildTime, receipt.SourceFingerprint, receipt.ContextFingerprint, runtimeHomeFlag)
	spec := shell.Spec{
		Context: ctx,
		Name:    goCommand,
		Args:    append(append([]string{"build"}, goFlags...), "-ldflags", ldflags, "-o", outputPath, target),
		Dir:     root,
		Env:     env,
		Stdout:  stdout,
		Stderr:  stderr,
		Stdin:   os.Stdin,
	}
	if ctx.Done() != nil {
		return cliinstall.RunOwnedCLICommand(ctx, shell.CommandWithDefaults(spec))
	}
	return shell.Run(spec)
}

func projectLinkFlags(gitCommit, buildTime, fingerprint, contextFingerprint, runtimeHome string) string {
	const info = "github.com/vrooli/vrooli/internal/buildinfo."
	ldflags := "-s -w -X " + info + "GitCommit=" + gitCommit +
		" -X " + info + "BuildTime=" + buildTime +
		" -X " + info + "Fingerprint=" + fingerprint
	if contextFingerprint != "" {
		ldflags += " -X " + info + "BuildContextFingerprint=" + contextFingerprint
	}
	return ldflags + " " + runtimeHome
}

// buildNestedModuleBinary builds a binary whose source lives in its own Go
// module beneath the repo root.
//
// vrooli-policy-runner is deliberately a separate module: it is the process
// boundary for native coding-agent hooks, runs on every Bash tool call, and
// must not drag in the main module's dependency graph. That isolation means it
// cannot be built with `go build ./cmd/...` from the repo root, so it builds
// from its own directory and does not receive the main module's buildinfo
// ldflags (those -X symbols do not exist in this module).
func buildNestedModuleBinary(moduleDir, outputPath string, env []string, goCommand string, stdout, stderr io.Writer) error {
	// -buildvcs=false: this module is often built inside a snapshot worktree,
	// whose .git is a file. Go's VCS discovery would then walk out of the tree
	// and stamp an unrelated repository, or fail outright.
	return shell.Run(shell.Spec{
		Name:   goCommand,
		Args:   []string{"build", "-trimpath", "-buildvcs=false", "-o", outputPath, "."},
		Dir:    moduleDir,
		Env:    env,
		Stdout: stdout,
		Stderr: stderr,
		Stdin:  os.Stdin,
	})
}
